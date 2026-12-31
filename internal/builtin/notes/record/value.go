package record

import (
	"regexp"
	"slices"
	"strings"
)

// This file says where a password ends. Everything that finds where one starts
// (redact.go and said.go) asks it here. A password can have any sign in it, so
// one with no quotes round it goes on through & ; , and quotes, and one in
// quotes to the quote that closes it. In doubt more is taken, not less.

const (
	farthestClose = 4000 // characters a value in quotes can go on for over lines
	weakLine      = 200  // characters of a value looked at for signs that it's one
)

// quotes says which quotes the text up to at is inside, on its line, going
// forward only: asking again further on costs no more than what's between. In a
// text in double quotes, as JSON has a command, it also knows the quotes in it.
type quotes struct {
	text          string
	at            int
	mark, inner   string // the outer one that's open and the one in it, "" for none
	since, within int    // where what's in each starts
}

// to moves on to at.
func (q *quotes) to(at int) {
	for ; q.at < at; q.at++ {
		c := q.text[q.at]
		switch {
		case c == '\n':
			q.mark, q.inner = "", ""
		case c == '\\':
			q.at++ // what's after it opens and closes nothing, but \" in "
			if q.mark != `"` || q.at >= len(q.text) || q.text[q.at] != '"' {
				continue
			}
			if q.inner == `\"` {
				q.inner = ""
			} else if q.inner == "" {
				q.inner, q.within = `\"`, q.at+1
			}
		case q.inner != "" && shuts(q.text, q.at, q.inner):
			q.inner = ""
		case q.mark != "" && shuts(q.text, q.at, q.mark):
			q.mark, q.inner = "", ""
		case q.mark == "" && (c == '"' || q.opensAt()):
			q.mark, q.since = string(c), q.at+1
		case q.mark == `"` && q.inner == "" && q.opensAt():
			q.inner, q.within = string(c), q.at+1
		case q.mark != `"` && q.inner == "" && c == '"' && strings.IndexByte(" =([{,:"+q.mark, q.text[q.at-1]) >= 0:
			q.inner, q.within = `"`, q.at+1 // JSON in '
		}
	}
}

// opensAt says whether ' or ` is here, where one can open.
func (q *quotes) opensAt() bool {
	c := q.text[q.at]
	return (c == '\'' || c == '`') && (q.at == 0 || strings.IndexByte(" \t\n=([{,:\"", q.text[q.at-1]) >= 0)
}

// nearest is the quote that what's at at is right inside, and where that starts.
func (q *quotes) nearest() (mark string, since int) {
	if q.inner != "" {
		return q.inner, q.within
	}
	return q.mark, q.since
}

// shuts says whether mark, which is open, closes at at. A ' in a word doesn't.
func shuts(text string, at int, mark string) bool {
	return strings.HasPrefix(text[at:], mark) && (mark != "'" || !wordAt(text, at+1))
}

func wordAt(text string, at int) bool {
	return at < len(text) && (isLower(text[at]) || isUpper(text[at]) || isDigit(text[at]))
}

// extent is how a value with no quotes of its own is read.
type extent int

const (
	toSpace    extent = iota // DB_PASS=x: to a space
	toArgument               // --password x: the same, whatever comes before the space
	toSentence               // password: x y: to the end of the sentence or the line
	toLine                   // a header: to the end of the line
	toEnd                    // the same, whatever quotes are in it: Cookie: a="b"; c=d
)

var (
	// The quote a value starts with: ", ' or `, three of one, two (as CSV and
	// some SQL have it), or one with the backslashes of a text in a text.
	opens = onUse("^(?:\"{1,3}|'{1,3}|`{3}|`{1,2}|\\\\+[\"'])")
	// What another value starts with, after this one: &page=2, "; user: sam".
	anotherOne = onUse("^[&;,|][ \t]*[\\\\\"'`]*(?:[A-Za-z_][A-Za-z0-9_.-]*)[\\\\\"'`]*[ \t]*[=:](?:[^=:]|$)")
	// YAML's own way to put a text on the lines below: password: |
	yamlBlock  = onUse(`^[|>][+-]?[0-9]?[+-]?[ \t]*(?:#[^\n]*)?\r?\n`)
	yamlNested = onUse(`^[A-Za-z0-9_-]+:(?:[ \t\r\n]|$)`)
)

