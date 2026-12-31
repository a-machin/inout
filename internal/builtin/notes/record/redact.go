package record

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/unseen"
)

// The floatterm's redaction (claude_notes.lua), ported pattern for pattern. Lua's %w,
// %u, %l, %d and %s are ASCII classes, written out here as such.

const redacted = "[redacted]"

// secretName says whether a key's value is a secret: password, passwd or secret
// anywhere in the name, or ending in token or api key (so max_tokens is kept).
func secretName(name string) bool {
	name = strings.ToLower(name)
	return strings.Contains(name, "password") ||
		strings.Contains(name, "passwd") ||
		strings.Contains(name, "secret") ||
		strings.HasSuffix(name, "token") ||
		apiKeyName().MatchString(name)
}

var apiKeyName = onUse(`api[ _-]?key$`)

// likelyName is a name that mostly has a secret, but not when its value is a
// variable or a path: DB_PASS="$X". PASS and PWD on their own are a test's
// result and the folder a shell is in, first-pass is a heading, and only in
// capitals is _KEY more a secret than a column. plainName is those that aren't.
var (
	likelyName = onUse(`(?i:passphrase|passcode|(?:access|private|signing|encryption)[ _-]?key|_pass|_pwd)$|^pwd$|[A-Z0-9]PASS$|^(?:db|user|admin)Pass$|[A-Z0-9]_(?:KEY|PAT)$`)
	plainName  = onUse(`(?:SORT|CACHE|PRIMARY|FOREIGN|PARTITION|PUBLIC)_KEY$|(?i:first|second|two|single|render)_pass$|(?:BY|COM|SUR)PASS$`)
)

// hasSecret says whether value, given to name, is a secret. literal is that it's
// in single quotes, where a $ is only a $.
func hasSecret(name, value string, literal bool) bool {
	if secretName(name) {
		return true
	}
	if !likelyName().MatchString(name) || plainName().MatchString(name) {
		return false
	}
	switch {
	case value == "":
		return true
	case value[0] == '$':
		return literal || !isVariable(value)
	case strings.IndexByte("~/.", value[0]) >= 0, strings.HasPrefix(value, "--"): // a path or a flag, mostly
		first, _, _ := strings.Cut(value, " ")
		return mixed(first) && !strings.Contains(first[1:], "/")
	}
	return true
}

// weakName is a name that can be many things, so it's what it's given that says:
// pass: 12 of 12, pin: the tab, login: sam / x.
var (
	weakName = onUse(`(?i)^(?:pass|pw|log[_-]?(?:in|on)|sign[_-]?(?:in|on)|auth|bearer)$|(?:^|[_-])creds?$|credential|api[ _-]?key|tokens?|private[_-]?key|[_-]pat$`)
	// These are said of much else: login: fixed in build42.
	loginName = onUse(`(?i)^(?:log[_-]?(?:in|on)|sign[_-]?(?:in|on)|auth|bearer)$`)
	// These only count when they're given one: --auth x, key=x.
	givenName = onUse(`(?i)^(?:auth|authorization|key|pat)$`)
	pinName   = onUse(`^(?i:pin|pin[ _-]?code|otp|2fa)$`)
	numberIn  = onUse(`^-?[0-9.]+(?:[;)}\]]|,?\s*$|,\S)`)
	// A way to sign in or a kind of key, and not one: auth: oauth2.
	aWay = onUse(`(?i)^(?:oauth[12]?|saml2?|sha[0-9]{1,3}|[hre]s(?:256|384|512)|ed25519|value[0-9]*)[;)}\]"',]*$`)
	// What's said of one: --token-file x.
	aboutOne = onUse(`(?i)[_-](?:file|path|dir|url|name|id|type)$`)
	pinValue = onUse(`^[0-9]{4,8}\b`)
)

// inBrackets is that value is what's in [] or {}, so it's no sentence.
func weakGives(name, value string, given, inBrackets bool) bool {
	value = strings.TrimLeft(value, "[{ \t\r\n")
	if aWay().MatchString(value) || !inBrackets && aboutOne().MatchString(name) {
		return false
	}
	if inBrackets && (weakName().MatchString(name) || pinName().MatchString(name)) {
		return slices.ContainsFunc(strings.Fields(value[:min(len(value), weakLine)]), loosely)
	}
	switch {
	case given && givenName().MatchString(name):
		return loosely(value)
	case pinName().MatchString(name):
		return pinValue().MatchString(value) || strongly(value) || len(strings.Fields(value)) <= 2 && loosely(value)
	case !weakName().MatchString(name), numberIn().MatchString(value):
		return false
	case loginName().MatchString(name):
		return strongly(value) || len(strings.Fields(value)) <= 2 && loosely(value)
	}
	return loosely(value)
}

func entropy(s string) float64 {
	counts := map[byte]int{}
	for i := 0; i < len(s); i++ {
		counts[s[i]]++
	}
	bits := 0.0
	for _, n := range counts {
		p := float64(n) / float64(len(s))
		bits -= p * math.Log2(p)
	}
	return bits
}

func isUpper(c byte) bool { return 'A' <= c && c <= 'Z' }
func isLower(c byte) bool { return 'a' <= c && c <= 'z' }
func isDigit(c byte) bool { return '0' <= c && c <= '9' }

// mixed says whether s has upper case, lower case and digits.
func mixed(s string) bool {
	var upper, lower, digit bool
	for i := 0; i < len(s); i++ {
		upper = upper || isUpper(s[i])
		lower = lower || isLower(s[i])
		digit = digit || isDigit(s[i])
	}
	return upper && lower && digit
}

