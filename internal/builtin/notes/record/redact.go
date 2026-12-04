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
		apiKeyName.MatchString(name)
}

var apiKeyName = regexp.MustCompile(`api[_-]?key$`)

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
func isAlnum(c byte) bool { return isUpper(c) || isLower(c) || isDigit(c) }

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
	// `name=value`, `name: value`, `"name":"value"` (escaped quotes too, as in a
	// tool's JSON input), up to where the value starts.
	nameAndSeparator = regexp.MustCompile(`([A-Za-z0-9_-]+)[\\"']*[\t\n\v\f\r ]*[:=][\t\n\v\f\r ]*([\\"']*)`)
	// A quoted value can hold spaces, so it runs to the closing quote.
	quotedValue   = regexp.MustCompile(`^[^\\"'\n]+`)
	unquotedValue = regexp.MustCompile(`^[^\t\n\v\f\r \\"'&;,]+`)
	flagAndValue  = regexp.MustCompile(`(--([A-Za-z0-9_-]+)[\t\n\v\f\r ]+)([^\t\n\v\f\r -][^\t\n\v\f\r ]*)`)
)

// redactValues redacts the values of secret names, and of `--name value` for a
// secret name. Only the name and separator are stepped over, so a name inside an
// unrelated value (a URL's ?token=) is still seen.
func redactValues(text string) string {
	var out strings.Builder
	from := 0
	for {
		m := nameAndSeparator.FindStringSubmatchIndex(text[from:])
		if m == nil {
			break
		}
		name := text[from+m[2] : from+m[3]]
		quote := m[5] > m[4]
		end := from + m[1]
		out.WriteString(text[from:end])
		from = end
		value := unquotedValue
		if quote {
			value = quotedValue
		}
		if v := value.FindStringIndex(text[from:]); v != nil && secretName(name) {
			out.WriteString(redacted)
			from += v[1]
		}
	}
	out.WriteString(text[from:])
	return replaceSubmatch(flagAndValue, out.String(), func(m []string) (string, bool) {
		if secretName(m[2]) {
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

// replaceFramed replaces each match of re with [redacted] where the byte before it
// isn't in the class `before` (Lua's %f frontier at the start) and, when `alnumAfter`
// is set, the byte after it isn't a letter or digit (a frontier at the end).
func replaceFramed(re *regexp.Regexp, s string, before func(byte) bool, alnumAfter bool) string {
	var out strings.Builder
	last, from := 0, 0
	for from <= len(s) {
		loc := re.FindStringIndex(s[from:])
		if loc == nil {
			break
		}
		start, end := from+loc[0], from+loc[1]
		if (start > 0 && before(s[start-1])) || (alnumAfter && end < len(s) && isAlnum(s[end])) {
			from = start + 1
			continue
		}
		out.WriteString(s[last:start])
		out.WriteString(redacted)
		last, from = end, end
	}
	out.WriteString(s[last:])
	return out.String()
}

// Query (or fragment) parameters whose values are secrets, by a word in their name.
var secretParams = []string{"token", "key", "secret", "password", "passwd", "signature"}

var urlParam = regexp.MustCompile(`([?&;#])([^=&;#]+)=([^&;#]*)`)

// redactURL keeps a link whole but for the values of its secret parameters (?token=,
// a signed URL's signature), as a document's or design's id looks like a random key.
func redactURL(url string) string {
	return replaceSubmatch(urlParam, url, func(m []string) (string, bool) {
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
	link          = regexp.MustCompile("https?://[^\t\n\v\f\r \"'<>\\\\`]+")
	linkHeld      = regexp.MustCompile("\x01([0-9]+)\x02")
	privateKey    = regexp.MustCompile(`(?s)-----BEGIN[A-Z ]*PRIVATE KEY-----.*?-----END[A-Z ]*PRIVATE KEY-----`)
	privateKeyCut = regexp.MustCompile(`-----BEGIN[A-Z ]*PRIVATE KEY-----[A-Za-z0-9+/=\t\n\v\f\r \\]*`)
	authorization = regexp.MustCompile(`([Aa]uthorization[\\"']*[\t\n\v\f\r ]*[:=][\t\n\v\f\r ]*[\\"']*)[^\n"'\\]+`)
	bearer        = regexp.MustCompile(`([Bb]earer[\t\n\v\f\r ]+)([A-Za-z0-9\-._~+/]+=*)`)
	awsKeyID      = regexp.MustCompile(`A[KS]IA[A-Z0-9]{16}`)
	githubToken   = regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]+`)
	githubPAT     = regexp.MustCompile(`github_pat_[A-Za-z0-9_]+`)
	slackToken    = regexp.MustCompile(`xox[abposr]-[A-Za-z0-9-]+`)
	jwt           = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
	keyRun        = regexp.MustCompile(`[A-Za-z0-9+/=_-]+`)
)

func isWordOrDash(c byte) bool { return isAlnum(c) || c == '_' || c == '-' }

// Redact replaces anything that looks like a secret with [redacted]: private keys,
// authorisation headers and bearer tokens, password, secret, token and API key
// values, AWS, GitHub and Slack keys, JWTs and long random strings. Links are set
// aside first and put back after, whole but for secret parameters.
func Redact(text string) string {
	var urls []string
	text = link.ReplaceAllStringFunc(text, func(url string) string {
		urls = append(urls, redactURL(url))
		return "\x01" + strconv.Itoa(len(urls)) + "\x02"
	})
	text = privateKey.ReplaceAllLiteralString(text, redacted)
	// One cut off before its end.
	text = privateKeyCut.ReplaceAllLiteralString(text, redacted)
	text = authorization.ReplaceAllString(text, "${1}"+redacted)
	text = replaceSubmatch(bearer, text, func(m []string) (string, bool) {
		if len(m[2]) >= 8 {
			return m[1] + redacted, true
		}
		return "", false
	})
	text = redactValues(text)
	text = replaceFramed(awsKeyID, text, isAlnum, true)
	text = replaceFramed(githubToken, text, isAlnum, false)
	text = replaceFramed(githubPAT, text, isAlnum, false)
	text = replaceFramed(slackToken, text, isAlnum, false)
	text = replaceFramed(jwt, text, isWordOrDash, false)
	text = keyRun.ReplaceAllStringFunc(text, func(run string) string {
		if looksRandom(run) {
			return redacted
		}
		return run
	})
	return linkHeld.ReplaceAllStringFunc(text, func(held string) string {
		n, _ := strconv.Atoi(held[1 : len(held)-1])
		if n < 1 || n > len(urls) {
			return held
		}
		return urls[n-1]
	})
}
