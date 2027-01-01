package setupfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/unseen"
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
	noneFirst = onUse(`(?i)^(?:\[redacted\]\s*(?:[,}\]]|$)|(?:\{\s*\}|\[\s*\]|""|''|null|true|false)(?:[\s,}\]]|$))`)
	// heldNote is what withoutHeld says of a bracket nobody closed.
	heldNote = onUse(`^\[redacted\] \(and \d+ more lines?, up to an empty one\)$`)
	fenceEnd = onUse("\n[ \t]*```")
	// keyStart is where a private key starts. Redact knows where one ends.
	keyStart = onUse(`-----BEGIN[A-Z ]*PRIVATE KEY(?: BLOCK)?-----`)
	numberIn = onUse(`^-?[0-9.]+\s*[,}]`)
)

// named is what's said to be a passphrase or credentials: the name, then where that
// starts, or all of it when it's in quotes. It goes whatever it is, as record.Redact
// leaves some of one that's only words: credentials: swordfish. It can start on the
// next line, and in JSON be a list or an object.
var named = onUse(`(?i)(\bpassphrase["'*` + "`" + `]*(?::\*{0,2}\s*(?:-[ \t]+)?|[ \t]+=[ \t]+)|"[^"\n]*(?:passphrase|credential|private[_-]?key)[^"\n]*"\s*:\s*|(?:^|[^\w"-])[\w.-]*(?:credentials?|private[_-]?key)["'*` + "`" + `]*(?:[ \t]*:["'*` + "`" + `]*[ \t\x{a0}]+|[ \t]+=[ \t]+))("(?:\\.|[^"\\\n])*"|[^\s-]|-[^\s-])`)

// namedWord is in all that named finds, and is much quicker to look for.
var namedWord = onUse(`(?i)passphrase|credential|private[_-]?key`)

// yamlBlock is how YAML says the value is the lines below that are further in.
var yamlBlock = onUse(`^[|>][+-]?[0-9]?[+-]?[ \t]*(?:#.*)?$`)

