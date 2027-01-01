package app

// This file is a plugin's space as a float: a popover, at the size it asks
// for near the top of the terminal, or a plain space in the frame the
// project's and the global float have (FloatFrame). Every key but the window's own goes to its program, esc
// included. Closing it only hides it: its program keeps running, and the
// next open shows it as it was left.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// spaceKind is which of a plugin's surfaces a spaceFloat shows.
type spaceKind int

const (
	spacePopover spaceKind = iota
	spacePlain
	spacePanel
)

// spaceStarting is the line the float shows until the server has made its
// tab.
const spaceStarting = "Starting…"

// spaceNowhere is the notice for opening a space with no tab to own it.
const spaceNowhere = "Nothing is open yet, so there's nowhere to open this."

// spaceEscAfter is how long a space's program has to hide itself after an
// esc before the window hides it.
const spaceEscAfter = 250 * time.Millisecond

// The least a space's box can be: 20 by 3 cells of terminal in its border.
const spaceMinW, spaceMinH = 22, 5

// spaceFloat is a plugin's space over the screen.
type spaceFloat struct {
	tab      string // its tab, "" until the server has made it
	space    string // the space's id ("decisions.overlay"), a panel's "<plugin>/<panel>"
	panel    string // a panel's id, "" for a space
	owner    string // the tab it belongs to
	ask      string // the id of the new message that asked for it, "" when it was there
	kind     spaceKind
	was      bool   // a panel that had its tab before the window connected again, and waits for the new one
	before   string // the tab it had then
	title    string
	closeKey string    // its command's key as the bottom bar writes keys, "" for none
	size     Rect      // W and H are the terminal a popover asks for
	escAt    time.Time // when esc last went to its program, zero once that's dealt with
}

// spaceEscMsg is spaceEscAfter having passed since the esc at at went to
// float f's program.
type spaceEscMsg struct {
	f  *spaceFloat
	at time.Time
}

// newSpaceFloat is the float for space tab t, whose ID is "" while the
// server is still making it.
func newSpaceFloat(m *Model, t protocol.TabInfo, kind spaceKind) *spaceFloat {
	f := &spaceFloat{tab: t.ID, space: spaceID(t), owner: t.FloatOf, kind: kind}
	f.title = m.spaceTitle(f.space)
	if f.title == "" {
		f.title = cleanLine(t.Name)
	}
	_, f.closeKey = m.spaceCommand(f.space)
	if w, h, pop := m.popoverSpace(f.space); pop {
		f.size = Rect{W: w, H: h}
	}
	return f
}

// spaceCommand is the command that opens space and its key as the bottom
// bar writes keys.
func (m *Model) spaceCommand(space string) (id, key string) {
	i := slices.IndexFunc(m.plugins.Commands, func(c protocol.PluginCommand) bool { return c.Space == space })
	if i < 0 {
		return "", ""
	}
	id = m.plugins.Commands[i].ID
	return id, shortPrefixKey(m.keymap.KeyFor(keys.Action(id)))
}

// newPanelFloat is the float for plugin panel p, whose tab is "" while the
// server is still making it.
func newPanelFloat(m *Model, p protocol.PluginPanel, tab string) *spaceFloat {
	f := &spaceFloat{tab: tab, space: p.Plugin + "/" + p.ID, panel: p.ID, kind: spacePanel, title: panelTitle(p)}
	_, f.closeKey = m.panelCommand(p.ID)
	return f
}

// called is what a notice calls it: its title.
func (f *spaceFloat) called() string { return f.title }

func (f *spaceFloat) Name() string { return "space:" + f.space }
func (f *spaceFloat) Tab() string  { return f.tab }
func (f *spaceFloat) Dims() bool   { return true }

// Closed tells the server a panel is shut here, whichever way it closed.
// A space's tab just stops being listed by the show that follows, which
// hides it.
func (f *spaceFloat) Closed(m *Model) {
	if _, ok := m.panelInfo(f.panel); f.kind == spacePanel && ok {
		m.sendPanel(f.panel, false, false) // none for a panel no plugin has: the server has no such panel
	}
}

// popoverFloatRect is where a popover's box w by h (its border included)
// goes in the terminal area term: some of term shows round it, centred across,
// one row down from the top.
func popoverFloatRect(term Rect, w, h int) Rect {
	large := inset(term)
	w, h = min(w, large.W), min(h, large.H)
	return Rect{X: term.X + (term.W-w)/2, Y: term.Y + 1, W: w, H: h}
}

