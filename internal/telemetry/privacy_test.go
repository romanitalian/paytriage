package telemetry_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/chat"
	"github.com/romanitalian/paytriage/internal/fakepsp"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/store"
)

// Markers that must never reach a span: the question text, document text, model output and card data.
const (
	questionMarker = "ZEBRAQUESTION"
	docMarker      = "ZEBRADOCUMENT"
	answerMarker   = "ZEBRAANSWER"
	card           = "4111 1111 1111 1111"
)

var forbidden = []string{questionMarker, docMarker, answerMarker, card, "4111111111111111", "ORD-88412"}

type oneDoc struct{}

func (oneDoc) Retrieve(context.Context, string) ([]store.Hit, error) {
	return []store.Hit{{DocumentID: "runbooks/x", Heading: "Codes", Body: "Code 91 means timeout. " + docMarker}}, nil
}

// fakeModel answers every chat; structured requests get the diagnosis JSON.
func fakeModel(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Format any `json:"format"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		content := "Cause: timeout [1]. " + answerMarker
		if req.Format != nil {
			content = fmt.Sprintf(`{"root_cause":"retry %s","evidence":["x"],"actions":["y"],"merchant_reply":"z"}`, answerMarker)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "fake", "message": map[string]any{"role": "assistant", "content": content},
			"prompt_eval_count": 10, "eval_count": 5, "eval_duration": 1e9, "done": true})
	}))
}

func record(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	return rec
}

// dump renders everything a span exports: name, attributes, events, status.
func dump(s sdktrace.ReadOnlySpan) string {
	var b strings.Builder
	b.WriteString(s.Name() + " " + s.Status().Description)
	for _, a := range s.Attributes() {
		fmt.Fprintf(&b, " %s=%s", a.Key, a.Value.String())
	}
	for _, e := range s.Events() {
		b.WriteString(" " + e.Name)
		for _, a := range e.Attributes {
			fmt.Fprintf(&b, " %s=%s", a.Key, a.Value.String())
		}
	}
	return b.String()
}

func TestSpansCarryNoContent(t *testing.T) {
	rec := record(t)
	srv := fakeModel(t)
	defer srv.Close()
	c := llm.NewClient()
	c.BaseURL = srv.URL
	ctx := context.Background()

	a := &assist.Assistant{Retriever: oneDoc{}, LLM: c}
	if _, err := a.Ask(ctx, "What does 91 mean? card "+card+" "+questionMarker); err != nil {
		t.Fatal(err)
	}
	// pay_D0ub2e has a debug log line with a full card number in the synthetic world.
	ag := &agent.Agent{LLM: c, PSP: fakepsp.Generate(42), Retriever: oneDoc{}}
	if _, err := ag.Diagnose(ctx, "Charged twice on pay_D0ub2e, card "+card+" "+questionMarker); err != nil {
		t.Fatal(err)
	}

	mem := chat.NewMemory()
	svc := &chat.Service{Store: mem, Agent: ag, Assistant: a, Retriever: oneDoc{}, LLM: c, PSP: ag.PSP}
	id, _ := mem.CreateSession(ctx)
	for _, q := range []string{"Charged twice on pay_D0ub2e, card " + card + " " + questionMarker, "and the other payment? " + questionMarker, "write to the merchant " + questionMarker} {
		if _, err := svc.Send(ctx, id, q, chat.Sink{}); err != nil && !strings.Contains(err.Error(), "empty draft") {
			t.Fatal(err)
		}
	}

	spans := rec.Ended()
	names := map[string]bool{}
	for _, s := range spans {
		names[s.Name()] = true
		d := dump(s)
		for _, bad := range forbidden {
			if strings.Contains(d, bad) {
				t.Errorf("span %q exports %q: %s", s.Name(), bad, d)
			}
		}
	}
	for _, want := range []string{"assist.ask", "llm.chat", "agent.diagnose", "agent.evidence", "agent.structure", "chat.turn", "agent.converse"} {
		if !names[want] {
			t.Errorf("no %q span; got %v", want, names)
		}
	}
}