// looksRandom says whether a long run of key characters is a key: it mixes upper
// case, lower case and digits in one long piece. Hex hashes (no upper case) and paths
// or branch names made of short words between / - _ are kept.
func looksRandom(run string) bool {
	if len(run) < 40 || !mixed(run) {
		return false
	}
	// An AWS secret access key: 40 characters of base64, no padding.
	if len(run) == 40 && !strings.ContainsAny(run, "_-=") && run[0] != '/' {
		return true
	}
	for _, piece := range strings.FieldsFunc(run, func(r rune) bool { return r == '/' || r == '_' || r == '-' }) {
		if len(piece) >= 20 && mixed(piece) && entropy(piece) >= 3.5 {
			return true
		}
	}
	return false
}

var (
	// `name=value`, `name: value`, `name := value`, `"name":"value"` (escaped quotes
	// too, as in a tool's JSON input), `**Name:** value`, `name (which): value` and
	// `'name' => 'value'`, up to where the value starts.
	nameAndSeparator = onUse("((?i:api|access|private|secret|signing|encryption) (?i:key)|[A-Za-z0-9_-]+)[\\\\\"'*`]*(?: \\([A-Za-z0-9 ]{1,20}\\))?[\t\n\v\f\r ]*(?::\\*\\*|:=?|==?>?|->|→)[\t\n\v\f\r ]*")
	// So can a password written out after a colon, up to the end of the sentence.
	passwordName = onUse(`(?i)pass(?:word|wd|phrase|code)|^(?:pwd|pw|pass|creds?|credentials?|log[ _-]?in|auth)$`)
	// What stands where a password would be: <token>, ..., ****.
	// And what says there's none, or what kind it is.
	placeholder = onUse(`^(?:[.…*]+|\{\{[^{}\n]*\}\}|(?i:null|nil|none|true|false|undefined|string|number|int|boolean|bool|required|optional)[}\])]*)$`)
	anotherFlag = onUse(`^-(?:-[a-z]|[A-Za-z]+(?:[\s"']|$))`)
	flagName    = onUse(`--([A-Za-z0-9_-]+)(?:\\*["'],[\t\n\v\f\r ]*|(?:\\*["'])?[\t\n\v\f\r ]+)`)
	// A flag that only sounds like one: --ask-pass, --no-db-pass.
	plainFlag = onUse(`^(?:no|ask)-|-ask-`)
	// What's after an empty value: password = "", nil.
	givenNothing = onUse(`^(?:&&|\|\||[;|&])(?:[ \t]|$)`)
	keyEnds      = onUse(`^\\*"[ \t]*:[ \t]*\\*"`)
	afterEmpty   = " \t\r\n,;)}]&|>:/"
	// The next setting, after one that's given nothing: Secret=;Server=db, or
	// DB_PASS= and a line that sets another.
	nextOnLine = onUse(`^[;&][ \t]*[A-Za-z_]+(?: [A-Za-z]+)?[ \t]*(?:=[^=]|:[ \t])`)
	nextBelow  = onUse(`^(?:export[ \t]+)?(?:[A-Za-z_][A-Za-z0-9_.-]*[ \t]+=[ \t]|[A-Z][A-Z0-9_]*=[^=]|[a-z][a-z_.-]*=[^=])`)
	// "password": {"type": "string"} says what kind it is.
	aSchema     = onUse(`^\{\s*["']?(?:type|\$ref)["']?\s*:\s*["']?(?:string|object|number|integer|boolean|array|password|text|#)`)
	schemaGives = onUse(`(?i)default|example|const|enum|value`)
	inAngles    = onUse(`^<([A-Za-z _-]+)>(?:[^A-Za-z0-9]|$)`)
	secondWord  = onUse(`^["'][ \t]+["']`)
)

func isPlaceholder(value string) bool {
	if inner, ok := strings.CutPrefix(value, "<"); ok {
		inner, _, ok = strings.Cut(inner, ">")
		return ok && standsFor().MatchString(inner) && len(value) <= len(inner)+4
	}
	return placeholder().MatchString(value)
}