// full is the float's box with every row of its terminal.
func (f *spaceFloat) full(window, term Rect) Rect {
	if f.kind == spacePopover {
		return popoverFloatRect(term, f.size.W+2, f.size.H+2)
	}
	return FloatFrame(window)
}

// Rect is the box: a popover's is only as tall as its program has drawn,
// or all its rows while scrolled back or in copy mode.
func (f *spaceFloat) Rect(m *Model, window, term Rect) Rect {
	r := f.full(window, term)
	if f.kind == spacePopover && !m.offLive() {
		var lines []string
		if s := m.screens[f.tab]; s != nil {
			lines = s.lines
		}
		r.H = min(drawnRows(lines, f.size.H)+2, r.H)
	}
	return r
}

// Inner is the terminal inside the border at its full size, however few of
// its rows a popover's box shows.
func (f *spaceFloat) Inner(m *Model) Rect {
	r := f.full(m.floatAreas())
	return Rect{X: r.X + 1, Y: r.Y + 1, W: max(r.W-2, 1), H: max(r.H-2, 1)}
}

// fits reports whether there's room for it.
func (f *spaceFloat) fits(m *Model) bool {
	r := f.full(m.floatAreas())
	return r.W >= spaceMinW && r.H >= spaceMinH
}

func (f *spaceFloat) View(m *Model, w, h int) string {
	inner, rows := max(w-2, 1), max(h-2, 1)
	body := m.startingBody(spaceStarting, inner, rows)
	if f.tab != "" {
		body = m.termBody(inner, rows)
	}
	text := strings.Join(body, "\n")
	if f.kind == spacePopover {
		// A popover draws its own title, so its frame is only a border, in
		// the colour of the repo of the tab under it.
		border := m.theme.Muted
		if tab, i := m.focusedTab(); i >= 0 {
			border = m.repoColour(tab)
		}
		return lipgloss.NewStyle().Border(m.theme.Edge).BorderForeground(border).Render(text)
	}
	foot, _ := m.programDecides(f.tab, w)
	return m.withFoot(m.frameBox(f.title, "", w, h, text, true), foot, w, true)
}

// Key sends every key to the space's program but the window's own: the
// prefix and the direct keys that work here. The keys that move focus
// between blocks are the program's, as there are no blocks to move to. Esc
// is the program's too, and the window hides the space if it's still up
// spaceEscAfter later.
func (f *spaceFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	name := k.String()
	if m.windowKey(name) {
		switch a, _ := m.keymap.Direct(name); a {
		case keys.FocusLeft, keys.FocusDown, keys.FocusUp, keys.FocusRight:
		default:
			return false, nil
		}
	}
	m.sendKey(k)
	if name != "esc" {
		return true, nil
	}
	f.escAt = m.now()
	msg := spaceEscMsg{f: f, at: f.escAt}
	return true, tea.Tick(spaceEscAfter, func(time.Time) tea.Msg { return msg })
}

// spaceEsc hides the float an esc went to when its program hasn't: when
// it's still the open one, and hasn't been opened again since.
func (m *Model) spaceEsc(msg spaceEscMsg) tea.Cmd {
	if m.openSpaceFloat() != msg.f || msg.f.escAt.IsZero() || !msg.f.escAt.Equal(msg.at) {
		return nil
	}
	return m.CloseFloat()
}

// HoverAt is the button of the line in its border.
func (f *spaceFloat) HoverAt(m *Model, x, y int) hoverSpot {
	r := m.slotRect(f)
	return m.programHover(f.tab, x, y, r.W, r.H)
}

func (f *spaceFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if cmd, ok := m.pressProgramDecides(f.tab, m.slotRect(f), e); ok {
		return cmd
	}
	m.tabFloatMouse(e)
	return nil
}

func (f *spaceFloat) Cursor(m *Model) (x, y int, ok bool) { return m.tabFloatCursor(f) }

// Hints are its own key, which closes it, then the window's.
func (f *spaceFloat) Hints(m *Model) []Hint {
	hints := m.terminalHints()
	if f.closeKey == "" {
		return hints // the bar adds esc (spaceHints)
	}
	id, _ := m.spaceCommand(f.space)
	if f.kind == spacePanel {
		id, _ = m.panelCommand(f.panel)
	}
	return append([]Hint{{Key: f.closeKey, Label: "close", Action: keys.Action(id)}}, hints...)
}

