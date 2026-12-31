package setupfile

import (
	"regexp"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// takenOut is what stands where a password was.
const takenOut = "[redacted]"

// givenSecret is secretish with all of what the option or variable is given:
// its name first, then that. A passphrase can be several words.
var givenSecret = onUse(`(?i)((?:^|\s)--?[a-z0-9_-]*(?:key|pass|passwd|password|passphrase|token|secret|credentials?|auth)[= ]|\b[a-z0-9_]*(?:key|pass|passwd|password|passphrase|token|secret|credentials?|auth|_pwd|_pat)=)("[^"\n]*"|'[^'\n]*'|[^\s"'-][^\s"']*|-[^\s-][^\s"']*)|(\bpassphrase:[ \t]*)([^\s{][^\n]*)|(://[^/\s:@]*:)([^/\s@{]+)@|()(\bsk-[a-z0-9_-]{8,})`)

// placeholder is what's written where a password would go, and says none.
var placeholder = regexp.MustCompile(`^["']?(?:<[^>]*>?|\$[A-Za-z_{(].*|\{.*|\[.*)["']?$`)

// WithoutSecrets is text, any words somebody wrote, with [redacted] for what
// looks like a password, key or token, and the lines of text that had one. It
// goes by the patterns inout config save does, so it can miss one.
func WithoutSecrets(text string) (safe string, lines []int) {
	was := strings.Split(text, "\n")
	// What Redact takes out can be several lines, so the lines after it are
	// found from the end of what's the same.
	now := strings.Split(record.Redact(text), "\n")
	at := 0 // how many of was come before now[i]
	out := make([]string, 0, len(now))
	for i, line := range now {
		from := at + 1
		if at < len(was) && line == was[at] {
			at++
		} else {
			at = min(at+1+linesGone(was[min(at+1, len(was)):], now[i+1:]), len(was))
			lines = append(lines, from)
		}
		if plain := withoutGiven(line); plain != line {
			line = plain
			lines = append(lines, from)
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n"), slices.Compact(lines)
}

// linesGone is how many of was, the lines after one that changed, went with it:
// up to the first that starts what's left the same as rest does.
func linesGone(was, rest []string) int {
	if len(was) <= len(rest) {
		return 0
	}
	if len(rest) == 0 {
		return len(was)
	}
	most := len(was) - len(rest)
	for n := range most + 1 {
		if was[n] == rest[0] {
			return n
		}
	}
	return most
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
