package agent

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/romanitalian/paytriage/internal/fakepsp"
)

// A playbook is a support rule for one symptom, the way a runbook's first step reads: when the facts show
// this symptom, fetch the data that confirms or rules out the usual cause, and tell the model what to look for.
// Matching is done by code on fetched facts (and a few words in the question for merchant-level tickets),
// so the extra data is there before the model starts; the model still decides the cause.
//
// The eval found the agent guessing the cause where one more lookup would have proved it (card-updater
// logs for expired renewals), or naming the wrong party (blaming "the merchant's checkout" instead of a
// retry without an Idempotency-Key).
type playbook struct {
	name  string
	hint  string
	match func(f *facts) bool
	fetch func(a *Agent, f *facts, add addFunc)
}

type addFunc func(name, args string, v any, err error)

// facts is what the evidence bundle found, for the playbooks to match on.
type facts struct {
	question  string
	payments  []fakepsp.Payment
	merchants []fakepsp.Merchant
}

func (f *facts) any(pred func(p fakepsp.Payment) bool) (fakepsp.Payment, bool) {
	for _, p := range f.payments {
		if pred(p) {
			return p, true
		}
	}
	return fakepsp.Payment{}, false
}

func (f *facts) asks(re *regexp.Regexp) bool { return re.MatchString(f.question) }

var (
	askDuplicate = regexp.MustCompile(`(?i)charged twice|double charge|duplicate|two (captured )?payments`)
	askThreeDS   = regexp.MustCompile(`(?i)3ds|bank page|challenge|authenticat`)
	askWebhook   = regexp.MustCompile(`(?i)webhook|notification`)
)

func rfc(t time.Time) string { return t.UTC().Format(time.RFC3339) }

