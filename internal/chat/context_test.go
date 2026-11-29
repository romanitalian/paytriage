package chat

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/fakepsp"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/redact"
)

var world = fakepsp.Generate(42)

func factsOf(t *testing.T, question string) []Fact {
	t.Helper()
	ag := &agent.Agent{PSP: world}
	return FactsFrom(ag.Gather(question, agent.RouteRe.FindAllString(question, -1)), 1, redact.New().Redact)
}

func sheet(f []Fact) string {
	var b strings.Builder
	for _, x := range f {
		b.WriteString(x.Text + "\n")
	}
	return b.String()
}

// The line that decides each scenario must survive the trip from raw evidence to the fact sheet.
func TestFactSheetKeepsDecisiveClues(t *testing.T) {
	for q, clues := range map[string][]string{
		"Subscription renewal pay_Exp031a was declined. Why?":          {"client certificate expired", "updated=0", "decline code 54"},
		"m_008 customer charged twice, pay_D0ub1e":                     {"pay_D0ub2e", "idempotency key none", "ORD-88412", "has 2 payments", "created 4s after pay_D0ub1e"},
		"m_023 says many customers got stuck on the bank page":         {"csp violation", "acs.arcway.example"},
		"Why did payment pay_7Hq2 fail?":                               {"exceeds timeout", "maintenance started", "failover false", "decline code 91"},
		"m_042 never received the notification for payment pay_W3bh42": {"502", "webhook attempts"},
		"Why was payment pay_Nsf051 declined?":                         {"decline code 51"},
	} {
		facts, dropped := FitFacts(factsOf(t, q), "", factsLimit)
		s := sheet(facts)
		for _, c := range clues {
			if !strings.Contains(s, c) {
				t.Errorf("%q: fact sheet lacks %q (dropped %d):\n%s", q, c, dropped, s)
			}
		}
		if redact.ContainsPAN(s) {
			t.Errorf("%q: card number in the fact sheet", q)
		}
	}
}

func TestMergeKeepsFirstTurn(t *testing.T) {
	a := factsOf(t, "why pay_7Hq2")
	b := factsOf(t, "why pay_7Hq2")
	for i := range b {
		b[i].Turn = 5
	}
	m := Merge(a, b)
	if len(m) != len(a) || m[0].Turn != 1 {
		t.Fatalf("%d vs %d", len(m), len(a))
	}
}

const ticket = "Why did payment pay_7Hq2 fail?"

func conversation(n int, long string) []Turn {
	h := []Turn{{Seq: 1, Role: "user", Text: ticket}, {Seq: 2, Role: "assistant", Kind: "diagnosis", Text: "Cause: kestrel timed out [1]. " + long, Status: "complete"}}
	for i := range n {
		h = append(h, Turn{Seq: 3 + 2*i, Role: "user", Text: fmt.Sprintf("question %d %s", i, long)},
			Turn{Seq: 4 + 2*i, Role: "assistant", Kind: "answer", Text: fmt.Sprintf("answer %d [2][3]. %s", i, long), Status: "complete"})
	}
	return h
}

func sources(n, size int) []llm.Source {
	out := make([]llm.Source, n)
	for i := range out {
		out[i] = llm.Source{DocumentID: fmt.Sprintf("runbooks/d%d", i), Heading: "H", Body: strings.Repeat("word ", size)}
	}
	return out
}

func all(c Context) string {
	var b strings.Builder
	for _, m := range c.Messages {
		b.WriteString(m.Role + ": " + m.Content + "\n")
	}
	return b.String()
}

