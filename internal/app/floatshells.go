package app

// This file is the shells and pins in the two floats (floatscope.go), after
// their permanent tabs. A shell belongs to a project's float, or to the
// global one, and runs on whatever session ends. A pin is a tab of the
// session it was pinned in, and shows in the float of that session's project.
// Here too is going to a shell: one in another project's float takes the
// window to that project first.

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

const (
	// shellStarting is the line a float shows until the server has made the
	// shell asked for, and newShellTitle what its title calls that shell.
	shellStarting = "Starting a shell…"
	newShellTitle = "New shell"
	// shellLate is the notice when the shell A goes to doesn't open.
	shellLate = "The shell didn't open"
)

// spaceClosingFor is how long a shell or pin being closed is left out of its
// float. One still there after that didn't close.
const spaceClosingFor = 5 * time.Second

// isOldNotes reports whether t is a note open in nvim from before the notes
// were the project's. Nothing opens one now, and what's in it may not be saved.
func isOldNotes(t protocol.TabInfo) bool { return t.FloatOf != "" && t.Space == "notes/notes.notes" }

// FloatingSpaceTabs is every shell and pin there is, in either float and of
// any project, oldest first, with the old notes but no other plugin's space.
func (m *Model) FloatingSpaceTabs() []protocol.TabInfo {
	var out []protocol.TabInfo
	for _, t := range m.floats {
		if t.FloatShell || t.FloatOf != "" && t.Space == "" || isOldNotes(t) {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(a, b protocol.TabInfo) int { return a.Order - b.Order })
	return out
}

// openSpaceTabs is FloatingSpaceTabs without those being closed, which the
// server lists until their programs exit.
func (m *Model) openSpaceTabs() []protocol.TabInfo {
	return slices.DeleteFunc(m.FloatingSpaceTabs(), func(t protocol.TabInfo) bool {
		at, closing := m.spaceClosing[t.ID]
		return closing && m.now().Sub(at) < spaceClosingFor
	})
}

// floatOf is the float that shell or pin t is in, and its project. One of a
// project the window doesn't know is in the global one, so there's always a
// float that shows it.
func (m *Model) floatOf(t protocol.TabInfo) (scope FloatScope, project string) {
	project = t.ProjectID
	if t.FloatOf != "" {
		project = m.projectOf(t.FloatOf)
	}
	if !slices.ContainsFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == project }) {
		return GlobalFloat, ""
	}
	return ProjectFloat, project
}

// shellTabs is the shells in scope's float of project ("" for the global
// one) in order, then the pins in it.
func shellTabs(m *Model, scope FloatScope, project string) []protocol.TabInfo {
	var shells, pins []protocol.TabInfo
	for _, t := range m.openSpaceTabs() {
		if s, p := m.floatOf(t); s != scope || p != project {
			continue
		}
		if t.Pin != "" {
			pins = append(pins, t)
		} else {
			shells = append(shells, t)
		}
	}
	return append(shells, pins...)
}

// tabIndex is where tab id is in tabs, -1 when it isn't.
func tabIndex(tabs []protocol.TabInfo, id string) int {
	// A tab is big, so none is copied to look at its id.
	for i := range tabs {
		if tabs[i].ID == id {
			return i
		}
	}
	return -1
}

// shellTab is f's shell or pin id.
func (f *scopeFloat) shellTab(m *Model, id string) (t protocol.TabInfo, ok bool) {
	tabs := shellTabs(m, f.scope, f.project)
	i := tabIndex(tabs, id)
	if i < 0 {
		return protocol.TabInfo{}, false
	}
	return tabs[i], true
}

// has reports whether f has a tab called name: a permanent one, or a shell or
// pin by its id.
func (f *scopeFloat) has(m *Model, name string) bool {
	if _, ok := f.named(m, name); ok {
		return true
	}
	_, ok := f.shellTab(m, name)
	return ok
}

// onShell reports whether a shell or pin shows, or one asked for is to.
func (f *scopeFloat) onShell(m *Model) bool {
	_, permanent := f.named(m, f.on)
	return !permanent
}

