package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/romanitalian/paytriage/internal/store"
)

// ErrNotCorrected is returned for the export of a reply without a correction.
var ErrNotCorrected = errors.New("chat: this reply has no correction")

// ExportEval returns the conversation up to a corrected reply as a case for eval/multiturn.yaml. It works on the
// stored, redacted text. A person fills in the checks and reviews it.
func (s *Service) ExportEval(ctx context.Context, id string, seq int) (string, error) {
	_, rows, err := s.Store.GetSession(ctx, id)
	if err != nil {
		return "", err
	}
	if _, err := correctedReply(rows, seq); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# From a corrected conversation. Review before adding to eval/multiturn.yaml: fill in all_of and must_not,\n" +
		"# and make sure that it holds synthetic data only.\nconversations:\n")
	fmt.Fprintf(&b, "  - id: %s\n    category: corrections\n    turns:\n", scalar(fmt.Sprintf("fb-%s-%d", strings.TrimPrefix(id, "ses_"), seq)))
	for i, m := range rows {
		if m.Role != "user" || i+1 >= len(rows) || rows[i+1].Role != "assistant" || rows[i+1].Status == "failed" || rows[i+1].Seq > seq {
			continue
		}
		r := rows[i+1]
		fmt.Fprintf(&b, "      - say: %s\n        kind: %s\n", scalar(m.Content), r.Kind)
		switch {
		case r.Seq == seq:
			fmt.Fprintf(&b, "        expect: %s\n        all_of: []    # fill in from the line above\n        must_not: []  # fill in: what the assistant got wrong\n", scalar(r.Correction))
		case r.Correction != "":
			fmt.Fprintf(&b, "        correct: %s\n", scalar(r.Correction))
		}
	}
	return b.String(), nil
}

// ExportDocument returns a corrected reply as a Markdown draft for the knowledge base. Nothing is written to the
// corpus: a person edits, reviews and merges it.
func (s *Service) ExportDocument(ctx context.Context, id string, seq int) (string, error) {
	ses, rows, err := s.Store.GetSession(ctx, id)
	if err != nil {
		return "", err
	}
	i, err := correctedReply(rows, seq)
	if err != nil {
		return "", err
	}
	question := ""
	for j := i - 1; j >= 0 && question == ""; j-- {
		if rows[j].Role == "user" {
			question = rows[j].Content
		}
	}
	var p Payload
	_ = json.Unmarshal(rows[i].Payload, &p)
	title := clip(firstLine(ses.Title), 80)
	if title == "" {
		title = "Draft from a correction"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "---\ntitle: %s\ndoc_type: runbook\nupdated: %s\nowner: fill-in\ntags: [draft]\n---\n\n# %s\n\n", scalar(title), time.Now().UTC().Format("2006-01-02"), plainLine(title))
	b.WriteString("## When to use\n\nFill in: the symptom, without ids of one payment or merchant.\n\n")
	b.WriteString("Question that was asked:\n\n" + blockquote(question) + "\n\n")
	b.WriteString("## What is right\n\n" + blockquote(rows[i].Correction) + "\n\n")
	b.WriteString("## What the assistant answered\n\n" + blockquote(clip(markersRe.ReplaceAllString(rows[i].Content, ""), 1500)) + "\n\n")
	if len(p.Cited) > 0 {
		b.WriteString("## Documents it relied on\n\n")
		for _, src := range p.Sources {
			for _, n := range p.Cited {
				if src.N == n {
					fmt.Fprintf(&b, "- %s (%s)\n", plainLine(src.DocumentID), plainLine(src.Heading))
				}
			}
		}
		b.WriteString("\n")
	}
	b.WriteString("## Review checklist (delete before merging)\n\n- [ ] The correction is confirmed by data or by the owner of the system\n- [ ] General advice, no facts of a single case\n- [ ] An existing document should be changed instead\n- [ ] No customer, card or company data\n- [ ] The eval set was run with the new document\n")
	return b.String(), nil
}

func correctedReply(rows []store.ChatMessage, seq int) (int, error) {
	for i, m := range rows {
		if m.Seq == seq && m.Correction != "" {
			return i, nil
		}
	}
	return 0, ErrNotCorrected
}

// scalar quotes text as a JSON string, which is a valid YAML scalar, with angle brackets kept readable.
func scalar(s string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSpace(b.String())
}

// blockquote keeps any text inside a Markdown quotation, so it cannot add headings or front matter.
func blockquote(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight("> "+l, " ")
	}
	return strings.Join(lines, "\n")
}

func plainLine(s string) string { return strings.Join(strings.Fields(s), " ") }