// openSpaceFloat is the open float when it's a plugin's space, else nil.
func (m *Model) openSpaceFloat() *spaceFloat {
	f, _ := m.shell.float.(*spaceFloat)
	return f
}

// spaceOwner is the tab a space opened now belongs to: the one the
// terminal shows, else the project's main agent, else the top level's
// harness, else "".
func (m *Model) spaceOwner() string {
	if m.focused != "" && !m.nothingOpen() {
		return m.focused
	}
	if id := m.mainAgentID(); id != "" {
		return id
	}
	return m.topHarnessID()
}

// toggleSpace runs a plugin's command that opens space: it closes when
// it's the open float, and otherwise opens for spaceOwner's tab.
func (m *Model) toggleSpace(space string) {
	if scope, is := m.spaceScope(space); is {
		m.ToggleScope(scope, space)
		return
	}
	if f := m.openSpaceFloat(); f != nil && f.space == space {
		m.CloseFloat()
		return
	}
	owner := m.spaceOwner()
	if owner == "" {
		m.notice = spaceNowhere
		return
	}
	m.openSpaceOf(owner, space)
}

// openSpaceOf opens plugin space space of tab owner, asking the server for
// its tab when there's none.
func (m *Model) openSpaceOf(owner, space string) {
	i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.FloatOf == owner && spaceID(t) == space })
	if i >= 0 {
		m.showSpace(m.floats[i])
		return
	}
	// Up at once, before the server has made its tab. A tab's Space is
	// "<plugin>/<space>", and only the space is read here.
	f := m.showSpace(protocol.TabInfo{FloatOf: owner, Space: "/" + space})
	if f != nil {
		m.askSpace(f)
	}
}

// askSpace asks the server for space float f's tab.
func (m *Model) askSpace(f *spaceFloat) {
	m.floatSeq++
	f.ask = "float-" + strconv.Itoa(m.floatSeq)
	m.send(protocol.Message{Type: protocol.TypeNew, ID: f.ask, FloatOf: f.owner, Space: f.space})
}

// showSpace opens the float for space tab t, over the open float when
// RunCommandOver asked for that. It's nil, with a notice, when the terminal
// area is too small for it.
func (m *Model) showSpace(t protocol.TabInfo) *spaceFloat {
	over := m.spaceOver != nil && m.spaceOver == m.shell.float
	m.spaceOver = nil
	kind := spacePlain
	if _, _, pop := m.popoverSpace(spaceID(t)); pop {
		kind = spacePopover
	}
	f := newSpaceFloat(m, t, kind)
	if !f.fits(m) {
		m.notice = tooSmallFor(f.called())
		return nil
	}
	if over {
		m.OpenFloatOver(f)
	} else {
		m.openPluginFloat(f)
	}
	return f
}

// openPluginFloat opens f, a plugin's space or panel, in place of the open
// float, but over the project's or the global one, which A comes back to when
// f closes.
func (m *Model) openPluginFloat(f *spaceFloat) {
	if n := len(m.shell.under); n > 0 && m.openSpaceFloat() != nil {
		if _, over := m.shell.under[n-1].(*scopeFloat); over {
			m.CloseFloat()
		}
	}
	if m.openScope() != nil {
		m.OpenFloatOver(f)
		return
	}
	m.OpenFloat(f)
}

// RunCommandOver runs plugin's command as its key would, but the space it
// opens goes over the open float, which comes back when the space closes
// (d in Claude's record opens the decisions overlay).
func (m *Model) RunCommandOver(plugin, command string) tea.Cmd {
	c, ok := m.pluginCommand(command)
	if !ok || c.Plugin != plugin {
		return nil
	}
	m.spaceOver = m.shell.float
	if c.Space == "" {
		m.runPlugin(command) // its plugin may open the space itself
		if m.spaceOver == nil {
			return nil
		}
		m.overSeq++
		msg := spaceOverMsg{m.overSeq}
		return tea.Tick(spaceOverFor, func(time.Time) tea.Msg { return msg })
	}
	m.toggleSpace(c.Space)
	m.spaceOver = nil // whether or not it opened
	return nil
}

// spaceOverFor is how long a plugin has to open a space over the float its
// command was run from; one it opens later replaces the float.
const spaceOverFor = 5 * time.Second

// spaceOverMsg is that time being up for RunCommandOver's command seq.
type spaceOverMsg struct{ seq int }

func (m *Model) spaceOverDone(msg spaceOverMsg) {
	if msg.seq == m.overSeq {
		m.spaceOver = nil
	}
}

