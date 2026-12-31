package app

// This file is column 1 as a strip: what the Everything and Projects blocks
// list and draw while the window is too narrow for them whole. They keep
// their cursors, keys and mouse; only the rows are shorter. Anything that
// needs the width (search, a name being typed) slides the column out whole
// instead (slidOut).

import (
	"image/color"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
)

// narrow reports whether column 1 has only the strip's place, so column 2
// is short of room too.
func (m *Model) narrow() bool { return m.shellLayout().Mode == layout.ShellStrip }

// col1Strip reports whether column 1 is drawn as the strip now.
func (m *Model) col1Strip() bool {
	sh := m.shellLayout()
	return sh.Mode == layout.ShellStrip && sh.Over != 1
}

// col1Shown is the rows the Projects block lists now: col1Rows, or the
// strip's.
func (m *Model) col1Shown() []col1Row {
	if m.col1Strip() {
		return m.stripRows()
	}
	rows := m.col1Rows()
	if !m.oneFrame() {
		return rows
	}
	rect, _ := m.blockRect(BlockProjects)
	if m.shell.everything.cut(m) {
		return rows
	}
	return parted(rows, rect.H-2-len(rows))
}

// parted is rows with a blank one over each heading, as many as spare allows
// from the top.
func parted(rows []col1Row, spare int) []col1Row {
	var out []col1Row
	for _, r := range rows {
		if (r.Kind == col1Repo || r.Kind == col1Archived) && spare > 0 {
			out = append(out, col1Row{Kind: col1Empty, ID: "gap"})
			spare--
		}
		out = append(out, r)
	}
	return out
}

// Wants is how many rows the projects would fill, the blank ones too.
func (*projectsBlock) Wants(m *Model) int {
	if m.col1Strip() {
		return 1 << 16 // the strip has no titles to part anything from
	}
	rows := m.col1Rows()
	return len(parted(rows, len(rows)))
}

// stripRows is the strip's rows: the harness, the top level and every
// project, a repo's own first in it, those under a folded heading too, as what needs A has to stay in
// sight. A blank row parts the repos while they all fit.
func (m *Model) stripRows() []col1Row {
	var rows []col1Row
	gaps := 0
	for _, r := range m.col1AllRows() {
		switch r.Kind {
		case col1Harness, col1Top, col1Project:
			r.Indent = false
			rows = append(rows, r)
		case col1Repo:
			rows = append(rows, col1Row{Kind: col1Empty, ID: "gap"})
			gaps++
			if r.isProject() {
				rows = append(rows, r)
			}
		}
	}
	if rect, _ := m.blockRect(BlockProjects); len(rows) <= rect.H-2 {
		return rows
	}
	tight := make([]col1Row, 0, len(rows)-gaps)
	for _, r := range rows {
		if r.Kind != col1Empty {
			tight = append(tight, r)
		}
	}
	return tight
}

// stripName is what row r is called in the strip.
func stripName(r col1Row) string {
	switch r.Kind {
	case col1Harness:
		return "✳ Hns"
	case col1Top:
		return "⌂ Top"
	}
	return shortLabel(r.Label)
}

// ticketName is a name starting with a ticket: its project's letters and
// its number.
var ticketName = regexp.MustCompile(`^([A-Za-z]+)-(\d+)`)

// shortLabel is a project's name in four cells: for a ticket its first
// letter and last three digits (AB-642 is A642), for more than one word
// three letters of the first and the first of those after it (Decisions
// revamp is DecR), and otherwise the first four letters.
func shortLabel(name string) string {
	name = strings.TrimSpace(name)
	if t := ticketName.FindStringSubmatch(name); t != nil {
		return strings.ToUpper(t[1][:1]) + t[2][max(len(t[2])-3, 0):]
	}
	var words []string
	for _, w := range strings.Fields(name) {
		w = strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return r
			}
			return -1
		}, w)
		if w != "" {
			words = append(words, w)
		}
	}
	switch len(words) {
	case 0:
		return ansi.Truncate(name, 4, "")
	case 1:
		return ansi.Truncate(words[0], 4, "")
	}
	out := ansi.Truncate(words[0], 3, "")
	for _, w := range words[1:] {
		first := []rune(w)[0]
		out += string(unicode.ToUpper(first))
	}
	return ansi.Truncate(out, 4, "")
}

// topSymbol is the one symbol for c, the most pressing first: ● needs A, ✦
// flagged, ◌ working, ✓ done, "" for no sessions.
func (m *Model) topSymbol(c col1Counts) (string, color.Color) {
	switch {
	case c.NeedsYou > 0:
		return "●", m.theme.NeedsYou
	case c.Flagged > 0:
		return "✦", m.theme.NeedsYou
	case c.Working > 0:
		return "◌", m.theme.Working
	case c.Done > 0:
		return "✓", m.theme.Done
	}
	return "", nil
}

