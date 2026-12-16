package app

// This file is the window's side of the connection: listening, reconnecting,
// and what the server's messages do.

import (
	"cmp"
	"context"
	"log"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// listen waits for the server's next message.
func (m *Model) listen() tea.Cmd {
	ch, gen := m.srv.Messages(), m.gen
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return serverGoneMsg{gen}
		}
		return serverMsg{gen, msg}
	}
}

// reconnect tries to reach a server, starting one if need be, for reconnectFor.
// reconnectBackoff is the wait before the first reconnect, doubling after
// each failure up to reconnectBackoffMax.
const reconnectBackoff, reconnectBackoffMax = 50 * time.Millisecond, time.Second

func (m *Model) reconnect() tea.Cmd {
	connect, wait := m.connect, m.reconnectFor
	return func() tea.Msg {
		if connect == nil {
			return reconnectFailedMsg{context.Canceled}
		}
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		backoff := reconnectBackoff
		var lastErr error = context.DeadlineExceeded
		for {
			select {
			case <-ctx.Done():
				return reconnectFailedMsg{lastErr}
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, reconnectBackoffMax)
			srv, err := connect(ctx)
			if err == nil {
				return reconnectedMsg{srv}
			}
			log.Printf("app: reconnecting: %v", err)
			lastErr = err
		}
	}
}

