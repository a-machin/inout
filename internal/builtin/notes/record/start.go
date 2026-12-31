package record

import (
	"strings"
	"sync/atomic"

	"github.com/AaronMachin/inout/internal/unseen"
)

// A page often shows only the start of a long text, so only that and a little more
// is checked, up to the end of a line. That's as good as checking it all when nothing
// was still looking further on: each pass then leaves just what it would leave of the
// start of the whole text, and so the next one does too. It takes three things:
//
//   - No search for what closes a quote, a bracket or a block, or for where a list
//     ends, ran out of text, nor did firstLook. ranOut counts those. One can change what a later pass
//     finds long before it, so it isn't enough that it started after what's shown.
//   - The last line has nothing in it that the next line could say more of (settled).
//   - There's no private key, which can end anywhere.
//
// Otherwise the whole text is checked. All else a pass looks at is on the same line,
// or what it takes is further on.

// past is how much more than what's shown is read, for its length to be made up when
// what's hidden is long, and for quotes to close. It's only for speed.
const past = 2 << 10

// ranOut counts the searches that came to the end of their text. Others in this
// process add to it too, and then a text is checked whole for nothing. It's never
// set back, so none is missed.
var ranOut atomic.Int64

// RedactStart is Redact(text), or the start of it, with more than n bytes. What it
// has is just what Redact has there. TestRedactStartIsTheSame is about that.
func RedactStart(text string, n int) string {
	if start, ok := redactStart(text, n); ok {
		return start
	}
	return Redact(text)
}

// redactStart is ok when a part of text was enough to go by.
func redactStart(text string, n int) (string, bool) {
	end := n + past
	if end >= len(text) || unseen.Seen(text) != text { // then Redact goes over it twice
		return "", false
	}
	for {
		if end >= len(text) {
			return "", false
		}
		line := strings.IndexByte(text[end:], '\n')
		if line < 0 {
			return "", false
		}
		end += line + 1
		if settled(text[lineStart(text, end-1):end]) {
			break
		}
	}
	// \x01 is what a link that's set aside starts with. One that's in the text
	// already could stand for a link further on.
	if end == len(text) || strings.Contains(text[:end], "PRIVATE KEY") || strings.Contains(text[:end], "\x01") {
		return "", false
	}
	before := ranOut.Load()
	part, urls := setLinksAside(text[:end])
	first, now := firstRedact(part), redact(part)
	if ranOut.Load() != before {
		return "", false
	}
	hidden := now.taken(len(part))
	hideBoth(part, first.taken(len(part)), hidden)
	to := len(part)
	for to > 0 && hidden[to-1] {
		to-- // there may be more of it
	}
	start := putLinksBack(without(part[:to], hidden[:to]), urls)
	return start, len(start) > n
}

// settled says whether line can be the last one that's read: it isn't empty, and
// has no name, quote, heading or part of a table that what's below could go with.
func settled(line string) bool {
	return strings.TrimSpace(line) != "" && !strings.ContainsAny(line, ":=|->#\"'`\\") && !saysSecret(workingOn(line).small())
}