// shellAsk is a shell or pin asked for with message id, with another asked for
// since, and what was typed for it.
type shellAsk struct {
	id   string
	at   time.Time
	held []protocol.Message
}

// newShell asks for a shell in f. A project's starts in the project's folder
// and a global one in that of the tab open in the window. Asking counts as
// typing, as that's what A does next.
func (f *scopeFloat) newShell(m *Model) {
	msg := protocol.Message{Kind: "shell", FloatShell: true, Project: f.project}
	if t, ok := m.openTab(); ok && f.scope == GlobalFloat {
		msg.Tab = t.ID
	}
	f.await(m, msg, newShellTitle)
	m.nowTyping("")
}

// await asks the server for a shell or pin with msg, a new message, and shows
// nothing until it comes: what A types from now is for that one and not the
// tab that was showing, or one asked for before, which still gets its own.
// title is what f's title calls it meanwhile.
func (f *scopeFloat) await(m *Model, msg protocol.Message, title string) {
	m.leaveCopy()
	if f.coming != "" {
		f.before = append(f.before, shellAsk{f.ask, f.askAt, m.floatHeld})
		m.dropHeld()
	}
	m.loseHeld()
	if f.on != "" {
		f.back = f.on
	}
	m.floatSeq++
	f.on, f.tab = "", ""
	f.ask, f.askAt, f.coming = "float-"+strconv.Itoa(m.floatSeq), m.now(), title
	f.shells = shellTabs(m, f.scope, f.project)
	msg.Type, msg.ID = protocol.TypeNew, f.ask
	m.syncShow()
	m.send(msg)
}

// shellAnswered is the server saying that the shell or pin asked for with
// message ask is tab id. One not in the list has ended already. An answer for
// one A has since left shows nothing: it's in the column. So is one with
// another asked for since, which gets what was typed for it.
func (m *Model) shellAnswered(ask, id string) {
	for _, f := range m.scopesUp() {
		if a, ok := f.askedBefore(ask); ok {
			if _, there := f.shellTab(m, id); !there {
				m.notice = newTabEnded
				m.lose(heldChars(a.held))
				return
			}
			for _, msg := range a.held {
				msg.Tab = id
				m.send(msg)
			}
			return
		}
		if ask == "" || f.ask != ask {
			continue
		}
		if _, ok := f.shellTab(m, id); !ok {
			f.goBack(m, newTabEnded)
			return
		}
		m.openedFrom(id, cameFrom{tab: f.back})
		before := f.before
		f.pick(m, id)
		f.before = before
		if m.lastTyped.in == Float(f) {
			m.lastTyped.at = m.now() // A has been waiting for it, and types on now
		}
		m.toastSeen(id)
		m.syncShow()
		m.sendHeld()
	}
}

// loseBefore gives up on the shells asked for before the last, and what was typed
// for them.
func (f *scopeFloat) loseBefore(m *Model) {
	for _, a := range f.before {
		m.lose(heldChars(a.held))
	}
	f.before = nil
}

// askedBefore takes the ask with message id out of those before the last, and
// gives it.
func (f *scopeFloat) askedBefore(id string) (a shellAsk, ok bool) {
	i := slices.IndexFunc(f.before, func(a shellAsk) bool { return a.id == id })
	if i < 0 {
		return shellAsk{}, false
	}
	a = f.before[i]
	f.before = slices.Delete(f.before, i, i+1)
	return a, true
}

// shellRefused is the server not making the shell or pin asked for with
// message id, why being in the bottom bar.
func (m *Model) shellRefused(id string) {
	for _, f := range m.scopesUp() {
		if a, ok := f.askedBefore(id); ok {
			m.lose(heldChars(a.held))
		}
		if id != "" && f.ask == id {
			f.goBack(m, m.notice)
		}
	}
}

