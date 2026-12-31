package server

import (
	"regexp"
	"strings"
	"sync"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/unseen"
)

// This file takes what looks like a password or key out of a file a session
// leaves (see finishleft.go). It's stricter than record.Redact, which it runs
// too: losing the end of a line there matters less than a password in it.

const cleaned = "[redacted]"

// What the patterns below are made of.
const (
	// secretWord is what a password or key is called.
	secretWord = `(?:password|passphrase|passwd|passcode|pwd|secret|credential|(?:api|access|private|secret|signing|encryption)[ _-]?key|(?:api|access|auth|bearer|bot|refresh|deploy|personal)[ _-]?token|[a-z0-9]_(?:key|token))s?`
	// quoting is what can stand around the word or the value.
	quoting = "[ \\t*`\"'_]*"
	// saidFor is what can come between the word and "is": "for staging",
	// "(staging)", "we use".
	saidFor = `(?:[ \t]+(?:for|of|to|on|in|at|we|you|they|I)\b(?:[^\n:=|.;,]|\.\S){0,60}?|[ \t]*\([^)\n]{0,40}\))?`
	// givesIt is what comes right before the value.
	givesIt = `(?:[:=|]|->|→|\bis\b|(?:\w+[ \t]+){0,3}(?:changed|set|reset|updated)[ \t]+to\b)`
	// someList and fenced are a value below the word, on lines of its own.
	someList = `[ \t]*(?:[-*]|\d+[.)])[ \t][^\n]*(?:\n[ \t]*(?:[-*]|\d+[.)])[ \t][^\n]*)*`
	fenced   = "[ \\t]*```[^`]*(?:```|\\z)"
	// below is the lines a word with nothing after it is about: the next one,
	// or, past a blank line, only what can't be the text going on.
	below = `(?:\n(?:` + fenced + `|` + someList + `|[^\n]*\S[^\n]*)|\n\s*\n(?:` + fenced + `|` + someList + `|[ \t]*\S+[ \t]*(?:\n|\z)))`
)

type cleanRule struct {
	find *regexp.Regexp
	with string
}

// cleaning is the rules, made when they're first used, as few InOuts ever need
// them. pass is a use of "pass" as a password, unless passes matches there.
var cleaning = sync.OnceValue(func() (c struct {
	rules        []cleanRule
	pass, passes *regexp.Regexp
}) {
	c.rules = []cleanRule{
		// A private key, or the rest of the text when it has no end.
		{regexp.MustCompile(`(?s)-----BEGIN [^\n]*PRIVATE KEY.*?(?:-----END [^\n]*|\z)`), cleaned},
		// Who signs in, in a link: https://sam:secret@example.com.
		{regexp.MustCompile(`://[^/\s@]+@`), "://" + cleaned + "@"},
		{regexp.MustCompile(`https://hooks\.slack\.com/\S+`), cleaned},
		// A table with a column of them: every row under its heading goes.
		{regexp.MustCompile(`(?im)^([ \t]*\|[^\n]*(?:` + secretWord + `|\bpass)` + saidFor + quoting + `(?:\|[^\n]*)?\n[ \t]*\|?[ \t]*:?-{2,}[^\n]*)(?:\n[ \t]*\|[^\n]*)+`), "${1}\n| " + cleaned + " |"},
		// The word, then :, =, | or "is": the rest of the line goes, or what's
		// below it when nothing follows.
		{regexp.MustCompile(`(?i)(` + secretWord + saidFor + quoting + givesIt + `)` + quoting + `(?:` + below + `|[^\n]*)`), "${1} " + cleaned},
		// Set the password to soup.
		{regexp.MustCompile(`(?i)(\b(?:set|change|changed|reset|update|updated)\b[^\n:=|.;,]{0,30}` + secretWord + saidFor + `[ \t]+to)\b[^\n]*`), "${1} " + cleaned},
		// One in quotes right after the word: password `soup`.
		{regexp.MustCompile("(?i)(" + secretWord + "[ \\t]+)[`\"'][^\\s`\"'][^\\n`\"']*[`\"']"), "${1}" + cleaned},
		// Keys known by how they start.
		{regexp.MustCompile(`\b(?:[srp]k[_-]|glpat-|gh[a-z]_|github_pat_|hf_|npm_|xox[a-z]-|AIza|AKIA|ASIA)[A-Za-z0-9_-]{8,}`), cleaned},
		{regexp.MustCompile(`\b\d{6,}:[A-Za-z0-9_-]{30,}`), cleaned}, // a Telegram bot's
		{regexp.MustCompile(`(?i)\b[0-9a-f]{32,}\b`), cleaned},
	}
	c.pass = regexp.MustCompile(`(?i)(?:\b\w+[ \t,]+)?\w*pass` + quoting + `(?:[:=|]|\bis\b)`)
	// Tests that pass, how many did, a first pass, and words ending in pass.
	c.passes = regexp.MustCompile(`(?i)^(?:(?:tests|checks|review|read|build|all|both|they|these|first|second|third|last|next|final|this|another|one|\d+)[ \t,]+pass\b|[^:=|]*[:=][ \t]*\d{1,4}(?:[ \t]*(?:of\b|[/,;)])|\.(?:\s|$))|(?:\w+[ \t,]+)?(?:by|com|encom|sur|over|under|tres)pass\b)`)
	return c
})

// cleanSecrets is text with what looks like a secret taken out.
func cleanSecrets(text string) string { return unseen.Through(text, cleaned, cleanAsIs) }

func cleanAsIs(text string) string {
	c := cleaning()
	for _, r := range c.rules {
		text = r.find.ReplaceAllString(text, r.with)
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		for _, at := range c.pass.FindAllStringIndex(line, -1) {
			if !c.passes.MatchString(line[at[0]:]) {
				lines[i] = line[:at[1]] + " " + cleaned
				break
			}
		}
	}
	return record.Redact(strings.Join(lines, "\n"))
}
