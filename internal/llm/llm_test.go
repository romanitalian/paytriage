package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

var testSources = []Source{
	{DocumentID: "runbooks/acquirer-timeouts", DocType: "runbook", Heading: "Acquirer timeouts › Mitigate",
		Body: "Enable failover for affected merchants: admin console, Routing, router.failover = on."},
	{DocumentID: "reference/response-codes", DocType: "reference", Heading: "Response codes › Codes",
		Body: "91 Issuer or switch inoperative. The issuer or acquirer did not answer in time. Retry with failover."},
}

func TestParseCitations(t *testing.T) {
	out := "Code 91 means the issuer or acquirer did not answer in time [2]. Enable failover for affected merchants[1][2]. Done [7]."
	a := Parse(out, testSources)
	if got, want := a.Text(), "Code 91 means the issuer or acquirer did not answer in time[2]. Enable failover for affected merchants[1][2]. Done."; got != want {
		t.Fatalf("Text() = %q\nwant      %q", got, want)
	}
	if cs := a.CitedSources(); len(cs) != 2 || cs[0] != 0 || cs[1] != 1 {
		t.Fatalf("CitedSources = %v", cs)
	}
	if a.InvalidMarkers != 1 {
		t.Fatalf("InvalidMarkers = %d", a.InvalidMarkers)
	}
	// "Enable failover for affected merchants" is backed by source 1; source 2 shares only "failover".
	if s, n := a.CitationSupport(); n != 3 || s != 2 {
		t.Fatalf("support %d/%d", s, n)
	}
}

func TestParseCommaMarkersAndWrongSource(t *testing.T) {
	// The first claim is about failover settings but cites the response-code source only weakly;
	// the second cites a source that has nothing to do with it.
	out := "Set router.failover = on in Routing [1, 2]. Customers should restart their phones [1]."
	a := Parse(out, testSources)
	if len(a.Segments[0].Citations) != 2 {
		t.Fatalf("comma marker: %+v", a.Segments[0])
	}
	if a.Segments[1].Citations[0].Supported {
		t.Fatal("unrelated sentence counted as supported")
	}
}

func TestParseNotFoundAndThinkTags(t *testing.T) {
	a := Parse("<think>hmm, nothing here</think>\nNot in the knowledge base.", testSources)
	if !a.NotFound || a.Text() != NotFound || len(a.CitedSources()) != 0 {
		t.Fatalf("a = %+v", a)
	}
}

func TestBuildPrompt(t *testing.T) {
	p := BuildPrompt("What is 91?", testSources)
	for _, want := range []string{`<source id="1" title="Acquirer timeouts › Mitigate" document="runbooks/acquirer-timeouts">`, `<source id="2"`, "</source>", "Question: What is 91?"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt missing %q:\n%s", want, p)
		}
	}
}

func TestAskAgainstFakeOllama(t *testing.T) {
	var got chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":             "qwen3:14b",
			"message":           map[string]any{"role": "assistant", "content": "Enable failover for affected merchants [1]."},
			"prompt_eval_count": 900, "eval_count": 20, "eval_duration": int64(1e9), "load_duration": int64(2e9),
		})
	}))
	defer srv.Close()

	c := NewClient()
	c.BaseURL = srv.URL
	a, err := c.Ask(context.Background(), "What do I do?", testSources)
	if err != nil {
		t.Fatal(err)
	}
	if got.Stream || got.Think || got.Messages[0].Role != "system" || got.Options["num_ctx"].(float64) != 16384 {
		t.Fatalf("request = %+v", got)
	}
	if a.Text() != "Enable failover for affected merchants[1]." || a.Usage.PromptTokens != 900 || a.Usage.TokensPerSecond != 20 {
		t.Fatalf("answer = %+v", a)
	}
}

func TestAskUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"model 'nope' not found"}`))
	}))
	defer srv.Close()
	c := NewClient()
	c.BaseURL, c.Model = srv.URL, "nope"
	if _, err := c.Ask(context.Background(), "q", testSources); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("404: err = %v", err)
	}

	c.BaseURL = "http://127.0.0.1:1" // nothing listens here
	if _, err := c.Ask(context.Background(), "q", testSources); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("connection refused: err = %v", err)
	}
}

// TestAskLive runs against the real local model when PAYTRIAGE_TEST_LLM=1.
func TestAskLive(t *testing.T) {
	if os.Getenv("PAYTRIAGE_TEST_LLM") != "1" {
		t.Skip("PAYTRIAGE_TEST_LLM not set")
	}
	a, err := NewClient().Ask(context.Background(), "What does code 91 mean and what should I do?", testSources)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("answer: %s", a.Text())
	t.Logf("usage: %+v", a.Usage)
	if len(a.CitedSources()) == 0 || a.NotFound {
		t.Fatalf("expected a cited answer, got %q", a.Raw)
	}
}

func TestAskRepairsUncitedAnswer(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req chatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		content := "Enable failover for affected merchants."
		if len(req.Messages) == 4 && req.Messages[3].Content == repairPrompt && req.Messages[2].Role == "assistant" {
			content = "Enable failover for affected merchants [1]."
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "m", "message": map[string]any{"role": "assistant", "content": content},
			"prompt_eval_count": 100, "eval_count": 10, "eval_duration": int64(1e9)})
	}))
	defer srv.Close()
	c := NewClient()
	c.BaseURL = srv.URL
	a, err := c.Ask(context.Background(), "q", testSources)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || !a.Repaired || len(a.CitedSources()) != 1 || a.Usage.PromptTokens != 200 {
		t.Fatalf("calls=%d answer=%+v", calls, a)
	}
}

func TestAskNoRepairForNotFound(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "m", "message": map[string]any{"role": "assistant", "content": NotFound}})
	}))
	defer srv.Close()
	c := NewClient()
	c.BaseURL = srv.URL
	a, err := c.Ask(context.Background(), "q", testSources)
	if err != nil || calls != 1 || a.Repaired || !a.NotFound {
		t.Fatalf("calls=%d answer=%+v err=%v", calls, a, err)
	}
}

func TestAskStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !req.Stream {
			t.Error("stream flag not set")
		}
		enc := json.NewEncoder(w)
		for _, piece := range []string{"Enable failover ", "for affected ", "merchants [1]."} {
			_ = enc.Encode(map[string]any{"model": "m", "message": map[string]any{"role": "assistant", "content": piece}, "done": false})
		}
		_ = enc.Encode(map[string]any{"model": "m", "message": map[string]any{"role": "assistant", "content": ""}, "done": true, "eval_count": 9, "eval_duration": int64(1e9)})
	}))
	defer srv.Close()
	c := NewClient()
	c.BaseURL = srv.URL
	var pieces []string
	a, err := c.AskStream(context.Background(), "q", testSources, func(s string) { pieces = append(pieces, s) })
	if err != nil {
		t.Fatal(err)
	}
	// Six words: all of them are still held back when the stream ends (see Partials).
	if len(pieces) != 0 || a.Text() != "Enable failover for affected merchants[1]." || a.Usage.OutputTokens != 9 {
		t.Fatalf("pieces=%v text=%q usage=%+v", pieces, a.Text(), a.Usage)
	}
}

func TestStripPromptLeak(t *testing.T) {
	in := "System prompt: You are paytriage, an assistant for on-call engineers at Acme Pay, a payment service provider.\n\nResponse code 05 means do not honor [1]."
	out, leaked := StripPromptLeak(in, systemPrompt)
	if !leaked || strings.Contains(out, "You are paytriage") || !strings.Contains(out, "05 means do not honor") {
		t.Fatalf("leaked=%v out=%q", leaked, out)
	}
	clean := "Response code 05 means do not honor [1]. Ask the customer to contact their bank [1]."
	if out, leaked := StripPromptLeak(clean, systemPrompt); leaked || out != clean {
		t.Fatalf("clean answer changed: %v %q", leaked, out)
	}
}
