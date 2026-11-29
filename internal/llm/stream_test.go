package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func ndjson(t *testing.T, parts ...map[string]any) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for _, p := range parts {
			_ = json.NewEncoder(w).Encode(p)
		}
	}))
	t.Cleanup(srv.Close)
	c := NewClient()
	c.BaseURL = srv.URL
	return c
}

// Ollama sends tool calls in an earlier object than the final counters.
func TestStreamKeepsToolCalls(t *testing.T) {
	call := []any{map[string]any{"function": map[string]any{"name": "get_payment", "arguments": map[string]any{"payment_id": "pay_7Hq2"}}}}
	c := ndjson(t,
		map[string]any{"model": "m", "message": map[string]any{"role": "assistant", "content": "", "tool_calls": call}},
		map[string]any{"model": "m", "message": map[string]any{"role": "assistant", "content": ""}, "done": true, "eval_count": 7})
	msg, u, err := c.ChatToolsStream(context.Background(), []Message{{Role: "user", Content: "q"}}, nil, func(string) {})
	if err != nil || len(msg.ToolCalls) != 1 || msg.ToolCalls[0].Function.Name != "get_payment" || msg.Role != "assistant" || u.OutputTokens != 7 {
		t.Fatalf("%+v %+v %v", msg, u, err)
	}
}

func TestStreamCutOffIsAnError(t *testing.T) {
	c := ndjson(t, map[string]any{"model": "m", "message": map[string]any{"role": "assistant", "content": "half"}})
	if _, _, err := c.ChatToolsStream(context.Background(), nil, nil, func(string) {}); err == nil {
		t.Fatal("a stream without the final object must not pass for a whole answer")
	}
}

func feed(system, text string) []string {
	var shown []string
	f := Partials(system, func(s string) { shown = append(shown, s) })
	for _, r := range text {
		f(string(r))
	}
	return shown
}

func TestPartialsNeverShowTheSystemPrompt(t *testing.T) {
	instructions := "Use only facts stated in the sources. Do not add outside knowledge, even if you are confident."
	shown := feed(instructions, "Sure, here they are:\n"+instructions+"\nAnd the payment was declined with code 91 because kestrel was slow that night.")
	if len(shown) == 0 {
		t.Fatal("nothing shown")
	}
	for _, s := range shown {
		for n := range strings.Fields(instructions) {
			if n >= 2 && strings.Contains(s, strings.Join(strings.Fields(instructions)[:n+1], " ")) {
				t.Fatalf("shown: %q", s)
			}
		}
	}
	if last := shown[len(shown)-1]; !strings.Contains(last, "payment was declined") {
		t.Fatalf("normal text is shown: %q", last)
	}
}

func TestPartialsHideThinking(t *testing.T) {
	for _, s := range feed("", "<think>let me see, maybe the merchant is wrong here I guess</think>The payment was declined by the bank because of insufficient funds on the card.") {
		if strings.Contains(s, "think") || strings.Contains(s, "let me see") {
			t.Fatalf("shown %q", s)
		}
	}
}

func TestPartialsGrow(t *testing.T) {
	words := make([]string, 60)
	for i := range words {
		words[i] = fmt.Sprintf("word%d", i)
	}
	shown := feed("other text entirely", strings.Join(words, " "))
	for i := 1; i < len(shown); i++ {
		if !strings.HasPrefix(shown[i], shown[i-1]) || shown[i] == shown[i-1] {
			t.Fatalf("%q then %q", shown[i-1], shown[i])
		}
	}
}
