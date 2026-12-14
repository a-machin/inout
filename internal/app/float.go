package app

// This file is the floating space: each tab's own row of floating
// terminals (space tabs), shown in a box over the tab area with Ctrl+\.
// While it shows, the space tab showing is the focused terminal: keys,
// paste, copy mode, scrolling back and the gutter all work on it. Next,
// previous, new and close act on the space, changing the main tab any other
// way hides it, and the tab under it keeps updating.

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// The box is inset these percentages of the tab area from its left and
// right, its top, and its bottom.
const floatSidePct, floatTopPct, floatBottomPct = 8, 8, 10

// heldMax is the most bytes of keys and pastes held for a float being made.
const heldMax = 4 << 10

// floatTooSmall is the strip's notice when the tab area can't fit the box.
const floatTooSmall = "The window is too small for the floating space"

// floatMinRows is the fewest rows the box takes when the tab area has them:
// its border, its row of space tabs, a row of terminal and its row of keys.
const floatMinRows = 5

// spaceAsk is a new space tab asked for (by the new message's id) for
// owner, of space (a plugin's, else ""), that hasn't come yet. A popover's
// (pop) stays once it has come, as tab, for as long as it shows. One let go
// of before it came is forgotten: the popover comes and stays hidden.
type spaceAsk struct {
	id, owner, space string
	pop              bool
	tab              string
}

// floatFor is the id of owner's first float, or "" when it has none. A
// popover isn't one of its floats: it shows only when asked for.
func (m *Model) floatFor(owner string) string {
	if space := m.spaceTabs(owner); len(space) > 0 {
		return space[0].ID
	}
	return ""
}

// popoverAsk is where the focused tab's popover, asked for and not let go
// of, is in spaceAsks, or -1 when it has none.
func (m *Model) popoverAsk() int {
	if m.focused == "" {
		return -1
	}
	return slices.IndexFunc(m.spaceAsks, func(a spaceAsk) bool { return a.pop && a.owner == m.focused })
}

// popoverUp reports whether a popover shows, or is being made to show.
func (m *Model) popoverUp() bool { return m.floatShown && m.popoverAsk() >= 0 }

// hidePopover hides the popover that shows, or is being made, and gives the
// keys back to the tab. Its program keeps running for the next open.
func (m *Model) hidePopover() {
	m.hideFloat()
	m.syncShow()
}

// letGoOfPopover forgets the focused tab's popover ask, so the popover no
// longer shows. Its program keeps running; one that hasn't come yet comes
// and stays hidden.
func (m *Model) letGoOfPopover() {
	if i := m.popoverAsk(); i >= 0 {
		m.spaceAsks = slices.Delete(m.spaceAsks, i, i+1)
	}
}

// popoverTab is owner's popover tab of space, or "" when it has none.
func (m *Model) popoverTab(owner, space string) string {
	for _, t := range m.floats {
		if _, _, pop := m.popoverSize(t); pop && t.FloatOf == owner && spaceID(t) == space {
			return t.ID
		}
	}
	return ""
}

// spaceTabs is owner's floats, its space tabs, in the order they were made.
// Popovers aren't space tabs: they have no place in the space's row.
func (m *Model) spaceTabs(owner string) []protocol.TabInfo {
	var out []protocol.TabInfo
	for _, t := range m.floats {
		if _, _, pop := m.popoverSize(t); owner != "" && t.FloatOf == owner && !pop {
			out = append(out, t)
		}
	}
	return out
}

// shownFloat is the space tab on screen, while the space shows: the
// focused tab's popover asked for, else its space tab that showed last when
// it's still there, else its first. It is "" until the server has made one.
func (m *Model) shownFloat() string {
	if !m.floatShown {
		return ""
	}
	if i := m.popoverAsk(); i >= 0 {
		return m.spaceAsks[i].tab // "" while it's made: nothing else shows
	}
	if cur := m.floatCur[m.focused]; cur != "" && slices.ContainsFunc(m.floats, func(t protocol.TabInfo) bool {
		return t.ID == cur && t.FloatOf == m.focused
	}) {
		return cur
	}
	return m.floatFor(m.focused)
}

