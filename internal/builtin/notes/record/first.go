package record

import (
	"regexp"
	"strings"
)

// This file is the check InOut had first. Redact takes out all it does as well
// as what the newer one finds, so that nothing it hid is ever shown: it stops at
// & and quotes, but it also takes things nobody thought to ask of the newer one.
// Don't improve it. TestRedactShowsNothingTheFirstHid is about it. A pass is only
// left out where it could find nothing (skip.go).

// firstLikelyName is a name that mostly has a secret, but not when its value is a
// variable or a path: DB_PASS="$X". PASS and PWD on their own are a test's
// result and the folder a shell is in, first-pass is a heading, and only in
// capitals is _KEY more a secret than a column. firstPlainName is those that aren't.
var (
	firstLikelyName = onUse(`(?i:passphrase|passcode|(?:access|private|signing|encryption)[ _-]?key|_pass|_pwd)$|^pwd$|PGPASS$|^(?:db|user|admin)Pass$|[A-Z0-9]_KEY$`)
	firstPlainName  = onUse(`(?:SORT|CACHE|PRIMARY|FOREIGN|PARTITION|PUBLIC)_KEY$|(?i:first|second|two|single|render)_pass$`)
)

// firstHasSecret says whether value, given to name, is a secret.
func firstHasSecret(name, value string) bool {
	return secretName(name) || firstLikelyName().MatchString(name) && !firstPlainName().MatchString(name) &&
		(value == "" || strings.IndexByte("$~/.", value[0]) < 0) && !strings.HasPrefix(value, "--")
}

var (
	// `name=value`, `name: value`, `name := value`, `"name":"value"` (escaped quotes
	// too, as in a tool's JSON input), `**Name:** value` and `name (which): value`,
	// up to where the value starts.
	firstNameAndSeparator = onUse("((?i:api|access|private|secret|signing|encryption) (?i:key)|[A-Za-z0-9_-]+)[\\\\\"'*`]*(?: \\([A-Za-z0-9 ]{1,20}\\))?[\t\n\v\f\r ]*(?::\\*\\*|[:=]=?)[\t\n\v\f\r ]*([\\\\\"']*)")
	// A quoted value can hold spaces, so it runs to the closing quote.
	firstQuotedValue   = onUse(`^[^\\"'\n]+`)
	firstUnquotedValue = onUse(`^[^\t\n\v\f\r \\"'&;,]+`)
	// So can a password written out after a colon, up to the end of the sentence.
	firstPasswordName = onUse(`(?i)pass(?:word|wd|phrase|code)|^pwd$`)
	firstRestOfLine   = onUse(`^(?:[^\n\\"'&;,.:=]|\.[^\s\\"'&;,:=])+`)
	firstGivesNext    = onUse(`^[\\"']*[ \t]*[:=]`)
	firstLeadsOn      = onUse(`\b(?:is|was|to|now) *$`)
	firstFlagName     = onUse(`--([A-Za-z0-9_-]+)[\t\n\v\f\r ]+`)
	firstFlagValue    = onUse(`^(?:"[^"\n]*"|'[^'\n]*'|[^\t\n\v\f\r -])[^\t\n\v\f\r ]*`)
	// A flag that only sounds like one: --ask-pass, --no-db-pass.
	firstPlainFlag = onUse(`^(?:no|ask)-|-ask-`)
)