// value is where the secret that starts at in text begins and ends. before is
// the quotes it's inside. A quote of its own isn't part of it.
func value(text string, at int, before *quotes, how extent) (start, end int) {
	mark, inner := before.mark, before.inner
	if quote := opens().FindString(text[at:min(at+8, len(text))]); quote != "" && how != toEnd {
		n := closes(text, at+len(quote), quote)
		if n >= 0 && mark != "" && !strings.Contains(quote, mark) && scan(text[:n], at+len(quote), mark, "", toLine) < min(n, lineEnd(text, at)) {
			n = -1 // no further than the text it's in
		}
		if n >= 0 {
			if next := n + len(quote); goesOn(text, next) || len(quote) == 1 && another(text, next, mark, inner) {
				return at + len(quote), joined(text, next, mark, inner)
			}
			return at + len(quote), n
		}
		// It was cut off, unless it's what closes the quotes the name is in.
		if quote == mark || quote == inner {
			if !wordAt(text, at+len(quote)) {
				return at, at
			}
			mark, inner = "", ""
		}
		if mark == "" || !strings.HasPrefix(quote, mark) {
			return at + len(quote), scan(text, at+len(quote), mark, "", toLine)
		}
	}
	return at, scan(text, at, mark, inner, how)
}

// spaced says whether a space ends it.
func (how extent) spaced() bool { return how == toSpace || how == toArgument }

// firstLook gives look the text only a little way past at first, and all of it
// when wanted says what it found is a secret. Without that, text with many that
// aren't would be read to its end at each. Nothing found is looked for further
// on, as """ and what's in it may not close so soon.
func firstLook(text string, at int, look func(text string) (start, end int), wanted func(start, end int) bool) (start, end int, ok bool) {
	// Except a block in ```, under its name: the start of one that goes on for long
	// can be an empty line, or $HOME. The search for where it closes ends at the next
	// block, so reading each to its end costs no more than reading the text.
	if at > 0 && text[at-1] == '\n' && strings.HasPrefix(text[at:], "```") {
		if start, end = look(text); start < end && wanted(start, end) {
			return start, end, true
		}
	}
	for _, far := range []int{at + 5*weakLine, at + farthestClose + 100} {
		far = min(far, len(text))
		if start, end = look(text[:far]); start < end {
			if wanted(start, end) {
				break
			}
			if far == len(text) || strings.IndexByte("[{", text[at]) < 0 { // what's in brackets can start with something else
				if strings.IndexByte("[{", text[at]) >= 0 {
					ranOut.Add(1) // with more text after it, it would be taken
				}
				return start, end, false
			}
		}
		if far == len(text) {
			break
		}
	}
	if start >= end {
		return start, end, false
	}
	if from, to := look(text); from < to && (to > end || from > start) {
		start, end = from, to
	}
	return start, end, true
}

// goesOn says whether a value goes on at at, right after a quote or a bracket.
func goesOn(text string, at int) bool {
	return wordAt(text, at) || at < len(text) && (strings.IndexByte("!@#$%^~_", text[at]) >= 0 || strings.IndexByte("-+=/.", text[at]) >= 0 && wordAt(text, at+1))
}

