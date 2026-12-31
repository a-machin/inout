package setupfile

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// takenOut is what stands where a password was.
const takenOut = "[redacted]"

// givenSecret is secretish with all of what the option or variable is given:
// its name first, then that. A passphrase can be several words.
var givenSecret = onUse(`(?i)((?:^|\s)--?[a-z0-9_-]*(?:key|pass|passwd|password|passphrase|token|secret|credentials?|auth)[= ]|\b[a-z0-9_]*(?:key|pass|passwd|password|passphrase|token|secret|credentials?|auth|_pwd|_pat)=)("[^"\n]*(?:"|$)|'[^'\n]*(?:'|$)|[^\s"'-][^\s"']*|-[^\s-][^\s"']*)|(://[^/\s:@]*:)([^/\s@{]+)@|()(\bsk-[a-z0-9_-]{8,})`)

// somewhere is what's written where a password would go, and says none. One with
// a number, a comma or a default in it could be the password.
const somewhere = `<[^>\n]*>|\$[A-Za-z_]\w*|\$\{\w+\}|\$\([^)\n]*\)?|\{\{?[^{}"'\d,:]*\}?\}|\[[^\]"'\d,]*\]`

var (
	placeholder = regexp.MustCompile(`^["']?(?:<[^>]*|` + somewhere + `)["']?[.,;)]?$`)
	saysNone    = onUse(`\[redacted\]|` + somewhere)
	// noneFirst is a value that's none, or gone already, with more after it.
	noneFirst = onUse(`(?i)^(?:\[redacted\]|\{\s*\}|\[\s*\]|""|''|null|true|false)(?:[\s,}\]]|$)`)
	numberIn  = onUse(`^-?[0-9.]+\s*[,}]`)
)

// named is what's said to be a passphrase or credentials: the name, then that.
// It can start on the next line, and in JSON be a list or an object.
var named = onUse(`(?i)(\bpassphrase:\s*|"[^"\n]*(?:passphrase|credential|private[_-]?key)[^"\n]*"\s*:\s*|(?:^|[^\w"-])[\w.-]*(?:credentials?|private[_-]?key)["'*` + "`" + `]*[ \t]*:["'*` + "`" + `]*[ \t]+)("(?:\\.|[^"\\\n])*"|[^\s-][^\n]*|-[^\s-][^\n]*)`)

// namedWord is in all that named finds, and is much quicker to look for.
var namedWord = onUse(`(?i)passphrase|credential|private[_-]?key`)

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
			if line == goneLine {
				continue
			}
			before := was[at]
			if rest, ok := strings.CutPrefix(line, goneLine); ok {
				line, before = rest, rest
			}
			line = withoutGiven(line)
			// The last word is with what saving a setup goes by. {} is none to it.
			if secretArg(strings.ReplaceAll(line, takenOut, "{}")) && secretArg(saysNone().ReplaceAllString(line, "{}")) {
				line = takenOut
			}
			if line != before {
				lines = append(lines, at+1)
			}
			out = append(out, line)
		}
		from = to
	}
	return strings.Join(out, "\n"), slices.Compact(lines)
}

// withoutHeld takes out each list or object given to a name for a secret, from
// its bracket to the one that closes it: the other patterns stop at the first
// word in one.
func withoutHeld(text string) string {
	var b strings.Builder
	end := 0
	known := map[string]bool{}
	for at := 0; ; at++ {
		next := strings.IndexAny(text[at:], "[{")
		if next < 0 {
			break
		}
		at += next
		name, by := givenTo(text[max(end, at-200):at])
		if name == "" {
			continue
		}
		secret, ok := known[by+name]
		if !ok {
			secret = namesSecret(name, by)
			known[by+name] = secret
		}
		if !secret {
			continue
		}
		if n := held(text[at:]); !noSecret(text[at : at+n]) {
			b.WriteString(text[end:at] + gone(text[at:at+n]))
			end = at + n
			at = end - 1
		}
	}
	return b.String() + text[end:]
}

