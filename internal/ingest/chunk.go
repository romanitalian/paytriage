package ingest

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// ChunkConfig controls the heading-aware chunker.
type ChunkConfig struct {
	MaxTokens  int     // upper bound per chunk
	Overlap    float64 // share of MaxTokens repeated at the start of the next piece when a section is split
	MinMerge   bool    // merge adjacent sibling sections while they fit in MaxTokens
	HeadingSep string  // breadcrumb separator
}

// DefaultChunkConfig is the M1 baseline: 400 tokens, 15 % overlap, merge on. At 800 most v0 runbooks
// collapse into a single chunk, which makes citations point at whole documents; M2 compares both.
var DefaultChunkConfig = ChunkConfig{MaxTokens: 400, Overlap: 0.15, MinMerge: true, HeadingSep: " › "}

// ID names the config so chunks made with different settings can coexist in the store.
func (c ChunkConfig) ID() string {
	merge := ""
	if !c.MinMerge {
		merge = "-nomerge"
	}
	return fmt.Sprintf("md-%d-%d%s", c.MaxTokens, int(c.Overlap*100+0.5), merge)
}

// Chunk is one retrievable piece of a document.
type Chunk struct {
	Ord     int
	Heading string // breadcrumb: "Acquirer timeouts and code 91 spikes › Mitigate"
	Body    string
	Tokens  int
}

// EstimateTokens approximates the token count (about four characters per token for English).
// Good enough for sizing chunks; usage accounting uses the API's real numbers.
func EstimateTokens(s string) int {
	return (utf8.RuneCountInString(s) + 3) / 4
}

type section struct {
	path  []string // heading texts from level 2 down; empty for the intro
	level int      // heading level, 1 for the intro
	text  string   // content including its own heading line
}

// ChunkDocument splits a document body into chunks.
//
// Sections form a tree by heading level. With MinMerge, a subtree that fits in MaxTokens becomes one
// chunk labelled with its own heading; otherwise its children are packed in order into chunks that fit,
// labelled with the parent heading (or the child's, when a chunk holds one child), and children that
// are too big on their own are processed the same way. Without MinMerge every section is its own chunk.
// A single section larger than MaxTokens is split by paragraphs with overlap.
func ChunkDocument(doc Document, cfg ChunkConfig) []Chunk {
	if cfg.HeadingSep == "" {
		cfg.HeadingSep = DefaultChunkConfig.HeadingSep
	}
	secs := splitSections(doc.Body)

	var groups []group
	if cfg.MinMerge {
		groups = packTree(buildTree(secs), cfg.MaxTokens)
	} else {
		for _, s := range secs {
			groups = append(groups, group{path: s.path, text: s.text})
		}
	}

	var out []Chunk
	for _, g := range groups {
		heading := strings.Join(append([]string{doc.Title}, g.path...), cfg.HeadingSep)
		for _, piece := range splitToFit(g.text, cfg) {
			out = append(out, Chunk{Ord: len(out), Heading: heading, Body: piece, Tokens: EstimateTokens(piece)})
		}
	}
	return out
}

// splitSections cuts the body at headings of level 2 and deeper. The H1 (normally equal to the title)
// is dropped from the text; anything before the first H2 becomes the intro section.
func splitSections(body string) []section {
	var secs []section
	cur := section{level: 1}
	var buf strings.Builder
	var stack []string // heading path by level-2 offset
	inFence := false

	flush := func() {
		text := strings.TrimSpace(buf.String())
		if text != "" {
			cur.text = text
			secs = append(secs, cur)
		}
		buf.Reset()
	}

	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		}
		level, title := headingOf(line)
		if inFence || level == 0 {
			buf.WriteString(line)
			buf.WriteByte('\n')
			continue
		}
		if level == 1 {
			continue // document title; the breadcrumb already carries it
		}
		flush()
		depth := level - 2
		if depth > len(stack) {
			depth = len(stack)
		}
		stack = append(stack[:depth], title)
		cur = section{path: append([]string(nil), stack...), level: level}
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
	flush()
	return secs
}

func headingOf(line string) (int, string) {
	if !strings.HasPrefix(line, "#") {
		return 0, ""
	}
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	if n > 6 || n >= len(line) || line[n] != ' ' {
		return 0, ""
	}
	return n, strings.TrimSpace(line[n:])
}

// node is a section with its sub-sections.
type node struct {
	section
	children []*node
}

// group is the text of one future chunk (before size splitting) and its heading path.
type group struct {
	path []string
	text string
}

