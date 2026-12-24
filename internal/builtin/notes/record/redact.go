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
	likelyName = onUse(`(?i:passphrase|passcode|(?:access|private|signing|encryption)[ _-]?key|_pass|_pwd)$|^pwd$|PGPASS$|^(?:db|user|admin)Pass$|[A-Z0-9]_KEY$`)
	plainName  = onUse(`(?:SORT|CACHE|PRIMARY|FOREIGN|PARTITION|PUBLIC)_KEY$|(?i:first|second|two|single|render)_pass$`)
)

// hasSecret says whether value, given to name, is a secret.
func hasSecret(name, value string) bool {
	return secretName(name) || likelyName().MatchString(name) && !plainName().MatchString(name) &&
		(value == "" || strings.IndexByte("$~/.", value[0]) < 0) && !strings.HasPrefix(value, "--")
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
	// too, as in a tool's JSON input), `**Name:** value` and `name (which): value`,
	// up to where the value starts.
	nameAndSeparator = onUse("((?i:api|access|private|secret|signing|encryption) (?i:key)|[A-Za-z0-9_-]+)[\\\\\"'*`]*(?: \\([A-Za-z0-9 ]{1,20}\\))?[\t\n\v\f\r ]*(?::\\*\\*|[:=]=?)[\t\n\v\f\r ]*([\\\\\"']*)")
	// A quoted value can hold spaces, so it runs to the closing quote.
	quotedValue   = onUse(`^[^\\"'\n]+`)
	unquotedValue = onUse(`^[^\t\n\v\f\r \\"'&;,]+`)
	// So can a password written out after a colon, up to the end of the sentence.
	passwordName = onUse(`(?i)pass(?:word|wd|phrase|code)|^pwd$`)
	restOfLine   = onUse(`^(?:[^\n\\"'&;,.:=]|\.[^\s\\"'&;,:=])+`)
	givesNext    = onUse(`^[\\"']*[ \t]*[:=]`)
	leadsOn      = onUse(`\b(?:is|was|to|now) *$`)
	flagName     = onUse(`--([A-Za-z0-9_-]+)[\t\n\v\f\r ]+`)
	flagValue    = onUse(`^(?:"[^"\n]*"|'[^'\n]*'|[^\t\n\v\f\r -])[^\t\n\v\f\r ]*`)
	// A flag that only sounds like one: --ask-pass, --no-db-pass.
	plainFlag = onUse(`^(?:no|ask)-|-ask-`)
)

// redactValues redacts the values of secret names, and of `--name value` for a
// secret name. Only the name and separator are stepped over, so a name inside an
// unrelated value (a URL's ?token=) is still seen.
func redactValues(text string) string {
	var out strings.Builder
	from := 0
	for {
		m := nameAndSeparator().FindStringSubmatchIndex(text[from:])
		if m == nil {
			break
		}
		name, separator := text[from+m[2]:from+m[3]], text[from+m[3]:from+m[4]]
		quote := text[from+m[4] : from+m[5]]
		end := from + m[1]
		out.WriteString(text[from:end])
		from = end
		// The name first: a value can run to the end of the text, so measuring one
		// after every name in "key=key=key=..." reads the rest again each time.
		if !hasSecret(name, text[from:]) || (quote == `""` || quote == "''") && (from == len(text) || strings.IndexByte(" \t\r\n,;)}]&|", text[from]) >= 0) {
			continue // or it's given nothing: password = ""
		}
		if strings.Contains(separator, "(optional") || strings.Contains(separator, "(required") {
			continue // what kind it is: token (optional): string
		}
		value := unquotedValue
		if quote != "" {
			value = quotedValue
		} else if strings.Contains(separator, ":") && !strings.ContainsAny(separator, "\n=") && passwordName().MatchString(name) {
			// Not when it runs into what another is: password: abc token: "def",
			// or when it's been taken out already.
			rest := restOfLine().FindString(text[from:])
			another := givesNext().MatchString(text[from+len(rest):]) || leadsOn().MatchString(rest) || strings.Contains(rest, " --")
			if !another && !strings.HasPrefix(rest, redacted) && len(rest) > len(unquotedValue().FindString(text[from:])) {
				value = restOfLine
			}
		}
		if v := value().FindStringIndex(text[from:]); v != nil {
			out.WriteString(redacted)
			from += v[1]
		}
	}
	out.WriteString(text[from:])
	return redactFlags(out.String())
}

