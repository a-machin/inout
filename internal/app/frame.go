package app

import (
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// termFocusNote is at the right of the terminal's top border while it has
// focus and no float is over it, so A can tell their keys are going to the
// program.
const termFocusNote = "keys go to the program"

// frame draws the terminal block's border, the shell's Term rectangle, with
// the open session's title on its top edge: blue while the terminal has
// focus, the session's repo colour while it hasn't. The terminal is drawn
// over its middle.
func (m *Model) frame() string {
	t := m.shellLayout().Term
	w, h := t.W-2, t.H-2
	e := m.theme.Edge
	line := lipgloss.NewStyle().Foreground(m.frameColour())
	right := ""
	if m.shell.focus == BlockTerminal && m.shell.float == nil && !m.floatShown {
		right = termFocusNote
	}
	top := line.Render(e.TopLeft) + m.edgeTitle(m.frameTitle(), right, w, line) + line.Render(e.TopRight)
	side := line.Render(e.Left) + strings.Repeat(" ", w) + line.Render(e.Right)
	rows := []string{top}
	for range h {
		rows = append(rows, side)
	}
	rows = append(rows, line.Render(e.BottomLeft+strings.Repeat(e.Bottom, w)+e.BottomRight))
	return strings.Join(rows, "\n")
}

// openTab is the tab open in the terminal, wherever it is in the tree,
// and whether there is one: none while the window's project is empty and
// focus was left on another project's tab (nothingOpen).
func (m *Model) openTab() (protocol.TabInfo, bool) {
	if m.nothingOpen() {
		return protocol.TabInfo{}, false
	}
	i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID == m.focused })
	if i < 0 {
		return protocol.TabInfo{}, false
	}
	return m.allTabs[i], true
}

// frameTitle is the terminal's title: "<repo> › <project> › <tab>" for a
// session in a project (the repo left out when the tab has none), "Top
// level › <tab>" at the top level, and "Nothing open" with no tab open.
func (m *Model) frameTitle() string {
	tab, ok := m.openTab()
	if !ok {
		return "Nothing open"
	}
	name := cleanLine(tab.Name)
	if tab.ProjectID == "" {
		return topLevelHeading + crumbSep + name
	}
	parts := []string{m.projectName(tab.ProjectID), name}
	if repo := repoName(tab); repo != "" {
		parts = append([]string{repo}, parts...)
	}
	return strings.Join(parts, crumbSep)
}

// frameColour is blue while the terminal has focus; otherwise the open
// tab's repo colour (muted before the server has sent one), or the border
// colour with nothing open.
func (m *Model) frameColour() color.Color {
	if m.shell.focus == BlockTerminal {
		return focusBorder
	}
	if tab, ok := m.openTab(); ok {
		return m.repoColour(tab)
	}
	return m.theme.Border
}
