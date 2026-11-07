// Package redact replaces card numbers and personal data with tokens before text reaches an LLM.
//
// A Redactor lives for one request. The same value always gets the same token within it
// (<PAN_1>, <EMAIL_1>, …), so the model can still tell two cards apart. Restore puts values back
// for display, except card numbers, which are only ever shown masked.
//
// What counts as a card number: a run of 13–19 digits, optionally split into groups by single
// spaces or dashes, that passes the Luhn check. Runs are delimited by any other character,
// so a payment id like pay_7Hq2 or a date never matches. ContainsPAN uses the same rule,
// which is what the "no PAN in any prompt" guard test relies on.
package redact

import (
	"fmt"
	"regexp"
	"strings"
)

// Kind is the category of a redacted value.
type Kind string

// Token kinds, in the order they are applied.
const (
	KindEmail Kind = "EMAIL"
	KindIBAN  Kind = "IBAN"
	KindPhone Kind = "PHONE"
	KindPAN   Kind = "PAN"
)

var (
	emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	// IBAN: country code, two check digits, 11–30 alphanumerics, optionally in groups of four.
	ibanRe = regexp.MustCompile(`\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]){11,30}\b`)
	// Phones only in international form (+ and country code): local formats collide with ids and amounts.
	phoneRe = regexp.MustCompile(`\+\d{1,3}(?:[ .-]?\(?\d+\)?){2,6}`)
	// A run of digit groups joined by single spaces or dashes.
	digitRunRe = regexp.MustCompile(`\d+(?:[ -]\d+)*`)
	groupRe    = regexp.MustCompile(`\d+`)
	tokenRe    = regexp.MustCompile(`<(EMAIL|IBAN|PHONE|PAN)_(\d+)>`)
)

// Redactor holds the token mapping for one request. Not safe for concurrent use.
type Redactor struct {
	byValue map[string]string // normalized value -> token
	byToken map[string]string // token -> original value
	counter map[Kind]int
}

// New returns an empty Redactor.
func New() *Redactor {
	return &Redactor{
		byValue: map[string]string{},
		byToken: map[string]string{},
		counter: map[Kind]int{},
	}
}

// Redact returns s with every sensitive value replaced by a token.
func (r *Redactor) Redact(s string) string {
	s = emailRe.ReplaceAllStringFunc(s, func(m string) string { return r.token(KindEmail, strings.ToLower(m), m) })
	s = ibanRe.ReplaceAllStringFunc(s, func(m string) string {
		norm := strings.ReplaceAll(m, " ", "")
		if !validIBAN(norm) {
			return m
		}
		return r.token(KindIBAN, norm, m)
	})
	s = phoneRe.ReplaceAllStringFunc(s, func(m string) string {
		if n := countDigits(m); n < 8 || n > 15 {
			return m
		}
		return r.token(KindPhone, onlyDigits(m), m)
	})
	return replacePANs(s, func(span, digits string) string { return r.token(KindPAN, digits, span) })
}

// Restore puts original values back for display. Card numbers come back masked.
func (r *Redactor) Restore(s string) string {
	return tokenRe.ReplaceAllStringFunc(s, func(tok string) string {
		orig, ok := r.byToken[tok]
		if !ok {
			return tok
		}
		if strings.HasPrefix(tok, "<PAN_") {
			return MaskPAN(orig)
		}
		return orig
	})
}

// Counts reports how many distinct values of each kind were redacted.
func (r *Redactor) Counts() map[Kind]int {
	out := make(map[Kind]int, len(r.counter))
	for k, v := range r.counter {
		out[k] = v
	}
	return out
}

func (r *Redactor) token(k Kind, norm, orig string) string {
	key := string(k) + ":" + norm
	if t, ok := r.byValue[key]; ok {
		return t
	}
	r.counter[k]++
	t := fmt.Sprintf("<%s_%d>", k, r.counter[k])
	r.byValue[key] = t
	r.byToken[t] = orig
	return t
}

// ContainsPAN reports whether s contains a Luhn-valid card number by the package's rule.
func ContainsPAN(s string) bool {
	found := false
	replacePANs(s, func(span, _ string) string { found = true; return span })
	return found
}

// MaskPAN shows only the last four digits: "4111 •••• •••• 1111" style for 16 digits.
func MaskPAN(pan string) string {
	d := onlyDigits(pan)
	if len(d) < 13 {
		return "••••"
	}
	return d[:4] + " •••• •••• " + d[len(d)-4:]
}

// replacePANs finds card numbers in s and replaces each span with repl(span, digits).
func replacePANs(s string, repl func(span, digits string) string) string {
	var b strings.Builder
	last := 0
	for _, run := range digitRunRe.FindAllStringIndex(s, -1) {
		groups := groupRe.FindAllStringIndex(s[run[0]:run[1]], -1)
		for i := 0; i < len(groups); {
			end, ok := longestPAN(s[run[0]:run[1]], groups, i)
			if !ok {
				i++
				continue
			}
			spanStart, spanEnd := run[0]+groups[i][0], run[0]+groups[end][1]
			b.WriteString(s[last:spanStart])
			span := s[spanStart:spanEnd]
			b.WriteString(repl(span, onlyDigits(span)))
			last = spanEnd
			i = end + 1
		}
	}
	b.WriteString(s[last:])
	return b.String()
}

// longestPAN returns the largest j such that groups[i..j] form a valid PAN.
func longestPAN(run string, groups [][]int, i int) (int, bool) {
	for j := len(groups) - 1; j >= i; j-- {
		var d strings.Builder
		for g := i; g <= j; g++ {
			d.WriteString(run[groups[g][0]:groups[g][1]])
		}
		if n := d.Len(); n >= 13 && n <= 19 && luhn(d.String()) {
			return j, true
		}
	}
	return 0, false
}

func luhn(d string) bool {
	sum, double := 0, false
	for i := len(d) - 1; i >= 0; i-- {
		n := int(d[i] - '0')
		if double {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		double = !double
	}
	return sum%10 == 0
}

// validIBAN checks the ISO 13616 mod-97 checksum.
func validIBAN(iban string) bool {
	if len(iban) < 15 || len(iban) > 34 {
		return false
	}
	rearranged := iban[4:] + iban[:4]
	rem := 0
	for _, c := range rearranged {
		switch {
		case c >= '0' && c <= '9':
			rem = (rem*10 + int(c-'0')) % 97
		case c >= 'A' && c <= 'Z':
			v := int(c-'A') + 10
			rem = (rem*100 + v) % 97
		default:
			return false
		}
	}
	return rem == 1
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func countDigits(s string) int { return len(onlyDigits(s)) }
