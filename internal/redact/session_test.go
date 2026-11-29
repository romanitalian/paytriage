package redact

import (
	"fmt"
	"strings"
	"testing"
)

func TestContinueDoesNotReuseTokens(t *testing.T) {
	first := New()
	stored := first.Redact("mail a@example.com or b@example.com, call +351 912 345 678")
	r := Continue(stored, "an answer that mentions <EMAIL_2>")
	if got := r.Redact("now c@example.com"); got != "now <EMAIL_3>" {
		t.Fatalf("got %q", got)
	}
	if got := r.Redact("+351 912 000 111"); got != "<PHONE_2>" {
		t.Fatalf("got %q", got)
	}
	if got := r.Restore("old <EMAIL_1>"); got != "old <EMAIL_1>" {
		t.Fatalf("a value from before the restart must stay a placeholder: %q", got)
	}
}

func TestContinueIgnoresAbsurdNumbers(t *testing.T) {
	r := Continue("<EMAIL_99999999999999999999> <EMAIL_4000000000>")
	if got := r.Redact("a@example.com"); got != "<EMAIL_1>" {
		t.Fatalf("got %q", got)
	}
}

// A session keeps its Redactor for a long time, so it must not keep card numbers.
func TestRedactorKeepsNoPAN(t *testing.T) {
	r := New()
	const pan = "4111 1111 1111 1111"
	if a, b := r.Redact(pan), r.Redact("4111111111111111"); a != b || a != "<PAN_1>" {
		t.Fatalf("same card must keep its token: %q %q", a, b)
	}
	if got := r.Restore("<PAN_1>"); got != "4111 •••• •••• 1111" {
		t.Fatalf("restore: %q", got)
	}
	dump := fmt.Sprintf("%+v", *r)
	for _, bad := range []string{pan, "4111111111111111"} {
		if strings.Contains(dump, bad) {
			t.Fatalf("redactor memory holds a card number: %s", dump)
		}
	}
}
