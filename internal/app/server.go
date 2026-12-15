package app

// This file is the window's side of the connection: listening, reconnecting,
// and what the server's messages do.

import (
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
		was := m.project
		moved := m.browsing && msg.Project != was
		m.project, m.projects = msg.Project, msg.Projects
		m.applyTabs(msg.Tabs, was)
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
		if msg.Focused != "" && msg.Focused != m.focused && m.isTab(msg.Focused) {
			// The server moved this window on (from a tab that went, a goto,
			// View/Edit from an offer). A float it names is ignored: the
			// window says which float it shows, and a floating space that
			// shows hides, as when A changes tab.
			m.setFocus(msg.Focused)
			m.wentTo(msg.Focused)
			if m.browsing && !m.walkGoing {
				// The list goes to the tab's project, the window's, as
				// for a goto that moves the window's project.
				m.endBrowse()
			}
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
		m.notice = msg.Text
		if strings.HasPrefix(msg.ID, "new-") && m.pendingNew > 0 {
			m.pendingNew--
		}
		if strings.HasPrefix(msg.ID, "float-") {
			m.floatRefused(msg.ID)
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
// next one in the window's project takes it, else the previous, else the
// first of any project's. When the space tab that shows has gone, the next
// in its space shows, or the space hides when it has none left. was is
// the window's project before this message, which may have moved it.
func (m *Model) applyTabs(list []protocol.TabInfo, was string) {
	// The focused tab's neighbours are the window's project's as it was,
	// whatever project the bar is browsing.
	old, oldFloats, shownFloat := barTabs(m.allTabs, was), m.floats, m.shownFloat()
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
	m.floatsChanged(shownFloat, oldFloats)
	if m.floatShown && m.focused != "" && !m.isTab(m.focused) {
		// The tab under the float went: the float hides, and the next
		// tab gets none.
		m.hideFloat()
	}
	if m.harnessTab != "" && !m.isTab(m.harnessTab) {
		m.hideHarness() // the harness closed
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
	openOn, first := m.openOn, m.homeFirst
	m.openOn, m.homeFirst = "", false // only the first tabs after the window connected
	switch {
	case m.pendingNew > 0 && len(added) > 0:
		m.pendingNew--
		m.setFocus(added[len(added)-1])
		m.wentTo(added[len(added)-1])
	case openOn != "" && has(m.allTabs, openOn):
		m.setFocus(openOn)
		m.wentTo(openOn)
	case m.focused != "" && has(m.allTabs, m.focused):
	default:
		m.setFocus(m.neighbour(old))
	}
	if m.homeShown() {
		m.homeRebuild()
		m.homeSync()
	}
	if first && m.mode == modeTab && !(openOn != "" && has(m.allTabs, openOn)) && m.treeShown() {
		// A new window opens on home, unless on a tab that needs A.
		// update works out its folders, as for any tabs message while
		// home shows.
		m.openHome()
	}
	m.toastChanges(oldAll)
	m.notesMarkShown() // a session may have closed under the list
	m.flashDone(oldAll)
	m.askFloat()
	m.syncShow()
	m.sendHeld()
}

// wentTo is the server having moved the window to tab id (a goto, a new tab
// arriving, a tab opened on connect) with a float or search up: the window
// is on id now, so closing the float, or esc in search, goes back to id, and
// what the float runs (a palette action) runs on id, not the tab the float
// was opened over. Closed with no such move they still go back to where they
// were opened. The server answering a show never comes here: it names the
// focused tab only when it moved the window itself.
func (m *Model) wentTo(id string) {
	if m.shell.float != nil {
		m.shell.backTab = id
	}
	m.searchBackTo(m.projectOf(id), id)
}

// neighbour is the tab to focus after the focused one went from old, the
// window's project's tabs before: the next of the project's that's still
// here, else the previous, else the first, else the first of any project's.
func (m *Model) neighbour(old []protocol.TabInfo) string {
	return m.neighbourOf(m.focused, old, m.project)
}

// neighbourOf is neighbour for tab id of project, gone from old.
func (m *Model) neighbourOf(id string, old []protocol.TabInfo, project string) string {
	now := barTabs(m.allTabs, project)
	if len(now) == 0 {
		if len(m.allTabs) > 0 {
			return m.allTabs[0].ID
		}
		return ""
	}
	at := slices.IndexFunc(old, func(t protocol.TabInfo) bool { return t.ID == id })
	if at < 0 {
		return now[0].ID
	}
	still := func(id string) bool {
		return slices.ContainsFunc(now, func(t protocol.TabInfo) bool { return t.ID == id })
	}
	for _, t := range old[at+1:] {
		if still(t.ID) {
			return t.ID
		}
	}
	for i := at - 1; i >= 0; i-- {
		if still(old[i].ID) {
			return old[i].ID
		}
	}
	return now[0].ID
}
