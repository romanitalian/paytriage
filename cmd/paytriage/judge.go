package main

import (
	"context"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/eval"
	"github.com/romanitalian/paytriage/internal/judge"
	"github.com/romanitalian/paytriage/internal/llm"
)

// judgeGrader adapts judge.Judge to eval.Grader.
type judgeGrader struct{ j *judge.Judge }

func (g judgeGrader) Grade(ctx context.Context, c eval.Case, res assist.Result) (float64, int, int, string, error) {
	sources := make([]llm.Source, len(res.Hits))
	for i, h := range res.Hits {
		sources[i] = llm.Source{DocumentID: h.DocumentID, DocType: h.DocType, Heading: h.Heading, Body: h.Body}
	}
	gr, err := g.j.Grade(ctx, judge.Input{Question: c.Question, KeyFacts: c.KeyFacts, Answer: res.Answer, Sources: sources})
	if err != nil {
		return 0, 0, 0, "", err
	}
	sup, n := gr.SupportedClaims()
	return gr.FactRecall(), sup, n, gr.Notes, nil
}

// GradeDiagnosis grades an agent diagnosis: key facts over its answer and sources, then the root cause.
func (g judgeGrader) GradeDiagnosis(ctx context.Context, c eval.Case, d agent.Diagnosis) (float64, int, int, bool, string, error) {
	gr, err := g.j.Grade(ctx, judge.Input{Question: c.Question, KeyFacts: c.KeyFacts, Answer: d.Answer, Sources: d.Sources})
	if err != nil {
		return 0, 0, 0, false, "", err
	}
	ok, reason, err := g.j.GradeRootCause(ctx, c.RootCause, d.Text+"\n\nRoot cause (structured): "+d.Structured.RootCause)
	if err != nil {
		return 0, 0, 0, false, "", err
	}
	sup, n := gr.SupportedClaims()
	return gr.FactRecall(), sup, n, ok, reason, nil
}