// redactValues redacts the values of secret names, and of `--name value` for a
// secret name. Only the name and separator are stepped over, so a name inside an
// unrelated value (a URL's ?token=) is still seen.
func redactValues(text string) (cuts []span) {
	from, in := 0, &quotes{text: text}
	for {
		m := nameAndSeparator().FindStringSubmatchIndex(text[from:])
		if m == nil {
			break
		}
		at := from + m[2]
		name, separator, end := text[at:from+m[3]], text[from+m[3]:from+m[1]], from+m[1]
		name = strings.TrimLeft(name, "-") // --key=x
		from = end
		// The name first: a value can run to the end of the text, so measuring one
		// after every name in "key=key=key=..." reads the rest again each time.
		sure := hasSecret(name, "", false)
		given := strings.HasSuffix(separator, "=") || separator[0] == '"' && !strings.EqualFold(name, "key") // --key=x, "auth": "x"
		if name == "PASS" && strings.Contains(separator, ":") && strings.Trim(text[lineStart(text, at):at], "- \t") == "" {
			continue // go test's
		}
		if !sure && !weakName().MatchString(name) && !pinName().MatchString(name) && !(given && givenName().MatchString(name)) || already(text, from) {
			continue
		}
		if strings.Contains(separator, "(optional") || strings.Contains(separator, "(required") {
			continue // what kind it is: token (optional): string
		}
		in.to(at)
		named := *in // the quotes its name is in, which can close before the value
		in.to(from)
		arrow := strings.Contains(separator, ">")
		start, stop, ok := firstLook(text, from, func(text string) (int, int) { return valueOf(text, from, name, separator, &named, in) }, func(start, stop int) bool {
			it := text[start:stop]
			literal := start > from && strings.HasSuffix(text[from:start], "'")
			switch {
			case already(text, start), isPlaceholder(it):
				return false
			case arrow && start == from && !loosely(it): // token => token.id
				return false
			case sure:
				return hasSecret(name, it, literal)
			}
			return weakGives(name, it, given || start > from && !strings.EqualFold(name, "key"), bracketed(text, start))
		})
		if ok {
			cuts = append(cuts, span{start, stop, gone(text[start:stop])})
			from = stop
			// A key in JSON with the name in the middle of it: "password: abc token": "x".
			if next := keyEnds().FindString(text[from:]); next != "" && in.mark == `"` {
				if start, stop := value(text, from+len(next), &quotes{text: text}, toSpace); start < stop {
					cuts = append(cuts, span{start, stop, gone(text[start:stop])})
					from = stop
				}
			}
		}
	}
	return cuts
}

// secretBlocks are the blocks in ``` that are under a secret name. redactValues
// often takes only the first line of one, or nothing: it looks only a little way past
// a name at first, and knows only blocks that aren't indented or quoted. These are
// found before anything is taken and taken after all else is, so what's in a block,
// or after one that never closes, is found as if this weren't here. All it does is
// take more.
func secretBlocks(text string) (blocks []span) {
	fences, balanced := fencesIn(text)
	from := 0
	for i, f := range fences {
		if f.line < from {
			continue // it closes the one before
		}
		above := lineAbove(text, f.line)
		var m []int
		if strings.ContainsAny(above, ":=>→") {
			for _, one := range nameAndSeparator().FindAllStringSubmatchIndex(above, -1) {
				if one[1] == len(above) {
					m = one
				}
			}
		}
		if m == nil {
			continue
		}
		name, separator := strings.TrimLeft(above[m[2]:m[3]], "-"), above[m[3]:m[1]]
		sure := hasSecret(name, "", false)
		if !sure && !weakName().MatchString(name) && !pinName().MatchString(name) || name == "PASS" ||
			strings.Contains(separator, "(optional") || strings.Contains(separator, "(required") {
			continue
		}
		if f.closes {
			// A sample that ends in DB_PASS= has what's written about it below. But
			// in a text that starts inside a block it's the other way round.
			ranOut.Add(1) // balanced is about the whole text
			if balanced {
				continue
			}
		}
		start, end, next := f.after, len(text), -1
		for _, other := range fences[i+1:] {
			if f.endsAt(other) {
				end, next = max(start, other.line-1), other.after
				if other.opens {
					next = other.line
				}
				break
			}
		}
		for start < end && emptyLine(text[start:lineEnd(text, start)]) {
			start = lineAfter(text, start)
		}
		if next < 0 { // it never closes, so only its first line that isn't empty is taken
			ranOut.Add(1)
			end = lineEnd(text, start)
			next = end
		}
		if start >= end {
			continue
		}
		it := text[start:min(end, start+5*weakLine)] // that says enough, and blocks can be inside one another
		if f.quotes > 0 {
			it = quoteMarks().ReplaceAllString(it, "")
		}
		it = strings.TrimLeft(it, " \t")
		if start > f.after {
			it = "\n" + it // one under an empty line isn't just a path or a variable
		}
		left := strings.TrimSpace(strings.ReplaceAll(it, redacted, "")) // it may have been through here before
		if left == "" || isPlaceholder(left) || sure && !hasSecret(name, it, false) || !sure && !weakGives(name, it, true, false) {
			continue
		}
		blocks = append(blocks, span{from: start, to: end})
		from = next
	}
	return blocks
}

// quoteMarks are what Markdown puts before each line of a quote.
var quoteMarks = onUse(`(?m)^[ \t]*(?:>[ \t]?)+`)

// emptyLine says whether a line has nothing in it, in a quote or not.
func emptyLine(line string) bool { return strings.Trim(line, " \t\n\v\f\r>") == "" }

// lineAbove is the end of the last line before at that isn't empty, at being where
// a line starts. It has the line's own end, and is "" when there's none.
func lineAbove(text string, at int) string {
	for at > 0 {
		start := lineStart(text, at-1)
		if line := text[start:at]; !emptyLine(line) {
			return line[max(0, len(strings.TrimRight(line, " \t\n\v\f\r"))-weakLine):]
		}
		at = start
	}
	return ""
}

// fence is a line that starts with ``` or more, in a list or a quote or not.
type fence struct {
	line, after   int  // where it starts, and the next line does
	quotes, width int  // how many > are before it, and how far in it is after those
	ticks         int  // how many ` it has
	opens         bool // it can only open a block, as ```go and - ``` do
	closes        bool // it closes one, going by the fences before it
}

// endsAt says whether other can close the block f opens: it's no deeper in, and has
// as many `. One that only opens a block can too, as f's end may be missing.
func (f fence) endsAt(other fence) bool {
	return other.ticks >= f.ticks && (other.quotes < f.quotes || other.quotes == f.quotes && other.width <= f.width+3)
}

