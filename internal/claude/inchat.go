package claude

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// This file is the one rule for whether a reply asks the user something in
// chat. The Decisions plugin has the same one, and sends Claude back by it, so
// a change here is a change there.

// InChat is what a Stop's reply asks the user in chat. Question is what was
// found, empty when nothing is asked. Key tells the reply from another, and End
// is its last part, for a plugin asked whether the question is its own.
type InChat struct {
	Question string `json:"question"`
	Key      string `json:"key"`
	Prompt   string `json:"prompt,omitempty"` // Claude Code's id for the turn's prompt
	End      string `json:"end"`
}

// endLength is the most characters InChat's End keeps.
const endLength = 4000

var (
	codeText = regexp.MustCompile("(?s)```.*?(?:```|$)|`[^`\n]*`")
	fenced   = regexp.MustCompile("(?s)```.*?(?:```|$)")
	// behind is what may close after a question mark: **Shall I push?**
	behind     = regexp.MustCompile("[*_`)\"'”’\\s]+$")
	ahead      = regexp.MustCompile("^(?:[\\s>*_`-]|\\d+[.)])+")
	askingItem = regexp.MustCompile("^\\s*(?:\\d+[.)]|[-*])\\s+.*\\?[*_`)\"'”’]*\\s*$")
	asksStart  = regexp.MustCompile(`(?i)^(?:should i|do you want|want me to|can i|would you prefer|which would you prefer)\b[^?]*\?$`)
	// carryOn is an offer to go on with the work, which is a courtesy, unless
	// it's to do something: goAhead.
	carryOn = regexp.MustCompile(`(?i)^(?:want me to|shall i|should i|would you like(?: me)? to)\s+(?:carry on|continue|proceed|keep going|go ahead|go on|go into more detail|move on)(?:\s+[^\s?]+){0,3}\s*\?$`)
	goAhead = regexp.MustCompile(`(?i)\sgo ahead and\s`)
	// invites opens the floor, as a session does that has just been opened.
	invites  = regexp.MustCompile(`(?i)^what (?:(?:would you like|do you want) to (?:work on|look at|start with)|do you need)(?: next| first| today)?(?:, \w+)?\?$`)
	notSpace = regexp.MustCompile(`\S`)
	gap      = regexp.MustCompile(`\s+`)
)

// offers reports whether question s is only an offer to carry on.
func offers(s string) bool { return carryOn.MatchString(s) && !goAhead.MatchString(s) }

// AsksInChat is the question reply asks the user in chat, or "". It asks one
// when it ends with a list with two or more questions in it, when its last
// sentence is one, or when a sentence anywhere starts as one for the user does
// ("Should I ..."). One answered further on ("Why did it fail? Because ...") isn't for the user, and
// code is never read as one.
func AsksInChat(reply string) string {
	// A block of code reads as spaces, and code in a line as words with nothing
	// in them: "go ahead and delete `users`" has to be as long as it is. A place in text
	// is the same place in reply.
	text := codeText.ReplaceAllStringFunc(reply, func(code string) string {
		if strings.HasPrefix(code, "```") {
			return strings.Repeat(" ", len(code))
		}
		return notSpace.ReplaceAllStringFunc(code, func(c string) string { return strings.Repeat("x", len(c)) })
	})
	said := func(from, to int) string { return bare(fenced.ReplaceAllString(reply[from:to], " ")) }

	first, items, from, end := "", 0, 0, 0
	for _, line := range strings.SplitAfter(text, "\n") {
		if askingItem.MatchString(line) {
			if items++; items == 1 {
				first = said(from, from+len(line))
			}
			end = from + len(line)
		}
		from += len(line)
	}
	// With more than a sentence after it, the list is one it tells the user
	// about, such as checks to make or what it asked someone else.
	if items >= 2 && len(sentences(strings.TrimSpace(text[end:]))) < 2 {
		return first
	}
	all := sentences(behind.ReplaceAllString(text, ""))
	last := all[len(all)-1]
	if s := bare(text[last[0]:last[1]]); strings.HasSuffix(s, "?") && !offers(s) && !invites.MatchString(s) {
		return said(last[0], last[1])
	}
	for _, at := range all {
		if s := bare(text[at[0]:at[1]]); asksStart.MatchString(s) && !offers(s) {
			return said(at[0], at[1])
		}
	}
	return ""
}

// inChat is what reply, to the prompt with that id, asks, nil for nothing.
func inChat(reply, prompt string) *InChat {
	asked := AsksInChat(reply)
	if asked == "" {
		return nil
	}
	end := []rune(strings.TrimSpace(reply))
	sum := sha256.Sum256([]byte(reply))
	return &InChat{Question: asked, Key: hex.EncodeToString(sum[:8]), Prompt: prompt, End: string(end[max(len(end)-endLength, 0):])}
}

// sentences is where each sentence of text starts and ends, split after each
// ., ! or ? with space behind it.
func sentences(text string) [][2]int {
	var out [][2]int
	from := 0
	for _, m := range gap.FindAllStringIndex(text, -1) {
		if m[0] > 0 && strings.IndexByte(".!?", text[m[0]-1]) >= 0 {
			out = append(out, [2]int{from, m[0]})
			from = m[0]
		}
	}
	return append(out, [2]int{from, len(text)})
}

// bare is s less the space, the markdown and the list number round it.
func bare(s string) string {
	s = strings.TrimLeft(ahead.ReplaceAllStringFunc(s, func(lead string) string {
		if code := strings.IndexByte(lead, '`'); code >= 0 && strings.Count(s, "`")%2 == 0 {
			return lead[code:] // it starts with code
		}
		return ""
	}), " \t\n")
	return behind.ReplaceAllString(s, "")
}
