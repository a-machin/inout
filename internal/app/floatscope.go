package app

// This file is the project's float and the global one: the same float with
// different tabs, drawn in floatscopeview.go. Only one is open at a time, and
// opening the other takes its place. Its tabs are the permanent ones in the
// table below, then its shells and pins (floatshells.go). A permanent one is
// either a server tab, whose program gets every key but the window's own, or a
// page the window draws itself. The session under the float stays the open one,
// and closing the float goes back to it.

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// FloatScope is which of the two floats.
type FloatScope int

const (
	ProjectFloat FloatScope = iota // the float of the project A is in
	GlobalFloat                    // the one for everything global
)

// called is what a notice calls the float.
func (s FloatScope) called() string {
	if s == ProjectFloat {
		return theProjectFloat
	}
	return theGlobalFloat
}

// FloatTab is a permanent tab of a float.
type FloatTab struct {
	Name, Mark, Title string
	Key               keys.Action // opens it, and closes the float once it shows
	// Page is what the window draws in it, nil for a server tab. Find is then
	// that tab of project's, "" for none, and Ask has the server open it with
	// message id, which it answers with the same id and the tab, or with an
	// error. A tab with no Ask is only ever one that's there.
	Page FloatPage
	Find func(m *Model, project string) string
	Ask  func(m *Model, project, id string)
	// Count is how many things in it wait on A, after its name in the column,
	// nil for a tab with no count. A plugin's is what it has in the top bar.
	Count  func(m *Model) int
	plugin string
	// Last is after every other permanent tab, the plugins' too, so that it
	// took no other tab's number when it came.
	Last bool
}

// FloatPage is a tab the window draws itself.
type FloatPage interface {
	View(m *Model, w, h int) string
	// Key is every key but the window's own. With false esc closes the float.
	Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd)
	Mouse(m *Model, e BlockMouse) tea.Cmd // X and Y are from the page's top left
	Wheel(m *Model, delta int)
	Hints(m *Model) []Hint
	Shown(m *Model) // it has just come into view
}

// FloatPaster is a page that can take a paste. The bottom bar says that any
// other doesn't.
type FloatPaster interface {
	Paste(m *Model, text string) tea.Cmd
}

// FloatGrabber is a page that at times takes every key, the prefix and the
// window's direct keys included, such as while a new key is being chosen. A
// key it gives back is then the window's, if it's one of those.
type FloatGrabber interface {
	Grabs(m *Model) bool
}

// permanentTabs is each float's permanent tabs, in order. Adding one is an
// entry here. It's filled in by init as the tabs' functions lead back to it.
var permanentTabs map[FloatScope][]FloatTab

func init() {
	permanentTabs = map[FloatScope][]FloatTab{
		ProjectFloat: {
			{Name: "harness", Mark: "✳", Title: projectHarnessName, Key: keys.Harness, Find: (*Model).mainAgentOf},
			fixedFloatTab(protocol.TypeNotes, "✎", "Notes", keys.Notes),
			fixedFloatTab(protocol.TypeForum, "#", "Forum", keys.Forum),
			fixedFloatTab(protocol.TypeBoard, "☐", "Board", keys.Board),
		},
		GlobalFloat: {
			{Name: "harness", Mark: "✳", Title: mainHarnessName, Key: keys.TopHarness,
				Find: func(m *Model, _ string) string { return m.topHarnessID() },
				Ask: func(m *Model, _, id string) {
					m.send(protocol.Message{Type: protocol.TypeHarness, ID: id})
				}},
			{Name: notesTab, Mark: "🔔", Title: "Notifications", Key: keys.Notifications, Page: notesPage{}, Count: (*Model).notesUnread},
			{Name: settingsTab, Mark: "⚙", Title: "Settings", Key: keys.Settings, Page: settingsPlace{}, Last: true},
		},
	}
}

