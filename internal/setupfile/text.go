package setupfile

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// takenOut is what stands where a password was.
const takenOut = "[redacted]"

// givenSecret is secretish with all of what the option or variable is given:
// its name first, then that. A passphrase can be several words.
var givenSecret = onUse(`(?i)((?:^|\s)--?[a-z0-9_-]*(?:key|pass|passwd|password|passphrase|token|secret|credentials?|auth)[= ]|\b[a-z0-9_]*(?:key|pass|passwd|password|passphrase|token|secret|credentials?|auth|_pwd|_pat)=)("[^"\n]*(?:"|$)|'[^'\n]*(?:'|$)|[^\s"'-][^\s"']*|-[^\s-][^\s"']*)|(://[^/\s:@]*:)([^/\s@{]+)@|()(\bsk-[a-z0-9_-]{8,})`)

// placeholder is what's written where a password would go, and says none.
var placeholder = regexp.MustCompile(`^["']?(?:<[^>]*>?|\$[A-Za-z_]\w*|\$\{[^}]*\}|\$\([^)]*\)?|\{\{?[^{}"']*\}?\}|\[[^\]"']*\])["']?[.,;)]?$`)

// named is what's said to be a passphrase or credentials: the name, then that.
// It can start on the next line, and in JSON be a list or an object.
var named = onUse(`(?i)(\bpassphrase:\s*|"[^"\n]*(?:passphrase|credential|private[_-]?key)[^"\n]*"\s*:\s*|(?:^|[^\w"-])[\w.-]*(?:credentials?|private[_-]?key)["'*` + "`" + `]*[ \t]*:["'*` + "`" + `]*[ \t]+)("(?:\\.|[^"\\\n])*"|[^\s-][^\n]*|-[^\s-][^\n]*)`)

// namedWord is in all that named finds, and is much quicker to look for.
var namedWord = onUse(`(?i)passphrase|credential|private[_-]?key`)

// holds is what comes before a list or an object given to a name for a secret.
// The other patterns stop at the first quote in one.
var holds = onUse(`(?i)(?:key|pass|passwd|password|passphrase|tokens?|secrets?|credentials?|auth|pwd|_pat)["']?(?:\s*[:=]\s*|[ \t]+)$`)

// WithoutSecrets is text, any words somebody wrote, with [redacted] for what
// looks like a password, key or token, and the lines of text that had one. It
// goes by the patterns inout config save does, so it can miss one.
func WithoutSecrets(text string) (safe string, lines []int) {
	safe = withoutNamed(withoutHeld(text))
	was, before := strings.Split(text, "\n"), strings.Split(safe, "\n") // the same number of lines
	var out []string
	// Of what Redact takes out only a private key is several lines, so each is
	// looked at from the line it starts on, to know which line comes after it.
	for from := 0; from < len(before); {
		to := from + 1
		for to < len(before) && !strings.Contains(before[to], "-----BEGIN") {
			to++
		}
		now := strings.Split(record.Redact(strings.Join(before[from:to], "\n")), "\n")
		fewer := max(to-from-len(now), 0)
		for i, line := range now {
			at := from + i
			if i > 0 {
				at = min(at+fewer, to-1)
			}
			if line = withoutGiven(line); line != was[at] {
				lines = append(lines, at+1)
			}
			out = append(out, line)
		}
		from = to
	}
	return strings.Join(out, "\n"), slices.Compact(lines)
}

// withoutHeld takes out what holds finds that's JSON with words in it, and leaves
// as many lines.
func withoutHeld(text string) string {
	var b strings.Builder
	end := 0
	for at := 0; ; at++ {
		next := strings.IndexAny(text[at:], "[{")
		if next < 0 {
			break
		}
		at += next
		if !holds().MatchString(text[max(end, at-40):at]) {
			continue
		}
		if n := closes(text[at:]); n > 0 && strings.Contains(text[at:at+n], `"`) {
			b.WriteString(text[end:at] + gone(text[at:at+n]))
			end = at + n
			at = end - 1
		}
	}
	return b.String() + text[end:]
}

func gone(text string) string { return takenOut + strings.Repeat("\n", strings.Count(text, "\n")) }

// withoutNamed takes out what named finds, and leaves as many lines.
func withoutNamed(text string) string {
	var b strings.Builder
	end, look := 0, 0
	for {
		word := namedWord().FindStringIndex(text[look:])
		if word == nil {
			return b.String() + text[end:]
		}
		// From the start of its line to the end of the next that has something in it.
		start, stop := max(end, 1+strings.LastIndexByte(text[:look+word[0]], '\n')), look+word[1]
		stop += lineEnd(text[stop:])
		line := stop
		rest := text[stop:]
		stop += len(rest) - len(strings.TrimLeft(rest, " \t\r\n"))
		stop += lineEnd(text[stop:])
		m := named().FindStringSubmatchIndex(text[start:stop])
		if m == nil || start+m[0] > line {
			look = line
			continue
		}
		from, to := start+m[4], start+m[5]
		if n := closes(text[from:]); n > 0 && (text[from] == '{' || text[from] == '[') {
			to = from + n
		}
		// In JSON there can be more after it on the line. Only something that's
		// no secret ends there, as what's written by hand can have a comma in it.
		value := text[from:to]
		if n := strings.IndexAny(value, ",}\r"); n > 0 && noSecret(value[:n]) {
			to, value = from+n, value[:n]
		}
		if noSecret(value) {
			b.WriteString(text[end:to])
		} else {
			b.WriteString(text[end:from] + gone(value))
		}
		end, look = to, to
	}
}

func lineEnd(text string) int {
	if n := strings.IndexByte(text, '\n'); n >= 0 {
		return n
	}
	return len(text)
}

// noSecret is whether value says there's none, or where one would go.
func noSecret(value string) bool {
	switch value = strings.TrimSpace(value); strings.ToLower(value) {
	case "", `""`, "''", "{}", "[]", "null", "true", "false":
		return true
	}
	return placeholder.MatchString(value)
}

// closes is how long the JSON list or object that text starts with is, 0 when it
// has no end.
func closes(text string) int {
	dec := json.NewDecoder(strings.NewReader(text))
	var v json.RawMessage
	if dec.Decode(&v) != nil {
		return 0
	}
	return int(dec.InputOffset())
}

func withoutGiven(line string) string {
	var b strings.Builder
	end := 0
	for _, m := range givenSecret().FindAllStringSubmatchIndex(line, -1) {
		for g := 2; g < len(m); g += 4 {
			if m[g] < 0 {
				continue
			}
			name, value := line[m[g]:m[g+1]], line[m[g+2]:m[g+3]]
			if strings.Contains(strings.ToLower(name), "env_key") || value == `""` || value == "''" || placeholder.MatchString(value) {
				break
			}
			b.WriteString(line[end:m[g+2]] + takenOut)
			end = m[g+3]
			break
		}
	}
	return b.String() + line[end:]
}

// Shown is text from somebody else's file as it's safe to print: its lines
// stay, and a character that wouldn't show is written out.
func Shown(text string) string { return cleanText(text) }