// firstRedactValues redacts the values of secret names, and of `--name value` for a
// secret name. Only the name and separator are stepped over, so a name inside an
// unrelated value (a URL's ?token=) is still seen.
func firstRedactValues(text string) (cuts []span) {
	from := 0
	for {
		m := firstNameAndSeparator().FindStringSubmatchIndex(text[from:])
		if m == nil {
			break
		}
		name, separator := text[from+m[2]:from+m[3]], text[from+m[3]:from+m[4]]
		quote := text[from+m[4] : from+m[5]]
		end := from + m[1]
		from = end
		// The name first: a value can run to the end of the text, so measuring one
		// after every name in "key=key=key=..." reads the rest again each time.
		if !firstHasSecret(name, text[from:]) || (quote == `""` || quote == "''") && (from == len(text) || strings.IndexByte(" \t\r\n,;)}]&|", text[from]) >= 0) {
			continue // or it's given nothing: password = ""
		}
		if strings.Contains(separator, "(optional") || strings.Contains(separator, "(required") {
			continue // what kind it is: token (optional): string
		}
		value := firstUnquotedValue
		if quote != "" {
			value = firstQuotedValue
		} else if strings.Contains(separator, ":") && !strings.ContainsAny(separator, "\n=") && firstPasswordName().MatchString(name) {
			// Not when it runs into what another is: password: abc token: "def",
			// or when it's been taken out already.
			rest := firstRestOfLine().FindString(text[from:])
			another := firstGivesNext().MatchString(text[from+len(rest):]) || firstLeadsOn().MatchString(rest) || strings.Contains(rest, " --")
			if !another && !strings.HasPrefix(rest, redacted) && len(rest) > len(firstUnquotedValue().FindString(text[from:])) {
				value = firstRestOfLine
			}
		}
		if v := value().FindStringIndex(text[from:]); v != nil {
			cuts = append(cuts, span{from, from + v[1], redacted})
			from += v[1]
		}
	}
	return cuts
}

// firstRedactFlags redacts what follows `--name ` for a secret name. As above, only
// the name is stepped over: --command "run --token abc".
func firstRedactFlags(text string) (cuts []span) {
	from := 0
	for _, m := range firstFlagName().FindAllStringSubmatchIndex(text, -1) {
		name, end := text[m[2]:m[3]], m[1]
		if m[0] < from {
			continue
		}
		bare := strings.TrimLeft(text[end:min(end+2, len(text))], `"'`)
		if !secretName(name) && (firstPlainFlag().MatchString(name) || !firstHasSecret(strings.ReplaceAll(name, "-", "_"), bare)) {
			continue
		}
		if v := firstFlagValue().FindStringIndex(text[end:]); v != nil {
			from = end + v[1]
			cuts = append(cuts, span{end, from, redacted})
		}
	}
	return cuts
}

var (
	firstAuthorization = onUse(`([Aa]uthorization[\\"']*[\t\n\v\f\r ]*[:=][\t\n\v\f\r ]*[\\"']*)[^\n"'\\]+`)
	firstCookie        = onUse(`(\b(?:[Ss]et-)?[Cc]ookie: ?)[^\n"'= ]+=[^\n"']+`)
	firstLogin         = onUse(`(://[^/\s:@"'<>]*:)[^/\s"'<>$][^/\s"'<>]*@`)
	firstHexKey        = onUse("(?i)(\\b(?:key|token|secret|password|passphrase)[\\s:=`\"'*]+(?:is\\s+)?[`\"'*]*)[0-9a-f]{32,}\\b")
)

// firstInPrograms are passwords given to programs that have their own way to take
// one, and in XML and SQL. Each program has its own: in one pattern, Go would
// read the rest of the line for one program at every match of another.
var firstInPrograms = []seek{
	{having("curl"), onUse(`(\bcurl\b(?:[^\n|;&]|\\\n)*?\s(?:-u|--user|-U|--proxy-user)[ =]*["']?[^\s:"'@]+:)[^\s"'$][^\s"']*`)},
	{having("sshpass"), onUse(`(\bsshpass[ \t]+-p[ \t]*["']?)[^\s"'$:-][^\s"']*`)},
	{having("mysql"), onUse(`(\bmysql\w*\b[^\n|;&]*?[ \t]-p["']?)[^\s"'$:-][^\s"']*`)},
	{having("redis-cli"), onUse(`(\bredis-cli\b[^\n|;&]*?[ \t]-a[ \t]+["']?)[^\s"'$:-][^\s"']*`)},
	{having("docker"), onUse(`(\bdocker[ \t]+login\b[^\n|;&]*?[ \t]-p[ \t]+["']?)[^\s"'$:-][^\s"']*`)},
	{mayTag, onUse(`(<\w*(?i:password|secret|token)>)[^<\n]+(</)`)},
	{havingSmall("identified by"), onUse(`((?i:\bidentified by) ["'])[^"'\n]+`)},
}