// showSpaceTab makes float id the one owner's space shows.
func (m *Model) showSpaceTab(owner, id string) {
	if m.floatCur == nil {
		m.floatCur = map[string]string{}
	}
	m.floatCur[owner] = id
}

// switchSpace moves the space to its next space tab (step 1) or the one
// before (step -1), going round at the ends. The main tab stays. A popover
// isn't a space: it hides, and the main tab moves as it would without it.
func (m *Model) switchSpace(step int) {
	if m.popoverUp() {
		m.hidePopover()
		// do's tea.Cmd is dropped: next and previous tab return nil.
		if step > 0 {
			m.do(keys.NextTab)
		} else {
			m.do(keys.PrevTab)
		}
		return
	}
	space := m.spaceTabs(m.focused)
	at := slices.IndexFunc(space, func(t protocol.TabInfo) bool { return t.ID == m.shownFloat() })
	if at < 0 || len(space) < 2 {
		return
	}
	m.pickSpaceTab(space[(at+step+len(space))%len(space)].ID)
}

// pickSpaceTab shows space tab id in the focused tab's space.
func (m *Model) pickSpaceTab(id string) {
	if id == m.shownFloat() {
		return
	}
	m.leaveCopy()
	m.showSpaceTab(m.focused, id)
	m.syncShow()
}

// newSpaceTab asks the server for another space tab in the focused tab's
// space: a terminal in the tab's folder, or with pin set, a tab showing that
// pin, or with space set, a plugin's space tab of that space (one already
// open just shows). The space shows, and the new one shows once it comes.
// A popover's space shows over the space, the one already running when the
// tab has one, hiding a popover that shows first. With a popover showing, a
// new terminal (no pin or space) is a new tab, as without it.
func (m *Model) newSpaceTab(pin, space string) {
	if m.focused == "" {
		return
	}
	if m.popoverUp() {
		m.hidePopover()
		if pin == "" && space == "" {
			m.do(keys.NewTab) // its tea.Cmd is dropped: new tab returns nil
			return
		}
	}
	pw, ph, pop := m.popoverSpace(space)
	if pop {
		tw, th := m.tabArea()
		if _, _, _, _, _, ok := popoverRect(tw, th, pw, ph, 0); !ok {
			m.notice = floatTooSmall
			return
		}
		m.leaveCopy() // it covers whatever float shows
	}
	if !m.floatShown {
		if !pop && !m.floatFits() {
			m.notice = floatTooSmall
			return
		}
		m.hideHarness() // one box over the tab at a time
		m.leaveCopy()
		m.floatShown = true
	}
	if pop {
		if tab := m.popoverTab(m.focused, space); tab != "" {
			m.spaceAsks = append(m.spaceAsks, spaceAsk{owner: m.focused, space: space, pop: true, tab: tab})
			m.syncShow()
			return
		}
	} else if pin != "" || space != "" {
		if i := slices.IndexFunc(m.spaceTabs(m.focused), func(t protocol.TabInfo) bool {
			return pin != "" && t.Pin == pin || space != "" && spaceID(t) == space
		}); i >= 0 {
			m.pickSpaceTab(m.spaceTabs(m.focused)[i].ID)
			m.syncShow()
			return
		}
	}
	m.floatSeq++
	id := "float-" + strconv.Itoa(m.floatSeq)
	m.spaceAsks = append(m.spaceAsks, spaceAsk{id: id, owner: m.focused, space: space, pop: pop})
	ask := protocol.Message{Type: protocol.TypeNew, ID: id, Kind: "shell", FloatOf: m.focused, Another: true, Pin: pin}
	if space != "" {
		ask = protocol.Message{Type: protocol.TypeNew, ID: id, FloatOf: m.focused, Space: space}
	}
	m.send(ask)
	m.syncShow()
}

// toggleSpace runs a plugin's command that opens space: the space hides
// when it shows the focused tab's space tab of that space, and otherwise
// shows on it, asking the server for one when the tab has none. A popover
// of space showing, or being made, hides.
func (m *Model) toggleSpace(space string) {
	if i := m.popoverAsk(); m.floatShown && i >= 0 && m.spaceAsks[i].space == space {
		m.hidePopover()
		return
	}
	if id := m.shownFloat(); id != "" {
		if i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.ID == id }); i >= 0 && spaceID(m.floats[i]) == space {
			m.hideFloat()
			m.syncShow()
			return
		}
	}
	m.newSpaceTab("", space)
}

