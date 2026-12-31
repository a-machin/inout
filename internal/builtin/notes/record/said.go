package record

import (
	"regexp"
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
	saidIs = onUse("(?:\\b|_)" + secretWords + "[*`\"'_]*(?: (?:for|to|of|on|in) [^\\n.,:;|]{1,40}?)? (?:is|was)(?: now)?(?: set to)?:? +([*`\"']*)([^\\s*`\"'][^\\s]*)")
	// The same with nothing between: log in with the password x, WITH PASSWORD 'x'.
	saidBeside = onUse("\\b" + secretWords + " +([*`\"']*)([^\\s*`\"'(\\[|=:][^\\s]*)")
	// The same with more words between: the password we use is x, set the password
	// to x, and the other way round: use x as the password.
	saidLater  = onUse(secretWords + "s?\\b[^\\n,:;|]{0,50}? (?:is|are|was|to|be|as) +([*`\"']*)([^\\s*`\"'][^\\s]*)")
	saidBefore = onUse("(?:^|\\s)([*`\"']*)([^\\s*`\"'][^\\s]*) (?:as|is) (?:the |my |your |our |its )?(?:\\w+ )?" + secretWords + "(?: (?:for|to|of|on|in|and|at)\\b|[^\\w \\-]|\\s*$|\\n)")
	// What's short for one, and who signs in: sudo pass is x, log in as sam / x.
	saidShort = onUse("(?i:\\b(?:pass|pw|pin|creds|credentials|login) (?:is|are|was)|\\b(?:log|sign)[ -]?in (?:as|with) [^\\s]+ ?[/,:]) +([*`\"']*)([^\\s*`\"'][^\\s]*)")
	// A line that says what's under it: ## Password, or Passwords: and a list.
	saidAbove = onUse("(?:^[ \\t]*#+[^\\n]{0,60}" + secretWords + "s?|" + secretWords + "s?[^\\n:.]{0,30}:)[ \\t*`]*\\r?$")
	// A name with a 4 or a 2 for a word, as in "token bucket4j limits".
	aLibrary = onUse(`^[a-z]+[24][a-z]$`)
	aWord    = onUse(`[^\s]+`)
	// The end of a text in JSON, which a word goes no further than.
	textEnds = onUse(`\\*["'][,}\]:)]`)
	listItem = onUse(`^[ \t]*(?:[-*+]|[0-9]{1,2}[.)])[ \t]`)
	// A cell of a table that ends in what a secret is called.
	namesIt     = onUse(secretWords + "(?: (?:for|of|to|on) [^|]{1,40})?[ \\t*`:]*$")
	namesWeakly = onUse("(?i:\\b(?:pass|pw|pin|login|credentials?|passwords|tokens|keys))[ \\t*`:]*$")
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

// takeSaid takes out the secrets given in a sentence.
func (w *working) takeSaid() {
	w.take(redactBeside(w.text, saidIs(), func(word string, quoted, last bool) bool {
		if quoted {
			return anyGives(word, true) || strongly(word)
		}
		return givesIt(word, last)
	}))
	// Nothing here says it's the secret and not a word about one, so it has to
	// look like one.
	looks := func(word string, quoted, last bool) bool {
		return len(strings.Fields(word)) <= 4 && loosely(word)
	}
	w.take(redactBeside(w.text, saidBeside(), func(word string, quoted, last bool) bool {
		return looks(word, quoted, last) && !(aLibrary().MatchString(word) && !last)
	}))
	w.take(redactBeside(w.text, saidLater(), looks))
	w.take(redactBeside(w.text, saidBefore(), looks))
	w.take(redactBeside(w.text, saidShort(), func(word string, quoted, last bool) bool {
		return len(strings.Fields(word)) <= 4 && strongly(word)
	}))
}

// redactBeside redacts the second group of each match of re, or all that's in the
// quotes that are its first, when gives says it's a secret. last is that a
// sentence ends with it.
func redactBeside(text string, re *regexp.Regexp, gives func(word string, quoted, last bool) bool) (cuts []span) {
	from := 0
	for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
		start := m[4]
		if start < from {
			continue
		}
		word := text[start:m[5]]
		if at := textEnds().FindStringIndex(word); at != nil {
			word = word[:at[0]]
		}
		word = strings.TrimRight(word, ".,;:!?)*`\"'")
		quote := text[m[2]:m[3]]
		if quote != "" { // all of it, to the closing one
			if n := closes(text, start, quote); n >= 0 && n <= lineEnd(text, start) {
				word = text[start:n]
			} else if n := strings.IndexAny(text[start:lineEnd(text, start)], quote); n >= 0 {
				word = text[start : start+n]
			}
		}
		after := text[start+len(word):]
		last := after == "" || strings.IndexByte(".,;:!?)\r\n", after[0]) >= 0
		if word == "" || word[0] == '\x01' || already(text, start) || !gives(word, quote != "", last) { // a link set aside is no password
			continue
		}
		from = start + len(word)
		cuts = append(cuts, span{start, from, redacted})
	}
	return cuts
}

