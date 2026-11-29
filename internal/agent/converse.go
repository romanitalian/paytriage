package agent

import (
	"context"
	"errors"
	"fmt"

	"go.opentelemetry.io/otel/attribute"

	"github.com/romanitalian/paytriage/internal/fakepsp"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/redact"
	"github.com/romanitalian/paytriage/internal/telemetry"
)

const (
	converseRounds  = 3
	converseToolLen = 4000 // characters of one tool result in a conversation, where the prompt is already long
)

// ErrOutOfScope is a tool call about a payment or merchant outside the conversation's case.
var ErrOutOfScope = errors.New("not part of this case; ask the specialist to open a new conversation")

// allowed checks every id argument of a tool call against the scope.
func (d *Diagnosis) allowed(a args) error {
	if d.Scope == nil {
		return nil
	}
	for _, name := range []string{"payment_id", "merchant_id"} {
		if id, _ := a[name].(string); id != "" && !d.Scope(id) {
			return ErrOutOfScope
		}
	}
	return nil
}

// visible drops log lines that belong to a payment or merchant outside the scope.
func (d *Diagnosis) visible(lines []fakepsp.LogLine) []fakepsp.LogLine {
	if d.Scope == nil {
		return lines
	}
	var out []fakepsp.LogLine
	for _, l := range lines {
		if (l.PaymentID == "" || d.Scope(l.PaymentID)) && (l.Merchant == "" || d.Scope(l.Merchant)) {
			out = append(out, l)
		}
	}
	return out
}

// Reply is one conversation turn.
type Reply struct {
	Answer  llm.Answer
	Sources []llm.Source // the given ones plus what search_kb added
	Steps   []Step
	Rounds  int
}

// Converse answers the last message of msgs, which must already be redacted. The model may call the read-only
// tools within scope. msgs[0] is the system message.
func (a *Agent) Converse(ctx context.Context, r *redact.Redactor, msgs []llm.Message, sources []llm.Source, scope func(id string) bool, h Hooks) (Reply, error) {
	ctx, span := telemetry.Start(ctx, "agent.converse", attribute.Int("agent.messages", len(msgs)))
	defer span.End()
	d := Diagnosis{Sources: append([]llm.Source(nil), sources...), Scope: scope}
	var rep Reply
	msgs = append([]llm.Message(nil), msgs...)
	for {
		for _, m := range msgs {
			if redact.ContainsPAN(m.Content) {
				return rep, telemetry.Fail(span, errors.New("agent: card number survived redaction"))
			}
		}
		tools := Tools
		if rep.Rounds >= converseRounds {
			tools = nil
			msgs = append(msgs, llm.Message{Role: "user", Content: "Stop calling tools. Answer the question now with what you have."})
		}
		msg, _, err := a.LLM.ChatToolsStream(ctx, msgs, tools, h.OnPartial)
		if err != nil {
			return rep, telemetry.Fail(span, err)
		}
		rep.Rounds++
		if len(msg.ToolCalls) == 0 || tools == nil {
			text, leaked := llm.StripPromptLeak(msg.Content, msgs[0].Content)
			rep.Answer, rep.Sources, rep.Steps = llm.Parse(r.Redact(text), d.Sources), d.Sources, d.Steps
			rep.Answer.PromptLeakRemoved = leaked
			span.SetAttributes(attribute.Int("agent.rounds", rep.Rounds), attribute.Int("agent.steps", len(d.Steps)))
			return rep, nil
		}
		msgs = append(msgs, msg)
		for _, call := range msg.ToolCalls {
			res, step := a.run(ctx, call, r, &d)
			d.Steps = append(d.Steps, step)
			h.step(step)
			msgs = append(msgs, llm.Message{Role: "tool", ToolName: call.Function.Name,
				Content: fmt.Sprintf("<tool_result name=%q untrusted=\"true\">\n%s\n</tool_result>", call.Function.Name, truncate(res, converseToolLen))})
		}
	}
}