// spaceHideFromServer hides the popover on space tab id, which a plugin
// asked for, when it is the one that shows.
func (m *Model) spaceHideFromServer(id string) {
	if m.popoverUp() && m.spaceAsks[m.popoverAsk()].tab == id {
		m.hidePopover()
	}
}

// spaceFromServer shows the floating space on space tab id, which a plugin
// opened, when it belongs to the focused tab. A popover shows over the
// space, hiding one that shows.
func (m *Model) spaceFromServer(id string) {
	i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.ID == id && t.FloatOf == m.focused })
	if m.focused == "" || i < 0 {
		return
	}
	if pw, ph, pop := m.popoverSize(m.floats[i]); pop {
		tw, th := m.tabArea()
		if _, _, _, _, _, ok := popoverRect(tw, th, pw, ph, 0); !ok {
			m.notice = floatTooSmall
			return
		}
		if m.shownFloat() != id {
			if m.popoverUp() {
				m.hideFloat()
			}
			m.hideHarness()
			m.leaveCopy()
			m.spaceAsks = append(m.spaceAsks, spaceAsk{owner: m.focused, space: spaceID(m.floats[i]), pop: true, tab: id})
			m.floatShown = true
		}
		m.syncShow()
		return
	}
	if !m.floatShown {
		if !m.floatFits() {
			m.notice = floatTooSmall
			return
		}
		m.leaveCopy()
		m.floatShown = true
	}
	m.pickSpaceTab(id)
	m.syncShow()
}

// spaceID is the space a plugin's space tab t is of, or "" for any other
// float.
func spaceID(t protocol.TabInfo) string {
	_, id, _ := strings.Cut(t.Space, "/")
	return id
}

// termID is the focused terminal: the harness or the float while it shows,
// otherwise the focused tab. It is "" while a harness or float that shows is
// still being made.
func (m *Model) termID() string {
	if m.harnessUp {
		return m.harnessTab
	}
	if m.floatShown {
		return m.shownFloat()
	}
	return m.focused
}

// termArea is the focused terminal's size in the window, gutter included.
func (m *Model) termArea() (w, h int) {
	if m.shownHarness() != "" {
		return m.harnessInner()
	}
	if m.shownFloat() != "" {
		return m.floatInner()
	}
	return m.tabArea()
}

// termShownRows is how many of the focused terminal's rows show in the
// window, from its top: all of them, but for a popover only those its box
// has drawn (see shownPopoverRect), so the mouse below the box isn't on it.
func (m *Model) termShownRows() int {
	if m.shownHarness() == "" {
		if _, _, _, h, _, ok := m.shownPopoverRect(); ok {
			return h - 2
		}
	}
	_, h := m.termArea()
	return h
}

// termOrigin is where the focused terminal's top left cell is in the window.
func (m *Model) termOrigin() (x, y int) {
	if m.shownHarness() != "" {
		bx, by, _, _ := m.harnessRect()
		return bx + 1, by + 2 // inside the border and below the title row
	}
	if m.shownFloat() != "" {
		bx, by, _, _ := m.floatRect()
		if m.shownPopover() {
			return bx + 1, by + 1 // inside the border: a popover has no row of space tabs
		}
		return bx + 1, by + 2 // inside the border and below the row of space tabs
	}
	return m.tabOrigin()
}

// floatRect is the box in the window: inset from the tab area's sides, top
// and bottom, but never fewer than floatMinRows rows when the area has them.
// A popover's box is at the top centre instead, as tall as its program has
// drawn (see popoverRect).
func (m *Model) floatRect() (x, y, w, h int) {
	tabW, tabH := m.tabArea()
	if px, py, pw, ph, _, ok := m.shownPopoverRect(); ok {
		ox, oy := m.tabOrigin()
		return ox + px, oy + py, pw, ph
	}
	side, top, bottom := tabW*floatSidePct/100, tabH*floatTopPct/100, tabH*floatBottomPct/100
	w, h = tabW-2*side, tabH-top-bottom
	if h < floatMinRows {
		h = min(floatMinRows, tabH) // floatFits keeps it from showing below that
		top = (tabH - h) / 2
	}
	ox, oy := m.tabOrigin()
	return ox + side, oy + top, w, h
}

