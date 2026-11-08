// Package server is the support workspace's HTTP API (openapi/paytriage.yaml) and web UI.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/romanitalian/paytriage/internal/telemetry"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/fakepsp"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/obs"
	"github.com/romanitalian/paytriage/internal/redact"
	"github.com/romanitalian/paytriage/internal/store"
	"github.com/romanitalian/paytriage/internal/workflow"
)

// Asker answers knowledge-base questions.
type Asker interface {
	Ask(ctx context.Context, question string) (assist.Result, error)
}

// StreamAsker is an Asker that can stream; *assist.Assistant is one.
type StreamAsker interface {
	AskStream(ctx context.Context, question string, onPartial func(string)) (assist.Result, error)
}

// Diagnoser diagnoses a payment or merchant.
type Diagnoser interface {
	Diagnose(ctx context.Context, question string) (agent.Diagnosis, error)
}

// Answers stores answers and ratings.
type Answers interface {
	SaveAnswer(ctx context.Context, a store.AnswerRow) (string, error)
	GetAnswer(ctx context.Context, id string) (store.AnswerRow, error)
	SaveFeedback(ctx context.Context, answerID string, helpful bool, reason string) error
	Gaps(ctx context.Context, days int) ([]store.GapGroup, error)
	Quality(ctx context.Context, days int) ([]store.QualityDay, error)
}

// IncidentDrafter drafts status updates.
type IncidentDrafter func(ctx context.Context, facts, severity string) (workflow.IncidentDraft, error)

// Server wires the API.
type Server struct {
	Asker     Asker
	Diagnoser Diagnoser
	Answers   Answers
	Retriever assist.Retriever // similar postmortems
	Incident  IncidentDrafter
	PSP       *fakepsp.PSP // timeline for the diagnosis view
	Web       fs.FS        // static UI; nil = API only
	Model     string
	Metrics   *obs.Metrics // nil = no /metrics
	// Ready checks dependencies for /readyz: component name → nil when healthy. nil = always ready.
	Ready func(ctx context.Context) map[string]error
}

// Handler returns the HTTP handler: /v1/* API and the web UI at /.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/ask", s.ask)
	mux.HandleFunc("POST /v1/ask/stream", s.askStream)
	mux.HandleFunc("POST /v1/diagnose", s.diagnose)
	mux.HandleFunc("POST /v1/incidents/updates/draft", s.incidentUpdate)
	mux.HandleFunc("POST /v1/feedback", s.feedback)
	mux.HandleFunc("GET /v1/gaps", s.gaps)
	mux.HandleFunc("GET /v1/quality", s.quality)
	mux.HandleFunc("GET /v1/answers/{id}/golden", s.golden)
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)
	if s.Web != nil {
		mux.Handle("GET /", http.FileServerFS(s.Web))
	}
	h := accessLog(mux)
	if s.Metrics != nil {
		mux.Handle("GET /metrics", s.Metrics.Handler())
		h = s.Metrics.Middleware(h)
	}
	// Traces for the API only: static files, probes and scrapes would drown the useful spans.
	h = otelhttp.NewHandler(h, "http", otelhttp.WithFilter(func(r *http.Request) bool {
		return strings.HasPrefix(r.URL.Path, "/v1/")
	}))
	return securityHeaders(h)
}

// accessLog writes one line per API call, with the trace id when tracing is on. It names the span after
// the route pattern, which the mux sets on the request only after routing.
func accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		if r.Pattern != "" {
			trace.SpanFromContext(r.Context()).SetName(r.Pattern)
			trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("http.route", r.Pattern))
		}
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			return
		}
		level := slog.LevelInfo
		if rec.code >= 500 {
			level = slog.LevelError
		}
		slog.Log(r.Context(), level, "http", "route", r.Pattern, "code", rec.code, "ms", time.Since(start).Milliseconds())
	})
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) { r.code = code; r.ResponseWriter.WriteHeader(code) }

// Flush keeps server-sent events working.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// healthz: the process is up (liveness).
func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// readyz: the database and the local model answer (readiness). 503 names what is missing.
func (s *Server) readyz(w http.ResponseWriter, r *http.Request) {
	out := map[string]string{}
	code := http.StatusOK
	if s.Ready != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		for name, err := range s.Ready(ctx) {
			if err != nil {
				out[name] = err.Error()
				code = http.StatusServiceUnavailable
			} else {
				out[name] = "ok"
			}
		}
	}
	writeJSON(w, code, map[string]any{"ready": code == http.StatusOK, "checks": out})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// ---------- JSON helpers ----------

