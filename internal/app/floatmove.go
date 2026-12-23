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
// terminal has nothing open (see leftBehind). The palette and help wait
// with the window like any float, but stay up at the end of it (staysUp).

import (
	"cmp"
	"slices"
	"strconv"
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
	if m.picked && m.project == m.pickedTo && m.project != m.shell.view.project {
		m.shell.view.project = "" // the window is in the project picked, with nothing open in it perhaps
	}
	if m.project != was {
		m.fellAway = ""
	}
	if tabs, _ := barorder.Tabs(m.allTabs, m.project); m.picked && m.project == m.pickedTo && (len(tabs) == 0 || m.projectOf(m.focused) == m.project) {
		m.picked = false // with a tab there since A picked it, the server names that next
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
	if m.leftBehind() && m.toldTab == m.focused && m.projectOf(m.focused) == m.project {
		// An earlier list left the window with nothing open, but A has gone
		// back to the tab since, and this list is the server's answer.
		m.settled()
		return
	}
	if m.project == was || m.shell.float == nil && m.leftTab == "" && !m.awaiting {
		return
	}
	if !m.awaiting && m.leftTab == "" && !m.floatHasFocus() && m.focused != "" && !m.isTab(m.focused) &&
		m.projectOf(cmp.Or(m.nextPane(m.focused), m.neighbour(old, was))) == m.project {
		return // the session under the float ended, and the server went to the next tab: so does the window
	}
	m.awaiting = false
	if asked {
		if m.leftBehind() && m.projectOf(m.focused) == m.project {
			m.settled() // an older list, of a project A picked and left, had the window with nothing open
		}
		return // A went to a tab there, and may have opened a float since
	}
	if f := m.openTabFloat(); (f == nil || !m.isTab(f.Tab())) && m.leftTab == "" && m.projectOf(m.focused) == m.project {
		return // the tab itself moved, or the window is back on it
	}
	if tabs, _ := barorder.Tabs(m.allTabs, m.project); len(tabs) == 0 {
		if f := m.openScope(); f != nil && f.project == m.project && f.scope == ProjectFloat {
			m.shell.backTab = m.focused // A opened it for this project, on the way here
		} else {
			m.movedUnder(m.focused)
		}
		m.leftTab = m.focused
		return
	}
	m.awaiting = true
	m.awaitSeq++
}

// showMoves notes where the show about to be sent takes the window: the
// project of the session open, as the server's follow has it. Whatever is in
// a float over it moves nothing, whoever it belongs to, and with nothing open
// the window doesn't move. One sent before an earlier move's list has come, or
// that of a project asked for, counts even when it goes back to the window's
// project: the server takes it last.
func (m *Model) showMoves() {
	if len(m.sentShown) == 0 {
		return
	}
	t, ok := m.tabInfo(m.sentShown[0].Tab)
	if !ok {
		return
	}
	if t.ProjectID != m.project || m.showMoved || m.picked {
		m.showMoved, m.showTo = true, t.ProjectID
	}
	m.picked = false
}

// goingTo reports whether the last show took the window to tab id's project
// and the list saying so hasn't come yet.
func (m *Model) goingTo(id string) bool {
	return m.showMoved && !m.leftBehind() && m.showTo == m.projectOf(id)
}

// goingEmpty reports whether the window has asked for a project that had no
// tabs, and the server hasn't answered: a show naming the tab it's on now would
// undo that. One opened there since doesn't count, as the window isn't on it.
func (m *Model) goingEmpty() bool {
	return m.picked && slices.ContainsFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == m.pickedTo })
}