// floatInner is the float's terminal size inside the box: less the border,
// the row of space tabs and the row of keys. A popover's is its width and
// height as far as the tab area allows, however few rows it has drawn.
func (m *Model) floatInner() (w, h int) {
	if _, _, pw, _, rows, ok := m.shownPopoverRect(); ok {
		return pw - 2, rows
	}
	_, _, bw, bh := m.floatRect()
	return max(bw-2, 1), max(bh-4, 1)
}

// floatFits reports whether the tab area has room for the box: for a
// popover showing or being made, room for its smallest size (see
// popoverRect).
func (m *Model) floatFits() bool {
	if i := m.popoverAsk(); m.floatShown && i >= 0 {
		pw, ph, _ := m.popoverSpace(m.spaceAsks[i].space)
		tw, th := m.tabArea()
		_, _, _, _, _, ok := popoverRect(tw, th, pw, ph, 0)
		return ok
	}
	_, tabH := m.tabArea()
	return tabH >= floatMinRows
}

// hideFloatIfTooSmall hides the floating space, saying why in the strip,
// when the tab area has shrunk below what the box needs: a smaller window,
// or the top bar taking a row.
func (m *Model) hideFloatIfTooSmall() {
	if m.floatShown && !m.floatFits() {
		m.hideFloat()
		m.notice = floatTooSmall
	}
}

// isTab reports whether id is a tab (not a float) the window knows.
func (m *Model) isTab(id string) bool {
	return slices.ContainsFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID == id })
}

// toggleFloat shows the focused tab's floating space, on the space tab that
// showed last, asking the server for a first one when the space is empty;
// or hides it. Its shells keep running.
func (m *Model) toggleFloat() {
	if m.focused == "" {
		return
	}
	if m.floatShown {
		m.hideFloat()
		m.syncShow()
		return
	}
	if !m.floatFits() {
		m.notice = floatTooSmall
		return
	}
	m.hideHarness() // one box over the tab at a time: the show below says so
	m.leaveCopy()
	m.floatShown = true
	m.askFloat()
	m.sendShow()
}

// closeFloat closes the space tab that shows, asking first when something
// runs in it (never for a pin's, which only shows the pin). The next one shows, or the one before when it was the last;
// closing the only one hides the space. The tab under it stays. A popover
// is closed the same way, asking first, and the tab shows again; one still
// being made only hides.
func (m *Model) closeFloat() {
	id, owner := m.shownFloat(), m.focused
	space := m.spaceTabs(owner)
	if m.popoverUp() {
		space = nil
		if i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.ID == id }); i >= 0 {
			space = m.floats[i : i+1]
		} else {
			m.hidePopover()
			return
		}
	}
	at := slices.IndexFunc(space, func(t protocol.TabInfo) bool { return t.ID == id })
	if at < 0 {
		return
	}
	close := func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeClose, Tab: id})
		if m.shownFloat() != id {
			return nil
		}
		if next := m.spaceNeighbour(space, at); next != "" {
			m.pickSpaceTab(next)
		} else {
			m.hideFloat()
			m.syncShow()
		}
		return nil
	}
	if !space[at].Running || space[at].Pin != "" {
		// A pin's space tab only shows the pin, so nothing is lost.
		close()
		return
	}
	label := m.spaceLabel(space[at], at)
	if m.popoverUp() {
		// A popover has no place in the space's row: its title in the
		// plugin's manifest, or its tab's name if its plugin has gone.
		label = space[at].Name
		if title := m.spaceTitle(spaceID(space[at])); title != "" {
			label = title
		}
	}
	m.ask("Close "+label+"?", "Its program stops.", "close", "keep it", modeTab, close)
}

// spaceNeighbour is the space tab to show once space[at] goes: the next in
// space that's still here, else the one before, else "".
func (m *Model) spaceNeighbour(space []protocol.TabInfo, at int) string {
	gone := space[at].ID
	still := func(id string) bool {
		return id != gone && slices.ContainsFunc(m.floats, func(t protocol.TabInfo) bool { return t.ID == id })
	}
	for _, t := range space[at+1:] {
		if still(t.ID) {
			return t.ID
		}
	}
	for i := at - 1; i >= 0; i-- {
		if still(space[i].ID) {
			return space[i].ID
		}
	}
	return ""
}

