package agent

import (
	"regexp"
	"strings"
)

var (
	headingRe = regexp.MustCompile(`(?im)^[ \t]*(?:#+[ \t]*)?(?:\*\*)?(cause|evidence|what to do)(?:\*\*)?:(?:\*\*)?[ \t]*`)
	itemRe    = regexp.MustCompile(`^\s*(?:[-*•]|\d+[.)])\s+`)
	markerRe  = regexp.MustCompile(`[ \t]*\[\d+\](?:,[ \t]*\[\d+\])*`)
	periodRe  = regexp.MustCompile("[.!?]\\)?\\s+([A-Z`])")
)

// sections reads the diagnosis in the format the prompt asks for. It reports false when a part is missing, repeated or
// out of order, because then code cannot tell which text belongs where.
func sections(text string) (Structured, bool) {
	heads := headingRe.FindAllStringSubmatchIndex(text, -1)
	if len(heads) != 3 || strings.TrimSpace(text[:heads[0][0]]) != "" {
		return Structured{}, false
	}
	var parts [3]string
	for i, want := range []string{"cause", "evidence", "what to do"} {
		if !strings.EqualFold(text[heads[i][2]:heads[i][3]], want) {
			return Structured{}, false
		}
		end := len(text)
		if i < 2 {
			end = heads[i+1][0]
		}
		parts[i] = strings.TrimSpace(markerRe.ReplaceAllString(text[heads[i][1]:end], ""))
	}
	st := Structured{RootCause: strings.Join(strings.Fields(parts[0]), " "), Evidence: items(parts[1]), Actions: items(parts[2])}
	return st, st.RootCause != "" && len(st.Evidence) > 0 && len(st.Actions) > 0
}

// items splits a list into its points, and a paragraph into sentences. A line without a bullet continues the point
// above it.
func items(s string) []string {
	var out []string
	list := false
	for _, line := range strings.Split(s, "\n") {
		text := strings.TrimSpace(itemRe.ReplaceAllString(line, ""))
		if text == "" {
			continue
		}
		if bullet := itemRe.MatchString(line); bullet || len(out) == 0 || !list {
			list = list || bullet
			out = append(out, text)
			continue
		}
		out[len(out)-1] += " " + text
	}
	if list {
		return out
	}
	var sentences []string
	for _, p := range out {
		for m := periodRe.FindStringSubmatchIndex(p); m != nil; m = periodRe.FindStringSubmatchIndex(p) {
			sentences = append(sentences, strings.TrimSpace(p[:m[2]]))
			p = p[m[2]:]
		}
		sentences = append(sentences, p)
	}
	return sentences
}
