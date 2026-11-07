package fakepsp

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"time"
)

// PSP holds the generated world. Safe for concurrent reads.
type PSP struct {
	payments  map[string]*Payment
	ordered   []*Payment // by CreatedAt
	events    map[string][]Event
	logs      []LogLine // by At
	merchants map[string]Merchant
	scenarios []Scenario
}

// Default window of background traffic.
var (
	WorldStart = time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)
	WorldEnd   = time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
)

// Acquirer timeouts (reference/acquirers.md).
var acquirerTimeoutMS = map[string]int{"northbank": 25000, "bluefin": 25000, "kestrel": 20000}

var currencyAcquirer = map[string]string{"EUR": "northbank", "GBP": "bluefin", "SEK": "bluefin", "PLN": "kestrel"}

const base62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

type gen struct {
	r   *rand.Rand
	psp *PSP
}

// Generate builds the world. The same seed always gives the same world.
func Generate(seed uint64) *PSP {
	g := &gen{
		r: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), //nolint:gosec // G404: synthetic data must be reproducible from a seed
		psp: &PSP{
			payments:  map[string]*Payment{},
			events:    map[string][]Event{},
			merchants: map[string]Merchant{},
		},
	}
	g.merchants()
	g.background(WorldStart, WorldEnd, 60)
	g.scenarios()
	g.finish()
	return g.psp
}

func (g *gen) merchants() {
	weights := []string{"EUR", "EUR", "EUR", "EUR", "EUR", "GBP", "GBP", "SEK", "PLN", "PLN"}
	for i := 1; i <= 50; i++ {
		id := fmt.Sprintf("m_%03d", i)
		g.psp.merchants[id] = Merchant{
			ID: id, Name: fmt.Sprintf("Merchant %03d", i), Currency: weights[i%len(weights)],
			Failover: i%3 == 0, ThreeDS: "risk_based", WebhookStatus: "active", Integration: "web",
		}
	}
	set := func(m Merchant) { g.psp.merchants[m.ID] = m }
	set(Merchant{ID: "m_017", Name: "Merchant 017", Currency: "PLN", Failover: false, ThreeDS: "risk_based", WebhookStatus: "active", Integration: "web"})
	set(Merchant{ID: "m_019", Name: "Merchant 019", Currency: "PLN", Failover: false, ThreeDS: "risk_based", WebhookStatus: "active", Integration: "web"})
	set(Merchant{ID: "m_042", Name: "Merchant 042", Currency: "EUR", Failover: true, ThreeDS: "risk_based", WebhookStatus: "active", Integration: "web"})
	set(Merchant{ID: "m_008", Name: "Merchant 008", Currency: "EUR", Failover: false, ThreeDS: "risk_based", WebhookStatus: "active", Integration: "ios-sdk 2.4.1"})
	set(Merchant{ID: "m_023", Name: "Merchant 023", Currency: "GBP", Failover: false, ThreeDS: "risk_based", WebhookStatus: "active", Integration: "web"})
	set(Merchant{ID: "m_031", Name: "Merchant 031", Currency: "SEK", Failover: false, ThreeDS: "risk_based", WebhookStatus: "active", Subscriptions: true, Integration: "web"})
	set(Merchant{ID: "m_036", Name: "Merchant 036", Currency: "EUR", Failover: false, ThreeDS: "risk_based", WebhookStatus: "active", Subscriptions: true, Integration: "web"})
	set(Merchant{ID: "m_011", Name: "Merchant 011", Currency: "EUR", Failover: true, ThreeDS: "risk_based", WebhookStatus: "active", Integration: "web"})
}

func (g *gen) id(prefix string, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = base62[g.r.IntN(len(base62))]
	}
	return prefix + string(b)
}

func (g *gen) card() (masked, fingerprint string) {
	bins := []string{"4111", "4000", "5555", "5200", "4242"}
	bin := bins[g.r.IntN(len(bins))]
	last4 := fmt.Sprintf("%04d", g.r.IntN(10000))
	return bin + " •••• •••• " + last4, g.id("fp_", 10)
}

func (g *gen) latency(acquirer string) int {
	base := map[string]int{"northbank": 900, "bluefin": 1100, "kestrel": 1300}[acquirer]
	// Right-skewed: most fast, a tail up to ~4x.
	return base + int(g.r.ExpFloat64()*float64(base)*0.6)
}

