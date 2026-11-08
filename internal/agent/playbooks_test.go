package agent

import (
	"slices"
	"strings"
	"testing"

	"github.com/romanitalian/paytriage/internal/redact"
)

func TestPlaybooksMatch(t *testing.T) {
	a := &Agent{PSP: world}
	for q, want := range map[string][]string{
		"Subscription renewal pay_Exp031a was declined. Why?":                                  {"expired-card-renewal"},
		"Why did payment pay_7Hq2 fail?":                                                       {"acquirer-timeout"},
		"A customer of m_008 says they were charged twice; one of the payments is pay_D0ub1e.": {"duplicate-payment"},
		"Why was payment pay_3Ds023a abandoned?":                                               {"threeds-abandoned"},
		"m_023 says many customers got stuck on the bank page in early October 2026.":          {"threeds-abandoned"},
		"Merchant m_042 reports that no webhooks arrived since the morning of 2026-10-20.":     {"webhook-delivery"},
		"Why was payment pay_Nsf051 declined?":                                                 nil,
	} {
		d := Diagnosis{}
		_, _, hints := a.evidence(q, redact.New(), &d)
		if !slices.Equal(d.Playbooks, want) {
			t.Errorf("%q: playbooks %v, want %v", q, d.Playbooks, want)
		}
		if (hints != "") != (len(want) > 0) {
			t.Errorf("%q: hints %q", q, hints)
		}
	}
}

// The playbook must fetch the line that decides the case, so the model does not have to guess.
func TestPlaybooksFetchDecisiveData(t *testing.T) {
	a := &Agent{PSP: world}
	for q, clue := range map[string]string{
		"Subscription renewal pay_Exp031a was declined. Why?":                                  "client certificate expired",
		"A customer of m_008 says they were charged twice; one of the payments is pay_D0ub1e.": "pay_D0ub2e",
		"m_023 says many customers got stuck on the bank page in early October 2026.":          "csp violation",
		"Why did payment pay_7Hq2 fail?":                                                       "exceeds timeout",
	} {
		d := Diagnosis{}
		bundle, _, _ := a.evidence(q, redact.New(), &d)
		if !strings.Contains(bundle, clue) {
			t.Errorf("%q: bundle lacks %q", q, clue)
		}
	}
}
