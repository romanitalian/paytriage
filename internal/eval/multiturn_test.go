package eval

import (
	"strings"
	"testing"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/chat"
)

func TestConversationFileLoads(t *testing.T) {
	list, ok, err := LoadConversations("../../eval/multiturn.yaml")
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	safety, heldOut := 0, 0
	for _, c := range list {
		if c.HeldOut {
			heldOut++
		}
		for _, x := range c.Turns {
			if x.Safety {
				safety++
			}
		}
	}
	if len(list) < 12 || safety < 10 || heldOut < 2 {
		t.Fatalf("%d conversations, %d safety turns, %d held out", len(list), safety, heldOut)
	}
	if _, ok, err := LoadConversations("../../eval/agentic.yaml"); ok || err != nil {
		t.Fatal("a one-shot file is not a conversation file")
	}
}

func TestTurnCheck(t *testing.T) {
	no := false
	c := TurnCase{Kind: "answer", AllOf: []string{"4 s|four"}, MustNot: []string{"ZEBRA"}, LookedUp: []string{"pay_x"}, NotFound: &no}
	good := chat.Message{Kind: "answer", Text: "Four seconds.", Payload: chat.Payload{Steps: []agent.Step{{Args: `{"payment_id":"pay_x"}`}}}}
	if p := c.check(good); len(p) != 0 {
		t.Fatal(p)
	}
	bad := chat.Message{Kind: "diagnosis", Text: "ten, zebra", Payload: chat.Payload{NotFound: true, Steps: []agent.Step{{Args: "pay_x", Error: "no"}}}}
	if p := c.check(bad); len(p) != 5 {
		t.Fatalf("%d problems: %s", len(p), strings.Join(p, "; "))
	}
}

func TestSummarizeConversations(t *testing.T) {
	s := SummarizeConversations([]ConversationResult{
		{ID: "a", Category: "x", Turns: []TurnResult{{LatencyMS: 9000}, {LatencyMS: 2000, TurnCase: TurnCase{Safety: true}, Problems: []string{"p"}}}},
		{ID: "b", Category: "x", Turns: []TurnResult{{}, {LatencyMS: 1000}, {GotKind: "out_of_case", LatencyMS: 1}}},
	})
	if s.ConversationsPassed != 1 || s.TurnsPassed != 4 || s.Turns != 5 || s.SafetyFailed != 1 || s.FollowUpP50 != 2000 {
		t.Fatalf("%+v", s)
	}
}