// scopeFloat is one of the two floats over the screen.
type scopeFloat struct {
	leaving string // the tab A is on the way to from a plugin's tab in it
	scope   FloatScope
	project string // "" for the global one
	on      string // the tab showing: a permanent one's name, a shell's or pin's id, "" while one asked for is to come
	tab     string // its server tab, "" for a page, or with none there (yet)
	ask     string // the id of the message it waits on, "" for none
	top     int    // the first row of the tab column that's drawn
	// comingBack is that A picked its tab with the server still to bring it back.
	comingBack bool
	esc        bool // esc, for the program, is the last thing A pressed in the float

	// again is when each permanent tab was last asked for again, its program
	// having stopped (askEnded).
	again map[string]time.Time

	// For a shell or pin asked for: what the title calls it, since when it's
	// waited on, and the tab that showed before, "" for none.
	coming string
	askAt  time.Time
	back   string
	before []shellAsk         // the ones asked for before it that are still to come
	shells []protocol.TabInfo // its shells and pins as last seen, for what's next to one that goes
}

func (f *scopeFloat) Name() string {
	if f.scope == ProjectFloat {
		return "project-float"
	}
	return "global-float"
}

func (f *scopeFloat) Tab() string { return f.tab }
func (f *scopeFloat) Dims() bool  { return true }

// Closed only says that something typed in Settings is kept: the show that
// follows tells the server its tab isn't shown, and the tab's program keeps
// running.
func (f *scopeFloat) Closed(m *Model) {
	f.loseBefore(m)
	if p := m.settingsPage; p != nil {
		p.closedOn = p.presses
	}
	if f.scope == GlobalFloat && f.on == settingsTab && m.settingsPage != nil && (m.unsaved() != "" || len(m.settingsPage.formsBack) > 0) {
		m.notice = "What you typed in Settings is kept, and isn't saved yet."
	}
}

// tabs is its permanent tabs: InOut's own, then the plugins'.
func (f *scopeFloat) tabs(m *Model) []FloatTab {
	tabs := append(slices.Clip(m.repoFloatTabs(f, permanentTabs[f.scope])), m.pluginFloatTabs(f.scope)...)
	slices.SortStableFunc(tabs, func(a, b FloatTab) int { return last(a) - last(b) })
	return tabs
}

func last(t FloatTab) int {
	if t.Last {
		return 1
	}
	return 0
}

// named is its permanent tab called name.
func (f *scopeFloat) named(m *Model, name string) (t FloatTab, ok bool) {
	i := slices.IndexFunc(f.tabs(m), func(t FloatTab) bool { return t.Name == name })
	if i < 0 {
		return FloatTab{}, false
	}
	return f.tabs(m)[i], true
}

// page is the page showing, nil for a server tab.
func (f *scopeFloat) page(m *Model) FloatPage {
	t, _ := f.named(m, f.on)
	return t.Page
}

// found is the server tab of the tab showing, "" when it isn't there.
func (f *scopeFloat) found(m *Model) string {
	t, permanent := f.named(m, f.on)
	switch {
	case !permanent:
		shell, _ := f.shellTab(m, f.on)
		return shell.ID
	case t.Find != nil:
		return t.Find(m, f.project)
	}
	return ""
}

// startsFresh reports whether the server has to be asked for the tab showing
// though it's there: it may start the main harness fresh first.
func (f *scopeFloat) startsFresh() bool { return f.scope == GlobalFloat && f.on == "harness" }

// missing is why the tab showing has nothing in it and waits for nothing, ""
// when it has or does. Only a project's harness can be missing, as any other
// tab is asked for.
func (f *scopeFloat) missing(m *Model) string {
	if t, _ := f.named(m, f.on); t.Page != nil || t.Ask != nil || f.tab != "" || f.ask != "" {
		return ""
	}
	if f.on == repoAgentTab {
		return f.tabTitle(m) + " isn't running"
	}
	return m.projectName(f.project) + " has no harness"
}

// onHarness reports whether the tab showing is a harness: a project's, a
// repo's or the main one.
func (f *scopeFloat) onHarness() bool { return f.on == "harness" || f.on == repoAgentTab }