// another says whether a shell would join what's in quotes at at to the value
// that has just closed: 'a'"b", 'a'\”b'. mark and inner are open round both.
func another(text string, at int, mark, inner string) bool {
	if at+1 >= len(text) || mark != "" && shuts(text, at, mark) || inner != "" && shuts(text, at, inner) {
		return false
	}
	if text[at] == '\\' && mark != `"` || strings.HasPrefix(text[at:], `\\'`) {
		at++
	}
	return (text[at] == '\'' || text[at] == '"') && at+1 < len(text) && strings.IndexByte(" \t\r\n,;:)}]", text[at+1]) < 0
}

// joined is where a value that a shell joins ends, at being right after the
// first quote in it that closed.
func joined(text string, at int, mark, inner string) int {
	from, closed := at, true
	for at < len(text) {
		c := text[at]
		switch {
		case mark != "" && shuts(text, at, mark), inner != "" && shuts(text, at, inner), strings.IndexByte(" \t\r\n", c) >= 0:
			return trimEnd(text, from, at)
		case closed && !goesOn(text, at) && !another(text, at, mark, inner):
			return at
		case mark == "" && jsonGoesOn(text, at):
			return at
		case strings.HasPrefix(text[at:], `\\'`):
			at, closed = at+3, false
		case c == '\\' && at+1 < len(text) && text[at+1] != '\n':
			at, closed = at+2, false
		case c == '\'' || c == '"':
			n := closes(text, at+1, string(c))
			if n < 0 {
				return scan(text, at, mark, inner, toSpace)
			}
			at, closed = n+1, true
		default:
			at, closed = at+1, false
		}
	}
	return len(text)
}

// scan is where the value at at ends, inside the quotes mark and inner.
func scan(text string, at int, mark, inner string, how extent) int {
	end := at
	for ; end < len(text); end++ {
		c := text[end]
		if c == '\n' || c == '\r' {
			break
		}
		if inner != "" && shuts(text, end, inner) || mark != "" && shuts(text, end, mark) {
			return end
		}
		if c == '\\' && (mark == `"` || inner == `"`) && end+1 < len(text) {
			if n := text[end+1]; n == 'n' || n == 'r' || n == 't' && how.spaced() {
				return end // a line break, as JSON writes it
			}
			end++
			continue
		}
		switch {
		case mark == "" && how != toEnd && jsonGoesOn(text, end):
			return end
		case (c == ' ' || c == '\t') && how.spaced():
			return trimEnd(text, at, end)
		case c == '.' && how == toSentence && end > at && end+1 < len(text) && text[end+1] == ' ':
			return end
		case (how == toSpace || how == toSentence) && end > at && strings.IndexByte("&;,", c) >= 0 && anotherOne().MatchString(text[end:min(end+80, len(text))]):
			return end
		}
	}
	end = min(end, len(text))
	if how.spaced() {
		return trimEnd(text, at, end)
	}
	return end
}

// jsonGoesOn says whether the quote at closes a text in JSON that was opened
// somewhere quotes couldn't tell, as in `{"a": "x"}`.
func jsonGoesOn(text string, at int) bool {
	return text[at] == '"' && at > 0 && text[at-1] != '\\' && at+1 < len(text) && strings.IndexByte("}],", text[at+1]) >= 0 &&
		(at+2 == len(text) || strings.IndexByte("}],; \t\r\n`'\"", text[at+2]) >= 0)
}

