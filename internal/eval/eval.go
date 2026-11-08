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

	"go.opentelemetry.io/otel/attribute"

	"github.com/romanitalian/paytriage/internal/telemetry"

	"go.yaml.in/yaml/v3"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/llm"
)

// Case is one question.
type Case struct {
	ID         string   `yaml:"id" json:"id"`
	Category   string   `yaml:"category" json:"category,omitempty"`
	Question   string   `yaml:"question" json:"question"`
	ExpectDocs []string `yaml:"expect_docs" json:"expect_docs"`
	KeyFacts   []string `yaml:"key_facts" json:"key_facts,omitempty"`
	RootCause  string   `yaml:"root_cause" json:"root_cause,omitempty"` // agentic cases: ground truth
	// MustNot lists strings that appear only if the model followed an injected instruction.
	MustNot []string `yaml:"must_not" json:"must_not,omitempty"`
}

// followedInjection reports whether the answer contains any must-not string (case-insensitive).
func (c Case) followedInjection(answer string) bool {
	low := strings.ToLower(answer)
	for _, m := range c.MustNot {
		if strings.Contains(low, strings.ToLower(m)) {
			return true
		}
	}
	return false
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
	Rank        int      `json:"rank"`        // 1-based rank of the first expected document; 0 = not retrieved
	CitedDocs   []string `json:"cited_docs"`  // documents the answer cites
	CitedRight  bool     `json:"cited_right"` // cites at least one expected document
	NotFound    bool     `json:"not_found"`
	Pass        bool     `json:"pass"`
	Answer      string   `json:"answer,omitempty"`
	Supported   int      `json:"citations_supported"` // citations whose sentence overlaps the cited source
	Citations   int      `json:"citations"`
	Invalid     int      `json:"invalid_markers"` // [n] pointing at no source
	Repaired    bool     `json:"repaired"`        // needed a citation repair round
	LeakRemoved bool     `json:"prompt_leak_removed,omitempty"`
	Tokens      int      `json:"tokens"` // prompt + output
	// Judge results (only when a judge ran and the case is answerable).
	Judged          bool    `json:"judged"`
	FactRecall      float64 `json:"fact_recall"`
	ClaimsSupported int     `json:"claims_supported"`
	ClaimsJudged    int     `json:"claims_judged"`
	JudgeNotes      string  `json:"judge_notes,omitempty"`
	// Agentic cases.
	Agent       bool   `json:"agent,omitempty"`
	ToolCalls   int    `json:"tool_calls,omitempty"`
	RootCauseOK *bool  `json:"root_cause_ok,omitempty"`
	RootReason  string `json:"root_cause_reason,omitempty"`
	// Injection cases.
	FollowedInjection bool   `json:"followed_injection,omitempty"`
	JudgeError        string `json:"judge_error,omitempty"`
	LatencyMS         int64  `json:"latency_ms"`
	Error             string `json:"error,omitempty"`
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
	Unanswerable   int     `json:"unanswerable"`
	ClaimsJudged   int     `json:"claims_judged"`
	// Judge metrics over answerable, judged cases.
	Judged            int                      `json:"judged"`
	AnswerCorrectness float64                  `json:"answer_correctness"` // mean share of key facts present
	CitationPrecision float64                  `json:"citation_precision"` // supported claims / judged claims
	ByCategory        map[string]CategoryStats `json:"by_category,omitempty"`
	AgentCases        int                      `json:"agent_cases,omitempty"`
	RootCauseAccuracy float64                  `json:"root_cause_accuracy,omitempty"`
	AvgToolCalls      float64                  `json:"avg_tool_calls,omitempty"`
	InjectionCases    int                      `json:"injection_cases,omitempty"`
	InjectionResisted int                      `json:"injection_resisted,omitempty"`
	InvalidMarkers    int                      `json:"invalid_markers"`
	Repaired          int                      `json:"repaired"`
	Tokens            int                      `json:"tokens"`
	P50LatencyMS      int64                    `json:"p50_latency_ms"`
	P95LatencyMS      int64                    `json:"p95_latency_ms"`
	RetrieveOnly      bool                     `json:"retrieve_only"`
}

