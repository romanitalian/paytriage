package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/eval"
	"github.com/romanitalian/paytriage/internal/retrieve"
	"github.com/romanitalian/paytriage/internal/store"
)

func runEval(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	var common commonFlags
	common.register(fs)
	set := fs.String("set", "eval/m1-smoke.yaml", "case file")
	retrieveOnly := fs.Bool("retrieve-only", false, "score retrieval only, no LLM calls")
	k := fs.Int("k", 8, "chunks to retrieve")
	var lf llmFlags
	lf.register(fs)
	out := fs.String("out", "eval/reports", "directory for the JSON report")
	minPass := fs.Float64("min-pass", 0, "exit non-zero if the pass rate is below this (0–1)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cases, err := eval.Load(*set)
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, databaseURL())
	if err != nil {
		return err
	}
	defer st.Close()

	cfg := common.chunkConfig()
	a := &assist.Assistant{Retriever: &retrieve.Retriever{
		Store: st, Embedder: common.embedder(false), Chunker: cfg.ID(), K: *k,
	}}
	if !*retrieveOnly {
		a.LLM = lf.client()
	}

	results, sum, err := eval.Run(ctx, a, cases, *k)
	if err != nil {
		return fmt.Errorf("eval stopped after %d of %d cases: %w (or use --retrieve-only)", len(results), len(cases), err)
	}
	fmt.Print(eval.Markdown(results, sum))

	if *out != "" {
		if err := os.MkdirAll(*out, 0o750); err != nil {
			return err
		}
		name := fmt.Sprintf("%s-%s-%s.json", time.Now().UTC().Format("20060102-150405"),
			filepath.Base(*set), cfg.ID())
		report := map[string]any{
			"set": *set, "chunker": cfg.ID(), "model": lf.model, "think": lf.think, "k": *k,
			"summary": sum, "results": results,
		}
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		path := filepath.Join(*out, name)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			return err
		}
		fmt.Printf("\nreport: %s\n", path)
	}

	if rate := float64(sum.Passed) / float64(max(sum.Cases, 1)); rate < *minPass {
		return fmt.Errorf("eval: pass rate %.2f below %.2f", rate, *minPass)
	}
	return nil
}
