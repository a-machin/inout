package boardview

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/board"
)

const hints = "a add · e edit · H/L move · s send to main · / search · d delete"

// headings are the column headings and the colour each is drawn in.
var headings = [3]struct{ name, colour string }{
	{"TODO", "text"}, {"IN PROGRESS", "working"}, {"DONE", "done"},
}

// colWidth is how wide each of the three columns is, with one space
// between them.
func (m *Model) colWidth() int { return max((m.w-2)/3, 1) }

// bodyRows is the rows for cards: all but the heading and its rule, the
// rule, and the lines at the bottom.
func (m *Model) bodyRows() int { return max(m.h-3-len(m.bottom()), 1) }

// bottom is the lines under the rule: the text box if one is up (with the
// status above it, if any), else the delete question, the status, the
// search that is on, or the hints.
func (m *Model) bottom() []string {
	muted := lipgloss.NewStyle().Foreground(m.colour("muted"))
	text := lipgloss.NewStyle().Foreground(m.colour("text"))
	var lines []string
	switch {
	case m.box != nil:
		if m.note() != "" {
			lines = append(lines, text.Render(m.note()))
		}
		lines = append(lines, strings.Split(m.box.View(max(m.w, 1)), "\n")...)
	case m.confirm != "":
		lines = append(lines, text.Render("delete "+clean(m.confirm)+"? y/n"))
	case m.note() != "":
		lines = append(lines, text.Render(m.note()))
	case m.filter != "":
		lines = append(lines, muted.Render("/ "+clean(m.filter)+" · esc clears"))
	default:
		lines = append(lines, muted.Render(hints))
	}
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], max(m.w, 1), "…")
	}
	return lines
}

// follow scrolls the selected column so the selected card shows, as far as
// it fits. The other columns stay where they are. It only does so when the
// cursor or the window has changed since, so the wheel's scrolling stays.
func (m *Model) follow() {
	for i := range m.top {
		m.top[i] = max(min(m.top[i], max(len(m.block(i, -1))-m.bodyRows(), 0)), 0)
	}
	rows := m.bodyRows()
	at := m.cursorAt()
	if at == m.followed {
		return
	}
	m.followed = at
	start, end := at.start, at.end
	switch {
	case start < m.top[m.col]:
		m.top[m.col] = start
	case end > m.top[m.col]+rows:
		m.top[m.col] = max(end-rows, 0)
		if m.top[m.col] > start {
			m.top[m.col] = start
		}
	}
}

// cursorKey is the cursor's card, where it sits in its column and the size
// of the window it is drawn in: follow scrolls when any of it changes.
type cursorKey struct {
	col, row   int
	id         string
	start, end int
	rows, cw   int
}

// cursorAt is the cursorKey now.
func (m *Model) cursorAt() cursorKey {
	start, end := m.span(m.col, m.row)
	return cursorKey{m.col, m.row, m.cardID(), start, end, m.bodyRows(), m.colWidth()}
}

// span is the first line of card row in column col and the line after its
// last, counting from the top of the column.
func (m *Model) span(col, row int) (start, end int) {
	idw := m.idWidth()
	for i, c := range m.cols[col] {
		n := len(m.cardLines(c, idw))
		if i == row {
			return start, start + n
		}
		start += n
	}
	return 0, 0
}

// idWidth is the width of the longest card id, so titles line up.
func (m *Model) idWidth() int {
	w := 0
	for _, col := range m.all {
		for _, c := range col {
			w = max(w, ansi.StringWidth(clean(c.ID)))
		}
	}
	return w
}

// cardLines is a card as plain text lines: the id and the title wrapped to
// the column, then who and how long, or that it waits for main. Only the first line has the id.
type cardLine struct {
	id, text string // id is only on the card's first line
	meta     bool
}

func (m *Model) cardLines(c board.Card, idw int) []cardLine {
	tw := max(m.colWidth()-idw-1, 1)
	var out []cardLine
	for i, l := range strings.Split(ansi.Wrap(clean(c.Title), tw, ""), "\n") {
		cl := cardLine{text: l}
		if i == 0 {
			cl.id = clean(c.ID)
		}
		out = append(out, cl)
	}
	who := clean(c.On)
	if who == "" {
		who = clean(c.By.Key)
	}
	if who == "" {
		who = "someone"
	}
	meta := who + " · " + age(m.now().Sub(time.Unix(c.Moved, 0)))
	if c.Waiting {
		meta = "to main when it stops"
	}
	return append(out, cardLine{text: ansi.Truncate(meta, tw, "…"), meta: true})
}

// age is how long ago, as now, 5m, 2h or 3d.
func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}