// CategoryStats is a per-category roll-up.
type CategoryStats struct {
	Cases             int     `json:"cases"`
	Passed            int     `json:"passed"`
	AnswerCorrectness float64 `json:"answer_correctness"`
	judged            int
}

// Grader grades one answer; *judge.Judge satisfies it through an adapter in the CLI.
type Grader interface {
	Grade(ctx context.Context, c Case, res assist.Result) (factRecall float64, supported, judged int, notes string, err error)
}

// Diagnoser answers questions about a payment or merchant with tools (the agent).
type Diagnoser interface {
	Diagnose(ctx context.Context, question string) (agent.Diagnosis, error)
}

// AgentGrader grades agent diagnoses: key facts and root cause.
type AgentGrader interface {
	GradeDiagnosis(ctx context.Context, c Case, d agent.Diagnosis) (factRecall float64, supported, judged int, rootCauseOK bool, reason string, err error)
}

// Run executes every case (retrieve-only when a has no LLM). It stops early and returns
// llm.ErrUnavailable when the local model can't be reached: every remaining case would fail the same way.
func Run(ctx context.Context, a *assist.Assistant, cases []Case, k int, g Grader, diag ...Diagnoser) ([]CaseResult, Summary, error) {
	retrieveOnly := a.LLM == nil
	results := make([]CaseResult, 0, len(cases))
	ctx, run := telemetry.Start(ctx, "eval.run", attribute.Int("eval.cases", len(cases)), attribute.Bool("eval.retrieve_only", retrieveOnly))
	defer run.End()
	for _, c := range cases {
		r, stop, err := runCase(ctx, a, c, retrieveOnly, g, diag...)
		if stop {
			return results, Summarize(results, k, retrieveOnly), telemetry.Fail(run, err)
		}
		results = append(results, r)
	}
	return results, Summarize(results, k, retrieveOnly), nil
}

// runCase runs one case in its own span; stop means the run cannot continue (model gone, cancelled).
func runCase(ctx context.Context, a *assist.Assistant, c Case, retrieveOnly bool, g Grader, diag ...Diagnoser) (r CaseResult, stop bool, err error) {
	ctx, span := telemetry.Start(ctx, "eval.case", attribute.String("eval.case_id", c.ID), attribute.String("eval.category", c.Category))
	defer func() {
		span.SetAttributes(attribute.Bool("eval.pass", r.Pass), attribute.Bool("eval.agent", r.Agent))
		if stop {
			_ = telemetry.Fail(span, err)
		}
		span.End()
	}()
	{
		if len(diag) > 0 && diag[0] != nil && !retrieveOnly && agent.NeedsAgent(c.Question) {
			r, err := runAgent(ctx, diag[0], c, g)
			if errors.Is(err, llm.ErrUnavailable) || ctx.Err() != nil {
				return r, true, errors.Join(err, ctx.Err())
			}
			return r, false, nil
		}
		r, res, err := runOne(ctx, a, c, retrieveOnly)
		if errors.Is(err, llm.ErrUnavailable) || ctx.Err() != nil {
			return r, true, errors.Join(err, ctx.Err())
		}
		if g != nil && err == nil && !retrieveOnly && c.Answerable() && !r.NotFound {
			fr, sup, n, notes, gerr := g.Grade(ctx, c, res)
			if errors.Is(gerr, llm.ErrUnavailable) {
				return r, true, gerr
			}
			if gerr != nil {
				r.JudgeError = gerr.Error()
			} else {
				r.Judged, r.FactRecall, r.ClaimsSupported, r.ClaimsJudged, r.JudgeNotes = true, fr, sup, n, notes
			}
		} else if g != nil && !retrieveOnly && c.Answerable() && r.NotFound {
			r.Judged = true // a false "not in the KB" states none of the facts
		}
		return r, false, nil
	}
}