const maxBody = 64 << 10

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, op string, err error) {
	span := trace.SpanFromContext(r.Context())
	_ = telemetry.Fail(span, err)
	if errors.Is(err, llm.ErrUnavailable) {
		slog.WarnContext(r.Context(), "server: local model unavailable", "op", op, "err", err)
		writeErr(w, http.StatusServiceUnavailable, "local model unavailable: start Ollama and pull the models")
		return
	}
	slog.ErrorContext(r.Context(), "server", "op", op, "err", err)
	writeErr(w, http.StatusInternalServerError, op+" failed")
}

// minText is the shortest question, ticket or set of facts worth sending to the model.
const minText = 3

func checkLen(w http.ResponseWriter, field, v string, hi int) bool {
	n := len([]rune(strings.TrimSpace(v)))
	if n < minText || n > hi {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("%s must be %d–%d characters", field, minText, hi))
		return false
	}
	return true
}

// Source is one numbered source in a response.
type Source struct {
	N          int    `json:"n"`
	DocumentID string `json:"document_id"`
	DocType    string `json:"doc_type,omitempty"`
	Heading    string `json:"heading"`
	Body       string `json:"body,omitempty"`
}

func plusOne(xs []int) []int {
	out := make([]int, len(xs))
	for i, x := range xs {
		out[i] = x + 1
	}
	return out
}

// save stores an answer redacted; storage problems never fail the user's request.
func (s *Server) save(ctx context.Context, kind, question, answer, topic string, notFound bool, latency time.Duration) string {
	if s.Answers == nil {
		return ""
	}
	r := redact.New()
	id, err := s.Answers.SaveAnswer(ctx, store.AnswerRow{
		Kind: kind, Question: r.Redact(question), Answer: r.Redact(answer), Topic: topic,
		NotFound: notFound, LatencyMS: int(latency.Milliseconds()), Model: s.Model,
	})
	if err != nil {
		slog.ErrorContext(ctx, "server: save answer", "err", err)
		return ""
	}
	return id
}

// ---------- handlers ----------

func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Question string `json:"question"`
	}
	if !decode(w, r, &req) || !checkLen(w, "question", req.Question, 4000) {
		return
	}
	start := time.Now()
	res, err := s.Asker.Ask(r.Context(), req.Question)
	if err != nil {
		s.fail(w, r, "ask", err)
		return
	}
	writeJSON(w, http.StatusOK, s.answerBody(r.Context(), req.Question, res, start))
}

// answerBody stores the answer (redacted) and builds the /v1/ask response.
func (s *Server) answerBody(ctx context.Context, question string, res assist.Result, start time.Time) map[string]any {
	sources := make([]Source, len(res.Hits))
	for i, h := range res.Hits {
		sources[i] = Source{N: i + 1, DocumentID: h.DocumentID, DocType: h.DocType, Heading: h.Heading, Body: h.Body}
	}
	topic := ""
	if len(res.Hits) > 0 {
		topic = res.Hits[0].Heading
	}
	text := res.Text
	if text == "" {
		text = llm.NotFound
	}
	if s.Metrics != nil {
		if res.Answer.NotFound {
			s.Metrics.NotFound()
		}
		s.Metrics.Retrieval(res.Retrieval)
		s.Metrics.Redactions(res.Redacted)
	}
	id := s.save(ctx, "ask", question, text, topic, res.Answer.NotFound, time.Since(start))
	return map[string]any{
		"id": id, "text": text, "sources": sources, "cited": plusOne(res.Answer.CitedSources()),
		"not_found": res.Answer.NotFound, "latency_ms": time.Since(start).Milliseconds(),
	}
}

// askStream answers as server-sent events: "partial" events with the answer so far, then one
// "final" event with the same body as /v1/ask, or one "error" event.
func (s *Server) askStream(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Question string `json:"question"`
	}
	if !decode(w, r, &req) || !checkLen(w, "question", req.Question, 4000) {
		return
	}
	sa, ok := s.Asker.(StreamAsker)
	flusher, canFlush := w.(http.Flusher)
	if !ok || !canFlush {
		writeErr(w, http.StatusNotImplemented, "streaming not available")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	event := func(name string, v any) {
		b, _ := json.Marshal(v)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
		flusher.Flush()
	}
	start := time.Now()
	res, err := sa.AskStream(r.Context(), req.Question, func(partial string) {
		event("partial", map[string]string{"text": partial})
	})
	if err != nil {
		msg := "ask failed"
		if errors.Is(err, llm.ErrUnavailable) {
			msg = "local model unavailable: start Ollama and pull the models"
		} else {
			slog.ErrorContext(r.Context(), "server", "op", "ask stream", "err", err)
		}
		event("error", map[string]string{"error": msg})
		return
	}
	event("final", s.answerBody(r.Context(), req.Question, res, start))
}

