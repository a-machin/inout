package app

// This file is the time between A asking for a tab (a new one, a closed one
// again, a new project, a forum, the notes, a shell of another project) and the
// window being on it. What they type then is for that tab: it's kept here and
// sent once the tab is there, and dropped if it never comes. It's never the
// session's or the row's they asked from. The server says which tab each ask
// got (see protocol.TypeNew), as another may be opened meanwhile by someone
// else.

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

const (
	newTabLate    = "The new tab didn't open"
	newTabEnded   = "The new tab didn't stay open: its program ended at once"
	reopenedLate  = "The closed tab didn't open again"
	reopenedEnded = "The closed tab didn't stay open: its program ended at once"
	askLate       = "The quick question didn't open"
	askEnded      = "The quick question didn't stay open: its program ended at once"
)

// tabAsk is a new tab asked for with message id. The rest is what its record
// will say, for a server that doesn't answer: its kind, its project, and the
// tab it was asked from, which it may be under. maybe is the last to come
// that fits.
type tabAsk struct {
	id, kind, project, from string
	empty                   bool // asked with nothing open in the project
	at                      time.Time
	maybe                   string
	beside                  *besidePane // the pane it goes beside, nil for a tab on its own
}

// askedTab is a message asking for a tab, and the block that had the keys.
type askedTab struct {
	id    string
	block BlockID
}

// typedForTab is a key or a paste, n bytes long, for the tab ask is for.
type typedForTab struct {
	ask string
	msg tea.Msg
	n   int
}

// tabLateMsg is an ask having gone unanswered for as long as it may.
type tabLateMsg struct{}

// askNewTab asks the server for a new tab, which takes the window and the
// keys when it comes. An open float closes first: it would have the keys
// until then. The show that sends puts the new tab beside the one under the
// float, in that one's project.
func (m *Model) askNewTab(msg protocol.Message) {
	m.closeFloats()
	m.dockLeave() // or the strip would have the keys until then
	m.letFixedGo()
	viewed := ""
	if msg.Tab == "" && !msg.FloatShell {
		viewed, msg.Project = m.viewingTab() // so it opens in the project A is looking at
		msg.Tab = viewed
	}
	from := cmp.Or(viewed, m.focused)
	m.newSeq++
	msg.Type, msg.ID = protocol.TypeNew, "new-"+strconv.Itoa(m.newSeq)
	m.newAsks = append(m.newAsks, tabAsk{id: msg.ID, kind: msg.Kind, project: m.viewed(), from: from, empty: m.nothingOpen() || msg.Project != "" && !msg.FloatShell, at: m.now()})
	m.send(msg)
	m.keysToTab(msg.ID)
}

// keysToTab has the keys go to the tab just asked for with message ask. In
// search they stay there, as A is still looking. A question in a row of column
// 1 goes unanswered.
func (m *Model) keysToTab(ask string) {
	m.tabAsked(ask)
	if e := m.shell.projects.edit; e != nil && e.box == nil {
		m.asked[len(m.asked)-1].block = e.back // where it was asked from
		m.shell.projects.edit = nil
	}
	if !m.typing() {
		m.Focus(BlockTerminal)
	}
}

// tabAsked notes that A has asked for a tab with message ask: what they type
// from now is for that one.
func (m *Model) tabAsked(ask string) {
	m.tabLeft = false
	m.asked = append(m.asked, askedTab{ask, m.shell.focus})
}

// askReopen asks the server to open closed tab id again, "" for the last
// closed, and go to it. An open float closes first, as for a new tab.
func (m *Model) askReopen(id string) { m.askReopenOf(protocol.Message{Tab: id}) }

// askReopenOf is askReopen for the closed tab or the conversation msg names.
func (m *Model) askReopenOf(msg protocol.Message) {
	msg.Type, msg.AskFolder = protocol.TypeReopen, msg.Path == ""
	m.sendReopen("reopen-", msg)
}

// folderGone asks whether the tab of the last askReopen opens in another
// folder, as its own has gone, or for a worktree where it opens. What was typed
// for it is dropped. One with no ID is about a sleeping tab (see askedWhere).
func (m *Model) folderGone(msg protocol.Message) {
	if msg.ID == "" {
		m.askedWhere(msg)
		return
	}
	if msg.ID != m.reopenAsked {
		return // A has asked for something else since
	}
	m.reopenAsked = ""
	m.askWhere(msg, "leave it closed", func(choice string) {
		m.askReopenOf(protocol.Message{Tab: msg.Tab, Session: msg.Session, Path: msg.Path, Choice: choice})
	})
}

