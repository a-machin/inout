package app

import (
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// termFocusNote is at the right of the terminal's top border while it has
// focus and no float is over it, so A can tell their keys are going to the
// program.
const termFocusNote = "keys go to the program"

// frame draws the terminal block's border, mainSplit's Term rectangle, with
// the open session's title on its top edge: blue while the terminal has
// focus, the session's repo colour while it hasn't. The terminal is drawn
// over its middle.
func (m *Model) frame() string {
	t := m.mainSplit().Term
	w, h := t.W-2, t.H-2
	line := lipgloss.NewStyle().Foreground(m.frameColour())
	title, mark, right := m.frameEdge(w)
	if mark != "" {
		title += " " + mark
	}
	return m.frameRound(m.edgeTitle(title, right, w, line), w, h, line)
}

// frameRound is a border drawn in line round w by h empty cells, with top
// between its top corners.
func (m *Model) frameRound(top string, w, h int, line lipgloss.Style) string {
	e := m.theme.Edge
	top = line.Render(e.TopLeft) + top + line.Render(e.TopRight)
	side := line.Render(e.Left) + strings.Repeat(" ", w) + line.Render(e.Right)
	rows := []string{top}
	for range h {
		rows = append(rows, side)
	}
	rows = append(rows, line.Render(e.BottomLeft+strings.Repeat(e.Bottom, w)+e.BottomRight))
	return strings.Join(rows, "\n")
}

// frameEdge is what the terminal block's top edge says, w cells between its
// corners: the session's title, its hidden side view's after a space, and at
// the right where the keys go or, when that isn't here, how far back the
// session is scrolled. Nothing else on screen says that then, and it looks
// live but isn't, so the titles are cut to leave room for it.
func (m *Model) frameEdge(w int) (title, mark, right string) {
	const least = 4 // of the title
	whole := m.frameTitle()
	if m.shell.focus == BlockTerminal && m.shell.float == nil {
		title, mark = m.sideTitle(whole, w-2)
		return title, mark, termFocusNote
	}
	if m.scrolledBack() && m.scroll.tab == m.focused && m.termID() == m.focused {
		right = m.linesBack()
		room := w - 5 - ansi.StringWidth(right) // edgeTitle's spaces and one cell of edge
		title, mark = m.sideTitle(whole, room)
		if mark == "" {
			title = ansi.Truncate(title, max(room, least), "…")
		}
		if ansi.StringWidth(title+mark) < room || mark == "" && ansi.StringWidth(title) <= room {
			return title, mark, right
		}
	}
	title, mark = m.sideTitle(whole, w-2)
	return title, mark, ""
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

// inProjectRepo is tab as if it were in its project's repo when it is the
// project's forum, board or notes, which run in the project's own folder, or
// a harness whose folder isn't a git repo, so the frame names the repo column
// 1 has the project under. The colour is "" when no tab is open in that repo.
// Any other tab outside git has no repo, and one in git is as it is.
func (m *Model) inProjectRepo(tab protocol.TabInfo) protocol.TabInfo {
	own := tab.Kind == "forum" || tab.Kind == "board" || tab.Kind == "notes"
	if !own && !(tab.NotGit && tab.ProjectID != "" && harnessWord(m.projects, tab) != "") {
		if tab.NotGit {
			tab.Repo, tab.Colour = "", ""
		}
		return tab
	}
	project := tab.ProjectID
	tab.Repo, tab.Colour = "", ""
	for _, p := range m.projects {
		if p.ID == project {
			tab.Repo = p.Repo
		}
	}
	if tab.Repo == "" {
		return tab
	}
	for _, t := range m.allTabs {
		if t.Repo == tab.Repo && t.Colour != "" {
			tab.Colour = t.Colour
			break
		}
	}
	return tab
}

// frameTitle is the terminal's title: the open tab's, or "Nothing open" with
// none.
func (m *Model) frameTitle() string {
	tab, ok := m.openTab()
	if !ok {
		return "Nothing open"
	}
	return m.titleOf(tab)
}

// titleOf is tab's title over its terminal: "<repo> › <project> › <tab>" for a
// session in a project (the repo left out when there is none), and "Top
// level › <tab>" at the top level.
func (m *Model) titleOf(tab protocol.TabInfo) string {
	name := cleanLine(tab.Name)
	if tab.Key == "" {
		name = tabTitle(tab) // the server names it after its role (openSession)
	}
	if h := harnessWord(m.projects, tab); h != "" {
		name = h
	}
	if tab.ProjectID == "" {
		return topLevelHeading + crumbSep + name
	}
	parts := []string{m.projectName(tab.ProjectID), name}
	if repo := repoName(m.inProjectRepo(tab)); repo != "" {
		parts = append([]string{repo}, parts...)
	}
	return strings.Join(parts, crumbSep)
}

// frameColour is blue while the terminal has focus; otherwise the open
// tab's repo colour (muted before the server has sent one), or the border
// colour with nothing open.
func (m *Model) frameColour() color.Color {
	if m.dockKeys() {
		return m.theme.Look // purple: the keys are in the strip
	}
	if m.shell.focus == BlockTerminal {
		return m.theme.Focus
	}
	if tab, ok := m.openTab(); ok {
		return m.repoColour(m.inProjectRepo(tab))
	}
	return m.theme.Border
}

// repoColour is a tab's repo colour, or the muted colour before the
// server has sent one.
func (m *Model) repoColour(tab protocol.TabInfo) color.Color {
	if tab.Colour == "" {
		return m.theme.Muted
	}
	return lipgloss.Color(tab.Colour)
}

// crumbSep is between the project and the session in the terminal's title.
const crumbSep = " › "
