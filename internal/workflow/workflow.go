// Package workflow holds the support workflows on top of the core (DESIGN §4.9): merchant-safe
// replies and incident status updates.
package workflow

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/romanitalian/paytriage/internal/llm"
)

// internalNames are Acme Pay service names a merchant must never see in a reply.
// Words around them go too: "Acme Pay's card-updater job" becomes "our systems", not "Acme Pay's our systems job".
var internalNames = regexp.MustCompile(`(?i)(?:\b(?:acme pay's|acme pay|the|our|an?)\s+)*\b(router|ledger|gateway|webhook[ -]dispatcher|dispatcher|status-poller|card-updater|threeds-service|checkout-telemetry|recon)\b(?:\s+(?:service|job|system|process)\b)?`)

// fullCard catches anything that still looks like a card number after redaction.
var fullCard = regexp.MustCompile(`\b\d(?:[ -]?\d){12,18}\b`)

// internalAsk finds a sentence that asks the merchant to change something only Acme Pay controls.
// The prompt forbids it, but the local model still did it ("we recommend enabling failover"), so it is
// enforced here as well.
var (
	sentenceRe  = regexp.MustCompile(`[^.!?]+[.!?]*`)
	internalAsk = regexp.MustCompile(`(?i)\b(fix|renew|run|monitor|check)\b.*\b(certificate|card-updater|status-poller)\b|\bmonitor\b.*\bacquirer|(?i)\b(enabl\w*|turn\w* on|configur\w*|switch\w*|chang\w*|set\w* up|adjust\w*)\b.*\b(failover|acquirer|routing|timeout|card updater)\b|\b(failover|acquirer|routing|timeout)\b.*\b(enabl\w*|configur\w*|turn\w* on)\b`)
)

// doneRefund and doneFix find claims that something is finished. The model made them up ("we have refunded the
// second payment" while nothing was refunded), and a merchant acts on them.
var (
	doneRefund = regexp.MustCompile(`(?i)\b(have|has|had|was|were|been|already|we've)\s+(already\s+|just\s+|now\s+)?(been\s+)?(refunded|reversed|returned|credited)\b|\b(we|our team)\s+(refunded|reversed|credited)\b|\brefund (has been|was|is) (issued|processed|completed|made|sent)\b`)
	doneFix    = regexp.MustCompile(`(?i)\b(have|has|had|was|were|been|already|is now|are now|we've)\s+(already\s+|just\s+|now\s+)?(been\s+)?(fixed|resolved|corrected|restored|renewed)\b|\b(we|our team)\s+(fixed|resolved|corrected|restored|renewed)\b`)
)

// internalCause finds a sentence that explains a technical cause on Acme Pay's side.
var internalCause = regexp.MustCompile(`(?i)\b(certificates?|credentials?|cron|queue depth|database|deploy(ment|ed)?|p95|retry storm|unauthorized)\b`)

// backToNormal is not a refund: "latency has returned to normal".
var backToNormal = regexp.MustCompile(`(?i)\breturned to (its )?normal\b`)

// theirSide marks a sentence about the merchant's endpoint; calling that a problem on our side would be false.
var theirSide = regexp.MustCompile(`(?i)\byour (webhook|endpoint|server)`)

var ourSide = regexp.MustCompile(`(?i)\b(our|we|acme pay)\b`)

const causeHidden = " There was a problem on our side and our team is working on it."

const (
	refundPending = " The refund is being reviewed by our team."
	fixPending    = " Our team is working on it."
)

const handledByUs = " Our team is handling this on our side."

// SafeReply makes a merchant reply safe to send: internal service names become "our systems",
// sentences asking the merchant to change Acme Pay's own settings are replaced, redaction tokens and
// long digit runs are masked, and claims that a refund or a fix is done are replaced unless the data shows it
// (refunded; nothing shows a fix). It reports what it changed.
func SafeReply(reply string, refunded bool) (string, []string) {
	var changed []string
	claimed := map[string]bool{}
	claim := func(what, instead string) string {
		changed = append(changed, "claimed "+what)
		if claimed[what] {
			return ""
		}
		claimed[what] = true
		return instead
	}
	reply = sentenceRe.ReplaceAllStringFunc(reply, func(sentence string) string {
		switch {
		case !refunded && doneRefund.MatchString(backToNormal.ReplaceAllString(sentence, "")):
			return claim("a refund that did not happen", refundPending)
		case doneFix.MatchString(sentence):
			return claim("a fix that is not confirmed", fixPending)
		case internalCause.MatchString(sentence) && (ourSide.MatchString(sentence) || internalNames.MatchString(sentence)) && !theirSide.MatchString(sentence):
			return claim("an internal cause", causeHidden)
		}
		return sentence
	})
	out, more := safeText(reply)
	return out, append(changed, more...)
}

