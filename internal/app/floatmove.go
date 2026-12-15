package app

// This file is what happens to the floats, and to what the server is told
// the window shows, when the server moves the window to another project.
//
// The server sends the new project's list first and the screen naming the
// tab it goes to after that, once the tab is resized. A show in between
// stops that screen ever coming, and one naming the old tab takes the
// window back. So with a float up (or nothing open) the window stays as it
// is at the list and sends no show until the screen comes. The server still
// shows the old tabs until then, so what's drawn and where keys go agree.
// No screen comes for a move the window asked for itself, with a show, so
// it doesn't wait for one then (see showMoves).
// A project with no tabs has no such screen: the floats close and the
// terminal has nothing open (see leftBehind).

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/protocol"
)

// awaitFor is how long the window waits for the server's tab. It is only
// reached when that tab can't come, such as when a show already on its way
// crossed the list.
const awaitFor = 10 * time.Second

// awaitOverMsg ends wait seq, if it is still the one going on.
type awaitOverMsg struct{ seq int }

// projectMoved is the floats' part as a tab list moves the window from
// project was to m.project. old is the tabs before the list. The caller's
// syncShow tells the server.
func (m *Model) projectMoved(was string, old []protocol.TabInfo) {
	if m.project != was {
		m.fellAway = ""
	}
	if m.rejoining {
		// The server starts a new connection at the top level, until the
		// window's show tells it where the window is.
		m.rejoining = m.project == "" && m.leftTab == "" && m.projectOf(m.focused) != ""
		return
	}
	asked := m.showMoved && m.project != was && m.project == m.showTo
	if asked {
		m.showMoved = false
	}
	if m.project == was || m.shell.float == nil && m.leftTab == "" && !m.awaiting {
		return
	}
	if !m.awaiting && m.leftTab == "" && !m.floatHasFocus() && m.focused != "" && !m.isTab(m.focused) &&
		m.projectOf(m.neighbour(old, was)) == m.project {
		return // the session under the float ended, and the server went to the next tab: so does the window
	}
	m.awaiting = false
	if asked {
		return // A went to a tab there, and may have opened a float since
	}
	if m.floatHere() {
		return // opening it is what moved the window (another project's harness)
	}
	if m.openTabFloat() == nil && m.leftTab == "" && m.projectOf(m.focused) == m.project {
		return // the tab itself moved, or the window is back on it
	}
	if tabs, _ := barorder.Tabs(m.allTabs, m.project); len(tabs) == 0 {
		m.leaveFloats()
		m.leftTab = m.focused
		return
	}
	m.awaiting = true
	m.awaitSeq++
}

// showMoves notes where the show about to be sent takes the window: the
// project of the tab it focuses (a space's is its owner's), as the server's
// follow has it. The main harness only moves the window when it's the
// session open, and a panel never does. One sent before an earlier move's
// list has come counts even when it goes back to the window's project.
func (m *Model) showMoves() {
	id := m.sentFocused
	if i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.ID == id }); i >= 0 {
		id = m.floats[i].FloatOf
	}
	t, ok := m.tabInfo(id)
	if !ok || t.Role == "harness" && m.sentShown[0].Tab != id {
		return
	}
	if t.ProjectID != m.project || m.showMoved {
		m.showMoved, m.showTo = true, t.ProjectID
	}
}

// askProject asks the server to take the window to project id, "" the top
// level. Where an earlier show took the window no longer counts: the server
// may have sent one list for a move there and back, which showMoved still
// waits on.
func (m *Model) askProject(id string) {
	m.showMoved, m.fellAway = false, ""
	m.handBack = handBack{}
	m.send(protocol.Message{Type: protocol.TypeProject, Project: id})
}

// floatHasFocus reports whether the open float's tab is the server's focused
// tab. With no float, one that shows no tab or one whose tab hasn't come
// yet, that's the session in the terminal.
func (m *Model) floatHasFocus() bool {
	f := m.openTabFloat()
	return f != nil && f.Tab() != ""
}

// floatHere reports whether the open float shows a tab of the window's
// project, or of a tab there.
func (m *Model) floatHere() bool {
	f := m.openTabFloat()
	if f == nil {
		return false
	}
	id := f.Tab()
	if i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.ID == id }); i >= 0 {
		id = m.floats[i].FloatOf
	} else if s := m.openSpaceFloat(); s != nil {
		id = s.owner // its own tab isn't made yet
	}
	return m.isTab(id) && m.projectOf(id) == m.project
}

// leftBehind reports whether the server is shown no tab although focus is
// still on one: the window went to an empty project with a float up.
// Showing that tab again would take the window back to its project, so the
// terminal has nothing open until A or the server goes to a tab.
func (m *Model) leftBehind() bool { return m.leftTab != "" && m.leftTab == m.focused }

// settled ends the wait for the server's tab, and nothing being open: the
// window is going to a tab.
func (m *Model) settled() { m.awaiting, m.leftTab = false, "" }

// serverNamed is the server saying the window is on the tab it's already
// on, which counts when the window waited to hear it or had nothing open.
func (m *Model) serverNamed() {
	if !m.awaiting && !m.leftBehind() {
		return
	}
	m.settled()
	m.leaveFloats()
	m.sendShow()
}

// awaitTick times a wait that has just started, nil for none.
func (m *Model) awaitTick() tea.Cmd {
	if !m.awaiting || m.awaitTimed == m.awaitSeq {
		return nil
	}
	m.awaitTimed = m.awaitSeq
	msg := awaitOverMsg{m.awaitSeq}
	return tea.Tick(awaitFor, func(time.Time) tea.Msg { return msg })
}

// awaitOver gives up on the server's tab: the server is told what the
// window shows, so the two agree again.
func (m *Model) awaitOver(msg awaitOverMsg) {
	if !m.awaiting || msg.seq != m.awaitSeq {
		return
	}
	m.awaiting = false
	if m.focused != "" && !m.isTab(m.focused) && !m.leftBehind() {
		m.fallTo(m.neighbour(nil, m.project)) // it went while the window waited
		m.showUnder()
		return
	}
	m.syncShow()
}
