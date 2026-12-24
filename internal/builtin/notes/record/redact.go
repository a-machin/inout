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

var apiKeyName = onUse(`api[ _-]?keys?$`)

// likelyName is a name that mostly has a secret, but not when its value is a
// variable: DB_PASS="$X". PASS and PWD on their own are a test's result and the
// folder a shell is in, and only in capitals is _KEY more a secret than a column.
var likelyName = onUse(`(?i:passphrase|passcode|(?:access|private|signing|encryption)[ _-]?keys?|[_-](?:pass|pwd))$|^pwd$|PGPASS$|^[a-z][A-Za-z0-9]*Pass$|[A-Z0-9]_KEY$`)

// hasSecret says whether value, given to name, is a secret.
func hasSecret(name, value string) bool {
	return secretName(name) || likelyName().MatchString(name) && !strings.HasPrefix(value, "$")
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
	// too, as in a tool's JSON input) and `**Name:** value`, up to where the value starts.
	nameAndSeparator = onUse("((?i:api|access|private|secret|signing|encryption) (?i:keys?)|[A-Za-z0-9_-]+)[\\\\\"'*`]*[\t\n\v\f\r ]*(?::\\*\\*|[:=]=?)[\t\n\v\f\r ]*([\\\\\"']*)")
	// A quoted value can hold spaces, so it runs to the closing quote.
	quotedValue   = onUse(`^[^\\"'\n]+`)
	unquotedValue = onUse(`^[^\t\n\v\f\r \\"'&;,]+`)
	// So can a password written out after a colon, up to the end of the sentence.
	passwordName = onUse(`(?i)pass(?:word|wd|phrase|code)|^pwd$`)
	restOfLine   = onUse(`^(?:[^\n\\"'&;,.]|\.[^\s\\"'&;,])+`)
	flagAndValue = onUse(`(--([A-Za-z0-9_-]+)[\t\n\v\f\r ]+)((?:"[^"\n]*"|'[^'\n]*'|[^\t\n\v\f\r -])[^\t\n\v\f\r ]*)`)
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
		if !hasSecret(name, text[from:]) || quote == `""` || quote == "''" { // or it's given nothing
			continue
		}
		value := unquotedValue
		if quote != "" {
			value = quotedValue
		} else if strings.Contains(separator, ":") && !strings.ContainsAny(separator, "\n=") && passwordName().MatchString(name) {
			value = restOfLine
		}
		if v := value().FindStringIndex(text[from:]); v != nil {
			out.WriteString(redacted)
			from += v[1]
		}
	}
	out.WriteString(text[from:])
	return replaceSubmatch(flagAndValue(), out.String(), func(m []string) (string, bool) {
		if secretName(m[2]) || hasSecret(m[2], strings.Trim(m[3], `"'`)) && !plainFlag().MatchString(m[2]) {
			return m[1] + redacted, true
		}
		return "", false
	})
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
	// Who signs in, in a link: https://sam:secret@example.com, or a token alone.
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
		return m[1] + redacted + "@", secret != "" && secret[0] != '$'
	})
	url = openLink().ReplaceAllString(url, "${1}"+redacted)
	return replaceSubmatch(urlParam(), url, func(m []string) (string, bool) {
		lower := strings.ToLower(m[2])
		for _, word := range secretParams {
			if m[3] != "" && strings.Contains(lower, word) {
				return m[1] + m[2] + "=" + redacted, true
			}
		}
		return "", false
	})
}

var (
	link          = onUse("https?://[^\t\n\v\f\r \"'<>\\\\`]+")
	linkHeld      = onUse("\x01([0-9]+)\x02")
	privateKey    = onUse(`(?s)-----BEGIN[A-Z ]*PRIVATE KEY(?: BLOCK)?-----.*?-----END[A-Z ]*PRIVATE KEY(?: BLOCK)?-----`)
	privateKeyCut = onUse(`-----BEGIN[A-Z ]*PRIVATE KEY(?: BLOCK)?-----[A-Za-z0-9+/=:,\t\n\v\f\r \\-]*`)
	authorization = onUse(`([Aa]uthorization[\\"']*[\t\n\v\f\r ]*[:=][\t\n\v\f\r ]*[\\"']*)[^\n"'\\]+`)
	cookie        = onUse(`(\b(?:[Ss]et-)?[Cc]ookie: ?)[^\n"'= ]+=[^\n"']+`)
	bearer        = onUse(`([Bb]earer[\t\n\v\f\r ]+)([A-Za-z0-9\-._~+/]+=*)`)
	alnumRun      = onUse(`[A-Za-z0-9]+`)
	awsKeyID      = onUse(`^A[KS]IA[A-Z0-9]{16}$`)
	keyRun        = onUse(`[A-Za-z0-9+/=_-]+`)
	// postgres://sam:secret@db. A web link's is redactURL's.
	login = onUse(`(://[^/\s:@"'<>]*:)[^/\s"'<>$][^/\s"'<>]*@`)
	// Passwords given to programs that have their own way to take one.
	curlUser    = onUse(`(\bcurl\b(?:[^\n|;&]|\\\n)*?\s(?:-u|--user|-U|--proxy-user)[ =]*["']?[^\s:"'@]+:)[^\s"'$][^\s"']*`)
	passwordArg = onUse(`(\bsshpass[ \t]+-p[ \t]*["']?|\bmysql\w*\b[^\n|;&]*?[ \t]-p["']?|\bredis-cli\b[^\n|;&]*?[ \t]-a[ \t]+["']?)[^\s"'$:-][^\s"']*`)
	// A hex string is a commit or a checksum unless it's called a key.
	hexKey = onUse("(?i)(\\b(?:key|token|secret|password|passphrase)[\\s:=`\"'*]+(?:is\\s+)?[`\"'*]*)[0-9a-f]{32,}\\b")
)