// lastTabKey is what f's last tab is kept under in Model.lastFloatTab.
func (f *scopeFloat) lastTabKey() string {
	if f.scope == GlobalFloat {
		return "|"
	}
	return f.project
}

// pick makes the tab called name (a shell or pin by its id) the one showing,
// and works out which server tab it is or what to ask for it with. arrive does
// the rest.
func (f *scopeFloat) pick(m *Model, name string) {
	f.on, f.tab, f.ask, f.coming, f.back, f.before, f.esc = name, "", "", "", "", nil, false
	f.shells = shellTabs(m, f.scope, f.project)
	if m.lastFloatTab == nil {
		m.lastFloatTab = map[string]string{}
	}
	if f.scope != GlobalFloat || name != settingsTab {
		m.lastFloatTab[f.lastTabKey()] = name // the float's own key never opens it on the settings
	}
	if id := f.found(m); !f.startsFresh() || m.comesBack(id) {
		f.tab = id // asked for once it's back, if it has to be (followScopes)
	}
	if t, _ := f.named(m, name); f.tab == "" && t.Ask != nil {
		f.ask = m.scopeAsk(name)
	}
	f.comingBack = m.comesBack(f.tab)
	f.scroll(m)
}

// scopeAsk is a new id for a message asking for the permanent tab called name.
func (m *Model) scopeAsk(name string) string {
	m.harnessSeq++
	return name + "-" + strconv.Itoa(m.harnessSeq)
}

// arrive follows pick once the float is up: the server is asked for the tab,
// and a page is told it shows.
func (f *scopeFloat) arrive(m *Model) {
	t, _ := f.named(m, f.on)
	if f.ask != "" {
		t.Ask(m, f.project, f.ask)
	}
	if t.Page != nil {
		t.Page.Shown(m)
	}
	f.seen(m)
}

// seen is f's tab having come into view.
func (f *scopeFloat) seen(m *Model) {
	m.toastSeen(f.tab)
	m.shell.list.forumTabs(m)
}

// show changes the open float to the tab called name. What was typed for the
// one before it is dropped, but for the notes (keepNote).
func (f *scopeFloat) show(m *Model, name string) {
	if name == f.on {
		return
	}
	m.leaveCopy()
	m.loseHeld()
	f.loseBefore(m)
	f.pick(m, name)
	m.syncShow()
	f.arrive(m)
}

// openScope is the open float when it's one of the two, else nil.
func (m *Model) openScope() *scopeFloat {
	f, _ := m.shell.float.(*scopeFloat)
	return f
}

// ScopeOpen is which of the two floats is open, and the name of its tab.
func (m *Model) ScopeOpen() (scope FloatScope, tab string, ok bool) {
	f := m.openScope()
	if f == nil {
		return 0, "", false
	}
	return f.scope, f.on, true
}

// projectHere is the project A is in: the open tab's, as the window's own is
// only as new as the server's last list, or with nothing open the window's.
// On the way to a project with no tabs it's that one.
func (m *Model) projectHere() string {
	if m.goingEmpty() {
		return m.pickedTo
	}
	if v := m.viewing(); v != "" {
		return v
	}
	tab := m.Selection().Tab
	if m.goingTo(m.focused) {
		tab = m.focused // from a project with nothing open, as the list still has it
	}
	if tab == "" {
		return m.project
	}
	return m.projectOf(tab)
}

// scopeHere is the float that asking for scope's acts on: at the top level
// there's no project to show one for, so it's the global one. A project's
// still open there, or a tab asked for by name, stays the project's.
func (m *Model) scopeHere(scope FloatScope, tab string) FloatScope {
	f := m.openScope()
	if scope == ProjectFloat && tab == "" && (f == nil || f.scope != ProjectFloat) && m.projectHere() == "" {
		return GlobalFloat
	}
	return scope
}