// goBack gives up on the shell or pin f waits for, why being the notice: f
// goes back to the tab A asked from, or closes when it opened for this one.
// What A types goes nowhere until they've paused, as it was for that one.
func (f *scopeFloat) goBack(m *Model, why string) {
	if f.back == "" {
		m.takeDownFloats(func(x Float) bool { return x == Float(f) })
	} else {
		before := f.before
		f.before = nil
		f.show(m, f.back)
		f.before = before
	}
	m.stopTyping(cmp.Or(why, newTabLate))
}

// after is what f shows once its shell or pin id has gone: the next one, else
// the one before, else its first tab. before is its shells and pins with id.
func (f *scopeFloat) after(m *Model, before []protocol.TabInfo, id string) string {
	return cmp.Or(nextTo(before, shellTabs(m, f.scope, f.project), id), f.tabs(m)[0].Name)
}

// followShells follows a new list of tabs: when the shell or pin showing has
// gone the next one shows, or for a new one A never pressed enter in, that
// ended within typingFor, the tab they asked for it from.
func (m *Model) followShells() {
	maps.DeleteFunc(m.spaceClosing, func(id string, at time.Time) bool {
		return tabIndex(m.floats, id) < 0 || m.now().Sub(at) >= spaceClosingFor
	})
	for _, f := range m.scopesUp() {
		before := f.shells
		f.shells = shellTabs(m, f.scope, f.project)
		if f.back != "" && !f.has(m, f.back) {
			f.back = f.after(m, before, f.back)
		}
		if f.on == "" || f.has(m, f.on) {
			continue
		}
		next := f.after(m, before, f.on)
		if from, isNew := m.newFrom[f.on]; isNew && m.now().Sub(from.at) < typingFor && f.has(m, from.tab) {
			next = from.tab
		}
		f.show(m, next)
	}
}

// closeShell closes shell or pin t, asking first when something runs in it
// (never for a pin, which only shows text). The next one shows, else the one
// before, else the float's first tab.
func (f *scopeFloat) closeShell(m *Model, t protocol.TabInfo) {
	end := func() tea.Cmd {
		if tabIndex(m.openSpaceTabs(), t.ID) < 0 {
			return nil // it ended while the question was up
		}
		before := shellTabs(m, f.scope, f.project)
		if m.spaceClosing == nil {
			m.spaceClosing = map[string]time.Time{}
		}
		m.spaceClosing[t.ID] = m.now()
		// The window leaves it before it's closed, so the server has no
		// focus to move when it goes.
		for _, f := range m.scopesUp() {
			if f.on == t.ID {
				f.show(m, f.after(m, before, t.ID))
			}
		}
		m.send(protocol.Message{Type: protocol.TypeClose, Tab: t.ID})
		return nil
	}
	if !t.Running || t.Pin != "" {
		end()
		return
	}
	m.askClose(t, end)
}

// openPin opens the float of tab of's project on the tab of its pin id,
// asking for the tab when it isn't there yet.
func (m *Model) openPin(of, id string) {
	owner, _ := m.tabInfo(of)
	tab := protocol.TabInfo{FloatOf: owner.ID, Pin: id}
	scope, project := m.floatOf(tab)
	if i := slices.IndexFunc(m.openSpaceTabs(), func(t protocol.TabInfo) bool { return t.Pin == id && t.FloatOf == owner.ID }); i >= 0 {
		m.showIn(scope, project, m.openSpaceTabs()[i].ID)
		return
	}
	f := m.openScope()
	if f == nil || f.scope != scope || f.project != project {
		if !m.scopeFits() {
			m.notice = tooSmallFor(scope.called())
			return
		}
		f = &scopeFloat{scope: scope, project: project}
		m.OpenFloat(f)
	}
	title := "Pin"
	if i := slices.IndexFunc(owner.Pins, func(p protocol.PinInfo) bool { return p.ID == id }); i >= 0 {
		title = cmp.Or(cleanLine(owner.Pins[i].First), title)
	}
	f.await(m, protocol.Message{Kind: "shell", FloatOf: owner.ID, Pin: id}, title)
}

