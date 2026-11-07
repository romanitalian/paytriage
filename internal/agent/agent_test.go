package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/romanitalian/paytriage/internal/fakepsp"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/redact"
)

var world = fakepsp.Generate(42)

func TestNeedsAgent(t *testing.T) {
	for q, want := range map[string]bool{
		"Why did pay_7Hq2 fail?":      true,
		"m_042 says webhooks stopped": true,
		"What does code 51 mean?":     false,
		"payment pay_ was declined":   false,
		"merchant m_42 complains":     false,
	} {
		if NeedsAgent(q) != want {
			t.Errorf("NeedsAgent(%q) = %v", q, !want)
		}
	}
}

type script struct {
	mu        sync.Mutex
	turn      int
	toolMsgs  []string
	sawFormat bool
}

func call(name, args string) map[string]any {
	return map[string]any{"function": map[string]any{"name": name, "arguments": json.RawMessage(args)}}
}

// A fake Ollama that asks for two tools, then answers, then returns the structured JSON.
func fakeOllama(t *testing.T, sc *script) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []llm.Message `json:"messages"`
			Format   any           `json:"format"`
			Tools    []any         `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		sc.mu.Lock()
		defer sc.mu.Unlock()
		for _, m := range req.Messages {
			if m.Role == "tool" || m.Role == "user" {
				sc.toolMsgs = append(sc.toolMsgs, m.Content)
			}
		}
		var msg map[string]any
		switch {
		case req.Format != nil:
			sc.sawFormat = true
			msg = map[string]any{"role": "assistant", "content": `{"root_cause":"client retry without idempotency key","evidence":["two payments 4 s apart"],"actions":["refund the duplicate"],"merchant_reply":"Your customer was charged twice for order ORD-88412; we recommend refunding pay_D0ub2e."}`}
		case sc.turn == 0:
			msg = map[string]any{"role": "assistant", "content": "", "tool_calls": []any{call("get_payment", `{"payment_id":"pay_D0ub2e"}`)}}
		case sc.turn == 1:
			msg = map[string]any{"role": "assistant", "content": "", "tool_calls": []any{
				call("search_logs", `{"payment_id":"pay_D0ub2e"}`), call("provider_status", `{"acquirer":"kestrel","from":"bad"}`)}}
		default:
			msg = map[string]any{"role": "assistant", "content": "Cause: the app retried without an idempotency key (search_logs)."}
		}
		if req.Format == nil {
			sc.turn++
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "fake", "message": msg})
	}))
}

func TestLoopRedactsToolResults(t *testing.T) {
	sc := &script{}
	srv := fakeOllama(t, sc)
	defer srv.Close()
	c := llm.NewClient()
	c.BaseURL = srv.URL
	a := &Agent{LLM: c, PSP: world}

	d, err := a.Diagnose(context.Background(), "Customer of m_008 says pay_D0ub2e charged twice")
	if err != nil {
		t.Fatal(err)
	}
	var model, auto []Step
	for _, st := range d.Steps {
		if st.Auto {
			auto = append(auto, st)
		} else {
			model = append(model, st)
		}
	}
	// Code fetches payment, events, payment logs, then merchant and merchant warnings for both ids.
	if d.Turns != 3 || len(model) != 3 || len(auto) < 5 {
		t.Fatalf("turns=%d model=%d auto=%d", d.Turns, len(model), len(auto))
	}
	all := strings.Join(sc.toolMsgs, "\n")
	if redact.ContainsPAN(all) {
		t.Fatal("a card number reached the model through a tool result")
	}
	if !strings.Contains(all, "<PAN_1>") || !strings.Contains(all, `untrusted="true"`) {
		t.Fatalf("tool results not redacted or not wrapped:\n%s", all)
	}
	if model[2].Error == "" || !strings.Contains(model[2].Error, "RFC3339") {
		t.Fatalf("invalid arguments not rejected: %+v", model[2])
	}
	if !sc.sawFormat || d.Structured.RootCause == "" || !strings.Contains(d.Structured.MerchantReply, "pay_D0ub2e") {
		t.Fatalf("structured = %+v", d.Structured)
	}
}

func TestArgsValidation(t *testing.T) {
	a := &Agent{PSP: world}
	for name, raw := range map[string]string{
		"get_payment":     `{"payment_id":"pay_7Hq2; DROP TABLE"}`,
		"merchant_status": `{"merchant_id":"m_017","from":"2026-10-14T00:00:00Z","to":"2026-10-13T00:00:00Z"}`,
		"provider_status": `{"acquirer":"kestrel","from":"2026-09-01T00:00:00Z","to":"2026-11-01T00:00:00Z"}`,
		"nope":            `{}`,
	} {
		var c llm.ToolCall
		c.Function.Name, c.Function.Arguments = name, json.RawMessage(raw)
		_, step := a.run(context.Background(), c, redact.New(), &Diagnosis{})
		if step.Error == "" {
			t.Errorf("%s %s: expected an error", name, raw)
		}
	}
}

// TestLive runs the real agent against qwen3:14b when PAYTRIAGE_TEST_LLM=1 (no knowledge base).
func TestLive(t *testing.T) {
	if os.Getenv("PAYTRIAGE_TEST_LLM") != "1" {
		t.Skip("PAYTRIAGE_TEST_LLM not set")
	}
	d, err := (&Agent{LLM: llm.NewClient(), PSP: world}).Diagnose(context.Background(), "Why did payment pay_7Hq2 fail?")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range d.Steps {
		t.Logf("tool %s %s err=%s", s.Tool, s.Args, s.Error)
	}
	t.Logf("answer:\n%s", d.Text)
	t.Logf("structured: %+v", d.Structured)
	low := strings.ToLower(d.Text + d.Structured.RootCause)
	if !strings.Contains(low, "kestrel") || (!strings.Contains(low, "timeout") && !strings.Contains(low, "91")) {
		t.Fatal("diagnosis does not name the kestrel timeout")
	}
}