// TimelineEntry is one condensed event for the diagnosis view.
type TimelineEntry struct {
	PaymentID string    `json:"payment_id"`
	Type      string    `json:"type"`
	At        time.Time `json:"at"`
	Detail    string    `json:"detail,omitempty"`
}

func (s *Server) timeline(ticket string) []TimelineEntry {
	if s.PSP == nil {
		return nil
	}
	var out []TimelineEntry
	for _, id := range agent.RouteRe.FindAllString(ticket, -1) {
		if !strings.HasPrefix(id, "pay_") {
			continue
		}
		events, err := s.PSP.Events(id)
		if err != nil {
			continue
		}
		webhookAttempts, lastStatus := 0, ""
		for _, e := range events {
			if e.Type == "webhook.attempt" {
				webhookAttempts++
				lastStatus = e.Fields["http_status"]
				continue
			}
			out = append(out, TimelineEntry{PaymentID: id, Type: e.Type, At: e.At, Detail: detail(e)})
		}
		if webhookAttempts > 0 {
			out = append(out, TimelineEntry{PaymentID: id, Type: "webhook.attempts", At: events[len(events)-1].At,
				Detail: fmt.Sprintf("%d attempt(s), last HTTP %s", webhookAttempts, lastStatus)})
		}
	}
	return out
}

func detail(e fakepsp.Event) string {
	var parts []string
	for _, k := range []string{"amount", "currency", "acquirer", "attempt", "response_code", "latency_ms", "threeds_provider", "result", "idempotency_key"} {
		if v, ok := e.Fields[k]; ok {
			if k == "idempotency_key" && v == "" {
				v = "(none)"
			}
			parts = append(parts, k+"="+v)
		}
	}
	return strings.Join(parts, " ")
}

func (s *Server) diagnose(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ticket string `json:"ticket"`
	}
	if !decode(w, r, &req) || !checkLen(w, "ticket", req.Ticket, 8000) {
		return
	}
	if !agent.NeedsAgent(req.Ticket) {
		writeErr(w, http.StatusBadRequest, "ticket must name a payment (pay_…) or a merchant (m_…)")
		return
	}
	d, err := s.Diagnoser.Diagnose(r.Context(), req.Ticket)
	if err != nil {
		s.fail(w, r, "diagnose", err)
		return
	}
	reply, changed := workflow.SafeReply(d.Structured.MerchantReply)
	if len(changed) > 0 {
		slog.InfoContext(r.Context(), "server: merchant reply sanitized", "changes", changed)
	}
	sources := make([]Source, len(d.Sources))
	for i, src := range d.Sources {
		sources[i] = Source{N: i + 1, DocumentID: src.DocumentID, DocType: src.DocType, Heading: src.Heading, Body: src.Body}
	}
	if s.Metrics != nil {
		s.Metrics.Playbooks(d.Playbooks)
		s.Metrics.Redactions(d.Redacted)
	}
	steps := make([]map[string]any, len(d.Steps))
	for i, st := range d.Steps {
		if s.Metrics != nil {
			s.Metrics.ToolCall(st.Tool, st.Auto)
		}
		steps[i] = map[string]any{"tool": st.Tool, "args": st.Args, "auto": st.Auto, "error": st.Error}
	}
	topic := "diagnosis"
	if cited := d.Answer.CitedSources(); len(cited) > 0 {
		topic = d.Sources[cited[0]].Heading
	} else if len(d.Sources) > 0 {
		topic = d.Sources[0].Heading
	}
	id := s.save(r.Context(), "diagnose", req.Ticket, d.Text, topic, false, d.Latency)
	writeJSON(w, http.StatusOK, map[string]any{
		"id": id, "text": d.Text, "root_cause": d.Structured.RootCause, "evidence": d.Structured.Evidence,
		"actions": d.Structured.Actions, "merchant_reply": reply, "sources": sources,
		"cited": plusOne(d.Answer.CitedSources()), "steps": steps, "playbooks": d.Playbooks, "timeline": s.timeline(req.Ticket),
		"latency_ms": d.Latency.Milliseconds(),
	})
}

