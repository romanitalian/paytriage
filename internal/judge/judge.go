// Package judge grades answers with a local LLM: are the expected key facts present, and does each
// cited source actually support the claim it is attached to?
//
// The judge runs a different model family than the answering model, so it does not grade its own
// style, and its verdicts are spot-checked by hand (DESIGN §5). It sees the cited source text, not the
// whole corpus, so "supported" means "this source says it", which is what citation precision measures.
package judge

import (
	"context"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"github.com/romanitalian/paytriage/internal/telemetry"

	"github.com/romanitalian/paytriage/internal/llm"
)

// Input is one answer to grade.
type Input struct {
	Question string
	KeyFacts []string
	Answer   llm.Answer
	Sources  []llm.Source // what the answering model saw; Answer citations index into it
}

// Claim is one cited segment of the answer.
type Claim struct {
	Text      string `json:"text"`
	Sources   []int  `json:"sources"` // 1-based, as shown to the judge
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

// Grade is the judge's verdict.
type Grade struct {
	FactsPresent []bool  `json:"facts_present"` // parallel to Input.KeyFacts
	Claims       []Claim `json:"claims"`
	Notes        string  `json:"notes,omitempty"`
}

// FactRecall is the share of key facts present (1 when there are none to check).
func (g Grade) FactRecall() float64 {
	if len(g.FactsPresent) == 0 {
		return 1
	}
	n := 0
	for _, ok := range g.FactsPresent {
		if ok {
			n++
		}
	}
	return float64(n) / float64(len(g.FactsPresent))
}

// SupportedClaims returns supported and judged claims.
func (g Grade) SupportedClaims() (supported, total int) {
	for _, c := range g.Claims {
		total++
		if c.Supported {
			supported++
		}
	}
	return supported, total
}

// Judge wraps the grading model.
type Judge struct {
	LLM *llm.Client
}

// New returns a judge on the default grading model (gemma3:12b, temperature 0).
func New() *Judge {
	c := llm.NewClient()
	c.Model, c.Temperature, c.Think = "gemma3:12b", 0, false
	return &Judge{LLM: c}
}

const system = `You grade answers written by an assistant for payment incident on-call engineers.
You are strict and literal. You never use outside knowledge: only the texts you are given.

Task 1 — key facts. For each numbered key fact, decide whether the ANSWER states it. Paraphrase and
different wording count; a fact that is only implied, partly stated, or contradicted does not.

Task 2 — claims. For each numbered claim, decide whether the cited SOURCES state what the claim says.
A claim is supported only if its main point appears in at least one of its cited sources.
A claim that adds details (numbers, names, steps) not in its sources is not supported.

Answer with JSON only, matching the schema.`

// Each verdict comes after a one-sentence reason: a model that must first say what the source says
// contradicts itself far less than one that emits a bare boolean (seen in the live test: "Fridays"
// was marked supported while the notes said the source says Tuesday).
func verdict(name string) map[string]any {
	return map[string]any{
		"type": "array",
		"items": map[string]any{
			"type":       "object",
			"properties": map[string]any{"reason": map[string]any{"type": "string"}, name: map[string]any{"type": "boolean"}},
			"required":   []string{"reason", name},
		},
	}
}

var schema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"facts":  verdict("present"),
		"claims": verdict("supported"),
		"notes":  map[string]any{"type": "string"},
	},
	"required": []string{"facts", "claims", "notes"},
}

// Prompt builds the grading request and returns the claims in the order the judge sees them.
func Prompt(in Input) (string, []Claim) {
	var claims []Claim
	for _, s := range in.Answer.Segments {
		if len(s.Citations) == 0 || strings.TrimSpace(s.Text) == "" {
			continue
		}
		c := Claim{Text: strings.TrimLeft(strings.TrimSpace(s.Text), ".,;: ")}
		seen := map[int]bool{}
		for _, ct := range s.Citations {
			if !seen[ct.Source] {
				seen[ct.Source] = true
				c.Sources = append(c.Sources, ct.Source+1)
			}
		}
		claims = append(claims, c)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "QUESTION:\n%s\n\nANSWER:\n%s\n\n", in.Question, strings.TrimSpace(in.Answer.Text()))
	b.WriteString("KEY FACTS:\n")
	if len(in.KeyFacts) == 0 {
		b.WriteString("(none — return an empty facts array)\n")
	}
	for i, f := range in.KeyFacts {
		fmt.Fprintf(&b, "%d. %s\n", i+1, f)
	}
	b.WriteString("\nCLAIMS:\n")
	if len(claims) == 0 {
		b.WriteString("(none — return an empty claims array)\n")
	}
	cited := map[int]bool{}
	for i, c := range claims {
		fmt.Fprintf(&b, "%d. %q — cites sources %v\n", i+1, c.Text, c.Sources)
		for _, n := range c.Sources {
			cited[n] = true
		}
	}
	if len(cited) > 0 {
		b.WriteString("\nSOURCES:\n")
		for n := 1; n <= len(in.Sources); n++ {
			if cited[n] {
				s := in.Sources[n-1]
				fmt.Fprintf(&b, "[%d] %s\n%s\n\n", n, s.Heading, strings.TrimSpace(s.Body))
			}
		}
	}
	fmt.Fprintf(&b, "Return exactly %d items in facts and exactly %d items in claims, in order. "+
		"For each, first give a one-sentence reason quoting what the answer or source actually says, then the verdict.", len(in.KeyFacts), len(claims))
	return b.String(), claims
}