// givenTo is the name at the end of text that what comes after it is given to,
// and by what: ":", "=", or "" for an option's space. "" is none.
func givenTo(text string) (name, by string) {
	rest := strings.TrimRight(text, " \t\r\n")
	switch {
	case strings.HasSuffix(rest, ":"), strings.HasSuffix(rest, "="):
		by = rest[len(rest)-1:]
		rest = strings.TrimRight(rest[:len(rest)-1], " \t\r\n")
	case rest == text:
		return "", ""
	}
	rest = strings.TrimRight(rest, "*`")
	if n := len(rest) - 1; n > 0 && (rest[n] == '"' || rest[n] == '\'') {
		name = rest[strings.LastIndexByte(rest[:n], rest[n])+1 : n]
	} else {
		name = rest[strings.LastIndexFunc(rest, func(r rune) bool {
			return r != '-' && r != '_' && r != '.' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})+1:]
	}
	if by == "" && !strings.HasPrefix(name, "-") {
		return "", ""
	}
	return name, by
}

// namesSecret is whether inout config save would take what's given to name for
// a secret. by is what's between them.
func namesSecret(name, by string) bool {
	const value = "abcd" + "1234"
	line := `"` + name + `": "` + value + `"`
	return secretLine(line) > 0 || tellingKey().MatchString(line) || tellingName().MatchString(name) ||
		by == "=" && secretArg(name+"="+value) || by == "" && secretArg(name+" "+value)
}

// held is how long the list or object that text starts with is. One that isn't
// JSON goes to the bracket that closes it, and one that never closes to the next
// empty line.
func held(text string) int {
	dec := json.NewDecoder(strings.NewReader(text))
	var v json.RawMessage
	if dec.Decode(&v) == nil {
		return int(dec.InputOffset())
	}
	deep := 0
	for i := range len(text) {
		switch text[i] {
		case '[', '{':
			deep++
		case ']', '}':
			if deep--; deep == 0 {
				return i + 1
			}
		}
	}
	if n := strings.Index(text, "\n\n"); n >= 0 {
		return n
	}
	return len(text)
}

// goneLine is at the start of a line that went with what was on the one before.
const goneLine = "\x00"

func gone(text string) string {
	return takenOut + strings.Repeat("\n"+goneLine, strings.Count(text, "\n"))
}

// withoutNamed takes out what named finds, with goneLine for each line of it past
// the first.
func withoutNamed(text string) string {
	var b strings.Builder
	end, look := 0, 0
	line, stop := -1, 0 // where the line that look is in ends, and the next with something in it
	for {
		word := namedWord().FindStringIndex(text[look:])
		if word == nil {
			return b.String() + text[end:]
		}
		start := max(end, look+1+strings.LastIndexByte(text[look:look+word[0]], '\n'))
		if start == look && look > end {
			start = end + 1 + strings.LastIndexByte(text[end:look], '\n')
		}
		if at := look + word[1]; at > line {
			line = at + lineEnd(text[at:])
			rest := text[line:]
			stop = line + len(rest) - len(strings.TrimLeft(rest, " \t\r\n"))
			stop += lineEnd(text[stop:])
		}
		m := named().FindStringSubmatchIndex(text[start:stop])
		if m == nil || start+m[0] > line {
			look = line
			continue
		}
		from, to := start+m[4], start+m[5]
		value := strings.TrimSuffix(text[from:to], "\r")
		to = from + len(value)
		if n := noneFirst().FindStringIndex(value); n != nil {
			to = from + max(1, n[1]-1)
			value = ""
		} else if n := numberIn().FindStringIndex(value); n != nil {
			value = value[:n[1]-1]
			to = from + len(value)
		}
		if noSecret(value) {
			b.WriteString(text[end:to])
		} else {
			b.WriteString(text[end:from] + gone(value))
		}
		end, look = to, to
	}
}

// noSecret is whether value says there's none, or where one would go.
func noSecret(value string) bool {
	switch value = strings.TrimSpace(value); strings.ToLower(value) {
	case "", `""`, "''", "{}", "[]", "null", "true", "false":
		return true
	}
	return placeholder.MatchString(value)
}

func lineEnd(text string) int {
	if n := strings.IndexByte(text, '\n'); n >= 0 {
		return n
	}
	return len(text)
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