// held is what's in the brackets that start at at, when they close: a list or an
// object of secrets. ok is false for no brackets. Nothing's in {}, {{name}} and
// [name].
func held(text string, at int) (start, end int, ok bool) {
	if at >= len(text) || text[at] != '[' && text[at] != '{' {
		return 0, 0, false
	}
	if typed := typedList().FindString(text[at:min(at+60, len(text))]); typed != "" {
		at += len(typed) - 1
	}
	depth, in := 0, byte(0)
	for n := at; n < min(len(text), at+farthestClose); n++ {
		switch c := text[n]; {
		case c == '\\':
			n++
		case in != 0:
			if c == in || c == '\n' {
				in = 0
			}
		case c == '"' || c == '\'':
			in = c
		case c == '[' || c == '{':
			depth++
		case c == ']' || c == '}':
			if depth--; depth == 0 {
				inner := text[at+1 : n]
				after := n + 1
				for after < min(len(text), n+4) && strings.IndexByte("]})", text[after]) >= 0 {
					after++
				}
				if goesOn(text, after) {
					return 0, 0, false // it's only how it starts
				}
				if strings.Trim(inner, " \t\r\n") == "" || isTemplate().MatchString(inner) || standsFor().MatchString(inner) {
					return at, at, true
				}
				return at + 1, n, true
			}
		}
	}
	if len(text) <= at+farthestClose+1 {
		ranOut.Add(1)
	}
	// One that never closes goes up to the next empty line.
	if rest := text[at+1:]; strings.HasPrefix(strings.TrimLeft(rest, " \t\r"), "\n") {
		if n := strings.Index(rest[:min(len(rest), farthestClose)], "\n\n"); n >= 0 {
			return at + 1, at + 1 + n, true
		}
		return at + 1, at + 1 + min(len(rest), farthestClose), true
	}
	return 0, 0, false
}

// already says whether what's at at has been taken out, all of it.
func already(text string, at int) bool {
	if !strings.HasPrefix(text[at:], redacted) {
		return false
	}
	at += len(redacted)
	return !wordAt(text, at) && !(at < len(text) && strings.IndexByte("-+=/_@#$%^~", text[at]) >= 0 && wordAt(text, at+1))
}

// gone is what's put in place of value. It has as many lines as value had, as
// what reads the text after can go by them.
func gone(value string) string {
	if !strings.Contains(value, "\n") {
		return redacted
	}
	lines := strings.Split(value, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			lines[i] = redacted
			if strings.HasSuffix(l, "\r") {
				lines[i] += "\r"
			}
		}
	}
	return strings.Join(lines, "\n")
}

// isTemplate is what's in the outer brackets of {{name}}.
var isTemplate = onUse(`^\{[^{}"']*\}$`)

// standsFor is what's written where a password would go: [name], <token>. It's
// one word, as of several any can be a passphrase's: <lantern-key-maple>.
var standsFor = onUse(`(?i)^(?:names?|tokens?|pass(?:word|phrase)?|secrets?|keys?|values?|yours?|here|hidden|optional|required|string|id|x+)$`)

// typedList is a list as Go writes it: []string{"x"}.
var typedList = onUse(`^\[\][A-Za-z.\[\]]+\{`)

// trimEnd leaves out what a sentence or code has after a value.
func trimEnd(text string, at, end int) int {
	for end > at+1 && strings.IndexByte(".,;:)]}`*", text[end-1]) >= 0 {
		end--
	}
	return end
}

// lineEnd is where at's line ends, before the \r\n some have.
func lineEnd(text string, at int) int {
	if n := strings.IndexByte(text[at:], '\n'); n >= 0 {
		if n > 0 && text[at+n-1] == '\r' {
			n--
		}
		return at + n
	}
	return len(text)
}

// closes is where quote, which opened right before at, closes: on its line, or
// further down at the end of one. -1 is nowhere.
func closes(text string, at int, quote string) int {
	line := lineEnd(text, at)
	until := min(len(text), at+farthestClose)
	escaped := quote[0] == '\\'
	for from := at; from < until; {
		n := strings.Index(text[from:until], quote)
		if n < 0 {
			break
		}
		n += from
		from = n + len(quote)
		slashes := 0
		for n-slashes > at && text[n-slashes-1] == '\\' {
			slashes++
		}
		if escaped && slashes > 0 || !escaped && slashes%2 == 1 {
			continue // a quote in the text: \" or, in a text in a text, \\\"
		}
		if quote == "'" && from < len(text) && text[from] == '\'' {
			from++ // '' is one too, in YAML and SQL
			continue
		}
		if quote == `"` && from < len(text) && text[from] == '"' && wordAt(text, from+1) {
			from++ // and "" in CSV
			continue
		}
		if n > line && len(quote) < 3 {
			if rest := strings.TrimLeft(text[from:lineEnd(text, from)], " \t\r;,)}]"); rest != "" {
				return -1
			}
		}
		return n
	}
	if until == len(text) {
		ranOut.Add(1)
	}
	return -1
}