// beforeFence is what a line can have before its fence: spaces, a quote's marks and
// a list's.
var beforeFence = onUse(`^[ \t>]*(?:(?:[-*+]|[0-9]+[.)])[ \t]+[ \t>]*)*$`)

// fencesIn is text's fences, and whether each block in it closes. One that can only
// open a block, and is in one, says that text started inside another, and that those
// before it were read the wrong way round.
func fencesIn(text string) (fences []fence, balanced bool) {
	var last, inner fence // the ones that opened the block, and the one in it
	open, inside, wrong := false, false, false
	for from := 0; ; {
		n := strings.Index(text[from:], "```")
		if n < 0 {
			return fences, !open && !wrong
		}
		at := from + n
		from = at + len("```")
		f := fence{line: at}
		for f.line > 0 && strings.IndexByte(" \t>-*+.)0123456789", text[f.line-1]) >= 0 {
			f.line--
		}
		before := text[f.line:at]
		if f.line > 0 && text[f.line-1] != '\n' || !beforeFence().MatchString(before) {
			continue
		}
		f.after = lineAfter(text, at)
		from = f.after
		after := text[at:lineEnd(text, at)]
		what := strings.TrimLeft(after, "`")
		if strings.Contains(what, "`") {
			continue // ```x``` on one line
		}
		f.ticks = len(after) - len(what)
		f.opens = strings.TrimSpace(what) != "" || strings.Trim(before, " \t>") != ""
		for _, c := range before {
			switch c {
			case '>':
				f.quotes, f.width = f.quotes+1, 0
			case '\t':
				f.width += 4
			default:
				f.width++
			}
		}
		switch {
		case !open:
			open, last = true, f
		case f.ticks < last.ticks: // ``` in a block that opened with ````
			switch {
			case !inside || f.opens:
				wrong = wrong || inside
				inside, inner = true, f
			case inner.endsAt(f):
				inside, f.closes = false, true
			}
		case f.opens:
			wrong, last, inside = true, f, false
		case last.endsAt(f):
			wrong = wrong || inside
			open, inside, f.closes = false, false, true
		}
		fences = append(fences, f)
	}
}

// lineAfter is where the line after at's starts, or the end of text.
func lineAfter(text string, at int) int {
	if n := strings.IndexByte(text[at:], '\n'); n >= 0 {
		return at + n + 1
	}
	return len(text)
}

// emptyAt says whether "" or ” is all that's given at at.
func emptyAt(text string, at int) bool {
	q := text[at:min(at+2, len(text))]
	return (q == `""` || q == "''") && (at+2 == len(text) || strings.IndexByte(afterEmpty, text[at+2]) >= 0)
}

// valueOf is where the value of name begins and ends. The name is in the quotes
// named, and the value in the quotes in.
func valueOf(text string, at int, name, separator string, named, in *quotes) (start, end int) {
	if emptyAt(text, at) {
		return at, at
	}
	if nothing := givenNothing().FindString(text[at:min(at+8, len(text))]); nothing != "" && strings.TrimRight(separator, " \t\n") != separator {
		return at, at // DB_PASS= && run
	}
	if m := inAngles().FindStringSubmatch(text[at:min(at+100, len(text))]); m != nil {
		if standsFor().MatchString(m[1]) {
			return at, at // <token>
		}
		return at + 1, at + 1 + len(m[1])
	}
	under := strings.Contains(separator, "\n")
	if line := text[at:min(at+100, len(text))]; under && nextBelow().MatchString(line) || !under && separator == strings.TrimRight(separator, " \t") && nextOnLine().MatchString(line) {
		return at, at
	}
	if start, end, ok := held(text, at); ok {
		if aSchema().MatchString(text[at:min(at+100, len(text))]) && !schemaGives().MatchString(text[start:end]) {
			return at, at
		}
		return start, end
	}
	if strings.Contains(separator, ":") {
		if block := yamlBlock().FindString(text[at:min(at+200, len(text))]); block != "" {
			if start, end := indented(text, at+len(block)); start < end {
				return start, end
			}
		}
	}
	// The same line break as JSON writes it.
	for in.mark == `"` && at+1 < len(text) && text[at] == '\\' && (text[at+1] == 'n' || text[at+1] == 'r') {
		at += 2
	}
	how := toSpace
	switch {
	case wholeOfIt(named, in):
		how = toLine // '--password=a b'
	case strings.Contains(separator, ":") && !strings.Contains(separator, "=") && passwordName().MatchString(name):
		how = toSentence
	case strings.HasPrefix(named.text[named.at:], "--") && !strings.Contains(separator, ":"):
		how = toArgument
	}
	if mark := listMark().FindString(text[at:min(at+20, len(text))]); under && mark != "" {
		return listed(text, at+len(mark))
	}
	if under && opens().FindString(text[at:min(at+8, len(text))]) != `"` {
		switch start, end, ok := below(text, at); {
		case !ok:
			return at, at
		case how == toSentence || strings.HasPrefix(text[at:], "```"):
			return start, end
		}
	}
	start, end = value(text, at, in, how)
	// Who and the password, one after the other: Credentials: "sam" "x".
	for start == at+1 && in.mark == "" && strings.Contains(separator, ":") && secondWord().MatchString(text[end:min(end+20, len(text))]) {
		next := end + len(secondWord().FindString(text[end:min(end+20, len(text))]))
		n := closes(text, next, text[next-1:next])
		if n < 0 || n > lineEnd(text, at) {
			break
		}
		end = n
	}
	return start, end
}

