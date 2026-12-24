// Package grab finds what can be taken off a screen by its letter: links,
// files, branches, commits and commands. It goes by the text alone, and never
// looks at the disk.
package grab

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/linkscan"
)

// Kind says what a thing is.
type Kind string

const (
	Link    Kind = "link"
	File    Kind = "file"
	Branch  Kind = "branch"
	Commit  Kind = "commit"
	Command Kind = "command"
)

// Row is one row of a screen as text. Wrapped is whether it fills the width,
// so what it says may run on into the next.
type Row struct {
	Text    string
	Wrapped bool
}

// Screen is what's looked through.
type Screen struct {
	Rows []Row
	Cols int
	// Agent is whether an agent such as Claude draws it, and not a shell.
	Agent bool
	// Branches are names known to be branches.
	Branches []string
}

// Part is the cells of a row a thing takes, from From up to To.
type Part struct{ Row, From, To int }

// Thing is one thing to take. Text is what's in its Parts, joined, with a space
// where an agent broke a command between words.
type Thing struct {
	Kind  Kind
	Text  string
	Parts []Part
}

// Things is everything recognised, in reading order. None overlaps another.
func (s Screen) Things() []Thing {
	var out []Thing
	s.Rows = slices.Clone(s.Rows)
	for i := range s.Rows { // Claude has a space that doesn't break after its marks
		s.Rows[i].Text = strings.ReplaceAll(s.Rows[i].Text, "\u00a0", " ")
	}
	lines := s.lines()
	commands := s.commands(lines)
	for i, l := range lines {
		f := finder{text: l.text, rest: []byte(l.text)}
		if c := commands[i]; c.end > c.start {
			f.take(Command, c.start, c.end)
		}
		f.links()
		f.files()
		f.branches(s.Branches)
		f.commits()
		slices.SortStableFunc(f.found, func(a, b hit) int { return a.start - b.start })
		for _, h := range f.found {
			out = append(out, Thing{Kind: h.kind, Text: l.text[h.start:h.end], Parts: s.parts(l, h.start, h.end)})
		}
	}
	return out
}

// line is rows joined where one runs on into the next.
type line struct {
	text string
	segs []seg
	// unsure is a command of an agent's that goes on over several rows in a way
	// that can't be joined for certain.
	unsure bool
}

// seg is a row's part of a line: the row's n bytes from byte from on, which are
// at byte at of the line's.
type seg struct{ row, from, at, n int }

func (s Screen) lines() []line {
	var out []line
	for i := 0; i < len(s.Rows); i++ {
		l := line{text: s.Rows[i].Text, segs: []seg{{row: i, n: len(s.Rows[i].Text)}}}
		if s.Agent && toolRow.MatchString(l.text) {
			i = s.joinCommand(&l, i)
			out = append(out, l)
			continue
		}
		for ; i+1 < len(s.Rows); i++ {
			from, on := s.runsOn(i)
			if !on {
				break
			}
			l.add(s.Rows[i+1].Text, i+1, from)
		}
		out = append(out, l)
	}
	return out
}

// add puts row's text from byte from on at the end of l.
func (l *line) add(text string, row, from int) {
	l.segs = append(l.segs, seg{row: row, from: from, at: len(l.text), n: len(text) - from})
	l.text += text[from:]
}

// joinCommand joins to l, row i, the rows its command goes on over, and gives
// the last of them. Claude breaks one between words, leaves out the space there
// and indents the rest. The next word would have fitted before a break that's
// the command's own, and then it's left unsure.
func (s Screen) joinCommand(l *line, i int) int {
	for ; i+1 < len(s.Rows); i++ {
		row, next := s.Rows[i].Text, s.Rows[i+1].Text
		rest := strings.TrimLeft(next, " ")
		indent := len(next) - len(rest)
		words, after := strings.Fields(row), strings.Fields(rest)
		if len(after) == 0 || indent < 4 || strings.HasPrefix(rest, "⎿") {
			break
		}
		last, first := ansi.StringWidth(words[len(words)-1]), ansi.StringWidth(after[0])
		fits := ansi.StringWidth(row)+1+first <= s.Cols
		// A word too long for a row is broken inside, with no space to put back.
		inside := ansi.StringWidth(row) >= s.Cols-agentMargin && last+first > s.Cols-agentMargin-indent
		if fits || inside {
			l.unsure = true
			break
		}
		l.text += " "
		l.add(next, i+1, indent)
	}
	return i
}

// agentMargin is how far short of the edge an agent may break a long link. It
// indents the rest.
const agentMargin = 6

var (
	linkToEnd  = regexp.MustCompile("https?://[^\\s<>\"'`]+$")
	linkGoesOn = regexp.MustCompile(`^[\w/?=&%#~+][^\s]*`)
	listNumber = regexp.MustCompile(`^\d+[.)]$`)
)

