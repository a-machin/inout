package tools

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// repeatWindow is how far back an answered decision still counts as a repeat.
// It is the same 14 days as check.RepeatWindow, which tools can't import
// (check imports tools).
const repeatWindow = 14 * 24 * time.Hour

// duplicateBar is the word overlap at which two titles are the same question.
const duplicateBar = 0.8

var stopWords = sync.OnceValue(func() map[string]bool {
	words := map[string]bool{}
	for _, w := range strings.Fields("a an the to of for and or in on is it we our should whether what how which") {
		words[w] = true
	}
	return words
})

// titleWords is the lower-cased words of a title, minus the stop words.
func titleWords(title string) map[string]bool {
	words := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if !stopWords()[w] {
			words[w] = true
		}
	}
	return words
}

// overlap is the Jaccard overlap of two sets of words: those in both over
// those in either. Two empty sets overlap by 0.
func overlap(a, b map[string]bool) float64 {
	both := 0
	for w := range a {
		if b[w] {
			both++
		}
	}
	either := len(a) + len(b) - both
	if either == 0 {
		return 0
	}
	return float64(both) / float64(either)
}

var idInText = onuse.Pattern(`\bd\d+\b`)

// NamedEarlier is the ids a decision says it follows up or replaces: they
// don't count as what it repeats.
func NamedEarlier(followsUp, supersedes string) []string {
	ids := idInText().FindAllString(followsUp, -1)
	if supersedes != "" {
		ids = append(ids, supersedes)
	}
	return ids
}

// age is how long ago, plainly: minutes under an hour, hours under two days,
// else days.
func age(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

// duplicateRefusal is the refusal for a title that repeats a decision still
// open or answered within the repeat window, or "". Withdrawn and superseded
// decisions, and the ids in skip, are left out. An open one of another
// session than session, or one Claude acted on unchecked, can't be superseded, so
// it is to be followed up.
func duplicateRefusal(all []*store.Decision, session, title string, skip []string, now time.Time) string {
	refusal, _ := duplicate(all, session, title, skip, now)
	return refusal
}

// duplicate is duplicateRefusal, with the id of the one repeated.
func duplicate(all []*store.Decision, session, title string, skip []string, now time.Time) (refusal, id string) {
	words := titleWords(title)
	for _, d := range all {
		if d.State == "withdrawn" || d.State == "superseded" || contains(skip, d.ID) {
			continue
		}
		if overlap(words, titleWords(d.Title)) < duplicateBar {
			continue
		}
		head := fmt.Sprintf(`decisions_add refused: this looks like %s "%s", `, d.ID, d.Title)
		if d.Answer == nil && d.Session != session {
			return head + fmt.Sprintf("still open in another session. If this moves on from it, add it again with followsUp: %s and say in the example what changed.", d.ID), d.ID
		}
		if why := doneUnchecked(d); d.Answer == nil && why != "" {
			return head + fmt.Sprintf("still open and can't be replaced: %s Don't ask it again. If this moves on from it, add it again with followsUp: %s and say in the example what changed.", why, d.ID), d.ID
		}
		if d.State == store.StateClarityCheck {
			return head + fmt.Sprintf("still being checked for clarity. Wait for it to settle (at most 20 seconds). If the question has changed, then add it again with supersedes: %s and say in the example what changed.", d.ID), d.ID
		}
		if d.Answer == nil {
			return head + fmt.Sprintf("still open. If the question has changed, add it again with supersedes: %s and say in the example what changed.", d.ID), d.ID
		}
		at, err := time.Parse(time.RFC3339Nano, d.Answer.AnsweredAt)
		if err != nil || now.Sub(at) > repeatWindow {
			continue
		}
		given := ""
		if o := d.Answer.Option; o != nil {
			given = fmt.Sprintf("option %d", *o)
			for _, opt := range d.Options {
				if opt.ID == *o {
					given += fmt.Sprintf(" %q", opt.Label)
				}
			}
		} else {
			text := []rune(strings.TrimSpace(d.Answer.InBrief()))
			if len(text) > 60 {
				text = text[:60]
			}
			given = fmt.Sprintf("%q", string(text))
		}
		return head + fmt.Sprintf("answered %s: %s. Act on that answer; if this moves on from it, name it in followsUp and say in the example what changed.", age(now.Sub(at)), given), d.ID
	}
	return "", ""
}
