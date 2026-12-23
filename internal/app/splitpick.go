package app

// This file is how Ash adds a tab to the split they're in and takes one out:
// the two steps, which a key and a drop share, and prefix s, which picks the
// tab in the palette and then asks which side it goes on.

import (
	"slices"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// AddPane puts tab on a side of the pane showing at, for a key or a drop. The
// keys stay where they are. It's false when refused, and the bottom bar says
// why.
func (m *Model) AddPane(tab, at string, side layout.Side) bool {
	why := m.SplitBeside(tab, at, side)
	if why != "" {
		m.notice = why
	}
	return why == ""
}

// TakeOutPane takes tab out of its split and leaves it running. The next pane
// gets the keys if tab had them, so the split stays on screen. The bottom bar
// says the tab is still open.
func (m *Model) TakeOutPane(tab string) {
	i := m.splitWith(tab)
	if i < 0 {
		return
	}
	if tab == m.focused {
		m.focusAsInput(m.paneAfter(m.splits[i]))
	}
	m.LeaveSplit(tab)
	t, _ := m.tabInfo(tab)
	m.notice = sessionName(m.projects, t) + " is out of the split, and still open"
}

// paneAfter is the tab of split that takes the keys from the focused one: as
// when that closes, or the first other with no room to show them.
func (m *Model) paneAfter(split layout.Panes) string {
	if others := m.otherPanes(); len(others) > 0 {
		return others[0].Tab
	}
	tabs := split.Tabs()
	return tabs[slices.IndexFunc(tabs, func(id string) bool { return id != m.focused })]
}

// sidesFor is the sides of the pane showing at with room for tab, the one enter
// takes first. tab is "" before one is picked.
func (m *Model) sidesFor(tab, at string) []layout.Side {
	if tab == "" {
		tab = "new"
	}
	var out []layout.Side
	for _, side := range []layout.Side{layout.SideRight, layout.SideDown, layout.SideLeft, layout.SideUp} {
		if m.splitFits(m.besideIn(tab, at, side)) {
			out = append(out, side)
		}
	}
	return out
}

// paneName is what tab t is called in a list of every project's tabs.
func (m *Model) paneName(t protocol.TabInfo) string {
	if m.isHarness(t) {
		return m.harnessName(t)
	}
	name := titleAndKey(t)
	switch t.Kind {
	case "forum":
		name = "Forum"
	case "board":
		name = "Board"
	case "notes":
		name = "Notes"
	}
	project := "Top level"
	if t.ProjectID != "" {
		project = projectShort(m.projectInfo(t.ProjectID))
	}
	return name + " · " + project
}
