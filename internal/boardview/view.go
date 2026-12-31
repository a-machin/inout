package boardview

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/unseen"
)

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
// status above it, if any), else the delete question, the status or the
// search that is on, or what the archived projects have, and none without any
// of those. The keys are in InOut's
// bottom bar (Hints).
func (m *Model) bottom() []string {
	muted := lipgloss.NewStyle().Foreground(m.colour("muted"))
	text := lipgloss.NewStyle().Foreground(m.colour("text"))
	var lines []string
	switch {
	case m.discard:
		lines = append(lines, text.Render("throw away what you've typed? y/n"))
	case m.edit != nil:
		if m.note() != "" { // whole, as it says what to do
			lines = append(lines, strings.Split(text.Render(ansi.Wrap(clean(m.note()), max(m.w, 1), "")), "\n")...)
		}
	case m.box != nil:
		if m.note() != "" {
			lines = append(lines, text.Render(m.note()))
		}
		lines = append(lines, strings.Split(m.box.View(max(m.w, 1)), "\n")...)
	case m.confirm != "":
		lines = append(lines, text.Render("delete "+clean(m.say(m.confirm))+"? y/n"))
	case m.pick != nil:
		lines = append(lines, m.pickLines(text, muted)...)
	case m.note() != "":
		lines = append(lines, text.Render(m.note()))
	case m.reading != "":
	case m.filter != "":
		lines = append(lines, muted.Render("/ "+clean(m.filter)))
	case m.draftLine() != "":
		lines = append(lines, muted.Render(m.draftLine()))
	case m.foot() != "":
		lines = append(lines, muted.Render(m.foot()))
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
		m.top[i] = max(min(m.top[i], max(m.laidOut(i).height-m.bodyRows(), 0)), 0)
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
		m.scrollTo(m.col, start)
	case end > m.top[m.col]+rows:
		m.scrollTo(m.col, max(min(end-rows, start), 0))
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
	if m.row > 0 && m.row < len(m.cols[m.col]) && m.cols[m.col][m.row-1].head {
		start, _ = m.span(m.col, m.row-1) // a lane's first card shows with its heading
	}
	return cursorKey{m.col, m.row, m.cardID(), start, end, m.bodyRows(), m.colWidth()}
}

// laid is a column as it is laid out: each card's id, title lines and the
// line it starts on, counting from the top of the column, and the lines that
// say more done cards are left out.
type laid struct {
	colW, idW int // the widths it was worked out for
	cards     []laidCard
	more      []moreLine
	height    int
}

// laidCard is a card's id, and its title wrapped to the column. A line of who
// and how long comes under them (meta), then for one moved from another
// project what it was called there. A lane's heading is one line.
type laidCard struct {
	id    string
	title []string
	was   []string
	head  bool
	y     int
}

func (c laidCard) lines() int {
	if c.head {
		return 1
	}
	return len(c.title) + 1 + len(c.was)
}

// at is the card that line is on or the next one after it, or the number of
// cards past the last.
func (l *laid) at(line int) int {
	return sort.Search(len(l.cards), func(i int) bool { return l.cards[i].y+l.cards[i].lines() > line })
}

// laidOut is column col laid out. It is kept until the column's cards (see
// show) or the widths change, as wrapping hundreds of titles is slow. Where a
// lane starts depends on all three, so they are placed together.
func (m *Model) laidOut(col int) *laid {
	cw, idw := m.colWidth(), m.idW
	for i := range m.laid {
		if l := m.laid[i]; l != nil && l.colW == cw && l.idW == idw {
			continue
		}
		l := &laid{colW: cw, idW: idw}
		tw := m.textWidth()
		for _, e := range m.cols[i] {
			if e.head {
				l.cards = append(l.cards, laidCard{head: true})
				continue
			}
			m.wraps++
			title := strings.Split(ansi.Wrap(clean(e.Title), tw, ""), "\n")
			c := laidCard{id: clean(e.ID), title: title}
			if e.Was != "" {
				c.was = strings.Split(ansi.Wrap("was "+clean(e.Was), tw, ""), "\n")
			}
			l.cards = append(l.cards, c)
		}
		m.laid[i], m.placed = l, false
	}
	if !m.placed {
		m.place()
		m.placed = true
	}
	return m.laid[col]
}

// textWidth is how wide a card's title and who line are: the column less the
// ids.
func (m *Model) textWidth() int { return max(m.colWidth()-m.idW-1, 1) }

// span is the first line of card row in column col and the line after its
// last, counting from the top of the column.
func (m *Model) span(col, row int) (start, end int) {
	l := m.laidOut(col)
	if row >= len(l.cards) {
		return 0, 0
	}
	return l.cards[row].y, l.cards[row].y + l.cards[row].lines()
}

// meta is the line under a card's title: who is on it, else who added it,
// and how long ago it moved, or that it waits for main.
// Before it goes the mark of what the one on it is doing, given apart as it
// has a colour of its own, and after it those of its notes and of an edit that
// isn't saved.
func (m *Model) meta(c entry) (mark doing, line string) {
	who := you(clean(c.On))
	if who == "" {
		who = you(clean(c.By.Key))
	}
	if who == "" {
		who = "someone"
	}
	mark = m.doing(c)
	meta := who + " · " + age(m.now().Sub(time.Unix(c.Moved, 0)))
	if c.Waiting {
		mark, meta = doing{}, "to main when it stops"
	}
	marks := ""
	if c.Notes != "" {
		marks += " " + notesMark
	}
	if _, ok := m.kept[c.ref]; ok {
		marks += " " + draftMark
	}
	w := m.textWidth() - ansi.StringWidth(marks)
	if mark.mark != "" {
		w -= 2
	}
	return mark, ansi.Truncate(ansi.Truncate(meta, max(w, 0), "…")+marks, m.textWidth(), "")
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

// block is the lines of column col that show in rows, each as wide as the
// column or empty, with the selected card (card sel, or none for -1) on the
// selected background. The lanes' headings are left empty: they go across all
// the columns (headLine).
func (m *Model) block(col, sel, rows int) []string {
	l, top := m.laidOut(col), m.top[col]
	indent := strings.Repeat(" ", l.idW+1)
	out := make([]string, rows)
	for i := l.at(top); i < len(l.cards) && l.cards[i].y < top+rows; i++ {
		c := l.cards[i]
		if c.head {
			continue
		}
		text := lipgloss.NewStyle().Foreground(m.colour("text"))
		muted := lipgloss.NewStyle().Foreground(m.colour("muted"))
		pad := lipgloss.NewStyle()
		behind := ""
		if i == sel {
			behind = "selected"
		} else if m.hover != "" && m.hover == m.cols[col][i].ref {
			behind = "hover_row"
		}
		if behind != "" {
			text, muted, pad = text.Background(m.colour(behind)), muted.Background(m.colour(behind)), pad.Background(m.colour(behind))
		}
		add := func(at int, line string) {
			if at >= top && at < top+rows {
				out[at-top] = line + pad.Render(strings.Repeat(" ", max(l.colW-ansi.StringWidth(line), 0)))
			}
		}
		for j, t := range c.title {
			before := pad.Render(indent)
			if j == 0 {
				before = muted.Render(c.id) + pad.Render(strings.Repeat(" ", l.idW-ansi.StringWidth(c.id)+1))
			}
			add(c.y+j, before+text.Render(t))
		}
		mark, meta := m.meta(m.cols[col][i])
		if mark.mark != "" {
			meta = pad.Foreground(m.colour(mark.colour)).Render(mark.mark) + pad.Render(" ") + muted.Render(meta)
		} else {
			meta = muted.Render(meta)
		}
		add(c.y+len(c.title), pad.Render(indent)+meta)
		for j, w := range c.was {
			add(c.y+len(c.title)+1+j, pad.Render(indent)+muted.Render(w))
		}
	}
	for _, more := range l.more {
		if more.y >= top && more.y < top+rows {
			out[more.y-top] = lipgloss.NewStyle().Foreground(m.colour("muted")).Render(fmt.Sprintf("%s+%d more", indent, more.n))
		}
	}
	return out
}

// clean is s with escape sequences and control characters taken out, as a
// card is anyone's text.
func clean(s string) string {
	s = strings.ReplaceAll(unseen.Said(ansi.Strip(s)), "\t", " ")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// View draws again only when something may show that didn't, or an age may
// have changed.
func (m *Model) View() tea.View {
	if at := m.now().Unix() / 60; m.stale || at != m.drawnAt {
		m.drawn, m.drawnAt, m.stale = m.draw(), at, false
	}
	v := tea.NewView(m.drawn)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion // for what's under the pointer
	return v
}

// draw is the open card or the editor when there is one, else the board.
func (m *Model) draw() string {
	if m.edit == nil && m.reading == "" {
		return m.drawBoard()
	}
	bottom := m.bottom()
	h := max(m.h-len(bottom), 0)
	rows := []string{}
	if m.edit != nil {
		rows = m.editRows(m.w, h)
	} else {
		rows = m.pageRows(m.w, h)
	}
	lines := append(slices.Clone(rows), bottom...)
	return strings.Join(lines[:max(min(len(lines), m.h), 0)], "\n")
}

func (m *Model) drawBoard() string {
	muted := lipgloss.NewStyle().Foreground(m.colour("muted"))
	border := lipgloss.NewStyle().Foreground(m.colour("border"))
	cw, rows := m.colWidth(), m.bodyRows()

	var blocks [3][]string
	var counts [3]int
	none := true // no lane has a card
	for i := range m.lanes {
		for col := range counts {
			counts[col] += m.lanes[i].n[col]
			none = none && len(m.lanes[i].cards[col]) == 0
		}
	}
	for i := range m.cols {
		sel := -1
		if i == m.col {
			sel = m.row
		}
		blocks[i] = m.block(i, sel, rows)
		if m.filter != "" && len(m.cols[i]) == 0 && (i == 0 || !m.multi()) {
			blocks[i] = []string{muted.Render("no cards match")}
		}
	}
	if none && !m.multi() && m.loaded && m.failed == "" {
		blocks[0] = nil
		for _, line := range strings.Split(ansi.Wordwrap("No cards yet. Make one with a.", cw, ""), "\n") {
			blocks[0] = append(blocks[0], muted.Render(line))
		}
	}

	var heads []string
	for i, h := range headings {
		hs := lipgloss.NewStyle().Foreground(m.colour(h.colour))
		if i == m.drag {
			hs = hs.Background(m.colour("selected"))
		}
		head := hs.Render(h.name) + muted.Render(fmt.Sprintf(" %d", counts[i]))
		head = ansi.Truncate(head, cw, "")
		heads = append(heads, head+strings.Repeat(" ", max(cw-ansi.StringWidth(ansi.Strip(head)), 0)))
	}
	across := map[int]string{} // the lanes' headings, by row
	on, _ := m.at()
	for i := range m.lanes {
		if l := &m.lanes[i]; m.multi() && l.shown && l.y >= m.top[0] && l.y < m.top[0]+rows {
			across[l.y-m.top[0]] = m.headLine(i, on.head && on.lane == i || m.dragLane != "" && m.dragLane == l.Project, m.hover == board.Ref(l.Project, ""))
		}
	}
	lines := []string{strings.Join(heads, " "), m.rule(cw)}
	for r := range rows {
		if head, ok := across[r]; ok {
			lines = append(lines, head)
			continue
		}
		var parts []string
		for i := range blocks {
			if r < len(blocks[i]) {
				l := ansi.Truncate(blocks[i][r], cw, "")
				parts = append(parts, l+strings.Repeat(" ", max(cw-ansi.StringWidth(l), 0)))
			} else {
				parts = append(parts, strings.Repeat(" ", cw))
			}
		}
		lines = append(lines, strings.Join(parts, " "))
	}

	lines = append(lines, border.Render(strings.Repeat("─", max(m.w, 0))))
	bottom := m.bottom()
	m.record(rows)
	lines = append(lines, bottom...)
	// Under 5 rows the headings, rules and a row of cards don't all fit: the
	// top of the board is kept.
	return strings.Join(lines[:max(min(len(lines), m.h), 0)], "\n")
}

// record notes where View drew the cards and the lanes, for the mouse.
func (m *Model) record(rows int) {
	l := layout{colW: m.colWidth(), bodyTop: 2, bodyEnd: 2 + rows}
	for i := range m.cols {
		in, top := m.laidOut(i), m.top[i]
		for r := in.at(top); r < len(in.cards) && in.cards[r].y < top+rows; r++ {
			if c := in.cards[r]; !c.head {
				y0, y1 := max(2+c.y-top, 2), min(2+c.y+c.lines()-top, 2+rows)
				l.cards[i] = append(l.cards[i], drawn{m.cols[i][r].ref, r, y0, y1})
			}
		}
	}
	for i := range m.lanes {
		if x := &m.lanes[i]; m.multi() && x.shown {
			l.lanes = append(l.lanes, drawnLane{x.Project, x.Archived, 2 + x.y - m.top[0]})
		}
	}
	l.lanesEnd = 2 + m.laidOut(0).height - m.top[0]
	m.lay = l
}