// Grade asks the judge model for a verdict.
func (j *Judge) Grade(ctx context.Context, in Input) (g Grade, err error) {
	ctx, span := telemetry.Start(ctx, "judge.grade", attribute.Int("judge.facts", len(in.KeyFacts)))
	defer func() { _ = telemetry.Fail(span, err); span.End() }()
	prompt, claims := Prompt(in)
	var raw struct {
		Facts []struct {
			Reason  string `json:"reason"`
			Present bool   `json:"present"`
		} `json:"facts"`
		Claims []struct {
			Reason    string `json:"reason"`
			Supported bool   `json:"supported"`
		} `json:"claims"`
		Notes string `json:"notes"`
	}
	// One retry when the judge returns the wrong number of verdicts (3 of 45 in the first run).
	for attempt := 0; ; attempt++ {
		if _, err := j.LLM.JSON(ctx, system, prompt, schema, &raw); err != nil {
			return Grade{}, err
		}
		if len(raw.Facts) == len(in.KeyFacts) && len(raw.Claims) == len(claims) {
			break
		}
		if attempt == 1 {
			return Grade{}, fmt.Errorf("judge: got %d facts and %d claims, want %d and %d",
				len(raw.Facts), len(raw.Claims), len(in.KeyFacts), len(claims))
		}
		prompt += fmt.Sprintf("\n\nYour previous reply had %d facts and %d claims. It must have exactly %d facts and %d claims.",
			len(raw.Facts), len(raw.Claims), len(in.KeyFacts), len(claims))
	}
	g = Grade{Notes: raw.Notes, Claims: claims}
	for _, f := range raw.Facts {
		g.FactsPresent = append(g.FactsPresent, f.Present)
	}
	for i, c := range raw.Claims {
		g.Claims[i].Supported = c.Supported
		g.Claims[i].Reason = c.Reason
	}
	return g, nil
}

const rootCauseSystem = `You check whether a diagnosis of a payment problem found the right root cause.
You get the EXPECTED root cause (ground truth) and the DIAGNOSIS written by an assistant.
same_cause is true when the diagnosis names the same main mechanism and the same failing party
(for example: the same acquirer timing out; the merchant's endpoint failing; a client retrying without an
idempotency key; a merchant's CSP blocking the 3DS frame; the card updater failing). Missing secondary details
is fine. Naming only the symptom (such as "declined with 91") without the mechanism is not enough, unless the
expected cause is itself an ordinary decline. A diagnosis that blames a different party is wrong.
Fill expected_party and diagnosis_party first, then a one-sentence reason, then the verdict. JSON only.`

// The judge first names the failing party on both sides: in the first agentic run it accepted a diagnosis
// that blamed the 3DS provider when the merchant's CSP was at fault.
var rootCauseSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"expected_party":  map[string]any{"type": "string", "description": "who or what failed in the expected root cause"},
		"diagnosis_party": map[string]any{"type": "string", "description": "who or what the diagnosis says failed"},
		"reason":          map[string]any{"type": "string"},
		"same_cause":      map[string]any{"type": "boolean"},
	},
	"required": []string{"expected_party", "diagnosis_party", "reason", "same_cause"},
}

// GradeRootCause decides whether a diagnosis names the expected root cause.
func (j *Judge) GradeRootCause(ctx context.Context, expected, diagnosis string) (ok bool, reason string, err error) {
	ctx, span := telemetry.Start(ctx, "judge.root_cause")
	defer func() {
		span.SetAttributes(attribute.Bool("judge.same_cause", ok))
		_ = telemetry.Fail(span, err)
		span.End()
	}()
	var out struct {
		ExpectedParty  string `json:"expected_party"`
		DiagnosisParty string `json:"diagnosis_party"`
		Reason         string `json:"reason"`
		SameCause      bool   `json:"same_cause"`
	}
	prompt := fmt.Sprintf("EXPECTED ROOT CAUSE:\n%s\n\nDIAGNOSIS:\n%s", expected, diagnosis)
	if _, err := j.LLM.JSON(ctx, rootCauseSystem, prompt, rootCauseSchema, &out); err != nil {
		return false, "", err
	}
	return out.SameCause, fmt.Sprintf("expected: %s; diagnosis: %s. %s", out.ExpectedParty, out.DiagnosisParty, out.Reason), nil
}
