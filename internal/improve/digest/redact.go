package digest

import (
	_ "embed"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

const (
	// maxExcerpt is the longest an excerpt gets, in characters.
	maxExcerpt = 200
	// minExcerptWords is the fewest words an excerpt is worth showing with.
	minExcerptWords = 4
	// hidden stands for one or more words that aren't shown.
	hidden = "[...]"
)

// words.txt is the words an excerpt may show, one a line in lower case. A
// word that is also a first name or a common surname is left off it.
//
//go:embed words.txt
var wordsFile string

var ordinary = wordSet(wordsFile)

// knownNames are the capitalised names an excerpt may show, as written.
var knownNames = wordSet(`Claude Code InOut Jira Confluence Slack GitHub GitLab Postman Figma Chrome Obsidian
	Markdown Go PHP Python TypeScript JavaScript Laravel React Vue Docker Terraform Postgres MySQL SQLite Redis
	Mac macOS Linux English Monday Tuesday Wednesday Thursday Friday Saturday Sunday
	API APIs PR PRs UI UX CLI AI LLM MCP ADR ADRs JSON YAML HTML CSS SQL URL CI CD AWS SDK README CLAUDE OK TDD ID IDs PDF CSV HTTP HTTPS REST SSH DNS
	e.g i.e etc`)

// shouted are the words an excerpt may show in capitals: short ones people
// shout, so a customer's name in capitals isn't taken for one.
var shouted = wordSet(`A I DO DON'T NOT NO NEVER ALWAYS WHY WHAT STOP ALL ANY THE THIS THAT IS ARE MUST ONLY AND OR YES WAIT AGAIN EVERY EVER SO IT YOU`)

func wordSet(list string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(list) {
		set[w] = true
	}
	return set
}

// isListed is whether every part of word, cut at any of seps, is an ordinary
// word.
func isListed(word, seps string) bool {
	parts := strings.FieldsFunc(strings.ToLower(word), func(r rune) bool { return strings.ContainsRune(seps, r) })
	for _, p := range parts {
		if !ordinary[p] && !ordinary[strings.TrimSuffix(p, "'s")] {
			return false
		}
	}
	return len(parts) > 0
}

var address = regexp.MustCompile(`[^\s@]@[^\s@]`)

// excerpt is what may be shown of a message Ash typed: one line of ordinary
// words, with [...] for every other word (names, customers, hosts, paths,
// numbers). It is "" when the message mustn't be quoted (it has an address
// or a secret in it) or when too little would be left to be worth reading.
func excerpt(text string) string {
	if address.MatchString(text) || record.Redact(text) != text {
		return ""
	}
	for _, paste := range []string{"```", "<pasted"} {
		text, _, _ = strings.Cut(text, paste)
	}
	fields := strings.Fields(strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`, "…", "...").Replace(text))
	var out strings.Builder
	shown, gone, length := 0, 0, 0
	sentence := true // whether the next word starts a sentence
	last := ""
	for i, f := range fields {
		lead, core, trail := peel(f)
		if core == "" {
			continue
		}
		next := ""
		if i+1 < len(fields) {
			_, next, _ = peel(fields[i+1])
		}
		piece := hidden
		if mayShow(core, next, sentence) {
			piece = lead + core + trail
			sentence = strings.ContainsAny(trail, ".?!")
			shown++
		} else {
			sentence = false
			gone++
			if last == hidden {
				continue
			}
		}
		n := utf8.RuneCountInString(piece) + 1
		if length+n > maxExcerpt-len("...") {
			out.WriteString("...")
			break
		}
		if out.Len() > 0 {
			out.WriteByte(' ')
		}
		out.WriteString(piece)
		length += n
		last = piece
	}
	if shown < minExcerptWords || gone*3 > shown+gone {
		return ""
	}
	return out.String()
}

// peel splits a word from the punctuation round it, keeping only the
// punctuation that reads in a line of markdown.
func peel(field string) (lead, core, trail string) {
	inWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	start := strings.IndexFunc(field, inWord)
	if start < 0 {
		return "", "", ""
	}
	end := strings.LastIndexFunc(field, inWord)
	_, size := utf8.DecodeRuneInString(field[end:])
	end += size
	keep := func(s, set string) string {
		return strings.Map(func(r rune) rune {
			if strings.ContainsRune(set, r) {
				return r
			}
			return -1
		}, s)
	}
	lead, trail = field[:start], field[end:]
	// A sign that makes it more than a word: @someone, /path, #channel, $VAR.
	if strings.ContainsAny(lead, `@/\#$~.`) || strings.ContainsAny(trail, `@/\`) {
		return "", field, ""
	}
	return keep(lead, "("), field[start:end], keep(trail, ".,?!;:)")
}

// mayShow is whether word may be shown: an ordinary word in lower case, one
// with a capital only because it starts a sentence, or a known name. next is
// the word after it: two capitals in a row look like a name, even one made
// of ordinary words.
func mayShow(word, next string, startsSentence bool) bool {
	if knownNames[word] || shouted[word] {
		return true
	}
	if strings.Count(word, "/") > 1 || !isListed(word, "-/") {
		return false
	}
	if strings.ToLower(word) == word || strings.HasPrefix(word, "I'") {
		return true
	}
	if !startsSentence || strings.ToLower(word[1:]) != word[1:] {
		return false
	}
	first, _ := utf8.DecodeRuneInString(next)
	return !unicode.IsUpper(first) || knownNames[next] || shouted[next] || strings.HasPrefix(next, "I'")
}

var (
	safeChars = regexp.MustCompile(`^[A-Za-z0-9 ._+-]{1,80}$`)
	riskyName = regexp.MustCompile(`(?i)` + strings.Join([]string{
		`[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+`,
		`[0-9]{6}`,
		`[0-9a-f]{8}-[0-9a-f]{4}-`,
		`\.(com|net|org|io|dev|app|co|uk|nz|au|us|eu|de|fr|ca|gov|edu|internal|local|lan|corp|cloud|site|online|tech|test|example)$`,
	}, "|"))
)

// safeName is the name of a folder or tool as it is, or instead when it
// could be an address, a host, a number or a key.
func safeName(name, instead string) string {
	if !safeChars.MatchString(name) || riskyName.MatchString(name) || record.Redact(name) != name {
		return instead
	}
	return name
}