var (
	firstSaidIs  = onUse("(?:\\b|_)" + secretWords + "[*`\"'_]*(?: (?:for|to|of|on|in) [^\\n.,:;|]{1,40}?)? (?:is|was)(?: now)?(?: set to)?:? +([*`\"']*)([^\\s*`\"']+)")
	firstNamesIt = onUse(secretWords + "[ \\t*`:]*$")
)

// firstRedactSaid redacts the secrets text gives in a sentence or a table.
func firstRedactSaid(text string) (cuts []span) {
	from := 0
	for _, m := range firstSaidIs().FindAllStringSubmatchIndex(text, -1) {
		start := m[4]
		if start < from {
			continue
		}
		word := strings.TrimRight(text[start:m[5]], ".,;:!?)")
		gives := false
		if quote := text[m[2]:m[3]]; quote != "" { // all of it, to the closing one
			if n := strings.IndexAny(text[start:], "\n"+quote); n >= 0 {
				word = text[start : start+n]
			}
			gives = anyGives(word, true)
		} else {
			after := text[start+len(word):]
			gives = word != "" && givesIt(word, after == "" || strings.IndexByte(".,;:!?)\r\n", after[0]) >= 0)
		}
		if !gives || word[0] == '\x01' { // a link set aside is no password
			continue
		}
		from = start + len(word)
		cuts = append(cuts, span{start, from, redacted})
	}
	return cuts
}

// firstRedactTables redacts the secrets in tables: the cell after one that names a
// secret, and those under a heading that does.
func firstRedactTables(text string) (cuts []span) {
	if !strings.Contains(text, "|") {
		return nil
	}
	lines, next := strings.SplitAfter(text, "\n"), 0
	var under map[int]bool // the columns with such a heading, in the table it's in
	for n, line := range lines {
		at := next // where the line starts, and then each cell
		next += len(line)
		if !strings.HasPrefix(strings.TrimLeft(line, " \t>"), "|") {
			under = nil
			continue
		}
		cells := strings.Split(line, "|")
		if n+1 < len(lines) && underHeadings().MatchString(lines[n+1]) {
			under = map[int]bool{}
			for i, c := range cells {
				under[i] = firstNamesIt().MatchString(c)
			}
			continue
		}
		named := false // the cell before names one
		for i, c := range cells {
			given := strings.Trim(c, " \t\r\n*`")
			if (named || under[i]) && anyGives(given, false) {
				start := at + strings.Index(c, given)
				cuts = append(cuts, span{start, start + len(given), redacted})
			}
			named = firstNamesIt().MatchString(c)
			at += len(c) + 1
		}
	}
	return cuts
}

// firstRedact is what the first check leaves of text, whose links and long keys
// are set aside.
func firstRedact(text string) *working {
	w := workingOn(text)
	w.takePrivateKeys()
	w.pass(strings.Contains(w.text, "uthorization"), func(text string) []span { return matches(firstAuthorization(), text, afterFirst) })
	w.pass(strings.Contains(w.text, "ookie:"), func(text string) []span { return matches(firstCookie(), text, afterFirst) })
	w.pass(strings.Contains(w.text, "earer"), func(text string) []span { return matches(bearer(), text, longBearer) })
	w.pass(strings.Contains(w.text, "://"), func(text string) []span {
		return matches(firstLogin(), text, func(m []int) (from, to int, ok bool) { return m[3], m[1] - 1, true })
	})
	for _, password := range firstInPrograms {
		w.pass(password.may(w), func(text string) []span {
			return matches(password.re(), text, func(m []int) (from, to int, ok bool) {
				if len(m) > 4 {
					return m[3], m[4], true // up to what closes it
				}
				return m[3], m[1], true
			})
		})
	}
	w.pass(hasHex(w.text), func(text string) []span { return matches(firstHexKey(), text, afterFirst) })
	w.pass(givesName(w.small()), firstRedactValues)
	w.pass(w.mayFlag(), firstRedactFlags)
	w.pass(hasAny(w.text, " is", " was") && saysSecret(w.small()), firstRedactSaid)
	w.pass(strings.Contains(w.text, "|") && saysSecret(w.small()), firstRedactTables)
	w.takeKeys()
	return w
}
