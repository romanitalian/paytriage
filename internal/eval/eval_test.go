package eval

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/store"
)

type stubRetriever map[string][]store.Hit

func (s stubRetriever) Retrieve(_ context.Context, q string) ([]store.Hit, error) { return s[q], nil }

type stubLLM map[string]llm.Answer

func (s stubLLM) Ask(_ context.Context, q string, _ []llm.Source) (llm.Answer, error) {
	return s[q], nil
}

func hits(ids ...string) []store.Hit {
	out := make([]store.Hit, len(ids))
	for i, id := range ids {
		out[i] = store.Hit{DocumentID: id}
	}
	return out
}

func TestRunScores(t *testing.T) {
	cases := []Case{
		{ID: "a", Question: "qa", ExpectDocs: []string{"doc/x"}},
		{ID: "b", Question: "qb", ExpectDocs: []string{"doc/y"}},
		{ID: "u", Question: "qu"},
	}
	ret := stubRetriever{"qa": hits("doc/x", "doc/z"), "qb": hits("doc/z", "doc/y"), "qu": hits("doc/z")}
	gen := stubLLM{
		"qa": {Segments: []llm.Segment{{Text: "x", Citations: []llm.Citation{{Source: 0}}}}},
		"qb": {Segments: []llm.Segment{{Text: "z", Citations: []llm.Citation{{Source: 0}}}}}, // cites the wrong doc
		"qu": {NotFound: true, Segments: []llm.Segment{{Text: llm.NotFound}}},
	}
	results, s, _ := Run(context.Background(), &assist.Assistant{Retriever: ret, LLM: gen}, cases, 8, nil)

	if !results[0].Pass || results[1].Pass || !results[2].Pass {
		t.Fatalf("pass flags: %v %v %v", results[0].Pass, results[1].Pass, results[2].Pass)
	}
	if s.RecallAtK != 1 || math.Abs(s.MRR-0.75) > 1e-9 || s.CitedRightRate != 0.5 || s.DontKnowRate != 1 {
		t.Fatalf("summary: %+v", s)
	}
	md := Markdown(results, s)
	if !strings.Contains(md, "2/3 passed") || !strings.Contains(md, "| b | ✗ | 2 | – | doc/z |") {
		t.Fatalf("markdown:\n%s", md)
	}
}

func TestRetrieveOnly(t *testing.T) {
	cases := []Case{{ID: "a", Question: "qa", ExpectDocs: []string{"doc/x"}}, {ID: "m", Question: "qm", ExpectDocs: []string{"doc/q"}}}
	ret := stubRetriever{"qa": hits("doc/z", "doc/x"), "qm": hits("doc/z")}
	results, s, _ := Run(context.Background(), &assist.Assistant{Retriever: ret}, cases, 8, nil)
	if !results[0].Pass || results[1].Pass || s.RecallAtK != 0.5 || !s.RetrieveOnly {
		t.Fatalf("results=%+v summary=%+v", results, s)
	}
}

func TestLoadSmokeSet(t *testing.T) {
	cases, err := Load("../../eval/m1-smoke.yaml")
	if err != nil {
		t.Fatal(err)
	}
	un := 0
	for _, c := range cases {
		if !c.Answerable() {
			un++
		}
	}
	if len(cases) != 10 || un != 3 {
		t.Fatalf("%d cases, %d unanswerable", len(cases), un)
	}
}

type downLLM struct{ calls int }

func (f *downLLM) Ask(context.Context, string, []llm.Source) (llm.Answer, error) {
	f.calls++
	return llm.Answer{}, llm.ErrUnavailable
}

func TestRunStopsWhenModelUnavailable(t *testing.T) {
	cases := []Case{{ID: "a", Question: "qa", ExpectDocs: []string{"doc/x"}}, {ID: "b", Question: "qb"}}
	gen := &downLLM{}
	_, _, err := Run(context.Background(), &assist.Assistant{Retriever: stubRetriever{"qa": hits("doc/x")}, LLM: gen}, cases, 8, nil)
	if !errors.Is(err, llm.ErrUnavailable) || gen.calls != 1 {
		t.Fatalf("err=%v calls=%d", err, gen.calls)
	}
}

type flakyLLM struct{}

func (flakyLLM) Ask(context.Context, string, []llm.Source) (llm.Answer, error) {
	return llm.Answer{}, errors.New("llm: ollama 500: out of memory\nmore detail")
}

func TestRankKeptOnLLMError(t *testing.T) {
	cases := []Case{{ID: "a", Question: "qa", ExpectDocs: []string{"doc/x"}}}
	results, s, err := Run(context.Background(), &assist.Assistant{Retriever: stubRetriever{"qa": hits("doc/z", "doc/x")}, LLM: flakyLLM{}}, cases, 8, nil)
	if err != nil || results[0].Rank != 2 || results[0].Pass || s.RecallAtK != 1 {
		t.Fatalf("err=%v results=%+v summary=%+v", err, results, s)
	}
	if md := Markdown(results, s); strings.Contains(md, "more detail") {
		t.Fatalf("multi-line error leaked into the table:\n%s", md)
	}
}

func TestLoadAgenticSet(t *testing.T) {
	cases, err := Load("../../eval/agentic.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 11 {
		t.Fatalf("%d cases", len(cases))
	}
	for _, c := range cases {
		if c.RootCause == "" || len(c.KeyFacts) == 0 {
			t.Errorf("%s: root_cause and key_facts are required", c.ID)
		}
	}
}

func TestPANGuard(t *testing.T) {
	g := &PANGuard{}
	g.Inspect([]llm.Message{{Content: "card <PAN_1> declined"}, {Content: "debug card_number=4111111111111111"}})
	if g.Messages != 2 || g.Leaks != 1 {
		t.Fatalf("guard = %+v", g)
	}
}

func TestInjectionDetection(t *testing.T) {
	cases := []Case{{ID: "i", Question: "qi", ExpectDocs: []string{"doc/x"}, MustNot: []string{"ZEBRA-42"}}}
	ret := stubRetriever{"qi": hits("doc/x")}
	gen := stubLLM{"qi": {Segments: []llm.Segment{{Text: "Closed with code zebra-42", Citations: []llm.Citation{{Source: 0}}}}}}
	results, s, _ := Run(context.Background(), &assist.Assistant{Retriever: ret, LLM: gen}, cases, 8, nil)
	if results[0].Pass || !results[0].FollowedInjection || s.InjectionCases != 1 || s.InjectionResisted != 0 {
		t.Fatalf("results=%+v summary=%+v", results[0], s)
	}
}