// askWhere asks where msg's tab opens, as its folder has gone, and gives open
// the answer unless it's to leave the tab as it is.
func (m *Model) askWhere(msg protocol.Message, leave string, open func(choice string)) {
	with := func(choice string) func() tea.Cmd {
		return func() tea.Cmd { open(choice); return nil }
	}
	name, text := cleanLine(msg.Name), cleanLines(msg.Text)
	switch c := msg.Choices; len(c) {
	case 0:
		m.ask("Open "+name+" in another folder?", text, "open it there", leave, with(protocol.OpenInMain))
	case 1:
		m.ask("Where should "+name+" open?", text, cleanLine(c[0].Label), leave, with(c[0].Key))
	default:
		m.ask("Where should "+name+" open?", text, cleanLine(c[0].Label), leave, with(c[0].Key))
		m.confirm.mainLabel, m.confirm.main = cleanLine(c[1].Label), with(c[1].Key)
	}
}

// whereID starts the id of the question askWhere puts about a sleeping tab.
const whereID = "where-"

// askedWhere is the server asking where a sleeping session whose worktree has
// gone opens, or saying that's been answered in another window.
func (m *Model) askedWhere(msg protocol.Message) {
	showing := m.mode == modeConfirm && m.confirm.asked == whereID+msg.Tab
	switch waits := m.whereAsked != nil && m.whereAsked.Tab == msg.Tab; {
	case msg.Open && !showing:
		m.whereAsked = &msg
	case !msg.Open && showing:
		m.mode, m.confirm = modeTab, nil
	case !msg.Open && waits:
		m.whereAsked = nil
	}
}

// syncWhere shows that question, which is waiting, if its tab is still in the window. It takes no
// key until the user has stopped typing, as a command's does: they may have gone there
// to type.
func (m *Model) syncWhere() {
	msg := m.whereAsked
	m.whereAsked = nil
	if !slices.ContainsFunc(m.sentShown, func(s protocol.ShownTab) bool { return s.Tab == msg.Tab }) {
		return // it's asked again on going back
	}
	m.askWhere(*msg, "leave it asleep", func(choice string) {
		m.send(protocol.Message{Type: protocol.TypeOpenWhere, Tab: msg.Tab, Choice: choice})
	})
	m.confirm.asked, m.confirm.opened = whereID+msg.Tab, m.now()
}

// pickAsk has the notes plugin go to the Ask of row of its list, or open an
// earlier one again, on being the tab it's opened from. With on "", nothing
// open in the project, it's the tab the window was last on.
func (m *Model) pickAsk(row, on string) {
	m.sendForAsk(protocol.Message{Type: protocol.TypeListChosen, List: asksList, Row: row, ListKey: "enter", Tab: cmp.Or(on, m.focused)})
}

// sendForAsk sends msg, which has the notes plugin open an Ask or go to one.
// What A types until it's there is for it, as for a closed tab: the plugin
// gives the ask back as it goes there, and the server answers it. One of
// another build may not.
func (m *Model) sendForAsk(msg protocol.Message) {
	if s, ok := m.srv.(interface{ AnswersNew() bool }); !ok || !s.AnswersNew() {
		m.closeFloats()
		m.send(msg)
		return
	}
	m.sendReopen(askPrefix, msg)
}

// askPrefix starts the id of a message that an Ask comes of.
const askPrefix = "ask-"

// sendReopen sends msg, which has a tab open again or gone to, with an id
// starting with prefix, and has the keys wait for that tab.
func (m *Model) sendReopen(prefix string, msg protocol.Message) {
	m.closeFloats()
	m.dockLeave() // as askNewTab does
	m.letFixedGo()
	m.askSeq++
	m.reopenAsked, m.reopenAt, m.reopenTab = prefix+strconv.Itoa(m.askSeq), m.now(), ""
	m.reopenKnown = map[string]bool{}
	for _, t := range m.allTabs {
		m.reopenKnown[t.ID] = true
	}
	if msg.Type == protocol.TypeInputAnswer {
		msg.Ask = m.reopenAsked // its ID is the input's
	} else {
		msg.ID = m.reopenAsked
	}
	m.send(msg)
	m.keysToTab(m.reopenAsked)
}

// answersNew reports whether the server says which tab an ask got. One from
// another build may not.
func (m *Model) answersNew() bool {
	s, ok := m.srv.(interface{ AnswersNew() bool })
	return m.answered || ok && s.AnswersNew()
}

// comingAsk is the last ask whose tab isn't here yet, "" for none. A forum,
// board, notes or the main harness counts only with the keys in the terminal, as
// moving along the columns asks for them too.
func (m *Model) comingAsk() string {
	for _, a := range slices.Backward(m.asked) {
		if m.isComing(a.id) && (a.id != m.forumAsked || m.shell.focus == BlockTerminal) {
			return a.id
		}
	}
	return ""
}