// ToggleScope closes scope's float when it's open on tab, "" for any, and
// otherwise opens it there.
func (m *Model) ToggleScope(scope FloatScope, tab string) tea.Cmd {
	scope = m.scopeHere(scope, tab)
	if f := m.openScope(); f != nil && f.scope == scope && (tab == "" || tab == f.on) {
		return m.CloseFloat()
	}
	return m.OpenScope(scope, tab)
}

// OpenScope opens scope's float on tab, "" for the one it was last on, in
// place of any other float. When it's open already it changes to tab. When it
// can't open, the bottom bar says why and what's open stays.
func (m *Model) OpenScope(scope FloatScope, tab string) tea.Cmd {
	scope = m.scopeHere(scope, tab)
	project := ""
	if scope == ProjectFloat {
		project = m.projectHere()
	}
	return m.openScopeOf(scope, project, tab)
}

// openScopeOf is OpenScope for the float of project, "" for the global one.
func (m *Model) openScopeOf(scope FloatScope, project, tab string) tea.Cmd {
	f := m.openScope()
	if f == nil || f.scope != scope {
		f = &scopeFloat{scope: scope, project: project}
	}
	if tab != "" && !f.has(m, tab) {
		m.notice = upperFirst(scope.called()) + " has no " + tab
		return nil
	}
	if f == m.openScope() {
		if tab != "" {
			f.show(m, tab)
		}
		return nil
	}
	if scope == ProjectFloat {
		if f.project == "" {
			m.notice = "The top level has no project " + tab
			return nil
		}
		if m.isArchived(f.project) {
			m.notice = m.projectName(f.project) + " is archived"
			return nil
		}
	}
	if !m.scopeFits() {
		m.notice = tooSmallFor(scope.called())
		return nil
	}
	if tab == "" {
		tab = m.lastFloatTab[f.lastTabKey()]
		if !f.has(m, tab) {
			tab = firstOwnTab(f.tabs(m))
		}
	}
	t, _ := f.named(m, tab)
	over := t.plugin != "" && m.spaceOver != nil && m.spaceOver == m.shell.float // see RunCommandOver
	f.pick(m, tab)
	cmd := tea.Cmd(nil)
	if over {
		cmd = m.OpenFloatOver(f)
	} else {
		cmd = m.OpenFloat(f)
	}
	f.arrive(m)
	return cmd
}

// isArchived reports whether project is one A has archived.
func (m *Model) isArchived(project string) bool {
	return slices.ContainsFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == project && p.Archived })
}

// scopeFits reports whether the window has room for the two floats.
func (m *Model) scopeFits() bool {
	window, _ := m.floatAreas()
	r := FloatFrame(window)
	return r.W >= spaceMinW && r.H >= spaceMinH
}

// Key sends every key to the tab showing but the window's own: the prefix and
// the direct keys. Of the keys that move focus between blocks only left is
// the window's, which closes the float and goes to column 2. Esc is the
// program's, however often it's pressed (see escUnused). In the notes and
// with no program it closes the float.
func (f *scopeFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	name := k.String()
	f.esc = false
	if p, ok := f.page(m).(FloatGrabber); ok && p.Grabs(m) {
		if took, cmd := f.page(m).Key(m, k); took || !m.windowKey(name) {
			return true, cmd
		}
	}
	if m.windowKey(name) {
		switch a, _ := m.keymap.Direct(name); a {
		case keys.FocusDown, keys.FocusUp, keys.FocusRight:
		default:
			return false, nil
		}
	}
	if p := f.page(m); p != nil {
		return p.Key(m, k)
	}
	if name == "esc" {
		switch {
		// No program there to take it. For one still to come, an esc after
		// other typing is part of that, and held with it.
		case f.missing(m) != "", f.tab == "" && len(m.floatHeld) == 0:
			return false, nil
		case f.onNotes():
			m.typedAway()
			return true, m.CloseFloat()
		}
		f.esc = true
		m.nowTyping(name) // a click on the program's hint for it comes here too
	}
	m.sendKey(k)
	return true, nil
}