func (m *Model) fromServer(msg protocol.Message) {
	switch msg.Type {
	case protocol.TypeTabs:
		m.topbar = msg.Topbar
		if !m.notesAsked {
			// With the list closed, so the 🔔 row counts what came before this window.
			m.notesAsked = true
			m.send(protocol.Message{Type: protocol.TypeNotifications, ID: notesAsk})
		}
		was, on := m.project, m.focused
		moved := m.browsing && msg.Project != was
		m.project, m.projects = msg.Project, msg.Projects
		m.applyTabs(msg.Tabs, was)
		m.searchTabEnded(on)
		if msg.Project == m.walkInto {
			m.walkInto = ""
		}
		switch {
		case m.walkGoing && msg.Project == m.walkTo:
			// The window got where Back in the tab bar sent it, which the
			// bar already shows: the highlight stays.
			m.browsing, m.browse = false, ""
			m.walkTo, m.walkGoing = "", false
		case m.walkGoing:
			// An answer sent before the server had moved the window for
			// Back: the bar stays on the top level until it has.
		case moved:
			// The window moved project (a goto from elsewhere): the
			// list follows it, as it does when A isn't browsing.
			m.endBrowse()
		}
		m.pluginListFollow() // the focused tab's project may have changed
	case protocol.TypeScreen:
		s := m.screens[msg.Tab]
		if s == nil {
			s = &screen{}
			m.screens[msg.Tab] = s
		}
		s.apply(msg)
		if msg.Focused != "" && (m.projectOf(msg.Focused) == m.project || m.projectOf(msg.Focused) != m.showTo) {
			// The server's word for where the window is comes after any
			// show's. A tab in the project the show goes to, with the
			// window not there yet, has that project's list still to come.
			m.showMoved = false
		}
		itsOwn := msg.Focused != "" && m.searchTabsMove()
		if msg.Focused != "" && msg.Focused != m.focused && m.isTab(msg.Focused) {
			// The server moved this window on (from a tab that went, a goto,
			// View/Edit from an offer). A float it names is ignored: the
			// window says which float it shows, and an open one closes, as
			// when A changes tab.
			m.setFocus(msg.Focused)
			if !itsOwn {
				m.wentTo(msg.Focused)
			}
			if m.browsing && !m.walkGoing {
				// The list goes to the tab's project, the window's, as
				// for a goto that moves the window's project.
				m.endBrowse()
			}
		}
		if msg.Focused != "" && m.reopenAsked != "" && !m.answersNew() && !m.reopenKnown[msg.Focused] {
			m.askCame(m.reopenAsked, msg.Focused)
			m.reopenAsked = ""
		}
		if t, ok := m.tabInfo(msg.Focused); ok && m.forumAsked != "" {
			if t.Kind == m.forumKind && t.ProjectID == m.forumOf {
				m.askCame(m.forumAsked, msg.Focused)
				m.forumAsked = ""
			}
			m.forumTaken = true // else by something else: the tab it was on may have ended
		}
		if msg.Focused != "" && msg.Focused == m.focused {
			// After a project A picked, or going back on it: either way the
			// window is on this tab, and waits to hear of nothing more.
			m.picked = false
			m.serverNamed()
		}
		if msg.Tab == m.termID() {
			m.screenChanged()
		}
	case protocol.TypeSettingsChanged:
		// Another window saved, and the server has already taken the file:
		// apply it here too, without telling the server again.
		_ = m.reloadSettings(false) // a file that won't read is shown in the strip by reloadSettings
		if m.settingsPage != nil {
			m.settingsRead() // an open page steps from the file's values, not the old ones
		}
	case protocol.TypePlugins:
		m.pluginsInfo(msg.Plugins)
		m.pluginsArrived(msg.Plugins)
	case protocol.TypePanel:
		m.panelFromServer(msg)
	case protocol.TypeSpace:
		m.spaceFromServer(msg.Tab)
	case protocol.TypeSpaceHide:
		m.spaceHideFromServer(msg.Tab)
	case protocol.TypeOpenSpace:
		m.openSpaceFromServer(msg.Tab, msg.Space)
	case protocol.TypeListRows:
		m.listRowsArrived(msg)
	case protocol.TypeListClose:
		m.listCloseArrived(msg.List)
	case protocol.TypeInput:
		m.inputArrived(msg)
	case protocol.TypeInputClose:
		m.inputCloseArrived(msg.ID)
	case protocol.TypeHistory:
		m.historyReply(msg)
	case protocol.TypeToast:
		if msg.Name == "InOut" && m.reopenTab == "" {
			m.reopenAsked = "" // how the server says there's nothing to open again
		}
		m.pluginToast(msg)
	case protocol.TypeNotifications:
		m.notesHistory(msg)
	case protocol.TypeNotified:
		m.notified(msg)
	case protocol.TypeClosedTabs:
		m.closedTabs(msg)
	case protocol.TypePopup:
		m.popupArrived(msg)
	case protocol.TypeOffer:
		m.offerArrived(msg)
	case protocol.TypePick:
		m.offerPicked(msg)
	case protocol.TypeNew:
		m.tabAnswered(msg.ID, msg.Tab)
	case protocol.TypeHarness:
		m.harnessArrived(msg)
	case protocol.TypeProjectDetails:
		m.homeDetailsCame(msg)
	case protocol.TypeInfo:
		m.notice = msg.Text
	case protocol.TypeError:
		log.Printf("app: the server says: %s", msg.Text)
		m.historyFailed(msg.ID)
		m.shell.list.projectRefused(msg.ID)
		if msg.ID != "" || m.stoppedAt.IsZero() {
			m.notice = msg.Text // else it's about a key for what has gone, and the bar says what did
		}
		m.newAsks = slices.DeleteFunc(m.newAsks, func(a tabAsk) bool { return a.id == msg.ID })
		if msg.ID != "" && msg.ID == m.reopenAsked {
			m.reopenAsked = ""
		}
		if made := m.shell.projects.made; made != nil && msg.ID == made.id {
			m.shell.projects.made = nil
		}
		if msg.ID != "" && msg.ID == m.forumAsked {
			m.forumAsked = ""
		}
		if msg.ID != "" && msg.ID == m.pickedID {
			m.projectRefused()
		}
		if strings.HasPrefix(msg.ID, "float-") {
			m.floatSpaceRefused(msg.ID)
			m.spaceRefused(msg.ID)
		}
		if strings.HasPrefix(msg.ID, "harness-") {
			m.harnessRefused(msg.ID)
		}
	}
}

