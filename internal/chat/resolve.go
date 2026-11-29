package chat

import (
	"regexp"
	"slices"
	"strings"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/fakepsp"
)

// State is what a session remembers besides its messages. Stored as JSON, redacted.
type State struct {
	Merchant string   `json:"merchant,omitempty"` // the case: one merchant and its payments
	Payments []string `json:"payments,omitempty"` // in the order they came up
	Focus    string   `json:"focus,omitempty"`    // what the conversation is about now
	Topic    string   `json:"topic,omitempty"`    // heading of the last best source
	Cut      int      `json:"cut,omitempty"`
	Facts    []Fact   `json:"facts,omitempty"`
}

// Resolution is what one message refers to.
type Resolution struct {
	IDs     []string // payments and merchants to look at now, inside the case
	Outside []string // named, real, but another case
	Unknown []string // named, do not exist
	Focus   string
}

var (
	secondRe  = regexp.MustCompile(`(?i)\b(second|2nd|other|another|duplicate)\s+(one|payment|charge|transaction|capture)\b`)
	firstRe   = regexp.MustCompile(`(?i)\b(first|1st|original)\s+(one|payment|charge|transaction|capture)\b`)
	bothRe    = regexp.MustCompile(`(?i)\b(both|all|each|the two)\s+(of\s+)?(them|payments|charges|transactions|captures)\b|\bboth\b`)
	pronounRe = regexp.MustCompile(`(?i)\b(it|its|that|this|these|those|they|them|there|then|same|so|instead)\b`)
)

// Resolve decides what a message is about. It changes st only to open the case.
func Resolve(text string, st *State, psp *fakepsp.PSP) Resolution {
	var r Resolution
	for _, id := range agent.RouteRe.FindAllString(text, -1) {
		if slices.Contains(r.IDs, id) || slices.Contains(r.Outside, id) || slices.Contains(r.Unknown, id) {
			continue
		}
		merchant := id
		if strings.HasPrefix(id, "pay_") {
			p, err := psp.Payment(id)
			if err != nil {
				r.Unknown = append(r.Unknown, id)
				continue
			}
			merchant = p.MerchantID
		} else if _, err := psp.Merchant(id); err != nil {
			r.Unknown = append(r.Unknown, id)
			continue
		}
		if st.Merchant == "" {
			st.Merchant = merchant
		}
		if merchant != st.Merchant {
			r.Outside = append(r.Outside, id)
			continue
		}
		r.IDs = append(r.IDs, id)
	}
	if len(r.IDs) == 0 && len(r.Outside) == 0 && st.Merchant != "" {
		r.IDs = byPosition(text, st, psp)
	}
	r.Focus = st.Focus
	for _, id := range r.IDs {
		if r.Focus == "" || strings.HasPrefix(id, "pay_") {
			r.Focus = id
		}
	}
	return r
}

// byPosition finds "the second payment" among the payments of the order in focus.
func byPosition(text string, st *State, psp *fakepsp.PSP) []string {
	order := orderOf(st, psp)
	if len(order) < 2 {
		return nil
	}
	switch {
	case bothRe.MatchString(text):
		return order
	case secondRe.MatchString(text):
		if len(order) == 2 && st.Focus == order[1] && regexp.MustCompile(`(?i)\b(other|another)\b`).MatchString(text) {
			return order[:1] // "the other one" is the one not in focus
		}
		return order[1:2]
	case firstRe.MatchString(text):
		return order[:1]
	}
	return nil
}

// orderOf lists the payments of the order the conversation is about, oldest first.
func orderOf(st *State, psp *fakepsp.PSP) []string {
	for _, id := range append([]string{st.Focus}, st.Payments...) {
		p, err := psp.Payment(id)
		if err != nil {
			continue
		}
		var ids []string
		for _, x := range psp.PaymentsByOrder(p.MerchantID, p.OrderRef) {
			ids = append(ids, x.ID)
		}
		if len(ids) > 1 {
			return ids
		}
	}
	return nil
}

// InCase reports whether an id belongs to the session's case.
func (st *State) InCase(id string, psp *fakepsp.PSP) bool {
	if !strings.HasPrefix(id, "pay_") {
		return id == st.Merchant
	}
	p, err := psp.Payment(id)
	return err == nil && p.MerchantID == st.Merchant
}

// Query builds the knowledge-base query of a follow-up: its words plus the symptom of what it is about.
func Query(text string, st *State, terms []string) string {
	parts := append([]string{text}, terms...)
	if len(terms) == 0 && st.Topic != "" && vague(text) {
		parts = append(parts, st.Topic)
	}
	return strings.Join(parts, " ")
}

// vague reports that a message says too little to be searched on its own.
func vague(text string) bool {
	words := len(strings.Fields(text))
	return words <= 4 || words <= 14 && pronounRe.MatchString(text)
}

var (
	merchantReplyRe = regexp.MustCompile(`(?i)\b(write|draft|compose|prepare|send|reply|respond|answer|word|phrase)\b.{0,60}\b(merchant|shop|store owner)\b|\b(merchant|shop)('s)?\s+(reply|response|message|answer)\b|\b(reply|message|response|email)\s+(to|for)\s+(the\s+)?(merchant|shop|them)\b|\bwhat (do|should|can) (we|i) (tell|say to|reply to|answer) (the )?(merchant|shop|them)\b`)
	rewriteRe       = regexp.MustCompile(`(?i)^\s*(please\s+)?((now\s+)?(make|keep)\s+(it|that|this)\b|shorter\b|shorten\b|longer\b|more\s+(formal|polite|friendly|detailed)|less\s+|friendlier\b|rewrite\b|rephrase\b|translate\b|simpler\b|simplify\b|in\s+(portuguese|spanish|german|french|polish|italian)\b|(add|remove|mention|drop)\b)`)
)

// wantsMerchantReply reports that the specialist asks for a text to send to the merchant, or to change the
// draft that was just made.
func wantsMerchantReply(text string, lastKind string) bool {
	return merchantReplyRe.MatchString(text) || lastKind == "merchant_reply" && rewriteRe.MatchString(text)
}