// block is column col's lines, each as wide as the column, with the
// selected card (card sel, or none for -1) on the selected background.
func (m *Model) block(col, sel int) []string {
	cw := m.colWidth()
	idw := m.idWidth()
	var out []string
	for i, c := range m.cols[col] {
		on := i == sel
		text := lipgloss.NewStyle().Foreground(m.colour("text"))
		muted := lipgloss.NewStyle().Foreground(m.colour("muted"))
		pad := lipgloss.NewStyle()
		if on {
			text, muted, pad = text.Background(m.colour("selected")), muted.Background(m.colour("selected")), pad.Background(m.colour("selected"))
		}
		for _, l := range m.cardLines(c, idw) {
			var line string
			switch {
			case l.meta:
				line = pad.Render(strings.Repeat(" ", idw+1)) + muted.Render(l.text)
			case l.id != "":
				line = muted.Render(l.id) + pad.Render(strings.Repeat(" ", idw-ansi.StringWidth(l.id)+1)) + text.Render(l.text)
			default:
				line = pad.Render(strings.Repeat(" ", idw+1)) + text.Render(l.text)
			}
			out = append(out, line+pad.Render(strings.Repeat(" ", max(cw-ansi.StringWidth(ansi.Strip(line)), 0))))
		}
	}
	return out
}

// clean is s with escape sequences and control characters taken out, as a
// card is anyone's text.
func clean(s string) string {
	s = strings.ReplaceAll(ansi.Strip(s), "\t", " ")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

func (m *Model) View() tea.View {
	muted := lipgloss.NewStyle().Foreground(m.colour("muted"))
	border := lipgloss.NewStyle().Foreground(m.colour("border"))
	cw, rows := m.colWidth(), m.bodyRows()

	var blocks [3][]string
	empty := m.loaded && m.failed == ""
	for i := range m.cols {
		sel := -1
		if i == m.col {
			sel = m.row
		}
		blocks[i] = m.block(i, sel)
		empty = empty && len(m.all[i]) == 0
		if m.filter != "" && len(m.cols[i]) == 0 {
			blocks[i] = []string{muted.Render("no cards match")}
		}
	}
	if empty {
		blocks[0] = []string{muted.Render("no cards yet · a to add")}
	}

	var heads, rules []string
	for i, h := range headings {
		hs := lipgloss.NewStyle().Foreground(m.colour(h.colour))
		if i == m.drag {
			hs = hs.Background(m.colour("selected"))
		}
		head := hs.Render(h.name) + muted.Render(fmt.Sprintf(" %d", len(m.cols[i])))
		head = ansi.Truncate(head, cw, "")
		heads = append(heads, head+strings.Repeat(" ", max(cw-ansi.StringWidth(ansi.Strip(head)), 0)))
		rules = append(rules, border.Render(strings.Repeat("─", cw)))
	}
	lines := []string{strings.Join(heads, " "), strings.Join(rules, " ")}
	for r := range rows {
		var parts []string
		for i := range blocks {
			if at := m.top[i] + r; at < len(blocks[i]) {
				l := ansi.Truncate(blocks[i][at], cw, "")
				parts = append(parts, l+strings.Repeat(" ", max(cw-ansi.StringWidth(l), 0)))
			} else {
				parts = append(parts, strings.Repeat(" ", cw))
			}
		}
		lines = append(lines, strings.Join(parts, " "))
	}

	lines = append(lines, border.Render(strings.Repeat("─", max(m.w, 0))))
	bottom := m.bottom()
	m.record(len(lines), bottom, rows)
	lines = append(lines, bottom...)
	// Under 5 rows the headings, rules and a row of cards don't all fit: the
	// top of the board is kept.
	lines = lines[:max(min(len(lines), m.h), 0)]

	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// record notes where View drew the cards and the hints, for the mouse.
// bottomAt is the line the bottom lines start on.
func (m *Model) record(bottomAt int, bottom []string, rows int) {
	l := layout{colW: m.colWidth(), bodyTop: 2, bodyEnd: 2 + rows, hintY: -1}
	for i := range m.cols {
		if m.filter != "" && len(m.cols[i]) == 0 {
			continue
		}
		for r := range m.cols[i] {
			start, end := m.span(i, r)
			y0, y1 := max(2+start-m.top[i], 2), min(2+end-m.top[i], 2+rows)
			if y0 < y1 {
				l.cards[i] = append(l.cards[i], drawn{m.cols[i][r].ID, r, y0, y1})
			}
		}
	}
	if m.box == nil && m.confirm == "" && m.note() == "" && m.filter == "" && len(bottom) == 1 {
		l.hintY = bottomAt
		l.hints = hintsAt(m.w)
	}
	m.lay = l
}