// shellAfter is a shell or pin the window is on its way to: it has asked for
// its project, and opens the float on it once it's there.
type shellAfter struct {
	id, project string
	ask         string // the id of the message asking for the project
	at          time.Time
	byA         bool    // A goes there, so what they type on the way is for it
	focus       BlockID // the block with the keys as the window set off
	asked       string  // the last tab A had asked for then
}

// goToShell opens the float of shell or pin id on it, for A. From another
// project the window goes to its project first, and what A types on the way
// is for the shell. It reports whether the float is open on it or will be.
func (m *Model) goToShell(id string) bool { return m.toShell(id, true) }

// shellFromServer is the server asking the window to show shell id: an agent,
// or a link, goes to it. It waits while A is typing or on the way somewhere.
func (m *Model) shellFromServer(id string) {
	if tabIndex(m.openSpaceTabs(), id) < 0 {
		return
	}
	msg := protocol.Message{Type: protocol.TypeShell, Tab: id}
	if m.pluginFloatWaits(msg) || m.mode != modeTab {
		m.floatWaits(msg)
		return
	}
	m.toShell(id, false)
}

func (m *Model) toShell(id string, byA bool) bool {
	tabs := m.openSpaceTabs()
	i := tabIndex(tabs, id)
	if i < 0 {
		return false
	}
	scope, project := m.floatOf(tabs[i])
	f := m.openScope()
	if scope == GlobalFloat || project == m.projectHere() || f != nil && f.scope == scope && f.project == project {
		return m.showIn(scope, project, id)
	}
	if !m.scopeFits() {
		m.notice = tooSmallFor(scope.called())
		return false
	}
	m.closeFloats()
	m.shell.view.project = "" // it opens over its own project
	m.askProject(project)
	if byA {
		m.keysToTab(m.pickedID)
	}
	m.shellAfter = &shellAfter{id: id, project: project, ask: m.pickedID, at: m.now(), byA: byA, focus: m.shell.focus, asked: m.lastAsked()}
	return true
}

// lastAsked is the id of the last message asking for a tab A still waits on,
// "" for none.
func (m *Model) lastAsked() string {
	if n := len(m.asked); n > 0 {
		return m.asked[n-1].id
	}
	return ""
}

// followShellAfter opens the float on the shell the window is on its way to,
// once the server has said which tab of its project the window is on. It's
// given up on when the shell ends, when the window isn't there in time, and
// when A goes elsewhere meanwhile. An agent's waits for A to stop typing here
// as well, however long that is.
func (m *Model) followShellAfter() {
	a := m.shellAfter
	if a == nil {
		return
	}
	elsewhere := m.pickedID != a.ask || m.lastAsked() != a.asked || m.shell.float != nil ||
		m.shell.focus != a.focus && m.shell.focus != BlockTerminal ||
		a.byA && m.tabLeft || m.toldTab != "" && m.projectOf(m.toldTab) != a.project
	switch {
	case tabIndex(m.openSpaceTabs(), a.id) < 0:
		m.shellAfter, m.notice = nil, "That shell has ended"
	case elsewhere:
		m.shellAfter = nil
	case !m.thereFor(a):
		if m.now().Sub(a.at) >= awaitFor {
			m.shellAfter, m.notice = nil, shellLate
		}
	case m.mode != modeTab || m.typing():
	case !a.byA && m.midSentence():
	default:
		m.shellAfter = nil
		if m.showIn(ProjectFloat, a.project, a.id) && a.byA {
			m.askCame(a.ask, a.id)
		}
	}
}

// thereFor reports whether the window is in the project of the shell it's on
// its way to.
func (m *Model) thereFor(a *shellAfter) bool {
	return m.project == a.project && m.projectHere() == a.project && !m.awaiting && !m.onTheWay()
}

// showIn opens scope's float of project on shell or pin id, and reports
// whether it's there. One still up from another project gives way.
func (m *Model) showIn(scope FloatScope, project, id string) bool {
	if f := m.openScope(); f != nil && f.scope == scope && f.project != project {
		m.CloseFloat()
	}
	m.leaveCopy()
	m.openScopeOf(scope, project, id)
	f := m.openScope()
	return f != nil && f.on == id
}