// keyStarts are keys known by how they start. Each takes the character before it
// too, as one in the middle of a longer word isn't a key. Checking that
// afterwards would mean looking again from the next character, which is slow on
// a long run of them.
var keyStarts = []func() *regexp.Regexp{
	onUse(`(^|[^A-Za-z0-9])gh[pousr]_[A-Za-z0-9]+`),
	onUse(`(^|[^A-Za-z0-9])github_pat_[A-Za-z0-9_]+`),
	onUse(`(^|[^A-Za-z0-9])(?:xox[a-z]|xapp)-[A-Za-z0-9-]+`),
	onUse(`(^|[^A-Za-z0-9_-])eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`),
	onUse(`(^|[^A-Za-z0-9])(?:sk-(?:ant|proj|svcacct|admin|or)-|[sr]k_(?:live|test)_)[A-Za-z0-9_-]{6,}`), // Anthropic, OpenAI, OpenRouter, Stripe
	onUse(`(^|[^A-Za-z0-9])(?:gl(?:pat|dt|rt)-|whsec_)[A-Za-z0-9_-]{8,}`),
	onUse(`(^|[^A-Za-z0-9])(?:AIza|GOCSPX-|ya29\.)[A-Za-z0-9_-]{8,}`), // Google
	// npm sets npm_config_cache and the like, so these have no _ in them.
	onUse(`(^|[^A-Za-z0-9])(?:npm|hf)_[A-Za-z0-9]{20,}`),
	onUse(`(^|[^A-Za-z0-9])[0-9]{8,10}:[A-Za-z0-9_-]{30,}`), // a Telegram bot's
}

// skKey is any other key that starts as Stripe's and OpenAI's do. It has a number
// in it, or it's more likely a name: sk-loading-spinner.
var skKey = onUse(`((?:^|[^A-Za-z0-9_-])[srp]k[_-])([A-Za-z0-9_-]{8,})`)

// Redact replaces anything that looks like a secret with [redacted]: private keys,
// authorisation headers and bearer tokens, password, secret, token and API key
// values, passwords given in a sentence or a table, logins in links, keys known by
// how they start, and long random strings. Links are set aside before the rest and
// put back after, whole but for what redactURL takes out. It goes by patterns, so
// it can miss one: nothing should count on it to make a text safe to publish.
func Redact(text string) string {
	for _, key := range keyStarts {
		text = key().ReplaceAllString(text, "${1}"+redacted)
	}
	text = replaceSubmatch(skKey(), text, func(m []string) (string, bool) {
		start := strings.TrimRight(m[1], "srpk_-")
		return start + redacted, strings.ContainsAny(m[2], "0123456789")
	})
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
	text = curlUser().ReplaceAllString(text, "${1}"+redacted)
	text = passwordArg().ReplaceAllString(text, "${1}"+redacted)
	text = hexKey().ReplaceAllString(text, "${1}"+redacted)
	text = redactSaid(redactValues(text))
	text = alnumRun().ReplaceAllStringFunc(text, func(run string) string {
		if len(run) == 20 && awsKeyID().MatchString(run) {
			return redacted
		}
		return run
	})
	text = keyRun().ReplaceAllStringFunc(text, func(run string) string {
		if looksRandom(run) {
			return redacted
		}
		return run
	})
	return linkHeld().ReplaceAllStringFunc(text, func(held string) string {
		n, _ := strconv.Atoi(held[1 : len(held)-1])
		if n < 1 || n > len(urls) {
			return held
		}
		return urls[n-1]
	})
}
