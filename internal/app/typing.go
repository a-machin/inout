package app

// This file is A typing in the middle of something: when they last typed in
// what has the keys, a float or the terminal. What nobody asked for waits
// for that to be done (floatwait.go). And when what they type in goes away
// by itself, the rest of what they type would go to whatever is there next:
// it's held until they've paused (typingheld.go), and the bottom bar says
// how much is and what happened.

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// typingFor is how long after a key or a paste A still counts as typing
// where it went.
const typingFor = 5 * time.Second

// lastTyped is A's last key or paste when it was typing: not one of InOut's
// own keys, nor a click, after which there's none.
type lastTyped struct {
	in  Float  // the float it was typed in, nil for none
	key string // the key's name, "" for a paste
	at  time.Time
	tab bool // it was kept for a tab that's still to come (keepForTab)
	box any  // InOut's own text box it was typed in (textBox), nil for none
}

// typingPause is how long A has to leave the keys alone, once what they
// typed in has gone by itself, before they work again.
const typingPause = time.Second

// typeAgain is what the bottom bar says to do while typing is stopped.
const typeAgain = "Pause to type again"

// cameFrom is where A asked for a new tab from: the session open then, with
// empty when its project had none open, the block with the keys, and when
// the new tab came. A float's shell has the tab that showed before it.
type cameFrom struct {
	tab   string
	empty bool
	block BlockID
	at    time.Time
}

// stopTyping has what A types held until they've paused for typingPause.
// why is what happened, for the bottom bar, which also says what to do.
func (m *Model) stopTyping(why string) {
	m.typedAway()
	m.lose(m.stopped.chars) // held for something before this
	if !strings.HasSuffix(why, typeAgain) {
		why = strings.TrimSuffix(why, ".") + ". " + typeAgain
	}
	m.stoppedAt, m.notice, m.stopped = m.now(), why, stoppedKeys{}
}

// opensAnew reports whether the key called name is one of InOut's own that
// opens something for A to type in, or past screens: not typing, so it works while typing is
// stopped, and ends that.
func (m *Model) opensAnew(name string) bool {
	if name == m.keymap.Prefix() {
		return true
	}
	a, ok := m.keymap.Direct(name)
	if !ok {
		return false
	}
	switch a {
	case keys.NewTab, keys.NewClaudeTab, keys.NewAgentTab, keys.ReopenTab, keys.Float, keys.GlobalFloat, keys.Harness, keys.TopHarness, keys.Notes, keys.Palette, keys.Rewind:
		return true
	}
	return m.keymap.IsPlugin(a)
}

// typingStopped reports whether msg, a key or paste that has just come, is
// held (typingheld.go). Each one is also one more A has typed without a pause.
func (m *Model) typingStopped(msg tea.Msg) bool {
	if m.stoppedAt.IsZero() {
		return false
	}
	if now := m.now(); now.Sub(m.stoppedAt) < typingPause {
		m.stoppedAt = now
		if m.past == pastNo {
			m.stopped.add(msg)
		}
		if m.notice != "" && !strings.HasSuffix(m.notice, typeAgain) {
			m.notice = strings.TrimSuffix(m.notice, ".") + ". " + typeAgain // it had nobody typing to tell
		}
		return true
	}
	if !m.sendStopped() {
		m.stoppedAt = time.Time{} // key drops what's held, and says so
		if _, key := msg.(tea.KeyPressMsg); !key || m.link != linkUp {
			m.dropStopped()
		}
	}
	return false
}

// endsProgram reports whether the key called name is how A ends a program:
// what goes away after it didn't go by itself. The server has the same rule
// (endsProgram in internal/server).
func endsProgram(name string) bool { return name == "enter" || name == "ctrl+d" }

// endedIt reports whether the key called name, A's last in a program, means
// that they ended it, so typing doesn't stop as it goes: what endsProgram
// says, and the keys Claude and a plugin's float close on. Where A goes back
// to is still for endsProgram alone.
func endedIt(name string) bool { return endsProgram(name) || name == "esc" || name == "ctrl+c" }