// spaceLabel is how space tab t, the at'th of its space, is named in the
// space's row and the question before closing it: "⌗ 1 zsh", "📌 3 <first
// line>" for a pin, or a plugin's space tab with its space's icon, "✎ 2
// Notes". One whose plugin has gone is drawn as a terminal.
func (m *Model) spaceLabel(t protocol.TabInfo, at int) string {
	mark := "⌗"
	switch {
	case t.Pin != "":
		mark = "📌"
	case t.Space != "":
		id := spaceID(t)
		if i := slices.IndexFunc(m.plugins.Spaces, func(sp protocol.PluginSpace) bool { return sp.ID == id }); i >= 0 {
			mark = m.plugins.Spaces[i].Icon
		}
	}
	return mark + " " + strconv.Itoa(at+1) + " " + t.Name
}

// hideFloat hides the float and lets go of anything typed for it. A
// popover showing, or being made, hides too: its program keeps running.
// Callers send the show.
func (m *Model) hideFloat() {
	m.letGoOfPopover()
	m.leaveCopy()
	m.floatShown = false
	m.dropHeld()
}

// toTerm sends a key or paste to the focused terminal. While the float is
// being made it is held, up to heldMax bytes, and sent once the float comes.
func (m *Model) toTerm(msg protocol.Message) {
	if m.panelKeys() {
		// The docked panel has the keys: its tab, or nowhere while the
		// server hasn't named it.
		if id := m.panelTabID(); id != "" {
			msg.Tab = id
			m.send(msg)
		}
		return
	}
	if id := m.termID(); id != "" {
		msg.Tab = id
		m.send(msg)
		return
	}
	starting := "The harness"
	if !m.harnessUp {
		if !m.floatShown || m.floatAsked == "" && m.popoverAsk() < 0 {
			return
		}
		starting = "The floating terminal"
	}
	n := len(msg.Text) + 1
	if msg.Key != nil {
		n += len(msg.Key.Text)
	}
	if m.heldBytes+n > heldMax {
		m.notice = starting + " is still starting, so typing past 4 KB was dropped"
		return
	}
	m.floatHeld = append(m.floatHeld, msg)
	m.heldBytes += n
}

// sendHeld sends what was typed while the float or the harness was being
// made, in order, once it shows.
func (m *Model) sendHeld() {
	id := m.shownHarness()
	if !m.harnessUp {
		id = m.shownFloat()
	}
	if id == "" || len(m.floatHeld) == 0 {
		return
	}
	for _, msg := range m.floatHeld {
		msg.Tab = id
		m.send(msg)
	}
	m.dropHeld()
}

func (m *Model) dropHeld() { m.floatHeld, m.heldBytes = nil, 0 }

// askFloat asks the server for the focused tab's first float when the space
// shows and is empty, unless it has already been asked. A popover showing,
// or being made, isn't the space: nothing is asked for under it.
func (m *Model) askFloat() {
	if !m.floatShown || m.focused == "" || m.floatFor(m.focused) != "" || m.floatAsked == m.focused || m.popoverAsk() >= 0 {
		return
	}
	m.floatSeq++
	m.floatAsked, m.floatAskID = m.focused, "float-"+strconv.Itoa(m.floatSeq)
	m.send(protocol.Message{Type: protocol.TypeNew, ID: m.floatAskID, Kind: "shell", FloatOf: m.focused})
}

