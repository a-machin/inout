package app

// This file is the shell's selection: where the window is (what column 2
// shows, the window's project and the open session), how the blocks change
// it, and who gets told when it changes. (selection.go is the terminal's
// text selection, which is another thing.)

import (
	"cmp"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
)

// Selection is where the window is now.
func (m *Model) Selection() Selection {
	tab := m.focused
	if m.nothingOpen() {
		tab = ""
	}
	return Selection{Scope: m.shell.scope, Project: m.project, Tab: tab, Viewing: m.viewing()}
}

// SelectProject switches the whole screen to project id ("" the top
// level), landing on the session that project last had open (in this
// window, else as the server remembers from before it started), else the
// first column 2 lists (not the forum, the main agent or the top level's
// harness, which have rows of their own), else as landProject does (a
// project with only those, or none: the server switches the window). The top
// level with no loose tabs shows its notes, as its harness is another place.
// Column 2 goes back to listing a project.
func (m *Model) SelectProject(id string) tea.Cmd {
	m.dropFloats()
	return m.toProject(id)
}

// intoProject is SelectProject for a project the user has picked by name: what
// they type next is for the session, forum or board it opens. With nothing open
// there the sessions list has the keys.
func (m *Model) intoProject(id string) tea.Cmd {
	cmd := m.SelectProject(id)
	m.keysInto(id)
	return cmd
}

// keysInto gives the keys to what project id has just opened, and has the bottom
// bar say how to get to its sessions list (listHint).
func (m *Model) keysInto(id string) {
	_, _, coming := m.fixedComing()
	opened := m.focused != "" && !m.goingEmpty() && (!m.nothingOpen() || m.projectOf(m.focused) == id)
	if !opened && !coming {
		m.Focus(BlockList)
		return
	}
	m.Focus(BlockTerminal)
	if opened {
		m.wentInto = m.focused
	}
}

// listHint is the key for the sessions list, for the bottom bar once the user has
// picked a project and until they type in what it opened. With the list out of
// sight that's the key that brings it out, but in a split that key goes to the
// next pane.
func (m *Model) listHint() (Hint, bool) {
	if m.wentInto == "" || m.focused != m.wentInto || !m.set.KeyHints ||
		m.mode != modeTab || m.shell.float != nil || m.shell.focus != BlockTerminal || m.dockKeys() || !m.focusable(BlockList) {
		return Hint{}, false
	}
	a, label := keys.FocusList, "sessions list"
	if !m.shellLayout().Columns() {
		if m.paneTowards(dirLeft) == "" && m.blockTowards(dirLeft) == BlockList {
			a = keys.FocusLeft
		} else {
			label = "projects list"
		}
	}
	k := m.rowKey(a)
	return Hint{Key: k, Label: label, Action: a}, k != ""
}

// toProject is SelectProject with the open float left to the caller.
func (m *Model) toProject(id string) tea.Cmd {
	m.shell.scope = ScopeProject
	if id == m.shell.view.home {
		m.shell.view.project = "" // the home itself
	}
	last := m.shell.lastTab[id]
	if last != "" && last == m.topHarnessID() {
		last = m.lastSession(id) // the main harness has a row of its own in column 1
	}
	if last != "" && m.isTab(last) && m.projectOf(last) == id {
		m.goToTab(last)
	} else if t := m.serverLastTab(id); t != "" {
		m.goToTab(t)
	} else if rows := barorder.Rows(m.allTabs, m.projects, id); len(rows) > 0 {
		m.goToTab(rows[0].Tab)
	} else if id == "" {
		m.showFixed(id, "notes")
	} else {
		m.landProject(id)
	}
	m.refocus()
	m.selectionMoved()
	return nil
}

// serverLastTab is the tab of project id A was last on as the server has
// it, "" when it has none or the tab has gone.
func (m *Model) serverLastTab(id string) string {
	for _, p := range m.projects {
		if p.ID == id && p.LastTab != "" && m.isTab(p.LastTab) && m.projectOf(p.LastTab) == id {
			return p.LastTab
		}
	}
	return ""
}

// SelectEverything picks the Everything block's view for column 2. The
// window stays where it is; there's no Session block while it's picked.
func (m *Model) SelectEverything() tea.Cmd {
	m.letFixedGo()
	nothing := m.nothingOpen()
	m.shell.scope = ScopeEverything
	m.refocus() // the Session block goes
	if !m.awaiting {
		m.leftTab = "" // a tab an empty project left out shows again
		if nothing {
			m.sentShown, m.sentHidden = nil, nil // the server has it left out too, whatever the last show said
		}
		if m.focused != "" && !m.isTab(m.focused) {
			m.setFocus(m.neighbour(nil, m.project)) // unless it has closed since
		}
		if m.picked {
			m.sentShown, m.sentHidden = nil, nil // the server leaves the tab for the project picked, and has to be told again
		}
	}
	m.syncShow()
	m.selectionMoved()
	return nil
}