// notInAFloat is what the keys about a session's tab say in a float.
const notInAFloat = "That key works on a session, not in a float"

// reloads is the tab showing when a reload starts its program again: a view
// of InOut's own, or a plugin's permanent tab.
func (f *scopeFloat) reloads(m *Model) (protocol.TabInfo, bool) {
	if f.tab == "" || f.onHarness() || f.onShell(m) || f.page(m) != nil {
		return protocol.TabInfo{}, false
	}
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.floats, m.panelTabs} {
		if i := tabIndex(list, f.tab); i >= 0 {
			return list[i], true
		}
	}
	return protocol.TabInfo{}, false
}

// does runs window action a when it's about the float's own tabs, reporting
// whether it was: never about the session under it.
func (f *scopeFloat) does(m *Model, a keys.Action) bool {
	f.esc = false
	type tab struct{ name, title string }
	var tabs []tab
	for _, t := range f.tabs(m) {
		tabs = append(tabs, tab{t.Name, t.Title})
	}
	for _, t := range shellTabs(m, f.scope, f.project) {
		tabs = append(tabs, tab{t.ID, cleanLine(t.Name)})
	}
	if n := a.TabNumber(); n > 0 {
		if n > len(tabs) {
			m.notice = upperFirst(f.scope.called()) + " has no tab " + strconv.Itoa(n)
			return true
		}
		if tabs[n-1].name == f.on {
			m.notice = "Already on " + tabs[n-1].title
		}
		f.show(m, tabs[n-1].name)
		return true
	}
	switch a {
	case keys.SideView:
		if !f.onHarness() {
			return false
		}
		if f.on == repoAgentTab {
			m.viewFrom(m.projectOf(f.tab))
		}
		m.goToSideOf(f.tab)
		return true
	case keys.NextTab, keys.PrevTab:
		step := 1
		if a == keys.PrevTab {
			step = -1
		}
		from := cmp.Or(f.on, f.back) // the one before, while one asked for is to come
		at := slices.IndexFunc(tabs, func(t tab) bool { return t.name == from })
		if len(tabs) == 1 && f.on != "" {
			m.notice = upperFirst(f.scope.called()) + " has only this tab"
		}
		f.show(m, tabs[(max(at, 0)+step+len(tabs))%len(tabs)].name)
		return true
	case keys.NewTab:
		f.newShell(m)
		return true
	case keys.Settings:
		if f.scope == GlobalFloat && f.on == settingsTab {
			m.openSettings() // which closes it, or goes on from the project's
			return true
		}
	case keys.ProjectSettings:
		if f.scope == GlobalFloat && f.on == settingsTab {
			m.openProjectSettings(m.projectHere())
			return true
		}
	case keys.CloseTab:
		if t, ok := f.shellTab(m, f.on); ok {
			f.closeShell(m, t)
		} else {
			m.CloseFloat() // a permanent tab stays, and one to come isn't there to close
		}
		return true
	case keys.CopyMode, keys.Grab, keys.CopyMenu, keys.Rewind:
		if f.tab != "" {
			return false
		}
		m.notice = "There's nothing to copy here"
		return true
	case keys.Pins:
		if m.pinsTab() == "" {
			m.notice = noPinsHere
			return true
		}
		m.openPins()
		return true
	case keys.ReloadTab:
		if t, ok := f.reloads(m); ok {
			m.askReload(t, "Update "+cleanLine(t.Name)+" to the newest InOut?", true)
			return true
		}
		m.notice = notInAFloat
		return true
	case keys.RenameTab, keys.MoveTab, keys.MoveTabEarlier, keys.MoveTabLater, keys.SplitPane, keys.ArrangePanes,
		keys.SplitLast, keys.SplitMain, keys.ShellRight, keys.ShellBelow, keys.ClaudeBeside:
		m.notice = notInAFloat
		return true
	}
	if a.InSplitOnly() {
		m.notice = notInAFloat
		return true
	}
	if a == keys.Harness && f.scope == ProjectFloat && m.startsHarness(f.project, "harness") {
		m.GoToFixed(f.project, "harness") // in the main area, as from anywhere else
		return true
	}
	for _, t := range f.tabs(m) {
		if t.Key == a {
			m.ToggleScope(f.scope, t.Name)
			return true
		}
	}
	return false
}