// wholeOfIt says whether the quotes a value is in opened right before its name:
// '--password=a b'. A text in JSON is more often a whole command, so there only a
// flag's is: {"command": "DB_PASS=x make"}. So is what bash -c is given.
func wholeOfIt(named, in *quotes) bool {
	mark, since := named.nearest()
	now, still := in.nearest()
	if mark == "" || mark == "`" || mark != now || since != still || strings.Trim(named.text[since:named.at], "-") != "" {
		return false
	}
	before := strings.TrimRight(named.text[:since-len(mark)], " \t")
	return named.text[since] == '-' || !strings.HasSuffix(before, `":`) && !strings.HasSuffix(before, " -c")
}

// redactFlags redacts what follows `--name ` for a secret name, also as a list
// of arguments has them: "--password", "x". As above, only the name is stepped
// over: --command "run --token abc".
func redactFlags(text string) (cuts []span) {
	from, in := 0, &quotes{text: text}
	for _, m := range flagName().FindAllStringSubmatchIndex(text, -1) {
		name, at := text[m[2]:m[3]], m[1]
		if m[0] < from || at >= len(text) || already(text, at) || anotherFlag().MatchString(text[at:min(at+60, len(text))]) {
			continue
		}
		if !secretName(name) && !strings.EqualFold(name, "pass") && !weakName().MatchString(name) && !givenName().MatchString(name) && !pinName().MatchString(name) && (plainFlag().MatchString(name) || !hasSecret(strings.ReplaceAll(name, "-", "_"), "", false)) {
			continue
		}
		in.to(m[0])
		look := func(text string) (int, int) {
			if start, end, ok := held(text, at); ok {
				return start, end
			}
			return value(text, at, in, toArgument)
		}
		start, end, ok := firstLook(text, at, look, func(start, end int) bool {
			given, literal := text[start:end], start > at && strings.HasSuffix(text[at:start], "'")
			return !already(text, start) && !isPlaceholder(given) && !anotherFlag().MatchString(given) &&
				(strings.EqualFold(name, "pass") || hasSecret(strings.ReplaceAll(name, "-", "_"), given, literal) || weakGives(name, given, true, bracketed(text, start)))
		})
		if !ok {
			continue
		}
		cuts = append(cuts, span{start, end, gone(text[start:end])})
		from = end
	}
	return cuts
}

// replaceSubmatch is regexp's ReplaceAllStringFunc with the submatches, where
// returning false keeps the match as it was (as a Lua gsub function returning nil).
func replaceSubmatch(re *regexp.Regexp, s string, f func(m []string) (string, bool)) string {
	var out strings.Builder
	last := 0
	for _, loc := range re.FindAllStringSubmatchIndex(s, -1) {
		m := make([]string, len(loc)/2)
		for i := range m {
			if loc[2*i] >= 0 {
				m[i] = s[loc[2*i]:loc[2*i+1]]
			}
		}
		if repl, ok := f(m); ok {
			out.WriteString(s[last:loc[0]])
			out.WriteString(repl)
			last = loc[1]
		}
	}
	out.WriteString(s[last:])
	return out.String()
}

// Query (or fragment) parameters whose values are secrets, by a word in their name.
var secretParams = []string{"token", "key", "secret", "password", "passwd", "signature"}

var urlParam = onUse(`([?&;#])([^=&;#]+)=([^&;#]*)`)

var (
	// Who signs in, in a link: https://sam:secret@example.com, or a token alone,
	// which is longer than a name or has a number in it.
	linkLogin = onUse(`^(https?://)([^/?#]*)@`)
	// Links that let in anyone who has them.
	openLink = onUse(`(?i)^(https?://(?:hooks\.[a-z0-9.-]+|hc-ping\.com|api\.telegram\.org|(?:[a-z]+\.)?discord(?:app)?\.com/api/webhooks)/).+`)
)

// redactURL keeps a link whole but for its login, the values of its secret
// parameters (?token=, a signed URL's signature) and the path of a webhook, as a
// document's or design's id looks like a random key.
func redactURL(url string) string {
	url = replaceSubmatch(linkLogin(), url, func(m []string) (string, bool) {
		_, secret, both := strings.Cut(m[2], ":")
		if !both {
			secret = m[2]
		}
		if !both && len(secret) < 20 && !strings.ContainsAny(secret, "0123456789") {
			return "", false
		}
		return m[1] + redacted + "@", secret != "" && !isVariable(secret)
	})
	url = openLink().ReplaceAllString(url, "${1}"+redacted)
	url = replaceSubmatch(urlParam(), url, func(m []string) (string, bool) {
		lower := strings.ToLower(m[2])
		for _, word := range secretParams {
			if m[3] != "" && strings.Contains(lower, word) {
				return m[1] + m[2] + "=" + redacted, true
			}
		}
		return "", false
	})
	return redactKeys(jwt().ReplaceAllString(url, "${1}"+redacted))
}