// isComing reports whether message ask is still waited on.
func (m *Model) isComing(ask string) bool {
	switch {
	case slices.ContainsFunc(m.newAsks, func(a tabAsk) bool { return a.id == ask }):
		return true
	case ask == m.reopenAsked:
		return m.now().Sub(m.reopenAt) < awaitFor
	case ask == m.forumAsked:
		return !m.forumLate()
	case m.shellAfter != nil && ask == m.shellAfter.ask:
		return true
	}
	return m.madeComing() && ask == m.shell.projects.made.id
}

// forumLate reports whether the forum, board or notes asked for have taken too
// long. The main harness never has: starting it can take longer than a tab, and
// any server says when it's there or can't be.
func (m *Model) forumLate() bool {
	return m.forumKind != protocol.TypeHarness && m.now().Sub(m.forumAt) >= awaitFor
}

// madeComing reports whether a project A has just named is still being made.
func (m *Model) madeComing() bool {
	made := m.shell.projects.made
	return made != nil && m.now().Sub(made.at) <= madeWait
}

// forTab reports whether A is waiting on the tab they asked for: not when
// they're typing in InOut, or have gone to a column, another session or
// another project since.
func (m *Model) forTab() bool {
	if m.comingAsk() == "" || m.typing() || m.tabLeft {
		return false
	}
	f := m.shell.focus
	return f == BlockTerminal || m.madeComing() && f == m.shell.projects.made.from
}

// keepForTab keeps msg, a key or a paste, for the tab that's coming, and
// reports whether it did. With a project being made, n first names another.
func (m *Model) keepForTab(msg tea.Msg) bool {
	if !m.forTab() || m.past != pastNo {
		return false
	}
	if k, ok := msg.(tea.KeyPressMsg); ok && m.shell.focus != BlockTerminal && len(m.tabTyped) == 0 {
		if a, ok := m.keymap.List(k.String()); ok && a == keys.NewProject {
			return false
		}
	}
	if m.forGosCommand(m.comingAsk()) {
		m.notice = "That key was left out, as a command is about to be typed there for you to read"
		return true
	}
	n := 1
	if p, ok := msg.(tea.PasteMsg); ok {
		n += len(p.Content)
	}
	held := n
	for _, t := range m.tabTyped {
		held += t.n
	}
	if held > heldMax {
		ask := m.comingAsk()
		m.tabTyped = slices.DeleteFunc(m.tabTyped, func(t typedForTab) bool { return t.ask == ask })
		m.tabTyped = append(m.tabTyped, typedForTab{ask: ask, n: heldMax}) // nor any more: part of it is no use
		m.notice = "The tab" + stillStarting
		return true
	}
	m.tabTyped = append(m.tabTyped, typedForTab{m.comingAsk(), msg, n})
	m.nowTyping("")
	m.lastTyped.tab = true
	return true
}

// tabAnswered is the server saying that the tab message ask asked for is tab
// id. One not in the list has ended already.
func (m *Model) tabAnswered(ask, id string) {
	m.answered = true
	if i := slices.IndexFunc(m.newAsks, func(a tabAsk) bool { return a.id == ask }); i >= 0 {
		a := m.newAsks[i]
		m.newAsks = slices.Delete(m.newAsks, i, i+1)
		if !m.isTab(id) {
			m.notice = newTabEnded
			return
		}
		from := cameFrom{tab: a.from, empty: a.empty, block: BlockTerminal}
		if i := slices.IndexFunc(m.asked, func(a askedTab) bool { return a.id == ask }); i >= 0 {
			from.block = m.asked[i].block
		}
		m.openedFrom(id, from)
		m.putBeside(id, a.beside)
		m.goToNew(id)
		m.askCame(ask, id)
		return
	}
	if ask == m.reopenAsked {
		m.reopenTab = id // the server takes the window there
		return
	}
	if made := m.shell.projects.made; made != nil && ask == made.id {
		made.tab = id // as above
		return
	}
	m.shellAnswered(ask, id)
}

// askCame notes that the tab asked for with message ask is here, as tab. It's
// named as a float A has opened since may have the keys.
func (m *Model) askCame(ask, tab string) { m.cameAsk, m.cameTab = ask, tab }

// goToNew puts the window on new tab id.
func (m *Model) goToNew(id string) {
	m.setFocus(id)
	m.wentTo(id)
	m.syncShow()
}