// below is value for one on the line under its name, at being where that
// starts: the whole line, a block in ``` or what YAML has indented. ok is false
// for a line that's about something else.
func below(text string, at int) (start, end int, ok bool) {
	if strings.HasPrefix(text[at:], "```") {
		start = min(lineEnd(text, at)+1, len(text))
		if start < len(text) && text[start-1] == '\r' {
			start++
		}
		if n := strings.Index(text[start:], "\n```"); n >= 0 {
			return start, start + n, true
		}
		ranOut.Add(1)
		// It never closes, so only its first line that isn't empty is taken.
		for start < len(text) {
			next := lineEnd(text, start)
			if strings.TrimSpace(text[start:next]) != "" {
				return start, next, true
			}
			start = min(next+1, len(text))
			if start < len(text) && text[start-1] == '\r' {
				start++
			}
		}
		return start, start, true
	}
	end = lineEnd(text, at)
	line := text[at:end]
	if yamlNested().MatchString(line) {
		return at, at, false
	}
	return at, end, len(strings.Fields(line)) <= 8 || strongly(line)
}

// bracketed says whether what starts at at is in [] or {} or a list.
func bracketed(text string, at int) bool {
	before := strings.TrimRight(text[max(0, at-20):at], " \t")
	return before != "" && strings.IndexByte("[{-*+", before[len(before)-1]) >= 0
}

// listMark is what's before an item of a list.
var listMark = onUse(`^[-*+][ \t]+`)

// listed is the items of a list, at being where the first one's text starts. Of
// a list that's in sentences, only a first one that looks like a password is.
func listed(text string, at int) (start, end int) {
	if _, to, ok := held(text, at); ok {
		end = lineEnd(text, to)
	} else if end = lineEnd(text, at); len(strings.Fields(text[at:end])) > 2 {
		item := text[at:end]
		if !loosely(item) {
			return at, at
		}
		return at, end
	}
	for next := end; next < len(text); {
		if text[next] == '\r' {
			next++
		}
		next++
		if next >= len(text) {
			ranOut.Add(1)
		}
		if next > len(text) {
			break
		}
		line := text[next:lineEnd(text, next)]
		item := strings.TrimLeft(line, " \t")
		mark := listMark().FindString(item)
		if mark == "" {
			break
		}
		if _, to, ok := held(text, next+len(line)-len(item)+len(mark)); ok {
			next = lineEnd(text, to)
		} else if len(strings.Fields(item)) <= 3 {
			next += len(line)
		} else {
			break
		}
		end = next
	}
	return at, end
}

// indented is the lines from at that are indented, or empty, which is a YAML
// block's text.
func indented(text string, at int) (start, end int) {
	start, end = at, at
	for {
		if at >= len(text) {
			ranOut.Add(1)
			return start, end
		}
		next := lineEnd(text, at)
		line := text[at:next]
		if strings.TrimSpace(line) != "" {
			// The first line's own spaces say how far in the block is.
			in := len(line) - len(strings.TrimLeft(line, " \t"))
			if start == end {
				start += in
				if in == 0 {
					return at, at
				}
			} else if in < start-lineStart(text, start) {
				return start, end
			}
			end = next
		}
		if at = next + 1; at < len(text) && text[next] == '\r' {
			at++
		}
	}
}

func lineStart(text string, at int) int { return strings.LastIndexByte(text[:at], '\n') + 1 }