func buildTree(secs []section) *node {
	root := &node{section: section{level: 1}}
	stack := []*node{root}
	for _, s := range secs {
		if s.level == 1 { // intro text before the first H2
			root.text = s.text
			continue
		}
		n := &node{section: s}
		for len(stack) > 1 && stack[len(stack)-1].level >= s.level {
			stack = stack[:len(stack)-1]
		}
		parent := stack[len(stack)-1]
		parent.children = append(parent.children, n)
		stack = append(stack, n)
	}
	return root
}

func subtreeText(n *node) string {
	parts := make([]string, 0, len(n.children)+1)
	if n.text != "" {
		parts = append(parts, n.text)
	}
	for _, c := range n.children {
		parts = append(parts, subtreeText(c))
	}
	return strings.Join(parts, "\n\n")
}

func packTree(n *node, maxTokens int) []group {
	whole := subtreeText(n)
	if whole == "" {
		return nil
	}
	if EstimateTokens(whole) <= maxTokens {
		return []group{{path: n.path, text: whole}}
	}

	var out []group
	var cur []string
	var curPaths [][]string
	flush := func() {
		if len(cur) == 0 {
			return
		}
		path := n.path
		if len(curPaths) == 1 {
			path = curPaths[0]
		}
		out = append(out, group{path: path, text: strings.Join(cur, "\n\n")})
		cur, curPaths = nil, nil
	}
	add := func(text string, path []string) {
		cur = append(cur, text)
		curPaths = append(curPaths, path)
	}

	if n.text != "" {
		add(n.text, n.path)
	}
	for _, c := range n.children {
		st := subtreeText(c)
		if EstimateTokens(st) > maxTokens {
			flush()
			out = append(out, packTree(c, maxTokens)...)
			continue
		}
		if len(cur) > 0 && EstimateTokens(strings.Join(append(append([]string(nil), cur...), st), "\n\n")) > maxTokens {
			flush()
		}
		add(st, c.path)
	}
	flush()
	return out
}

// splitToFit returns text as is when it fits, otherwise packs paragraph blocks (tables and fenced
// code stay whole) into pieces of at most MaxTokens, repeating the last blocks as overlap.
func splitToFit(text string, cfg ChunkConfig) []string {
	if EstimateTokens(text) <= cfg.MaxTokens {
		return []string{text}
	}
	blocks := splitBlocks(text, cfg.MaxTokens)
	overlap := int(float64(cfg.MaxTokens) * cfg.Overlap)

	var pieces []string
	var cur []string
	curTok := 0
	for _, b := range blocks {
		bt := EstimateTokens(b)
		if curTok > 0 && curTok+bt > cfg.MaxTokens {
			pieces = append(pieces, strings.Join(cur, "\n\n"))
			// Carry trailing blocks that fit in the overlap budget.
			var carry []string
			ct := 0
			for i := len(cur) - 1; i >= 0; i-- {
				t := EstimateTokens(cur[i])
				if ct+t > overlap || ct+t+bt > cfg.MaxTokens {
					break
				}
				carry = append([]string{cur[i]}, carry...)
				ct += t
			}
			cur, curTok = carry, ct
		}
		cur = append(cur, b)
		curTok += bt
	}
	if len(cur) > 0 {
		pieces = append(pieces, strings.Join(cur, "\n\n"))
	}
	return pieces
}

// splitBlocks splits at blank lines outside code fences; a block larger than maxTokens is cut by lines.
func splitBlocks(text string, maxTokens int) []string {
	var blocks []string
	var buf strings.Builder
	inFence := false
	flush := func() {
		if b := strings.TrimSpace(buf.String()); b != "" {
			blocks = append(blocks, hardSplit(b, maxTokens)...)
		}
		buf.Reset()
	}
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			inFence = !inFence
		}
		if t == "" && !inFence {
			flush()
			continue
		}
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
	flush()
	return blocks
}

func hardSplit(block string, maxTokens int) []string {
	if EstimateTokens(block) <= maxTokens {
		return []string{block}
	}
	var out []string
	var buf strings.Builder
	for _, line := range strings.Split(block, "\n") {
		if buf.Len() > 0 && EstimateTokens(buf.String()+line) > maxTokens {
			out = append(out, strings.TrimSpace(buf.String()))
			buf.Reset()
		}
		// A single line longer than the budget is cut by characters.
		for EstimateTokens(line) > maxTokens {
			cut := maxTokens * 4
			out = append(out, line[:cut])
			line = line[cut:]
		}
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
	if s := strings.TrimSpace(buf.String()); s != "" {
		out = append(out, s)
	}
	return out
}