// floatRefused deals with the server refusing a float: a new space tab
// asked for is forgotten, and when it is the first float asked for last
// (id), that ask is forgotten too. Then when the space shows with nothing in
// it and no other ask waits (a pin opened on an empty space, say), the space
// hides. A refusal of an earlier first float's ask changes nothing.
func (m *Model) floatRefused(id string) {
	n := len(m.spaceAsks)
	pop := m.popoverAsk()
	if pop >= 0 && m.spaceAsks[pop].id == id && m.floatShown {
		// The popover asked for won't come: back to the tab.
		m.spaceAsks = slices.Delete(m.spaceAsks, pop, pop+1)
		m.hideFloat()
		m.syncShow()
		return
	}
	m.spaceAsks = slices.DeleteFunc(m.spaceAsks, func(a spaceAsk) bool { return a.id == id })
	first := id == m.floatAskID && m.floatAsked != ""
	if !first && len(m.spaceAsks) == n {
		return
	}
	if first {
		m.floatAsked = ""
	}
	waiting := m.floatAsked == m.focused || slices.ContainsFunc(m.spaceAsks, func(a spaceAsk) bool {
		return a.owner == m.focused && a.tab == ""
	})
	if m.floatShown && m.shownFloat() == "" && !waiting {
		m.hideFloat()
		m.syncShow()
	}
}

// floatsChanged follows a new list of floats (old is the one before). When
// the space tab that showed (before) has gone, the next one in its space
// shows, or the space hides when none is left; when a popover that showed
// has gone, the float hides. A space tab or popover asked for that has come
// shows, and the asks of tabs that have gone are forgotten. A popover
// nobody here waits for (let go of before it came, a plugin's space/open,
// another window's) stays hidden, running.
func (m *Model) floatsChanged(before string, old []protocol.TabInfo) {
	has := func(list []protocol.TabInfo, id string) bool {
		return slices.ContainsFunc(list, func(t protocol.TabInfo) bool { return t.ID == id })
	}
	if i := m.popoverAsk(); before != "" && !has(m.floats, before) && i >= 0 && m.spaceAsks[i].tab == before {
		// Its program ended: back to the tab, never the tab's space.
		m.spaceAsks = slices.Delete(m.spaceAsks, i, i+1)
		m.hideFloat()
	} else if before != "" && !has(m.floats, before) {
		var space []protocol.TabInfo
		owner := ""
		for _, t := range old {
			if t.ID == before {
				owner = t.FloatOf
			}
		}
		for _, t := range old {
			if _, _, pop := m.popoverSize(t); owner != "" && t.FloatOf == owner && !pop {
				space = append(space, t)
			}
		}
		at := slices.IndexFunc(space, func(t protocol.TabInfo) bool { return t.ID == before })
		if at >= 0 {
			if next := m.spaceNeighbour(space, at); next != "" {
				m.showSpaceTab(owner, next)
			}
		}
		if m.shownFloat() == "" {
			m.hideFloat()
		}
	}
	// New floats answer the asks for their owner, oldest ask first; the
	// last of them to come shows.
	for _, t := range m.floats {
		if has(old, t.ID) {
			continue
		}
		_, _, pop := m.popoverSize(t)
		i := slices.IndexFunc(m.spaceAsks, func(a spaceAsk) bool {
			return a.owner == t.FloatOf && a.pop == pop && a.tab == "" && (!pop || a.space == spaceID(t))
		})
		switch {
		case i >= 0 && pop:
			m.spaceAsks[i].tab = t.ID
		case i >= 0:
			m.spaceAsks = slices.Delete(m.spaceAsks, i, i+1)
			m.showSpaceTab(t.FloatOf, t.ID)
		}
	}
	m.spaceAsks = slices.DeleteFunc(m.spaceAsks, func(a spaceAsk) bool {
		return !m.isTab(a.owner) || a.tab != "" && !has(m.floats, a.tab)
	})
	for owner, cur := range m.floatCur {
		if !has(m.floats, cur) {
			delete(m.floatCur, owner)
		}
	}
	if m.floatAsked != "" && (m.floatFor(m.floatAsked) != "" || !m.isTab(m.floatAsked)) {
		m.floatAsked = ""
	}
}

