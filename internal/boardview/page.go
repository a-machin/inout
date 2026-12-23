package boardview

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/reader"
)

// This file is a card opened to be read: its title, its column, who is on it
// and where it came from, and the whole of its notes. The cursor stays on the
// card meanwhile, so going back is to the same place.

// openCard opens c.
func (m *Model) openCard(c entry) {
	m.reading, m.openedAt = c.ref, m.now()
	m.hover, m.hoverCol = "", -1
}

// back closes the card that is open, with the cursor on it.
func (m *Model) back() {
	ref := m.reading
	m.reading = ""
	m.find(ref)
}

// current is the card that keys act on: the open one, else the one the
// cursor is on.
func (m *Model) current() (entry, bool) {
	if m.reading == "" {
		return m.selected()
	}
	return m.entry(m.reading)
}

// entry is the card called ref as last read, whether or not it is shown.
func (m *Model) entry(ref string) (entry, bool) {
	for i := range m.lanes {
		for _, col := range m.lanes[i].cards {
			for _, e := range col {
				if e.ref == ref {
					return e, true
				}
			}
		}
	}
	return entry{}, false
}

// laneOf is project's lane, or nil.
func (m *Model) laneOf(project string) *lane {
	for i := range m.lanes {
		if m.lanes[i].Project == project {
			return &m.lanes[i]
		}
	}
	return nil
}

// vim reports whether vim keys are on.
func (m *Model) vim() bool { return m.Vim == nil || m.Vim() }

// pageKey does what a key does with a card open. took is false for one that
// works as it does on the board.
func (m *Model) pageKey(k string) (took bool) {
	if vim := m.vim(); vim && k == "h" {
		k = "left"
	} else if vim && k == "l" {
		k = "right"
	}
	switch k {
	case "esc":
		m.back()
	case "left":
		m.turn(-1)
	case "right":
		m.turn(1)
	case "e", "enter", "m", "s", "t", "d", "H", "L", "shift+left", "shift+right":
		return false
	default:
		m.page.Key(k, m.vim())
	}
	return true
}

// turn opens the card before or after the one open, in its column.
func (m *Model) turn(by int) {
	if !m.find(m.reading) {
		return // it's folded away
	}
	for row := m.row + by; row >= 0 && row < len(m.cols[m.col]); row += by {
		if e := m.cols[m.col][row]; !e.head {
			m.row, m.reading = row, e.ref
			return
		}
	}
}

// pageRows is the open card in w cells by h rows.
func (m *Model) pageRows(w, h int) []string {
	c, ok := m.current()
	if !ok {
		return make([]string, h)
	}
	m.page.Open(m.pageOf(c))
	return m.page.Rows(w, h)
}

func (m *Model) pageOf(c entry) reader.Page {
	return reader.Page{ID: c.ref, Tag: m.say(c.ref), Title: c.Title, Text: c.Notes, Empty: "No notes yet.",
		Facts: []string{m.columnLine(c), m.whence(c)}}
}

// columnLabel is column i as the line of them has it.
func columnLabel(i int) string { return " " + headings[i].name + " " }

// columnLine is the columns, with the card's own marked, and who is on it. A
// click on another column moves the card there.
func (m *Model) columnLine(c entry) string {
	muted := lipgloss.NewStyle().Foreground(m.colour("muted"))
	var b strings.Builder
	for i, h := range headings {
		style := muted.Background(m.colour("button"))
		if board.Columns[i] == c.Column {
			style = lipgloss.NewStyle().Foreground(m.colour(h.colour)).Background(m.colour("selected")).Bold(true)
		} else if i == m.hoverCol {
			style = lipgloss.NewStyle().Foreground(m.colour("text")).Background(m.colour("hover"))
		}
		b.WriteString(style.Render(columnLabel(i)) + " ")
	}
	who, on := m.doing(c), you(clean(c.On))
	switch {
	case c.Waiting:
		b.WriteString(muted.Render(" goes to the main agent when it stops"))
	case on == "":
		b.WriteString(muted.Render(" nobody is on it"))
	default:
		is := " is on it"
		if on == "you" {
			is = "'re on it"
		}
		say := " "
		if who.mark != "" {
			say += lipgloss.NewStyle().Foreground(m.colour(who.colour)).Render(who.mark) + " "
			is += ", " + who.say
		}
		b.WriteString(say + muted.Render(on+is))
	}
	return b.String()
}

