package app

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// frame draws the border round the tab's terminal, tabW+2 by tabH+2 cells,
// in the focused tab's repo colour, with "<number> · <name> · <folder>"
// on its top edge. The terminal is drawn over its middle.
func (m *Model) frame() string {
	w, h := m.tabArea()
	e := m.theme.Edge
	line := lipgloss.NewStyle().Foreground(m.frameColour())
	top := e.Top + m.frameTitle(w-2)
	top = line.Render(e.TopLeft + top + strings.Repeat(e.Top, max(w-ansi.StringWidth(top), 0)) + e.TopRight)
	side := line.Render(e.Left) + strings.Repeat(" ", w) + line.Render(e.Right)
	rows := []string{top}
	for range h {
		rows = append(rows, side)
	}
	rows = append(rows, line.Render(e.BottomLeft+strings.Repeat(e.Bottom, w)+e.BottomRight))
	return strings.Join(rows, "\n")
}

// frameTitle is the title on the frame's top edge, at most width cells with
// a space either side, or nothing when there's no focused tab or no room.
// Over the home page it is "Home".
func (m *Model) frameTitle(width int) string {
	if m.homeShown() && width >= 6 {
		return " Home "
	}
	tab, i := m.focusedTab()
	if i < 0 || width < 3 {
		return ""
	}
	// The forum, the main agent and the harness have no number in column 2.
	title := tab.Name
	if n := m.tabNumber(tab.ID); n > 0 {
		title = strconv.Itoa(n) + " · " + title
	}
	if tab.Cwd != "" {
		// The folder gets what is left, shortened from the left like the bar's.
		if room := width - 2 - ansi.StringWidth(title) - 3; room >= 4 {
			title += " · " + folder(tab.Cwd, m.home, room)
		}
	}
	return " " + ansi.Truncate(title, width-2, "…") + " "
}

// frameColour is the focused tab's repo colour, muted before the server
// has sent one, or the border colour with no tab or the home page showing.
func (m *Model) frameColour() color.Color {
	if m.homeShown() {
		return m.theme.Border // the home page isn't the tab's
	}
	if tab, i := m.focusedTab(); i >= 0 {
		return m.repoColour(tab)
	}
	return m.theme.Border
}
