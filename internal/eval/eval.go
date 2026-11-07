// Package eval runs a question set through the assistant and scores retrieval and citations.
// M1: recall@k, MRR, cited-the-right-document, lexical citation support, correct "not in the knowledge base",
// latency. M2 adds a local LLM judge (answer correctness, citation precision) and the full golden set.
package eval

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/llm"
)

// Case is one question.
type Case struct {
	ID         string   `yaml:"id" json:"id"`
	Question   string   `yaml:"question" json:"question"`
	ExpectDocs []string `yaml:"expect_docs" json:"expect_docs"`
}

// Answerable reports whether the corpus is expected to contain the answer.
func (c Case) Answerable() bool { return len(c.ExpectDocs) > 0 }

// Load reads a YAML case file.
func Load(path string) ([]Case, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path comes from the operator's command line
	if err != nil {
		return nil, err
	}
	var f struct {
		Cases []Case `yaml:"cases"`
	}
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, c := range f.Cases {
		if c.ID == "" || strings.TrimSpace(c.Question) == "" {
			return nil, fmt.Errorf("%s: every case needs id and question", path)
		}
		if seen[c.ID] {
			return nil, fmt.Errorf("%s: duplicate id %q", path, c.ID)
		}
		seen[c.ID] = true
	}
	return f.Cases, nil
}

// CaseResult is the outcome of one case.
type CaseResult struct {
	Case
	Rank       int      `json:"rank"`        // 1-based rank of the first expected document; 0 = not retrieved
	CitedDocs  []string `json:"cited_docs"`  // documents the answer cites
	CitedRight bool     `json:"cited_right"` // cites at least one expected document
	NotFound   bool     `json:"not_found"`
	Pass       bool     `json:"pass"`
	Answer     string   `json:"answer,omitempty"`
	Supported  int      `json:"citations_supported"` // citations whose sentence overlaps the cited source
	Citations  int      `json:"citations"`
	Invalid    int      `json:"invalid_markers"` // [n] pointing at no source
	Repaired   bool     `json:"repaired"`        // needed a citation repair round
	Tokens     int      `json:"tokens"`          // prompt + output
	LatencyMS  int64    `json:"latency_ms"`
	Error      string   `json:"error,omitempty"`
}

// Summary aggregates a run.
type Summary struct {
	Cases          int     `json:"cases"`
	Passed         int     `json:"passed"`
	RecallAtK      float64 `json:"recall_at_k"`
	K              int     `json:"k"`
	MRR            float64 `json:"mrr"`
	CitedRightRate float64 `json:"cited_right_rate"` // answerable cases; LLM runs only
	DontKnowRate   float64 `json:"dont_know_rate"`   // unanswerable cases answered "not in the KB"; LLM runs only
	FalseDontKnow  int     `json:"false_dont_know"`  // answerable cases answered "not in the KB"
	SupportRate    float64 `json:"citation_support_rate"`
	InvalidMarkers int     `json:"invalid_markers"`
	Repaired       int     `json:"repaired"`
	Tokens         int     `json:"tokens"`
	P50LatencyMS   int64   `json:"p50_latency_ms"`
	P95LatencyMS   int64   `json:"p95_latency_ms"`
	RetrieveOnly   bool    `json:"retrieve_only"`
}

// Run executes every case (retrieve-only when a has no LLM). It stops early and returns
// llm.ErrUnavailable when the local model can't be reached: every remaining case would fail the same way.
func Run(ctx context.Context, a *assist.Assistant, cases []Case, k int) ([]CaseResult, Summary, error) {
	retrieveOnly := a.LLM == nil
	results := make([]CaseResult, 0, len(cases))
	for _, c := range cases {
		r, err := runOne(ctx, a, c, retrieveOnly)
		if errors.Is(err, llm.ErrUnavailable) || ctx.Err() != nil {
			return results, Summarize(results, k, retrieveOnly), errors.Join(err, ctx.Err())
		}
		results = append(results, r)
	}
	return results, Summarize(results, k, retrieveOnly), nil
}

func runOne(ctx context.Context, a *assist.Assistant, c Case, retrieveOnly bool) (CaseResult, error) {
	r := CaseResult{Case: c}
	res, err := a.Ask(ctx, c.Question)
	// Retrieval results are kept even when generation failed.
	for i, h := range res.Hits {
		if slices.Contains(c.ExpectDocs, h.DocumentID) {
			r.Rank = i + 1
			break
		}
	}
	if err != nil {
		r.Error = err.Error()
		return r, err
	}
	r.NotFound = res.Answer.NotFound
	r.Answer = res.Text
	r.Supported, r.Citations = res.Answer.CitationSupport()
	r.Invalid = res.Answer.InvalidMarkers
	r.Repaired = res.Answer.Repaired
	r.Tokens = res.Answer.Usage.PromptTokens + res.Answer.Usage.OutputTokens
	r.LatencyMS = (res.Retrieval + res.Generation).Milliseconds()
	for _, i := range res.Answer.CitedSources() {
		doc := res.Hits[i].DocumentID
		if !slices.Contains(r.CitedDocs, doc) {
			r.CitedDocs = append(r.CitedDocs, doc)
		}
		if slices.Contains(c.ExpectDocs, doc) {
			r.CitedRight = true
		}
	}

	switch {
	case retrieveOnly && c.Answerable():
		r.Pass = r.Rank > 0
	case retrieveOnly:
		r.Pass = true // retrieval always returns something; only the LLM can say "don't know"
	case c.Answerable():
		r.Pass = r.Rank > 0 && r.CitedRight && !r.NotFound
	default:
		r.Pass = r.NotFound && len(r.CitedDocs) == 0
	}
	return r, nil
}

