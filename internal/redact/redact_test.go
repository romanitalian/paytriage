package redact

import (
	"strings"
	"testing"
)

// Card numbers below are public test numbers (Luhn-valid, not real cards).
func TestRedactPAN(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"plain", "card 4111111111111111 declined", "card <PAN_1> declined"},
		{"spaces", "card 4111 1111 1111 1111 declined", "card <PAN_1> declined"},
		{"dashes", "card 5555-5555-5555-4444.", "card <PAN_1>."},
		{"amex 15", "amex 378282246310005", "amex <PAN_1>"},
		{"trailing number kept", "4111 1111 1111 1111 2026", "<PAN_1> 2026"},
		{"luhn invalid kept", "ref 4111111111111112", "ref 4111111111111112"},
		{"too short kept", "order 411111111111", "order 411111111111"},
		{"payment id kept", "pay_7Hq2 m_042 code 91", "pay_7Hq2 m_042 code 91"},
		{"date kept", "2026-10-14 02:10 UTC", "2026-10-14 02:10 UTC"},
		{"amount kept", "PLN 249.00 at 02:21", "PLN 249.00 at 02:21"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := New().Redact(c.in); got != c.want {
				t.Fatalf("Redact(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestSameValueSameToken(t *testing.T) {
	r := New()
	got := r.Redact("4111111111111111 then 4111 1111 1111 1111 then 5555555555554444")
	want := "<PAN_1> then <PAN_1> then <PAN_2>"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if r.Counts()[KindPAN] != 2 {
		t.Fatalf("counts = %v", r.Counts())
	}
}

func TestRedactOtherPII(t *testing.T) {
	in := "Customer Jane.Doe@Example.com, +44 20 7946 0958, IBAN DE89 3704 0044 0532 0130 00 and GB82WEST12345698765432."
	r := New()
	got := r.Redact(in)
	for _, leak := range []string{"Jane.Doe", "7946", "DE89", "GB82"} {
		if strings.Contains(got, leak) {
			t.Fatalf("leaked %q in %q", leak, got)
		}
	}
	for _, tok := range []string{"<EMAIL_1>", "<PHONE_1>", "<IBAN_1>", "<IBAN_2>"} {
		if !strings.Contains(got, tok) {
			t.Fatalf("missing %s in %q", tok, got)
		}
	}
	if back := r.Restore(got); back != in {
		t.Fatalf("Restore = %q, want %q", back, in)
	}
}

func TestInvalidIBANKept(t *testing.T) {
	in := "DE00370400440532013000"
	if got := New().Redact(in); got != in {
		t.Fatalf("invalid IBAN redacted: %q", got)
	}
}

func TestRestoreMasksPAN(t *testing.T) {
	r := New()
	red := r.Redact("charged 4111 1111 1111 1111 twice")
	if got := r.Restore(red); got != "charged 4111 •••• •••• 1111 twice" {
		t.Fatalf("Restore = %q", got)
	}
}

func TestUnknownTokenUntouched(t *testing.T) {
	if got := New().Restore("model wrote <PAN_9>"); got != "model wrote <PAN_9>" {
		t.Fatalf("got %q", got)
	}
}

func TestContainsPAN(t *testing.T) {
	if !ContainsPAN("x 4111-1111-1111-1111 y") {
		t.Fatal("missed PAN")
	}
	if ContainsPAN("pay_7Hq2 4111111111111112 2026-10-14") {
		t.Fatal("false positive")
	}
	if ContainsPAN(New().Redact("x 4111 1111 1111 1111 y")) {
		t.Fatal("PAN survived redaction")
	}
}

func FuzzRedactRemovesPANs(f *testing.F) {
	f.Add("card 4111 1111 1111 1111 and 5555-5555-5555-4444")
	f.Add("378282246310005;6011111111111117")
	f.Fuzz(func(t *testing.T, s string) {
		if out := New().Redact(s); ContainsPAN(out) {
			t.Fatalf("PAN left after redaction: %q -> %q", s, out)
		}
	})
}