func (s *Server) incidentUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Facts    string `json:"facts"`
		Severity string `json:"severity"`
	}
	if !decode(w, r, &req) || !checkLen(w, "facts", req.Facts, 4000) {
		return
	}
	if req.Severity != "" && workflow.NextUpdateMinutes(req.Severity) == 0 && req.Severity != "SEV3" {
		writeErr(w, http.StatusBadRequest, "severity must be SEV1, SEV2 or SEV3")
		return
	}
	start := time.Now()
	facts := redact.New().Redact(req.Facts)
	draft, err := s.Incident(r.Context(), facts, req.Severity)
	if err != nil {
		s.fail(w, r, "incident update", err)
		return
	}
	var similar []Source
	if s.Retriever != nil {
		hits, err := s.Retriever.Retrieve(r.Context(), facts)
		if err == nil {
			for _, h := range hits {
				if h.DocType == "postmortem" && len(similar) < 3 {
					similar = append(similar, Source{N: len(similar) + 1, DocumentID: h.DocumentID, DocType: h.DocType, Heading: h.Heading})
				}
			}
		}
	}
	id := s.save(r.Context(), "incident_update", req.Facts, draft.StatusUpdate+"\n\n"+draft.HandoverNote, "", false, time.Since(start))
	writeJSON(w, http.StatusOK, map[string]any{
		"id": id, "severity": draft.Severity, "status_update": draft.StatusUpdate, "handover_note": draft.HandoverNote,
		"next_update_minutes": workflow.NextUpdateMinutes(draft.Severity), "similar": similar,
	})
}

func (s *Server) feedback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AnswerID string `json:"answer_id"`
		Helpful  *bool  `json:"helpful"`
		Reason   string `json:"reason"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.AnswerID == "" || req.Helpful == nil || len(req.Reason) > 1000 {
		writeErr(w, http.StatusBadRequest, "answer_id and helpful are required; reason at most 1000 characters")
		return
	}
	err := s.Answers.SaveFeedback(r.Context(), req.AnswerID, *req.Helpful, redact.New().Redact(req.Reason))
	switch {
	case errors.Is(err, store.ErrUnknownAnswer):
		writeErr(w, http.StatusNotFound, "unknown answer id")
	case err != nil:
		s.fail(w, r, "feedback", err)
	default:
		if s.Metrics != nil {
			s.Metrics.Feedback(*req.Helpful)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func days(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || n < 1 || n > 365 {
		return 30
	}
	return n
}

func (s *Server) gaps(w http.ResponseWriter, r *http.Request) {
	g, err := s.Answers.Gaps(r.Context(), days(r))
	if err != nil {
		s.fail(w, r, "gaps", err)
		return
	}
	if g == nil {
		g = []store.GapGroup{}
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) quality(w http.ResponseWriter, r *http.Request) {
	q, err := s.Answers.Quality(r.Context(), days(r))
	if err != nil {
		s.fail(w, r, "quality", err)
		return
	}
	if q == nil {
		q = []store.QualityDay{}
	}
	writeJSON(w, http.StatusOK, q)
}

// golden turns an answer into a golden-set case for a human to review (key facts left to fill in).
func (s *Server) golden(w http.ResponseWriter, r *http.Request) {
	a, err := s.Answers.GetAnswer(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrUnknownAnswer) {
		writeErr(w, http.StatusNotFound, "unknown answer id")
		return
	}
	if err != nil {
		s.fail(w, r, "golden", err)
		return
	}
	q, _ := json.Marshal(a.Question) // a JSON string is a valid YAML scalar
	w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
	_, _ = fmt.Fprintf(w, "# From answer %s (%s, %s). Review before adding to eval/golden.yaml.\n- id: fb-%s\n  category: %s\n  question: %s\n  expect_docs: []   # fill in, or leave empty if the KB should not answer\n  key_facts: []     # fill in\n",
		a.ID, a.Kind, a.CreatedAt.Format("2006-01-02"), shortID(a.ID), categoryOf(a.Kind), q)
}

func shortID(id string) string {
	id = strings.TrimPrefix(id, "ans_")
	if len(id) > 8 {
		id = id[:8]
	}
	return id
}

func categoryOf(kind string) string {
	if kind == "diagnose" {
		return "agentic"
	}
	return "feedback"
}