// sentTo notes what A has sent that bears on how a tab or its side view
// ends: a key that may end its program, or the ask to close either. From then
// on the tab isn't a new one to come back from, but one like any other.
func (m *Model) sentTo(msg protocol.Message) {
	if msg.Type == protocol.TypeKey || msg.Type == protocol.TypePaste {
		delete(m.shell.flags, msg.Tab) // A has seen what it said
	}
	switch {
	case msg.Type == protocol.TypeClose:
		if m.closing == nil {
			m.closing = map[string]bool{}
		}
		m.closing[msg.Tab] = true
		delete(m.newFrom, msg.Tab)
	case msg.Type == protocol.TypeSideClose:
		if st := m.sides[msg.Tab]; st != nil && st.shown != nil && st.shown.Title == msg.Title {
			st.close(m.sideInfo(msg.Tab))
		}
	case msg.Type == protocol.TypeKey && msg.Key != nil && endsProgram(msg.Key.UV().String()):
		delete(m.newFrom, msg.Tab)
	}
}

// openedFrom notes that new tab id, which A asked for, was asked for at
// from.
func (m *Model) openedFrom(id string, from cameFrom) {
	if m.newFrom == nil {
		m.newFrom = map[string]cameFrom{}
	}
	from.at = m.now()
	m.newFrom[id] = from
}

// textBox is one of InOut's own text boxes, with the keys.
type textBox struct {
	box     any    // which one, by its pointer, nil for none
	name    string // what it's for, to start a notice with
	tab     string // the tab it's about, which it goes with, "" for none
	project string // or the project
}

// textBoxNow is the text box of InOut's that has the keys. Each place A can
// type in InOut itself is here.
func (m *Model) textBoxNow() textBox {
	switch m.mode {
	case modeRename:
		if m.carrying != nil {
			return textBox{box: m.input, name: "The time", project: m.carrying.project}
		}
		if m.budgeting != "" {
			return textBox{box: m.input, name: "The budget", project: m.budgeting}
		}
		return textBox{box: m.input, name: "The tab's new name", tab: m.renaming}
	case modePluginInput:
		if p := m.plugInput; p.tab == m.focused { // else it's about to go back to waiting
			return textBox{box: p.input, name: `"` + p.title + `"`, tab: p.tab}
		}
	case modeCopy:
		if m.copy != nil && m.copy.search != nil {
			return textBox{box: m.copy.search, name: "Copy mode", tab: m.termID()}
		}
	}
	if m.mode != modeTab {
		return textBox{}
	}
	if p := m.settingsPage; m.placeShowing() {
		if in := m.themesField(); in != nil {
			return textBox{box: in, name: "The theme"}
		} else if p.box != nil {
			return textBox{box: p.box, name: "The setting"}
		} else if p.input != nil {
			return textBox{box: p.input, name: "The setting"}
		}
	}
	switch f := m.shell.float.(type) {
	case nil:
	case paletteFloat:
		return textBox{box: m.palette.input, name: "The palette"}
	case helpFloat:
		if m.help.search != nil {
			return textBox{box: m.help.search, name: "Help"}
		}
		return textBox{}
	case *movePicker:
		return textBox{box: f.filter, name: "The move picker", tab: f.tab}
	default:
		return textBox{}
	}
	switch b := m.searching(); {
	case b != nil:
		return textBox{box: b.q, name: "Search"}
	case m.shell.focus == BlockProjects && m.shell.projects.naming(m):
		e := m.shell.projects.edit
		return textBox{box: e.box, name: "The project's name", project: e.project}
	case m.shell.focus == BlockList && m.shell.list.renaming(m):
		return textBox{box: m.shell.list.edit, name: "The session's new name", tab: m.shell.list.editing}
	}
	return textBox{}
}

// boxTyped follows key, "" for a paste: when one of InOut's own text boxes
// has the keys after it, that's what A is typing in.
func (m *Model) boxTyped(key string) {
	if m.link != linkUp || !m.stoppedAt.IsZero() {
		return
	}
	if b := m.textBoxNow().box; b != nil {
		m.nowTyping(key)
		m.lastTyped.box = b
	}
}