// runsOn reports whether row i runs on into the next, and from which byte of
// that one.
func (s Screen) runsOn(i int) (from int, on bool) {
	row, next := s.Rows[i], s.Rows[i+1].Text
	if s.Agent && ansi.StringWidth(row.Text) >= s.Cols-agentMargin && linkToEnd.MatchString(row.Text) {
		rest := strings.TrimLeft(next, " ")
		word := linkGoesOn.FindString(rest)
		if strings.ContainsAny(strings.TrimRight(word, ".,:;"), "/?=&%#_.-0123456789") &&
			!strings.Contains(word, "://") && !listNumber.MatchString(word) && !linkEnds(row.Text, word) {
			return len(next) - len(rest), true
		}
	}
	if !row.Wrapped || next == "" {
		return 0, false
	}
	// A rule or the side of a box fills the width by itself.
	last, _ := utf8.DecodeLastRuneInString(row.Text)
	return 0, last < 0x2500 || last > 0x259f
}

// linkEnds reports whether the link at the end of text stops there, with word
// next: a sentence or a bracket does.
func linkEnds(text, word string) bool {
	link := linkToEnd.FindString(text)
	if strings.HasSuffix(link, "?") && strings.Contains(word, "=") {
		return false
	}
	return strings.ContainsAny(link[len(link)-1:], ".,:;!?") || strings.Count(link, ")") > strings.Count(link, "(")
}

// parts is the cells bytes start to end of l take.
func (s Screen) parts(l line, start, end int) []Part {
	var out []Part
	for _, sg := range l.segs {
		a, b := max(start, sg.at), min(end, sg.at+sg.n)
		if a >= b {
			continue
		}
		text := s.Rows[sg.row].Text
		at := func(n int) int { return ansi.StringWidth(text[:sg.from+n-sg.at]) }
		out = append(out, Part{Row: sg.row, From: at(a), To: at(b)})
	}
	return out
}

// hit is something found: bytes start to end of a line.
type hit struct {
	kind       Kind
	start, end int
}

// finder looks through one line. rest is its text with what's been found
// blanked out, so nothing is found inside something else.
type finder struct {
	text  string
	rest  []byte
	found []hit
}

const cutShort = "…"

// take has bytes start to end as a thing. One that has been cut short isn't
// offered, nor anything in it, as what's copied would be wrong.
func (f *finder) take(kind Kind, start, end int) {
	if start >= end {
		return
	}
	for i := start; i < end; i++ {
		f.rest[i] = ' '
	}
	if strings.Contains(f.text[start:end], cutShort) || strings.HasSuffix(f.text[:start], cutShort) || strings.HasPrefix(f.text[end:], cutShort) {
		return
	}
	f.found = append(f.found, hit{kind, start, end})
}

// startsAt reports whether a thing can start at byte n: what's before it isn't
// a letter, a digit or one of joins.
func (f *finder) startsAt(n int, joins string) bool {
	r, _ := utf8.DecodeLastRuneInString(f.text[:n])
	return !partOf(r, joins)
}

// rootAt reports whether a full path can start at byte n. After anything else
// it's the end of a longer one: src/*/form.ts, app/[id]/page.tsx.
func (f *finder) rootAt(n int) bool {
	r, _ := utf8.DecodeLastRuneInString(f.text[:n])
	return n == 0 || strings.ContainsRune(" \"'`“‘([{<=,;|", r)
}

// endsAt reports the same of what's after byte n, for a thing to end there. A
// full stop ends a sentence unless a word follows it at once.
func (f *finder) endsAt(n int, joins string) bool {
	r, _ := utf8.DecodeRuneInString(f.text[n:])
	return !partOf(r, joins) && !goesOn.MatchString(f.text[n:])
}

func partOf(r rune, joins string) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || strings.ContainsRune(joins, r))
}

var localRe = regexp.MustCompile("(?:localhost|127\\.0\\.0\\.1|0\\.0\\.0\\.0):\\d+(?:/[^\\s<>\"'`]*)?")

func (f *finder) links() {
	for _, l := range linkscan.Spans(string(f.rest)) {
		if l.Link.Kind != linkscan.File {
			f.take(Link, l.Start, l.End)
		}
	}
	for _, m := range localRe.FindAllIndex(f.rest, -1) {
		end := m[0] + len(strings.TrimRight(f.text[m[0]:m[1]], ".,:;!?*)]"))
		if f.startsAt(m[0], "-./") {
			f.take(Link, m[0], end)
		}
	}
}

var (
	// rootedRe is a full path, which needs no ending.
	rootedRe = regexp.MustCompile(`(?:~|/[\w.@+-]+)(?:/[\w.@+-]+)+/?(?::\d+(?::\d+)?)?`)
	// nameRe is a file's name with no folder, known by its ending.
	nameRe = regexp.MustCompile(`[\w@+-][\w.@+-]*\.(?:bash|cjs|conf|cpp|css|csv|diff|env|gif|go|gradle|graphql|h|hcl|hpp|html|ini|java|jpg|js|json|jsonl|jsx|kt|lock|log|lua|md|mjs|mod|patch|pdf|php|plist|png|proto|py|rb|rs|scss|sh|sql|sum|svelte|svg|swift|tf|tfvars|toml|ts|tsx|txt|vue|xml|yaml|yml|zsh)\b(?::\d+(?::\d+)?)?|(?:Makefile|Dockerfile|\.env|\.gitignore)\b`)
	// library is a name that ends as a file's does: Node.js.
	library = regexp.MustCompile(`^[A-Z][a-z]+\.js$`)
	goesOn  = regexp.MustCompile(`^\.\w`)
)