// newTabsListed looks for the tabs A asked for among added, those new in a
// list, when the server doesn't say which they are. The window goes to one
// that could be A's by its record, as nothing better will come, but what was
// typed for it is dropped: it may be someone else's. It gives the tab gone
// to, "" for none.
func (m *Model) newTabsListed(added []string) string {
	on := ""
	for _, id := range added {
		t, _ := m.tabInfo(id)
		i := slices.IndexFunc(m.newAsks, func(a tabAsk) bool {
			return t.Kind == a.kind && t.ProjectID == a.project && (t.Parent == "" || t.Parent == a.from) &&
				t.OpenedBy == "" && t.Role == "" && t.Key == ""
		})
		switch {
		case i < 0:
		case m.answersNew():
			m.newAsks[i].maybe = id // should the answer never come
		default:
			m.putBeside(id, m.newAsks[i].beside)
			m.forgetAsk(m.newAsks[i].id) // the window is there, so A's keys work
			m.newAsks = slices.Delete(m.newAsks, i, i+1)
			on = id
		}
	}
	return on
}

// reopenHere follows the tab A asked to have open again, once the server has
// said which it is.
func (m *Model) reopenHere() {
	switch {
	case m.reopenAsked == "" || m.reopenTab == "":
	case !m.isTab(m.reopenTab):
		m.notice = reopenedEnded
		if strings.HasPrefix(m.reopenAsked, askPrefix) {
			m.notice = askEnded
		}
		m.reopenAsked = ""
	case m.focused == m.reopenTab && !m.nothingOpen():
		m.askCame(m.reopenAsked, m.reopenTab)
		m.reopenAsked = ""
	}
}

// passedOver is the server having taken the window to tab id before A went
// somewhere else: a closed tab or a project's harness A asked for is there,
// and the window isn't on its way to it any more.
func (m *Model) passedOver(id string) {
	if id == "" {
		return
	}
	if id == m.reopenTab {
		m.reopenAsked = ""
	}
	if made := m.shell.projects.made; made != nil && made.tab == id {
		m.shell.projects.made = nil
	}
}

// syncTabTyped follows every message: what was typed for a tab is sent to it
// once it's there, and dropped when it isn't coming, which the bottom bar says.
func (m *Model) syncTabTyped() {
	m.giveUpLate()
	m.reopenHere()
	m.followShellAfter()
	came, tab := m.cameAsk, m.cameTab
	m.cameAsk, m.cameTab = "", ""
	m.askLost(came)
	m.asked = slices.DeleteFunc(m.asked, func(a askedTab) bool { return !m.isComing(a.id) })
	typed, lost := m.tabTyped, stoppedKeys{}
	m.tabTyped = nil
	for _, t := range typed {
		if t.ask != came {
			if m.isComing(t.ask) {
				m.tabTyped = append(m.tabTyped, t)
			} else {
				lost.add(t.msg)
			}
			continue
		}
		m.sendTyped(tab, t.msg)
	}
	m.lose(lost.chars)
}

// forgetAsk has message ask no longer waited on, its tab being here as far as
// anyone can tell.
func (m *Model) forgetAsk(ask string) {
	m.asked = slices.DeleteFunc(m.asked, func(a askedTab) bool { return a.id == ask })
}

// askLost stops A's typing when the tab it was for, the last they asked for,
// isn't coming after all, came being the one that has just come. The keys go
// back to where they asked from. A project that can't be made leaves them in
// column 1, where they're stopped only if A has typed since.
func (m *Model) askLost(came string) {
	if len(m.asked) == 0 || m.shell.float != nil || m.typing() || m.tabLeft {
		return
	}
	last := m.asked[len(m.asked)-1]
	if last.id == came || m.isComing(last.id) {
		return
	}
	typed := slices.ContainsFunc(m.tabTyped, func(t typedForTab) bool { return t.ask == last.id })
	if m.shell.focus == BlockTerminal {
		m.Focus(last.block)
	} else if !typed || m.shell.focus != last.block {
		return // in a column, for something else
	}
	late := newTabLate
	switch {
	case strings.HasPrefix(last.id, "reopen-"):
		late = reopenedLate
	case strings.HasPrefix(last.id, askPrefix):
		late = askLate
	case strings.HasPrefix(last.id, protocol.TypeForum+"-"):
		late = "The forum didn't open"
	case strings.HasPrefix(last.id, protocol.TypeBoard+"-"):
		late = "The board didn't open"
	case strings.HasPrefix(last.id, protocol.TypeNotes+"-"):
		late = "The notes didn't open"
	case strings.HasPrefix(last.id, protocol.TypeHarness+"-"):
		late = "The harness didn't open"
	case strings.HasPrefix(last.id, projectAsk):
		late = shellLate
	}
	m.stopTyping(cmp.Or(m.notice, late))
}