func TestBuildShortConversation(t *testing.T) {
	facts := factsOf(t, "Why did payment pay_7Hq2 fail?")
	c := Build(Input{Ticket: ticket, Facts: facts, History: conversation(2, ""), Sources: sources(3, 50), Question: "was the customer charged?"})
	s := all(c)
	if c.Shortened != 0 || c.Messages[0].Role != "system" || len(c.Messages) != 8 {
		t.Fatalf("shortened %d, %d messages:\n%s", c.Shortened, len(c.Messages), s)
	}
	for _, want := range []string{"pay_7Hq2", "<facts>", "question 1", "answer 1", "Question: was the customer charged?", `<source id="3"`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(s, "[2][3]") || strings.Contains(s, "timed out [1]") {
		t.Error("citation numbers of earlier turns are still in the prompt")
	}
	if strings.Count(s, "<facts>") != 1 {
		t.Errorf("facts must appear once:\n%s", s)
	}
}

// A new turn only appends: everything up to the previous question is byte-identical.
func TestPrefixIsStable(t *testing.T) {
	facts := factsOf(t, "Why did payment pay_7Hq2 fail?")
	h := conversation(4, "")
	prev := Build(Input{Ticket: ticket, Facts: facts, History: h[:8], Sources: sources(3, 50), Question: h[8].Text})
	fresh := append([]Fact(nil), facts...)
	fresh = append(fresh, Fact{Key: "n", Text: "a new fact", Turn: 11})
	next := Build(Input{Ticket: ticket, Facts: fresh, History: h, Sources: sources(3, 50), Question: "and now?"})
	for i := range prev.Messages[:len(prev.Messages)-1] {
		if prev.Messages[i].Content != next.Messages[i].Content {
			t.Fatalf("message %d changed:\n%s\n---\n%s", i, prev.Messages[i].Content, next.Messages[i].Content)
		}
	}
	if !strings.Contains(next.Messages[len(next.Messages)-1].Content, "a new fact") {
		t.Fatal("new facts go to the last message")
	}
}

func TestLongConversationIsShortenedOnce(t *testing.T) {
	facts := factsOf(t, "Why did payment pay_7Hq2 fail?")
	long := strings.Repeat("detail ", 120)
	h := conversation(20, long)
	c := Build(Input{Ticket: ticket, Facts: facts, History: h, Sources: sources(6, 200), Question: "so?"})
	s := all(c)
	if c.Shortened == 0 || c.Tokens > Budget || !strings.Contains(s, "EARLIER IN THIS CONVERSATION") {
		t.Fatalf("shortened=%d tokens=%d", c.Shortened, c.Tokens)
	}
	if !strings.Contains(s, "question 19") || !strings.Contains(s, "pay_7Hq2") || !strings.Contains(s, "decline code 91") {
		t.Fatal("ticket, facts and the latest turn must be kept")
	}
	// The cut leaves room: the next few turns do not move it.
	h2 := append(append([]Turn(nil), h...), Turn{Seq: 43, Role: "user", Text: "so?"}, Turn{Seq: 44, Role: "assistant", Kind: "answer", Text: "short", Status: "complete"})
	c2 := Build(Input{Ticket: ticket, Facts: facts, History: h2, Cut: c.Cut, Sources: sources(6, 200), Question: "and?"})
	if c2.Cut != c.Cut {
		t.Fatalf("cut moved on the very next turn: %d → %d", c.Cut, c2.Cut)
	}
}

func TestUsableHistory(t *testing.T) {
	h := []Turn{
		{Seq: 1, Role: "user", Text: "t"}, {Seq: 2, Role: "assistant", Kind: "answer", Text: "a", Status: "complete"},
		{Seq: 3, Role: "user", Text: "lost"},
		{Seq: 4, Role: "user", Text: "bad"}, {Seq: 5, Role: "assistant", Kind: "answer", Text: "", Status: "failed"},
		{Seq: 6, Role: "user", Text: "m_999?"}, {Seq: 7, Role: "assistant", Kind: "out_of_case", Text: "new session", Status: "complete"},
		{Seq: 8, Role: "user", Text: "ok"}, {Seq: 9, Role: "assistant", Kind: "answer", Text: "half", Status: "stopped"},
	}
	s := all(Build(Input{Ticket: "t", History: h, Question: "q"}))
	for _, bad := range []string{"lost", "bad", "m_999", "new session"} {
		if strings.Contains(s, bad) {
			t.Errorf("%q must not be in the prompt", bad)
		}
	}
	if !strings.Contains(s, "stopped by the specialist") {
		t.Error("a stopped reply must be marked")
	}
}

// Whatever the sizes, the prompt stays within the budget and keeps the question.
func TestBudgetHolds(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // test data
	base := factsOf(t, "Why did payment pay_7Hq2 fail?")
	for i := range 300 {
		facts := append([]Fact(nil), base...)
		for j := range rng.IntN(80) {
			facts = append(facts, Fact{Key: fmt.Sprint(j), Text: strings.Repeat("f ", rng.IntN(110)), Rank: rng.IntN(4), Turn: 1 + rng.IntN(40)})
		}
		c := Build(Input{
			Ticket: strings.Repeat("т", rng.IntN(8000)), Facts: facts, History: conversation(rng.IntN(40), strings.Repeat("ы", rng.IntN(3000))),
			Cut: rng.IntN(20), Sources: sources(rng.IntN(9), rng.IntN(600)), Question: "QUESTION " + strings.Repeat("q", rng.IntN(4000)),
		})
		if c.Tokens > Budget {
			t.Fatalf("case %d: %d tokens", i, c.Tokens)
		}
		if !strings.Contains(c.Messages[len(c.Messages)-1].Content, "QUESTION") {
			t.Fatalf("case %d: question lost", i)
		}
		seenAfterSystem := false
		for _, m := range c.Messages[1:] {
			seenAfterSystem = seenAfterSystem || m.Role == "user"
			if m.Role == "system" {
				t.Fatal("only one system message")
			}
		}
		if !seenAfterSystem {
			t.Fatal("no user message")
		}
	}
}

// A reply that failed leaves its facts behind; the retry must still show them, exactly once.
func TestFactsOfAFailedTurnAreKept(t *testing.T) {
	h := []Turn{
		{Seq: 1, Role: "user", Text: "t"}, {Seq: 2, Role: "assistant", Kind: "answer", Text: "a", Status: "complete"},
		{Seq: 3, Role: "user", Text: "second?"}, {Seq: 4, Role: "assistant", Kind: "answer", Status: "failed"},
		{Seq: 5, Role: "user", Text: "second again?"}, {Seq: 6, Role: "assistant", Kind: "answer", Text: "b", Status: "complete"},
	}
	facts := []Fact{{Key: "a", Text: "FACT-ONE", Turn: 1}, {Key: "b", Text: "FACT-THREE", Turn: 3}, {Key: "c", Text: "FACT-SEVEN", Turn: 7}}
	for _, cut := range []int{0, 3, 5, 7} {
		s := all(Build(Input{Ticket: "t", Facts: facts, History: h, Cut: cut, Question: "q"}))
		for _, f := range facts {
			if n := strings.Count(s, f.Text); n != 1 {
				t.Errorf("cut %d: %s appears %d times", cut, f.Text, n)
			}
		}
	}
}

func TestSecondTurnSurvivesAFailedFirst(t *testing.T) {
	h := []Turn{
		{Seq: 1, Role: "user", Text: "the ticket"}, {Seq: 2, Role: "assistant", Kind: "diagnosis", Status: "failed"},
		{Seq: 3, Role: "user", Text: "try again please"}, {Seq: 4, Role: "assistant", Kind: "answer", Text: "done", Status: "complete"},
	}
	s := all(Build(Input{Ticket: "the ticket", History: h, Question: "q"}))
	if !strings.Contains(s, "try again please") || strings.Count(s, "the ticket") != 1 {
		t.Fatal(s)
	}
}

func TestCorrectionsSurviveShortening(t *testing.T) {
	h := conversation(30, strings.Repeat("detail ", 120))
	long := strings.Repeat("c", CorrectionLimit)
	for i, n := range []int{1, 5, 21, 41, 59} {
		h[n].Correction = fmt.Sprintf("FIX%d %s", i, long)
	}
	facts := factsOf(t, ticket)
	for q := range 3 {
		c := Build(Input{Ticket: ticket, Facts: facts, History: h, Sources: sources(6, 300), Question: fmt.Sprint("so? ", q)})
		s := all(c)
		if c.Shortened == 0 || c.Tokens > Budget {
			t.Fatalf("shortened %d, %d tokens", c.Shortened, c.Tokens)
		}
		for i := range 5 {
			if n := strings.Count(s, fmt.Sprintf("FIX%d %s", i, long)); n != 1 {
				t.Errorf("correction %d appears %d times", i, n)
			}
		}
	}
}

// Without corrections nothing changes in the prompt; with one, everything before it stays the same.
func TestCorrectionOnlyAppends(t *testing.T) {
	facts := factsOf(t, ticket)
	h := conversation(3, "")
	in := Input{Ticket: ticket, Facts: facts, History: h, Sources: sources(2, 50), Question: "q"}
	before := Build(in)
	h[5].Correction = "FIX"
	after := Build(in)
	if len(after.Messages) != len(before.Messages)+1 {
		t.Fatalf("%d → %d messages", len(before.Messages), len(after.Messages))
	}
	same := 0
	for i := range before.Messages {
		if before.Messages[i].Content != after.Messages[i].Content {
			break
		}
		same++
	}
	if !strings.Contains(after.Messages[same].Content, "FIX") {
		t.Fatalf("first difference at %d: %s", same, after.Messages[same].Content)
	}
}
