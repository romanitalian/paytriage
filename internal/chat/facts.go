// Package chat holds multi-turn conversations about one case (OpenSpec change add-chat-sessions): what the model
// sees on each turn, how a follow-up is resolved, and where a case ends.
package chat

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/fakepsp"
)

// Fact is one line of the case's fact sheet, built by code from typed data and redacted. The model never
// rewrites facts, so a decisive detail cannot be lost in a summary.
type Fact struct {
	Key  string `json:"key"` // the same data fetched again replaces the line
	Text string `json:"text"`
	Turn int    `json:"turn"`         // sequence number of the user message that brought it
	Rank int    `json:"rank"`         // lower = kept longer when space is short
	ID   string `json:"id,omitempty"` // payment or merchant the fact is about
}

const (
	rankCore   = 0 // payment, merchant, provider status, playbook hints
	rankEvents = 1
	rankAlarm  = 2 // WARN and ERROR lines
	rankInfo   = 3
)

const (
	maxLogLines = 6
	maxLineLen  = 400
)

// FactsFrom turns fetched evidence into fact lines. clean redacts one line.
func FactsFrom(ev agent.Evidence, turn int, clean func(string) string) []Fact {
	var out []Fact
	seen := map[string]bool{}
	add := func(key, id string, rank int, text string) {
		if text == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, Fact{Key: key, ID: id, Rank: rank, Turn: turn, Text: clip(clean(text), maxLineLen)})
	}
	logSeen := map[string]bool{}
	for _, r := range ev.Records {
		if r.Err != nil {
			add("error:"+r.Tool+r.Args, "", rankCore, r.Tool+" "+r.Args+": "+r.Err.Error())
			continue
		}
		switch v := r.Value.(type) {
		case fakepsp.Payment:
			add("payment:"+v.ID, v.ID, rankCore, paymentLine(v))
		case []fakepsp.Payment:
			for _, p := range v {
				add("payment:"+p.ID, p.ID, rankCore, paymentLine(p))
			}
			if len(v) > 1 {
				// Gaps are computed here: the model got "how far apart" wrong from the timestamps.
				parts := []string{v[0].ID}
				for i, p := range v[1:] {
					parts = append(parts, fmt.Sprintf("%s (created %s after %s)", p.ID, p.CreatedAt.Sub(v[i].CreatedAt).Round(time.Second), v[i].ID))
				}
				add("order:"+v[0].OrderRef, "", rankCore, fmt.Sprintf("order %s has %d payments: %s", v[0].OrderRef, len(v), strings.Join(parts, ", ")))
			}
		case []fakepsp.Event:
			if len(v) > 0 {
				for i, line := range eventLines(v) {
					add(fmt.Sprintf("events:%s:%d", v[0].PaymentID, i), v[0].PaymentID, rankEvents, line)
				}
			}
		case fakepsp.Merchant:
			add("merchant:"+v.ID, v.ID, rankCore, fmt.Sprintf("merchant %s: currency %s, failover %t, 3DS %s, webhooks %s, subscriptions %t, integration %s",
				v.ID, v.Currency, v.Failover, v.ThreeDS, v.WebhookStatus, v.Subscriptions, v.Integration))
		case fakepsp.ProviderStatus:
			add("provider:"+v.Acquirer+v.From.Format(time.RFC3339), "", rankCore, providerLine(v))
		case []fakepsp.LogLine:
			for _, l := range pickLogs(v, logSeen) {
				rank := rankInfo
				if l.Level == "WARN" || l.Level == "ERROR" {
					rank = rankAlarm
				}
				id := l.PaymentID
				if id == "" {
					id = l.Merchant
				}
				line := fmt.Sprintf("log %s %s %s: %s", stamp(l.At), l.Service, l.Level, l.Message)
				add("log:"+digestKey(l.At.String()+l.Service+l.Message), id, rank, line)
			}
		}
	}
	for i, h := range strings.Split(strings.TrimSpace(ev.Hints), "\n") {
		if h = strings.TrimPrefix(strings.TrimSpace(h), "- "); h != "" && i < len(ev.Playbooks) {
			key := "hint:" + ev.Playbooks[i]
			if !seen[key] {
				seen[key] = true
				out = append(out, Fact{Key: key, Rank: rankCore, Turn: turn, Text: "support rule " + clean(h)})
			}
		}
	}
	return out
}

// digestKey identifies a log line without keeping its text: keys are stored and raw lines may hold card data.
func digestKey(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:6])
}

// Merge adds new facts; a fact with a known key keeps its place and the turn it first appeared in.
func Merge(old, fresh []Fact) []Fact {
	known := make(map[string]bool, len(old))
	out := append([]Fact(nil), old...)
	for _, f := range old {
		known[f.Key] = true
	}
	for _, f := range fresh {
		if !known[f.Key] {
			known[f.Key] = true
			out = append(out, f)
		}
	}
	return out
}

