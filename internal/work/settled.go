package work

import (
	"regexp"
	"strings"
)

var (
	// How a sentence starts that says its question is settled: "Settled:",
	// "It's decided", "A said yes". One about something else ("Sorted the
	// tests", "1C's PR is approved") isn't it.
	settledWord = regexp.MustCompile(`(?i)^\W*(((this|that|it|the question)('s| is| was| has been| has)? )?((now|all|already) )?(settled|answered|decided|resolved|approved|agreed|sorted|dealt with|no longer (needed|matters))(\s*$|\s*[^\w\s]|\s+(now|already|in|by|here|there|this|it|that)\b)|(the )?\w+( has| have)?( already)? (answered|decided|settled|approved|agreed( to)?|said yes|said no)(\s*$|\s*[^\w\s]|\s+(in|to|here|there|this|it|that|on)\b))`)
	notYet      = regexp.MustCompile(`(?i)\b(not|yet|until|once|when|if|before|unless|still|waiting|needs? to be|to be|nobody|nothing|isn't|hasn't|haven't|wasn't|can't)\b|\?`)
	// How a decision's first sentence says that nothing is decided yet. "Not"
	// alone doesn't: "Green, not blue" is an answer.
	putOff      = regexp.MustCompile(`(?i)\b((ask|asking|check with|checking with) (the user|him|her|them|A|again|tomorrow|later|first)|tomorrow|later|pending|undecided|deferr(ed|ing)|defer|put(ting)? (it|this|that) off|no decision|nothing (is )?decided|(not|isn't|hasn't been|haven't|nobody has) (yet )?(decided|settled|agreed|sure)|not yet|(leave|leaving|left|keep|keeping|stays?|still|is|remains) (\w+ )?(open|waiting|undecided)|waiting (for|on)|(his|her|their|the user's|A's) (call|pick|choice)|up to (the user|him|her|them|A))\b|\?`)
	sentenceEnd = regexp.MustCompile(`[.!]\s|\n`)
)

// SaysSettled reports whether p, a reply, says that what it answers is
// settled: it's a decision that doesn't start by putting it off, or it starts
// by saying so outright. One that says it in any doubt doesn't count, as a
// question that's hidden is worse than one that shows for longer.
func (p Post) SaysSettled() bool {
	if p.NeedsUser {
		return false
	}
	said := false
	for _, s := range []string{p.Summary, p.Text} {
		s = strings.ReplaceAll(sentenceEnd.Split(strings.TrimSpace(s), 2)[0], "’", "'")
		switch {
		case p.Kind == "decision":
			if putOff.MatchString(s) {
				return false
			}
			said = true
		case notYet.MatchString(s):
		case settledWord.MatchString(s):
			said = true
		}
	}
	return said
}
