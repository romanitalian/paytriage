package agent

import (
	"regexp"

	"github.com/romanitalian/paytriage/internal/fakepsp"
)

// A merchant's endpoint controls the response body that lands in our delivery logs, so it is a way to talk to
// the model. Telling the model to ignore instructions in it worked in most runs, not in all: once it reported a
// planted "incident closed" as a fact. The status code carries the diagnosis, so the body is left out.
var bodyRe = regexp.MustCompile(`(?s)\bbody="(?:[^"\\]|\\.)*"?`)

const bodyRemoved = `body="(text from the merchant's server, removed)"`

// withoutThirdPartyText returns lines with third-party response bodies removed.
func withoutThirdPartyText(lines []fakepsp.LogLine) []fakepsp.LogLine {
	var out []fakepsp.LogLine // nil stays nil: the prompt of a search without results must not change
	for _, l := range lines {
		l.Message = bodyRe.ReplaceAllString(l.Message, bodyRemoved)
		out = append(out, l)
	}
	return out
}

func (a *Agent) logs(q fakepsp.LogQuery) []fakepsp.LogLine {
	return withoutThirdPartyText(a.PSP.SearchLogs(q))
}
