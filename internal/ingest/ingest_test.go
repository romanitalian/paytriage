package ingest

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

const sample = `---
title: Webhook delivery failures
doc_type: runbook
updated: 2026-08-27
owner: payments-oncall
tags: [webhook, "502"]
---

# Webhook delivery failures

Intro paragraph.

## Diagnose

Step one.

` + "```" + `
# not a heading inside a fence
` + "```" + `

### Status codes

| Status | Cause |
|---|---|
| 502 | endpoint down |

### Queue

Check the queue.

## Mitigate

Pause the endpoint.
`

func TestParseDocument(t *testing.T) {
	doc, err := ParseDocument("runbooks/webhooks.md", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if doc.ID != "runbooks/webhooks" || doc.DocType != "runbook" || doc.Title != "Webhook delivery failures" {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	if doc.Updated.Format("2006-01-02") != "2026-08-27" || len(doc.Tags) != 2 || doc.Tags[1] != "502" {
		t.Fatalf("front matter: %+v", doc)
	}
	if len(doc.SHA256) != 64 || strings.Contains(doc.Body, "doc_type:") {
		t.Fatalf("sha or body wrong")
	}
}

func TestParseDocumentErrors(t *testing.T) {
	cases := map[string]string{
		"runbooks/a.md":  "no front matter",
		"runbooks/b.md":  "---\ntitle: x\ndoc_type: postmortem\nupdated: 2026-01-01\n---\nbody",
		"runbooks/c.md":  "---\ntitle: x\ndoc_type: runbook\nupdated: yesterday\n---\nbody",
		"misc/d.md":      "---\ntitle: x\ndoc_type: runbook\nupdated: 2026-01-01\n---\nbody",
		"reference/e.md": "---\ndoc_type: reference\nupdated: 2026-01-01\n---\nbody",
	}
	for p, raw := range cases {
		if _, err := ParseDocument(p, []byte(raw)); err == nil {
			t.Errorf("%s: expected an error", p)
		}
	}
}

func TestChunkSectionsNoMerge(t *testing.T) {
	doc, _ := ParseDocument("runbooks/webhooks.md", []byte(sample))
	cfg := DefaultChunkConfig
	cfg.MinMerge = false
	chunks := ChunkDocument(doc, cfg)

	want := []string{
		"Webhook delivery failures",
		"Webhook delivery failures › Diagnose",
		"Webhook delivery failures › Diagnose › Status codes",
		"Webhook delivery failures › Diagnose › Queue",
		"Webhook delivery failures › Mitigate",
	}
	if len(chunks) != len(want) {
		t.Fatalf("got %d chunks: %+v", len(chunks), chunks)
	}
	for i, c := range chunks {
		if c.Heading != want[i] || c.Ord != i {
			t.Errorf("chunk %d heading %q, want %q", i, c.Heading, want[i])
		}
	}
	if !strings.Contains(chunks[1].Body, "# not a heading inside a fence") {
		t.Error("fenced line was treated as a heading")
	}
	if !strings.Contains(chunks[2].Body, "| 502 | endpoint down |") {
		t.Error("table lost")
	}
}

func TestChunkMergeSiblings(t *testing.T) {
	doc, _ := ParseDocument("runbooks/webhooks.md", []byte(sample))

	// Budget fits the Diagnose subtree but not Diagnose + Mitigate.
	diagnose := "## Diagnose\n\nStep one.\n\n```\n# not a heading inside a fence\n```\n\n### Status codes\n\n| Status | Cause |\n|---|---|\n| 502 | endpoint down |\n\n### Queue\n\nCheck the queue."
	cfg := ChunkConfig{MaxTokens: EstimateTokens(diagnose) + 2, Overlap: 0.15, MinMerge: true}
	chunks := ChunkDocument(doc, cfg)
	var found bool
	for _, c := range chunks {
		if strings.Contains(c.Body, "| 502 |") && strings.Contains(c.Body, "Check the queue.") {
			found = true
			if c.Heading != "Webhook delivery failures › Diagnose" {
				t.Errorf("merged heading = %q", c.Heading)
			}
		}
		if strings.Contains(c.Body, "Check the queue.") && strings.Contains(c.Body, "Pause the endpoint.") {
			t.Error("merged past the budget")
		}
	}
	if !found {
		t.Fatalf("siblings not merged: %+v", chunks)
	}

	// With an 800-token budget a short runbook becomes one chunk labelled with its title.
	all := ChunkDocument(doc, ChunkConfig{MaxTokens: 800, Overlap: 0.15, MinMerge: true})
	if len(all) != 1 || all[0].Heading != "Webhook delivery failures" {
		t.Fatalf("default config: %d chunks, first heading %q", len(all), all[0].Heading)
	}
}

func TestSplitLargeSectionWithOverlap(t *testing.T) {
	var b strings.Builder
	b.WriteString("---\ntitle: Big\ndoc_type: reference\nupdated: 2026-01-01\n---\n# Big\n\n## Part\n\n")
	for i := 0; i < 40; i++ {
		b.WriteString("Paragraph ")
		b.WriteString(strings.Repeat("word ", 40))
		b.WriteString("end.\n\n")
	}
	doc, err := ParseDocument("reference/big.md", []byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	cfg := ChunkConfig{MaxTokens: 200, Overlap: 0.15, MinMerge: true}
	chunks := ChunkDocument(doc, cfg)
	if len(chunks) < 5 {
		t.Fatalf("expected the section to be split, got %d chunks", len(chunks))
	}
	for i, c := range chunks {
		if c.Tokens > cfg.MaxTokens {
			t.Errorf("chunk %d has %d tokens > %d", i, c.Tokens, cfg.MaxTokens)
		}
		if c.Heading != "Big › Part" {
			t.Errorf("chunk %d heading %q", i, c.Heading)
		}
	}
	// Consecutive pieces share at least one paragraph.
	first := strings.Split(chunks[0].Body, "\n\n")
	if !strings.HasPrefix(chunks[1].Body, first[len(first)-1]) {
		t.Error("no overlap between piece 0 and 1")
	}
}

func TestChunkConfigID(t *testing.T) {
	if got := DefaultChunkConfig.ID(); got != "md-400-15" {
		t.Fatalf("ID = %q", got)
	}
	if got := (ChunkConfig{MaxTokens: 400, Overlap: 0.15}).ID(); got != "md-400-15-nomerge" {
		t.Fatalf("ID = %q", got)
	}
}

// The real corpus must always parse and chunk within bounds.
func TestRealCorpus(t *testing.T) {
	docs, err := LoadCorpus(os.DirFS("../../corpus"))
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) < 11 {
		t.Fatalf("only %d docs", len(docs))
	}
	for _, max := range []int{400, 800} {
		cfg := ChunkConfig{MaxTokens: max, Overlap: 0.15, MinMerge: true}
		n, tok := 0, 0
		for _, d := range docs {
			for _, c := range ChunkDocument(d, cfg) {
				n++
				tok += c.Tokens
				if c.Tokens > cfg.MaxTokens || strings.TrimSpace(c.Body) == "" {
					t.Errorf("%s chunk %d: %d tokens", d.ID, c.Ord, c.Tokens)
				}
			}
		}
		t.Logf("%s: %d docs -> %d chunks, avg %d tokens", cfg.ID(), len(docs), n, tok/n)
	}
}

func TestLoadCorpusCollectsErrors(t *testing.T) {
	fsys := fstest.MapFS{
		"runbooks/ok.md":  {Data: []byte("---\ntitle: ok\ndoc_type: runbook\nupdated: 2026-01-01\n---\nbody")},
		"runbooks/bad.md": {Data: []byte("nope")},
		"notes.txt":       {Data: []byte("ignored")},
	}
	if _, err := LoadCorpus(fsys); err == nil || !strings.Contains(err.Error(), "bad.md") {
		t.Fatalf("err = %v", err)
	}
}
