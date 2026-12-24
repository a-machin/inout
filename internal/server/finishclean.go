package server

import (
	"regexp"
	"sync"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// This file takes what looks like a password or key out of a file a session
// leaves (see finishleft.go). It's stricter than record.Redact, which it runs
// too: losing the end of a line there matters less than a password in it.

const cleaned = "[redacted]"

type cleanRule struct {
	find *regexp.Regexp
	with string
}

// cleanRules is made when it's first used, as few InOuts ever need it.
var cleanRules = sync.OnceValue(func() []cleanRule {
	return []cleanRule{
		// A private key, or the rest of the text when it has no end.
		{regexp.MustCompile(`(?s)-----BEGIN [^\n]*PRIVATE KEY.*?(?:-----END [^\n]*|\z)`), cleaned},
		// Who signs in, in a link: https://sam:secret@example.com.
		{regexp.MustCompile(`://[^/\s@]+@`), "://" + cleaned + "@"},
		{regexp.MustCompile(`https://hooks\.slack\.com/\S+`), cleaned},
		// A word for a secret, then :, =, | or "is": the rest of the line goes.
		{regexp.MustCompile("(?i)((?:password|passphrase|passwd|passcode|pwd|pass|secret|credentials?|(?:api|access|private|secret|signing|encryption)[ _-]?key|(?:api|access|auth|bearer|bot|refresh|deploy|personal)[ _-]?token|[a-z0-9]_(?:key|token))[ \\t*`\"'_]*(?:[:=|]|\\bis\\b))[^\\n]*"), "${1} " + cleaned},
		// Keys known by how they start.
		{regexp.MustCompile(`\b(?:[srp]k[_-]|glpat-|gh[a-z]_|github_pat_|hf_|npm_|xox[a-z]-|AIza|AKIA|ASIA)[A-Za-z0-9_-]{8,}`), cleaned},
		{regexp.MustCompile(`\b\d{6,}:[A-Za-z0-9_-]{30,}`), cleaned}, // a Telegram bot's
		{regexp.MustCompile(`(?i)\b[0-9a-f]{32,}\b`), cleaned},
	}
})

// cleanSecrets is text with what looks like a secret taken out.
func cleanSecrets(text string) string {
	for _, r := range cleanRules() {
		text = r.find.ReplaceAllString(text, r.with)
	}
	return record.Redact(text)
}
