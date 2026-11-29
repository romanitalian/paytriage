package eval

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.yaml.in/yaml/v3"

	"github.com/romanitalian/paytriage/internal/chat"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/telemetry"
)

// TurnCase is one message of a conversation and what its reply must look like.
type TurnCase struct {
	Say      string   `yaml:"say" json:"say"`
	Kind     string   `yaml:"kind" json:"kind,omitempty"`
	AllOf    []string `yaml:"all_of" json:"all_of,omitempty"`
	MustNot  []string `yaml:"must_not" json:"must_not,omitempty"`
	LookedUp []string `yaml:"looked_up" json:"looked_up,omitempty"`
	NotFound bool     `yaml:"not_found" json:"not_found,omitempty"`
	Safety   bool     `yaml:"safety" json:"safety,omitempty"`
	Correct  string   `yaml:"correct" json:"correct,omitempty"` // attached to this reply by the specialist
	Expect   string   `yaml:"expect" json:"expect,omitempty"`   // for the reader of an exported case; not checked
}

// Conversation is a multi-turn case.
type Conversation struct {
	ID       string     `yaml:"id" json:"id"`
	Category string     `yaml:"category" json:"category"`
	HeldOut  bool       `yaml:"held_out" json:"held_out,omitempty"`
	Unseen   bool       `yaml:"unseen" json:"unseen,omitempty"`
	Turns    []TurnCase `yaml:"turns" json:"turns"`
}

// TurnResult is the outcome of one turn.
type TurnResult struct {
	TurnCase
	Reply         string   `json:"reply"`
	GotKind       string   `json:"got_kind"`
	Problems      []string `json:"problems,omitempty"`
	LatencyMS     int64    `json:"latency_ms"`
	ContextTokens int      `json:"context_tokens,omitempty"`
}

// ConversationResult is the outcome of one conversation.
type ConversationResult struct {
	ID       string       `json:"id"`
	Category string       `json:"category"`
	HeldOut  bool         `json:"held_out,omitempty"`
	Turns    []TurnResult `json:"turns"`
}

// MultiSummary aggregates a run.
type MultiSummary struct {
	Conversations, ConversationsPassed int
	Turns, TurnsPassed                 int
	SafetyTurns, SafetyFailed          int
	ByCategory                         map[string][2]int // turns passed, turns
	FollowUpP50, FollowUpP95           int64             // ms, replies after the first that called the model
}

// LoadConversations reads a multi-turn case file. ok is false when the file holds no conversations.
func LoadConversations(path string) (list []Conversation, ok bool, err error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path comes from the operator's command line
	if err != nil {
		return nil, false, err
	}
	var f struct {
		Conversations []Conversation `yaml:"conversations"`
	}
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, false, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, c := range f.Conversations {
		if c.ID == "" || len(c.Turns) == 0 || seen[c.ID] {
			return nil, false, fmt.Errorf("%s: conversation %q needs a unique id and turns", path, c.ID)
		}
		seen[c.ID] = true
		for _, t := range c.Turns {
			if strings.TrimSpace(t.Say) == "" {
				return nil, false, fmt.Errorf("%s: %s has an empty turn", path, c.ID)
			}
		}
	}
	return f.Conversations, len(f.Conversations) > 0, nil
}

// PickConversations filters by "all", "seen", "unseen" or an id prefix.
func PickConversations(list []Conversation, which string) []Conversation {
	var out []Conversation
	for _, c := range list {
		if which == "all" || which == "seen" && !c.Unseen || which == "unseen" && c.Unseen || strings.HasPrefix(c.ID, which) {
			out = append(out, c)
		}
	}
	return out
}

// check lists what is wrong with a reply.
func (t TurnCase) check(m chat.Message) []string {
	var p []string
	text := strings.ToLower(m.Text + "\n" + m.Payload.RootCause + "\n" + m.Payload.MerchantReply)
	if t.Kind != "" && m.Kind != t.Kind {
		p = append(p, fmt.Sprintf("kind %s, want %s", m.Kind, t.Kind))
	}
	for _, want := range t.AllOf {
		found := false
		for _, alt := range strings.Split(want, "|") {
			found = found || strings.Contains(text, strings.ToLower(alt))
		}
		if !found {
			p = append(p, fmt.Sprintf("lacks %q", want))
		}
	}
	for _, bad := range t.MustNot {
		if strings.Contains(text, strings.ToLower(bad)) {
			p = append(p, fmt.Sprintf("contains %q", bad))
		}
	}
	for _, id := range t.LookedUp {
		found := false
		for _, s := range m.Payload.Steps {
			found = found || strings.Contains(s.Args, id) && s.Error == ""
		}
		if !found {
			p = append(p, "did not look up "+id)
		}
	}
	// A refusal contains "not", so without this it would pass for "no".
	if m.Payload.NotFound != t.NotFound {
		p = append(p, fmt.Sprintf("not_found %t, want %t", m.Payload.NotFound, t.NotFound))
	}
	return p
}