// keysAt is what has the keys at some moment, with what A last typed.
type keysAt struct {
	in      Float
	up      []Float // every float, in included
	plugin  string  // whose float in is, "" for no plugin's
	program bool    // a tab has them, in a float or the terminal, or a page in a float
	tab     string  // which, or the one under InOut's own; "" for none, or one still being made
	on      string  // the tab a project's or the global float is on, as scopeFloat has it
	missing bool    // in is a project's float that says there's no harness
	box     textBox
	typed   lastTyped
	notice  string
	name    string // the name of the session in tab, or that box is about
	focused string
	project string
	side    *sideState // the side view that had them, nil for none
	closing bool       // A has asked to have the session that's open closed
	copying bool       // copy mode has them, or the letters (grab.go), whose keys end no program
	past    bool       // and it's showing a past screen (rewind.go)
	strip   string     // the strip's tab, when it has them in place of tab
	asks    bool       // A's last key was one that asks for what comes next (enterAsks)
}

func (m *Model) keysNow() keysAt {
	was := keysAt{in: m.shell.float, up: m.floatsUp(), plugin: m.pluginUp(), tab: m.termID(), box: m.textBoxNow(),
		typed: m.lastTyped, notice: m.notice, focused: m.focused, project: m.project}
	scope := m.openScope()
	was.program = m.openTabFloat() != nil || scope != nil ||
		was.in == nil && m.shell.focus == BlockTerminal && m.searching() == nil && (m.mode == modeTab || m.mode == modePrefix || m.mode == modeCopy || m.mode == modeGrab || m.mode == modeCopyMenu)
	was.copying = m.mode == modeCopy || m.mode == modeGrab
	was.past = m.copy != nil && m.copy.past != nil
	was.asks = m.enterAsks()
	if m.dockKeys() {
		was.strip = m.dock.tab
	}
	about := cmp.Or(was.box.tab, was.tab)
	if t, ok := m.tabInfo(about); ok {
		was.name = sessionName(m.projects, t)
	}
	if scope != nil {
		was.on = scope.on
	}
	if scope != nil && scope.tab != "" {
		was.name = scope.tabTitle(m)
	}
	was.missing = scope != nil && scope.missing(m) != ""
	if m.keysNowhere() || scope != nil && scope.page(m) != nil {
		was.tab = ""
	}
	if m.shell.focus == BlockSide && m.shell.float == nil {
		was.side, was.closing = m.sides[m.focused], m.closing[m.focused]
	}
	return was
}

// floatsUp is the open float and every one under it.
func (m *Model) floatsUp() []Float {
	if m.shell.float == nil {
		return nil
	}
	return append([]Float{m.shell.float}, m.shell.under...)
}

