package agent

import (
	"fmt"
	"strings"
	"time"

	"github.com/romanitalian/paytriage/internal/fakepsp"
)

// TimelineEntry is one condensed event for the diagnosis view.
type TimelineEntry struct {
	PaymentID string    `json:"payment_id"`
	Type      string    `json:"type"`
	At        time.Time `json:"at"`
	Detail    string    `json:"detail,omitempty"`
}

// Timeline lists the events of every payment named in text, with repeated webhook attempts collapsed.
func Timeline(psp *fakepsp.PSP, text string) []TimelineEntry {
	if psp == nil {
		return nil
	}
	var out []TimelineEntry
	for _, id := range RouteRe.FindAllString(text, -1) {
		if !strings.HasPrefix(id, "pay_") {
			continue
		}
		events, err := psp.Events(id)
		if err != nil {
			continue
		}
		webhookAttempts, lastStatus := 0, ""
		for _, e := range events {
			if e.Type == "webhook.attempt" {
				webhookAttempts++
				lastStatus = e.Fields["http_status"]
				continue
			}
			out = append(out, TimelineEntry{PaymentID: id, Type: e.Type, At: e.At, Detail: detail(e)})
		}
		if webhookAttempts > 0 {
			out = append(out, TimelineEntry{PaymentID: id, Type: "webhook.attempts", At: events[len(events)-1].At,
				Detail: fmt.Sprintf("%d attempt(s), last HTTP %s", webhookAttempts, lastStatus)})
		}
	}
	return out
}

func detail(e fakepsp.Event) string {
	var parts []string
	for _, k := range []string{"amount", "currency", "acquirer", "attempt", "response_code", "latency_ms", "threeds_provider", "result", "idempotency_key"} {
		if v, ok := e.Fields[k]; ok {
			if k == "idempotency_key" && v == "" {
				v = "(none)"
			}
			parts = append(parts, k+"="+v)
		}
	}
	return strings.Join(parts, " ")
}

// Refunded reports whether any payment named in text is refunded in the data.
func Refunded(psp *fakepsp.PSP, text string) bool {
	if psp == nil {
		return false
	}
	for _, id := range RouteRe.FindAllString(text, -1) {
		if p, err := psp.Payment(id); err == nil && p.Status == "refunded" {
			return true
		}
	}
	return false
}
