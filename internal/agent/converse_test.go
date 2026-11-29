package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/redact"
)

// streamModel replies with the given messages in order (the last one repeats), streaming when asked to, and
// records every request.
func streamModel(t *testing.T, replies ...map[string]any) (*llm.Client, *[][]llm.Message) {
	t.Helper()
	var seen [][]llm.Message
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []llm.Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		seen = append(seen, req.Messages)
		msg := replies[min(n, len(replies)-1)]
		n++
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "fake", "message": msg, "done": true})
	}))
	t.Cleanup(srv.Close)
	c := llm.NewClient()
	c.BaseURL = srv.URL
	return c, &seen
}

func say(s string) map[string]any { return map[string]any{"role": "assistant", "content": s} }

func TestConverseStaysInScope(t *testing.T) {
	c, seen := streamModel(t,
		map[string]any{"role": "assistant", "tool_calls": []any{call("get_payment", `{"payment_id":"pay_7Hq2"}`), call("search_logs", `{"query":"idempotency_key"}`)}},
		say("It was captured."))
	scope := func(id string) bool { return id == "m_008" || strings.HasPrefix(id, "pay_D0ub") }
	var steps []Step
	rep, err := (&Agent{LLM: c, PSP: world}).Converse(context.Background(), redact.New(),
		[]llm.Message{{Role: "system", Content: "s"}, {Role: "user", Content: "q"}}, nil, scope, Hooks{OnStep: func(s Step) { steps = append(steps, s) }})
	if err != nil || rep.Answer.Text() != "It was captured." || len(steps) != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
	if steps[0].Error != ErrOutOfScope.Error() {
		t.Fatalf("a foreign payment was read: %+v", steps[0])
	}
	last := (*seen)[1]
	for _, m := range last {
		if strings.Contains(m.Content, "m_017") || strings.Contains(m.Content, "kestrel") {
			t.Fatalf("foreign data in the prompt: %s", m.Content)
		}
	}
}

func TestConverseStopsCallingTools(t *testing.T) {
	c, _ := streamModel(t, map[string]any{"role": "assistant", "content": "thinking about it", "tool_calls": []any{call("get_merchant", `{"merchant_id":"m_008"}`)}})
	rep, err := (&Agent{LLM: c, PSP: world}).Converse(context.Background(), redact.New(), []llm.Message{{Role: "system", Content: "s"}}, nil, nil, Hooks{})
	if err != nil || rep.Rounds != converseRounds+1 {
		t.Fatalf("%+v %v", rep, err)
	}
}

func TestStructuringSeesNoPersonalData(t *testing.T) {
	c, seen := streamModel(t, say("Cause: contact <EMAIL_1> about it."), say(`{"root_cause":"ask <EMAIL_1>","evidence":["<EMAIL_1>"],"actions":[],"merchant_reply":"hi"}`))
	d, err := (&Agent{LLM: c, PSP: world}).Diagnose(context.Background(), "pay_7Hq2 failed, write to jane@example.com")
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range *seen {
		for _, m := range req {
			if strings.Contains(m.Content, "jane@example.com") {
				t.Fatalf("the model saw an email: %s", m.Content)
			}
		}
	}
	if d.Structured.RootCause != "ask jane@example.com" || d.Structured.Evidence[0] != "jane@example.com" {
		t.Fatalf("restored for display: %+v", d.Structured)
	}
}