func (f *finder) files() {
	for _, l := range linkscan.Spans(string(f.rest)) {
		start := l.Start
		if l.Link.Kind != linkscan.File || !f.startsAt(start, "$}") || f.text[start] == '/' && !f.rootAt(start) {
			continue
		}
		if diffSide.MatchString(f.text) && start+2 < l.End && sideName.MatchString(f.text[start:l.End]) {
			start += 2 // git's own a/ or b/
		}
		f.take(File, start, l.End)
	}
	for _, m := range rootedRe.FindAllIndex(f.rest, -1) {
		end := m[0] + len(strings.TrimRight(f.text[m[0]:m[1]], "."))
		if f.rootAt(m[0]) {
			f.take(File, m[0], end)
		}
	}
	for _, m := range nameRe.FindAllIndex(f.rest, -1) {
		name := f.text[m[0]:m[1]]
		if f.startsAt(m[0], "/.:~$}@+-") && f.endsAt(m[1], "/@+-(") && !library.MatchString(name) {
			f.take(File, m[0], m[1])
		}
	}
}

var (
	diffSide = regexp.MustCompile(`^\s*(?:diff --git a/|--- a/|\+\+\+ b/)`)
	sideName = regexp.MustCompile(`^[ab]/`)
)

const branchName = `([\w][\w./+#@-]*)`

var (
	// saidRe is what only ever has a branch's name in it.
	saidRe = []*regexp.Regexp{
		regexp.MustCompile(`^\s*On branch ` + branchName),
		regexp.MustCompile(`\bgit:\(` + branchName + `\)`),
		regexp.MustCompile(`^\s*\[` + branchName + `(?: \(root-commit\))? [0-9a-f]{7,40}\]`),
		regexp.MustCompile(`\(HEAD -> ` + branchName),
		regexp.MustCompile("\\bbranch ['\"`]" + branchName + "['\"`]"),
	}
	// likelyRe has one when it looks like a name and not a word.
	likelyRe = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bbranch(?: called| named| is)? ` + branchName),
		regexp.MustCompile(`((?:origin|upstream)/[\w][\w./+#@-]*)`),
		regexp.MustCompile(`((?:feature|feat|fix|bugfix|hotfix|chore|refactor|release|perf|wip|spike|revert|dependabot|renovate|claude|codex)/[\w][\w./+#@-]*)`),
	}
	// wordPair is two kinds of work with a slash between them, not a branch.
	wordPair = regexp.MustCompile(`^(?:feature|feat|fix|chore|refactor|release|perf|claude|codex)/(?:feature|feat|fix|chore|refactor|release|perf|claude|codex)$`)
	hexRe    = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
)

// branchJoins are what a branch's name can have in it, so it isn't one on its
// own with any of them beside it.
const branchJoins = "/-.@~"

func (f *finder) branches(known []string) {
	each := func(res []*regexp.Regexp, sure bool) {
		for _, re := range res {
			for _, m := range re.FindAllSubmatchIndex(f.rest, -1) {
				start := m[2]
				name := strings.TrimRight(f.text[start:m[3]], "./")
				if !sure && (!likelyName(name) || wordPair.MatchString(name) || !f.startsAt(start, branchJoins)) {
					continue
				}
				f.take(Branch, start, start+len(name))
			}
		}
	}
	each(saidRe, true)
	each(likelyRe, false)
	for _, name := range known {
		if !likelyName(name) || hexRe.MatchString(name) {
			continue // "main" is too often a word, and a hash is a commit
		}
		for from := 0; ; {
			i := strings.Index(string(f.rest[from:]), name)
			if i < 0 {
				break
			}
			start := from + i
			from = start + len(name)
			if f.startsAt(start, branchJoins) && f.endsAt(from, "/-@~") {
				f.take(Branch, start, from)
			}
		}
	}
}

// likelyName reports whether name is more likely a branch's than a word.
func likelyName(name string) bool {
	return strings.ContainsAny(name, "-/_0123456789") && strings.ContainsFunc(name, unicode.IsLetter)
}

var (
	commitRe = regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
	blobs    = regexp.MustCompile(`^\s*index [0-9a-f]+\.\.`) // of files, in a diff
)

func (f *finder) commits() {
	if blobs.MatchString(f.text) {
		return
	}
	for _, m := range commitRe.FindAllIndex(f.rest, -1) {
		text, before := f.text[m[0]:m[1]], f.text[:m[0]]
		said := strings.HasSuffix(strings.ToLower(before), "commit ")
		if !said && (!strings.ContainsAny(text, "0123456789") || !strings.ContainsAny(text, "abcdef")) {
			continue // a number, or a word
		}
		const joins = "-/#=@+%~"
		if !f.startsAt(m[0], joins) || !f.endsAt(m[1], joins) ||
			strings.HasSuffix(before, ".") && !strings.HasSuffix(before, "..") {
			continue // part of something longer, or a colour
		}
		f.take(Commit, m[0], m[1])
	}
}
