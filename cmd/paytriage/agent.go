package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/fakepsp"
)

// pspSeed fixes the synthetic world so every run and every eval sees the same payments.
const pspSeed = 42

func newPSP() *fakepsp.PSP { return fakepsp.Generate(pspSeed) }

func printDiagnosis(w io.Writer, d agent.Diagnosis, explain bool) error {
	var b strings.Builder
	b.WriteString(d.Text + "\n")
	if cited := d.Answer.CitedSources(); len(cited) > 0 {
		b.WriteString("\nSources:\n")
		for _, i := range cited {
			s := d.Sources[i]
			fmt.Fprintf(&b, "  [%d] %s — %s\n", i+1, s.DocumentID, s.Heading)
		}
	}
	if d.Structured.MerchantReply != "" {
		b.WriteString("\nDraft reply to the merchant:\n  " + strings.ReplaceAll(d.Structured.MerchantReply, "\n", "\n  ") + "\n")
	}
	if explain {
		b.WriteString("\nTool calls:\n")
		for i, s := range d.Steps {
			status := "ok"
			if s.Error != "" {
				status = "error: " + s.Error
			}
			fmt.Fprintf(&b, "  %d. %s %s — %s\n", i+1, s.Tool, s.Args, status)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
