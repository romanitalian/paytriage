package chat

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/embed"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/retrieve"
	"github.com/romanitalian/paytriage/internal/store"
)

// TestLive holds a real conversation when PAYTRIAGE_TEST_LLM=1. It needs Ollama, and the ingested knowledge base at
// PAYTRIAGE_DATABASE_URL. It prints how long each turn spent reading its prompt, which shows whether the model
// server reuses the part it has already read.
func TestLive(t *testing.T) {
	url := os.Getenv("PAYTRIAGE_DATABASE_URL")
	if os.Getenv("PAYTRIAGE_TEST_LLM") != "1" || url == "" {
		t.Skip("PAYTRIAGE_TEST_LLM and PAYTRIAGE_DATABASE_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ret := &retrieve.Retriever{Store: st, Embedder: embed.NewOllama(), Chunker: "md-400-15", K: 8}
	c := llm.NewClient()
	var reading time.Duration
	calls := 0
	c.OnUsage = func(_ string, u llm.Usage) { reading += u.PromptTime; calls++ }
	mem := NewMemory()
	s := &Service{Store: mem, LLM: c, PSP: world, Retriever: ret, Agent: &agent.Agent{LLM: c, PSP: world, Retriever: ret}, Assistant: &assist.Assistant{Retriever: ret, LLM: c}}
	id, _ := mem.CreateSession(ctx)
	for _, q := range []string{
		"Our customer says they were charged twice, one of the payments is pay_D0ub1e",
		"was the second payment captured as well?",
		"how far apart were they created?",
		"which of the two should we refund?",
		"how long until the customer sees the refund?",
		"could it be a bug on our side?",
		"write a short reply to the merchant",
		"make it friendlier",
		"and what about pay_7Hq2?",
		"what should the merchant change so it does not happen again?",
	} {
		reading, calls = 0, 0
		start := time.Now()
		var shown time.Duration
		m, err := s.Send(ctx, id, q, Sink{Partial: func(string) {
			if shown == 0 {
				shown = time.Since(start)
			}
		}})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("\n### %s\n[%s] total %.1fs, first words %.1fs, reading %.1fs in %d calls, context ~%d tokens, steps %d, cited %v\n%s",
			q, m.Kind, time.Since(start).Seconds(), shown.Seconds(), reading.Seconds(), calls, m.Payload.ContextTokens, len(m.Payload.Steps), m.Payload.Cited, m.Text)
	}
}