// redactBelow redacts what looks like a secret under a line that names one: the
// next line that isn't empty, and the rest of the list when it's in one.
func redactBelow(text string) (cuts []span) {
	if !strings.Contains(text, "\n") {
		return nil
	}
	lines, at := strings.SplitAfter(text, "\n"), 0
	for n := 0; n < len(lines); n++ {
		above := saidAbove().MatchString(strings.TrimRight(lines[n], "\n"))
		at += len(lines[n])
		if !above {
			continue
		}
		for n++; n < len(lines) && strings.TrimSpace(lines[n]) == ""; n++ {
			at += len(lines[n])
		}
		for ; n < len(lines); n++ {
			line := strings.TrimRight(lines[n], "\r\n")
			mark := listItem().FindString(line)
			said := strings.Trim(line[len(mark):], " \t`*\"'")
			if _, after, ok := strings.Cut(said, ": "); ok && mark != "" {
				said = strings.TrimLeft(after, " \t`*\"'") // - live: x
			}
			switch {
			case said == "" || strings.Contains(said, redacted) || !loosely(said):
			case len(strings.Fields(said)) <= 4:
				start := at + strings.Index(line, said)
				cuts = append(cuts, span{start, start + len(said), redacted})
			case mark != "":
				for _, w := range aWord().FindAllStringIndex(line, -1) {
					if loosely(line[w[0]:w[1]]) {
						cuts = append(cuts, span{at + w[0], at + w[1], redacted})
					}
				}
			}
			if mark == "" {
				break
			}
			at += len(lines[n])
		}
		n-- // it may name one too
	}
	return cuts
}

// redactTables redacts the secrets in tables: the cell after one that names a
// secret, and those under a heading that does.
func redactTables(text string) (cuts []span) {
	if !strings.Contains(text, "|") {
		return nil
	}
	lines, next := strings.SplitAfter(text, "\n"), 0
	var under, underWeak map[int]bool // the columns with such a heading, in the table it's in
	for n, line := range lines {
		at := next // where the line starts, and then each cell
		next += len(line)
		if !strings.HasPrefix(strings.TrimLeft(line, " \t>"), "|") {
			under, underWeak = nil, nil
			continue
		}
		cells := strings.Split(line, "|")
		if n+1 < len(lines) && underHeadings().MatchString(lines[n+1]) {
			under, underWeak = map[int]bool{}, map[int]bool{}
			for i, c := range cells {
				under[i], underWeak[i] = namesIt().MatchString(c), namesWeakly().MatchString(c)
			}
			continue
		}
		named, weakly := false, false // the cell before names one
		for i, c := range cells {
			given := strings.Trim(c, " \t\r\n*`")
			if (named || under[i]) && (anyGives(given, false) || len(strings.Fields(given)) <= 4 && strongly(given)) ||
				(weakly || underWeak[i]) && len(strings.Fields(given)) <= 4 && loosely(given) {
				start := at + strings.Index(c, given)
				cuts = append(cuts, span{start, start + len(given), redacted})
			}
			named, weakly = namesIt().MatchString(c), namesWeakly().MatchString(c)
			at += len(c) + 1
		}
	}
	return cuts
}

// ordinary are words of a sentence that the first check takes for a password,
// as in "Password:" and a line that says to set it yourself.
var ordinary = sync.OnceValue(func() map[string]bool {
	words := map[string]bool{}
	for _, w := range strings.Fields(`a an the it its this that you your we our i if is are was be and or not no as at by to of for from in on with
		set use see ask put get add make when then there here what which who can must should will never always only one`) {
		words[w] = true
	}
	return words
})