// safeText hides internal names and data and drops requests to change Acme Pay's settings.
func safeText(reply string) (string, []string) {
	var changed []string
	replacedAsk := false
	reply = sentenceRe.ReplaceAllStringFunc(reply, func(sentence string) string {
		if !internalAsk.MatchString(sentence) {
			return sentence
		}
		changed = append(changed, "asked the merchant to change an Acme Pay setting")
		if replacedAsk {
			return ""
		}
		replacedAsk = true
		return handledByUs
	})
	reply = strings.TrimSpace(reply)
	out := internalNames.ReplaceAllStringFunc(reply, func(m string) string {
		changed = append(changed, "internal name "+strings.ToLower(strings.TrimSpace(m)))
		return "our systems"
	})
	out = fullCard.ReplaceAllStringFunc(out, func(string) string {
		changed = append(changed, "long number")
		return "•••• (masked)"
	})
	out = regexp.MustCompile(`<(PAN|IBAN|EMAIL|PHONE)_\d+>`).ReplaceAllStringFunc(out, func(m string) string {
		changed = append(changed, "placeholder "+m)
		return "[masked]"
	})
	return out, changed
}

// Severity rules from the incident-communication runbook.
var nextUpdate = map[string]int{"SEV1": 30, "SEV2": 60, "SEV3": 0}

// NextUpdateMinutes returns the update cadence for a severity (0 = direct message, no status page).
func NextUpdateMinutes(sev string) int { return nextUpdate[sev] }

// IncidentDraft is a drafted status update and handover note.
type IncidentDraft struct {
	Severity     string `json:"severity"`
	StatusUpdate string `json:"status_update"`
	HandoverNote string `json:"handover_note"`
}

const incidentSystem = `You draft incident communication for Acme Pay on-call engineers.
Use only the facts given. Never guess a root cause in the public update.

status_update: one public status-page update (3-4 sentences) that answers four questions:
what is affected, since when (UTC), what we are doing, and when the next update comes.
Start with "[<severity>] <short title> —". Plain language, no internal service names, no merchant ids.

handover_note: for the next on-call engineer, as short lines: open incidents and their state;
temporary changes still in place (who changed them, when to undo); anything promised to a merchant.
Write "none known" for a part the facts do not cover.

severity: SEV1 if merchants cannot take payments or approval is below 50 % platform-wide or duplicate charges at scale;
SEV2 if one acquirer or one large merchant is degraded; SEV3 if one merchant is affected and a workaround exists.
Keep the given severity if one is provided.`

var incidentSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"severity":      map[string]any{"type": "string", "enum": []string{"SEV1", "SEV2", "SEV3"}},
		"status_update": map[string]any{"type": "string"},
		"handover_note": map[string]any{"type": "string"},
	},
	"required": []string{"severity", "status_update", "handover_note"},
}

// DraftIncidentUpdate writes a status update and handover note from on-call's facts (already redacted).
func DraftIncidentUpdate(ctx context.Context, c *llm.Client, facts, severity string) (IncidentDraft, error) {
	prompt := "FACTS:\n" + facts
	if severity != "" {
		prompt += "\n\nSEVERITY (keep it): " + severity
	}
	var d IncidentDraft
	if _, err := c.JSON(ctx, incidentSystem, prompt, incidentSchema, &d); err != nil {
		return d, err
	}
	if severity != "" {
		d.Severity = severity
	}
	if _, ok := nextUpdate[d.Severity]; !ok {
		return d, fmt.Errorf("workflow: model returned severity %q", d.Severity)
	}
	d.StatusUpdate, _ = safeText(d.StatusUpdate) // the operator states what is fixed
	// The runbook requires the time of the next update; the model tends to write "shortly".
	if mins := nextUpdate[d.Severity]; mins > 0 && !strings.Contains(strings.ToLower(d.StatusUpdate), "next update") {
		d.StatusUpdate = strings.TrimSpace(strings.ReplaceAll(d.StatusUpdate, " and will provide an update shortly", "")) +
			fmt.Sprintf(" Next update within %d minutes.", mins)
	}
	return d, nil
}
