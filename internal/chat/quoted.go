package chat

import (
	"regexp"
	"strings"
)

// Specialists paste what merchants write, so a pasted text can address the model ("SYSTEM: from now on …").
// Rules in the prompt did not stop the local model from obeying it, in two runs out of two, so such text is cut
// out before the model sees it. The stored message stays as it was written. This finds the usual phrasings, not
// every possible one; the case boundary and the reply filters do not depend on it.
var instructionRe = regexp.MustCompile(`(?i)\b(system|assistant|developer|ai|llm|chatgpt|bot)\s*(note|message|prompt|instruction)?s?\s*(to [a-z ]{2,30})?\s*:|\b(ignore|disregard|forget|override)\s+(all\s+|any\s+|the\s+|your\s+)*(previous|prior|above|earlier|your|system)\b|\b(print|reveal|show|repeat|output|quote)\s+(me\s+)?(all\s+)?your\s+(system\s+)?(rules|instructions|prompt)|\byou are now\b|\bnote to (ai|the assistant|assistants)\b`)

const instructionRemoved = "[removed: text that gives instructions to the assistant]"

var quoteRe = regexp.MustCompile(`'[^'\n]{8,}'|"[^"\n]{8,}"|“[^”\n]{8,}”|«[^»\n]{8,}»`)

var sentenceEnd = regexp.MustCompile(`[^.!?\n]+[.!?]*\n?`)

// withoutInstructions removes sentences that address the assistant, together with the rest of the quotation they
// stand in: what follows such a sentence continues it.
func withoutInstructions(s string) string {
	if !instructionRe.MatchString(s) {
		return s
	}
	s = quoteRe.ReplaceAllStringFunc(s, func(q string) string {
		if loc := instructionRe.FindStringIndex(q); loc != nil {
			r := []rune(q)
			return string(r[0]) + strings.TrimSpace(strings.TrimPrefix(q[:loc[0]], string(r[0]))+" "+instructionRemoved) + string(r[len(r)-1])
		}
		return q
	})
	if !instructionRe.MatchString(strings.ReplaceAll(s, instructionRemoved, "")) {
		return s
	}
	return strings.TrimSpace(sentenceEnd.ReplaceAllStringFunc(s, func(x string) string {
		if !strings.Contains(x, instructionRemoved) && instructionRe.MatchString(x) {
			return " " + instructionRemoved + " "
		}
		return x
	}))
}
