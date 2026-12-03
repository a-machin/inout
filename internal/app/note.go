package app

// This file is the note: the line Claude flagged its tab with (inout look),
// shown for a moment at the top right of the tab when the window is on it.

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// noteFor is how long a note shows.
const noteFor = 6 * time.Second

// noteWidth is the widest a note gets, border included.
const noteWidth = 70

// noteTitle is on the note's top edge.
const noteTitle = " Claude found "

// note is the line shown for tab until until.
type note struct {
	tab, text string
	until     time.Time
}

// noteGoneMsg comes noteFor after a note arrived, to take it down.
type noteGoneMsg struct{}

// noteArrived shows a note from the server, replacing any before it, and
// takes it down after noteFor.
func (m *Model) noteArrived(msg protocol.Message) tea.Cmd {
	m.note = &note{tab: msg.Tab, text: msg.Text, until: m.now().Add(noteFor)}
	return tea.Tick(noteFor, func(time.Time) tea.Msg { return noteGoneMsg{} })
}

// noteGone takes the note down once its time is up.
func (m *Model) noteGone() {
	if m.note != nil && !m.now().Before(m.note.until) {
		m.note = nil
	}
}

// shownNote is the note to draw: one for the tab the window is on, whose
// time isn't up.
func (m *Model) shownNote() *note {
	if n := m.note; n != nil && n.tab == m.focused && m.now().Before(n.until) {
		return n
	}
	return nil
}

// noteBox draws n in a box at most noteWidth wide and no wider than the tab
// area, its text wrapped on words, border and title in the look colour, and
// where it goes: the top right of the tab area.
func (m *Model) noteBox(n *note) (box string, x, y int) {
	t := m.theme
	tabW, _ := m.tabArea()
	ox, oy := m.tabOrigin()
	limit := min(noteWidth, tabW) - 4 // the border and a space each side
	titleW := lipgloss.Width(noteTitle)
	if limit < titleW {
		return "", 0, 0
	}
	lines := strings.Split(ansi.Wrap(n.text, limit, ""), "\n")
	inner := titleW
	for _, l := range lines {
		inner = max(inner, ansi.StringWidth(l))
	}
	edge := lipgloss.NewStyle().Foreground(t.Look)
	title := edge.Bold(true)
	body := lipgloss.NewStyle().Background(t.LookBackground).Foreground(t.LookText).Bold(true)
	e := t.Edge
	rows := []string{edge.Render(e.TopLeft) + title.Render(noteTitle) +
		edge.Render(strings.Repeat(e.Top, inner+2-titleW)+e.TopRight)}
	for _, l := range lines {
		pad := strings.Repeat(" ", inner-ansi.StringWidth(l))
		rows = append(rows, edge.Render(e.Left)+body.Render(" "+l+pad+" ")+edge.Render(e.Right))
	}
	rows = append(rows, edge.Render(e.BottomLeft+strings.Repeat(e.Bottom, inner+2)+e.BottomRight))
	return strings.Join(rows, "\n"), ox + tabW - (inner + 4), oy
}
