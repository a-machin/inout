package app

// This file is one of InOut's actions asked for by an agent (inout act): the
// server says which, about what, and the window does it with the code its keys
// use and answers how it went. A key that opens something also closes it, but
// an agent asked to open what's open already leaves it be.

import (
	"regexp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/acts"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// actAsked does the action msg asks for and answers. While the user is in the
// middle of something it would lose or send elsewhere, it does nothing and
// says so, and the server asks again.
func (m *Model) actAsked(msg protocol.Message) tea.Cmd {
	if msg.Act == nil {
		return nil
	}
	a, answer, cmd := *msg.Act, protocol.Act{Busy: true}, tea.Cmd(nil)
	known, _ := acts.Find(a.Name)
	if a.Name == protocol.ActMayGo {
		known.Goes = true
	}
	if m.actOpen(a) {
		answer = protocol.Act{Said: actThere}
	} else if known.Goes && a.Unsent && m.programKeys() != "" {
		answer.Unsent = true // the rest of it would go wherever this went
	} else if m.busyFor(known, a.From) {
	} else if a.Name == protocol.ActMayGo {
		answer, known.Goes = protocol.Act{Said: "yes"}, false // the bar has nothing to say yet
	} else {
		answer, cmd = m.act(a, known.Goes)
	}
	if answer.Busy && a.Offer && m.keepShow(a) {
		answer = protocol.Act{Offered: true}
	} else if known.Goes && answer.Why == "" && !answer.Busy {
		m.toShow = wantShow{} // the user has been taken somewhere since
	}
	answer.Name = a.Name
	if answer.Said != "" && (answer.Undo != "" || known.Goes || a.Name == acts.EvenPanes) && m.notice == "" {
		m.notice = cleanLine(a.By) + ": " + answer.Said
	}
	m.send(protocol.Message{Type: protocol.TypeAct, ID: msg.ID, Act: &answer})
	return cmd
}

// actThere is the answer when the window is where it was asked to go.
const actThere = "that's where the window was already"

// actOpen reports whether what a opens is up now and has the keys, so that
// busyFor would wait for it to go.
func (m *Model) actOpen(a protocol.Act) bool {
	switch a.Name {
	case "settings", "project-settings":
		if !m.placeShowing() || m.settingsPage.finding() {
			return false
		}
		own := m.settingsPage.group == groupProject
		return own == (a.Project != "") && (!own || m.settingsPage.here == a.Project)
	case "help":
		_, up := m.shell.float.(helpFloat)
		return up
	}
	return false
}

// busyFor reports whether a has to wait. One that goes somewhere takes the
// keys, so it waits for anything the user is doing, and while a plugin's strip
// or float has them, as an answer may be half written there. One that stays waits only for
// what it would change under them. from is the tab that asks: in a plugin's float
// or strip it was asked there.
func (m *Model) busyFor(a acts.Act, from string) bool {
	if m.typing() {
		return true
	}
	if !a.Goes {
		return m.mode == modeCopy || m.mode == modeGrab || m.mode == modeCard || m.mode == modeArrange || m.mode == modeSplitSide
	}
	stopped := !m.stoppedAt.IsZero() && m.now().Sub(m.stoppedAt) < typingPause
	return m.mode != modeTab || m.placeShowing() || m.dockKeys() && (from == "" || m.dock.tab != from) || m.pluginUp() != "" && (from == "" || m.termID() != from) || m.midSentence() || stopped || m.awaiting || m.shell.session.asking || m.onTheWay() || m.scopeComing() || m.link != linkUp
}

func (m *Model) act(a protocol.Act, goes bool) (protocol.Act, tea.Cmd) {
	if a.Name == acts.FocusProject || a.Name == acts.LeaveFocus {
		return m.actFocus(a), nil
	}
	if goes {
		return m.actGoes(a)
	}
	switch a.Name {
	case acts.SplitPane:
		return m.actSplit(a), nil
	case acts.TakeOutPane:
		if m.splitWith(a.Tab) < 0 {
			return actWhy(m.actTab(a.Tab) + " isn't in a split"), nil
		}
		undo := m.actBack(a.Tab)
		m.LeaveSplit(a.Tab)
		return protocol.Act{Said: "took " + m.actTab(a.Tab) + " out of its split", Undo: undo}, nil
	case acts.SwapPanes:
		i := m.splitWith(a.Tab)
		if i < 0 || a.Tab == a.Beside || !m.splits[i].Has(a.Beside) {
			return actWhy(m.actTab(a.Tab) + " and " + m.actTab(a.Beside) + " aren't two panes of one split"), nil
		}
		splits := slices.Clone(m.splits)
		splits[i] = splits[i].Swapped(a.Tab, a.Beside)
		m.changeSplits(splits)
		return protocol.Act{Said: "swapped " + m.actTab(a.Tab) + " and " + m.actTab(a.Beside), Undo: a.Name + " " + a.Tab + " --beside " + a.Beside}, nil
	case acts.ResizePane:
		return m.actResize(a), nil
	case acts.EvenPanes:
		return m.actEven(a.Tab), nil
	case acts.FillPanel:
		return m.actFill(a.Tab), nil
	case acts.ShowPanes:
		return m.actShowPanes(a.Tab), nil
	case acts.Fold, acts.Unfold:
		return m.actFold(a.Heading, a.Name == acts.Fold), nil
	case acts.Zoom:
		if f := m.shell.focus; !m.zoomed && f != BlockTerminal && f != BlockNone {
			return actWhy("the user's keys are in a list that zoom hides"), nil
		}
		cmd := m.do(keys.Zoom)
		said := "showed the lists again"
		if m.zoomed {
			said = "gave the session the whole window"
		}
		return protocol.Act{Said: said, Undo: a.Name}, cmd
	}
	return actWhy("this window doesn't know the action " + a.Name), nil
}

func actWhy(why string) protocol.Act { return protocol.Act{Why: why} }

// actTab is tab id as an answer names it.
func (m *Model) actTab(id string) string {
	t, ok := m.tabInfo(id)
	if !ok {
		return "that tab"
	}
	return cleanWhole(sessionName(m.projects, t))
}

var actSides = map[string]layout.Side{"": layout.SideRight, "right": layout.SideRight, "left": layout.SideLeft, "up": layout.SideUp, "down": layout.SideDown}

func (m *Model) actSplit(a protocol.Act) protocol.Act {
	side, ok := actSides[a.Side]
	if !ok {
		return actWhy("a side is left, right, up or down, not " + a.Side)
	}
	undo := acts.TakeOutPane + " " + a.Tab
	if m.splitWith(a.Tab) >= 0 {
		undo = m.actBack(a.Tab)
	}
	if why := m.SplitBeside(a.Tab, a.Beside, side); why != "" {
		return actWhy(why)
	}
	said := "put " + m.actTab(a.Tab) + " beside " + m.actTab(a.Beside)
	if shown, ok := m.shownSplit(); !ok || !shown.Has(a.Tab) {
		said += ", which isn't on screen now"
	}
	return protocol.Act{Said: said, Undo: undo}
}

// actPanes puts split in the place of split i.
func (m *Model) actPanes(i int, split layout.Panes) {
	splits := slices.Clone(m.splits)
	splits[i] = split
	m.changeSplits(splits)
}

// readingIn reports whether the user has scrolled back in a pane of split. A
// change of its size would take them to the end.
func (m *Model) readingIn(split layout.Panes) bool {
	return m.offLive() && split.Has(m.focused)
}

// unseen is what an answer adds for a split that isn't on screen.
func (m *Model) unseen(split layout.Panes) string {
	if shown, ok := m.shownSplit(); ok && slices.Equal(shown.Tabs(), split.Tabs()) {
		return ""
	}
	return ", which isn't on screen now"
}

// actResize makes a pane a tenth of the panel bigger or smaller.
func (m *Model) actResize(a protocol.Act) protocol.Act {
	area := m.splitArea()
	var back string
	var cells int
	down := a.Side == "taller" || a.Side == "shorter"
	switch a.Side {
	case "wider":
		back, cells = "narrower", max(area.W/10, 1)
	case "narrower":
		back, cells = "wider", -max(area.W/10, 1)
	case "taller":
		back, cells = "shorter", max(area.H/10, 1)
	case "shorter":
		back, cells = "taller", -max(area.H/10, 1)
	default:
		return actWhy("give side as wider, narrower, taller or shorter")
	}
	i := m.splitWith(a.Tab)
	switch {
	case i < 0:
		return actWhy(m.actTab(a.Tab) + " isn't in a split")
	case !m.splitFits(m.splits[i]):
		return actWhy("the window has no room for that split now, so its sizes can't be changed")
	case slices.ContainsFunc(m.splits[i].Tabs(), func(tab string) bool { return m.filled[tab] && m.fills(tab) }):
		return actWhy("one pane of that split has the whole panel: " + acts.ShowPanes + " shows them all first")
	case m.readingIn(m.splits[i]):
		return protocol.Act{Busy: true}
	}
	to, edge, exact := m.splits[i].Grown(area, a.Tab, down, cells)
	was, _ := m.splits[i].Rects(area)
	is, _ := to.Rects(area)
	switch {
	case !edge:
		return actWhy("no pane is beside " + m.actTab(a.Tab) + " that way, so it can't be " + a.Side)
	case slices.Equal(was, is):
		return actWhy(m.actTab(a.Tab) + " can't be any " + a.Side)
	}
	said := "made " + m.actTab(a.Tab) + " " + a.Side + m.unseen(to)
	if !exact {
		said += ". Undoing it may leave the sizes a little different"
	}
	m.actPanes(i, to)
	return protocol.Act{Said: said, Undo: acts.ResizePane + " " + a.Tab + " --side " + back}
}

func (m *Model) actEven(tab string) protocol.Act {
	i := m.splitWith(tab)
	if i < 0 {
		return actWhy(m.actTab(tab) + " isn't in a split")
	}
	to := even(m.splits[i])
	was, _ := m.splits[i].Rects(m.splitArea())
	is, _ := to.Rects(m.splitArea())
	if slices.Equal(was, is) {
		return protocol.Act{Said: "the panes of " + m.actTab(tab) + "'s split are even already"}
	}
	if m.readingIn(to) {
		return protocol.Act{Busy: true}
	}
	said := "made the panes of " + m.actTab(tab) + "'s split even" + m.unseen(to) + ". The sizes they had aren't kept"
	m.actPanes(i, to)
	return protocol.Act{Said: said}
}

// actFill gives a pane the panel to itself. It doesn't hide the pane the
// user's keys are in.
func (m *Model) actFill(tab string) protocol.Act {
	i := m.splitWith(tab)
	if i < 0 {
		return actWhy(m.actTab(tab) + " isn't in a split")
	}
	switch {
	case m.filled[tab] && m.fills(tab):
		return protocol.Act{Said: m.actTab(tab) + " has the whole panel already"}
	case tab != m.focused && m.splits[i].Has(m.focused):
		return actWhy("the user is in another pane of that split, which this would hide")
	case !m.splitFits(m.splits[i]):
		return actWhy("the window has no room for the other panes, so it has the panel already")
	case m.readingIn(m.splits[i]):
		return protocol.Act{Busy: true}
	}
	for _, other := range m.splits[i].Tabs() {
		delete(m.filled, other)
	}
	if m.filled == nil {
		m.filled = map[string]bool{}
	}
	m.filled[tab] = true
	said := "gave " + m.actTab(tab) + " the whole panel"
	if tab != m.focused {
		said += ", which isn't on screen now"
	}
	m.syncShow()
	return protocol.Act{Said: said, Undo: acts.ShowPanes + " " + tab}
}

// actShowPanes undoes actFill, whichever pane of tab's split has the panel.
func (m *Model) actShowPanes(tab string) protocol.Act {
	i := m.splitWith(tab)
	if i < 0 {
		return actWhy(m.actTab(tab) + " isn't in a split")
	}
	tabs := m.splits[i].Tabs()
	at := slices.IndexFunc(tabs, func(tab string) bool { return m.filled[tab] })
	switch {
	case at < 0 && !m.splitFits(m.splits[i]):
		return actWhy("the window has no room to show that split")
	case at < 0:
		return protocol.Act{Said: "no pane has " + m.actTab(tab) + "'s panel to itself, so they show already" + m.unseen(m.splits[i])}
	case m.readingIn(m.splits[i]):
		return protocol.Act{Busy: true}
	}
	delete(m.filled, tabs[at])
	said := "showed every pane of " + m.actTab(tab) + "'s split again" + m.unseen(m.splits[i])
	if !m.splitFits(m.splits[i]) {
		said = m.actTab(tab) + "'s other panes will show again once the window has room"
	}
	m.syncShow()
	return protocol.Act{Said: said, Undo: acts.FillPanel + " " + tabs[at]}
}

// actBack is the action that puts tab back in the split it's in now, beside
// the pane next to it. The sizes may come out different.
func (m *Model) actBack(tab string) string {
	panes, _ := m.splits[m.splitWith(tab)].Rects(Rect{W: 10000, H: 10000}) // room for any
	for _, to := range []struct {
		at   layout.Side
		name string
	}{{layout.SideLeft, ""}, {layout.SideRight, "left"}, {layout.SideUp, "down"}, {layout.SideDown, "up"}} {
		if by := layout.Towards(panes, tab, to.at); by != "" {
			back := acts.SplitPane + " " + tab + " --beside " + by
			if to.name != "" {
				back += " --side " + to.name
			}
			return back
		}
	}
	return ""
}

// headingCount is the number after a heading's words: SESSIONS 4, Archived (2).
var headingCount = regexp.MustCompile(`^(SESSIONS|Archived) \(?\d+\)?$`)

func headingWords(label string) string { return headingCount.ReplaceAllString(label, "$1") }

// actFold folds or unfolds the heading called name, in column 1 or in what
// column 2 lists now. One that is so already stays.
func (m *Model) actFold(name string, fold bool) protocol.Act {
	did, back := "unfolded ", acts.Fold
	if fold {
		did, back = "folded ", acts.Unfold
	}
	answer := func(words string, was bool) protocol.Act {
		if was == fold {
			return protocol.Act{Said: words + " is " + strings.TrimSpace(did) + " already"}
		}
		return protocol.Act{Said: did + words, Undo: back + " " + acts.Quote(words)}
	}
	var there []string
	for _, r := range m.col1AllRows() {
		if !r.heading() || r.Alone {
			continue
		}
		words := headingWords(r.Label)
		if there = append(there, words); !strings.EqualFold(words, name) {
			continue
		}
		if r.Folded != fold {
			m.col1Fold(r.ID)
		}
		return answer(words, r.Folded)
	}
	list := m.shell.list
	for _, r := range list.rowsAt(m, m.listWidth()) {
		if r.Kind != lrHeading || !r.Selectable {
			continue
		}
		words := headingWords(r.Left)
		if there = append(there, words); !strings.EqualFold(words, name) {
			continue
		}
		was := list.folded[foldKey(m, r.Group)]
		if was != fold {
			list.fold(m, r.Group)
		}
		return answer(words, was)
	}
	if len(there) == 0 {
		return actWhy("there are no headings in the lists now")
	}
	return actWhy("no heading is called " + name + ". There are: " + strings.Join(there, ", "))
}

// actPlace is what tells one place in the window from another.
type actPlace struct {
	tab, here, asked string
	on               string // the open float's tab
	picked           bool
	float            Float
	mode             mode
	scope            Scope
	news             int
}

func (m *Model) placeNow() actPlace {
	_, on, _ := m.ScopeOpen()
	return actPlace{m.focused, m.here(), m.forumAsked, on, m.picked, m.shell.float, m.mode, m.shell.scope, len(m.newAsks)}
}

// actGoes does an action that goes somewhere. What the bottom bar would say of
// a key that got nowhere is why it didn't.
func (m *Model) actGoes(a protocol.Act) (protocol.Act, tea.Cmd) {
	from, notice := m.placeNow(), m.notice
	was := m.openScope()
	m.notice = ""
	cmd, why := m.actGo(a)
	if m.placeNow() == from {
		if why == "" {
			why = m.notice
		}
		if why == "" && a.Name == "go-to-needs-you" {
			why = "nothing else is waiting on the user"
		}
		m.notice = notice
	}
	if why != "" {
		return actWhy(why), cmd
	}
	if m.placeNow() == from {
		return protocol.Act{Said: actThere}, cmd
	}
	answer := protocol.Act{Said: "took you here", Undo: protocol.ActUndoBack}
	switch a.Name {
	case "settings", "project-settings", "help", "notifications", "session-timeline", "record-float":
		answer.Undo = protocol.ActUndoEsc // going to the tab under one leaves it up
	case acts.Float, acts.GlobalFloat:
		answer.Said, answer.Undo = "opened the float", acts.CloseFloat
		if was != nil { // in place of that one
			answer.Undo = was.reopens()
		}
	case acts.CloseFloat:
		answer.Said, answer.Undo = "closed the float", was.reopens()
	}
	return answer, cmd
}

// reopens is the action that opens f again.
func (f *scopeFloat) reopens() string {
	if f.scope == ProjectFloat {
		return acts.Float + " " + f.project
	}
	return acts.GlobalFloat
}

func (m *Model) actGo(a protocol.Act) (cmd tea.Cmd, why string) {
	switch a.Name {
	case "board", "forum", "notes", "harness":
		if m.startsHarness(a.Project, a.Name) {
			return nil, m.projectName(a.Project) + "'s main agent isn't running, and going there would start it"
		}
		if tab := m.fixedTab(a.Project, a.Name); tab != "" && tab == m.here() {
			return nil, ""
		}
		if why := m.noFixed(a.Project, a.Name); why != "" {
			return nil, why // before GoToFixed closes what's open
		}
		return m.GoToFixed(a.Project, a.Name), ""
	case acts.Float:
		if a.Project == "" {
			return nil, "the top level has no project float: global-float opens the global one"
		}
		if !m.scopeFits() {
			return nil, tooSmallFor(ProjectFloat.called())
		}
		if m.isArchived(a.Project) {
			return nil, m.projectName(a.Project) + " is archived"
		}
		if f := m.openScope(); f != nil && f.scope == ProjectFloat && f.project != a.Project {
			m.CloseFloat()
		}
		return m.openScopeOf(ProjectFloat, a.Project, ""), ""
	case acts.GlobalFloat:
		return m.OpenScope(GlobalFloat, ""), ""
	case acts.CloseFloat:
		if m.openScope() == nil {
			return nil, "neither a project's float nor the global one is open"
		}
		return m.CloseFloat(), ""
	case acts.GoToProject:
		cmd = m.intoProject(a.Project)
		if m.shell.focus == BlockList {
			m.Focus(BlockTerminal) // the user didn't pick it, and in the list their letters would be commands
		}
		return cmd, ""
	case "project-changes":
		if f, up := m.shell.float.(*changesFloat); up && f.project == a.Project {
			return nil, ""
		}
		return m.goToChanges(a.Project, ""), ""
	case "session-timeline":
		t, _ := m.tabInfo(a.Tab)
		if t.ClaudeSession == "" {
			return nil, m.actTab(a.Tab) + " has no Claude session to show"
		}
		if f, up := m.shell.float.(*activityFloat); up && f.action == keys.Timeline && f.target == t.ClaudeSession {
			return nil, ""
		}
		return m.openTimeline(a.Tab), ""
	case "record-float":
		if t, _ := m.tabInfo(a.Tab); !hasClaude(t) {
			return nil, m.actTab(a.Tab) + " has no Claude session to show"
		}
		return m.OpenRecord(a.Tab), ""
	case "top-harness":
		return m.OpenScope(GlobalFloat, "harness"), ""
	case "notifications":
		return m.OpenScope(GlobalFloat, notesTab), ""
	case "overview":
		return m.openPage(lrOverview), ""
	case "catch-up":
		return m.openPage(lrCatchUp), ""
	case "who-waits":
		if _, up := m.shell.float.(*whoPage); up {
			return nil, ""
		}
		return m.toggleWhoWaits(), ""
	case "settings":
		return m.openSettings(), ""
	case "project-settings":
		if a.Project == "" {
			return nil, "the top level has no settings of its own: settings opens the main ones"
		}
		cmd = m.openProjectSettings(a.Project)
		if p := m.settingsPage; m.placeShowing() && p.here != a.Project {
			return cmd, "the settings have something typed for " + m.projectName(p.here) + " that isn't saved"
		}
		return cmd, ""
	case "help":
		return m.openHelp(), ""
	case "previous-session", "last-project", "go-to-needs-you", "go-back":
		return m.do(keys.Action(a.Name)), ""
	}
	return nil, "this window doesn't know the action " + a.Name
}
