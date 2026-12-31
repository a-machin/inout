package record

import (
	"math"
	"regexp"
	"strconv"
	"strings"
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
	weakName = onUse(`(?i)^(?:pass|pw|login|log[_-]in|auth)$|(?:^|[_-])creds?$|credential|api[ _-]?key|tokens?|private[_-]?key|[_-]pat$`)
	// These are said of much else: login: fixed in build42.
	loginName = onUse(`(?i)^(?:log[_-]?in|auth)$`)
	// These only count when they're given one: --auth x, key=x.
	givenName = onUse(`(?i)^(?:auth|key|pat)$`)
	pinName   = onUse(`^(?i:pin|pin[ _-]?code|otp|2fa)$`)
	numberIn  = onUse(`^-?[0-9.]+(?:[;)}\]]|,?\s*$|,\S)`)
	pinValue  = onUse(`^[0-9]{4,8}\b`)
)

func weakGives(name, value string, given bool) bool {
	value = strings.TrimLeft(value, "[{ \t\r\n")
	switch {
	case given && givenName().MatchString(name):
		return loosely(value)
	case pinName().MatchString(name):
		return pinValue().MatchString(value) || strongly(value)
	case !weakName().MatchString(name), numberIn().MatchString(value):
		return false
	case loginName().MatchString(name):
		return strongly(value) || len(strings.Fields(value)) == 1 && loosely(value)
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
	flagName    = onUse(`--([A-Za-z0-9_-]+)(?:\\*["'],?)?[\t\n\v\f\r ]+`)
	// A flag that only sounds like one: --ask-pass, --no-db-pass.
	plainFlag = onUse(`^(?:no|ask)-|-ask-`)
	// What's after an empty value: password = "", nil.
	givenNothing = onUse(`^(?:&&|\|\||[;|&])(?:[ \t]|$)`)
	keyEnds      = onUse(`^\\*"[ \t]*:[ \t]*\\*"`)
	afterEmpty   = " \t\r\n,;)}]&|>"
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
func redactValues(text string) string {
	var out strings.Builder
	from, in := 0, &quotes{text: text}
	for {
		m := nameAndSeparator().FindStringSubmatchIndex(text[from:])
		if m == nil {
			break
		}
		at := from + m[2]
		name, separator, end := text[at:from+m[3]], text[from+m[3]:from+m[1]], from+m[1]
		name = strings.TrimLeft(name, "-") // --key=x
		out.WriteString(text[from:end])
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
			return weakGives(name, it, given || start > from && !strings.EqualFold(name, "key"))
		})
		if ok {
			out.WriteString(text[from:start])
			out.WriteString(gone(text[start:stop]))
			from = stop
			// A key in JSON with the name in the middle of it: "password: abc token": "x".
			if next := keyEnds().FindString(text[from:]); next != "" && in.mark == `"` {
				if start, stop := value(text, from+len(next), &quotes{text: text}, toSpace); start < stop {
					out.WriteString(text[from:start])
					out.WriteString(gone(text[start:stop]))
					from = stop
				}
			}
		}
	}
	out.WriteString(text[from:])
	return redactFlags(out.String())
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
	if start, end, ok := held(text, at); ok {
		return start, end
	}
	if strings.Contains(separator, ":") {
		if block := yamlBlock().FindString(text[at:min(at+200, len(text))]); block != "" {
			if start, end := indented(text, at+len(block)); start < end {
				return start, end
			}
		}
	}
	under := strings.Contains(separator, "\n")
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
	}
	if under && opens().FindString(text[at:min(at+8, len(text))]) != `"` {
		if start, end, ok := below(text, at); !ok || how == toSentence || strings.HasPrefix(text[at:], "```") {
			return start, end
		}
	}
	return value(text, at, in, how)
}

// wholeOfIt says whether the quotes a value is in opened right before its name:
// '--password=a b'. A text in JSON is more often a whole command, so there only a
// flag's is: {"command": "DB_PASS=x make"}.
func wholeOfIt(named, in *quotes) bool {
	mark, since := named.nearest()
	now, still := in.nearest()
	if mark == "" || mark == "`" || mark != now || since != still || strings.Trim(named.text[since:named.at], "-") != "" {
		return false
	}
	before := strings.TrimRight(named.text[:since-len(mark)], " \t")
	return since < named.at || !strings.HasSuffix(before, `":`)
}