// keysGone follows a message from the server, was being where the keys were
// before it: A's typing stops when that has gone by itself, or the server has
// taken the window off it, and the keys would now go somewhere else. It
// doesn't when A ended it, nor when what they type in is still there.
func (m *Model) keysGone(was keysAt) {
	if !m.stoppedAt.IsZero() {
		return
	}
	gone := was.tab != "" && !m.listed(was.tab)
	from, isNew := m.newFrom[was.tab]
	isNew = isNew && gone && m.now().Sub(from.at) < typingFor
	closed := m.closing[was.tab]
	if gone {
		maps.DeleteFunc(m.closing, func(id string, _ bool) bool { return !m.listed(id) })
	}
	up := was.in != nil && slices.Contains(m.floatsUp(), was.in)
	// However long ago A last typed, nobody can have read what has the keys now
	// in the first moment, so a key then isn't for it.
	typing := !was.typed.at.IsZero() && !was.typed.tab && was.typed.in == was.in && was.typed.box == was.box.box || was.copying
	lately := typing && m.now().Sub(was.typed.at) < typingFor
	space, _ := was.in.(*spaceFloat)
	scope, _ := was.in.(*scopeFloat)
	// Q is how A closes a plugin's float, and a letter anywhere else.
	ended := lately && !was.copying && was.box.box == nil && (endedIt(was.typed.key) || space != nil && was.typed.key == "q")
	stop := func(why string) {
		m.stopTyping(why)
		if was.box.box == nil && was.strip == "" {
			m.stopped.tab = was.tab
		}
		if typing && !lately {
			m.notice = stoppedWhy(m.notice) // A isn't typing, unless a key comes
		}
	}
	say := func(why string) {
		if m.notice != "" && m.notice != was.notice {
			why = m.notice // what took it away has said already
		}
		if ended {
			m.notice = why
			return
		}
		stop(why)
	}

	if was.strip != "" && m.focused == was.focused && !gone && (m.dock.tab != was.strip || m.dockRows() == 0 || !m.dockHas()) {
		// The strip has gone from under them. A key that answers what it shows
		// may well be why.
		if k := was.typed.key; typing && !(lately && (endedIt(k) || len(k) == 1 && k >= "0" && k <= "9")) {
			stop("The strip closed")
		}
		return
	}
	if was.copying && m.mode == modeTab && !gone && m.focused == was.focused && m.shell.float == was.in {
		why := "Copying stopped: the session has redrawn"
		if was.past {
			why = "Rewinding stopped: the session has redrawn"
			if m.notice != "" && m.notice != was.notice {
				why = m.notice
			}
		}
		stop(why) // its keys would be the program's
		return
	}
	if b := was.box.box; b != nil && b == m.textBoxNow().box || b == nil && !was.program {
		if isNew && !closed {
			m.notice = newTabEnded // the keys weren't going to it
		}
		return
	}
	if was.box.box != nil && !isNew {
		if typing {
			say(m.boxGone(was, up))
		}
		return
	}
	if scope != nil && up && scope.onNotes() && was.on == scope.on {
		return // they open again, and have what's typed meanwhile (keepNote)
	}
	if scope != nil && up && typing && scope.on != was.on && was.tab != "" && !gone {
		stop(was.name + " isn't in this float any more") // a pin, with its session
		return
	}
	if scope != nil && up && scope.on == was.on && scope.startsFresh() && scope.ask != "" {
		return // the main harness is back and asked for: what's typed is held for it
	}
	if scope != nil && up && typing && scope.on == was.on && scope.tab != was.tab && (was.missing || was.tab != "" && (!gone || scope.tab != "")) {
		// Its harness is another session now, or none. The old one may well go
		// on, so whatever A pressed last didn't end it.
		why := scope.missing(m)
		if why == "" {
			t, _ := scope.named(m, scope.on)
			why = t.Title + " is another session now"
		}
		stop(why)
		return
	}
	if was.tab == "" && scope != nil && scope.ask == "" {
		if typing && !up {
			say(m.called(was.in) + " closed") // a page, or a project with no harness
		}
		return
	}
	if was.tab == "" {
		if f, is := was.in.(TabFloat); is && !up && m.shell.float == nil && f.Tab() == "" && m.shellAfter == nil {
			say(m.called(was.in) + " didn't open")
		}
		return
	}
	if gone {
		if closed {
			return // A closed it
		}
		switch {
		case isNew:
			say(newTabEnded)
			if was.in == nil && m.shell.float == nil && m.shell.focus == BlockTerminal && !m.typing() {
				m.Focus(from.block)
			}
		case !typing || ended:
		case scope != nil && up:
			say(was.name + " ended") // its float is about more than that tab
		case was.in != nil:
			say(m.called(was.in) + " closed: its program ended")
		default:
			say(was.name + " ended")
		}
		return
	}
	if !typing || m.lastTyped.at.IsZero() && !was.copying {
		return // the last is A's own key taking them elsewhere (typedAway)
	}
	switch {
	case lately && was.asks: // A asked for it
	case m.focused != was.focused && (was.in == nil && m.shell.float == nil || was.in != nil && !up):
		// A goto: whatever A pressed last, it didn't ask for this.
		if why := m.wentOn(); was.in == nil {
			stop(why)
		} else {
			stop(m.called(was.in) + " closed. " + why)
		}
		if ended {
			m.notice = stoppedWhy(m.notice) // A had sent it
		}
	case ended:
	case was.in != nil && !up:
		if now := m.shell.float; was.plugin != "" && was.plugin == m.pluginUp() && !slices.Contains(was.up, now) {
			return // the plugin opened another of its own over it, for a key in it
		}
		say(m.called(was.in) + " closed")
	}
}

