package fakepsp

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// ErrNotFound is returned for unknown ids.
var ErrNotFound = errors.New("fakepsp: not found")

// Payment returns one payment.
func (p *PSP) Payment(id string) (Payment, error) {
	x, ok := p.payments[id]
	if !ok {
		return Payment{}, ErrNotFound
	}
	return *x, nil
}

// Events returns a payment's history in order.
func (p *PSP) Events(id string) ([]Event, error) {
	if _, ok := p.payments[id]; !ok {
		return nil, ErrNotFound
	}
	return append([]Event(nil), p.events[id]...), nil
}

// Merchant returns a merchant's configuration.
func (p *PSP) Merchant(id string) (Merchant, error) {
	m, ok := p.merchants[id]
	if !ok {
		return Merchant{}, ErrNotFound
	}
	return m, nil
}

// Count returns the number of payments.
func (p *PSP) Count() int { return len(p.ordered) }

// Scenarios returns the injected incidents (ground truth for the eval).
func (p *PSP) Scenarios() []Scenario { return append([]Scenario(nil), p.scenarios...) }

func (p *PSP) between(from, to time.Time) []*Payment {
	lo := sort.Search(len(p.ordered), func(i int) bool { return !p.ordered[i].CreatedAt.Before(from) })
	hi := sort.Search(len(p.ordered), func(i int) bool { return !p.ordered[i].CreatedAt.Before(to) })
	return p.ordered[lo:hi]
}

// ProviderStatus summarizes an acquirer's authorizations between from and to.
func (p *PSP) ProviderStatus(acquirer string, from, to time.Time) (ProviderStatus, error) {
	if _, ok := acquirerTimeoutMS[acquirer]; !ok {
		return ProviderStatus{}, ErrNotFound
	}
	st := ProviderStatus{Acquirer: acquirer, From: from, To: to, DeclineCodes: map[string]float64{}, TimeoutMS: acquirerTimeoutMS[acquirer]}
	var lat []int
	approved, timeouts := 0, 0
	codes := map[string]int{}
	for _, x := range p.between(from, to) {
		if x.Acquirer != acquirer || x.Status == "abandoned" {
			continue
		}
		st.Payments++
		lat = append(lat, x.AuthLatencyMS)
		switch x.Status {
		case "declined":
			codes[x.DeclineCode]++
			if x.DeclineCode == "91" {
				timeouts++
			}
		default:
			approved++
		}
	}
	if st.Payments == 0 {
		return st, nil
	}
	n := float64(st.Payments)
	st.ApprovalRate, st.TimeoutRate = round3(float64(approved)/n), round3(float64(timeouts)/n)
	for c, k := range codes {
		st.DeclineCodes[c] = round3(float64(k) / n)
	}
	sort.Ints(lat)
	st.P50LatencyMS, st.P95LatencyMS = lat[len(lat)/2], lat[min(len(lat)-1, len(lat)*95/100)]
	return st, nil
}

// MerchantStats summarizes one merchant's payments in a window (approval, 3DS timeouts, codes).
type MerchantStats struct {
	MerchantID     string             `json:"merchant_id"`
	Payments       int                `json:"payments"`
	ApprovalRate   float64            `json:"approval_rate"`
	AbandonedRate  float64            `json:"abandoned_rate"` // 3DS challenges that timed out
	DeclineCodes   map[string]float64 `json:"decline_codes"`
	WebhookFailing int                `json:"payments_with_failing_webhooks"`
}

// MerchantStatus summarizes a merchant's payments between from and to.
func (p *PSP) MerchantStatus(id string, from, to time.Time) (MerchantStats, error) {
	if _, ok := p.merchants[id]; !ok {
		return MerchantStats{}, ErrNotFound
	}
	st := MerchantStats{MerchantID: id, DeclineCodes: map[string]float64{}}
	approved, abandoned := 0, 0
	codes := map[string]int{}
	for _, x := range p.between(from, to) {
		if x.MerchantID != id {
			continue
		}
		st.Payments++
		switch x.Status {
		case "abandoned":
			abandoned++
		case "declined":
			codes[x.DeclineCode]++
		default:
			approved++
		}
		for _, e := range p.events[x.ID] {
			if e.Type == "webhook.attempt" && e.Fields["attempt"] == "1" && e.Fields["http_status"] != "200" {
				st.WebhookFailing++
			}
		}
	}
	if st.Payments > 0 {
		n := float64(st.Payments)
		st.ApprovalRate, st.AbandonedRate = round3(float64(approved)/n), round3(float64(abandoned)/n)
		for c, k := range codes {
			st.DeclineCodes[c] = round3(float64(k) / n)
		}
	}
	return st, nil
}

// LogQuery filters log lines. Words in Query must all appear (case-insensitive).
type LogQuery struct {
	Query     string
	PaymentID string
	Merchant  string
	Service   string
	From, To  time.Time // zero = unbounded
	Limit     int       // default and max 50
}

// SearchLogs returns matching log lines in time order, at most Limit.
func (p *PSP) SearchLogs(q LogQuery) []LogLine {
	limit := q.Limit
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	words := strings.Fields(strings.ToLower(q.Query))
	var out []LogLine
	for _, l := range p.logs {
		if !q.From.IsZero() && l.At.Before(q.From) || !q.To.IsZero() && !l.At.Before(q.To) {
			continue
		}
		if q.PaymentID != "" && l.PaymentID != q.PaymentID && !strings.Contains(l.Message, q.PaymentID) {
			continue
		}
		if q.Merchant != "" && l.Merchant != q.Merchant {
			continue
		}
		if q.Service != "" && l.Service != q.Service {
			continue
		}
		hay := strings.ToLower(l.Service + " " + l.Level + " " + l.Message)
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, l)
			if len(out) == limit {
				break
			}
		}
	}
	return out
}

func round3(x float64) float64 { return float64(int(x*1000+0.5)) / 1000 }

// PaymentsByOrder returns a merchant's payments for one order reference, oldest first (at most 10).
func (p *PSP) PaymentsByOrder(merchantID, orderRef string) []Payment {
	if orderRef == "" {
		return nil
	}
	var out []Payment
	for _, x := range p.ordered {
		if x.MerchantID == merchantID && x.OrderRef == orderRef {
			out = append(out, *x)
			if len(out) == 10 {
				break
			}
		}
	}
	return out
}
