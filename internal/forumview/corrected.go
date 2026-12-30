package forumview

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/timetext"
	"github.com/AaronMachin/inout/internal/work"
)

// A post its author has corrected shows its old line struck out, whole or only
// the words that were wrong, with the correction under it. The correction has no
// row of its own.

// strikeOn and strikeOff strike what's between them out, and change nothing else
// about how it's drawn.
const strikeOn, strikeOff = "\x1b[9m", "\x1b[29m"

// toldMost is the most corrections the open post lists.
const toldMost = 3

// fixed is the forum's corrections, found again when there are more posts.
func (m *Model) fixed() work.Fixes {
	if m.fixesOf != len(m.posts) {
		m.fixes, m.fixesOf = work.FixesOf(m.posts), len(m.posts)
		m.also = map[string][]int{}
		for _, c := range m.fixes.All() {
			id := m.shownAs(c.ID)
			m.also[id] = append(m.also[id], m.at[c.ID])
		}
	}
	return m.fixes
}

// shownAs is the id of the post whose row id shows in: its own, or for a
// correction that of the post it began with.
func (m *Model) shownAs(id string) string {
	f := m.fixed()
	for p, ok := f.Post(id); ok && f.Corrects(p); p, ok = f.Post(id) {
		id = p.Corrects
	}
	return id
}

// struck is headline lines with what was corrected struck out.
func (m *Model) struck(id string, lines []string) []string {
	f := m.fixed()
	if !f.Any() {
		return lines
	}
	if f.TakenBack(id) {
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = strikeOn + l + strikeOff
		}
		return out
	}
	for _, words := range f.WrongIn(id) {
		lines = strike(lines, words)
	}
	return lines
}

// strike is lines with the first place they say words struck out, over a line
// end too.
func strike(lines []string, words string) []string {
	solid := func(s string) string { // wrapping takes spaces out
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, ansi.Strip(s))
	}
	words = solid(words)
	before, _, ok := strings.Cut(solid(strings.Join(lines, "")), words)
	if !ok || words == "" {
		return lines
	}
	from := len([]rune(before))
	to := from + len([]rune(words))
	out, n := make([]string, len(lines)), 0
	for i, l := range lines {
		if strings.Contains(l, "\x1b") { // has words struck out already
			out[i] = l
			n += len([]rune(solid(l)))
			continue
		}
		var b strings.Builder
		on := false
		for _, r := range l {
			space := unicode.IsSpace(r)
			if !space && n == from && !on {
				b.WriteString(strikeOn)
				on = true
			} else if !on && !space && n > from && n < to {
				b.WriteString(strikeOn) // it began on a line above
				on = true
			}
			b.WriteRune(r)
			if !space {
				n++
			}
			if on && n == to {
				b.WriteString(strikeOff)
				on = false
			}
		}
		if on {
			b.WriteString(strikeOff)
		}
		out[i] = b.String()
	}
	return out
}

// correctionRows is what goes under post id's headline for each correction that
// stands: the lines, and the label each starts with.
func (m *Model) correctionRows(id string) (lines, labels []string) {
	for _, c := range m.fixed().Standing(id) {
		label, w := "Corrected "+m.moment(c.At), m.saidWidth()
		if saw := ", after you saw it"; c.UserSaw && len(label+saw)+2 <= w-16 {
			label += saw
		}
		label += ": "
		said := m.headline(m.at[c.ID])
		if ansi.StringWidth(label) > w-16 { // no room beside it
			for _, l := range strings.Split(ansi.Wrap(strings.TrimSpace(label), w, ""), "\n") {
				lines, labels = append(lines, ""), append(labels, l)
			}
			label = ""
		}
		// The label's spaces mustn't be where the line breaks.
		hold := strings.Repeat("_", ansi.StringWidth(label))
		wrapped := strings.Split(ansi.Wrap(hold+said, w, ""), "\n")
		if len(wrapped) > headRows {
			wrapped = wrapped[:headRows]
			wrapped[headRows-1] = ansi.Truncate(wrapped[headRows-1]+"…", w, "…")
		}
		for i, l := range wrapped {
			if i == 0 {
				lines, labels = append(lines, strings.TrimPrefix(l, hold)), append(labels, label)
			} else {
				lines, labels = append(lines, l), append(labels, "")
			}
		}
	}
	return lines, labels
}

// strikeText is the markdown text of post id with the words that were wrong
// struck out where they're plainly in a line of it, and not in code.
func (m *Model) strikeText(id, text string) string {
	for _, words := range m.fixed().WrongIn(id) {
		lines := strings.Split(text, "\n")
		fenced := false
		for i, l := range lines {
			in := strings.TrimSpace(l)
			if strings.HasPrefix(in, "```") || strings.HasPrefix(in, "~~~") {
				fenced = !fenced
				continue
			}
			before, after, ok := strings.Cut(l, words)
			if fenced || !ok || strings.Count(before, "`")%2 == 1 || strings.ContainsAny(words, "`~") {
				continue
			}
			lines[i] = before + "~~" + words + "~~" + after
			break
		}
		text = strings.Join(lines, "\n")
	}
	return text
}

// correctionFacts adds what the open post p says of its corrections: each that
// stands, and who has been told of it.
func (m *Model) correctionFacts(p *work.Post, fact func(label, said string, to link)) {
	standing := m.fixed().Standing(p.ID)
	for _, c := range standing[max(len(standing)-toldMost, 0):] {
		said := m.headline(m.at[c.ID])
		if c.Wrong != "" {
			said = strikeOn + clean(c.Wrong) + strikeOff + "  " + said
		}
		when := "corrected " + timetext.Time(time.Unix(c.At, 0).In(m.now().Location()))
		if c.UserSaw {
			when += ", after you saw it"
		}
		fact(when+":", said, link{post: c.ID})
		m.toldFacts(c.ID, fact)
	}
}

// toldFacts adds who read a post before correction id, and whether each has been
// told.
func (m *Model) toldFacts(id string, fact func(label, said string, to link)) {
	told := m.told[id]
	if len(told.Told) > 0 {
		fact("✓ told", clean(strings.Join(told.Told, ", ")), link{})
	}
	if len(told.Waiting) > 0 {
		fact("not told yet", clean(strings.Join(told.Waiting, ", "))+" (with their next prompt)", link{})
	}
}

// unread has the rows of the posts that p corrects marked as new again.
func (m *Model) unread(p work.Post) {
	if p.Corrects != "" {
		delete(m.read, m.shownAs(p.ID))
	}
}

// withoutCorrections is posts but for the ones that show in another's row.
func (m *Model) withoutCorrections(posts []int) []int {
	f := m.fixed()
	if !f.Any() {
		return posts
	}
	return slices.DeleteFunc(slices.Clone(posts), func(i int) bool { return f.Corrects(m.posts[i]) })
}