// SelectTab opens tab id in the terminal (the server moves the window into
// its project). The scope stays as it was: from Everything's lists, column
// 2 stays on them.
func (m *Model) SelectTab(id string) tea.Cmd {
	if id == "" {
		return nil
	}
	m.dropFloats()
	m.goToTab(id)
	m.refocus()
	m.selectionMoved()
	return nil
}

// OnSelect registers f to be called whenever the selection changes, with
// where it was and where it is now: after SelectTab, SelectProject and
// SelectEverything, and when a server message moves the window to another
// project or tab. They are also told at the end of every Update, whatever
// the message was (a key, a click, the server). Several may be registered;
// each is called in turn.
func (m *Model) OnSelect(f func(prev, now Selection)) {
	m.shell.onSelect = append(m.shell.onSelect, f)
}

// selectionMoved tells the OnSelect listeners when the selection isn't
// what they were last told.
func (m *Model) selectionMoved() {
	m.viewMoved()
	now := m.Selection()
	prev := m.shell.told
	if now == prev {
		return
	}
	m.shell.told = now
	m.placesMoved(prev, now)
	m.shell.list.stepMoved(prev, now)
	for _, f := range m.shell.onSelect {
		f(prev, now)
	}
}

// serverMoved is the selection's part after each server message: the
// window's project and focused tab may have moved. Each project's last
// open session is kept here, as only the server's word says the window is
// really there: the focused tab counts once the window's project is the
// tab's own, so a press still on its way to the server never counts. A
// remembered tab that has gone, or moved to another project, is forgotten.
func (m *Model) serverMoved() {
	for p, t := range m.shell.lastTab {
		if !m.isTab(t) || m.projectOf(t) != p {
			delete(m.shell.lastTab, p)
		}
	}
	if m.focused != "" && m.isTab(m.focused) && m.projectOf(m.focused) == m.project {
		m.shell.lastTab[m.project] = m.focused
		m.keepSession()
	}
	m.refocus()
	m.selectionMoved()
}

// nothingOpen reports whether the terminal has nothing open although the
// window still focuses a tab: the window's project has no tabs (picked
// from column 1, say) and the server left focus on a tab of another
// project. The terminal then draws nothing, titles itself Nothing open,
// and keys meant for its program go nowhere rather than to a session in
// another project. With Everything picked the open tab is any project's,
// so that never applies. It also has nothing open after a float closed over
// such a project, whatever has been made there since (leftBehind).
func (m *Model) nothingOpen() bool {
	if m.leftBehind() {
		return true
	}
	if m.fellAway != "" && m.fellAway == m.focused {
		return false // the project emptied under a float: the window goes there as it closes
	}
	if m.rejoining || m.shell.scope != ScopeProject || m.focused == "" || !m.isTab(m.focused) || m.projectOf(m.focused) == m.project {
		return false
	}
	tabs, _ := barorder.Tabs(m.allTabs, m.project)
	return len(tabs) == 0
}

// nothingOpenTerm reports whether the focused terminal is the tab under
// nothingOpen: not a float shown over it.
func (m *Model) nothingOpenTerm() bool {
	return m.openTabFloat() == nil && m.nothingOpen() && m.termID() == m.focused
}

// keysNowhere reports whether what's typed in the terminal has nothing to go
// to: nothing is open, or A is on the way to a project with no tabs, and the
// session they left is still the one on screen. A tab gone to from there has the
// keys at once, though the window's project is only as new as the server's list.
func (m *Model) keysNowhere() bool {
	return m.nothingOpenTerm() && !m.goingTo(m.focused) || m.openTabFloat() == nil && m.goingEmpty()
}

// refocus moves focus off a block that can't have it any more: from
// the Session block (gone while Everything is picked) to the list above it,
// and otherwise (the window is zoomed, say) to the terminal.
func (m *Model) refocus() {
	f := m.shell.focus
	if f == BlockTerminal || f == BlockNone || m.focusable(f) {
		return
	}
	// A close question in the Session block goes with it, and the y that
	// answers it mustn't be typed into the program, so then the list has the
	// keys in the strip too.
	sh := m.shellLayout()
	if f == BlockSession && (sh.Mode == layout.ShellFull || sh.Columns() && m.shell.session.asking) && m.focusable(BlockList) {
		m.Focus(BlockList)
		return
	}
	m.Focus(BlockTerminal)
}

// Standing is where the window is: the tab the terminal has open ("" for
// nothing), the window's project, and the open float's tab ("" for none,
// "starting" until it has one). It's for internal/server's tests, which join
// a real window to a real server and check that the two agree.
func (m *Model) Standing() (tab, project, float string) {
	if !m.nothingOpen() {
		tab = m.focused
	}
	if f := m.openTabFloat(); f != nil {
		float = cmp.Or(f.Tab(), "starting")
	}
	return tab, m.project, float
}
