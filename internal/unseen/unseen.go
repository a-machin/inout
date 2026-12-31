// Package unseen is about characters that don't show. An agent reads them all the
// same, so others' words could say something to one that the user never sees.
//
// Everything that doesn't show is taken out but in the few places where it's known
// to change what's seen: in an emoji, or in a word of a script that's written with
// it. Even there it has to be alone, and only so many can be in one emoji or word,
// so that nothing can be spelled out with them.
package unseen

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	nonJoiner = '\u200c'
	joiner    = '\u200d'
	wordBreak = '\u200b' // with no width, between words written without spaces
	keycap    = '\u20e3'

	gone = -1 // in place of a character that was taken out: nothing joins to it

	mostInWord  = 3 // joiners and the like in one word
	leastInWord = 2 // letters between two breaks
	mostInEmoji = 3 // joiners in one emoji: a family of four has three
)

// Out is s without what doesn't show.
func Out(s string) string {
	s, _ = Count(s)
	return s
}

// Count is Out, and how many characters it took out.
func Count(s string) (string, int) {
	n := 0
	return Replace(s, func(rune) string { n++; return "" }), n
}

// Said is Out, saying at its end when something was taken out. What's shown to the
// user or given to an agent goes through this, so neither takes it for the whole.
func Said(s string) string {
	s, n := Count(s)
	return s + Note(n)
}

// Note is what Said puts after a text that had n characters taken out, "" for none.
func Note(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return " (1 hidden character taken out)"
	}
	return fmt.Sprintf(" (%d hidden characters taken out)", n)
}