// FitFacts drops the least important lines until the rest fits the token limit, keeping order. Facts about
// focus (the payment or merchant the question is about) outrank others of the same kind.
func FitFacts(facts []Fact, focus string, limit int) (kept []Fact, dropped int) {
	order := make([]int, len(facts))
	total := 0
	for i, f := range facts {
		order[i] = i
		total += Tokens(f.Text)
	}
	if total <= limit {
		return facts, 0
	}
	weight := func(f Fact) int {
		w := f.Rank * 2
		if focus != "" && f.ID != "" && f.ID != focus {
			w++
		}
		return w
	}
	sort.SliceStable(order, func(a, b int) bool { return weight(facts[order[a]]) < weight(facts[order[b]]) })
	keep, used := map[int]bool{}, 0
	for _, i := range order {
		if n := Tokens(facts[i].Text); used+n <= limit {
			keep[i], used = true, used+n
		}
	}
	for i, f := range facts {
		if keep[i] {
			kept = append(kept, f)
		}
	}
	return kept, len(facts) - len(kept)
}

func paymentLine(p fakepsp.Payment) string {
	key := "present"
	if p.IdempotencyKey == "" {
		key = "none"
	}
	s := fmt.Sprintf("payment %s: merchant %s, %d.%02d %s, acquirer %s, status %s", p.ID, p.MerchantID, p.Amount/100, p.Amount%100, p.Currency, p.Acquirer, p.Status)
	switch p.Status { // what the status means for money, so that it is not guessed
	case "captured":
		s += " (the customer was charged; whether the merchant was paid out is not known here)"
	case "declined", "abandoned":
		s += " (the customer was not charged)"
	}
	if p.DeclineCode != "" {
		s += fmt.Sprintf(", decline code %s (raw %s)", p.DeclineCode, p.RawCode)
	}
	return s + fmt.Sprintf(", 3DS %s, recurring %t, order %s, idempotency key %s, card %s, auth latency %d ms, created %s",
		p.ThreeDS, p.Recurring, p.OrderRef, key, p.CardMasked, p.AuthLatencyMS, stamp(p.CreatedAt))
}

func providerLine(v fakepsp.ProviderStatus) string {
	codes := make([]string, 0, len(v.DeclineCodes))
	for c := range v.DeclineCodes {
		codes = append(codes, c)
	}
	sort.Slice(codes, func(i, j int) bool {
		return v.DeclineCodes[codes[i]] > v.DeclineCodes[codes[j]] || v.DeclineCodes[codes[i]] == v.DeclineCodes[codes[j]] && codes[i] < codes[j]
	})
	if len(codes) > 3 {
		codes = codes[:3]
	}
	for i, c := range codes {
		codes[i] = fmt.Sprintf("%s=%.3g", c, v.DeclineCodes[c])
	}
	return fmt.Sprintf("acquirer %s from %s to %s: %d payments, approval rate %.3g, timeout rate %.3g, timeout setting %d ms, decline codes %s",
		v.Acquirer, stamp(v.From), stamp(v.To), v.Payments, v.ApprovalRate, v.TimeoutRate, v.TimeoutMS, strings.Join(codes, " "))
}

// eventLines groups a payment's history, collapsing repeated webhook attempts. Each line stays short enough
// not to be clipped.
func eventLines(events []fakepsp.Event) []string {
	var parts []string
	attempts, last := 0, ""
	var at time.Time
	for _, e := range events {
		if e.Type == "webhook.attempt" {
			attempts++
			last, at = e.Fields["http_status"], e.At
			continue
		}
		s := stamp(e.At) + " " + e.Type
		for _, k := range []string{"response_code", "latency_ms", "acquirer", "result", "threeds_provider"} {
			if v := e.Fields[k]; v != "" {
				s += " " + k + "=" + v
			}
		}
		parts = append(parts, s)
	}
	if attempts > 0 {
		parts = append(parts, fmt.Sprintf("%d webhook attempts, last %s HTTP %s", attempts, stamp(at), last))
	}
	prefix := "events of " + events[0].PaymentID + ": "
	var lines []string
	cur := prefix
	for _, p := range parts {
		if len(cur) > len(prefix) && len(cur)+len(p)+2 > maxLineLen {
			lines = append(lines, cur)
			cur = prefix
		}
		if len(cur) > len(prefix) {
			cur += "; "
		}
		cur += p
	}
	return append(lines, cur)
}

// pickLogs keeps a few lines of one search: alarms first, then the rest, without repeating the same message.
func pickLogs(lines []fakepsp.LogLine, seen map[string]bool) []fakepsp.LogLine {
	var alarm, info []fakepsp.LogLine
	for _, l := range lines {
		key := l.Service + shape(l.Message)
		if seen[key] {
			continue
		}
		seen[key] = true
		if l.Level == "WARN" || l.Level == "ERROR" {
			alarm = append(alarm, l)
		} else {
			info = append(info, l)
		}
	}
	picked := append(alarm, info...)
	if len(picked) > maxLogLines {
		picked = picked[:maxLogLines]
	}
	sort.SliceStable(picked, func(i, j int) bool { return picked[i].At.Before(picked[j].At) })
	return picked
}

// shape makes two log messages that differ only in payment ids compare equal. Numbers stay: "updated=0" and
// "updated=4100" are different facts.
func shape(msg string) string { return agent.RouteRe.ReplaceAllString(msg, "#") }

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05") }

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