// WithoutSecrets is text, any words somebody wrote, with [redacted] for what
// looks like a password, key or token, and the lines of text that had one. It's
// record.Redact with what else inout config save goes by, and it can miss one.
func WithoutSecrets(text string) (safe string, lines []int) {
	// What's left once the lines that went are out, and for each the line it was, and
	// what it was without what went from its start. Redact would take goneLine for
	// something hidden.
	var left, was []string
	var from []int
	raw := strings.Split(text, "\n")
	for i, line := range strings.Split(withoutNamed(withoutHeld(text)), "\n") { // the same number of lines
		before := raw[i]
		if strings.TrimSuffix(line, "\r") == goneLine {
			continue
		}
		if rest, ok := strings.CutPrefix(line, goneLine); ok {
			line, before = rest, rest
		}
		left, was, from = append(left, line), append(was, before), append(from, i)
	}
	var out []string
	// Redact leaves one line for a private key of several, and otherwise as many as
	// there were. So each key is looked at from the line it starts on, to know which
	// line comes after it.
	for start := 0; start < len(left); {
		end := start + 1
		for end < len(left) && !strings.Contains(left[end], "-----BEGIN") {
			end++
		}
		now := strings.Split(record.Redact(strings.Join(left[start:end], "\n")), "\n")
		fewer := max(end-start-len(now), 0)
		for i, line := range now {
			at := start + i
			if i > 0 {
				at = min(at+fewer, end-1)
			}
			// The last word is with what saving a setup goes by. {} is none to it, and
			// the end of a label in bold isn't a value.
			if secretArg(strings.ReplaceAll(line, takenOut, "{}")) && secretArg(strings.ReplaceAll(saysNone().ReplaceAllString(line, "{}"), ":**", ":")) {
				line = takenOut
			}
			// Redact takes out what's hidden too, near a secret, and that isn't one.
			if line != was[at] && line != unseen.Seen(was[at]) {
				lines = append(lines, from[at]+1)
			}
			out = append(out, line)
		}
		start = end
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
		var n int
		closed := quote != ""
		if closed {
			var ok bool
			if n, ok = h.closed(at); !ok || !strings.HasPrefix(strings.TrimLeft(text[at+n:], " \t\r\n"), quote) {
				n = quoteEnd(text[at:], quote[0])
			}
		} else {
			n, closed = h.held(at)
			// [v2] swordfish is words that start with a bracket, not a list.
			if closed && by == ":" && !strings.ContainsAny(text[at:at+n], "\"'\n") {
				near := text[at:min(len(text), at+n+200)]
				near = near[:n+lineEnd(near[n:])]
				after := strings.TrimLeft(near[n:], " \t")
				if after != near[n:] && after != "" && !strings.ContainsAny(after[:1], ",;.|)]}#\r") && !heldNote().MatchString(near) {
					n += len(strings.TrimSuffix(text[at+n:at+n+lineEnd(text[at+n:])], "\r"))
				}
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

// quoteEnd is where the quote that text is in closes. One that's in the middle of a
// word, or a long way on, doesn't say, and then it's the end of the line.
func quoteEnd(text string, quote byte) int {
	for i := 0; i < min(len(text), 4000); i++ {
		if text[i] == '\\' {
			i++
			continue
		}
		if text[i] == quote {
			if r, _ := utf8.DecodeRuneInString(text[i+1:]); unicode.IsLetter(r) || unicode.IsDigit(r) {
				break
			}
			return i
		}
	}
	return max(1, lineEnd(text))
}

// givenTo is the name at the end of text that what comes after it is given to,
// and by what: ":", "=", or "" for an option's space. "" is none.
func givenTo(text string) (name, by string) {
	rest := strings.TrimRight(text, " \t\r\n")
	if label := strings.TrimRight(rest, "*"); strings.HasSuffix(label, ":") { // **Passphrase:**
		rest = label
	}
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
	if n, ok := h.closed(at); ok {
		return n, true
	}
	text := h.text[at:]
	if n := emptyLine().FindStringIndex(text); n != nil {
		return n[0], false
	}
	return len(strings.TrimRight(text, "\r\n")), false
}

// closed is held for one that is, and false for one that never closes.
func (h *holder) closed(at int) (n int, ok bool) {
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
	end, ok := h.closes[at]
	return end + 1 - at, ok
}

// emptyLine is one, however lines end, or one with only spaces.
var emptyLine = onUse(`\n[ \t\r]*\n`)

// goneLine is at the start of a line that went with what was on the one before.
const goneLine = "\x00"

func gone(text string) string {
	return takenOut + strings.Repeat("\n"+goneLine, strings.Count(text, "\n"))
}

// withoutNamed takes out what named finds, with goneLine for each line of it past
// the first. It's before record.Redact, which writes over what shows where one ends.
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
		if m == nil || start+m[0] >= line {
			look = line
			continue
		}
		from, to := start+m[4], start+m[5]
		// Only JSON, with its name in quotes, says where a value ends. In words it's
		// all of the line.
		json := text[start+m[2]] == '"'
		whole := json && text[from] == '"' && to > from+1
		if whole { // "sam" "swordfish" isn't JSON
			after, _, _ := strings.Cut(text[to:min(len(text), to+200)], "\n")
			after = strings.TrimLeft(after, " \t\r")
			whole = after == "" || strings.ContainsAny(after[:1], ",}]")
		}
		if !whole {
			if to = line; from > line {
				to = stop
			}
			to -= len(text[from:to]) - len(strings.TrimSuffix(text[from:to], "\r"))
		}
		value := text[from:to]
		if n := noneFirst().FindStringIndex(value); n != nil && (json || strings.ContainsAny(value[:1], "[{") && !strings.HasPrefix(value, takenOut)) {
			to = from + max(1, n[1]-1)
			value = ""
		} else if n := numberIn().FindStringIndex(value); n != nil && json {
			value = value[:n[1]-1]
			to = from + len(value)
		} else if heldNote().MatchString(value) || strings.Trim(value, "*") == "" {
			value = ""
		} else if !whole {
			n := 0
			block := yamlBlock().MatchString(value)
			if strings.HasPrefix(value, "```") && !strings.Contains(value[3:], "```") {
				n = fenced(text[to:])
			} else if block {
				name := text[1+strings.LastIndexByte(text[:start+m[2]], '\n'):]
				marker, _, _ := strings.Cut(value, "#")
				n = furtherIn(text[to:], len(name)-len(strings.TrimLeft(name, " \t")), strings.ContainsAny(marker, "123456789"))
			} else if strings.ContainsAny(value[:1], "\"'`") {
				n = quotedOn(text[from:], len(value), !json)
			}
			if n > 0 {
				value = text[from : to+n]
				to += n
			} else if block {
				value = ""
			} else if key := keyStart().FindStringIndex(value); key != nil && !strings.Contains(value[key[1]:min(len(value), key[1]+8000)], "-----END") {
				value = strings.TrimRight(value[:key[0]], " \t")
				to = from + key[0]
				if strings.Trim(value, "\"'`") == "" {
					value = ""
				}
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

// fenced is how much of text, from the end of a line that opens a block of code, is
// the block: up to the line that closes it, or one line when none does soon.
func fenced(text string) int {
	at := lineEnd(text)
	if at == len(text) {
		return 0
	}
	if m := fenceEnd().FindStringIndex(text[at:min(len(text), at+4000)]); m != nil {
		return at + m[1]
	}
	return at + 1 + lineEnd(text[at+1:])
}

// quotedOn is how much further than the first n bytes of text, which starts with a
// quote or three, that closes: 0 when it's in those or doesn't soon. Past an empty
// line it has to close at the end of one. In words it's to the end of the line it
// closes on.
func quotedOn(text string, n int, words bool) int {
	near := text[:min(len(text), 4000)]
	end := 0
	if three := strings.Repeat(text[:1], 3); strings.HasPrefix(text, three) {
		at := strings.Index(near[3:], three)
		if at < 0 {
			return 0
		}
		end = at + 6
	} else {
		if len(near) == 1 {
			return 0
		}
		at := 1 + quoteEnd(near[1:], text[0])
		if at >= len(near) || near[at] != text[0] {
			return 0
		}
		end = at + 1
		inside := strings.ReplaceAll(near[:at], "\r", "")
		if strings.Contains(inside, "\n\n") && strings.Trim(text[end:end+lineEnd(text[end:])], " \t\r") != "" {
			return 0
		}
	}
	if end <= n {
		return 0
	}
	if words {
		end += lineEnd(text[end:])
	}
	return end - n
}

// furtherIn is how much of text, from the end of a line, is the lines of a block:
// the first starts more than in spaces along, and the others no less than it. When
// the block says how far in it is, any more than in will do.
func furtherIn(text string, in int, says bool) int {
	end, first := 0, -1
	if says {
		first = in + 1
	}
	for at := lineEnd(text); at < len(text); {
		next := at + 1 + lineEnd(text[at+1:])
		line := text[at+1 : next]
		at = next
		if strings.HasPrefix(line, goneLine) && first >= 0 {
			end = next
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		far := len(line) - len(strings.TrimLeft(line, " \t"))
		if first < 0 && far <= in || far < first {
			break
		}
		if first < 0 {
			first = far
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
