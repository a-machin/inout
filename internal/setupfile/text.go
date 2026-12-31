package setupfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// takenOut is what stands where a password was.
const takenOut = "[redacted]"

// somewhere is what's written where a password would go, and says none. One with
// a number, a comma or a default in it could be the password, and one with a
// bracket or a name in it could hold one.
const somewhere = `<[^>\n]*>|\$[A-Za-z_]\w*|\$\{\w+\}|\$\([^)\n]*\)?|\{\{?[^{}\["'\d,:=]*\}?\}|\[[^\[\]{"'\d,:=]*\]`

var (
	placeholder = regexp.MustCompile(`^["']?(?:<[^>]*|` + somewhere + `)["']?[.,;)]?$`)
	saysNone    = onUse(`\[redacted\]|` + somewhere)
	// noneFirst is a value that's none, or gone already, with more after it.
	noneFirst = onUse(`(?i)^(?:\[redacted\]|\{\s*\}|\[\s*\]|""|''|null|true|false)(?:[\s,}\]]|$)`)
	numberIn  = onUse(`^-?[0-9.]+\s*[,}]`)
)

// named is what's said to be a passphrase or credentials: the name, then that. All
// of it goes, as record.Redact leaves one that's only words: credentials: swordfish.
// It can start on the next line, and in JSON be a list or an object.
var named = onUse(`(?i)(\bpassphrase:\s*|"[^"\n]*(?:passphrase|credential|private[_-]?key)[^"\n]*"\s*:\s*|(?:^|[^\w"-])[\w.-]*(?:credentials?|private[_-]?key)["'*` + "`" + `]*[ \t]*:["'*` + "`" + `]*[ \t]+)("(?:\\.|[^"\\\n])*"|[^\s-][^\n]*|-[^\s-][^\n]*)`)

// namedWord is in all that named finds, and is much quicker to look for.
var namedWord = onUse(`(?i)passphrase|credential|private[_-]?key`)

// yamlBlock is how YAML says the value is the lines below that are further in.
var yamlBlock = onUse(`^[|>][+-]?[0-9]?[+-]?[ \t]*(?:#.*)?$`)

// WithoutSecrets is text, any words somebody wrote, with [redacted] for what
// looks like a password, key or token, and the lines of text that had one. It's
// record.Redact with what else inout config save goes by, and it can miss one.
func WithoutSecrets(text string) (safe string, lines []int) {
	safe = withoutNamed(withoutHeld(text))
	was, before := strings.Split(text, "\n"), strings.Split(safe, "\n") // the same number of lines
	var out []string
	// Redact leaves one line for a private key of several, and otherwise as many as
	// there were. So each key is looked at from the line it starts on, to know which
	// line comes after it.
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
			if strings.TrimSuffix(line, "\r") == goneLine {
				continue
			}
			before := was[at]
			if rest, ok := strings.CutPrefix(line, goneLine); ok {
				line, before = rest, rest
			}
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
// its bracket to the one that closes it, or to an empty line when none does.
// record.Redact leaves some that go over several lines.
func withoutHeld(text string) string {
	var b strings.Builder
	end := 0
	known := map[string]bool{}
	h := holder{text: text}
	for at := 0; ; at++ {
		next := strings.IndexAny(text[at:], "[{")
		if next < 0 {
			break
		}
		at += next
		before, quote := at, ""
		if at > end && (text[at-1] == '\'' || text[at-1] == '"') { // --auth '{"pass": "x"}'
			before, quote = at-1, text[at-1:at]
		}
		name, by := givenTo(text[max(end, before-200):before])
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
		n, closed := h.held(at)
		if quote != "" && !closed { // no further than what it's in
			n = lineEnd(text[at:])
			if q := strings.Index(text[at:at+n], quote); q >= 0 {
				n = q
			}
		}
		if value := text[at : at+n]; !noSecret(value) {
			b.WriteString(text[end:at] + takenOut)
			if more := strings.Count(value, "\n"); more > 0 && !closed {
				// It may have been a few words in a bracket nobody closed.
				lines := "lines"
				if more == 1 {
					lines = "line"
				}
				fmt.Fprintf(&b, " (and %d more %s, up to an empty one)", more, lines)
			}
			b.WriteString(strings.TrimPrefix(gone(value), takenOut))
			end = at + n
		}
		at += n - 1 // one that says there's none has nothing in it to look at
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

// holder finds where the lists and objects in text end. What it has looked at it
// keeps, or text made for it could take hours.
type holder struct {
	text   string
	closes map[int]int // each bracket that's closed, and where
	failed int         // how much has been read as JSON that wasn't
}

// held is how long the list or object at at is, and whether it's closed. One that
// isn't JSON goes to the bracket that closes it, and one that never closes to the
// next empty line.
func (h *holder) held(at int) (n int, closed bool) {
	text := h.text[at:]
	if h.failed <= 4*len(h.text) {
		dec := json.NewDecoder(strings.NewReader(text))
		var v json.RawMessage
		err := dec.Decode(&v)
		if err == nil {
			return int(dec.InputOffset()), true
		}
		h.failed += len(text)
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			h.failed += int(syntax.Offset) - len(text)
		}
	}
	if h.closes == nil {
		h.closes = map[int]int{}
		var open []int
		for i := range len(h.text) {
			switch h.text[i] {
			case '[', '{':
				open = append(open, i)
			case ']', '}':
				if n := len(open) - 1; n >= 0 {
					h.closes[open[n]] = i
					open = open[:n]
				}
			}
		}
	}
	if end, ok := h.closes[at]; ok {
		return end + 1 - at, true
	}
	if n := emptyLine().FindStringIndex(text); n != nil {
		return n[0], false
	}
	return len(strings.TrimRight(text, "\r\n")), false
}

// emptyLine is one, however lines end, or one with only spaces.
var emptyLine = onUse(`\n[ \t\r]*\n`)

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
		// Only JSON, with its name in quotes, says where a value ends. In words it's
		// all of the line.
		json := text[start+m[2]] == '"'
		if !json && value != "" && value[0] == '"' {
			to = from + lineEnd(text[from:])
			value = strings.TrimSuffix(text[from:to], "\r")
			to = from + len(value)
		}
		if n := noneFirst().FindStringIndex(value); n != nil && (json || strings.ContainsAny(value[:1], "[{")) {
			to = from + max(1, n[1]-1)
			value = ""
		} else if n := numberIn().FindStringIndex(value); n != nil && json {
			value = value[:n[1]-1]
			to = from + len(value)
		}
		if !json && yamlBlock().MatchString(value) {
			name := text[1+strings.LastIndexByte(text[:start+m[2]], '\n'):]
			if n := furtherIn(text[to:], len(name)-len(strings.TrimLeft(name, " \t"))); n > 0 {
				to += n
				value = text[from:to]
			} else {
				value = ""
			}
		}
		if noSecret(value) {
			b.WriteString(text[end:to])
		} else {
			b.WriteString(text[end:from] + gone(value))
		}
		end, look = to, to
	}
}

// furtherIn is how much of text, from the end of a line, is lines that start more
// than in spaces along, with the empty ones between them.
func furtherIn(text string, in int) int {
	end := 0
	for at := lineEnd(text); at < len(text); {
		next := at + 1 + lineEnd(text[at+1:])
		line := text[at+1 : next]
		at = next
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(line)-len(strings.TrimLeft(line, " \t")) <= in {
			break
		}
		end = next
	}
	return end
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

// Shown is text from somebody else's file as it's safe to print: its lines
// stay, and a character that wouldn't show is written out.
func Shown(text string) string { return cleanText(text) }
