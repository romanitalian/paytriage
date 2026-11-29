// Package assist is the request flow of `ask`: redact → retrieve → generate → restore (DESIGN §4.3).
package assist

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/romanitalian/paytriage/internal/telemetry"

	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/redact"
	"github.com/romanitalian/paytriage/internal/store"
)

// Retriever is what the assistant needs from retrieval.
type Retriever interface {
	Retrieve(ctx context.Context, query string) ([]store.Hit, error)
}

// Generator is what the assistant needs from the LLM.
type Generator interface {
	Ask(ctx context.Context, question string, sources []llm.Source) (llm.Answer, error)
}

// StreamGenerator is a Generator that can also stream its answer.
type StreamGenerator interface {
	AskStream(ctx context.Context, question string, sources []llm.Source, onPartial func(string)) (llm.Answer, error)
}

// Assistant answers on-call questions.
type Assistant struct {
	Retriever Retriever
	LLM       Generator // nil means retrieve only
	// OnPrompt, if set, sees everything sent to the LLM (after redaction). Tests use it to prove
	// no card number ever leaves the process.
	OnPrompt func(question string, sources []llm.Source)
}

// Result is one answered question.
type Result struct {
	Question   string
	Hits       []store.Hit // retrieved chunks, best first; [n] in the answer is Hits[n-1]
	Answer     llm.Answer
	Text       string // answer for display, redaction tokens restored (cards stay masked)
	Redacted   map[redact.Kind]int
	Retrieval  time.Duration
	Generation time.Duration
}

// ErrPANLeak means a card number survived redaction; the request is not sent.
var ErrPANLeak = errors.New("assist: card number found after redaction, request not sent")

// Ask runs the full flow.
func (a *Assistant) Ask(ctx context.Context, question string) (Result, error) {
	return a.AskStream(ctx, question, nil)
}

// AskStream runs the full flow and, when the generator can stream, calls onPartial with the whole
// answer so far, redaction tokens already restored (so a token split across chunks never shows half
// a placeholder for long). The returned Result is the final answer either way.
func (a *Assistant) AskStream(ctx context.Context, question string, onPartial func(string)) (Result, error) {
	return a.AskWith(ctx, redact.New(), question, onPartial)
}

// AskWith is AskStream with the caller's Redactor, so a chat session keeps one numbering of tokens.
func (a *Assistant) AskWith(ctx context.Context, r *redact.Redactor, question string, onPartial func(string)) (res Result, err error) {
	ctx, span := telemetry.Start(ctx, "assist.ask", attribute.Int("assist.question_chars", len(question)), attribute.Bool("assist.stream", onPartial != nil))
	defer func() {
		span.SetAttributes(
			attribute.Int("assist.hits", len(res.Hits)),
			attribute.Bool("assist.not_found", res.Answer.NotFound),
			attribute.Int("assist.cited", len(res.Answer.CitedSources())),
			attribute.Bool("assist.repaired", res.Answer.Repaired),
			attribute.Bool("assist.prompt_leak_removed", res.Answer.PromptLeakRemoved),
			attribute.Int64("assist.retrieval_ms", res.Retrieval.Milliseconds()),
			attribute.Int64("assist.generation_ms", res.Generation.Milliseconds()))
		for kind, n := range res.Redacted {
			span.SetAttributes(attribute.Int("redact."+string(kind), n))
		}
		if errors.Is(err, ErrPANLeak) {
			span.SetAttributes(attribute.Bool("assist.pan_blocked", true))
		}
		_ = telemetry.Fail(span, err)
		span.End()
	}()
	res = Result{Question: question}
	q := r.Redact(question)

	start := time.Now()
	hits, err := a.Retriever.Retrieve(ctx, q)
	if err != nil {
		return res, err
	}
	res.Hits, res.Retrieval = hits, time.Since(start)

	if a.LLM == nil {
		res.Redacted = r.Counts()
		return res, nil
	}
	if len(hits) == 0 {
		res.Answer = llm.Answer{NotFound: true}
		res.Text = llm.NotFound
		return res, nil
	}

	sources := make([]llm.Source, len(hits))
	for i, h := range hits {
		sources[i] = llm.Source{
			DocumentID: h.DocumentID,
			DocType:    h.DocType,
			Heading:    r.Redact(h.Heading),
			Body:       r.Redact(h.Body),
		}
	}
	if redact.ContainsPAN(q) {
		return res, ErrPANLeak
	}
	for _, s := range sources {
		if redact.ContainsPAN(s.Body) || redact.ContainsPAN(s.Heading) {
			return res, ErrPANLeak
		}
	}
	if a.OnPrompt != nil {
		a.OnPrompt(q, sources)
	}

	start = time.Now()
	var ans llm.Answer
	if sg, ok := a.LLM.(StreamGenerator); ok && onPartial != nil {
		ans, err = sg.AskStream(ctx, q, sources, func(partial string) { onPartial(r.Restore(partial)) })
	} else {
		ans, err = a.LLM.Ask(ctx, q, sources)
	}
	if err != nil {
		return res, err
	}
	res.Answer, res.Generation = ans, time.Since(start)
	res.Text = r.Restore(ans.Text())
	res.Redacted = r.Counts()
	return res, nil
}
