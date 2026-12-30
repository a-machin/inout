package record

import (
	"slices"
	"strings"
	"sync"
)

// This file takes out a password that's given in words, where there is no = or
// : to go by: "the password is zebra7", or a row of a table.

// secretWords are what a secret is called in a sentence or a table.
const secretWords = `(?i:pass(?:word|wd|phrase|code)|secret|token|(?:api|access|private|signing|encryption)[ _-]?key)`

var (
	// "the password is", "the token for the shop was", up to what it is.
	saidIs = onUse("(?:\\b|_)" + secretWords + "[*`\"'_]*(?: (?:for|to|of|on|in) [^\\n.,:;|]{1,40}?)? (?:is|was)(?: now)?(?: set to)?:? +([*`\"']*)([^\\s*`\"']+)")
	// A cell of a table that ends in what a secret is called.
	namesIt = onUse(secretWords + "[ \\t*`:]*$")
	// What a secret is kept in, or a setting's name: $DEPLOY_TOKEN, --space-2.
	keptIn = onUse(`^\$?\{?[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+\}?$|^\$\{?[A-Z]+\}?$|^--[a-z]`)
	// The line under a table's headings.
	underHeadings = onUse(`^[ \t>]*\|[ \t|:-]*-[ \t|:-]*\r?\n?$`)
)

// plainWords are what a sentence or a table says of a secret without giving it,
// besides words such as "expired" and "missing".
var plainWords = sync.OnceValue(func() map[string]bool {
	words := map[string]bool{}
	for _, w := range strings.Fields(`
		a an the it this that what not no yes none never always only still now then there here in on off out up down for from to by with
		set unset wrong right correct incorrect empty blank optional valid invalid visible safe secure secret public private fine ok okay ready
		kept sent given true false null nil unknown known back good bad old new same different yours mine theirs
		random long short weak strong temporary read written lost found left taken gone hidden shown broken
		absent present stale opaque fresh unique simple per-user one-time hers his ours
		string text number boolean type value description notes default example status name length format`) {
		words[w] = true
	}
	return words
})

func isPlain(word string) bool {
	low := strings.ToLower(word)
	return plainWords()[low] || keptIn().MatchString(word) || low[1:] == word[1:] && (strings.HasSuffix(word, "ed") || strings.HasSuffix(word, "ing") || strings.HasSuffix(word, "able"))
}

// givesIt says whether word, said of a secret, is likely to be the secret: it
// has a number or a sign in it, or capitals and small letters mixed. Any other
// word is only when it's the last one, as in "the password is swordfish".
func givesIt(word string, last bool) bool {
	lower, upper, digits, odd := 0, 0, 0, false
	for i := 0; i < len(word); i++ {
		switch c := word[i]; {
		case isDigit(c):
			digits++
		case isLower(c):
			lower++
		case isUpper(c):
			upper++
			odd = odd || lower > 0
		case strings.IndexByte("@#$%^&*!+=~", c) >= 0:
			odd = true
		}
	}
	switch {
	case lower+upper+digits == 0 || isPlain(word):
		return false
	case (digits > 0 || odd) && lower+upper > 0:
		return true
	}
	return last && (lower > 0 || digits > 0) // JSON is no password
}

// anyGives says whether words, in quotes or in a cell of a table, are likely to
// be a secret. Longer ones are about it, and a link set aside is none. Of a few
// in a cell, one has to be long enough not to be a time: expires in 24h.
func anyGives(words string, quoted bool) bool {
	all := strings.Fields(words)
	return len(all) <= 4 && !strings.HasPrefix(words, "\x01") &&
		slices.ContainsFunc(all, func(w string) bool {
			if !quoted && len(all) > 1 && (len(w) < 6 || !strings.ContainsAny(w, "0123456789")) {
				return false
			}
			return givesIt(w, quoted && len(all) == 1)
		})
}

// redactSaid redacts the secrets text gives in a sentence or a table.
func redactSaid(text string) string {
	var out strings.Builder
	from := 0
	for _, m := range saidIs().FindAllStringSubmatchIndex(text, -1) {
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
		out.WriteString(text[from:start])
		out.WriteString(redacted)
		from = start + len(word)
	}
	out.WriteString(text[from:])
	return redactTables(out.String())
}

// redactTables redacts the secrets in tables: the cell after one that names a
// secret, and those under a heading that does.
func redactTables(text string) string {
	if !strings.Contains(text, "|") {
		return text
	}
	lines := strings.SplitAfter(text, "\n")
	var under map[int]bool // the columns with such a heading, in the table it's in
	for n, line := range lines {
		if !strings.HasPrefix(strings.TrimLeft(line, " \t>"), "|") {
			under = nil
			continue
		}
		cells := strings.Split(line, "|")
		if n+1 < len(lines) && underHeadings().MatchString(lines[n+1]) {
			under = map[int]bool{}
			for i, c := range cells {
				under[i] = namesIt().MatchString(c)
			}
			continue
		}
		named := false // the cell before names one
		for i, c := range cells {
			given := strings.Trim(c, " \t\r\n*`")
			if (named || under[i]) && anyGives(given, false) {
				cells[i] = strings.Replace(c, given, redacted, 1)
			}
			named = namesIt().MatchString(c)
		}
		lines[n] = strings.Join(cells, "|")
	}
	return strings.Join(lines, "")
}
