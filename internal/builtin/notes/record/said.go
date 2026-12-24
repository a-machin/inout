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
	saidIs = onUse("(?:\\b|_)" + secretWords + "[*`\"'_]*(?: (?:for|to|of|on|in) [^\\n.,:;|]{1,40}?)? (?:is|was):? +([*`\"']*)([^\\s*`\"']+)")
	// The cell after one that ends in what a secret is called.
	inTable = onUse("(?m)^([ \\t>]*\\|(?:[^|\\n]*\\|)*?[^|\\n]*?" + secretWords + "[ \\t*`]*\\|[ \\t*`]*)([^|\\n]+)")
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
		string text number boolean type value description notes default example status name length format`) {
		words[w] = true
	}
	return words
})

func isPlain(word string) bool {
	low := strings.ToLower(word)
	return plainWords()[low] || low[1:] == word[1:] && (strings.HasSuffix(word, "ed") || strings.HasSuffix(word, "ing"))
}

// givesIt says whether word, said of a secret, is likely to be the secret: it
// has a number or a sign in it, or capitals past its first letter. Any other
// word is only when it's the last one, as in "the password is swordfish".
func givesIt(word string, last bool) bool {
	letters, digits, odd := 0, 0, false
	for i := 0; i < len(word); i++ {
		switch c := word[i]; {
		case isDigit(c):
			digits++
		case isLower(c), isUpper(c) && i == 0:
			letters++
		case isUpper(c), strings.IndexByte("@#$%^&*!+=~_", c) >= 0:
			odd = true
		}
	}
	switch {
	case letters+digits == 0 || isPlain(word):
		return false
	case digits > 0 && letters > 0 || odd:
		return true
	}
	return last
}

// anyGives says whether words, in quotes or in a cell of a table, are likely to
// be a secret. Longer ones are about it.
func anyGives(words string) bool {
	all := strings.Fields(words)
	return len(all) <= 4 && slices.ContainsFunc(all, func(w string) bool { return givesIt(w, len(all) == 1) })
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
			gives = anyGives(word)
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
	return replaceSubmatch(inTable(), out.String(), func(m []string) (string, bool) {
		cell := strings.TrimRight(m[2], " \t\r*`")
		return m[1] + redacted + m[2][len(cell):], anyGives(cell)
	})
}
