package llm

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	// [1], [1][3], [1, 3], [1,3]
	markerRe = regexp.MustCompile(`\[\s*\d+(?:\s*,\s*\d+)*\s*\]`)
	numRe    = regexp.MustCompile(`\d+`)
	// Some models still emit their reasoning inline even with thinking off.
	thinkRe = regexp.MustCompile(`(?s)<think>.*?</think>`)
)

// minSupport is the share of a sentence's content words that must appear in the cited source.
// A lexical check, not a semantic one: it catches citations to the wrong source, not subtle errors.
// The M2 judge measures citation precision properly.
const minSupport = 0.4

// Parse splits model output into segments at citation markers and validates each marker.
func Parse(content string, sources []Source) Answer {
	content = strings.TrimSpace(thinkRe.ReplaceAllString(content, ""))
	ans := Answer{Raw: content}
	ans.NotFound = strings.HasPrefix(content, strings.TrimSuffix(NotFound, "."))

	last := 0
	var cur *Segment
	for _, m := range markerRe.FindAllStringIndex(content, -1) {
		// Spaces before a marker belong to it ("text [1]" renders as "text[1]"), and markers separated
		// only by spaces ("[1] [2]") cite the same claim.
		if text := strings.TrimRight(content[last:m[0]], " \t"); text != "" {
			ans.Segments = append(ans.Segments, Segment{Text: text})
			cur = &ans.Segments[len(ans.Segments)-1]
		}
		last = m[1]
		if cur == nil {
			// A marker before any text: attach to an empty first segment.
			ans.Segments = append(ans.Segments, Segment{})
			cur = &ans.Segments[0]
		}
		for _, n := range numRe.FindAllString(content[m[0]:m[1]], -1) {
			idx, _ := strconv.Atoi(n)
			idx--
			if idx < 0 || idx >= len(sources) {
				ans.InvalidMarkers++
				continue
			}
			cur.Citations = append(cur.Citations, Citation{
				Source:    idx,
				Supported: supports(lastSentence(cur.Text), sources[idx]),
			})
		}
	}
	if tail := content[last:]; tail != "" {
		ans.Segments = append(ans.Segments, Segment{Text: tail})
	}
	return ans
}

// lastSentence is the claim a trailing marker refers to.
func lastSentence(s string) string {
	s = strings.TrimSpace(s)
	cut := strings.LastIndexAny(strings.TrimRight(s, ".!?:"), ".!?\n")
	if cut >= 0 {
		return s[cut+1:]
	}
	return s
}

func supports(sentence string, src Source) bool {
	words := contentWords(sentence)
	if len(words) == 0 {
		return true // nothing to check, e.g. a bare list item "Step 3."
	}
	hay := contentWordSet(src.Heading + " " + src.Body)
	hit := 0
	for _, w := range words {
		if hay[w] {
			hit++
		}
	}
	return float64(hit)/float64(len(words)) >= minSupport
}

var stopwords = map[string]bool{
	"the": true, "and": true, "for": true, "that": true, "this": true, "with": true, "from": true, "your": true,
	"you": true, "are": true, "was": true, "were": true, "will": true, "would": true, "should": true, "could": true,
	"have": true, "has": true, "had": true, "not": true, "but": true, "can": true, "into": true, "then": true,
	"than": true, "when": true, "what": true, "which": true, "their": true, "them": true, "they": true, "its": true,
	"also": true, "only": true, "any": true, "all": true, "each": true, "there": true, "these": true, "those": true,
	"been": true, "being": true, "does": true, "did": true, "about": true, "after": true, "before": true, "use": true,
}

func tokenize(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
	})
}

func contentWords(s string) []string {
	var out []string
	for _, w := range tokenize(s) {
		if (len(w) >= 3 || isDigits(w)) && !stopwords[w] {
			out = append(out, stem(w))
		}
	}
	return out
}

func contentWordSet(s string) map[string]bool {
	set := map[string]bool{}
	for _, w := range contentWords(s) {
		set[w] = true
	}
	return set
}

// stem is a crude suffix strip so "timeouts"/"timeout" and "declined"/"decline" match.
func stem(w string) string {
	for _, suf := range []string{"ing", "ed", "es", "s"} {
		if len(w) > len(suf)+3 && strings.HasSuffix(w, suf) {
			return w[:len(w)-len(suf)]
		}
	}
	return w
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func uniqueSources(cs []Citation) []int {
	seen := map[int]bool{}
	var out []int
	for _, c := range cs {
		if !seen[c.Source] {
			seen[c.Source] = true
			out = append(out, c.Source)
		}
	}
	// Small n: insertion sort keeps this dependency-free.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}