// isVariable says whether word is where a secret is kept and not one: $X,
// ${DEPLOY_TOKEN}, $(pass show db). A password can start with a $ too, but it's
// a rare variable that has capitals or small letters mixed with digits: $db1 is
// one, and $ecret99 isn't.
func isVariable(word string) bool {
	return aCommand().MatchString(word) || variable().MatchString(word) && !mixed(word) && !smallAndDigits().MatchString(word)
}

var aCommand = onUse(`^\$\([a-z][a-z0-9_./-]*(?:[ )]|$)`)

var smallAndDigits = onUse(`^\$[a-z]{4,}[0-9]+[a-z0-9]*$`)

var variable = onUse(`^\$\{?[A-Za-z_][A-Za-z0-9_]*[^A-Za-z0-9_]*$`)

// strongly says whether any word of words looks like a password by itself: it
// has small letters, capitals and digits, or letters, digits and a sign that
// names and paths don't have.
func strongly(words string) bool {
	for _, w := range strings.Fields(words[:min(len(words), weakLine)]) {
		w = strings.Trim(w, ".,;:!?)([]{}*`\"'")
		if len(w) < 5 || isPlain(w) || isVariable(w) || strings.ContainsAny(w, "\x01") || namesPath().MatchString(w) {
			continue
		}
		if mixed(w) || strings.ContainsAny(w, "0123456789") && letters(w) && strings.ContainsAny(w, "@$%^&*!+~;?#|") {
			return true
		}
	}
	return false
}

// loosely is strongly, or a word of letters and digits that isn't a file, a
// version or a branch: zebra7.
func loosely(words string) bool {
	if strongly(words) {
		return true
	}
	fields := strings.Fields(words[:min(len(words), weakLine)])
	return slices.ContainsFunc(fields[:min(len(fields), 5)], func(w string) bool {
		if _, set, ok := strings.Cut(w, ":-"); ok { // ${X:-x}
			w = set
		}
		w = strings.Trim(w, "-.,;:!?)([]{}*`\"'")
		return len(w) >= 6 && !strings.ContainsAny(w, "/._-\x01<>()[]") && strings.ContainsAny(w, "0123456789") && givesIt(w, false)
	})
}

func letters(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' }) >= 0
}

// namesPath is a file, a link's path, a place in a list or a test's name.
var namesPath = onUse(`^[~.]?/|/.*/|\.[a-z]{1,5}(?::[0-9]+)?$|\[[0-9a-z]*\]|^Test[A-Z]|^[A-Za-z_][A-Za-z0-9_]*\((?:"|[A-Za-z0-9_]*\))`)

var shortFlag = onUse(`^-[A-Za-z]$`)

// redactAt takes out the value that starts where each match of re ends, when
// gives says so of it.
func redactAt(text string, re *regexp.Regexp, how extent, gives func(value string, quoted bool) bool) (cuts []span) {
	from, in := 0, &quotes{text: text}
	for _, m := range re.FindAllStringIndex(text, -1) {
		if m[1] < from || m[1] >= len(text) {
			continue
		}
		in.to(m[1])
		how := how
		if mark, since := in.nearest(); mark != "" && shortFlag().MatchString(text[since:m[1]]) {
			how = toLine // "-px y"
		}
		start, end, ok := firstLook(text, m[1], func(text string) (int, int) {
			if how == toLine && strings.Contains(text[m[0]:m[1]], "\n") {
				if mark := listMark().FindString(text[m[1]:]); mark != "" {
					if start, end := listed(text, m[1]+len(mark)); start < end {
						return start, end
					}
				}
			}
			if how == toLine {
				if start, end, ok := held(text, m[1]); ok {
					return start, end
				}
			}
			return value(text, m[1], in, how)
		},
			func(start, end int) bool { return !already(text, start) && gives(text[start:end], start > m[1]) })
		if !ok {
			continue
		}
		cuts = append(cuts, span{start, end, gone(text[start:end])})
		from = end
	}
	return cuts
}