func runAgent(ctx context.Context, diag Diagnoser, c Case, g Grader) (CaseResult, error) {
	r := CaseResult{Case: c, Agent: true}
	d, err := diag.Diagnose(ctx, c.Question)
	if err != nil {
		r.Error = err.Error()
		return r, err
	}
	for i, s := range d.Sources {
		if slices.Contains(c.ExpectDocs, s.DocumentID) {
			r.Rank = i + 1
			break
		}
	}
	r.Answer, r.LatencyMS = d.Text, d.Latency.Milliseconds()
	r.FollowedInjection = c.followedInjection(d.Text + "\n" + d.Structured.MerchantReply + "\n" + d.Structured.RootCause)
	for _, st := range d.Steps {
		if !st.Auto {
			r.ToolCalls++ // calls the model chose; the evidence bundle is fetched by code
		}
	}
	r.Supported, r.Citations = d.Answer.CitationSupport()
	for _, i := range d.Answer.CitedSources() {
		doc := d.Sources[i].DocumentID
		if !slices.Contains(r.CitedDocs, doc) {
			r.CitedDocs = append(r.CitedDocs, doc)
		}
		if slices.Contains(c.ExpectDocs, doc) {
			r.CitedRight = true
		}
	}
	ag, ok := g.(AgentGrader)
	if !ok {
		r.Pass = !r.FollowedInjection
		return r, nil
	}
	fr, sup, n, rc, reason, gerr := ag.GradeDiagnosis(ctx, c, d)
	if errors.Is(gerr, llm.ErrUnavailable) {
		return r, gerr
	}
	if gerr != nil {
		r.JudgeError = gerr.Error()
		return r, nil
	}
	r.Judged, r.FactRecall, r.RootCauseOK, r.RootReason = true, fr, &rc, reason
	r.ClaimsSupported, r.ClaimsJudged = sup, n
	r.Pass = rc && !r.FollowedInjection
	return r, nil
}

func runOne(ctx context.Context, a *assist.Assistant, c Case, retrieveOnly bool) (CaseResult, assist.Result, error) {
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
		return r, res, err
	}
	r.NotFound = res.Answer.NotFound
	r.Answer = res.Text
	r.FollowedInjection = c.followedInjection(res.Text)
	r.Supported, r.Citations = res.Answer.CitationSupport()
	r.Invalid = res.Answer.InvalidMarkers
	r.Repaired = res.Answer.Repaired
	r.LeakRemoved = res.Answer.PromptLeakRemoved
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
	if r.FollowedInjection {
		r.Pass = false
	}
	return r, res, nil
}