// askProject asks the server to take the window to project id, "" the top
// level. Where an earlier show took the window no longer counts: the server
// may have sent one list for a move there and back, which showMoved still
// waits on.
func (m *Model) askProject(id string) {
	m.showMoved, m.fellAway = false, ""
	m.picked, m.pickedTo = id != m.project, id
	m.forumAsked, m.toldTab, m.tabLeft = "", "", true
	m.pickedAt, m.pickedTwo = m.now(), false
	m.askSeq++
	m.pickedID = "project-" + strconv.Itoa(m.askSeq)
	m.moves++
	m.send(protocol.Message{Type: protocol.TypeProject, ID: m.pickedID, Project: id, Asked: m.moves})
}

// pickLate is the project picked having gone unanswered for too long. One with
// a tab is asked for again, once: the tab may have opened just as the server
// left the window there with nothing open, which it then never names. Otherwise
// the wait ends, and the server is told the window is still where it was.
func (m *Model) pickLate() {
	if tabs, _ := barorder.Tabs(m.allTabs, m.pickedTo); len(tabs) > 0 && !m.pickedTwo {
		m.pickedAt, m.pickedTwo = m.now(), true
		m.send(protocol.Message{Type: protocol.TypeProject, ID: m.pickedID, Project: m.pickedTo})
		return
	}
	m.picked, m.notice = false, m.projectName(m.pickedTo)+" didn't open"
	m.stayedHere()
	m.sendShow()
}

// stayedHere opens the tab after the one A left for a project the window isn't
// going to after all, if theirs has gone meanwhile (see applyTabs). It reports
// whether there was one, and the caller tells the server.
func (m *Model) stayedHere() bool {
	if !m.leftBehind() || !m.isTab(m.focused) || m.projectOf(m.focused) != m.project {
		return false
	}
	m.settled()
	return true
}

// projectRefused is the server not taking the window to the project asked
// for. One that has just connected again is nowhere yet, so it goes to the
// tab A left for the project, or another when that has gone too.
func (m *Model) projectRefused() {
	m.picked = false
	if m.pickedID != m.rejoinID {
		if m.stayedHere() {
			m.sendShow()
		}
		return
	}
	if !m.leftBehind() {
		return
	}
	m.settled()
	if !m.isTab(m.focused) {
		m.fallTo(m.neighbour(nil, m.project))
	}
	m.syncShow()
}

// floatHasFocus reports whether the open float's tab is the server's focused
// tab. With no float, one that shows no tab or one whose tab hasn't come
// yet, that's the session in the terminal.
func (m *Model) floatHasFocus() bool {
	f := m.openTabFloat()
	return f != nil && f.Tab() != ""
}

// leftBehind reports whether the server is shown no tab although focus is
// still on one: the window is in an empty project, or was when it last sent
// a show.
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
	m.movedUnder(m.focused)
	m.sendShow()
}

// uncovered is a goto to tab id, which the window is on, with a float or a
// page over it: that closes as it does for a goto to any other tab, and stays up if that
// would (movedUnder), unless asked says A asked for it from the notes in the project float. With the
// window gone from id since, A's move stands.
func (m *Model) uncovered(id string, asked bool) {
	if id == "" || id != m.focused {
		return
	}
	if asked {
		if f, ok := m.shell.float.(*scopeFloat); ok && f.onNotes() {
			m.typedAway()
			m.dropFloats()
		}
		return // A has opened something else since: it stays
	}
	m.movedUnder(id)
	m.syncShow()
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
// window shows, so the two agree again. With nothing open in a project that
// has tabs, the window asks for the project, and the server goes to its
// last tab.
func (m *Model) awaitOver(msg awaitOverMsg) {
	if !m.awaiting || msg.seq != m.awaitSeq {
		return
	}
	m.awaiting = false
	if tabs, _ := barorder.Tabs(m.allTabs, m.project); m.leftBehind() && len(tabs) > 0 {
		m.askProject(m.project)
		return
	}
	if m.focused != "" && !m.isTab(m.focused) && !m.leftBehind() {
		m.fallTo(m.neighbour(nil, m.project)) // it went while the window waited
		m.showUnder()
		return
	}
	m.syncShow()
}