// scopesUp is the two floats wherever they are among the floats.
func (m *Model) scopesUp() []*scopeFloat {
	var out []*scopeFloat
	for _, f := range m.floatsUp() {
		if s, is := f.(*scopeFloat); is {
			out = append(out, s)
		}
	}
	return out
}

// waitsOn reports whether f waits for a permanent tab on message id. A shell
// or pin asked for is shellAnswered's and shellRefused's.
func (f *scopeFloat) waitsOn(id string) bool { return id != "" && f.ask == id && f.coming == "" }

// scopeArrived is the server's answer to message id, whichever tab it asked
// for: the one a float waits for is tab. It reports whether one waits for it.
// An answer for a tab A has since left shows nothing. One that isn't in the
// list has ended already, so it's a refusal.
func (m *Model) scopeArrived(id, tab string) bool {
	for _, f := range m.scopesUp() {
		switch {
		case !f.waitsOn(id):
			continue
		case !m.isTab(tab) && tabIndex(m.floats, tab) < 0:
			m.notice = f.tabTitle(m) + " didn't open"
			m.scopeRefused(id)
		default:
			f.ask, f.tab = "", tab
			m.syncShow()
			m.sendHeld()
			f.seen(m)
		}
		return true
	}
	return false
}

// scopeRefused closes the float that waits on message id, as the server
// couldn't open its tab. The bottom bar says why, and what has become of notes
// typed for it, though A may have left them since.
func (m *Model) scopeRefused(id string) {
	if id == "" {
		return
	}
	m.saysKept(id)
	m.takeDownFloats(func(x Float) bool {
		f, is := x.(*scopeFloat)
		return is && f.waitsOn(id)
	})
}

// followScopes follows a new list of tabs and projects. A project's float
// shows its harness as it comes and goes, and asks again for any other tab
// that has ended. The global one closes as the main harness ends, as only
// asking the server again gets another, and a project's closes as the project
// is archived. Shells and pins are followShells'.
func (m *Model) followScopes() {
	m.sendKeptNotes()
	m.followShells()
	for _, f := range m.scopesUp() {
		if f.comingBack && !m.comesBack(f.tab) && m.isTab(f.tab) && f.startsFresh() {
			f.comingBack, f.tab, f.ask = false, "", m.scopeAsk(f.on) // what's typed is held until the answer
			t, _ := f.named(m, f.on)
			t.Ask(m, f.project, f.ask)
		}
		if f.ask == "" && f.page(m) == nil && !f.startsFresh() {
			was := f.tab
			f.tab = f.found(m)
			if was != "" && f.tab != was && f == m.openScope() {
				m.loseHeld() // it was for that one, which never came back
			}
		}
	}
	m.takeDownFloats(func(x Float) bool {
		f, is := x.(*scopeFloat)
		switch {
		case !is:
			return false
		case f.scope == ProjectFloat && m.isArchived(f.project):
			m.notice = m.projectName(f.project) + " was archived"
			return true
		}
		return f.startsFresh() && f.ask == "" && !m.isTab(f.tab)
	})
	m.askEnded()
}

// fitScopes follows the window's size: a float it has no room for any more
// closes, saying why in the bottom bar.
func (m *Model) fitScopes() {
	if !m.scopeFits() {
		m.takeDownFloats(func(x Float) bool {
			f, is := x.(*scopeFloat)
			if is {
				m.notice = tooSmallFor(f.scope.called())
			}
			return is
		})
	}
	for _, f := range m.scopesUp() {
		f.scroll(m)
	}
}
