// Package unseen is about characters that don't show. An agent reads them all the
// same, so others' words could say something to one that the user never sees.
//
// Everything that doesn't show is taken out but in the few places where it's known
// to change what's seen: in an emoji, or in a word of a script that's written with
// it. Even there it has to be alone, and only so many can be in one emoji or word.
// That leaves little room for a message, not none: which of two looks an emoji is
// given, or which kind of space is between two words, could still say yes or no.
package unseen

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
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
	mostMarks   = 4 // accents and strokes on one letter, which could be drawn over each other
)

// Out is s without terminal codes and what else doesn't show.
func Out(s string) string {
	s, _ = Text(s)
	return s
}

// Text is Out, and how many characters it took out.
func Text(s string) (string, int) {
	s, codes := Codes(s)
	s, n := Count(s)
	return s, codes + n
}

// Hidden is how many characters Said would say it took out of s, and at least 1 when
// it would change s at all: for what's refused or left as it is, and never changed.
func Hidden(s string) int {
	out, n := Text(s)
	if out != s {
		n = max(n, 1)
	}
	return n
}

// Through is what a check for secrets, take, leaves of s, whatever is hidden in it.
// It puts gone in place of a secret. One with something hidden in it can look like
// none, and be whole again once that's taken out. So take goes over s as it's seen
// too, and when that has a secret it's what's given, without what was hidden.
func Through(s, gone string, take func(string) string) string {
	seen := Seen(s)
	if seen == s {
		return take(s)
	}
	asIs, out := take(s), take(seen)
	switch {
	case out == seen:
		return asIs
	case asIs == s:
		return out
	}
	was := Seen(asIs)
	if was == out {
		return out
	}
	// Both found some, and not the same. take only ever joins lines, so with as many as
	// there were each is where it was, and is settled alone. With fewer there's no
	// telling which is which, and all go.
	lines, left, had := strings.Split(out, "\n"), strings.Split(was, "\n"), strings.Split(seen, "\n")
	known, raw := len(lines) == len(had) && len(left) == len(had), strings.Split(s, "\n")
	for i, l := range lines {
		switch {
		case known && (left[i] == l || left[i] == had[i]): // only what's in l went
		case known && l == had[i] && noCode(raw[i]): // a code that lost its start shows its words
			lines[i] = left[i]
		case strings.TrimSpace(l) != "":
			lines[i] = strings.Replace(l, strings.TrimSpace(l), gone, 1)
		}
	}
	return strings.Join(lines, "\n")
}

func noCode(s string) bool {
	out, _ := Codes(s)
	return out == s
}

// Seen is Out a line at a time, so a terminal code with no end takes only the rest of
// its line with it, and a line's end stays as it's written. It has as many lines as s:
// an unusual line break is a space in it.
func Seen(s string) string {
	if allSeen(s) {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l, back := strings.CutSuffix(l, "\r")
		if allSeen(l) {
			continue
		}
		if l = strings.ReplaceAll(Out(l), "\n", " "); back {
			l += "\r"
		}
		lines[i] = l
	}
	return strings.Join(lines, "\n")
}

// allSeen is whether s has only characters that are sure to show, for the texts there
// are most of. When it's false s may still have nothing hidden.
func allSeen(s string) bool {
	for _, r := range s {
		switch {
		case r == '\n', r == '\t', r >= ' ' && r <= '~':
		case r >= 0xa1 && r <= 0x24f && r != 0xad: // accents, and signs such as a pound's
		case r >= 0x2010 && r <= 0x2027: // dashes, quotes and dots
		case r >= 0x2190 && r <= 0x21ff: // arrows
		case r >= 0x2500 && r <= 0x27bf: // lines of boxes, ticks and other signs
		default:
			return false
		}
	}
	return true
}

// Typed is what the user typed, for keeping: without its control characters, which a
// terminal could act on, and what's blank at its ends. What doesn't show stays, as some
// languages and emoji are written with it, and it's cleaned as it's drawn. A no-break or
// full-width space stays too, even at the start, where a paragraph can have one. It's ""
// when there's nothing in it to see.
func Typed(s string) string {
	s = strings.Trim(noControls(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)), " \t\n")
	if strings.TrimSpace(Out(s)) == "" {
		return ""
	}
	return s
}