// floatBox draws the box: its border in the tab's repo colour, a row
// listing the space's own tabs with the one showing highlighted, the space
// tab's terminal, and a row of keys. A popover's has only its border and the
// rows its program has drawn.
func (m *Model) floatBox() string {
	_, _, w, h := m.floatRect()
	inner := max(w-2, 1)
	_, rows := m.floatInner()
	pop := m.shownPopover()
	if pop {
		rows = max(h-2, 1)
	}
	border := m.theme.Muted
	if tab, i := m.focusedTab(); i >= 0 {
		border = m.repoColour(tab)
	}
	var out []string
	if !pop {
		out = append(out, m.floatTabsRow(inner))
	}
	tabRows := m.tabRows(rows)
	gutter := ""
	if m.gutter > 0 {
		gutter = m.gutterRows(rows)
	}
	gutterLines := strings.Split(gutter, "\n")
	for y := range rows {
		row := ""
		if y < len(tabRows) {
			row = tabRows[y]
		}
		if m.gutter > 0 && y < len(gutterLines) {
			row = gutterLines[y] + row
		}
		out = append(out, cut(row, inner))
	}
	if !pop {
		out = append(out, m.floatKeysRow(inner))
	}
	return lipgloss.NewStyle().Border(m.theme.Edge).BorderForeground(border).Render(strings.Join(out, "\n"))
}

// popoverRect is where a popover asking for width by height cells sits in a
// tab area tw by th, relative to the area's top left, when its program has
// drawn drawn rows. Its terminal is cw = min(width, tw-4) wide and termRows =
// min(height, th-3) tall; it doesn't fit (ok false) below 20 by 3. The box,
// w by h, is the terminal's width and the rows drawn (3 at least, termRows at
// most) with a border round them, centred one row down from the top.
func popoverRect(tw, th, width, height, drawn int) (x, y, w, h, termRows int, ok bool) {
	cw, ch := min(width, tw-4), min(height, th-3)
	if cw < 20 || ch < 3 {
		return 0, 0, 0, 0, 0, false
	}
	dh := min(max(drawn, 3), ch)
	return (tw - cw - 2) / 2, 1, cw + 2, dh + 2, ch, true
}

// drawnRows is how many of lines a program has drawn: up to the last with
// anything but spaces in it, colours aside, and never fewer than 3 nor more
// than most.
func drawnRows(lines []string, most int) int {
	n := 0
	for i, l := range lines {
		if strings.TrimSpace(ansi.Strip(l)) != "" {
			n = i + 1
		}
	}
	return min(max(n, 3), most)
}

// popoverSize is the width and height float t asks for when it is a
// plugin's popover; ok is false for any other float. Space ids start with
// their plugin's id, so the bare id finds it.
func (m *Model) popoverSize(t protocol.TabInfo) (width, height int, ok bool) {
	return m.popoverSpace(spaceID(t))
}

// popoverSpace is the width and height a plugin's space id asks for when it
// is a popover; ok is false for any other space, or "".
func (m *Model) popoverSpace(id string) (width, height int, ok bool) {
	if id == "" {
		return 0, 0, false
	}
	i := slices.IndexFunc(m.plugins.Spaces, func(sp protocol.PluginSpace) bool { return sp.ID == id })
	if i < 0 || m.plugins.Spaces[i].Kind != "popover" {
		return 0, 0, false
	}
	return m.plugins.Spaces[i].Width, m.plugins.Spaces[i].Height, true
}

// spaceTitle is the title of a plugin's space id in its manifest, or "".
func (m *Model) spaceTitle(id string) string {
	i := slices.IndexFunc(m.plugins.Spaces, func(sp protocol.PluginSpace) bool { return sp.ID == id })
	if id == "" || i < 0 {
		return ""
	}
	return m.plugins.Spaces[i].Title
}

// popoverOf is the width and height float floatID asks for when it is a
// plugin's popover.
func (m *Model) popoverOf(floatID string) (width, height int, ok bool) {
	i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.ID == floatID })
	if i < 0 {
		return 0, 0, false
	}
	return m.popoverSize(m.floats[i])
}

// shownPopover reports whether the float showing is a popover.
func (m *Model) shownPopover() bool {
	id := m.shownFloat()
	if id == "" {
		return false
	}
	_, _, ok := m.popoverOf(id)
	return ok
}

// shownPopoverRect is popoverRect for the popover showing, in the tab
// area, as tall as its program has drawn; ok is false when no popover shows
// or it doesn't fit. Scrolled back or in copy mode it takes all its rows.
func (m *Model) shownPopoverRect() (x, y, w, h, termRows int, ok bool) {
	id := m.shownFloat()
	width, height, pop := m.popoverOf(id)
	if !pop {
		return 0, 0, 0, 0, 0, false
	}
	drawn := height
	if s := m.screens[id]; s != nil && !m.offLive() {
		drawn = drawnRows(s.lines, height)
	} else if s == nil {
		drawn = 0
	}
	tw, th := m.tabArea()
	return popoverRect(tw, th, width, height, drawn)
}

