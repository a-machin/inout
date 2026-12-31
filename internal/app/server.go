package app

// This file is the window's side of the connection: listening, reconnecting,
// and what the server's messages do.

import (
	"cmp"
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/unseen"
)

// listen waits for the server's next message. The window is drawn once after
// each serverMsg, and busy tabs send screens faster than they can be drawn,
// so every screen already waiting is taken with it: what's typed never waits
// behind a drawing for each of them.
func (m *Model) listen() tea.Cmd {
	ch, gen := m.srv.Messages(), m.gen
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return serverGoneMsg{gen}
		}
		came := perflog.Now()
		var before []protocol.Message
		for onlyRows(msg) {
			select {
			case next, ok := <-ch:
				if !ok {
					return serverMsg{gen, before, msg, came} // the next listen finds it closed
				}
				before, msg = append(before, msg), next
				continue
			default:
			}
			break
		}
		return serverMsg{gen, before, msg, came}
	}
}

// onlyRows is a screen that changes what a tab shows and nothing else: it
// doesn't say where the window is.
func onlyRows(msg protocol.Message) bool {
	return msg.Type == protocol.TypeScreen && msg.Focused == ""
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

// Once it can't be reached for reconnectFor, the window says so and goes on
// trying: every keepTryingEvery it looks for one that answers, and it starts
// one itself after startAgain, then twice as long each time up to
// startAgainMax, so one that can't start isn't started over and over.
const (
	keepTryingEvery           = 3 * time.Second
	startAgain, startAgainMax = 5 * time.Second, time.Minute
)

// starts is when a window that keeps trying may next start a server.
type starts struct {
	gap  time.Duration
	next time.Time
}

func newStarts(now time.Time) *starts { return &starts{startAgain, now.Add(startAgain)} }

func (s *starts) due(now time.Time) bool { return !now.Before(s.next) }

// failed notes a try that ended with err. Only one that started a server
// counts.
func (s *starts) failed(err error, now time.Time) {
	if !errors.Is(err, client.ErrNotStarted) {
		s.gap = min(s.gap*2, startAgainMax)
		s.next = now.Add(s.gap)
	}
}

// keepTrying is reconnect once that has given up. It ends when a server
// answers.
func (m *Model) keepTrying() tea.Cmd {
	connect, every, wait := m.connect, m.keepTryingEvery, m.reconnectFor
	if connect == nil {
		return nil
	}
	return func() tea.Msg {
		starts, last := newStarts(time.Now()), ""
		for {
			time.Sleep(every)
			ctx, cancel := context.WithTimeout(context.Background(), wait)
			srv, err := connect(client.Sparing(ctx, starts.due(time.Now())))
			cancel()
			if err == nil {
				return reconnectedMsg{srv}
			}
			starts.failed(err, time.Now())
			if said := err.Error(); said != last {
				log.Printf("app: still reconnecting: %v", err) // once, not each time
				last = said
			}
		}
	}
}

// outOfDate reports whether the server said where the window is, in msg, before
// it had taken the last move A made here: that move stands.
func (m *Model) outOfDate(msg protocol.Message) bool {
	return msg.Asked > 0 && msg.Asked <= m.moves
}

func (m *Model) fromServer(msg protocol.Message) {
	if msg.Type != protocol.TypeError && m.scopeArrived(msg.ID, msg.Tab) {
		return
	}
	switch msg.Type {
	case protocol.TypeTabs:
		defer m.goesFollow()
		m.topbar, m.stray = msg.Topbar, msg.Stray
		if !m.notesAsked {
			// With the list closed, so the 🔔 row counts what came before this window.
			m.notesAsked = true
			m.send(protocol.Message{Type: protocol.TypeNotifications, ID: notesAsk})
		}
		was, on, hints := m.project, m.focused, m.programHints()
		if m.outOfDate(msg) {
			msg.Project = m.project // the server sends another once it has taken the move
		}
		m.noteMoved(msg.Projects)
		m.project, m.projects = msg.Project, msg.Projects
		m.focusTold(msg.FocusMode) // first: it says whose news the list has
		m.applyTabs(msg.Tabs, was)
		m.programHintsChanged(hints)
		m.recordTabs()
		m.pointsTabs()
		m.tourTabs()
		m.searchTabEnded(on)
		m.pluginListFollow() // the focused tab's project may have changed
	case protocol.TypeScreen:
		s := m.screens[msg.Tab]
		if s == nil {
			s = &screen{}
			m.screens[msg.Tab] = s
		}
		s.apply(msg)
		if m.outOfDate(msg) {
			m.passedOver(msg.Focused)
			msg.Focused = "" // A has gone somewhere since
		}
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
		m.parkedChanged(msg.Tab)
	case protocol.TypeSplits:
		m.splitsArrived(msg)
	case protocol.TypeSide:
		m.sideArrived(msg)
	case protocol.TypeDecides:
		m.decides = msg.Decides
		m.placeTook() // a project's settings have a row for it
	case protocol.TypeProjectSettings:
		m.projectSettingsArrived(msg.ProjectSettings)
	case protocol.TypeProjectSet:
		var err error
		if msg.Text != "" {
			err = settingslog.ErrNotNoted
		}
		m.projectSetAnswered(msg.ID, err)
	case protocol.TypeSettingsNoted:
		m.later(fileWork{})
	case protocol.TypeSettingsChanged:
		// Another window saved, and the server has already taken the file:
		// take it here too, without telling the server again.
		if m.turning == "" { // else the answer to the last toggle says
			m.sideIs(msg.Light)
		}
		m.later(fileWork{})
	case protocol.TypeThemeSide:
		if msg.ID != m.turning {
			return // a toggle before the last one
		}
		m.turning = ""
		m.sideIs(msg.Light)
	case protocol.TypePlugins:
		m.pluginsInfo(msg.Plugins)
		m.pluginsArrived(msg.Plugins)
	case protocol.TypePanel:
		m.panelFromServer(msg)
	case protocol.TypeDock:
		m.dockFromServer(msg)
	case protocol.TypeSpace:
		m.spaceFromServer(msg.Tab)
	case protocol.TypeSpaceHide:
		m.spaceHideFromServer(msg.Tab, msg.Focused)
	case protocol.TypeUncover:
		m.uncovered(msg.Tab, msg.Input)
	case protocol.TypeShell:
		m.shellFromServer(msg.Tab)
	case protocol.TypeEscUsed:
		if f := m.openSpaceFloat(); f != nil && f.tab == msg.Tab {
			f.escAt = time.Time{}
		}
	case protocol.TypeEscUnused:
		m.escUnused(msg.Tab)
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
	case protocol.TypeRewind:
		m.rewound(msg)
	case protocol.TypeImprove:
		m.improveArrived(msg)
	case protocol.TypeFind:
		m.historyFound(msg)
		m.overviewFound(msg)
	case protocol.TypeFinished:
		m.finishedCame(msg)
	case protocol.TypeRecord:
		m.recordArrived(msg)
	case protocol.TypeToCopy:
		m.toCopyArrived(msg)
	case protocol.TypeTour:
		m.tourArrived(msg)
	case protocol.TypePoints:
		m.pointsArrived(msg)
	case protocol.TypeToast:
		if msg.Name == "InOut" && m.reopenTab == "" && !strings.HasPrefix(m.reopenAsked, askPrefix) {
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
	case protocol.TypeAsk:
		m.askArrived(msg)
	case protocol.TypeFinishUp:
		m.finish = msg.Finish
	case protocol.TypeGoes:
		m.goesCame(msg.ID, msg.Goes)
	case protocol.TypeCommands:
		m.commandsCame(msg.ID, msg.Commands)
	case protocol.TypeCarryAt:
		m.carryArrived(msg.Carry)
	case protocol.TypeOffer:
		m.offerArrived(msg)
	case protocol.TypePick:
		m.offerPicked(msg)
	case protocol.TypeAgents:
		m.agentsCame(msg.ID, msg.Agents)
		m.projectAgentsCame(msg.ID, msg.Agents)
	case protocol.TypeNew:
		m.goShellCame(msg.ID, msg.Tab)
		m.tabAnswered(msg.ID, msg.Tab)
	case protocol.TypeHarness:
		m.harnessArrived(msg)
	case protocol.TypeSpaceTab:
		m.scopeArrived(msg.ID, msg.Tab)
	case protocol.TypeAway:
		m.awayCame(msg.Away)
	case protocol.TypeGoodMoment:
		m.moment = msg.Moment
	case protocol.TypeForum, protocol.TypeBoard, protocol.TypeNotes:
		m.fixedCame(msg.ID, msg.Tab)
	case protocol.TypeFolderGone:
		m.folderGone(msg)
	case protocol.TypeDesktop:
		m.copyCmd = tea.Batch(m.copyCmd, tea.Raw(terminalNotice(msg.Text)))
	case protocol.TypeTyping:
		m.commandComing(msg.ID, msg.Tab)
	case protocol.TypeTyped:
		m.commandTyped(msg)
	case protocol.TypeTypedOver:
		if c := m.toRead[msg.Tab]; c != nil && c.typed { // else one is on its way
			delete(m.toRead, msg.Tab)
		}
	case protocol.TypeInfo:
		m.notice = unseen.Said(msg.Text)
		if c := m.toRead[msg.Tab]; c != nil && msg.ID != "" && c.ask == msg.ID {
			delete(m.toRead, msg.Tab) // it wasn't typed
		}
		m.goNotTyped(msg.ID)
		m.commandNotTyped(msg.ID)
	case protocol.TypeClosingHold:
		m.closingHeld(msg.Text)
	case protocol.TypeRepoHome:
		m.repoAnswered(msg.ID)
	case protocol.TypeError:
		m.toCopyArrived(protocol.Message{ID: msg.ID}) // when it was the copy menu's, there's nothing to come
		m.repoAnswered(msg.ID)
		m.pageRefused(msg.ID)
		m.commandNotTyped(msg.ID)
		log.Printf("app: the server says: %s", msg.Text)
		if strings.HasPrefix(msg.ID, snapAsk) {
			return // a peek or a card shows what it has
		}
		if m.improveRefused(msg.ID) || m.projectSetAnswered(msg.ID, errors.New(msg.Text)) {
			return
		}
		if m.agentsRefused(msg.ID) || m.commandsRefused(msg.ID, msg.Text) {
			return
		}
		if m.rewindRefused(msg.ID) {
			return
		}
		if f := m.goesDraft; f != nil && msg.ID != "" && msg.ID == f.asked { // an older server
			f.asked, f.why = "", upperFirst(msg.Text)
			return
		}
		m.historyFailed(msg.ID)
		if msg.Text == "" && strings.HasPrefix(msg.ID, askPrefix) {
			msg.Text = askLate
		}
		m.shell.list.projectRefused(msg.ID)
		if msg.ID != "" || m.stoppedAt.IsZero() {
			m.notice = unseen.Said(msg.Text) // else it's about a key for what has gone, and the bar says what did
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
			m.shellAfter = nil // the window isn't going there
			m.projectRefused()
		}
		if strings.HasPrefix(msg.ID, "float-") {
			m.shellRefused(msg.ID)
			m.spaceRefused(msg.ID)
		}
		m.scopeRefused(msg.ID)
	}
}

// applyTabs takes the server's tab list, floats apart, m.tabs being those
// of the window's project. A tab this window asked for takes focus when it comes; when the focused tab has gone, the
// one the server goes to takes it (see neighbour). was is the window's
// project before this message, which may have moved it.
func (m *Model) applyTabs(list []protocol.TabInfo, was string) {
	old := m.allTabs
	oldGens := gens(m.allTabs, m.floats)
	oldAll := append(slices.Clone(m.allTabs), m.floats...)
	// The list comes in tree order (see protocol.Message.Tabs), which is
	// kept.
	m.allTabs, m.floats, m.panelTabs, m.unlisted = nil, nil, nil, false
	for _, t := range list {
		if t.PanelOf != "" {
			m.panelTabs = append(m.panelTabs, t) // never an ordinary tab
		} else if t.FloatOf != "" || t.FloatShell || isSpaceTab(t) {
			m.floats = append(m.floats, t)
		} else {
			m.allTabs = append(m.allTabs, t)
		}
	}
	m.countBack()
	m.keepFlags(old)
	m.prunePanes()
	m.sidesListed()
	going := m.goingEmpty() // this list may be the answer
	m.projectMoved(was, old)
	m.tabs = tabsOf(m.allTabs, m.project)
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
	if m.mode == modeRename && m.budgeting == "" && m.carrying == nil && !has(m.tabs, m.renaming) {
		m.mode, m.input = modeTab, nil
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
	case going:
		// The server takes the pick first and then what the window says, so
		// saying it's on the next tab would bring A back from there.
		m.dockOut()
		m.focused = cmp.Or(m.nextPane(on), m.backFrom(on), m.neighbour(old, was))
		m.settled()
		m.leftTab = m.focused
		fell = m.focused != on
	default:
		m.fallTo(cmp.Or(m.nextPane(on), m.backFrom(on), m.neighbour(old, was)))
		fell = m.focused != on
	}
	m.toastChanges(oldAll)
	m.openedChanges(oldAll)
	m.notesMarkShown() // a session may have closed under the list
	m.followSpaces()
	m.followScopes()
	if fell {
		m.showUnder()
	}
	m.syncShow()
	m.sendBackHeld() // first: A typed it before opening the float over it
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
// focus, which then picks nothing. Once focus mode has left the window with
// nothing open (m.nothing) it stays so, in it or out of it, until the user goes
// somewhere or their project has a tab that isn't waiting: otherwise leaving
// focus mode would open a session that waits elsewhere.
func (m *Model) neighbour(old []protocol.TabInfo, was string) string {
	gone := slices.IndexFunc(old, func(t protocol.TabInfo) bool { return t.ID == m.focused })
	project := was
	if gone >= 0 && m.floatHasFocus() {
		project = old[gone].ProjectID
	}
	if m.focused == "" && (m.focusOn != nil || m.nothing) {
		m.nothing, project = true, m.project
		if m.picked {
			project = m.pickedTo // on its way there
		}
		if in := m.landsOn(tabsOf(m.allTabs, project)); len(in) > 0 {
			return in[0].ID
		}
		return ""
	}
	next := m.neighbourOf(m.focused, old, project)
	m.nothing = next == "" && m.focusOn != nil
	return next
}

// neighbourOf is the tab to go to from tab id of project, gone from old: the
// next of the project's that's still here, else the previous, else the
// first, else with none left there the next by Order of any of old. With focus
// mode on it's never one that waits in another project (landsOn), and with none
// left it's the first of the focused project, "" for none. The server picks the
// same (nextInFocus).
func (m *Model) neighbourOf(id string, old []protocol.TabInfo, project string) string {
	if now := m.landsOn(tabsOf(m.allTabs, project)); len(now) > 0 {
		before := slices.DeleteFunc(slices.Clone(old), func(t protocol.TabInfo) bool { return t.ProjectID != project })
		if next := nextTo(before, now, id); next != "" {
			return next
		}
		return now[0].ID
	}
	if m.focusOn != nil {
		if in := tabsOf(m.allTabs, m.focusOn.Project); len(in) > 0 {
			return in[0].ID
		}
		return ""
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
