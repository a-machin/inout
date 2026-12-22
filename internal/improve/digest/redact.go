package digest

import (
	_ "embed"
	"path"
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
	e.g i.e`)

// shouted are the words an excerpt may show in capitals: short ones people
// shout, so a customer's name in capitals isn't taken for one.
var shouted = wordSet(`A I DO DON'T NOT NO NEVER ALWAYS WHY WHAT STOP ALL ANY THE THIS THAT IS ARE MUST ONLY AND OR YES WAIT AGAIN EVERY EVER SO IT YOU`)

// openers are the words an excerpt may show with a capital because they start
// a sentence. Any other could be a name: "Target said", "Green wants".
var openers = wordSet(`a actually after again all already also always and another any are as at because before both but can can't cannot could couldn't
	did didn't do does doesn't don't dont each even every everything for from good great hang have he here hey hi how i'd i'll i'm i've if in instead is isn't it it's its
	just keep leave let let's like look make maybe more my never nice no nope not nothing now of ok okay on once one only or our please put remove revert right
	same she should shouldn't so some sorry still stop sure tell than thanks that that's the their them then there there's these they they're this those too try
	undo use wait was we we're we've well were what what's when where where's which while who why with won't would wouldn't wrong yeah yep yes yet you you're you've your`)

// numberWords are hidden when two are together or a message has three or
// more: they may be a phone number or a code spelled out.
var numberWords = wordSet(`zero oh one two three four five six seven eight nine ten eleven hundred thousand double triple`)

// Words that are names too often to show straight after a word that is
// followed by a person.
var (
	maybeNames   = wordSet(`will may long page said major mac english`)
	beforePerson = wordSet(`both ask asked asking tell told telling email emailed message messaged ping pinged call called cc with from for by and or to mr mrs ms dr`)
	greetings    = wordSet(`hi hey hello thanks cheers morning`)
	// "Hi will, the page" is to someone, "hey will the page" isn't.
	afterWill = wordSet(`you we i it they this that these those the do be not have need try`)
	afterCan  = wordSet(`you we i it this that the they`)
	// openers that are also first names, taken for one before a word that says
	// what someone did. Not "I said" or "it said".
	nameOpeners = wordSet(`So My Do Hang Even`)
	afterName   = wordSet(`said says wants`)
)

// slashed are the only words with a slash in them that are shown: any other
// may be a path.
var slashed = wordSet(`and/or yes/no either/or`)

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

// spellsNumber is whether two or more of a name's parts are number words.
func spellsNumber(parts []string) bool {
	n := 0
	for _, p := range parts {
		if numberWords[p] {
			n++
		}
	}
	return n > 1
}

var (
	address = regexp.MustCompile(`[^\s@]@[^\s@]`)
	// A secret given in words has no = or : for record.Redact to find, and
	// can be before or after what names it, so a message about a password is
	// never quoted.
	saidSecret = regexp.MustCompile(`(?i)\b(` + strings.Join([]string{
		`pass[\s-]*(words?|phrases?|codes?)|passwd|pwd|pw|passkeys?|pins?|credentials?|creds`,
		`my pass|(the|your|our) pass (is|was)`,
		`(seed|recovery|backup) (phrase|code|key)s?`,
		`wi-?fi|security (question|answer)|(door|gate|alarm|entry|access|security|unlock|login) code`,
		`(secret|token|key|login)\b[^.?!]{0,30}\b(is|are|was|to|be)`,
		`as (the|my|your|our) (secret|token|key|login)`,
		// Any mention of logging in, as there are too many ways to say the rest,
		// with who is logged in between: me back, the user, Sam.
		`(log|sign)(ged|ging|ed|ing|s)?( (me|us|you|it|him|her|them|back|\w+sel(f|ves)|(the|a|an|my|your|our|this|that) \w+|(?-i:\p{Lu})\S*)){0,3}[ -]*(in|on)(to)?s?`,
		`log[io]ns?|auth|authenticat\w*`,
	}, "|") + `)\b`)
	// theLogs is logs or signs as things, which are often in or on something.
	theLogs = regexp.MustCompile(`(?i)\b(the|these|those|my|your|our|their|some|any|no|more|of) (logs|signs)\b`)
)

// tellsSecret says text may give a secret in words.
func tellsSecret(text string) bool {
	text = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Pd, r) {
			return '-' // one that doesn't break, say
		}
		return r
	}, strings.Join(strings.Fields(text), " "))
	return saidSecret.MatchString(theLogs.ReplaceAllString(text, "$1 ..."))
}

