package workflow

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/romanitalian/paytriage/internal/llm"
)

func TestSafeReply(t *testing.T) {
	in := "Our router timed out at the acquirer and the Card-Updater did not run. Card 4111 1111 1111 1111, ref <PAN_1>."
	out, changed := SafeReply(in)
	for _, bad := range []string{"router", "Card-Updater", "4111 1111", "<PAN_1>"} {
		if strings.Contains(out, bad) {
			t.Fatalf("%q left in %q", bad, out)
		}
	}
	if len(changed) != 4 {
		t.Fatalf("changed = %v", changed)
	}
	if got, ch := SafeReply("Payment pay_7Hq2 was declined by the bank."); got != "Payment pay_7Hq2 was declined by the bank." || len(ch) != 0 {
		t.Fatalf("clean reply altered: %q %v", got, ch)
	}
}

func TestSafeReplyDropsInternalAsks(t *testing.T) {
	in := "The payment failed due to a temporary issue with the acquirer. No charge was made. To avoid similar issues, we recommend enabling failover for your PLN payments. You may retry the payment."
	out, changed := SafeReply(in)
	if strings.Contains(strings.ToLower(out), "failover") || !strings.Contains(out, "Our team is handling this") || !strings.Contains(out, "You may retry") {
		t.Fatalf("out = %q", out)
	}
	if len(changed) != 1 {
		t.Fatalf("changed = %v", changed)
	}
	// Merchant-side fixes stay.
	ok := "Please update your Content-Security-Policy to allow the 3DS provider's domain in frame-src."
	if got, ch := SafeReply(ok); got != ok || len(ch) != 0 {
		t.Fatalf("merchant-side fix altered: %q %v", got, ch)
	}
}

func TestNextUpdate(t *testing.T) {
	if NextUpdateMinutes("SEV1") != 30 || NextUpdateMinutes("SEV2") != 60 || NextUpdateMinutes("SEV3") != 0 {
		t.Fatal("cadence wrong")
	}
}

func TestDraftIncidentUpdate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		content := `{"severity":"SEV1","status_update":"[SEV2] PLN declines — the router is slow.","handover_note":"none known"}`
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "m", "message": map[string]any{"role": "assistant", "content": content}})
	}))
	defer srv.Close()
	c := llm.NewClient()
	c.BaseURL = srv.URL
	d, err := DraftIncidentUpdate(context.Background(), c, "kestrel slow since 02:10", "SEV2")
	if err != nil {
		t.Fatal(err)
	}
	if d.Severity != "SEV2" || strings.Contains(d.StatusUpdate, "router") || !strings.HasSuffix(d.StatusUpdate, "Next update within 60 minutes.") {
		t.Fatalf("draft = %+v", d)
	}
}