// spaceFromServer opens space tab id, which its plugin asked for, when it
// belongs to the tab a space opened here would. It waits while A is typing
// or on the way somewhere (pluginFloatWaits).
func (m *Model) spaceFromServer(id string) {
	if f := m.openSpaceFloat(); f != nil && f.kind != spacePanel && f.tab == id {
		f.escAt = time.Time{} // opened again: an esc before this no longer hides it
		return
	}
	owner := m.spaceOwner()
	harness := "" // a file link picked from its links, say
	for _, f := range m.scopesUp() {
		harness = f.tab
	}
	i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool {
		return t.ID == id && (t.FloatOf == owner || t.FloatOf == m.searchFrom() || harness != "" && t.FloatOf == harness)
	})
	if i < 0 {
		return
	}
	msg, had := protocol.Message{Type: protocol.TypeSpace, Tab: id}, m.asking()
	if m.pluginFloatWaits(msg) {
		m.floatWaits(msg)
		return
	}
	m.showSpace(m.floats[i])
	m.floatItself(msg, had)
}

// spaceHideFromServer closes the float on space tab id, which its plugin
// asked for, when it's the open one. One that waits to open never does. A
// plugin's tab in a float closes that float, as A went from it to tab to: now
// when the window is there, else as it moves (movedUnder), so that nothing
// typed lands in the tab it's leaving.
func (m *Model) spaceHideFromServer(id, to string) {
	m.dropWaiting(protocol.TypeSpace, id, "")
	if f := m.openSpaceFloat(); f != nil && f.kind != spacePanel && f.tab == id {
		m.CloseFloat()
	} else if f := m.openScope(); f != nil && id != "" && f.Tab() == id {
		if to != "" && to != m.focused {
			f.leaving = to
			return
		}
		m.typedAway() // the key that took A there isn't part of a sentence
		m.dropFloats()
	}
}

// followSpaces follows a new list of tabs: a space waiting for its tab
// takes it once it's there, and one whose tab has gone, or whose owner went
// before its tab came, closes.
func (m *Model) followSpaces() {
	m.takeDownFloats(func(f Float) bool {
		s, is := f.(*spaceFloat)
		if !is {
			return false
		}
		if s.kind == spacePanel {
			return m.panelGone(s)
		}
		if s.tab != "" {
			return s.owner != "" && !m.isTab(s.owner) || !slices.ContainsFunc(m.floats, func(t protocol.TabInfo) bool { return t.ID == s.tab })
		}
		if i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.FloatOf == s.owner && spaceID(t) == s.space }); i >= 0 {
			s.tab = m.floats[i].ID
			return false
		}
		return !m.isTab(s.owner)
	})
}

// panelGone follows a new list of tabs for panel float s: it takes its tab
// once there is one, and it's gone (true) when its tab has. A panel no
// plugin has any more is closed by the plugins message instead.
func (m *Model) panelGone(s *spaceFloat) bool {
	p, ok := m.panelInfo(s.panel)
	if !ok {
		return false // the plugins message says so, and closes it
	}
	if s.tab == "" {
		s.tab = m.panelTabFor(p)
		return false
	}
	return !slices.ContainsFunc(m.panelTabs, func(t protocol.TabInfo) bool { return t.ID == s.tab })
}

// spaceRefused closes the space asked for with new message id, which the
// server couldn't make (the bottom bar says why).
func (m *Model) spaceRefused(id string) {
	m.takeDownFloats(func(f Float) bool {
		s, is := f.(*spaceFloat)
		return is && s.kind != spacePanel && s.tab == "" && s.ask == id
	})
}

// closeSpaceTab ends the program of the open space f, asking first while it
// runs. One still being made only closes.
func (m *Model) closeSpaceTab(f *spaceFloat) {
	i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.ID == f.tab })
	if i < 0 {
		m.CloseFloat()
		return
	}
	tab := f.tab
	end := func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeClose, Tab: tab})
		if m.shell.float == f {
			return m.CloseFloat()
		}
		return nil
	}
	if !m.floats[i].Running {
		end()
		return
	}
	m.ask("Close "+f.title+"?", "Its program stops.", "close", "keep it", end)
}

// spaceID is the space a plugin's space tab t is of, or "" for any other
// float.
func spaceID(t protocol.TabInfo) string {
	_, id, _ := strings.Cut(t.Space, "/")
	return id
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