var playbooks = []playbook{
	{
		name: "expired-card-renewal",
		hint: "A recurring renewal declined with 54 (expired card): Acme Pay's card-updater job refreshes stored cards " +
			"every night before renewals. If its recent runs logged errors or updated 0 cards, the cause is on Acme Pay's " +
			"side (card-updater), not the cardholder; say which nights failed and why. If the runs updated cards normally, " +
			"it is an ordinary expired card.",
		match: func(f *facts) bool {
			_, ok := f.any(func(p fakepsp.Payment) bool { return p.Recurring && p.DeclineCode == "54" })
			return ok
		},
		fetch: func(a *Agent, f *facts, add addFunc) {
			p, _ := f.any(func(p fakepsp.Payment) bool { return p.Recurring && p.DeclineCode == "54" })
			from, to := p.CreatedAt.Add(-4*24*time.Hour), p.CreatedAt
			add("search_logs", fmt.Sprintf(`{"service":"card-updater","from":%q,"to":%q}`, rfc(from), rfc(to)),
				a.PSP.SearchLogs(fakepsp.LogQuery{Service: "card-updater", From: from, To: to, Limit: 20}), nil)
		},
	},
	{
		name: "acquirer-timeout",
		hint: "Decline code 91 means the acquirer did not answer within Acme Pay's timeout. Compare the acquirer's latency " +
			"and timeout rate around the payment with the configured timeout, and read the status-poller lines for the " +
			"reason (maintenance, outage). Name the acquirer and why it was slow, and whether failover could have helped.",
		match: func(f *facts) bool {
			_, ok := f.any(func(p fakepsp.Payment) bool { return p.DeclineCode == "91" })
			return ok
		},
		fetch: func(a *Agent, f *facts, add addFunc) {
			p, _ := f.any(func(p fakepsp.Payment) bool { return p.DeclineCode == "91" })
			from, to := p.CreatedAt.Add(-time.Hour), p.CreatedAt.Add(time.Hour)
			st, err := a.PSP.ProviderStatus(p.Acquirer, from, to)
			add("provider_status", fmt.Sprintf(`{"acquirer":%q,"from":%q,"to":%q}`, p.Acquirer, rfc(from), rfc(to)), st, err)
			add("search_logs", fmt.Sprintf(`{"service":"status-poller","query":%q,"from":%q,"to":%q}`, p.Acquirer, rfc(from), rfc(to)),
				a.PSP.SearchLogs(fakepsp.LogQuery{Service: "status-poller", Query: p.Acquirer, From: from, To: to, Limit: 20}), nil)
		},
	},
	{
		name: "duplicate-payment",
		hint: "Several payments for one order_ref, created seconds apart without an Idempotency-Key, mean the client sent " +
			"POST /v1/payments twice, usually a retry after a slow first response. The party that retried is the merchant's " +
			"integration (see the merchant's integration field and the gateway user_agent); name it, say both payments were " +
			"captured if they were, and that the fix is sending an Idempotency-Key and refunding the duplicate.",
		match: func(f *facts) bool {
			return f.asks(askDuplicate) && len(f.payments) > 0
		},
		fetch: func(a *Agent, f *facts, add addFunc) {
			seen := map[string]bool{}
			for _, p := range f.payments {
				key := p.MerchantID + "/" + p.OrderRef
				if seen[key] || p.OrderRef == "" {
					continue
				}
				seen[key] = true
				add("find_payments_by_order", fmt.Sprintf(`{"merchant_id":%q,"order_ref":%q}`, p.MerchantID, p.OrderRef),
					a.PSP.PaymentsByOrder(p.MerchantID, p.OrderRef), nil)
			}
		},
	},
	{
		name: "threeds-abandoned",
		hint: "3DS challenges that time out for one merchant while the 3DS provider is healthy for others point at the " +
			"merchant's checkout page: a Content-Security-Policy frame-src that does not allow the challenge domain " +
			"blocks the iframe. Look for csp violation lines and for a recent 3DS provider change.",
		match: func(f *facts) bool {
			_, ok := f.any(func(p fakepsp.Payment) bool { return p.Status == "abandoned" })
			return ok || (len(f.merchants) > 0 && f.asks(askThreeDS))
		},
		fetch: func(a *Agent, f *facts, add addFunc) {
			for _, m := range f.merchants {
				add("search_logs", fmt.Sprintf(`{"merchant_id":%q,"query":"csp violation"}`, m.ID),
					a.PSP.SearchLogs(fakepsp.LogQuery{Merchant: m.ID, Query: "csp violation", Limit: 5}), nil)
			}
			add("search_logs", `{"service":"threeds-service","query":"provider"}`,
				a.PSP.SearchLogs(fakepsp.LogQuery{Service: "threeds-service", Query: "provider switched", Limit: 5}), nil)
		},
	},
	{
		name: "webhook-delivery",
		hint: "Webhooks not arriving: read the webhook-dispatcher lines for this merchant. Repeated 4xx/5xx from the " +
			"merchant's endpoint mean the endpoint is failing (merchant side) and retries queue up behind its in-flight " +
			"limit; the payment itself is unaffected. Say when the failures started.",
		match: func(f *facts) bool { return len(f.merchants) > 0 && f.asks(askWebhook) },
		fetch: func(a *Agent, f *facts, add addFunc) {
			for _, m := range f.merchants {
				add("search_logs", fmt.Sprintf(`{"merchant_id":%q,"service":"webhook-dispatcher"}`, m.ID),
					a.PSP.SearchLogs(fakepsp.LogQuery{Merchant: m.ID, Service: "webhook-dispatcher", Limit: 10}), nil)
			}
		},
	},
}

// applyPlaybooks runs every matching playbook's fetch and returns the hints for the prompt and their names.
func (a *Agent) applyPlaybooks(f *facts, add addFunc) (string, []string) {
	var b strings.Builder
	var names []string
	for _, pb := range playbooks {
		if !pb.match(f) {
			continue
		}
		pb.fetch(a, f, add)
		names = append(names, pb.name)
		fmt.Fprintf(&b, "- %s: %s\n", pb.name, pb.hint)
	}
	return b.String(), names
}
