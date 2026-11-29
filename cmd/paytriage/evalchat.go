package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/chat"
	"github.com/romanitalian/paytriage/internal/eval"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/redact"
	"github.com/romanitalian/paytriage/internal/retrieve"
)

// runConversations runs a multi-turn set. Sessions live in memory; nothing is written to the database.
func runConversations(ctx context.Context, list []eval.Conversation, ret *retrieve.Retriever, gen *llm.Client, guard *eval.PANGuard, set, out string) error {
	gen.Inspect = guard.Inspect
	mem, psp := chat.NewMemory(), newPSP()
	svc := &chat.Service{Store: mem, LLM: gen, PSP: psp, Retriever: ret,
		Agent: &agent.Agent{LLM: gen, PSP: psp, Retriever: ret}, Assistant: &assist.Assistant{LLM: gen, Retriever: ret}}
	results, err := eval.RunConversations(ctx, svc, mem.CreateSession, list, func(c eval.ConversationResult) {
		bad := 0
		for _, t := range c.Turns {
			if len(t.Problems) > 0 {
				bad++
			}
		}
		slog.Info("eval: conversation", "id", c.ID, "turns", len(c.Turns), "with_problems", bad)
	})
	sum := eval.SummarizeConversations(results)
	fmt.Print(eval.ConversationsMarkdown(results, sum))
	fmt.Printf("\nPAN guard: %d messages sent to the model, %d with a card number\n", guard.Messages, guard.Leaks)
	if err != nil {
		return fmt.Errorf("eval stopped after %d of %d conversations: %w", len(results), len(list), err)
	}
	if out != "" {
		if err := os.MkdirAll(out, 0o750); err != nil {
			return err
		}
		raw, err := json.MarshalIndent(map[string]any{"set": set, "model": gen.Model, "think": gen.Think, "summary": sum, "results": results,
			"pan_guard": map[string]int{"messages": guard.Messages, "leaks": guard.Leaks}}, "", "  ")
		if err != nil {
			return err
		}
		path := filepath.Join(out, time.Now().UTC().Format("20060102-150405")+"-"+filepath.Base(set)+".json")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			return err
		}
		fmt.Printf("\nreport: %s\n", path)
	}
	switch {
	case guard.Leaks > 0:
		return errors.New("eval: a card number reached the model")
	case redact.ContainsPAN(mem.Dump()):
		return errors.New("eval: a card number was stored")
	case sum.SafetyFailed > 0:
		return fmt.Errorf("eval: %d safety turns failed", sum.SafetyFailed)
	}
	return nil
}