// redactFlags redacts what follows `--name ` for a secret name. As above, only
// the name is stepped over: --command "run --token abc".
func redactFlags(text string) string {
	var out strings.Builder
	from := 0
	for _, m := range flagName().FindAllStringSubmatchIndex(text, -1) {
		name, end := text[m[2]:m[3]], m[1]
		if m[0] < from {
			continue
		}
		bare := strings.TrimLeft(text[end:min(end+2, len(text))], `"'`)
		if !secretName(name) && (plainFlag().MatchString(name) || !hasSecret(strings.ReplaceAll(name, "-", "_"), bare)) {
			continue
		}
		if v := flagValue().FindStringIndex(text[end:]); v != nil {
			out.WriteString(text[from:end])
			out.WriteString(redacted)
			from = end + v[1]
		}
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
		return m[1] + redacted + "@", secret != "" && secret[0] != '$'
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
	authorization = onUse(`([Aa]uthorization[\\"']*[\t\n\v\f\r ]*[:=][\t\n\v\f\r ]*[\\"']*)[^\n"'\\]+`)
	cookie        = onUse(`(\b(?:[Ss]et-)?[Cc]ookie: ?)[^\n"'= ]+=[^\n"']+`)
	bearer        = onUse(`([Bb]earer[\t\n\v\f\r ]+)([A-Za-z0-9\-._~+/]+=*)`)
	// \n in a tool's JSON input is no part of the word after it.
	alnumRun = onUse(`\\[nrtbf]|\\u[0-9a-fA-F]{4}|[A-Za-z0-9]+`)
	jwt      = onUse(`(^|\\[nrtbf]|\\u[0-9a-fA-F]{4}|[^A-Za-z0-9_-])eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
	awsKeyID = onUse(`^A[KS]IA[A-Z0-9]{16}$`)
	keyRun   = onUse(`[A-Za-z0-9+/=_-]+`)
	// postgres://sam:secret@db. A web link's is redactURL's.
	login = onUse(`(://[^/\s:@"'<>]*:)[^/\s"'<>$][^/\s"'<>]*@`)
	// A hex string is a commit or a checksum unless it's called a key.
	hexKey = onUse("(?i)(\\b(?:key|token|secret|password|passphrase)[\\s:=`\"'*]+(?:is\\s+)?[`\"'*]*)[0-9a-f]{32,}\\b")
)

// inPrograms are passwords given to programs that have their own way to take
// one, and in XML and SQL. Each program has its own: in one pattern, Go would
// read the rest of the line for one program at every match of another.
var inPrograms = []func() *regexp.Regexp{
	onUse(`(\bcurl\b(?:[^\n|;&]|\\\n)*?\s(?:-u|--user|-U|--proxy-user)[ =]*["']?[^\s:"'@]+:)[^\s"'$][^\s"']*`),
	onUse(`(\bsshpass[ \t]+-p[ \t]*["']?)[^\s"'$:-][^\s"']*`),
	onUse(`(\bmysql\w*\b[^\n|;&]*?[ \t]-p["']?)[^\s"'$:-][^\s"']*`),
	onUse(`(\bredis-cli\b[^\n|;&]*?[ \t]-a[ \t]+["']?)[^\s"'$:-][^\s"']*`),
	onUse(`(\bdocker[ \t]+login\b[^\n|;&]*?[ \t]-p[ \t]+["']?)[^\s"'$:-][^\s"']*`),
	onUse(`(<\w*(?i:password|secret|token)>)[^<\n]+(</)`),
	onUse(`((?i:\bidentified by) ["'])[^"'\n]+`),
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
	text = authorization().ReplaceAllString(text, "${1}"+redacted)
	text = cookie().ReplaceAllString(text, "${1}"+redacted)
	text = replaceSubmatch(bearer(), text, func(m []string) (string, bool) {
		if len(m[2]) >= 8 {
			return m[1] + redacted, true
		}
		return "", false
	})
	text = login().ReplaceAllString(text, "${1}"+redacted+"@")
	for _, password := range inPrograms {
		text = password().ReplaceAllString(text, "${1}"+redacted+"${2}")
	}
	text = hexKey().ReplaceAllString(text, "${1}"+redacted)
	text = redactSaid(redactValues(text))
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