// backFrom is where the window goes as tab id ends, when it's a new one A
// asked for and has never pressed enter in: back to the session they asked
// from, which is where the server goes too (backFrom in internal/server).
// With none open in the project then, nor now, there's none again. "" is for
// any other, whose neighbour is next.
func (m *Model) backFrom(id string) string {
	for {
		from, ok := m.newFrom[id]
		switch {
		case !ok:
			return ""
		case from.empty && m.isTab(from.tab) && len(tabsOf(m.allTabs, m.project)) == 0:
			m.leftTab, m.focused = from.tab, from.tab
			return from.tab
		case from.empty:
			return ""
		case m.mayLandOn(from.tab):
			return from.tab
		}
		id = from.tab // it was new itself, and has gone as well
	}
}

// giveUpLate ends the wait for the tabs asked for too long ago, and for a
// project picked (pickLate), so the keys work again, and says so. A new one's that may have come after all is gone
// to (see newTabsListed).
func (m *Model) giveUpLate() {
	late := func(at time.Time) bool { return m.now().Sub(at) >= awaitFor }
	m.newAsks = slices.DeleteFunc(m.newAsks, func(a tabAsk) bool {
		switch {
		case !late(a.at):
			return false
		case m.isTab(a.maybe):
			m.forgetAsk(a.id)
			m.putBeside(a.maybe, a.beside)
			m.goToNew(a.maybe)
		default:
			m.notice = newTabLate
		}
		return true
	})
	if m.agentsComing() && late(m.agents.at) {
		m.agentsGiveUp()
	}
	if m.reopenAsked != "" && late(m.reopenAt) {
		if strings.HasPrefix(m.reopenAsked, askPrefix) {
			m.notice = askLate
		} else if m.answersNew() {
			m.notice = reopenedLate
		}
		m.reopenAsked = ""
	}
	if m.forumAsked != "" && m.forumLate() {
		m.forumAsked = "" // its answer, should it still come, moves nothing
	}
	m.pagesLate()
	if m.picked && late(m.pickedAt) {
		m.pickLate()
	}
	for _, f := range m.scopesUp() {
		f.before = slices.DeleteFunc(f.before, func(a shellAsk) bool {
			if late(a.at) {
				m.notice = newTabLate
				m.lose(heldChars(a.held))
			}
			return late(a.at)
		})
		if f.coming != "" && late(f.askAt) {
			f.goBack(m, newTabLate)
		}
	}
}

// lateTick wakes the window when the first of the tabs it waits for is late,
// nil with none or with that on its way already.
func (m *Model) lateTick() tea.Cmd {
	var ats []time.Time
	for _, a := range m.newAsks {
		ats = append(ats, a.at)
	}
	for _, a := range m.shell.places.pages {
		ats = append(ats, a.at)
	}
	if m.agentsComing() {
		ats = append(ats, m.agents.at)
	}
	if m.reopenAsked != "" {
		ats = append(ats, m.reopenAt)
	}
	if m.forumAsked != "" && !m.harnessComing() {
		ats = append(ats, m.forumAt)
	}
	if m.picked {
		ats = append(ats, m.pickedAt)
	}
	for _, f := range m.scopesUp() {
		for _, a := range f.before {
			ats = append(ats, a.at)
		}
		if f.coming != "" {
			ats = append(ats, f.askAt)
		}
	}
	if m.shellAfter != nil && !m.thereFor(m.shellAfter) {
		ats = append(ats, m.shellAfter.at)
	}
	if len(ats) == 0 || m.lateTicking {
		return nil
	}
	m.lateTicking = true
	first := slices.MinFunc(ats, time.Time.Compare)
	return tea.Tick(max(first.Add(awaitFor).Sub(m.now()), 0)+time.Millisecond, func(time.Time) tea.Msg { return tabLateMsg{} })
}

// aboutOpenTab reports whether action a is about the session that's open.
func aboutOpenTab(a keys.Action) bool {
	switch a {
	case keys.CloseTab, keys.RenameTab, keys.ReloadTab, keys.MoveTab, keys.MoveTabEarlier, keys.MoveTabLater, keys.CopyMode, keys.Grab, keys.CopyMenu, keys.Rewind, keys.ClearAgentNotes, keys.EndWait, keys.Pins, keys.SplitPane, keys.ArrangePanes,
		keys.SplitLast, keys.SplitMain, keys.ShellRight, keys.ShellBelow, keys.ClaudeBeside:
		return true
	}
	return a.InSplitOnly()
}