var (
	link          = onUse("https?://[^\t\n\v\f\r \"'<>\\\\`]+")
	linkHeld      = onUse("\x01([0-9]+)\x02")
	privateKey    = onUse(`(?s)-----BEGIN[A-Z ]*PRIVATE KEY(?: BLOCK)?-----.*?-----END[A-Z ]*PRIVATE KEY(?: BLOCK)?-----`)
	privateKeyCut = onUse(`-----BEGIN[A-Z ]*PRIVATE KEY(?: BLOCK)?-----\s*(?:[A-Za-z-]+: [^\n\\]{0,200}(?:\n|\\n))*[A-Za-z0-9+/=\t\n\v\f\r \\]*`)
	authorization = onUse(`[Aa]uthorization[\\"']*[\t\n\v\f\r ]*[:=][\t\n\v\f\r ]*`)
	cookie        = onUse(`\b(?:[Ss]et-)?[Cc]ookie(?:\\*["'])?: ?(?:\\*["'])?[^\n"'= \\]+=`)
	bearer        = onUse(`([Bb]earer[\t\n\v\f\r ]+)([A-Za-z0-9\-._~+/]+=*)`)
	// \n in a tool's JSON input is no part of the word after it.
	alnumRun = onUse(`\\[nrtbf]|\\u[0-9a-fA-F]{4}|[A-Za-z0-9]+`)
	jwt      = onUse(`(^|\\[nrtbf]|\\u[0-9a-fA-F]{4}|[^A-Za-z0-9_-])eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
	awsKeyID = onUse(`^A[KS]IA[A-Z0-9]{16}$`)
	keyRun   = onUse(`[A-Za-z0-9+/=_-]+`)
	// postgres://sam:secret@db. A web link's is redactURL's.
	login = onUse(`(://[^/\s:@"'<>]*:)([^/\s"'<>][^/\s"'<>]*|[^/\s"'<>0-9][^\s"'<>]*)@`)
	// A hex string is a commit or a checksum unless it's called a key.
	hexKey = onUse("(?i)(\\b(?:key|token|secret|password|passphrase)[\\s:=`\"'*]+(?:is\\s+)?[`\"'*]*)[0-9a-f]{32,}[A-Za-z0-9_-]*")
)

// inPrograms are passwords given to programs that have their own way to take
// one, and in XML and SQL, each up to where the password starts. Each program
// has its own: in one pattern, Go would read the rest of the line for one
// program at every match of another.
var inPrograms = []seek{
	{having("sshpass"), onUse(`\bsshpass[ \t]+-p[ \t]*`)},
	{having("mysql"), onUse(`\bmysql\w*\b[^\n|;&]*?[ \t"]-p`)},
	{having("redis-cli"), onUse(`\bredis-cli\b[^\n|;&]*?[ \t]-a[ \t]+`)},
	{having("IDENTIFIED BY", "PASSWORD"), onUse(`\b(?:IDENTIFIED BY|WITH (?:ENCRYPTED )?PASSWORD|SET PASSWORD =) `)},
}

var (
	// Any that's told who signs in: docker login -u sam -p x. A port isn't one.
	signsIn   = onUse(`[ \t](?:-u|--user|--username|login)(?:[ =][^\n|;&]*?)?[ \t]-p[ \t]+`)
	sqlSmall  = onUse(`(?i:\bidentified by|\bwith (?:encrypted )?password|\bset password =) `)
	portValue = onUse(`^[0-9]{1,5}(?::|$)`)
	// The parts of a curl command: itself, a flag that signs in, and its end.
	curlPart = onUse(`\bcurl\b|[\s"'](-[uU](?:\\*["'],[ \t]*|[ \t=]*)|--(?:proxy-)?user(?:\\*["'],[ \t]*|[ \t=]+))|\\\n|[\n|;&]`)
	// What's in a tag that's called one, and in the value of a setting that is, as
	// XML, Kubernetes and others write it: "name": "DB_PASSWORD", "value": "x".
	inTag      = onUse(`(<\w*(?i:password|secret|token)>)[^<\n]+(</)`)
	namedValue = onUse("(?i:name|key|id)[\"']?[ \t]*[:=][ \t]*[\"']?([A-Za-z0-9_.-]+)[\"']?[ \t]*,?\\s{0,40}[\"']?value[\"']?[ \t]*[:=][ \t]*")
)

// inProgram is whether value, given to a program, is a password: not a variable,
// another flag or a port.
func inProgram(value string, quoted bool) bool {
	return !isVariable(value) && value[0] != '-' && value[0] != ':' && (quoted || value[0] != '<')
}

// redactCurl takes out what's after the name in curl -u sam:x, for each such
// flag of the command.
func redactCurl(text string) (cuts []span) {
	from, curl, in := 0, -1, &quotes{text: text}
	for _, m := range curlPart().FindAllStringSubmatchIndex(text, -1) {
		in.to(m[0])
		switch part := text[m[0]:m[1]]; {
		case part == "curl":
			curl = m[0]
			continue
		case part == "\\\n":
			continue
		case m[2] < 0: // the command ends, unless it's in an argument: -d 'a;b'
			if mark, since := in.nearest(); mark == "" || since < curl {
				curl = -1
			}
			continue
		case curl < 0, m[1] < from, m[1] >= len(text):
			continue
		}
		in.to(m[1])
		password := func(start, end int) string { _, after, _ := strings.Cut(text[start:end], ":"); return after }
		start, end, ok := firstLook(text, m[1], func(text string) (int, int) { return value(text, m[1], in, toSpace) }, func(start, end int) bool {
			p := password(start, end)
			return p != "" && !isVariable(p) && !already(text, end-len(p))
		})
		if ok {
			p := password(start, end)
			cuts = append(cuts, span{end - len(p), end, gone(p)})
			from = end
		}
	}
	return cuts
}

// redactNamed takes out the value beside a name that's a secret's.
func redactNamed(text string) (cuts []span) {
	from, in := 0, &quotes{text: text}
	for _, m := range namedValue().FindAllStringSubmatchIndex(text, -1) {
		if m[1] < from || m[1] >= len(text) || emptyAt(text, m[1]) || !hasSecret(text[m[2]:m[3]], "", false) {
			continue
		}
		in.to(m[1])
		start, end, ok := firstLook(text, m[1], func(text string) (int, int) { return value(text, m[1], in, toSpace) }, func(start, end int) bool {
			return !already(text, start) && !isPlaceholder(text[start:end]) && hasSecret(text[m[2]:m[3]], text[start:end], false)
		})
		if !ok {
			continue
		}
		cuts = append(cuts, span{start, end, gone(text[start:end])})
		from = end
	}
	return cuts
}

// beforeKey is what can be before a key: nothing, a line break or the like as
// JSON writes it, or anything but a letter or digit, as one in the middle of a
// longer word isn't a key. It's in the pattern, as checking it afterwards would
// mean looking again from the next character: slow on a long run of them.
const beforeKey = `(^|\\[nrtbf]|\\u[0-9a-fA-F]{4}|[^A-Za-z0-9])`

// keyStarts are keys known by how they start.
var keyStarts = []seek{
	{starting("ghp_", "gho_", "ghu_", "ghs_", "ghr_"), onUse(beforeKey + `gh[pousr]_[A-Za-z0-9]+`)},
	{starting("github_pat_"), onUse(beforeKey + `github_pat_[A-Za-z0-9_]+`)},
	{starting("xox", "xapp-"), onUse(beforeKey + `(?:xox[a-z]-|xapp-[0-9])[A-Za-z0-9-]+`)},                                                                                      // Slack
	{starting("sk-ant-", "sk-proj-", "sk-svcacct-"), onUse(beforeKey + `sk-(?:ant|proj|svcacct)-[A-Za-z0-9_-]{12,}`)},                                                           // Anthropic, OpenAI
	{starting("sk-", "sk_live_", "sk_test_", "rk_live_", "rk_test_"), onUse(beforeKey + `(?:sk-|sk-(?:admin|or(?:-v1)?)-|[sr]k_(?:live|test)_)[A-Za-z0-9]{16,}[A-Za-z0-9_-]*`)}, // and OpenRouter, Stripe
	{starting("glpat-", "gldt-", "glrt-", "glptt-", "glcbt-", "glsoat-", "whsec_"), onUse(beforeKey + `(?:gl(?:pat|dt|rt|ptt|cbt|soat)-|whsec_)[A-Za-z0-9_-]{8,}`)},
	{starting("AIza", "GOCSPX-"), onUse(beforeKey + `(?:AIza|GOCSPX-)[A-Za-z0-9_-]{8,}`)}, // Google
	{starting("ya29."), onUse(beforeKey + `ya29\.[A-Za-z0-9._-]{8,}`)},
	{starting("SG."), onUse(beforeKey + `SG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}`)}, // SendGrid
	// The start of these can be a name's too: npm_config_cache, pypi-publish.
	{starting("npm_", "hf_", "PMAK-", "shpat_", "shpss_", "shpca_", "dop_v1_", "AGE-SECRET-KEY-1", "gsk_", "xai-", "lin_api_", "pypi-", "tskey-", "pplx-", "r8_"), onUse(beforeKey + `(?:npm_|hf_|PMAK-|shp(?:at|ss|ca)_|dop_v1_|AGE-SECRET-KEY-1|gsk_|xai-|lin_api_|pypi-|tskey-[a-z]+-|pplx-|r8_)[A-Za-z0-9]{20,}[A-Za-z0-9_-]*`)},
	{starting("ATATT3", "hvs.", "figd_", "dckr_pat_", "nvapi-"), onUse(beforeKey + `(?:ATATT3|hvs\.|figd_|dckr_pat_|nvapi-)[A-Za-z0-9_-]{20,}`)},
	{hasBotToken, onUse(beforeKey + `[0-9]{8,10}:[A-Za-z0-9_-]{30,}`)}, // a Telegram bot's
}

// skKey is any other key that starts as Stripe's and OpenAI's do. It has a number
// in it, or it's more likely a name: sk-loading-spinner.
var skKey = onUse(`(^|\\[nrtbf]|\\u[0-9a-fA-F]{4}|[^A-Za-z0-9_-])([srp]k[_-][A-Za-z0-9_-]{8,})`)

// redactKeys redacts the keys in text that are known by how they start.
func redactKeys(text string) string {
	w := workingOn(text)
	w.takeStarts()
	return w.text
}

func (w *working) takeStarts() {
	for _, key := range keyStarts {
		w.pass(key.may(w), func(text string) []span { return matches(key.re(), text, afterFirst) })
	}
	w.pass(starts(w.text, "sk-", "sk_", "rk-", "rk_", "pk-", "pk_"), func(text string) []span {
		return matches(skKey(), text, func(m []int) (from, to int, ok bool) {
			key := text[m[4]:m[5]]
			start := len(key) < 16 && strings.HasSuffix(key, "-") // only how one starts: sk-ant-api03-
			return m[4], m[5], !start && strings.ContainsAny(key, "0123456789")
		})
	})
}

// takeKeys takes out what's a key by itself, whatever is said of it.
func (w *working) takeKeys() {
	w.pass(hasAny(w.text, "AKIA", "ASIA"), func(text string) []span {
		return matches(alnumRun(), text, func(m []int) (from, to int, ok bool) {
			return m[0], m[1], m[1]-m[0] == 20 && awsKeyID().MatchString(text[m[0]:m[1]])
		})
	})
	// A JWT is whole here, and a long random string before its start is looked
	// at, as each has characters in it the next would stop at.
	w.pass(strings.Contains(w.text, "eyJ"), func(text string) []span { return matches(jwt(), text, afterFirst) })
	w.pass(hasLongRun(w.text), func(text string) []span {
		return matches(keyRun(), text, func(m []int) (from, to int, ok bool) {
			return m[0], m[1], looksRandom(text[m[0]:m[1]])
		})
	})
	w.takeStarts()
}

func longBearer(m []int) (from, to int, ok bool) { return m[4], m[5], m[5]-m[4] >= 8 }

// Redact replaces anything that looks like a secret with [redacted]: private keys,
// authorisation headers and bearer tokens, password, secret, token and API key
// values, passwords given in a sentence or a table, logins in links, keys known by
// how they start, and long random strings. Links are set aside before the rest and
// put back after, whole but for what redactURL takes out. It goes by patterns, so
// it can miss one: nothing should count on it to make a text safe to publish.
//
// Two checks look for them in the same text, and what either finds goes: the one
// InOut had first (first.go), so that nothing it hid is ever shown, and this one,
// which knows more ways to write one and where it ends. Both go over the text as it's
// seen as well, without the characters that don't show.
func Redact(text string) string { return unseen.Through(text, redacted, redactAsIs) }

func redactAsIs(text string) string {
	text, urls := setLinksAside(text)
	first, now := firstRedact(text), redact(text)
	if first.was == nil && now.was == nil {
		return putLinksBack(text, urls)
	}
	hide := now.taken(len(text))
	hideBoth(text, first.taken(len(text)), hide)
	return putLinksBack(without(text, hide), urls)
}

func setLinksAside(text string) (string, []string) {
	var urls []string
	aside := func(what string) string {
		urls = append(urls, what)
		return "\x01" + strconv.Itoa(len(urls)) + "\x02"
	}
	// What looks like a link's place already goes aside too, or a link would be put there.
	text = linkHeld().ReplaceAllStringFunc(text, aside)
	text = link().ReplaceAllStringFunc(text, func(url string) string { return aside(redactURL(putLinksBack(url, urls))) })
	return text, urls
}

func putLinksBack(text string, urls []string) string {
	if len(urls) == 0 {
		return text
	}
	return linkHeld().ReplaceAllStringFunc(text, func(held string) string {
		n, _ := strconv.Atoi(held[1 : len(held)-1])
		if n < 1 || n > len(urls) {
			return held
		}
		return urls[n-1]
	})
}

func (w *working) takePrivateKeys() {
	may := strings.Contains(w.text, "PRIVATE KEY")
	w.pass(may, func(text string) []span { return matches(privateKey(), text, whole) })
	// One cut off before its end.
	w.pass(may, func(text string) []span { return matches(privateKeyCut(), text, whole) })
}

// redact is what the newer check leaves of text, whose links are set aside.
func redact(text string) *working {
	w, blocks := workingOn(text), secretBlocks(text)
	w.takePrivateKeys()
	always := func(string, bool) bool { return true }
	w.pass(strings.Contains(w.text, "uthorization"), func(text string) []span { return redactAt(text, authorization(), toLine, always) })
	w.pass(strings.Contains(w.text, "ookie"), func(text string) []span { return redactAt(text, cookie(), toEnd, always) })
	w.pass(strings.Contains(w.text, "earer"), func(text string) []span { return matches(bearer(), text, longBearer) })
	w.pass(strings.Contains(w.text, "://"), func(text string) []span {
		return matches(login(), text, func(m []int) (from, to int, ok bool) {
			return m[4], m[5], !isVariable(text[m[4]:m[5]])
		})
	})
	for _, password := range inPrograms {
		w.pass(password.may(w), func(text string) []span { return redactAt(text, password.re(), toSpace, inProgram) })
	}
	w.pass(hasAny(w.text, " -p", "\t-p"), func(text string) []span {
		return redactAt(text, signsIn(), toSpace, func(value string, quoted bool) bool {
			return inProgram(value, quoted) && !portValue().MatchString(value)
		})
	})
	// The same in small letters is also how people write.
	w.pass(hasAny(w.small(), "identified by", "password"), func(text string) []span {
		return redactAt(text, sqlSmall(), toSpace, func(value string, quoted bool) bool { return quoted || loosely(value) })
	})
	w.pass(strings.Contains(w.text, "curl"), redactCurl)
	w.pass(strings.Contains(w.small(), "value") && hasAny(w.small(), "pass", "pwd", "secret", "token", "key", "_pat"), redactNamed)
	w.pass(mayTag(w), func(text string) []span {
		return matches(inTag(), text, func(m []int) (from, to int, ok bool) { return m[3], m[4], true })
	})
	w.pass(hasHex(w.text), func(text string) []span { return matches(hexKey(), text, afterFirst) })
	w.pass(saysSecret(w.small()), redactBelow)
	w.pass(givesName(w.small()), redactValues)
	w.pass(w.mayFlag(), redactFlags)
	w.takeSaid()
	w.pass(strings.Contains(w.text, "|") && hasAny(w.small(), "pass", "pw", "pin", "login", "credential", "secret", "token", "key"), redactTables)
	w.takeKeys()
	w.takeOf(blocks)
	return w
}
