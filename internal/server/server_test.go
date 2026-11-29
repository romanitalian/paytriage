package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.yaml.in/yaml/v3"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/chat"
	"github.com/romanitalian/paytriage/internal/fakepsp"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/obs"
	"github.com/romanitalian/paytriage/internal/redact"
	"github.com/romanitalian/paytriage/internal/store"
	"github.com/romanitalian/paytriage/internal/workflow"
)

type fakeAsker struct{ err error }

func (f fakeAsker) Ask(_ context.Context, q string) (assist.Result, error) {
	if f.err != nil {
		return assist.Result{}, f.err
	}
	return assist.Result{
		Question: q,
		Hits:     []store.Hit{{DocumentID: "runbooks/acquirer-timeouts", DocType: "runbook", Heading: "Acquirer timeouts", Body: "Enable failover."}},
		Answer:   llm.Answer{Segments: []llm.Segment{{Text: "Enable failover", Citations: []llm.Citation{{Source: 0}}}}},
		Text:     "Enable failover[1] for jane@example.com",
	}, nil
}

func (f fakeAsker) AskStream(ctx context.Context, q string, onPartial func(string)) (assist.Result, error) {
	onPartial("Enable")
	onPartial("Enable failover")
	return f.Ask(ctx, q)
}

type fakeDiag struct{}

func (fakeDiag) Diagnose(_ context.Context, q string) (agent.Diagnosis, error) {
	return agent.Diagnosis{
		Question: q, Text: "Cause: kestrel timeouts.",
		Structured: agent.Structured{RootCause: "kestrel timeouts", Actions: []string{"enable failover"},
			MerchantReply: "Our router timed out; the payment was declined by the acquirer."},
		Steps: []agent.Step{{Tool: "get_payment", Args: `{"payment_id":"pay_7Hq2"}`, Auto: true}},
	}, nil
}

type memAnswers struct {
	mu   sync.Mutex
	rows map[string]store.AnswerRow
	fb   map[string]bool
}

func (m *memAnswers) SaveAnswer(_ context.Context, a store.AnswerRow) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a.ID = store.NewAnswerID()
	m.rows[a.ID] = a
	return a.ID, nil
}
func (m *memAnswers) GetAnswer(_ context.Context, id string) (store.AnswerRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.rows[id]
	if !ok {
		return a, store.ErrUnknownAnswer
	}
	return a, nil
}
func (m *memAnswers) SaveFeedback(_ context.Context, id string, helpful bool, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.rows[id]; !ok {
		return store.ErrUnknownAnswer
	}
	m.fb[id] = helpful
	return nil
}
func (m *memAnswers) Gaps(context.Context, int) ([]store.GapGroup, error)      { return nil, nil }
func (m *memAnswers) Quality(context.Context, int) ([]store.QualityDay, error) { return nil, nil }

func newTestServer(asker Asker) (*Server, *memAnswers) {
	mem := &memAnswers{rows: map[string]store.AnswerRow{}, fb: map[string]bool{}}
	ses := chat.NewMemory()
	return &Server{
		Sessions: ses, Chat: &chat.Service{Store: ses, PSP: fakepsp.Generate(42)},
		Asker: asker, Diagnoser: fakeDiag{}, Answers: mem, PSP: fakepsp.Generate(42),
		Incident: func(_ context.Context, facts, _ string) (workflow.IncidentDraft, error) {
			return workflow.IncidentDraft{Severity: "SEV2", StatusUpdate: "[SEV2] PLN declines — " + facts, HandoverNote: "none known"}, nil
		},
		Web: fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>paytriage</title>")}},
	}, mem
}

