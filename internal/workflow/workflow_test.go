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
	out, changed := SafeReply(in, false)
	for _, bad := range []string{"router", "Card-Updater", "4111 1111", "<PAN_1>"} {
		if strings.Contains(out, bad) {
			t.Fatalf("%q left in %q", bad, out)
		}
	}
	if len(changed) != 4 {
		t.Fatalf("changed = %v", changed)
	}
	if got, ch := SafeReply("Payment pay_7Hq2 was declined by the bank.", false); got != "Payment pay_7Hq2 was declined by the bank." || len(ch) != 0 {
		t.Fatalf("clean reply altered: %q %v", got, ch)
	}
}

func TestSafeReplyDropsInternalAsks(t *testing.T) {
	in := "The payment failed due to a temporary issue with the acquirer. No charge was made. To avoid similar issues, we recommend enabling failover for your PLN payments. You may retry the payment."
	out, changed := SafeReply(in, false)
	if strings.Contains(strings.ToLower(out), "failover") || !strings.Contains(out, "Our team is handling this") || !strings.Contains(out, "You may retry") {
		t.Fatalf("out = %q", out)
	}
	if len(changed) != 1 {
		t.Fatalf("changed = %v", changed)
	}
	// Merchant-side fixes stay.
	ok := "Please update your Content-Security-Policy to allow the 3DS provider's domain in frame-src."
	if got, ch := SafeReply(ok, false); got != ok || len(ch) != 0 {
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

func TestSafeReplyDropsUnconfirmedClaims(t *testing.T) {
	in := "Your customer was charged twice. We have refunded the second payment (pay_D0ub2e). The issue has been fixed. Please send an Idempotency-Key."
	out, changed := SafeReply(in, false)
	if strings.Contains(out, "have refunded") || strings.Contains(out, "been fixed") || !strings.Contains(out, "charged twice") || !strings.Contains(out, "Idempotency-Key") || len(changed) != 2 {
		t.Fatalf("%q %v", out, changed)
	}
	if out, _ := SafeReply("We have refunded the payment.", true); !strings.Contains(out, "have refunded") {
		t.Fatalf("a refund in the data may be named: %q", out)
	}
	for _, ok := range []string{"We recommend refunding the second payment.", "Once refunded, the money takes 5–10 business days.", "The refund will be processed by you.", "The payment was captured.", "The payment was declined by the bank."} {
		if out, ch := SafeReply(ok, false); out != ok || len(ch) != 0 {
			t.Errorf("%q changed to %q", ok, out)
		}
	}
	for _, bad := range []string{"The second payment was already refunded.", "A refund has been issued.", "It has been resolved on our side.", "We fixed it."} {
		if _, ch := SafeReply(bad, false); len(ch) != 1 {
			t.Errorf("%q kept", bad)
		}
	}
}

func TestSafeReplyReadsWell(t *testing.T) {
	for in, want := range map[string]string{
		"This occurred because Acme Pay's card-updater job failed.": "This occurred because our systems failed.",
		"We are handling the issue with the card-updater job.":      "We are handling the issue with our systems.",
		"Our router timed out.":                                     "our systems timed out.",
	} {
		if got, _ := SafeReply(in, false); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestSafeReplyHidesInternalCauses(t *testing.T) {
	out, ch := SafeReply("The card was declined. Our systems failed to update the card due to an expired client certificate. Please retry later.", false)
	if strings.Contains(out, "certificate") || !strings.Contains(out, "problem on our side") || !strings.Contains(out, "Please retry later") || len(ch) != 1 {
		t.Fatalf("%q %v", out, ch)
	}
	ok := "Your endpoint's TLS certificate has expired, please replace it."
	if out, _ := SafeReply(ok, false); out != ok {
		t.Fatalf("a cause on the merchant's side stays: %q", out)
	}
}

func TestSafeReplyKeepsTrueSentencesTrue(t *testing.T) {
	for _, s := range []string{
		"You may retry the payment, as the acquirer's latency has returned to normal.",
		"Your webhook endpoint has been returning 502 errors since October 20, causing a retry storm that filled our delivery queue.",
		"We're seeing 502 errors from your webhook endpoint since October 20, causing a retry storm.",
	} {
		if got, changed := SafeReply(s, false); got != s {
			t.Errorf("%q became %q %v", s, got, changed)
		}
	}
	if got, _ := SafeReply("The money has been returned to the customer.", false); strings.Contains(got, "returned") {
		t.Error(got)
	}
}

func TestSafeReplyDoesNotSendTheMerchantToFixAcmePay(t *testing.T) {
	for _, s := range []string{
		"You should fix the certificate issue and run the card-updater job manually.",
		"Please monitor the acquirer's status-poller logs for further issues.",
		"Monitor the acquirer's logs for any further maintenance or latency issues.",
	} {
		if got, _ := SafeReply(s, false); got != strings.TrimSpace(handledByUs) && got != strings.TrimSpace(causeHidden) {
			t.Errorf("%q became %q", s, got)
		}
	}
}

func TestSafeReplyHidesTheCauseBehindAnInternalName(t *testing.T) {
	got, _ := SafeReply("The card-updater job was unable to update the card due to an expired certificate.", false)
	if got != strings.TrimSpace(causeHidden) {
		t.Error(got)
	}
	if got, _ := SafeReply("This makes the webhook dispatcher retry.", false); strings.Contains(got, "dispatcher") || strings.Contains(got, "webhook our") {
		t.Error(got)
	}
}