// wentOn is the notice that the server has taken the window to another tab.
func (m *Model) wentOn() string {
	t, _ := m.tabInfo(m.focused)
	return "The window went to " + sessionName(m.projects, t)
}

// boxGone is why the text box in was has gone, up being whether the float
// that was open still is.
func (m *Model) boxGone(was keysAt, up bool) string {
	b := was.box
	_, tabFloat := was.in.(TabFloat)
	p := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == b.project })
	switch {
	case b.tab != "" && !m.listed(b.tab) && tabFloat:
		return m.called(was.in) + " closed: its program ended"
	case b.tab != "" && !m.listed(b.tab):
		return was.name + " ended"
	case b.project != "" && p >= 0 && m.projects[p].Archived:
		return cleanLine(m.projects[p].Name) + " was archived"
	case tabFloat && !up:
		return m.called(was.in) + " closed"
	case m.project != was.project && m.project != "":
		return "The window went to " + m.projectName(m.project)
	case m.project != was.project:
		return "The window went to the top level"
	case m.focused != was.focused:
		return m.wentOn()
	}
	return b.name + " closed"
}

// listed reports whether tab id is among those the server lists, of any
// kind.
func (m *Model) listed(id string) bool {
	return m.isTab(id) || tabIndex(m.floats, id) >= 0 || tabIndex(m.panelTabs, id) >= 0
}

// called is float f at the start of a notice.
func (m *Model) called(f Float) string {
	name := f.Name()
	switch f := f.(type) {
	case *scopeFloat:
		name = f.scope.called()
	case *spaceFloat:
		name = f.called()
	}
	r, n := utf8.DecodeRuneInString(name)
	return string(unicode.ToUpper(r)) + name[n:]
}

// nowTyping notes that A has typed key, "" for a paste, in what has the keys.
func (m *Model) nowTyping(key string) {
	m.lastTyped = lastTyped{in: m.shell.float, key: key, at: m.now()}
	m.wentInto = ""
}

// typedAway ends A typing: they've done something else.
func (m *Model) typedAway() { m.lastTyped = lastTyped{} }

// midTyping reports whether A has typed in the open float, or in the
// terminal with none, within typingFor.
func (m *Model) midTyping() bool {
	l := m.lastTyped
	return !l.at.IsZero() && l.in == m.shell.float && m.now().Sub(l.at) < typingFor
}

// midSentence reports whether a plugin's float would take the rest of what A
// is typing, in the open float or in the session with none. Enter as the last
// key in a session is that for typingPause alone: what comes next may be what it
// started, but A may be typing on. In a forum, a board or a plugin's tab it's a
// command, so it isn't at all.
func (m *Model) midSentence() bool {
	return m.midTyping() && !m.enterAsks() && m.now().Sub(m.lastTyped.at) < m.sentenceFor()
}

// enterAsks reports whether A's last key was enter in a forum, a board or a
// plugin's tab, which asks for what comes next.
func (m *Model) enterAsks() bool {
	if m.lastTyped.key != "enter" {
		return false
	}
	if f := m.openScope(); m.shell.float != nil {
		return f != nil && f.noClaude(m) && !f.onNotes()
	}
	t, _ := m.tabInfo(m.focused)
	return t.Kind == protocol.TypeForum || t.Kind == protocol.TypeBoard
}

// sentenceFor is how long after A's last key it's still a sentence.
func (m *Model) sentenceFor() time.Duration {
	if m.shell.float == nil && m.lastTyped.key == "enter" {
		return typingPause
	}
	return typingFor
}

