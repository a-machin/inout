package record

import "strings"

// A page often shows only the start of a long text. What's hidden there can depend
// on what comes later: a quote that closes, a key that ends. RedactStart reads as
// far past the cut as any of that goes, and the whole text where there's no saying.

// reach is how far on a check looks to say what a value is: as far as its quotes
// or brackets can close, and a little for what's after that. All else that's looked
// at is on the same line, so the part that's read ends where a line does. What goes
// further is a private key and a block in ```.
const reach = farthestClose + 500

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
	end := n + reach + 1<<10 // more, as what's hidden is mostly longer than [redacted]
	if end >= len(text) {
		return "", false
	}
	line := strings.IndexByte(text[end:], '\n')
	if line < 0 || end+line+1 == len(text) {
		return "", false
	}
	end += line + 1
	if strings.Contains(text[:end], "PRIVATE KEY") {
		return "", false
	}
	part, urls := setLinksAside(text[:end])
	first, now := firstRedact(part), redact(part)

	// The last reach bytes that are left are what may have been read differently.
	// It's what's left that counts, as each pass reads the text without what those
	// before it took.
	at := len(now.text) // in what's left
	limit := len(part)  // and in part
	for left := reach; left > 0; {
		if at--; at < 0 {
			return "", false
		}
		if now.was == nil {
			limit, left = at, left-1
		} else if now.was[at] >= 0 {
			limit, left = int(now.was[at]), left-1
		}
	}
	limit = lineStart(part, limit)
	if strings.TrimSpace(now.text[at:]) == "" {
		return "", false // it could be read as the end of the text
	}
	if strings.Contains(part[:limit], "```") && !strings.Contains(now.text[at:], "\n```") && strings.Contains(text[end-1:], "\n```") {
		return "", false // a block that closes further on
	}

	hidden := now.taken(len(part))
	hideBoth(part, first.taken(len(part)), hidden)
	for limit > 0 && hidden[limit] && hidden[limit-1] {
		limit-- // to where what's hidden there starts
	}
	start := putLinksBack(without(part[:limit], hidden[:limit]), urls)
	return start, len(start) > n
}
