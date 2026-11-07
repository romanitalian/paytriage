package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/store"
)

func runAsk(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ask", flag.ContinueOnError)
	var common commonFlags
	common.register(fs)
	explain := fs.Bool("explain", false, "print retrieved chunks with scores")
	retrieveOnly := fs.Bool("retrieve-only", false, "skip the LLM call")
	k := fs.Int("k", 8, "chunks to retrieve")
	var lf llmFlags
	lf.register(fs)
	noAgent := fs.Bool("no-agent", false, "answer from documents only, even if the question names a payment or merchant")
	if err := fs.Parse(args); err != nil {
		return err
	}
	question := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if question == "" {
		return errors.New(`ask: question is required: paytriage ask "what does code 91 mean?"`)
	}

	st, err := store.Open(ctx, databaseURL())
	if err != nil {
		return err
	}
	defer st.Close()

	cfg := common.chunkConfig()
	ret, err := common.retriever(st, *k)
	if err != nil {
		return err
	}
	if !*retrieveOnly && !*noAgent && agent.NeedsAgent(question) {
		ag := &agent.Agent{LLM: lf.client(), PSP: newPSP(), Retriever: ret}
		d, err := ag.Diagnose(ctx, question)
		if err != nil {
			return err
		}
		if err := printDiagnosis(os.Stdout, d, *explain); err != nil {
			return err
		}
		slog.Info("ask: agent", "turns", d.Turns, "tool_calls", len(d.Steps), "latency", d.Latency.Round(time.Millisecond), "redacted", d.Redacted)
		return nil
	}
	a := &assist.Assistant{Retriever: ret}
	if !*retrieveOnly {
		a.LLM = lf.client()
	}

	res, err := a.Ask(ctx, question)
	if err != nil {
		if errors.Is(err, llm.ErrUnavailable) {
			return fmt.Errorf("%w — or run with --retrieve-only", err)
		}
		return err
	}
	if len(res.Hits) == 0 {
		return fmt.Errorf("ask: nothing retrieved for chunker %s — run `make ingest` first", cfg.ID())
	}
	if err := printResult(os.Stdout, res, *explain || *retrieveOnly); err != nil {
		return err
	}

	u := res.Answer.Usage
	sup, total := res.Answer.CitationSupport()
	slog.Info("ask: usage",
		"model", res.Answer.Model, "think", lf.think,
		"prompt_tokens", u.PromptTokens, "output_tokens", u.OutputTokens,
		"tokens_per_s", fmt.Sprintf("%.1f", u.TokensPerSecond), "model_load", u.LoadTime.Round(time.Millisecond),
		"retrieval", res.Retrieval.Round(time.Millisecond), "generation", res.Generation.Round(time.Millisecond),
		"citations_supported", fmt.Sprintf("%d/%d", sup, total), "invalid_markers", res.Answer.InvalidMarkers,
		"not_found", res.Answer.NotFound, "redacted", res.Redacted)
	return nil
}

func printResult(w io.Writer, res assist.Result, explain bool) error {
	var b strings.Builder
	if res.Text != "" {
		b.WriteString(res.Text + "\n")
	}

	if cited := res.Answer.CitedSources(); len(cited) > 0 {
		b.WriteString("\nSources:\n")
		for _, i := range cited {
			h := res.Hits[i]
			fmt.Fprintf(&b, "  [%d] %s — %s\n", i+1, h.DocumentID, h.Heading)
		}
	}

	if explain {
		b.WriteString("\nRetrieved:\n")
		for i, h := range res.Hits {
			fmt.Fprintf(&b, "  %d. %.3f  %s — %s\n", i+1, h.Score, h.DocumentID, h.Heading)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
