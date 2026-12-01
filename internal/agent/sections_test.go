package agent

import (
	"reflect"
	"testing"
)

func TestSectionsReadsTheAnswerFormat(t *testing.T) {
	got, ok := sections("Cause: The endpoint of m_042 returned 502[1], [2].\nRetries piled up.\n\nEvidence: \n- 8 attempts failed (search_logs)[1].\n  The last at 10:20.\n- Payment captured [2].\n\nWhat to do:\n1. Tell the merchant.\n2. Watch the queue.")
	want := Structured{
		RootCause: "The endpoint of m_042 returned 502. Retries piled up.",
		Evidence:  []string{"8 attempts failed (search_logs). The last at 10:20.", "Payment captured."},
		Actions:   []string{"Tell the merchant.", "Watch the queue."},
	}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %+v", ok, got)
	}
}

func TestSectionsSplitsAParagraphIntoSentences(t *testing.T) {
	got, ok := sections("**Cause:** x.\n**Evidence:** Timeout rate 33.8% (provider_status). `kestrel` was slow, e.g. at 02:00. Failover was off.\n**What to do:** Tell the merchant.")
	want := []string{"Timeout rate 33.8% (provider_status).", "`kestrel` was slow, e.g. at 02:00.", "Failover was off."}
	if !ok || !reflect.DeepEqual(got.Evidence, want) || got.RootCause != "x." {
		t.Fatalf("%v %+v", ok, got)
	}
}

func TestSectionsRefusesWhatItCannotRead(t *testing.T) {
	for _, s := range []string{
		"",
		"The payment failed.",
		"Cause: x.\nWhat to do:\n1. y.",
		"Evidence: e.\nCause: x.\nWhat to do: y.",
		"Cause: x.\nEvidence:\nWhat to do: y.",
		"Cause: x.\nCause: z.\nEvidence: e.\nWhat to do: y.",
		"Sure, here it is:\nCause: x.\nEvidence: e.\nWhat to do: y.",
	} {
		if got, ok := sections(s); ok {
			t.Errorf("%q read as %+v", s, got)
		}
	}
}
