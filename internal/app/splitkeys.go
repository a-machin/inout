package app

// This file is the quick keys for a split: one key after the prefix to put the
// last session, the main agent or a new tab beside this one, and the keys that
// fill, even out, swap and resize the panes without arranging first.

import (
	"slices"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// What the bottom bar says when one of them does nothing.
const (
	noLastToAdd  = "No previous tab to put here"
	noMainOpen   = "This project's harness isn't open"
	isMainAgent  = "This is the project's harness"
	paneFills    = "This pane fills the panel"
	paneHadGone  = "The pane it was for has closed, so it opened on its own"
	paneRoomGone = "There's no room beside that pane now, so it opened on its own"
)

// direct is the action key k does on its own, if any. The keys that need a
// split are InOut's only while the open session is in one and has the keys
// itself: anywhere else they're the program's, as if InOut hadn't got them. So
// are those a terminal may send for another key (soundsLike). While a tab is on
// its way they're kept for it like any other, and sendTyped decides.
func (m *Model) direct(k string) (keys.Action, bool) {
	a, ok := m.keymap.Direct(k)
	if ok && a.InSplitOnly() && (!m.inSplit() || m.forTab() || !m.paneKey(k)) {
		return "", false
	}
	return a, ok
}

// paneKey reports whether k is a key that's InOut's while in a split, in this
// terminal.
func (m *Model) paneKey(k string) bool {
	a, ok := m.keymap.Direct(k)
	return ok && a.InSplitOnly() && (m.namesKeys || !soundsLike(k))
}

// soundsLike reports whether k may be another key's bytes in a terminal that
// doesn't name each key it sends: some send ctrl+alt+backspace as ctrl+alt+h.
// The other three go with h, as they'd be little use without it.
func soundsLike(k string) bool {
	return slices.Contains([]string{"ctrl+alt+h", "ctrl+alt+j", "ctrl+alt+k", "ctrl+alt+l"}, keys.CanonKey(k))
}

// inSplit reports whether the keys go to a session that's in a split, whether
// or not all of it is on screen.
func (m *Model) inSplit() bool {
	return m.shell.float == nil && m.shell.focus == BlockTerminal && !m.dockKeys() && !m.nothingOpen() && m.splitWith(m.focused) >= 0
}

// splitKey does a, one of the actions of the prefix menu's Split group or a
// resize, and reports whether it's one.
func (m *Model) splitKey(a keys.Action) bool {
	switch a {
	case keys.SplitLast:
		m.splitLast()
	case keys.SplitMain:
		m.splitMain()
	case keys.ShellRight:
		m.newBeside("shell", layout.SideRight)
	case keys.ShellBelow:
		m.newBeside("shell", layout.SideDown)
	case keys.ClaudeBeside:
		m.newBeside("claude", layout.SideRight, layout.SideDown, layout.SideLeft, layout.SideUp)
	case keys.FillPanel:
		m.fillPanel()
	case keys.TakeOutPane:
		if m.toPanes() {
			m.TakeOutPane(m.focused)
		}
	case keys.LastPane:
		m.lastPane()
	case keys.EvenPanes:
		if split, ok := m.panesToChange(); ok {
			m.rearrange(even(split))
		}
	case keys.SwapPrevious:
		m.swapPane(-1)
	case keys.SwapNext:
		m.swapPane(1)
	case keys.ResizeLeft:
		m.resizeKey(layout.SideLeft)
	case keys.ResizeDown:
		m.resizeKey(layout.SideDown)
	case keys.ResizeUp:
		m.resizeKey(layout.SideUp)
	case keys.ResizeRight:
		m.resizeKey(layout.SideRight)
	default:
		return false
	}
	return true
}

// toPanes gives the keys to the open session, whose split a key is about. It's
// false when that's in none, and the bottom bar says so.
func (m *Model) toPanes() bool {
	switch {
	case !m.isTab(m.focused) || m.nothingOpen():
		m.notice = noSplitSession
		return false
	case m.splitWith(m.focused) < 0:
		m.notice = notSplit + " · " + m.keyOr(keys.SplitPane) + " splits it"
		return false
	}
	m.dockLeave()
	m.Focus(BlockTerminal)
	return true
}

// panesToChange is the split on screen, for a key that changes where its panes
// go. It's false when the user couldn't see that, and the bottom bar says why.
func (m *Model) panesToChange() (layout.Panes, bool) {
	if !m.toPanes() {
		return layout.Panes{}, false
	}
	split, shown := m.shownSplit()
	if !shown {
		m.notice = noSplitRoom
		if m.filled[m.focused] {
			m.notice = paneFills
		}
	}
	return split, shown
}

func (m *Model) resizeKey(side layout.Side) {
	if split, ok := m.panesToChange(); ok {
		m.resizePane(split, side)
	}
}

// fillPanel fills the session panel with the pane that has the keys, or shows
// its whole split again.
func (m *Model) fillPanel() {
	if !m.toPanes() {
		return
	}
	_, shown := m.shownSplit()
	switch {
	case m.filled[m.focused]:
		delete(m.filled, m.focused)
	case !shown:
		m.notice = noSplitRoom
		return
	default:
		if m.filled == nil {
			m.filled = map[string]bool{}
		}
		m.filled[m.focused] = true
	}
	m.syncShow()
}

// swapPane swaps the pane with the keys with the one by places after it, left
// to right and top to bottom, and round from the last to the first. The keys
// stay in the same tab.
func (m *Model) swapPane(by int) {
	split, ok := m.panesToChange()
	if !ok {
		return
	}
	tabs := split.Tabs()
	to := (slices.Index(tabs, m.focused) + by + len(tabs)) % len(tabs)
	m.rearrange(split.Swapped(m.focused, tabs[to]))
}

// even is p with every pane of a group the same size.
func even(p layout.Panes) layout.Panes {
	p.Kids = slices.Clone(p.Kids)
	for i, k := range p.Kids {
		k = even(k)
		k.Share = 1
		p.Kids[i] = k
	}
	return p
}

// splitLast puts the tab the user was last in, that isn't a pane here already, beside
// this one: a session, a main agent, or the notes, a forum or a board, which
// recentTabs leaves out. The window's own visits go when it closes, and the
// saved sessions are next.
func (m *Model) splitLast() {
	if !m.isTab(m.focused) || m.nothingOpen() {
		m.notice = noSplitSession
		return
	}
	here := layout.OnePane(m.focused)
	if i := m.splitWith(m.focused); i >= 0 {
		here = m.splits[i]
	}
	for _, id := range append(slices.Clone(m.visited), m.recentTabs()...) {
		if !here.Has(id) && m.isTab(id) {
			m.addBeside(id, layout.SideRight, layout.SideDown, layout.SideLeft, layout.SideUp)
			return
		}
	}
	m.notice = noLastToAdd
}

// splitMain puts the main agent of the open session's project on its left, or
// takes it out of the split again.
func (m *Model) splitMain() {
	if !m.isTab(m.focused) || m.nothingOpen() {
		m.notice = noSplitSession
		return
	}
	agent := m.fixedTab(m.projectOf(m.focused), "harness")
	switch {
	case agent == "":
		m.notice = noMainOpen
	case agent == m.focused:
		m.notice = isMainAgent
	case m.splitWith(agent) >= 0 && m.splitWith(agent) == m.splitWith(m.focused):
		m.TakeOutPane(agent)
	default:
		m.addBeside(agent, layout.SideLeft, layout.SideUp, layout.SideRight, layout.SideDown)
	}
}

// addBeside puts tab on the first of sides of the open session with room for
// it, and says when that takes it from another split.
func (m *Model) addBeside(tab string, sides ...layout.Side) {
	side, ok := m.firstSide(tab, sides)
	if !ok {
		m.notice = noPaneRoom
		return
	}
	m.putInPane(paneTab{tab: tab}, m.focused, side)
}

// firstSide is the first of sides of the open session with room for tab, "" for
// a new one.
func (m *Model) firstSide(tab string, sides []layout.Side) (layout.Side, bool) {
	fit := m.sidesFor(tab, m.focused)
	i := slices.IndexFunc(sides, func(s layout.Side) bool { return slices.Contains(fit, s) })
	if i < 0 {
		return 0, false
	}
	return sides[i], true
}

// besidePane is the pane a new tab was asked for beside, and on which side.
type besidePane struct {
	tab  string
	side layout.Side
}

// newBeside asks for a new tab of kind in a pane on the first of sides of the
// open session with room. It takes the keys when it comes.
func (m *Model) newBeside(kind string, sides ...layout.Side) {
	if !m.isTab(m.focused) || m.nothingOpen() {
		m.notice = noSplitSession
		return
	}
	side, ok := m.firstSide("", sides)
	if !ok {
		m.notice = noPaneRoom
		return
	}
	at := m.focused
	m.askNewTab(protocol.Message{Kind: kind, Tab: at}) // its project and folder, whatever column 2 lists
	ask := &m.newAsks[len(m.newAsks)-1]
	ask.beside, ask.project = &besidePane{at, side}, m.projectOf(at)
}

// putBeside puts new tab id in the pane it was asked for, before the window
// goes to it. When that can't be any more it's a tab on its own.
func (m *Model) putBeside(id string, at *besidePane) {
	switch {
	case at == nil:
	case !m.isTab(at.tab):
		m.notice = paneHadGone
	case m.SplitBeside(id, at.tab, at.side) != "":
		m.notice = paneRoomGone
	}
}

// followVisited notes the tab with the keys as the last one the user was in, for
// lastPane. It runs after every message, so it does nothing until that changes.
func (m *Model) followVisited() {
	if m.focused == "" || len(m.visited) > 0 && m.visited[0] == m.focused || m.shell.focus != BlockTerminal || m.nothingOpen() {
		return
	}
	m.visited = slices.DeleteFunc(recentFirst(m.focused, m.visited), func(id string) bool { return !m.isTab(id) })
}

// lastPane goes to the pane of this split the user was in before this one, or to the
// next one when they've been in no other.
func (m *Model) lastPane() {
	if !m.toPanes() {
		return
	}
	split := m.splits[m.splitWith(m.focused)]
	to := m.paneAfter(split)
	if i := slices.IndexFunc(m.visited, func(id string) bool { return id != m.focused && split.Has(id) }); i >= 0 {
		to = m.visited[i]
	}
	if m.mode == modeArrange {
		m.focusAsInput(to) // still arranging, as the focus keys leave it
		return
	}
	m.goToTab(to)
}