// columnAt is the column whose name is at cell x of columnLine, or -1.
func columnAt(x int) int {
	for i := range headings {
		w := ansi.StringWidth(columnLabel(i))
		if x >= 0 && x < w {
			return i
		}
		x -= w + 1
	}
	return -1
}

// whence is where the card came from, and when.
func (m *Model) whence(c entry) string {
	ago := func(at int64) string {
		if a := age(m.now().Sub(time.Unix(at, 0))); a != "now" {
			return a + " ago"
		}
		return "just now"
	}
	by := you(clean(c.By.Name()))
	parts := []string{"added by " + by + " " + ago(c.Added)}
	if m.multi() {
		parts = slices.Insert(parts, 0, laneName(&m.lanes[c.lane]))
	}
	if c.Moved != c.Added {
		parts = append(parts, "moved "+ago(c.Moved))
	}
	if c.Edited != 0 {
		parts = append(parts, "edited "+ago(c.Edited))
	}
	if c.Was != "" {
		parts = append(parts, "was "+clean(c.Was))
	}
	line := lipgloss.NewStyle().Foreground(m.colour("muted")).Render(strings.Join(parts, " · "))
	if _, ok := m.kept[c.ref]; ok {
		line = lipgloss.NewStyle().Foreground(m.colour("text")).Render(draftMark+" edit not saved") + "  " + line
	}
	return line
}

// you is who as A reads it: the stored key of the user's own cards is A.
func you(who string) string {
	if who == "A" {
		return "you"
	}
	return who
}

// Marks on a card.
const (
	notesMark = "≡" // it has notes
	draftMark = "✎" // it has an edit that isn't saved
)

// doing is what the session on a card is doing.
type doing struct{ mark, colour, say string }

// doing is that of the one on c, zero when it does nothing or nobody is.
func (m *Model) doing(c entry) doing {
	if c.Column != board.Doing || c.On == "" {
		return doing{}
	}
	switch m.lanes[c.lane].Now[c.On] {
	case board.OnWorking:
		return doing{"◌", "working", "working"}
	case board.OnNeedsYou:
		return doing{"●", "needs_you", "and needs you"}
	}
	return doing{}
}

// pageMouse does what the mouse does with a card open.
func (m *Model) pageMouse(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		m.page.Wheel(msg.Button)
	case tea.MouseMotionMsg:
		m.pointPage(msg.X, msg.Y)
	case tea.MouseClickMsg:
		// The second press of a double click on the card isn't for the page
		// that the first opened.
		if msg.Button != tea.MouseLeft || m.asking() || m.busy || m.now().Sub(m.openedAt) < doubleClick {
			return nil
		}
		if m.page.OnClose(msg.X, msg.Y) {
			m.back()
			return nil
		}
		if col := m.columnUnder(msg.X, msg.Y); col >= 0 {
			if c, ok := m.current(); ok && c.Column != board.Columns[col] {
				m.status = ""
				to := board.Columns[col]
				return m.change(c.ref, &to, nil)
			}
		}
	}
	return nil
}

// columnUnder is the column whose name is at x, y of the open card, or -1.
func (m *Model) columnUnder(x, y int) int {
	if fact, cell, ok := m.page.FactAt(x, y); ok && fact == 0 {
		return columnAt(cell)
	}
	return -1
}

// pointPage lights what's under the pointer, and reports whether that is
// something else than before.
func (m *Model) pointPage(x, y int) bool {
	lit, col := m.page.Point(x, y), m.columnUnder(x, y)
	if col == m.hoverCol {
		return lit
	}
	m.hoverCol = col
	return true
}
