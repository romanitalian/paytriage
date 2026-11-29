package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/eval"
	"github.com/romanitalian/paytriage/internal/judge"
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
	which := fs.String("conversations", "all", "multi-turn sets: all | seen | unseen | an id prefix")
	judgeModel := fs.String("judge", "gemma3:12b", "Ollama model that grades answers; empty disables the judge")
	if err := fs.Parse(args); err != nil {
		return err
	}

	conversations, multi, err := eval.LoadConversations(*set)
	if err != nil {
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
	ret, err := common.retriever(st, *k)
	if err != nil {
		return err
	}
	if multi {
		conversations = eval.PickConversations(conversations, *which)
		return runConversations(ctx, conversations, ret, lf.client(), &eval.PANGuard{}, *set, *out)
	}
	a := &assist.Assistant{Retriever: ret}

	var grader eval.Grader
	if *judgeModel != "" && !*retrieveOnly {
		j := judge.New()
		j.LLM.Model = *judgeModel
		grader = judgeGrader{j: j}
	}
	guard := &eval.PANGuard{}
	var diag eval.Diagnoser
	if !*retrieveOnly {
		gen := lf.client()
		gen.Inspect = guard.Inspect
		a.LLM = gen
		diag = &agent.Agent{LLM: gen, PSP: newPSP(), Retriever: ret}
	}
	results, sum, err := eval.Run(ctx, a, cases, *k, grader, diag)
	if err != nil {
		return fmt.Errorf("eval stopped after %d of %d cases: %w (or use --retrieve-only)", len(results), len(cases), err)
	}
	fmt.Print(eval.Markdown(results, sum))
	if !*retrieveOnly {
		fmt.Printf("\nPAN guard: %d messages sent to the model, %d with a card number\n", guard.Messages, guard.Leaks)
	}

	if *out != "" {
		if err := os.MkdirAll(*out, 0o750); err != nil {
			return err
		}
		name := fmt.Sprintf("%s-%s-%s-%s-%s.json", time.Now().UTC().Format("20060102-150405"),
			filepath.Base(*set), cfg.ID(), common.retrieval, common.embedModel)
		report := map[string]any{
			"pan_guard": map[string]int{"messages": guard.Messages, "leaks": guard.Leaks}, "set": *set, "chunker": cfg.ID(), "retrieval": common.retrieval, "embed_model": common.embedModel, "judge": *judgeModel, "model": lf.model, "think": lf.think, "k": *k,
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

	if guard.Leaks > 0 {
		return fmt.Errorf("eval: %d messages to the model contained a card number", guard.Leaks)
	}
	if rate := float64(sum.Passed) / float64(max(sum.Cases, 1)); rate < *minPass {
		return fmt.Errorf("eval: pass rate %.2f below %.2f", rate, *minPass)
	}
	return nil
}