// Replace is s with instead in place of each character that doesn't show. A space
// of an unusual width becomes a plain one, but for a few that names have in them.
// Escape sequences are the caller's to take out first: only the escape itself is
// one that doesn't show. What it leaves is just what Out does, and a second time
// changes nothing. It reads s once, however odd it is.
//
// A selector that gives an emoji the look it has anyway goes without instead being
// asked: keyboards add them, and nothing is lost.
func Replace(s string, instead func(r rune) string) string {
	if plain(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	var before rune // the character before r in s, 0 at the start, or gone
	spaced := false // whether the last one written is a space
	var base rune   // the emoji a joiner would join to the next, whatever its colour
	inWord, inEmoji := 0, 0
	sinceBreak := 0   // letters since the last break kept, or a space
	needless := false // whether base had a selector it didn't need
	for i := 0; i < len(s); {
		if n := flag(s[i:]); n > 0 {
			b.WriteString(s[i : i+n])
			i, before, base, spaced, inWord, inEmoji, sinceBreak = i+n, 0, 0, false, 0, 0, 0
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		next, n := utf8.DecodeRuneInString(s[i:])
		if n == 0 {
			next = 0
		}
		switch {
		case r == utf8.RuneError: // the byte itself could be a control
			b.WriteRune(r)
		case r == '\r' && next == '\n':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteRune(space(r, spaced))
			inWord, sinceBreak, before, base, spaced = 0, 0, r, 0, true
			continue
		case shows(r):
			b.WriteRune(r)
			if unicode.IsPunct(r) {
				inWord = 0
			}
			sinceBreak++
			if before != joiner && !modifier(r) {
				inEmoji = 0
			}
			if !modifier(r) {
				base, needless = r, false
			}
		case selects(before, r, next):
			b.WriteRune(r)
		case !needless && drawnSo(before, r): // people's keyboards add it, so it isn't one to tell anyone of
			needless = true
			continue
		case r == joiner && inEmoji < mostInEmoji && joins(base, next):
			b.WriteRune(r)
			inEmoji++
		case inWord < mostInWord && ofWord(before, r, next):
			b.WriteRune(r)
			inWord++
		case r == wordBreak && sinceBreak >= leastInWord && shows(next) && unicode.In(before, unspaced...) && unicode.In(next, unspaced...):
			b.WriteRune(r)
			inWord, sinceBreak = 0, 0
		default:
			b.WriteString(instead(r))
			before, base = gone, 0
			continue
		}
		before, spaced = r, false
	}
	return b.String()
}

// plain is whether s is ASCII with nothing to take out, as most text is.
func plain(s string) bool {
	for i := range len(s) {
		if c := s[i]; c >= 0x7f || c < 0x20 && c != '\n' && c != '\t' {
			return false
		}
	}
	return true
}

// blank are characters drawn as nothing that Unicode has as letters or symbols:
// the braille one with no dots, a note with no head, and fillers.
var blank = &unicode.RangeTable{
	R16: []unicode.Range16{{0x2800, 0x2800, 1}},
	R32: []unicode.Range32{{0x13441, 0x13442, 1}, {0x16fe4, 0x16fe4, 1}, {0x1d159, 0x1d159, 1}},
}

// shows is whether r is drawn as something by itself. Go's own list is older than
// some letters and emoji, and has none of the icons in fonts.
func shows(r rune) bool {
	switch {
	case r < 0x7f:
		return r >= ' '
	case unicode.In(r, blank, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector):
		return false
	case unicode.IsPrint(r), unicode.Is(unicode.Prepended_Concatenation_Mark, r): // the second go round a number in Arabic
		return true
	case r >= 0xe000 && r <= 0xf8ff, r >= 0xf0000 && r <= 0xf1fff: // icons
		return true
	}
	return newEmoji(r) || r >= 0x20000 && r <= 0x3fffd && r&0xfffe != 0xfffe // Chinese letters
}

// space is what the space r is written as: a line's end as one, and one that keeps
// words together, which are in the names of files and in French and Japanese, as it
// is when no other comes before it.
func space(r rune, spaced bool) rune {
	switch r {
	case ' ', '\n', '\t':
		return r
	case '\u2028', '\u2029':
		return '\n'
	case '\u00a0', '\u202f', '\u3000':
		if !spaced {
			return r
		}
	}
	return ' '
}

// flag is how many bytes at the start of s are the flag of England, Scotland or
// Wales, 0 for none. They're the only ones made with tags, which could spell
// anything else out too.
func flag(s string) int {
	if !strings.HasPrefix(s, "\U0001f3f4") {
		return 0
	}
	for _, f := range nations {
		if strings.HasPrefix(s, f) {
			return len(f)
		}
	}
	return 0
}

var nations = []string{tagged("gbeng"), tagged("gbsct"), tagged("gbwls")}

func tagged(s string) string {
	out := []rune{'\U0001f3f4'}
	for _, r := range s {
		out = append(out, 0xe0000+r)
	}
	return string(append(out, 0xe007f))
}

// selects is whether r picks how the character before it is drawn: as an emoji or
// as text, or in Mongolian in another shape.
func selects(before, r, next rune) bool {
	switch {
	case r == '\ufe0f' && (before >= '0' && before <= '9' || before == '#' || before == '*'):
		return next == keycap
	case r == '\ufe0f':
		return unicode.Is(emoji, before) && !unicode.Is(coloured, before)
	case r == '\ufe0e':
		return unicode.Is(coloured, before)
	case r >= '\u180b' && r <= '\u180d' || r == '\u180f':
		return unicode.Is(unicode.Mongolian, before) && unicode.IsLetter(before)
	}
	return false
}

// drawnSo is whether r picks for before what it's drawn as anyway.
func drawnSo(before, r rune) bool {
	switch r {
	case '\ufe0f':
		return unicode.Is(coloured, before) || newEmoji(before)
	case '\ufe0e':
		return unicode.Is(emoji, before)
	}
	return false
}

// modifier is whether r is a colour of skin.
func modifier(r rune) bool { return r >= 0x1f3fb && r <= 0x1f3ff }

// newEmoji is whether r is where Unicode puts new emoji.
func newEmoji(r rune) bool {
	return r >= 0x1fa70 && r <= 0x1faff || r >= 0x1f6d8 && r <= 0x1f6df || r >= 0x1f900 && r <= 0x1f9ff
}

// cursive are the scripts whose letters join, and stacked those whose letters
// stack up. unspaced put no spaces between words.
var (
	cursive = []*unicode.RangeTable{unicode.Arabic, unicode.Syriac, unicode.Mongolian, unicode.Nko}
	stacked = []*unicode.RangeTable{unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi, unicode.Gujarati, unicode.Oriya, unicode.Tamil,
		unicode.Telugu, unicode.Kannada, unicode.Malayalam, unicode.Sinhala, unicode.Khmer, unicode.Myanmar}
	unspaced = []*unicode.RangeTable{unicode.Khmer, unicode.Thai, unicode.Lao, unicode.Myanmar, unicode.Tibetan}
	joined   = append(append([]*unicode.RangeTable{}, cursive...), stacked...)
)

// viramas are the signs that take a letter's vowel off, where letters stack.
const viramas = "\u094d\u09cd\u0a4d\u0acd\u0b4d\u0bcd\u0c4d\u0ccd\u0d4d\u0dca\u1039\u17d2"

// ofWord is whether r is how the word it's in is written, between before and next.
func ofWord(before, r, next rune) bool {
	letter := func(r rune) bool { return shows(r) && unicode.In(r, unicode.L, unicode.M, unicode.Nd) }
	of := func(r rune, scripts []*unicode.RangeTable) bool {
		return unicode.In(r, scripts...) && unicode.In(r, unicode.L, unicode.M) && shows(r)
	}
	switch r {
	case nonJoiner:
		// One of the two can be of another script: a Persian ending on an English
		// word, or on a quote.
		return letter(before) && letter(next) && (of(before, joined) || of(next, joined)) ||
			unicode.In(before, unicode.Pe, unicode.Pf) && of(next, cursive)
	case joiner:
		if of(before, cursive) { // a letter as it is inside a word, though it's alone
			return next != 0 && shows(next) && next != ' '
		}
		return of(before, stacked) && (strings.ContainsRune(viramas, before) || next != 0 && strings.ContainsRune(viramas, next))
	case '\u180e': // before the last vowel of a word
		return unicode.Is(unicode.Mongolian, before) && unicode.Is(unicode.Mongolian, next) && letter(before) && letter(next)
	}
	return false
}