// redactFlags redacts what follows `--name ` for a secret name, also as a list
// of arguments has them: "--password", "x". As above, only the name is stepped
// over: --command "run --token abc".
func redactFlags(text string) string {
	var out strings.Builder
	from, in := 0, &quotes{text: text}
	for _, m := range flagName().FindAllStringSubmatchIndex(text, -1) {
		name, at := text[m[2]:m[3]], m[1]
		if m[0] < from || at >= len(text) || anotherFlag().MatchString(text[at:min(at+60, len(text))]) {
			continue
		}
		if !secretName(name) && !strings.EqualFold(name, "pass") && !weakName().MatchString(name) && !givenName().MatchString(name) && (plainFlag().MatchString(name) || !hasSecret(strings.ReplaceAll(name, "-", "_"), "", false)) {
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
				(strings.EqualFold(name, "pass") || hasSecret(strings.ReplaceAll(name, "-", "_"), given, literal) || weakGives(name, given, true))
		})
		if !ok {
			continue
		}
		out.WriteString(text[from:start])
		out.WriteString(gone(text[start:end]))
		from = end
	}
	out.WriteString(text[from:])
	return out.String()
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
	cookie        = onUse(`\b(?:[Ss]et-)?[Cc]ookie: ?[^\n"'= ]+=`)
	bearer        = onUse(`([Bb]earer[\t\n\v\f\r ]+)([A-Za-z0-9\-._~+/]+=*)`)
	// \n in a tool's JSON input is no part of the word after it.
	alnumRun = onUse(`\\[nrtbf]|\\u[0-9a-fA-F]{4}|[A-Za-z0-9]+`)
	jwt      = onUse(`(^|\\[nrtbf]|\\u[0-9a-fA-F]{4}|[^A-Za-z0-9_-])eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
	awsKeyID = onUse(`^A[KS]IA[A-Z0-9]{16}$`)
	keyRun   = onUse(`[A-Za-z0-9+/=_-]+`)
	// postgres://sam:secret@db. A web link's is redactURL's.
	login = onUse(`(://[^/\s:@"'<>]*:)([^/\s"'<>][^/\s"'<>]*|[^/\s"'<>0-9][^\s"'<>]*)@`)
	// A hex string is a commit or a checksum unless it's called a key.
	hexKey = onUse("(?i)(\\b(?:key|token|secret|password|passphrase)[\\s:=`\"'*]+(?:is\\s+)?[`\"'*]*)[0-9a-f]{32,}\\b")
)

// inPrograms are passwords given to programs that have their own way to take
// one, and in XML and SQL, each up to where the password starts. Each program
// has its own: in one pattern, Go would read the rest of the line for one
// program at every match of another.
var inPrograms = []func() *regexp.Regexp{
	onUse(`\bsshpass[ \t]+-p[ \t]*`),
	onUse(`\bmysql\w*\b[^\n|;&]*?[ \t"]-p`),
	onUse(`\bredis-cli\b[^\n|;&]*?[ \t]-a[ \t]+`),
	onUse(`\b(?:IDENTIFIED BY|WITH (?:ENCRYPTED )?PASSWORD|SET PASSWORD =) `),
}

var (
	// Any that's told who signs in: docker login -u sam -p x. A port isn't one.
	signsIn   = onUse(`[ \t](?:-u|--user|--username|login)[ =][^\n|;&]*?[ \t]-p[ \t]+`)
	sqlSmall  = onUse(`(?i:\bidentified by|\bwith (?:encrypted )?password|\bset password =) `)
	portValue = onUse(`^[0-9]{1,5}(?::|$)`)
	curlLogin = onUse(`\bcurl\b(?:[^\n|;&]|\\\n)*?\s(?:-u|--user|-U|--proxy-user)[ =]*`)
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

// redactCurl takes out what's after the name in curl -u sam:x.
func redactCurl(text string) string {
	var out strings.Builder
	from, in := 0, &quotes{text: text}
	for _, m := range curlLogin().FindAllStringIndex(text, -1) {
		if m[1] < from || m[1] >= len(text) {
			continue
		}
		in.to(m[1])
		password := func(start, end int) string { _, after, _ := strings.Cut(text[start:end], ":"); return after }
		start, end, ok := firstLook(text, m[1], func(text string) (int, int) { return value(text, m[1], in, toSpace) }, func(start, end int) bool {
			p := password(start, end)
			return p != "" && !isVariable(p) && !already(text, end-len(p))
		})
		if !ok {
			continue
		}
		out.WriteString(text[from : end-len(password(start, end))])
		out.WriteString(redacted)
		from = end
	}
	out.WriteString(text[from:])
	return out.String()
}

// redactNamed takes out the value beside a name that's a secret's.
func redactNamed(text string) string {
	var out strings.Builder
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
		out.WriteString(text[from:start])
		out.WriteString(gone(text[start:end]))
		from = end
	}
	out.WriteString(text[from:])
	return out.String()
}

// beforeKey is what can be before a key: nothing, a line break or the like as
// JSON writes it, or anything but a letter or digit, as one in the middle of a
// longer word isn't a key. It's in the pattern, as checking it afterwards would
// mean looking again from the next character: slow on a long run of them.
const beforeKey = `(^|\\[nrtbf]|\\u[0-9a-fA-F]{4}|[^A-Za-z0-9])`

// keyStarts are keys known by how they start.
var keyStarts = []func() *regexp.Regexp{
	onUse(beforeKey + `gh[pousr]_[A-Za-z0-9]+`),
	onUse(beforeKey + `github_pat_[A-Za-z0-9_]+`),
	onUse(beforeKey + `(?:xox[a-z]-|xapp-[0-9])[A-Za-z0-9-]+`),                                               // Slack
	onUse(beforeKey + `sk-(?:ant|proj|svcacct)-[A-Za-z0-9_-]{12,}`),                                          // Anthropic, OpenAI
	onUse(beforeKey + `(?:sk-|sk-(?:admin|or(?:-v1)?)-|[sr]k_(?:live|test)_)[A-Za-z0-9]{16,}[A-Za-z0-9_-]*`), // and OpenRouter, Stripe
	onUse(beforeKey + `(?:gl(?:pat|dt|rt|ptt|cbt|soat)-|whsec_)[A-Za-z0-9_-]{8,}`),
	onUse(beforeKey + `(?:AIza|GOCSPX-)[A-Za-z0-9_-]{8,}`), // Google
	onUse(beforeKey + `ya29\.[A-Za-z0-9._-]{8,}`),
	onUse(beforeKey + `SG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}`), // SendGrid
	// The start of these can be a name's too: npm_config_cache, pypi-publish.
	onUse(beforeKey + `(?:npm_|hf_|PMAK-|shp(?:at|ss|ca)_|dop_v1_|AGE-SECRET-KEY-1|gsk_|xai-|lin_api_|pypi-|tskey-[a-z]+-|pplx-|r8_)[A-Za-z0-9]{20,}[A-Za-z0-9_-]*`),
	onUse(beforeKey + `(?:ATATT3|hvs\.|figd_|dckr_pat_|nvapi-)[A-Za-z0-9_-]{20,}`),
	onUse(beforeKey + `[0-9]{8,10}:[A-Za-z0-9_-]{30,}`), // a Telegram bot's
}

// skKey is any other key that starts as Stripe's and OpenAI's do. It has a number
// in it, or it's more likely a name: sk-loading-spinner.
var skKey = onUse(`(^|\\[nrtbf]|\\u[0-9a-fA-F]{4}|[^A-Za-z0-9_-])([srp]k[_-][A-Za-z0-9_-]{8,})`)

// redactKeys redacts the keys in text that are known by how they start.
func redactKeys(text string) string {
	for _, key := range keyStarts {
		text = key().ReplaceAllString(text, "${1}"+redacted)
	}
	return replaceSubmatch(skKey(), text, func(m []string) (string, bool) {
		start := len(m[2]) < 16 && strings.HasSuffix(m[2], "-") // only how one starts: sk-ant-api03-
		return m[1] + redacted, !start && strings.ContainsAny(m[2], "0123456789")
	})
}

// Redact replaces anything that looks like a secret with [redacted]: private keys,
// authorisation headers and bearer tokens, password, secret, token and API key
// values, passwords given in a sentence or a table, logins in links, keys known by
// how they start, and long random strings. Links are set aside before the rest and
// put back after, whole but for what redactURL takes out. It goes by patterns, so
// it can miss one: nothing should count on it to make a text safe to publish.
func Redact(text string) string {
	var urls []string
	text = link().ReplaceAllStringFunc(text, func(url string) string {
		urls = append(urls, redactURL(url))
		return "\x01" + strconv.Itoa(len(urls)) + "\x02"
	})
	text = privateKey().ReplaceAllLiteralString(text, redacted)
	// One cut off before its end.
	text = privateKeyCut().ReplaceAllLiteralString(text, redacted)
	always := func(string, bool) bool { return true }
	text = redactAt(text, authorization(), toLine, always)
	text = redactAt(text, cookie(), toLine, always)
	text = replaceSubmatch(bearer(), text, func(m []string) (string, bool) {
		if len(m[2]) >= 8 {
			return m[1] + redacted, true
		}
		return "", false
	})
	text = replaceSubmatch(login(), text, func(m []string) (string, bool) {
		return m[1] + redacted + "@", !isVariable(m[2])
	})
	for _, password := range inPrograms {
		text = redactAt(text, password(), toSpace, inProgram)
	}
	text = redactAt(text, signsIn(), toSpace, func(value string, quoted bool) bool {
		return inProgram(value, quoted) && !portValue().MatchString(value)
	})
	// The same in small letters is also how people write.
	text = redactAt(text, sqlSmall(), toSpace, func(value string, quoted bool) bool { return quoted || loosely(value) })
	text = redactNamed(redactCurl(text))
	text = inTag().ReplaceAllString(text, "${1}"+redacted+"${2}")
	text = hexKey().ReplaceAllString(text, "${1}"+redacted)
	text = redactSaid(redactValues(redactBelow(text)))
	text = alnumRun().ReplaceAllStringFunc(text, func(run string) string {
		if len(run) == 20 && awsKeyID().MatchString(run) {
			return redacted
		}
		return run
	})
	// A JWT is whole here, and a long random string before its start is looked
	// at, as each has characters in it the next would stop at.
	text = jwt().ReplaceAllString(text, "${1}"+redacted)
	text = keyRun().ReplaceAllStringFunc(text, func(run string) string {
		if looksRandom(run) {
			return redacted
		}
		return run
	})
	text = redactKeys(text)
	return linkHeld().ReplaceAllStringFunc(text, func(held string) string {
		n, _ := strconv.Atoi(held[1 : len(held)-1])
		if n < 1 || n > len(urls) {
			return held
		}
		return urls[n-1]
	})
}
