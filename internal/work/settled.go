package work

import (
	"regexp"
	"strings"
)

var (
	settledWord = regexp.MustCompile(`(?i)\b(settled|answered|decided|resolved|approved|agreed|sorted|dealt with|said yes|said no|no longer (needs|needed|matters))\b`)
	notYet      = regexp.MustCompile(`(?i)\b(not|yet|until|once|when|if|before|unless|still|waiting|needs? to be|to be|nobody|nothing|isn't|hasn't|haven't|wasn't|can't)\b|\?`)
	sentenceEnd = regexp.MustCompile(`[.!]\s|\n`)
)

// SaysSettled reports whether p, a reply, says that what it answers is
// settled: it's a decision, or a sentence of it says so outright. One that
// says it in any doubt doesn't count.
func (p Post) SaysSettled() bool {
	if p.NeedsUser {
		return false
	}
	if p.Kind == "decision" {
		return true
	}
	for _, s := range sentenceEnd.Split(p.Summary+"\n"+p.Text, -1) {
		s = strings.ReplaceAll(s, "’", "'")
		if settledWord.MatchString(s) && !notYet.MatchString(s) {
			return true
		}
	}
	return false
}
