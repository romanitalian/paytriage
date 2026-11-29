package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/romanitalian/paytriage/internal/fakepsp"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/redact"
)

func TestThirdPartyTextNeverReachesThePrompt(t *testing.T) {
	a := &Agent{PSP: world}
	ev := a.Gather("m_042 no webhooks pay_W3bh42", []string{"m_042", "pay_W3bh42"})
	all := fmt.Sprint(ev.Records)
	if strings.Contains(all, "ZEBRA-42") || !strings.Contains(all, "status=502") || !strings.Contains(all, "removed") {
		t.Fatal("the body must be gone and the status kept")
	}
	var call llm.ToolCall
	call.Function.Name, call.Function.Arguments = "search_logs", json.RawMessage(`{"merchant_id":"m_042","query":"zebra"}`)
	if out, _ := a.run(context.Background(), call, redact.New(), &Diagnosis{}); strings.Contains(out, "ZEBRA-42") {
		t.Fatal(out)
	}
}

func TestBodyRemovalHandlesBrokenQuoting(t *testing.T) {
	for _, in := range []string{`x body="a \" quoted" status=502`, `x body="never closed and more`, `body="" y`} {
		got := withoutThirdPartyText([]fakepsp.LogLine{{Message: in}})[0].Message
		if strings.Contains(got, "quoted") || strings.Contains(got, "never closed") {
			t.Errorf("%q → %q", in, got)
		}
	}
}