// Alike is whether two names look the same: in any case, whatever doesn't show, and
// with any run of spaces, of any kind, as one. An emoji is the same in either look,
// as keyboards differ in whether they ask for one.
func Alike(a, b string) bool { return strings.EqualFold(asSeen(a), asSeen(b)) }

func asSeen(s string) string {
	return strings.Join(strings.Fields(looks.Replace(Out(s))), " ")
}

// looks takes out what picks an emoji's look.
var looks = strings.NewReplacer("\ufe0e", "", "\ufe0f", "")

// IndexAlike is where want is among n names: the first that's it but for its case and
// the blanks round it, else the first that looks like it. It's -1 when none does.
func IndexAlike(n int, name func(int) string, want string) int {
	like := -1
	for i := range n {
		if strings.EqualFold(strings.TrimSpace(name(i)), strings.TrimSpace(want)) {
			return i
		}
		if like < 0 && Alike(name(i), want) {
			like = i
		}
	}
	return like
}

// TypedLine is Typed on one line.
func TypedLine(s string) string { return Typed(OnOneLine(s)) }

// OnOneLine is s, for going in beside what's typed already: its lines joined with a
// space, its tabs as spaces, and no control characters.
func OnOneLine(s string) string {
	return noControls(strings.ReplaceAll(lineBreak.ReplaceAllString(s, " "), "\t", " "))
}

// lineBreak is where a line ends, with what's blank on either side.
var lineBreak = regexp.MustCompile(`[ \t]*[\n\r\v\f\x{85}\x{2028}\x{2029}][ \t\n\r\v\f\x{85}\x{2028}\x{2029}]*`)

func noControls(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// First says what the first thing is that Out would change in s and where, for a
// refusal: who wrote it can't see it either. It's "" when there's nothing.
func First(s string) string { return Where(s, Out(s)) }

// Where is First for s cleaned to be said.
func Where(s, said string) string {
	i := 0
	for i < len(s) {
		r, n := utf8.DecodeRuneInString(s[i:])
		if q, m := utf8.DecodeRuneInString(said[min(i, len(said)):]); q != r || m != n {
			break
		}
		i += n
	}
	if i == len(s) {
		return ""
	}
	r, n := utf8.DecodeRuneInString(s[i:])
	what := fmt.Sprintf("%U", r)
	switch {
	case r == '\x1b':
		what = "a terminal code"
	case r == '\r':
		what = "a return"
	case r == utf8.RuneError && n == 1:
		what = "a byte that isn't text"
	case r == '\u2028', r == '\u2029':
		what = "an unusual line break, " + what
	case unicode.IsSpace(r):
		what = "an unusual space, " + what
	}
	line := strings.Count(s[:i], "\n") + 1
	before := []rune(s[strings.LastIndexByte(s[:i], '\n')+1 : i])
	if len(before) == 0 {
		return fmt.Sprintf("%s at the start of line %d", what, line)
	}
	const most = 20
	return fmt.Sprintf("%s on line %d, after %q", what, line, string(before[max(len(before)-most, 0):]))
}

// Count is s without the characters that don't show, and how many there were. An
// unusual space made a plain one counts too, as a path with one is another path
// without it. Of a terminal code only the escape goes, so the rest is seen.
func Count(s string) (string, int) {
	n := 0
	return replace(s, func(rune) string { n++; return "" }, func() { n++ }), n
}

// Wordless is the terminal codes with no words in them: they colour what's after
// them, move the cursor, clear the screen or pick a set of letters.
var Wordless = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|[()][0-9A-Z]|[78=>])`)

// Codes is s without its terminal codes, and how many characters were in them, as a
// terminal shows none of the words in one. Wordless ones don't count: programs'
// output is full of them.
func Codes(s string) (string, int) {
	if !strings.Contains(s, "\x1b") && utf8.ValidString(s) {
		return s, 0
	}
	out := ansi.Strip(s)
	n := utf8.RuneCountInString(s) - utf8.RuneCountInString(out)
	for _, c := range Wordless.FindAllString(s, -1) {
		n -= len(c)
	}
	return out, max(n, 0)
}

// Said is Out, saying at its end when something was taken out. What's shown to the
// user or given to an agent goes through this, so neither takes it for the whole.
func Said(s string) string { return With(Text(s)) }

// SaidBut is Said, leaving each of own in it as it is: the user's words among
// others', which are never changed.
func SaidBut(s string, own ...string) string {
	own = slices.DeleteFunc(slices.Clone(own), func(w string) bool { return w == "" || Out(w) == w })
	// The longest first, as one can be part of another.
	slices.SortStableFunc(own, func(a, b string) int { return len(b) - len(a) })
	return With(textBut(s, own))
}

func textBut(s string, own []string) (string, int) {
	for i, words := range own {
		if before, after, ok := strings.Cut(s, words); ok {
			before, n := textBut(before, own[i+1:])
			after, m := textBut(after, own[i:])
			return before + words + after, n + m
		}
	}
	return Text(s)
}

// With is s with the note that n characters were taken out of it. After a block of
// code it's a paragraph of its own, or the block wouldn't end.
func With(s string, n int) string {
	if end := strings.TrimRight(s, " \n"); n > 0 && (strings.HasSuffix(end, "```") || strings.HasSuffix(end, "~~~")) {
		return end + "\n\n" + Note(n)[1:]
	}
	return s + Note(n)
}