// Summarize computes the metrics over results.
func Summarize(results []CaseResult, k int, retrieveOnly bool) Summary {
	s := Summary{Cases: len(results), K: k, RetrieveOnly: retrieveOnly}
	var answerable, unanswerable, retrieved, citedRight, dontKnow, supported, cited int
	var rr float64
	var lat []int64
	for _, r := range results {
		s.Tokens += r.Tokens
		s.InvalidMarkers += r.Invalid
		if r.Repaired {
			s.Repaired++
		}
		supported += r.Supported
		cited += r.Citations
		lat = append(lat, r.LatencyMS)
		if r.Pass {
			s.Passed++
		}
		if r.Answerable() {
			answerable++
			if r.Rank > 0 {
				retrieved++
				rr += 1 / float64(r.Rank)
			}
			if r.CitedRight {
				citedRight++
			}
			if r.NotFound {
				s.FalseDontKnow++
			}
		} else {
			unanswerable++
			if r.NotFound {
				dontKnow++
			}
		}
	}
	if answerable > 0 {
		s.RecallAtK = float64(retrieved) / float64(answerable)
		s.MRR = rr / float64(answerable)
		if !retrieveOnly {
			s.CitedRightRate = float64(citedRight) / float64(answerable)
		}
	}
	if unanswerable > 0 && !retrieveOnly {
		s.DontKnowRate = float64(dontKnow) / float64(unanswerable)
	}
	if cited > 0 {
		s.SupportRate = float64(supported) / float64(cited)
	}
	s.P50LatencyMS, s.P95LatencyMS = percentile(lat, 50), percentile(lat, 95)
	return s
}

// percentile uses the nearest-rank method.
func percentile(v []int64, p int) int64 {
	if len(v) == 0 {
		return 0
	}
	sorted := slices.Clone(v)
	slices.Sort(sorted)
	rank := (p*len(sorted) + 99) / 100
	return sorted[max(rank-1, 0)]
}

// Markdown renders a report.
func Markdown(results []CaseResult, s Summary) string {
	var b strings.Builder
	mode := "full (retrieval + local LLM)"
	if s.RetrieveOnly {
		mode = "retrieval only"
	}
	fmt.Fprintf(&b, "## Eval: %d/%d passed — %s\n\n", s.Passed, s.Cases, mode)
	fmt.Fprintf(&b, "| Metric | Value |\n|---|---|\n")
	fmt.Fprintf(&b, "| recall@%d | %.2f |\n| MRR | %.2f |\n", s.K, s.RecallAtK, s.MRR)
	if !s.RetrieveOnly {
		fmt.Fprintf(&b, "| cites an expected doc | %.2f |\n| correct \"not in the KB\" | %.2f |\n", s.CitedRightRate, s.DontKnowRate)
		fmt.Fprintf(&b, "| false \"not in the KB\" | %d |\n", s.FalseDontKnow)
		fmt.Fprintf(&b, "| citation support (lexical) | %.2f |\n| invalid [n] markers | %d |\n| citation repairs | %d |\n", s.SupportRate, s.InvalidMarkers, s.Repaired)
		fmt.Fprintf(&b, "| latency p50 / p95 | %.1f s / %.1f s |\n| tokens | %d |\n", float64(s.P50LatencyMS)/1000, float64(s.P95LatencyMS)/1000, s.Tokens)
	}
	b.WriteString("\n| Case | Pass | Rank | Cited | Note |\n|---|---|---|---|---|\n")
	for _, r := range results {
		note := ""
		switch {
		case r.Error != "":
			note = "error: " + strings.SplitN(r.Error, "\n", 2)[0]
		case r.NotFound:
			note = "not in KB"
		case r.Repaired:
			note = "citations repaired"
		}
		pass := "✗"
		if r.Pass {
			pass = "✓"
		}
		rank := "–"
		if r.Rank > 0 {
			rank = fmt.Sprint(r.Rank)
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", r.ID, pass, rank, strings.Join(r.CitedDocs, ", "), note)
	}
	return b.String()
}
