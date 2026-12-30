package app

import (
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// termFocusNote is at the right of the terminal's top border while it has
// focus and no float is over it, so A can tell their keys are going to the
// program. Copy mode and the others that take the keys are named there instead.
const termFocusNote = "keys go to the program"

// frame draws the terminal block's border, mainSplit's Term rectangle, with
// the open session's title on its top edge, in frameColour. The terminal is
// drawn over its middle.
func (m *Model) frame() string {
	t := m.mainSplit().Term
	w, h := t.W-2, t.H-2
	line := lipgloss.NewStyle().Foreground(m.frameColour())
	button := m.unsplitDrawn(m.focused, w)
	room := w - ansi.StringWidth(button)
	title, mark, right := m.frameEdge(room)
	if mark != "" {
		title += " " + mark
	}
	return m.frameRound(m.edgeTitle(title, right, room, line)+m.unsplitStyled(button), w, h, m.frameColour())
}

// frameRound is a border in colour round w by h empty cells, with top between
// its top corners. In the border colour it's a block without the keys, drawn as
// those are (edges) in as much room.
func (m *Model) frameRound(top string, w, h int, colour color.Color) string {
	e := m.edges(colour != m.theme.Border)
	line := lipgloss.NewStyle().Foreground(colour)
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
// corners, less the button of a pane (unsplit.go): the session's title, its hidden side view's after a space, and at
// the right where the keys go or, when that isn't here, how far back the
// session is scrolled, after how many panes of its split it hides. Nothing else
// on screen says the last two, so the titles are cut to leave room for them.
func (m *Model) frameEdge(w int) (title, mark, right string) {
	hidden := m.hiddenPanes()
	var notes []string // the most that fits is shown
	if m.shell.focus == BlockTerminal && m.shell.float == nil && !m.dockLit() {
		title, mark = m.sideTitle(w - 2)
		right = termFocusNote
		if m.mode == modeArrange {
			right = "arranging"
		} else if m.stepping() {
			right = "rewinding"
		} else if m.mode == modeCopy {
			right = "copy mode"
		} else if m.mode == modeGrab {
			right = "pick a letter"
		}
		if hidden == "" {
			spaces := 5 // edgeTitle's, without which it runs right on from the title
			if mark != "" {
				spaces++
			}
			if right == termFocusNote && ansi.StringWidth(title+mark+right)+spaces > w {
				right = "" // the lit border says it too
			}
			return title, mark, right
		}
		both := hidden + " · " + right
		if ansi.StringWidth(title+mark+both)+6 <= w { // edgeTitle's spaces, and mark's
			return title, mark, both
		}
	} else if back := m.frameBack(); back != "" {
		if hidden != "" {
			notes = append(notes, hidden+" · "+back, back)
		} else {
			notes = append(notes, back)
		}
	}
	if hidden != "" {
		notes = append(notes, hidden)
	}
	for _, note := range notes {
		if title, mark, ok := m.titleBeside(note, w); ok {
			return title, mark, note
		}
	}
	title, mark = m.sideTitle(w - 2)
	return title, mark, ""
}

// frameBack is how far back the session is scrolled, "" when it isn't or the
// edge says where the keys go instead.
func (m *Model) frameBack() string {
	if m.shell.focus == BlockTerminal && m.shell.float == nil && !m.dockLit() ||
		!m.scrolledBack() || m.scroll.tab != m.focused || m.termID() != m.focused {
		return ""
	}
	return m.linesBack()
}

// titleBeside is the session's title and its hidden side view's, cut to leave
// room for note at the right of an edge w cells wide, and whether there is any.
func (m *Model) titleBeside(note string, w int) (title, mark string, ok bool) {
	const least = 4                        // of the title
	room := w - 5 - ansi.StringWidth(note) // edgeTitle's spaces and one cell of edge
	title, mark = m.sideTitle(room)
	if mark == "" {
		title = ansi.Truncate(title, max(room, least), "…")
	}
	return title, mark, ansi.StringWidth(title+mark) < room || mark == "" && ansi.StringWidth(title) <= room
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
	return strings.Join(m.titleParts(tab), crumbSep)
}

// titleParts is what titleOf joins, the session's own name last.
func (m *Model) titleParts(tab protocol.TabInfo) []string {
	name := cleanLine(tab.Name)
	if tab.Key == "" {
		name = tabTitle(tab) // the server names it after its role (openSession)
	}
	if h := harnessWord(m.projects, tab); h != "" {
		name = h
	}
	if tab.ProjectID == "" {
		return []string{topLevelHeading, name}
	}
	parts := []string{m.projectName(tab.ProjectID), name}
	// A repo's own project is called what the repo is, so that's said once.
	if repo := m.inProjectRepo(tab).Repo; repo != "" && repo != m.projectInfo(tab.ProjectID).Home {
		parts = append([]string{repoLabel(m.projects, repo)}, parts...)
	}
	return parts
}

// frameColour is blue while the terminal has focus and the border colour
// otherwise, as for every other block: only the block the keys go to is lit.
// The repo's colour here made a session look as if it still had them. In a
// split a float over the panes has them too.
func (m *Model) frameColour() color.Color {
	_, split := m.shownSplit()
	if m.shell.focus == BlockTerminal && !m.dockLit() && !(split && m.shell.float != nil) {
		return m.theme.Focus
	}
	return m.theme.Border
}

// repoColour is a tab's repo colour, or the muted colour before the
// server has sent one.
func (m *Model) repoColour(tab protocol.TabInfo) color.Color {
	if tab.Colour == "" {
		return m.theme.Muted
	}
	return theme.Readable(quieter(lipgloss.Color(tab.Colour), m.theme.Muted), m.theme.Hardest)
}

// crumbSep is between the project and the session in the terminal's title.
const crumbSep = " › "

// quieter is c part of the way to muted, for a repo's colour: enough of it
// stays to tell one from another without it being the first thing A sees.
func quieter(c, muted color.Color) color.Color {
	r, g, b, _ := c.RGBA()
	mr, mg, mb, _ := muted.RGBA()
	mix := func(a, b uint32) uint8 { return uint8((a>>8*3 + b>>8*2) / 5) }
	return color.RGBA{R: mix(r, mr), G: mix(g, mg), B: mix(b, mb), A: 255}
}
