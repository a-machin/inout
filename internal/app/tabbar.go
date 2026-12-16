package app

import (
	"image/color"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
)

const edgeGlyph = "▎"

// badgeWidth is the most columns one plugin's badge takes, labelWidth a
// tab's label, and stripTextWidth one plugin's strip text.
const (
	badgeWidth     = 6
	labelWidth     = 8
	stripTextWidth = 40
)

// cleanLine is a plugin's text as one line with no escape codes or control
// characters, whatever the server let through.
func cleanLine(s string) string { return claude.OneLine(ansi.Strip(s)) }

// decorationColour is the theme colour a decoration's style names; muted
// for any other.
func (m *Model) decorationColour(style string) color.Color {
	t := m.theme
	switch style {
	case "accent":
		return t.Accent
	case "needs-you":
		return t.NeedsYou
	case "working":
		return t.Working
	case "done":
		return t.Done
	case "running":
		return t.Running
	}
	return t.Muted
}

// workingFor is how long a Claude has been working, as the bar shows it:
// "45s", "4m", "1h 5m".
func workingFor(d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d/time.Second)) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	}
	h, mins := int(d/time.Hour), int(d%time.Hour/time.Minute)
	if mins == 0 {
		return strconv.Itoa(h) + "h"
	}
	return strconv.Itoa(h) + "h " + strconv.Itoa(mins) + "m"
}

// workingTickMsg comes each second while some tab's Claude is working, so
// the time it has been at it goes up.
type workingTickMsg struct{}

// anyWorking reports whether some tab's Claude is working.
func (m *Model) anyWorking() bool {
	for _, tab := range m.allTabs {
		if tab.State == "working" {
			return true
		}
	}
	return false
}

// startTick starts the working tick when some tab is working, or waiting on
// A (column 1 says for how long), and it isn't already running.
func (m *Model) startTick() tea.Cmd {
	if m.ticking || !m.anyWorking() && len(m.waitingOrder()) == 0 {
		return nil
	}
	m.ticking = true
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return workingTickMsg{} })
}

// fitStyled pads or cuts a styled row to exactly width cells, padding with bg.
func fitStyled(s string, width int, bg lipgloss.Style) string {
	if width <= 0 {
		return ""
	}
	s = ansi.Truncate(s, width, "…")
	return s + bg.Render(strings.Repeat(" ", max(width-ansi.StringWidth(s), 0)))
}

// repoColour is a tab's repo colour, or the muted colour before the
// server has sent one.
func (m *Model) repoColour(tab protocol.TabInfo) color.Color {
	if tab.Colour == "" {
		return m.theme.Muted
	}
	return lipgloss.Color(tab.Colour)
}

// barRowsIn is how many rows inside the bar's border,
// there are for tabs in a bar bodyH rows high.
func (m *Model) barRowsIn(bodyH int) int { return max(bodyH-2, 0) }

// barRows is barRowsIn for the window's bar.
func (m *Model) barRows() int { return m.barRowsIn(m.bodyRows()) }

// barSelection is the tab the bar highlights: the selection in tab bar
// mode (-1 while that is a row that isn't a tab), otherwise the focused
// tab, or the folded tab it is under.
func (m *Model) barSelection() int {
	if m.mode == modeTabBar {
		if !m.barOnTab() {
			return -1
		}
		return m.barSel
	}
	return m.shownTab(m.focusedIndex())
}

// scrollBar moves the bar's first visible entry (barEntries) so the
// selection is in view and no room is left empty below the last entry
// while earlier ones are hidden. It counts rows as barLayout draws them
// (barSpan), the sections' headings and the rail's rules included.
func (m *Model) scrollBar() {
	if m.drag != nil {
		return // the drag scrolls the bar itself, past its edges
	}
	rail := m.railShown()
	rows := m.barRows() - m.headingRows()
	entries := m.barEntries()
	sel := m.entryAt(entries)
	if sel < 0 {
		m.barTop = 0
		return
	}
	top := min(max(m.barTop, 0), len(entries)-1)
	if sel < top {
		top = sel
	}
	for top < sel && m.barSpan(entries, top, sel, rail) > rows {
		top++
	}
	for top > 0 && m.barSpan(entries, top-1, len(entries)-1, rail) <= rows {
		top--
	}
	m.barTop = top
}

// folder is cwd as the bar shows it: ~ for home, and shortened from the
// left to width cells.
func folder(cwd, home string, width int) string {
	if home != "" && (cwd == home || strings.HasPrefix(cwd, home+"/")) {
		cwd = "~" + cwd[len(home):]
	}
	if ansi.StringWidth(cwd) <= width {
		return cwd
	}
	return "…" + ansi.TruncateLeft(cwd, ansi.StringWidth(cwd)-width+1, "")
}

// fit pads or cuts s to exactly width cells.
func fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = ansi.Truncate(s, width, "…")
	return s + strings.Repeat(" ", width-ansi.StringWidth(s))
}