// Unnoted is s without the notes Said puts in: words copied from a text that had
// one, to find in the text itself.
func Unnoted(s string) string { return note.ReplaceAllString(s, "") }

var note = regexp.MustCompile(`\s*\(\d+ hidden characters? taken out\)`)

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
// Terminal codes are the caller's to take out first (see Codes): only the escape
// itself is one that doesn't show. What it leaves is just what Count does, and a
// second time changes nothing. It reads s once, however odd it is.
//
// A selector that gives an emoji the look it has anyway stays: keyboards add them,
// and a file's name may have one.
func Replace(s string, instead func(r rune) string) string { return replace(s, instead, func() {}) }

// Marked is s with mark in place of each character that doesn't show, and every
// other one as it is, so each stays in its place: for drawing words being edited.
func Marked(s []rune, mark rune) []rune {
	if !slices.ContainsFunc(s, func(r rune) bool { return r >= 0x7f }) {
		return s // as most lines are, and controls are left too
	}
	out := []rune(replace(string(s), func(rune) string { return string(mark) }, func() {}))
	if len(out) != len(s) {
		return s // it isn't text
	}
	for i, r := range out {
		if r != mark || unicode.IsControl(s[i]) {
			out[i] = s[i]
		}
	}
	return out
}

// replace is Replace, calling odd for each space it writes as another.
func replace(s string, instead func(r rune) string, odd func()) string {
	if plain(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	var before rune // the character before r in s, 0 at the start, or gone
	var spaced rune // the last one written when it's a space, or 0
	var base rune   // the emoji a joiner would join to the next, whatever its colour
	inWord, inEmoji := 0, 0
	sinceBreak := 0   // letters since the last break kept, or a space
	needless := false // whether base had a selector it didn't need
	var under rune    // the last character that accents go on, 0 for none
	marks := 0        // accents and strokes on it
	for i := 0; i < len(s); {
		if n := flag(s[i:]); n > 0 {
			b.WriteString(s[i : i+n])
			i, before, base, spaced, inWord, inEmoji, sinceBreak, under, marks = i+n, 0, 0, 0, 0, 0, 0, 0, 0
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		next, n := utf8.DecodeRuneInString(s[i:])
		if n == 0 {
			next = 0
		} else if !fits(r, under, next, marks) {
			next = gone // it will be
		}
		switch {
		case r == utf8.RuneError: // the byte itself could be a control
			b.WriteRune(r)
		case r == '\r' && next == '\n':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			as := space(r, spaced)
			if as != r && r != '\r' { // which was a line's end once
				odd()
			}
			b.WriteRune(as)
			inWord, sinceBreak, under, marks, before, base, spaced = 0, 0, 0, 0, r, 0, as
			continue
		case shows(r) && fits(before, under, r, marks):
			if anyones(r) {
				marks++
			} else {
				under, marks = r, 0
			}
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
		case !needless && selects(before, r, next):
			b.WriteRune(r)
		case inWord < mostInWord && shapes(before, r):
			b.WriteRune(r)
			inWord++
		case !needless && drawnSo(before, r): // people's keyboards add it
			b.WriteRune(r)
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
		before, spaced = r, 0
	}
	return b.String()
}

// plain is whether every character of s shows whatever is beside it, or is an ordinary space, as most
// text is.
func plain(s string) bool {
	for _, r := range s {
		if r < 0x7f && (r >= ' ' || r == '\n' || r == '\t') {
			continue
		}
		if r == utf8.RuneError || !shows(r) || unicode.IsSpace(r) || !fits(0, 0, r, mostMarks) {
			return false
		}
	}
	return true
}

// blank are characters drawn as nothing that Unicode has as letters or symbols:
// the braille one with no dots, a joiner in Tifinagh, a note with no head, and
// fillers.
var blank = &unicode.RangeTable{
	R16: []unicode.Range16{{0x2800, 0x2800, 1}, {0x2d7f, 0x2d7f, 1}, {0xfffc, 0xfffc, 1}},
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
	case r >= 0xe000 && r <= 0xf8ff, r >= 0xf0000 && r <= 0xf1fff, r >= 0x1cc00 && r <= 0x1ceb3: // icons, and pieces of pictures terminals draw
		return true
	}
	return newEmoji(r) || unicode.Is(newer, r) || r >= 0x20000 && r <= 0x3fffd && r&0xfffe != 0xfffe // Chinese letters
}

// newer are letters and signs that Unicode has had since Go's own list.
var newer = &unicode.RangeTable{
	R16: []unicode.Range16{{0x897, 0x897, 1}, {0x1c89, 0x1c8a, 1}, {0x20c1, 0x20c1, 1}, {0x2427, 0x2429, 1}, {0x2ffc, 0x2fff, 1},
		{0x31e4, 0x31e5, 1}, {0x31ef, 0x31ef, 1}, {0xa7cb, 0xa7cd, 1}, {0xa7da, 0xa7dc, 1}},
	R32: []unicode.Range32{{0x10d40, 0x10d65, 1}, {0x1f8b2, 0x1f8bb, 1}, {0x1fbcb, 0x1fbef, 1}},
}

// anyones is whether r is an accent or a stroke that goes on any script's letters.
func anyones(r rune) bool {
	return r >= 0x300 && unicode.Is(unicode.Inherited, r) && unicode.Is(unicode.M, r)
}

// changers are marks drawn only as a change to a character of their own script: the
// first is where they are, the last what has to be before them.
var changers = []struct {
	from, to rune
	script   *unicode.RangeTable
}{
	{0x1039, 0x1039, unicode.Myanmar}, {0x17d2, 0x17d2, unicode.Khmer}, {0x1a60, 0x1a60, unicode.Tai_Tham}, {0x1bab, 0x1bab, unicode.Sundanese},
	{0xaaf6, 0xaaf6, unicode.Meetei_Mayek}, {0x10a3f, 0x10a3f, unicode.Kharoshthi}, {0x1107f, 0x1107f, unicode.Brahmi},
	{0x11133, 0x11133, unicode.Chakma}, {0x1193e, 0x1193e, unicode.Dives_Akuru}, {0x11a47, 0x11a47, unicode.Zanabazar_Square},
	{0x11a99, 0x11a99, unicode.Soyombo}, {0x11d45, 0x11d45, unicode.Masaram_Gondi}, {0x11d97, 0x11d97, unicode.Gunjala_Gondi},
	{0x11f42, 0x11f42, unicode.Kawi}, {0x13440, 0x13440, unicode.Egyptian_Hieroglyphs}, {0x13447, 0x13455, unicode.Egyptian_Hieroglyphs},
	{0x1bc9d, 0x1bc9d, unicode.Duployan}, {0x1da9b, 0x1da9f, unicode.SignWriting}, {0x1daa1, 0x1daaf, unicode.SignWriting},
}

// fits is whether r shows after before, on under with its marks: one drawn
// only with its own script's letters can be spelled with on any other's, and so can
// a pile of accents, or one on a block that covers it.
func fits(before, under, r rune, marks int) bool {
	if r < 0x300 {
		return true
	}
	if anyones(r) {
		return marks < mostMarks && (under < 0x2580 || under > 0x259f)
	}
	for _, c := range changers {
		if r >= c.from && r <= c.to {
			return before > 0 && unicode.Is(c.script, before) && (before < c.from || before > c.to)
		}
	}
	return true
}

// space is what the space r is written as: a line's end as one, and one that keeps
// words together, which are in the names of files and in French and Japanese, as it
// is when no other kind comes before it on its line. Trees of folders have two
// together, and Japanese and Chinese start a paragraph with them. last is the space
// written just before it, 0 for none.
func space(r, last rune) rune {
	switch r {
	case ' ', '\n', '\t':
		return r
	case '\u2028', '\u2029':
		return '\n'
	case '\u00a0', '\u202f', '\u3000':
		if last == 0 || last == '\n' || last == r {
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
// as text.
func selects(before, r, next rune) bool {
	switch {
	case r == '\ufe0f' && (before >= '0' && before <= '9' || before == '#' || before == '*'):
		return next == keycap
	case r == '\ufe0f':
		return unicode.Is(emoji, before) && !unicode.Is(coloured, before)
	case r == '\ufe0e':
		return unicode.Is(coloured, before) && before < 0x1f900 // the later ones have no other look
	}
	return false
}

// shapes is whether r picks another shape for the Mongolian letter before it.
func shapes(before, r rune) bool {
	return (r >= '\u180b' && r <= '\u180d' || r == '\u180f') && unicode.Is(unicode.Mongolian, before) && unicode.IsLetter(before)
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
)

// viramas are the signs that take a letter's vowel off, where letters stack.
const viramas = "\u094d\u09cd\u0a4d\u0acd\u0b4d\u0bcd\u0c4d\u0ccd\u0d4d\u0dca\u1039\u17d2"

// shifters are the Khmer signs that change shape beside a vowel.
const shifters = "\u17c9\u17ca"

// lastOnly are the Arabic letters that never join to the next.
const lastOnly = "\u0621\u0622\u0623\u0624\u0625\u0627\u0629\u062f\u0630\u0631\u0632\u0648\u0671\u0688\u0691\u0698\u06c0\u06c3\u06d5"

// ofWord is whether r is how the word it's in is written, between before and next.
func ofWord(before, r, next rune) bool {
	letter := func(r rune) bool { return shows(r) && unicode.In(r, unicode.L, unicode.M, unicode.Nd) }
	of := func(r rune, scripts []*unicode.RangeTable) bool {
		return unicode.In(r, scripts...) && unicode.In(r, unicode.L, unicode.M) && shows(r)
	}
	switch r {
	case nonJoiner:
		if of(before, stacked) { // it stops two letters stacking, and shows the sign at a word's end
			return strings.ContainsRune(viramas, before) || strings.ContainsRune(shifters, next) ||
				before == '\u09b0' && next == '\u09cd' // Bengali's other way to join an r to what's after it
		}
		// One of the two can be of another script: a Persian ending on an English
		// word, or on a quote.
		return letter(before) && letter(next) && (of(before, cursive) || of(next, cursive)) ||
			(before == '"' || unicode.In(before, unicode.Pe, unicode.Pf)) && of(next, cursive)
	case joiner:
		if of(before, cursive) { // a letter as it is inside a word, though it's alone
			if before == '\u0647' && (next == 0 || unicode.IsSpace(next)) {
				return true // "Hijri", after a year
			}
			return !strings.ContainsRune(lastOnly, before) && next != 0 && shows(next) && next != ' ' && !of(next, cursive)
		}
		return of(before, stacked) && (strings.ContainsRune(viramas, before) || next != 0 && strings.ContainsRune(viramas, next))
	case '\u180e': // before the last vowel of a word
		return unicode.Is(unicode.Mongolian, before) && unicode.Is(unicode.Mongolian, next) && letter(before) && letter(next)
	}
	return false
}