// excerpt is what may be shown of a message Ash typed: one line of ordinary
// words, with [...] for every other word (names, customers, hosts, paths,
// numbers). It is "" when the message mustn't be quoted (it has an address
// or a secret in it) or when too little would be left to be worth reading.
func excerpt(text string) string {
	// Characters nobody sees can sit inside a word and hide what it is.
	text = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, text)
	if address.MatchString(text) || tellsSecret(text) || record.Redact(text) != text {
		return ""
	}
	for _, paste := range []string{"```", "~~~", pastedTag} {
		text, _, _ = strings.Cut(text, paste)
	}
	fields := strings.Fields(strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`, "…", "...").Replace(text))
	cores := make([]string, len(fields))
	for i, f := range fields {
		_, cores[i], _ = peel(f)
	}
	// near is the word before i (d is -1) or after it (1) in lower case, past
	// any dash or sign on its own, and "" at either end.
	near := func(i, d int) string {
		for i += d; i >= 0 && i < len(cores); i += d {
			if cores[i] != "" {
				return strings.ToLower(cores[i])
			}
		}
		return ""
	}
	numbers := 0
	for _, c := range cores {
		for _, p := range strings.Split(strings.ToLower(c), "-") {
			if numberWords[p] {
				numbers++
			}
		}
	}
	var out strings.Builder
	shown, gone, length := 0, 0, 0
	sentence := true // whether the next word starts a sentence
	person := false  // whether the last word was hidden as a person's name
	last := ""
	for i, f := range fields {
		lead, core, trail := peel(f)
		if core == "" {
			sentence = false
			continue
		}
		low := strings.ToLower(core)
		first, _, _ := strings.Cut(strings.TrimSuffix(low, "'s"), "-")
		person = maybeNames[first] && (person || beforePerson[near(i, -1)] || greetings[near(i, -1)] && (trail != "" || !afterWill[near(i, 1)]))
		counting := numberWords[first] && (numbers > 2 || numberWords[near(i, -1)] || numberWords[near(i, 1)])
		// "Can you" is a question, "Can said" is about someone.
		named := core == "Can" && !afterCan[near(i, 1)] || nameOpeners[core] && afterName[near(i, 1)]
		piece := hidden
		if !person && !counting && !named && mayShow(core, sentence) {
			piece = lead + core + trail
			sentence = strings.ContainsAny(trail, ".?!") && !strings.Contains(trail, "..") && core != "e.g" && core != "i.e"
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
// that often starts a sentence and does here, or a known name.
func mayShow(word string, startsSentence bool) bool {
	low := strings.ToLower(word)
	switch {
	case knownNames[word] || shouted[word]:
		return true
	case strings.Contains(word, "/"):
		return slashed[word]
	case !isListed(word, ""):
		// One with a hyphen has to be listed whole: build-server is a host.
		return false
	case low == word || strings.HasPrefix(word, "I'"):
		return true
	}
	return startsSentence && openers[low] && low[1:] == word[1:]
}

var (
	safeChars = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9 ._+-]{0,79}$`)
	// Each in a group of its own, so (?i) stays in the one it is for.
	riskyName = regexp.MustCompile(`(?:` + strings.Join([]string{
		`[0-9]{1,3}([._ +-]+[0-9]{1,3}){3}`,                                 // an IP address, whatever is between
		`[0-9]([._ +-]*[0-9]){6}`,                                           // a phone or account number
		`(?i)[0-9a-f]{8}[_-][0-9a-f]{4}[_-]`,                                // a UUID
		`(?i)([0-9a-f]{2}[_-]){5}[0-9a-f]{2}`,                               // a network card's address
		`([A-Z0-9]{4,}-){2,}[A-Z0-9]{4,}`,                                   // a licence key
		`(?i)(^|[_-])(pat|xox.|akia|asia|eyj|key|token)[_-]?[a-z0-9]*[0-9]`, // a key by how it starts
		`(?i)^(sk|pk|rk|hf|glpat|gh[pousr]|whsec)[_-]`,
		`(?i)password|passwd|secret`,
		`AIza`, // a Google key
		// An address or host with its signs swapped. A tool's server ends at __.
		// Not -ai: projects are called that.
		`(?i)[_-]at[_-]|[_-](com?|gov|org|net|ac)[_-](uk|nz|au|za|jp|sg|br)([_-]|$)|[_-](com|net|org|io|internal|local|corp|lan)($|__)`,
		`^(-?Users|-home)-`, // a path with its slashes swapped
	}, `)|(?:`) + `)`)
	// A date in a name isn't a phone number.
	datePart  = regexp.MustCompile(`20[0-9]{2}-[01][0-9]-[0-3][0-9]`)
	namePiece = regexp.MustCompile(`[A-Za-z0-9]{8,}`)
)

// fileEndings are the endings a name with a dot in it can have: anything
// else may be a host.
var fileEndings = wordSet(`js ts nvim vim md`)

// safeName is the name of a folder or tool as it is, or instead when it
// could be an address, a host, a number or a key.
func safeName(name, instead string) string {
	if !safeChars.MatchString(name) || riskyName.MatchString(datePart.ReplaceAllString(name, "date")) || record.Redact(name) != name {
		return instead
	}
	if parts := strings.Split(name, "."); len(parts) > 2 || len(parts) == 2 && !fileEndings[parts[1]] {
		return instead
	}
	// A long run of letters and digits together is a key or a hash, and so is
	// a shorter one in both cases.
	for _, p := range namePiece.FindAllString(name, -1) {
		if strings.ContainsAny(p, "0123456789") && (len(p) >= 12 || strings.ToLower(p) != p && strings.ToUpper(p) != p) {
			return instead
		}
	}
	return name
}

// underUsers is whether folder is one person's home, so its name is theirs.
// Linux has /var/home too, a Mac's disk shows under /System/Volumes, and
// shared machines have /export/homes, /homes and /u.
func underUsers(folder string) bool {
	in := strings.ToLower(path.Dir(path.Clean(folder)))
	switch parent := path.Base(in); {
	case !strings.HasPrefix(folder, "/"):
		return false
	case parent == "users" || parent == "home":
		return true
	}
	return in == "/export/homes" || in == "/homes" || in == "/u"
}
