package record

import (
	"regexp"
	"strings"
)

// Most texts have nothing in them that a pass could find, and a pattern takes far
// longer to say so than a plain search does. So each pass first looks for
// something that everything it finds has in it: "curl", or a name that's given a
// value. These may only ever say yes too often, never no when the pass would have
// found something. TestRedactSkipsNothing is about that.

// seeAll makes every pass run whatever its text has in it, for the tests.
var seeAll bool

// pass makes the cuts find comes to, when there may be any.
func (w *working) pass(may bool, find func(text string) []span) {
	if may || seeAll {
		w.take(find(w.text))
	}
}

// seek is a pattern, and what says whether it's worth looking for.
type seek struct {
	may func(w *working) bool
	re  func() *regexp.Regexp
}

// having is that a text has one of words in it, written just so.
func having(words ...string) func(w *working) bool {
	return func(w *working) bool { return hasAny(w.text, words...) }
}

// havingSmall is the same in any case. The words are in small letters.
func havingSmall(words ...string) func(w *working) bool {
	return func(w *working) bool { return hasAny(w.small(), words...) }
}

// starting is that one of words is in a text where a key can start.
func starting(words ...string) func(w *working) bool {
	return func(w *working) bool { return starts(w.text, words...) }
}

// small is the text in small letters. A pattern that takes any case also takes
// an old long s for an s, which has no capital of its own.
func (w *working) small() string {
	if w.low == "" {
		w.low = strings.ReplaceAll(strings.ToLower(w.text), "ſ", "s")
	}
	return w.low
}

func hasAny(text string, words ...string) bool {
	for _, word := range words {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

// starts says whether one of words is at the start of text, after something that
// isn't a letter or digit, or after a line break or the like as JSON writes it.
func starts(text string, words ...string) bool {
	for _, word := range words {
		for from := 0; ; {
			n := strings.Index(text[from:], word)
			if n < 0 {
				break
			}
			at := from + n
			if at == 0 || !wordAt(text, at-1) || at >= 2 && text[at-2] == '\\' || at >= 6 && text[at-6:at-4] == `\u` {
				return true
			}
			from = at + 1
		}
	}
	return false
}

// inNames are in a name that can have a secret, with anything after them, and
// endNames are what one can end in. Both checks' names are here.
var (
	inNames  = []string{"pass", "pwd", "secret", "token", "cred", "apikey", "api_key", "api-key", "api key", "privatekey", "private_key", "private-key"}
	endNames = []string{"key", "pat", "pw", "auth", "authorization", "bearer", "login", "log_in", "log-in", "logon", "log_on", "log-on", "signin", "sign_in", "sign-in", "signon", "sign_on", "sign-on", "pin", "pincode", "pin_code", "pin-code", "otp", "2fa"}
)

// givesName says whether text, in small letters, may give a value to a name that
// can have a secret.
func givesName(text string) bool {
	for _, word := range inNames {
		for from := 0; ; {
			n := strings.Index(text[from:], word)
			if n < 0 {
				break
			}
			end := from + n + len(word)
			for end < len(text) && nameAt(text, end) {
				end++
			}
			if text[end-1] == '-' && end < len(text) && text[end] == '>' || separates(text, end) {
				return true
			}
			from = end // any other in this name ends where it does
		}
	}
	for _, word := range endNames {
		for from := 0; ; {
			n := strings.Index(text[from:], word)
			if n < 0 {
				break
			}
			end := from + n + len(word)
			if strings.HasPrefix(text[end:], "->") || !nameAt(text, end) && separates(text, end) {
				return true
			}
			from = end
		}
	}
	return false
}

// nameAt says whether what's at at can be in a name.
func nameAt(text string, at int) bool {
	return at < len(text) && (wordAt(text, at) || text[at] == '_' || text[at] == '-')
}

// separates says whether what's at at, right after a name, may give it a value.
func separates(text string, at int) bool {
	for at < len(text) && strings.IndexByte("\\\"'*`", text[at]) >= 0 {
		at++
	}
	if strings.HasPrefix(text[at:], " (") {
		return true // what's in the brackets is looked at by the pattern
	}
	for at < len(text) && strings.IndexByte("\t\n\v\f\r ", text[at]) >= 0 {
		at++
	}
	return at < len(text) && (text[at] == ':' || text[at] == '=' || strings.HasPrefix(text[at:], "->") || strings.HasPrefix(text[at:], "→"))
}

// saysSecret says whether text, in small letters, has one of secretWords.
func saysSecret(text string) bool {
	if hasAny(text, "password", "passwd", "passphrase", "passcode", "secret", "token") {
		return true
	}
	for from := 0; ; {
		n := strings.Index(text[from:], "key")
		if n < 0 {
			return false
		}
		before := text[:from+n]
		if before != "" && strings.IndexByte(" _-", before[len(before)-1]) >= 0 {
			before = before[:len(before)-1]
		}
		for _, kind := range []string{"api", "access", "private", "signing", "encryption"} {
			if strings.HasSuffix(before, kind) {
				return true
			}
		}
		from += n + len("key")
	}
}

// flagWords are in every flag that can be given a secret.
var flagWords = []string{"pass", "pwd", "pw", "secret", "token", "cred", "key", "log", "sign", "auth", "bearer", "pat", "pin", "otp", "2fa"}

func (w *working) mayFlag() bool {
	return strings.Contains(w.text, "--") && hasAny(w.small(), flagWords...)
}

func mayTag(w *working) bool {
	return strings.Contains(w.text, "</") && hasAny(w.small(), "password>", "secret>", "token>")
}

// hasHex says whether text has 32 hex digits together.
func hasHex(text string) bool {
	run := 0
	for i := 0; i < len(text); i++ {
		if c := text[i]; isDigit(c) || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F' {
			if run++; run == 32 {
				return true
			}
		} else {
			run = 0
		}
	}
	return false
}

// hasLongRun says whether text has 40 of a key's characters together, with small
// letters, capitals and digits among them, which is the least looksRandom takes.
func hasLongRun(text string) bool {
	from := 0
	for i := 0; i <= len(text); i++ {
		if nameAt(text, i) || i < len(text) && strings.IndexByte("+/=", text[i]) >= 0 {
			continue
		}
		if i-from >= 40 && mixed(text[from:i]) {
			return true
		}
		from = i + 1
	}
	return false
}

// hasBotToken says whether text has the 8 digits and : a Telegram bot's starts with.
func hasBotToken(w *working) bool {
	digits := 0
	for i := 0; i < len(w.text); i++ {
		switch c := w.text[i]; {
		case isDigit(c):
			digits++
		case c == ':' && digits >= 8:
			return true
		default:
			digits = 0
		}
	}
	return false
}