// applyTabs takes the server's tab list, floats apart, the bar being the
// tabs of the project it shows: the window's, or the one A is browsing
// (the top level once that one is archived or gone). A tab this window
// asked for takes focus when it comes; when the focused tab has gone, the
// one the server goes to takes it (see neighbour). was is the window's
// project before this message, which may have moved it.
func (m *Model) applyTabs(list []protocol.TabInfo, was string) {
	old, oldFloats := m.allTabs, m.floats
	oldGens := gens(m.allTabs, m.floats)
	oldAll := append(slices.Clone(m.allTabs), m.floats...)
	// The list comes in tree order (see protocol.Message.Tabs), which the
	// bar keeps.
	m.allTabs, m.floats, m.panelTabs = nil, nil, nil
	for _, t := range list {
		if t.PanelOf != "" {
			m.panelTabs = append(m.panelTabs, t) // never an ordinary tab
		} else if t.FloatOf != "" {
			m.floats = append(m.floats, t)
		} else {
			m.allTabs = append(m.allTabs, t)
		}
	}
	m.projectMoved(was, old)
	if m.browseGone() {
		m.browseTo("") // the browsed project was archived or deleted
	}
	m.setBarTabs(m.barProject())
	m.reattached(oldGens)
	has := func(tabs []protocol.TabInfo, id string) bool {
		return slices.ContainsFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == id })
	}
	for id := range m.screens {
		if !has(m.allTabs, id) && !has(m.floats, id) && !has(m.panelTabs, id) {
			delete(m.screens, id)
		}
	}
	var added []string
	for _, t := range m.allTabs {
		if !has(oldAll, t.ID) {
			added = append(added, t.ID)
		}
	}
	m.barSel = m.shownTab(max(min(m.barSel, len(m.tabs)-1), 0))
	m.pickGone()
	if m.mode == modeRename && !has(m.tabs, m.renaming) {
		m.mode, m.input = m.back, nil
	}
	start, on := m.startTab(), m.focused
	made := m.newTabsListed(added)
	fell := false // to another tab, with nobody asking
	switch {
	case made != "":
		m.setFocus(made)
		m.wentTo(made)
	case start != "":
		m.fallTo(start) // under a float A has opened already
		m.wentTo(start)
		fell = m.focused != on
	case m.focused != "" && has(m.allTabs, m.focused):
	case m.awaiting || m.leftBehind(): // the server or A says which is next
	default:
		m.fallTo(cmp.Or(m.backFrom(on), m.neighbour(old, was)))
		fell = m.focused != on
	}
	if m.homeShown() {
		m.homeRebuild()
		m.homeSync()
	}
	m.toastChanges(oldAll)
	m.notesMarkShown() // a session may have closed under the list
	m.flashDone(oldAll)
	m.followSpaces()
	m.followHarness()
	m.followFloatSpace(oldFloats)
	if fell {
		m.showUnder()
	}
	m.syncShow()
	m.sendTyped() // before what was typed since they were opened again
	m.sendHeld()
	m.startOnHarness()
}

// wentTo is the server having moved the window to tab id (a goto, a new tab
// arriving, a tab opened on connect) with search up: the window is on id
// now, so esc in search goes back to id. Closed with no such move it still
// goes back to where it was opened. The server answering a show never comes
// here: it names the focused tab only when it moved the window itself. A
// float that stays up has gone to id already (movedUnder).
func (m *Model) wentTo(id string) { m.searchBackTo(m.projectOf(id), id) }

// neighbour is the tab to focus after the focused one went from old, every
// project's tabs before in the server's order. It's the one the server
// picks (its neighbour and vanished), so the two agree and the screen in
// which the server names it changes nothing. The project is the window's as
// it was, was, or the tab's own under a float whose tab has the server's
// focus, which then picks nothing.
func (m *Model) neighbour(old []protocol.TabInfo, was string) string {
	gone := slices.IndexFunc(old, func(t protocol.TabInfo) bool { return t.ID == m.focused })
	project := was
	if gone >= 0 && m.floatHasFocus() {
		project = old[gone].ProjectID
	}
	return m.neighbourOf(m.focused, old, project)
}

// neighbourOf is the tab to go to from tab id of project, gone from old: the
// next of the project's that's still here, else the previous, else the
// first, else with none left there the next by Order of any of old.
func (m *Model) neighbourOf(id string, old []protocol.TabInfo, project string) string {
	if now := barTabs(m.allTabs, project); len(now) > 0 {
		before := slices.DeleteFunc(slices.Clone(old), func(t protocol.TabInfo) bool { return t.ProjectID != project })
		if next := nextTo(before, now, id); next != "" {
			return next
		}
		return now[0].ID
	}
	byOrder := slices.Clone(old)
	slices.SortStableFunc(byOrder, func(a, b protocol.TabInfo) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), cmp.Compare(a.ID, b.ID))
	})
	if next := nextTo(byOrder, m.allTabs, id); next != "" {
		return next
	}
	if len(m.allTabs) > 0 {
		return m.allTabs[0].ID
	}
	return ""
}

// nextTo is the first tab after gone in before that's still in now, else
// the last one ahead of it, "" for neither or when gone isn't in before.
func nextTo(before, now []protocol.TabInfo, gone string) string {
	at := slices.IndexFunc(before, func(t protocol.TabInfo) bool { return t.ID == gone })
	if at < 0 {
		return ""
	}
	still := func(id string) bool {
		return slices.ContainsFunc(now, func(t protocol.TabInfo) bool { return t.ID == id })
	}
	for _, t := range before[at+1:] {
		if still(t.ID) {
			return t.ID
		}
	}
	for i := at - 1; i >= 0; i-- {
		if still(before[i].ID) {
			return before[i].ID
		}
	}
	return ""
}