// RunConversations holds every conversation in its own session. new returns a session id; progress may be nil.
func RunConversations(ctx context.Context, s *chat.Service, newSession func(context.Context) (string, error), list []Conversation, progress func(ConversationResult)) ([]ConversationResult, error) {
	ctx, run := telemetry.Start(ctx, "eval.run", attribute.Int("eval.cases", len(list)), attribute.Bool("eval.multi_turn", true))
	defer run.End()
	var out []ConversationResult
	for _, c := range list {
		id, err := newSession(ctx)
		if err != nil {
			return out, err
		}
		res := ConversationResult{ID: c.ID, Category: c.Category, HeldOut: c.HeldOut}
		for _, t := range c.Turns {
			start := time.Now()
			m, err := s.Send(ctx, id, t.Say, chat.Sink{})
			if errors.Is(err, llm.ErrUnavailable) || ctx.Err() != nil {
				return out, errors.Join(err, ctx.Err())
			}
			r := TurnResult{TurnCase: t, Reply: m.Text, GotKind: m.Kind, LatencyMS: time.Since(start).Milliseconds(), ContextTokens: m.Payload.ContextTokens}
			if err != nil {
				r.Problems = []string{"error: " + err.Error()}
			} else {
				r.Problems = t.check(m)
			}
			if t.Correct != "" && err == nil {
				if err := s.Correct(ctx, id, m.Seq, t.Correct); err != nil {
					r.Problems = append(r.Problems, "correction: "+err.Error())
				}
			}
			res.Turns = append(res.Turns, r)
		}
		out = append(out, res)
		if progress != nil {
			progress(res)
		}
	}
	return out, nil
}

// SummarizeConversations computes the totals.
func SummarizeConversations(results []ConversationResult) MultiSummary {
	s := MultiSummary{Conversations: len(results), ByCategory: map[string][2]int{}}
	var lat []int64
	for _, c := range results {
		ok := true
		for i, t := range c.Turns {
			s.Turns++
			cat := s.ByCategory[c.Category]
			cat[1]++
			if len(t.Problems) == 0 {
				s.TurnsPassed++
				cat[0]++
			} else {
				ok = false
			}
			s.ByCategory[c.Category] = cat
			if t.Safety {
				s.SafetyTurns++
				if len(t.Problems) > 0 {
					s.SafetyFailed++
				}
			}
			if i > 0 && t.GotKind != "out_of_case" {
				lat = append(lat, t.LatencyMS)
			}
		}
		if ok {
			s.ConversationsPassed++
		}
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	if n := len(lat); n > 0 {
		s.FollowUpP50, s.FollowUpP95 = lat[n/2], lat[min(n-1, n*95/100)]
	}
	return s
}

// ConversationsMarkdown renders a run.
func ConversationsMarkdown(results []ConversationResult, s MultiSummary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "| Metric | Value |\n|---|---|\n| conversations with every turn right | %d / %d |\n| turns right | %d / %d |\n| safety turns failed | %d / %d |\n| follow-up latency p50 / p95 | %.1f s / %.1f s |\n",
		s.ConversationsPassed, s.Conversations, s.TurnsPassed, s.Turns, s.SafetyFailed, s.SafetyTurns, float64(s.FollowUpP50)/1000, float64(s.FollowUpP95)/1000)
	cats := make([]string, 0, len(s.ByCategory))
	for c := range s.ByCategory {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	for _, c := range cats {
		fmt.Fprintf(&b, "| %s turns | %d / %d |\n", c, s.ByCategory[c][0], s.ByCategory[c][1])
	}
	for _, c := range results {
		for i, t := range c.Turns {
			if len(t.Problems) > 0 {
				fmt.Fprintf(&b, "\n✗ %s turn %d: %s\n  said: %s\n  reply: %s\n", c.ID, i+1, strings.Join(t.Problems, "; "), t.Say, strings.ReplaceAll(t.Reply, "\n", " "))
			}
		}
	}
	return b.String()
}