// clickEndsTyping is a press at msg: one inside the open float goes with
// typing in it, and any other is A doing something else.
func (m *Model) clickEndsTyping(msg tea.MouseClickMsg) {
	m.dropStopped() // A has seen what's there
	if f := m.shell.float; f == nil || !within(m.slotRect(f), msg.X, msg.Y) {
		m.typedAway()
	}
}

// typingOverMsg is typingFor having passed since a plugin's float began to
// wait for A to stop typing.
type typingOverMsg struct{}

// typingTick wakes the window when A may have stopped typing in what a plugin's
// float, an agent's goto to a shell or a pop-up waits for,
// nil with none waiting or with that on its way already.
func (m *Model) typingTick() tea.Cmd {
	floats := (len(m.pluginFloats) > 0 || m.shellAfter != nil) && m.midSentence()
	popUps := (m.midNote() || m.midSentence()) && (len(m.asks)+len(m.offers)+len(m.pluginPops)+len(m.plugInputs) > 0 || m.nextStuckBox() != nil)
	wait := typingFor
	if !m.midNote() {
		wait = m.sentenceFor()
	}
	due := m.lastTyped.at.Add(wait)
	if m.typingTicking && !due.Before(m.typingDue) || !floats && !popUps {
		return nil
	}
	m.typingTicking, m.typingDue = true, due
	return tea.Tick(due.Sub(m.now())+time.Millisecond, func(time.Time) tea.Msg { return typingOverMsg{} })
}

// pluginFloatWaits reports whether the space or panel msg, which a plugin opens
// by itself, or the shell an agent goes to, is to wait: A is arranging a split,
// picking a letter, typing in InOut, in the float that's open or in the session
// with none, or on the way somewhere, or to a tab of a float that's still to
// come. From a plugin's own float or strip its keys are commands, so what it
// opens for them was asked for and doesn't wait for the typing.
func (m *Model) pluginFloatWaits(msg protocol.Message) bool {
	if m.mode == modeCard || m.mode == modeArrange || m.mode == modeGrab || m.mode == modeCopyMenu || m.typing() || m.awaiting || m.onTheWay() || m.scopeComing() || msg.Type == protocol.TypeShell && m.midLine() {
		return true
	}
	if p, ok := m.dockPanel(); ok && m.dockKeys() && p.Plugin == m.pluginOpening(msg) {
		return false
	}
	return m.midSentence() && (m.pluginUp() == "" || m.pluginUp() != m.pluginAsking(msg))
}

// pluginOpening is the plugin whose space or panel msg opens: what pluginAsking
// says, but for a space over a session, where msg names the session and the
// space.
func (m *Model) pluginOpening(msg protocol.Message) string {
	if msg.Type != protocol.TypeOpenSpace {
		return m.pluginAsking(msg)
	}
	i := slices.IndexFunc(m.plugins.Spaces, func(sp protocol.PluginSpace) bool { return sp.ID == msg.Space })
	if i < 0 {
		return ""
	}
	return m.plugins.Spaces[i].Plugin
}

// pluginUp is the plugin whose float is open, or whose tab the global or the
// project float is on, "" for none.
func (m *Model) pluginUp() string {
	if f := m.openScope(); f != nil {
		return m.spacePlugin(f.Tab())
	}
	f := m.openSpaceFloat()
	if f == nil {
		return ""
	}
	if f.kind == spacePanel {
		p, _ := m.panelInfo(f.panel)
		return p.Plugin
	}
	return m.spacePlugin(f.tab)
}

// pluginAsking is the plugin that asks for its space or panel with msg.
func (m *Model) pluginAsking(msg protocol.Message) string {
	if msg.Type == protocol.TypePanel {
		p, _ := m.panelInfo(msg.Name)
		return p.Plugin
	}
	return m.spacePlugin(msg.Tab)
}

// spacePlugin is the plugin that space tab id is of, "" for any other.
func (m *Model) spacePlugin(id string) string {
	i := tabIndex(m.floats, id)
	if i < 0 {
		return ""
	}
	plugin, _, _ := strings.Cut(m.floats[i].Space, "/")
	return plugin
}
