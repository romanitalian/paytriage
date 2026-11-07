package assist

import (
	"context"
	"strings"
	"testing"

	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/redact"
	"github.com/romanitalian/paytriage/internal/store"
)

type fakeRetriever struct {
	hits      []store.Hit
	lastQuery string
}

func (f *fakeRetriever) Retrieve(_ context.Context, q string) ([]store.Hit, error) {
	f.lastQuery = q
	return f.hits, nil
}

type fakeLLM struct {
	question string
	sources  []llm.Source
}

func (f *fakeLLM) Ask(_ context.Context, q string, s []llm.Source) (llm.Answer, error) {
	f.question, f.sources = q, s
	return llm.Answer{Segments: []llm.Segment{
		{Text: "Refund the second charge on <PAN_1>", Citations: []llm.Citation{{Source: 0}}},
		{Text: " and email <EMAIL_1>."},
	}}, nil
}

func TestAskRedactsEverythingSentOut(t *testing.T) {
	ret := &fakeRetriever{hits: []store.Hit{{
		DocumentID: "runbooks/duplicate-charges", DocType: "runbook", Heading: "Duplicates",
		Body: "Example: card 5555 5555 5555 4444 was charged twice.",
	}}}
	gen := &fakeLLM{}
	var prompts []string
	a := &Assistant{Retriever: ret, LLM: gen, OnPrompt: func(q string, ss []llm.Source) {
		prompts = append(prompts, q)
		for _, s := range ss {
			prompts = append(prompts, s.Heading, s.Body)
		}
	}}

	res, err := a.Ask(context.Background(), "Customer jane@example.com says card 4111 1111 1111 1111 was charged twice")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range append(prompts, ret.lastQuery, gen.question) {
		if redact.ContainsPAN(p) || strings.Contains(p, "jane@") {
			t.Fatalf("sensitive data left the process: %q", p)
		}
	}
	if !strings.Contains(gen.question, "<PAN_1>") || !strings.Contains(gen.sources[0].Body, "<PAN_2>") {
		t.Fatalf("tokens missing: %q / %q", gen.question, gen.sources[0].Body)
	}
	want := "Refund the second charge on 4111 •••• •••• 1111[1] and email jane@example.com."
	if res.Text != want {
		t.Fatalf("Text = %q, want %q", res.Text, want)
	}
	if res.Redacted[redact.KindPAN] != 2 || res.Redacted[redact.KindEmail] != 1 {
		t.Fatalf("Redacted = %v", res.Redacted)
	}
}

func TestAskNoHitsSkipsLLM(t *testing.T) {
	gen := &fakeLLM{}
	res, err := (&Assistant{Retriever: &fakeRetriever{}, LLM: gen}).Ask(context.Background(), "anything")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Answer.NotFound || gen.question != "" {
		t.Fatalf("LLM called or NotFound unset: %+v", res)
	}
}

func TestRetrieveOnly(t *testing.T) {
	ret := &fakeRetriever{hits: []store.Hit{{DocumentID: "x"}}}
	res, err := (&Assistant{Retriever: ret}).Ask(context.Background(), "q")
	if err != nil || len(res.Hits) != 1 || res.Text != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}