func post(t *testing.T, h http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, bytes.NewReader(b))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// Every path and method in the OpenAPI contract has a handler (no 404/405 from the router).
func TestContractRoutes(t *testing.T) {
	raw, err := os.ReadFile("../../openapi/paytriage.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	srv, _ := newTestServer(fakeAsker{})
	srv.Metrics = obs.New("test")
	h := srv.Handler()
	param := regexp.MustCompile(`\{[^}]+\}`)
	n := 0
	for path, ops := range spec.Paths {
		for method := range ops {
			if method == "parameters" {
				continue
			}
			n++
			req := httptest.NewRequestWithContext(context.Background(), strings.ToUpper(method), param.ReplaceAllString(path, "x"), strings.NewReader("{}"))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code == http.StatusMethodNotAllowed || (rec.Code == http.StatusNotFound && !strings.Contains(rec.Body.String(), "unknown ")) {
				t.Errorf("%s %s is in the contract but not routed (%d)", strings.ToUpper(method), path, rec.Code)
			}
		}
	}
	if n != 17 {
		t.Fatalf("contract has %d operations, test expects 17", n)
	}
}

func TestAskStoresRedactedAndRates(t *testing.T) {
	srv, mem := newTestServer(fakeAsker{})
	h := srv.Handler()
	rec := post(t, h, "/v1/ask", map[string]string{"question": "Card 4111 1111 1111 1111 declined 91, email jane@example.com"})
	if rec.Code != 200 {
		t.Fatalf("ask = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		ID    string `json:"id"`
		Cited []int  `json:"cited"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.ID == "" || len(out.Cited) != 1 || out.Cited[0] != 1 {
		t.Fatalf("response = %s", rec.Body)
	}
	row := mem.rows[out.ID]
	if redact.ContainsPAN(row.Question) || strings.Contains(row.Question+row.Answer, "jane@") {
		t.Fatalf("stored unredacted: %+v", row)
	}
	if row.Topic != "Acquirer timeouts" {
		t.Fatalf("topic = %q", row.Topic)
	}
	if rec := post(t, h, "/v1/feedback", map[string]any{"answer_id": out.ID, "helpful": false, "reason": "too vague"}); rec.Code != 204 {
		t.Fatalf("feedback = %d", rec.Code)
	}
	if rec := post(t, h, "/v1/feedback", map[string]any{"answer_id": "ans_nope", "helpful": true}); rec.Code != 404 {
		t.Fatalf("unknown feedback = %d", rec.Code)
	}
	if rec := post(t, h, "/v1/feedback", map[string]any{"answer_id": out.ID}); rec.Code != 400 {
		t.Fatalf("feedback without helpful = %d", rec.Code)
	}
}

func TestDiagnoseSanitizesReplyAndBuildsTimeline(t *testing.T) {
	srv, _ := newTestServer(fakeAsker{})
	rec := post(t, srv.Handler(), "/v1/diagnose", map[string]string{"ticket": "Why did pay_7Hq2 fail?"})
	if rec.Code != 200 {
		t.Fatalf("diagnose = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		MerchantReply string `json:"merchant_reply"`
		Timeline      []struct {
			Type string `json:"type"`
		} `json:"timeline"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if strings.Contains(strings.ToLower(out.MerchantReply), "router") {
		t.Fatalf("internal name leaked: %q", out.MerchantReply)
	}
	types := []string{}
	for _, e := range out.Timeline {
		types = append(types, e.Type)
	}
	if !strings.Contains(strings.Join(types, ","), "payment.declined") {
		t.Fatalf("timeline = %v", types)
	}
	if rec := post(t, srv.Handler(), "/v1/diagnose", map[string]string{"ticket": "something is broken"}); rec.Code != 400 {
		t.Fatalf("ticket without id = %d", rec.Code)
	}
}

func TestIncidentUpdate(t *testing.T) {
	srv, _ := newTestServer(fakeAsker{})
	rec := post(t, srv.Handler(), "/v1/incidents/updates/draft", map[string]string{"facts": "kestrel slow since 02:10", "severity": "SEV2"})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"next_update_minutes":60`) {
		t.Fatalf("incident = %d %s", rec.Code, rec.Body)
	}
	if rec := post(t, srv.Handler(), "/v1/incidents/updates/draft", map[string]string{"facts": "x x x", "severity": "SEV9"}); rec.Code != 400 {
		t.Fatalf("bad severity = %d", rec.Code)
	}
}

func TestErrorsAndLimits(t *testing.T) {
	srv, _ := newTestServer(fakeAsker{err: llm.ErrUnavailable})
	h := srv.Handler()
	if rec := post(t, h, "/v1/ask", map[string]string{"question": "what is 91?"}); rec.Code != 503 {
		t.Fatalf("unavailable = %d", rec.Code)
	}
	if rec := post(t, h, "/v1/ask", map[string]string{"question": "x"}); rec.Code != 400 {
		t.Fatalf("too short = %d", rec.Code)
	}
	if rec := post(t, h, "/v1/ask", map[string]any{"question": "fine question", "extra": 1}); rec.Code != 400 {
		t.Fatalf("unknown field = %d", rec.Code)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("index = %d, CSP %q", rec.Code, rec.Header().Get("Content-Security-Policy"))
	}
}

func TestGoldenCandidate(t *testing.T) {
	srv, mem := newTestServer(fakeAsker{})
	id, _ := mem.SaveAnswer(context.Background(), store.AnswerRow{Kind: "ask", Question: `What is "code" 99?`})
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/answers/"+id+"/golden", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	var cases []map[string]any
	if rec.Code != 200 || yaml.Unmarshal(rec.Body.Bytes(), &cases) != nil || cases[0]["question"] != `What is "code" 99?` {
		t.Fatalf("golden = %d %s", rec.Code, rec.Body)
	}
}

func TestAskStream(t *testing.T) {
	srv, _ := newTestServer(fakeAsker{})
	rec := post(t, srv.Handler(), "/v1/ask/stream", map[string]string{"question": "what is 91?"})
	body := rec.Body.String()
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if strings.Count(body, "event: partial") != 2 || !strings.Contains(body, "event: final") || !strings.Contains(body, `"cited":[1]`) {
		t.Fatalf("body:\n%s", body)
	}
	srv2, _ := newTestServer(fakeAsker{err: llm.ErrUnavailable})
	if body := post(t, srv2.Handler(), "/v1/ask/stream", map[string]string{"question": "what is 91?"}).Body.String(); !strings.Contains(body, "event: error") {
		t.Fatalf("no error event: %s", body)
	}
}

func TestMetrics(t *testing.T) {
	srv, _ := newTestServer(fakeAsker{})
	srv.Metrics = obs.New("test")
	h := srv.Handler()
	post(t, h, "/v1/ask", map[string]string{"question": "what is 91?"})
	post(t, h, "/v1/diagnose", map[string]string{"ticket": "why pay_7Hq2?"})
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	for _, want := range []string{
		`paytriage_http_requests_total{code="200",route="POST /v1/ask"} 1`,
		`paytriage_agent_tool_calls_total{auto="true",tool="get_payment"} 1`,
		"paytriage_http_request_duration_seconds_bucket",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics missing %q", want)
		}
	}
}

func TestHealthAndReady(t *testing.T) {
	srv, _ := newTestServer(fakeAsker{})
	h := srv.Handler()
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil))
		return rec
	}
	if rec := get("/healthz"); rec.Code != http.StatusOK {
		t.Fatalf("healthz %d", rec.Code)
	}
	srv.Ready = func(context.Context) map[string]error {
		return map[string]error{"database": nil, "model": errors.New("model qwen3:14b is not pulled")}
	}
	h = srv.Handler()
	rec := get("/readyz")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"database":"ok"`) || !strings.Contains(rec.Body.String(), "not pulled") {
		t.Fatalf("readyz %d %s", rec.Code, rec.Body.String())
	}
}

// API spans are named after the route, and the latency histogram links to the trace.
func TestTracingAndExemplars(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	srv, _ := newTestServer(fakeAsker{})
	srv.Metrics = obs.New("test")
	h := srv.Handler()
	post(t, h, "/v1/ask", map[string]string{"question": "what is 91?"})
	var names []string
	for _, s := range sr.Ended() {
		names = append(names, s.Name())
	}
	if !slices.Contains(names, "POST /v1/ask") {
		t.Fatalf("span names %v", names)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/metrics", nil)
	req.Header.Set("Accept", "application/openmetrics-text; version=1.0.0")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `# {trace_id="`) {
		t.Fatal("no exemplar with a trace id in /metrics")
	}
	for _, s := range sr.Ended() {
		if strings.HasPrefix(s.Name(), "GET /metrics") {
			t.Fatal("scrapes must not be traced")
		}
	}
}