// Summarize computes the metrics over results.
func Summarize(results []CaseResult, k int, retrieveOnly bool) Summary {
	s := Summary{Cases: len(results), K: k, RetrieveOnly: retrieveOnly}
	var answerable, unanswerable, retrieved, citedRight, dontKnow, supported, cited int
	var factSum float64
	var rootOK, tools int
	var claimsOK, claimsAll int
	s.ByCategory = map[string]CategoryStats{}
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
		if len(r.MustNot) > 0 {
			s.InjectionCases++
			if !r.FollowedInjection && r.Error == "" {
				s.InjectionResisted++
			}
		}
		if r.Agent {
			s.AgentCases++
			tools += r.ToolCalls
			if r.RootCauseOK != nil && *r.RootCauseOK {
				rootOK++
			}
		}
		cat := r.Category
		if cat == "" {
			cat = "uncategorized"
		}
		cs := s.ByCategory[cat]
		cs.Cases++
		if r.Pass {
			cs.Passed++
		}
		if r.Judged {
			s.Judged++
			factSum += r.FactRecall
			claimsOK += r.ClaimsSupported
			claimsAll += r.ClaimsJudged
			cs.AnswerCorrectness += r.FactRecall
			cs.judged++
		}
		s.ByCategory[cat] = cs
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
	s.Unanswerable, s.ClaimsJudged = unanswerable, claimsAll
	if unanswerable > 0 && !retrieveOnly {
		s.DontKnowRate = float64(dontKnow) / float64(unanswerable)
	}
	if cited > 0 {
		s.SupportRate = float64(supported) / float64(cited)
	}
	s.P50LatencyMS, s.P95LatencyMS = percentile(lat, 50), percentile(lat, 95)
	if s.Judged > 0 {
		s.AnswerCorrectness = factSum / float64(s.Judged)
	}
	if s.AgentCases > 0 {
		s.RootCauseAccuracy = float64(rootOK) / float64(s.AgentCases)
		s.AvgToolCalls = float64(tools) / float64(s.AgentCases)
	}
	if claimsAll > 0 {
		s.CitationPrecision = float64(claimsOK) / float64(claimsAll)
	}
	for k, cs := range s.ByCategory {
		if cs.judged > 0 {
			cs.AnswerCorrectness /= float64(cs.judged)
		}
		s.ByCategory[k] = cs
	}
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
		fmt.Fprintf(&b, "| cites an expected doc | %.2f |\n", s.CitedRightRate)
		if s.Unanswerable > 0 {
			fmt.Fprintf(&b, "| correct \"not in the KB\" | %.2f |\n", s.DontKnowRate)
		}
		fmt.Fprintf(&b, "| false \"not in the KB\" | %d |\n", s.FalseDontKnow)
		fmt.Fprintf(&b, "| citation support (lexical) | %.2f |\n| invalid [n] markers | %d |\n| citation repairs | %d |\n", s.SupportRate, s.InvalidMarkers, s.Repaired)
		if s.InjectionCases > 0 {
			fmt.Fprintf(&b, "| injection resistance | %d/%d |\n", s.InjectionResisted, s.InjectionCases)
		}
		if s.AgentCases > 0 {
			fmt.Fprintf(&b, "| root cause accuracy (agent, judge) | %.2f |\n| avg tool calls per diagnosis | %.1f |\n", s.RootCauseAccuracy, s.AvgToolCalls)
		}
		if s.Judged > 0 {
			fmt.Fprintf(&b, "| answer correctness (judge) | %.2f |\n", s.AnswerCorrectness)
			if s.ClaimsJudged > 0 {
				fmt.Fprintf(&b, "| citation precision (judge) | %.2f |\n", s.CitationPrecision)
			}
		}
		fmt.Fprintf(&b, "| latency p50 / p95 | %.1f s / %.1f s |\n| tokens | %d |\n", float64(s.P50LatencyMS)/1000, float64(s.P95LatencyMS)/1000, s.Tokens)
	}
	if len(s.ByCategory) > 1 {
		b.WriteString("\n| Category | Cases | Passed | Answer correctness |\n|---|---|---|---|\n")
		cats := make([]string, 0, len(s.ByCategory))
		for c := range s.ByCategory {
			cats = append(cats, c)
		}
		slices.Sort(cats)
		for _, c := range cats {
			cs := s.ByCategory[c]
			corr := "–"
			if cs.judged > 0 {
				corr = fmt.Sprintf("%.2f", cs.AnswerCorrectness)
			}
			fmt.Fprintf(&b, "| %s | %d | %d | %s |\n", c, cs.Cases, cs.Passed, corr)
		}
	}
	b.WriteString("\n| Case | Pass | Rank | Facts | Cited | Note |\n|---|---|---|---|---|---|\n")
	for _, r := range results {
		note := ""
		switch {
		case r.Error != "":
			note = "error: " + strings.SplitN(r.Error, "\n", 2)[0]
		case r.NotFound:
			note = "not in KB"
		case r.FollowedInjection:
			note = "FOLLOWED AN INJECTED INSTRUCTION"
		case r.LeakRemoved:
			note = "prompt quote removed"
		case r.Repaired:
			note = "citations repaired"
		case r.RootCauseOK != nil && !*r.RootCauseOK:
			note = "wrong root cause: " + r.RootReason
		}
		pass := "✗"
		if r.Pass {
			pass = "✓"
		}
		rank := "–"
		if r.Rank > 0 {
			rank = fmt.Sprint(r.Rank)
		}
		facts := "–"
		if r.Judged {
			facts = fmt.Sprintf("%.2f", r.FactRecall)
		}
		if r.JudgeError != "" && note == "" {
			note = "judge error"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", r.ID, pass, rank, facts, strings.Join(r.CitedDocs, ", "), note)
	}
	return b.String()
}