// spec describes one payment to create; zero fields get sensible random values.
type spec struct {
	id, merchant, status, code, raw, threeds, orderRef, idemKey string
	amount                                                      int64
	recurring                                                   bool
	latencyMS                                                   int
	at                                                          time.Time
	fingerprint                                                 string
	webhook                                                     string // "" = delivered at first attempt; "502" = failing
	threedsTimeout                                              bool
}

// background creates `perHour` payments per hour with ordinary outcomes.
func (g *gen) background(from, to time.Time, perHour int) {
	ids := make([]string, 0, 50)
	for id := range g.psp.merchants {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for t := from; t.Before(to); t = t.Add(time.Hour) {
		// Fewer payments at night (UTC 00–06).
		n := perHour
		if h := t.Hour(); h < 6 {
			n = perHour / 3
		}
		for i := 0; i < n; i++ {
			at := t.Add(time.Duration(g.r.IntN(3600)) * time.Second)
			m := ids[g.r.IntN(len(ids))]
			g.payment(spec{merchant: m, at: at})
		}
	}
}

// ordinary decides an everyday outcome: ~88 % approved.
func (g *gen) ordinary(s *spec) {
	x := g.r.Float64()
	switch {
	case x < 0.03:
		s.status, s.code = "declined", "05"
	case x < 0.07:
		s.status, s.code = "declined", "51"
	case x < 0.077:
		s.status, s.code = "declined", "54"
	case x < 0.082:
		s.status, s.code = "declined", "14"
	case x < 0.085:
		s.status, s.code = "declined", "91"
	case x < 0.09:
		s.status, s.code = "declined", "65"
	default:
		s.status = "captured"
	}
}

func (g *gen) payment(s spec) *Payment {
	m := g.psp.merchants[s.merchant]
	acq := currencyAcquirer[m.Currency]
	if s.status == "" {
		g.ordinary(&s)
	}
	if s.id == "" {
		s.id = g.id("pay_", 8)
	}
	if s.amount == 0 {
		s.amount = int64(500 + g.r.IntN(30000))
	}
	if s.threeds == "" {
		switch y := g.r.Float64(); {
		case s.recurring:
			s.threeds = "none"
		case y < 0.2:
			s.threeds = "challenge"
		case y < 0.6:
			s.threeds = "frictionless"
		default:
			s.threeds = "none"
		}
	}
	// About 2 % of challenges time out in normal operation.
	if s.threeds == "challenge" && s.status != "abandoned" && !s.threedsTimeout && g.r.Float64() < 0.02 {
		s.threedsTimeout = true
	}
	if s.threedsTimeout {
		s.status, s.code = "abandoned", ""
	}
	masked, fp := g.card()
	if s.fingerprint != "" {
		fp = s.fingerprint
	}
	if s.orderRef == "" {
		s.orderRef = g.id("ORD-", 6)
	}
	if s.latencyMS == 0 && s.status != "abandoned" {
		s.latencyMS = g.latency(acq)
	}
	if s.code == "91" && s.latencyMS < acquirerTimeoutMS[acq] && s.raw == "" {
		s.latencyMS = acquirerTimeoutMS[acq] // an ordinary 91 is also a cut-off
	}
	raw := s.raw
	if raw == "" && s.code != "" {
		raw = s.code
		if acq == "bluefin" {
			raw = map[string]string{"05": "BF-DECLINE", "51": "BF-NSF", "54": "BF-EXPIRED", "91": "BF-TIMEOUT", "14": "BF-DECLINE", "65": "BF-DECLINE"}[s.code]
		}
	}
	p := &Payment{
		ID: s.id, MerchantID: s.merchant, Amount: s.amount, Currency: m.Currency, Acquirer: acq,
		Status: s.status, DeclineCode: s.code, RawCode: raw, CardMasked: masked, CardFingerprint: fp,
		ThreeDS: s.threeds, Recurring: s.recurring, OrderRef: s.orderRef, IdempotencyKey: s.idemKey,
		AuthLatencyMS: s.latencyMS, CreatedAt: s.at,
	}
	if p.IdempotencyKey == "" && m.Integration == "web" {
		p.IdempotencyKey = g.id("idem_", 12)
	}
	g.psp.payments[p.ID] = p
	g.psp.ordered = append(g.psp.ordered, p)
	g.history(p, s)
	return p
}

func (g *gen) history(p *Payment, s spec) {
	at := p.CreatedAt
	add := func(typ string, d time.Duration, f map[string]string) {
		at = at.Add(d)
		g.psp.events[p.ID] = append(g.psp.events[p.ID], Event{PaymentID: p.ID, Type: typ, At: at, Fields: f})
	}
	add("payment.created", 0, map[string]string{"amount": fmt.Sprint(p.Amount), "currency": p.Currency,
		"merchant_id": p.MerchantID, "order_ref": p.OrderRef, "idempotency_key": p.IdempotencyKey})
	if p.ThreeDS == "challenge" {
		add("threeds.challenge_started", 300*time.Millisecond, map[string]string{"threeds_provider": threedsProvider(p.CreatedAt)})
		if p.Status == "abandoned" {
			add("threeds.timeout", 10*time.Minute, nil)
			add("payment.abandoned", 0, nil)
			g.webhook(p, &at, s.webhook, "payment.abandoned")
			return
		}
		add("threeds.completed", time.Duration(20+g.r.IntN(60))*time.Second, map[string]string{"result": "authenticated"})
	}
	add("payment.authorization_requested", 200*time.Millisecond, map[string]string{"acquirer": p.Acquirer, "attempt": "1"})
	lat := time.Duration(p.AuthLatencyMS) * time.Millisecond
	switch p.Status {
	case "declined":
		add("payment.declined", lat, map[string]string{"response_code": p.DeclineCode, "raw_code": p.RawCode, "latency_ms": fmt.Sprint(p.AuthLatencyMS)})
		g.webhook(p, &at, s.webhook, "payment.declined")
	default:
		add("payment.authorized", lat, map[string]string{"response_code": "00", "acquirer_ref": g.id("ar_", 10), "latency_ms": fmt.Sprint(p.AuthLatencyMS)})
		add("payment.captured", 2*time.Second, map[string]string{"amount": fmt.Sprint(p.Amount)})
		g.webhook(p, &at, s.webhook, "payment.captured")
	}
}

// webhook records delivery attempts for the payment's final event.
func (g *gen) webhook(p *Payment, at *time.Time, failing, eventType string) {
	evt := g.id("evt_", 10)
	add := func(typ string, d time.Duration, f map[string]string) {
		*at = at.Add(d)
		g.psp.events[p.ID] = append(g.psp.events[p.ID], Event{PaymentID: p.ID, Type: typ, At: *at, Fields: f})
	}
	if failing == "" {
		add("webhook.attempt", time.Second, map[string]string{"event_id": evt, "event_type": eventType, "attempt": "1", "http_status": "200"})
		add("webhook.delivered", 0, map[string]string{"event_id": evt, "attempt": "1"})
		return
	}
	// Retry schedule from the webhook docs: 0, 30 s, 2 m, 10 m, 30 m, 1 h, 2 h, 4 h, 8 h, 16 h.
	delays := []time.Duration{time.Second, 30 * time.Second, 90 * time.Second, 8 * time.Minute, 20 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour}
	for i, d := range delays {
		add("webhook.attempt", d, map[string]string{"event_id": evt, "event_type": eventType, "attempt": fmt.Sprint(i + 1), "http_status": failing})
	}
}

func threedsProvider(t time.Time) string {
	if t.Before(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)) {
		return "lumen3ds"
	}
	return "arcway"
}

func (g *gen) log(at time.Time, service, level, merchant, payment, msg string) {
	g.psp.logs = append(g.psp.logs, LogLine{At: at, Service: service, Level: level, Merchant: merchant, PaymentID: payment, Message: msg})
}

func (g *gen) finish() {
	sort.Slice(g.psp.ordered, func(i, j int) bool { return g.psp.ordered[i].CreatedAt.Before(g.psp.ordered[j].CreatedAt) })
	sort.SliceStable(g.psp.logs, func(i, j int) bool { return g.psp.logs[i].At.Before(g.psp.logs[j].At) })
}