// floatTabsRow is the box's top row: "⌗ <n> <name>" for each of the
// focused tab's space tabs (📌 for a pin, its space's icon for a plugin's),
// then the folder of the one showing when there's room (the tab's, for a
// plugin's).
func (m *Model) floatTabsRow(width int) string {
	t := m.theme
	muted := lipgloss.NewStyle().Foreground(t.Muted)
	colour := t.Muted
	under, at := m.focusedTab()
	if at >= 0 {
		colour = m.repoColour(under)
	}
	var parts []string
	shown := m.shownFloat()
	folderOf := ""
	for i, tab := range m.spaceTabs(m.focused) {
		label := " " + m.spaceLabel(tab, i) + " "
		if tab.ID == shown {
			parts = append(parts, lipgloss.NewStyle().Foreground(colour).Bold(true).Background(t.Selected).Render(label))
			folderOf = tab.Cwd
			if tab.Space != "" && at >= 0 {
				folderOf = under.Cwd // a plugin's space tab runs in its plugin's folder
			}
		} else {
			parts = append(parts, muted.Render(label))
		}
	}
	row := strings.Join(parts, muted.Render("│"))
	if folderOf != "" {
		dir := folder(folderOf, m.home, max(width/3, 1))
		if gap := width - ansi.StringWidth(row) - ansi.StringWidth(dir) - 1; gap >= 1 {
			row += strings.Repeat(" ", gap) + muted.Render(dir) + " "
		}
	}
	return fit(row, width)
}

// spaceTabAt is the space tab drawn at window cell x, y in the box's top
// row, or "" when there is none there.
func (m *Model) spaceTabAt(x, y int) string {
	if m.shownFloat() == "" || m.shownPopover() {
		return ""
	}
	bx, by, w, _ := m.floatRect()
	if y != by+1 || x <= bx || x >= bx+w-1 {
		return ""
	}
	col := x - bx - 1 // inside the border
	for i, tab := range m.spaceTabs(m.focused) {
		n := ansi.StringWidth(" " + m.spaceLabel(tab, i) + " ")
		if col < n {
			return tab.ID
		}
		col -= n + 1 // and the │ between
		if col < 0 {
			return ""
		}
	}
	return ""
}

// floatKeysRow is the box's bottom row: the keys that hide the space, move
// between its tabs, and make and close them.
func (m *Model) floatKeysRow(width int) string {
	keyStyle := lipgloss.NewStyle().Foreground(m.theme.Accent)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	row := " " + keyStyle.Render(m.keymap.KeyFor(keys.Float)) + " " + muted.Render("hide")
	if next, prev := m.keymap.KeyFor(keys.NextTab), m.keymap.KeyFor(keys.PrevTab); next != "" && prev != "" {
		row += "  " + keyStyle.Render(keyPair(next, prev)) + " " + muted.Render("switch")
	}
	if k := m.keymap.KeyFor(keys.NewTab); k != "" {
		row += "  " + keyStyle.Render(shortKey(k)) + " " + muted.Render("new")
	}
	if k := m.keymap.KeyFor(keys.CloseTab); k != "" {
		row += "  " + keyStyle.Render(shortKey(k)) + " " + muted.Render("close")
	}
	return fit(row, width)
}

// keyPair shows two keys that differ only in their last part as one:
// "ctrl+shift+n/p".
func keyPair(a, b string) string {
	i, j := strings.LastIndex(a, "+"), strings.LastIndex(b, "+")
	if i >= 0 && i == j && a[:i] == b[:j] {
		return a + "/" + b[i+1:]
	}
	return a + " " + b
}

// cut cuts or pads a terminal row to exactly width cells, without the
// ellipsis fit adds, so the box hides what is under it.
func cut(row string, width int) string {
	row = ansi.Truncate(row, width, "")
	return row + "\x1b[m" + strings.Repeat(" ", max(width-ansi.StringWidth(row), 0))
}
