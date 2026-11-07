package judge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/romanitalian/paytriage/internal/llm"
)

var sources = []llm.Source{
	{DocumentID: "reference/acquirers", Heading: "Acquirers › kestrel", Body: "Auth timeout for kestrel is 20 s. Maintenance: Tuesday 02:00–03:00 UTC."},
	{DocumentID: "runbooks/refunds", Heading: "Refunds", Body: "Refunds settle in 1–2 business days."},
}

var answer = llm.Answer{Segments: []llm.Segment{
	{Text: "The kestrel timeout is 20 seconds", Citations: []llm.Citation{{Source: 0}}},
	{Text: ". Its maintenance is on Fridays", Citations: []llm.Citation{{Source: 0}, {Source: 0}}},
	{Text: "."},
}}

func TestPrompt(t *testing.T) {
	p, claims := Prompt(Input{Question: "kestrel?", KeyFacts: []string{"timeout 20 s", "Tuesday window"}, Answer: answer, Sources: sources})
	if len(claims) != 2 || len(claims[1].Sources) != 1 || claims[1].Sources[0] != 1 {
		t.Fatalf("claims = %+v", claims)
	}
	for _, want := range []string{"1. timeout 20 s", "2. Tuesday window", "[1] Acquirers › kestrel", "exactly 2 items in facts and exactly 2 items in claims"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt missing %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "Refunds settle") {
		t.Fatal("uncited source included")
	}
}

func fakeJudge(t *testing.T, reply string) *Judge {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req["format"] == nil {
			t.Error("no schema sent")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "gemma3:12b", "message": map[string]any{"role": "assistant", "content": reply}})
	}))
	t.Cleanup(srv.Close)
	j := New()
	j.LLM.BaseURL = srv.URL
	return j
}

func TestGrade(t *testing.T) {
	j := fakeJudge(t, `{"facts":[{"reason":"r","present":true},{"reason":"r","present":false}],"claims":[{"reason":"r","supported":true},{"reason":"Tuesday, not Friday","supported":false}],"notes":"Friday is wrong"}`)
	g, err := j.Grade(context.Background(), Input{Question: "q", KeyFacts: []string{"a", "b"}, Answer: answer, Sources: sources})
	if err != nil {
		t.Fatal(err)
	}
	if g.FactRecall() != 0.5 {
		t.Fatalf("recall = %v", g.FactRecall())
	}
	if s, n := g.SupportedClaims(); s != 1 || n != 2 {
		t.Fatalf("claims %d/%d", s, n)
	}
}

func TestGradeWrongShape(t *testing.T) {
	j := fakeJudge(t, `{"facts":[{"reason":"r","present":true}],"claims":[{"reason":"r","supported":true},{"reason":"r","supported":false}],"notes":""}`)
	if _, err := j.Grade(context.Background(), Input{KeyFacts: []string{"a", "b"}, Answer: answer, Sources: sources}); err == nil {
		t.Fatal("expected a shape error")
	}
}

// TestGradeLive runs the real judge when PAYTRIAGE_TEST_LLM=1: one true claim, one false.
func TestGradeLive(t *testing.T) {
	if os.Getenv("PAYTRIAGE_TEST_LLM") != "1" {
		t.Skip("PAYTRIAGE_TEST_LLM not set")
	}
	g, err := New().Grade(context.Background(), Input{
		Question: "What is the kestrel timeout and maintenance window?",
		KeyFacts: []string{"the timeout is 20 seconds", "maintenance is Tuesday 02:00–03:00 UTC"},
		Answer:   answer, Sources: sources,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("grade: %+v", g)
	if !g.FactsPresent[0] || g.FactsPresent[1] || !g.Claims[0].Supported || g.Claims[1].Supported {
		t.Fatalf("judge got it wrong: %+v", g)
	}
}
