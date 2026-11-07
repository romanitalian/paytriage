package eval

import (
	"sync"

	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/redact"
)

// PANGuard inspects every message sent to the answering model during a run (DESIGN §4.7:
// "a guard test that fails if a Luhn-valid 13–19 digit sequence appears in any recorded prompt").
type PANGuard struct {
	mu       sync.Mutex
	Messages int
	Leaks    int
}

// Inspect implements llm.Client.Inspect.
func (g *PANGuard) Inspect(msgs []llm.Message) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, m := range msgs {
		g.Messages++
		if redact.ContainsPAN(m.Content) {
			g.Leaks++
		}
	}
}