// add is c with d's counts added.
func (c col1Counts) add(d col1Counts) col1Counts {
	return col1Counts{Working: c.Working + d.Working, NeedsYou: c.NeedsYou + d.NeedsYou, Flagged: c.Flagged + d.Flagged, Done: c.Done + d.Done}
}

// everythingStrip is the Everything block's one row in the strip: All, and
// the most pressing thing anywhere.
func (m *Model) everythingStrip() []evRow {
	working, needsYou, flagged, decisions := m.everythingCounts()
	c := col1Counts{Working: working, NeedsYou: needsYou, Flagged: flagged}
	for _, t := range m.allTabs {
		if t.State == "done" && m.tabInFocus(&t) {
			c.Done++
		}
	}
	text, fg := m.topSymbol(c)
	if needsYou == 0 && flagged == 0 && decisions > 0 {
		text, fg = "◆", m.theme.NeedsYou
	}
	return []evRow{{kind: evAll, name: seg{text: "All", fg: m.theme.Text}, right: []seg{{text: text, fg: fg}}}}
}

// hidden is the rows out of sight above and below the h shown from top,
// with the row an arrow takes at that end: how many, and their counts.
func hidden(rows []col1Row, top, h int) (above, below int, up, down col1Counts) {
	for i, r := range rows {
		if r.Kind == col1Empty || r.Kind == col1Repo && !r.isProject() {
			continue
		}
		if top > 0 && i <= top {
			above++
			up = up.add(r.Counts)
		}
		if top+h < len(rows) && i >= top+h-1 {
			below++
			down = down.add(r.Counts)
		}
	}
	return above, below, up, down
}

// viewStrip is the Projects block in the strip. The first or last row gives
// way to an arrow when there are more that way, with how many and the most
// pressing of them, so a project that needs A is never hidden unsaid.
func (b *projectsBlock) viewStrip(m *Model, rows []col1Row, w, h int, focused bool) string {
	var out []string
	for _, r := range b.scroll(rows, h) {
		if r.Kind == col1Empty {
			out = append(out, "")
			continue
		}
		l := col1Line{open: r.Open, selected: focused && r.key() == b.list.key, drop: m.isDropTarget(r), name: seg{text: stripName(r), fg: r.Colour, bold: r.Kind == col1Repo}}
		if !r.isProject() {
			l.name.fg = m.theme.Text
		} else if r.Colour == nil {
			l.name.fg = m.theme.Muted
		}
		if text, fg := m.topSymbol(r.Counts); text != "" {
			l.right = []seg{{text: text, fg: fg}}
		}
		out = append(out, l.draw(m, w))
	}
	if h < 3 {
		return strings.Join(out, "\n")
	}
	arrow := func(sign string, n int, c col1Counts) string {
		l := col1Line{name: seg{text: sign + strconv.Itoa(n), fg: m.theme.Muted}}
		if text, fg := m.topSymbol(c); text != "" {
			l.right = []seg{{text: text, fg: fg}}
		}
		return l.draw(m, w)
	}
	above, below, up, down := hidden(rows, b.list.top, h)
	if above > 0 {
		out[0] = arrow("↑", above, up)
	}
	if below > 0 {
		out[len(out)-1] = arrow("↓", below, down)
	}
	return strings.Join(out, "\n")
}

// arrowAt is which way the arrow drawn y rows down the strip points: -1 up,
// 1 down, 0 when that row isn't one.
func (b *projectsBlock) arrowAt(m *Model, rows []col1Row, y int) int {
	rect, _ := m.blockRect(BlockProjects)
	h := rect.H - 2
	if !m.col1Strip() || h < 3 {
		return 0
	}
	above, below, _, _ := hidden(rows, b.list.top, h)
	switch {
	case y == 0 && above > 0:
		return -1
	case y == h-1 && below > 0:
		return 1
	}
	return 0
}

// unfoldFor unfolds the repo project row r is under, for what has to show
// in its own row with the column whole. A heading always does.
func (m *Model) unfoldFor(r col1Row) {
	if r.heading() {
		return
	}
	if id := repoRow(r.Repo); m.col1Folded[id] {
		m.col1Fold(id)
	}
}

// backHint is what esc's hint says in column 1: shorter in the strip,
// whose bar is short.
func (m *Model) backHint() Hint {
	h := Hint{Key: "esc", Label: "back to session", Action: keys.ListBack}
	if m.narrow() {
		h.Label = "back"
	}
	return h
}
