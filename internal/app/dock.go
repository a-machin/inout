package app

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// jumpFor is how long a plugin may take to answer what the person asked for
// by taking the keys to its strip.
const jumpFor = 15 * time.Second

// asksForJump notes that the person did something a plugin may answer by
// giving its strip the keys: ran a command, or used a plugin's own program.
// Anything they type, paste or click afterwards takes that back (Update), so
// no plugin takes the keys mid-sentence.
func (m *Model) asksForJump() { m.jumpAsked = m.now() }

// noJump takes back what asksForJump noted.
func (m *Model) noJump() { m.jumpAsked, m.dock.pending = time.Time{}, "" }

// isPluginProgram is whether tab id runs a plugin's own program.
func (m *Model) isPluginProgram(id string) bool {
	if id == "" {
		return false
	}
	if id == m.dock.tab {
		return true
	}
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.floats, m.panelTabs} {
		if i := tabIndex(list, id); i >= 0 {
			return list[i].Kind == "panel" || strings.Contains(list[i].Space, "/")
		}
	}
	return false
}

// dockState is the plugin strip in a box under the open session's: tab is
// the panel tab it draws, and want the rows it asked for (dock/size). The
// rows and the card are each for one session, of and cardOf, and show only
// while it is the one on screen: the strip is one program, told of a switch
// after it has happened.
type dockState struct {
	panel   string // the panel's id, once the window has asked for it
	tab     string
	want    int
	of      string
	cardOf  string
	keep    bool     // it always has a line for a session Claude runs in
	handed  string   // the session whose strip gave the keys back under a float or a box, not yet held for
	why     string   // what that hold will say
	stopped bool     // its program kept ending, so it isn't started again
	hidden  bool     // its plugin hid it
	coming  bool     // asked for, and its tab not here yet
	pending string   // session whose strip should receive the keys after a jump
	in      bool     // A's keys go to the strip
	card    []string // the details card's lines, drawn over the bottom of the chat
}

// kept is d with no program: the room it has, if it keeps that while its
// program is started again, else nothing.
func (d dockState) kept() dockState {
	if !d.keep {
		return dockState{handed: d.handed, why: d.why}
	}
	return dockState{keep: true, want: d.want, of: d.of, handed: d.handed, why: d.why}
}

// dockMarker is the link the strip's program puts in each frame to say
// which session the frame is for.
var dockMarker = regexp.MustCompile(`\x1b\]8;[^;\x1b\x07]*;inout://strip/([^\x1b\x07]*)(?:\x1b\\|\x07)`)

// dockLines is the strip's screen as it may be drawn: blank while its frame
// is still another session's.
func (m *Model) dockLines() []string {
	if m.dock.stopped {
		l := m.dockName() + " stopped."
		if key := m.dockKey(); key != "" {
			l += " " + key + " starts it again."
		}
		return []string{lipgloss.NewStyle().Foreground(m.theme.Muted).Render(l)}
	}
	s := m.screens[m.dock.tab]
	if s == nil {
		return nil
	}
	lines := slices.Clone(s.lines)
	for i, l := range lines {
		if at := dockMarker.FindStringSubmatch(l); at != nil {
			if at[1] != m.focused {
				return nil
			}
			lines[i] = dockMarker.ReplaceAllString(l, "")
		}
	}
	return lines
}

// stepToStrip is c, a command of the strip's panel: the plugin is told, and
// answers by giving the strip of the session on screen the keys. With no
// session to show it for (the lists have the keys) the plugin's global tab
// opens instead.
func (m *Model) stepToStrip(c protocol.PluginCommand) {
	if m.nothingOpen() || m.focused == "" || m.shell.float == nil && m.shell.focus != BlockTerminal {
		i := slices.IndexFunc(m.plugins.Spaces, func(s protocol.PluginSpace) bool { return s.Plugin == c.Plugin && s.Scope == "global" })
		if i >= 0 {
			m.toggleSpace(m.plugins.Spaces[i].ID)
		}
		return
	}
	if m.shell.float != nil {
		m.CloseFloat()
	}
	m.dock.handed = ""
	if m.dock.hidden {
		m.dock.hidden, m.dock.coming = false, true
		m.sendPanel(c.Panel, true, false)
	}
	m.Focus(BlockTerminal)
	m.dockAgain()
	m.sendCommand(c.ID, m.focused)
}

// dockAgain starts the strip's program again once it was given up on.
func (m *Model) dockAgain() {
	if m.dock.stopped {
		m.dock.stopped, m.dock.coming, m.dockExits = false, true, []time.Time{m.now()}
		m.sendPanel(m.dock.panel, true, false)
	}
}

// stripKeyLeaves steps out of the strip when a, a key pressed in it, is the
// one that goes to it, and reports whether it did. The plugin isn't asked, so
// a hung one can't hold the keys.
func (m *Model) stripKeyLeaves(a keys.Action) bool {
	c, ok := m.stripCommand()
	return ok && string(a) == c.ID && m.dockKeys() && m.dockLeave()
}

// stripCommand is the decisions plugin's command for its strip.
func (m *Model) stripCommand() (protocol.PluginCommand, bool) {
	p, ok := m.dockPanel()
	i := slices.IndexFunc(m.plugins.Commands, func(c protocol.PluginCommand) bool { return c.Plugin == decisionsPlugin && c.Panel == p.ID })
	if !ok || i < 0 {
		return protocol.PluginCommand{}, false
	}
	return m.plugins.Commands[i], true
}

// dockRestarts is how often a minute the strip's program is started again.
const dockRestarts = 3

// dockChatMin is the rows of chat the terminal always keeps above a strip.
const dockChatMin = 4

// dockPanel is the plugin panel docked below the terminal, if one is installed.
func (m *Model) dockPanel() (protocol.PluginPanel, bool) {
	i := slices.IndexFunc(m.panels, func(p protocol.PluginPanel) bool { return p.Dock == "below" })
	if i < 0 {
		return protocol.PluginPanel{}, false
	}
	return m.panels[i], true
}

// dockArrived asks for the strip when the plugins arrive: a panel docked
// below isn't opened by a key but by the window, which says it's open here
// without the keys. The tab comes back in a panel message (dockFromServer).
func (m *Model) dockArrived() {
	p, ok := m.dockPanel()
	switch {
	case !ok:
		m.dock = dockState{}
	case m.dock.panel != p.ID:
		m.dock = m.dock.kept()
		m.dock.panel, m.dock.coming = p.ID, true
		m.sendPanel(p.ID, true, false)
	}
}

// dockPanelFromServer takes the server's word on the strip's panel: its tab
// once it has one, or that it has gone. It reports whether id is the strip.
// The window opened it, so the window says so again for it to come back:
// after its program exits (dockRestarts times a minute at most), and when its
// plugin shows what it hid.
func (m *Model) dockPanelFromServer(msg protocol.Message) bool {
	if p, ok := m.dockPanel(); !ok || p.ID != msg.Name {
		return false
	}
	switch {
	case m.dock.hidden && (msg.Exited || msg.Started):
		// Its program ended, or an earlier start was answered, just as the
		// plugin hid it. The server has been told it's closed here, and closes
		// any tab it has.
		return true
	case !msg.Open:
		panel, kept := m.dock.panel, m.dock.kept()
		m.sendPanel(msg.Name, false, false) // the server still has it open here
		if !msg.Exited {
			m.dock = dockState{panel: panel, hidden: true, handed: kept.handed, why: kept.why}
			break
		}
		m.dock = kept
		m.dock.panel = panel
		m.dockExits = slices.DeleteFunc(m.dockExits, func(at time.Time) bool { return m.now().Sub(at) > time.Minute })
		if len(m.dockExits) < dockRestarts {
			m.dockExits = append(m.dockExits, m.now())
			m.dock.coming = true
			m.sendPanel(msg.Name, true, false)
		} else {
			m.dock.stopped = true
		}
	case m.dock.hidden:
		// A tab named here may be the one being closed: the server names
		// the new one once told.
		m.dock.hidden, m.dock.coming = false, true
		m.sendPanel(msg.Name, true, false)
	case msg.Tab != "":
		m.dock.tab, m.dock.coming = msg.Tab, false
	}
	m.syncShow()
	return true
}

// dockFromServer is what the strip asks of this window: its rows, or the keys
// handed back.
func (m *Model) dockFromServer(msg protocol.Message) {
	if msg.Name != m.dock.panel {
		return
	}
	if msg.Leave {
		m.dock.pending = ""
		m.stripHandsBack(msg.Text)
		m.dockOut()
		return
	}
	// The rest is about one session: the one on screen, or the one a jump is
	// taking the window to.
	target := msg.Focused
	f := m.openScope()
	arriving := target != "" && f != nil && f.leaving == target
	if target == "" || !arriving && target != m.focused {
		return
	}
	if msg.Card {
		m.dock.card, m.dock.cardOf = nil, target
		if msg.Text != "" {
			m.dock.card = strings.Split(msg.Text, "\n")
		}
		return
	}
	// A float has the keys, but the rows are still the strip's.
	if msg.Focus && msg.Rows > 0 && (arriving || m.shell.float == nil) && m.now().Sub(m.jumpAsked) < jumpFor {
		m.dock.pending, m.jumpAsked = target, time.Time{}
	}
	m.dock.want, m.dock.of, m.dock.keep = msg.Rows, target, msg.Keep
	if msg.Text != "" && m.stripIn() != "" && (m.mode != modeTab || m.shell.float != nil) {
		// The strip waits for a pause itself, which can pass while this is over it.
		m.dock.handed, m.dock.why = m.focused, msg.Text
	}
	if msg.Rows <= 0 {
		m.dock.pending = ""
		m.dockOut()
	}
	m.syncShow()
}

// stripHandsBack is the plugin taking the keys out of its strip. With why, it
// went by itself, as what the user was on has gone: they may be about to press
// enter on that, so what they type is held for a moment and the bar says why.
// Without, they left or answered, and the next keys are for Claude. Under a
// float or a box of InOut's, which has the keys, it waits for that.
func (m *Model) stripHandsBack(why string) {
	switch {
	case why == "":
		m.dock.handed = ""
	case m.stripIn() == "":
	case m.mode != modeTab || m.shell.float != nil:
		m.dock.handed, m.dock.why = m.focused, why
	case m.dockKeys():
		m.holdForStrip(why)
	}
}

// stripHandedBack holds it once what was over the strip has gone, when that left
// the user at the session, or in the strip with something new in it. It runs once the next box or float has had its turn.
func (m *Model) stripHandedBack() {
	if m.dock.handed == "" || m.mode != modeTab || m.shell.float != nil {
		return
	}
	at, why := m.dock.handed, m.dock.why
	m.dock.handed, m.dock.why = "", ""
	if at == m.focused && m.shell.focus == BlockTerminal {
		m.holdForStrip(why)
	}
}

func (m *Model) holdForStrip(why string) {
	if !m.stoppedAt.IsZero() {
		return
	}
	typing := m.midTyping()
	m.stopTyping(why)
	if !typing {
		m.notice = stoppedWhy(m.notice) // nobody is, unless a key comes
	}
}

// finishDockJump runs after a server message. A goto queues space-hide before
// replying to the plugin, but the screen carrying the destination and the
// panel's own tab may arrive after its one-shot request for the keys.
func (m *Model) finishDockJump() {
	target := m.dock.pending
	if target == "" {
		return
	}
	if f := m.openScope(); f != nil && f.leaving == target {
		return
	}
	if m.focused != target || m.shell.float != nil || m.mode != modeTab {
		m.dock.pending = ""
		return
	}
	if !m.dockReady() || m.nothingOpen() {
		return
	}
	m.dock.pending = ""
	if m.dockHas() && m.dockCapacity() > 0 {
		m.Focus(BlockTerminal)
		m.dock.in = true
		m.syncShow()
	}
}

// setDock gives the strip its tab and the rows it asks for.
func (m *Model) setDock(tab string, want int) {
	m.dock = dockState{tab: tab, want: want, of: m.focused}
}

// dockRows is how many rows the strip's program has: one until A steps in.
func (m *Model) dockRows() int {
	n := m.dockCapacity()
	if !m.dock.in {
		return min(n, 1)
	}
	return n
}

// dockCapacity is how many rows the strip can have: what it asked for, up to
// 70% of the inside of the area it's in, less what dockAboveMin keeps above
// its box. 0 for no strip, or no room for one.
//
// This, dockOver and dockSplit work only from the area, never from where the
// session is (mainSplit, sessionArea), which comes from them.
func (m *Model) dockCapacity() int {
	if !m.dockRoom() || m.nothingOpen() || !m.dockKept() || !m.framed() {
		return 0
	}
	area, want := m.dockOver(), 0
	if m.dockHas() {
		want = m.dock.want
	}
	most := min((area.H-2)*70/100, area.H-2-m.dockAboveMin())
	if most < 1 {
		return 0
	}
	return max(min(want, most), 1)
}

// dockHas is whether the plugin has said the open session has something for
// the strip to show.
func (m *Model) dockHas() bool { return m.dock.of == m.focused && m.dock.want > 0 }

// dockUnsaid is whether the plugin has yet to say what the open session has,
// and Claude runs in it, so there may be something.
func (m *Model) dockUnsaid() bool {
	t, ok := m.tabInfo(m.focused)
	return ok && m.dock.of != m.focused && hasClaude(t)
}

// dockKept is whether the strip's box shows: the open session has something for
// it, or a split is on screen. Until the plugin says, a strip that keeps its box
// is taken to have a line wherever Claude runs, as hiding it would size the chat
// twice. A split keeps the closed box whoever has any, as it would size every
// pane as the keys move.
func (m *Model) dockKept() bool {
	_, split := m.shownSplit()
	return split || m.dockHas() || m.dock.keep && m.dockUnsaid()
}

// dockRoom is whether the strip may have a box at all: its program runs or is
// on its way, or it keeps its box without one. One its plugin hid has none,
// though a size sent before that may land after it.
func (m *Model) dockRoom() bool {
	return !m.dock.hidden && (m.dock.tab != "" || m.dock.coming || m.dock.keep)
}

// dockAboveMin is the rows always kept above the strip's box, borders
// included.
func (m *Model) dockAboveMin() int {
	if split, ok := m.shownSplit(); ok {
		_, h := split.Least()
		return h
	}
	return dockChatMin + 2
}

// dockOver is the area the strip's box is along the bottom of: the session's,
// less the side view beside it, or the whole of a split.
func (m *Model) dockOver() Rect {
	main := m.shellLayout().Term
	if _, split := m.shownSplit(); split || m.openSide() == nil {
		return main
	}
	return layout.SplitMain(main, false).Term
}

// dockSplit shares area between what is above the strip and the strip's box,
// border included, along its bottom. With no strip, above is all of it.
func (m *Model) dockSplit(area Rect) (above, box Rect) {
	rows := m.dockRows()
	if rows == 0 {
		return area, Rect{}
	}
	above, box = area, area
	box.H = rows + 2
	above.H -= box.H
	box.Y += above.H
	return above, box
}

// dockOpens is whether the strip can be stepped into, or may be once its plugin
// answers. The box of a split with nothing for the open session can't. One that
// was given up on can, box or not, as stepping in starts it again.
func (m *Model) dockOpens() bool {
	if m.dock.stopped {
		return m.focused != "" && !m.nothingOpen()
	}
	return m.dockRows() > 0 && (m.dockHas() || m.dockUnsaid())
}

// dockEnter steps into the strip from the terminal: keys then go to its
// program. False when there is no strip to step into. One that can't take them
// yet is asked for as its own key asks, and gets them once it can.
func (m *Model) dockEnter() bool {
	if !m.dockOpens() || m.shell.focus != BlockTerminal || m.dock.in {
		return false
	}
	if m.dock.of != m.focused || !m.dockReady() {
		c, ok := m.stripCommand()
		if !ok {
			again := m.dock.stopped
			m.dockAgain()
			return again
		}
		m.stepToStrip(c)
		return true
	}
	m.dock.in, m.dock.handed = true, ""
	m.syncShow()
	return true
}

// dockReady is whether the strip's program can be told it has the keys: it asks
// to be as it first draws. One that keeps its box is ready once it has drawn
// this session's line, and not while it says it waits for its plugin.
func (m *Model) dockReady() bool {
	if m.dock.tab == "" || !m.dock.keep {
		return m.dock.tab != ""
	}
	s := m.screens[m.dock.tab]
	return s != nil && slices.ContainsFunc(s.lines, func(l string) bool {
		at := dockMarker.FindStringSubmatch(l)
		return at != nil && at[1] == m.focused
	})
}

// dockLeave steps out of the strip. ctrl+shift+k does it whatever the
// plugin is doing, so a hung one can never hold the keys.
func (m *Model) dockLeave() bool {
	was := m.dock.in
	m.dock.handed = "" // they've gone on from what was over it
	m.dockOut()
	return was
}

// dockLit reports whether A is in the strip, so its box is the lit one. A
// float over it has the keys, and gives them back as it closes.
func (m *Model) dockLit() bool {
	return m.dock.in && m.dockHas() && m.dockRows() > 0 && m.shell.focus == BlockTerminal
}

// dockKeys reports whether A's keys go to the strip now.
func (m *Model) dockKeys() bool { return m.shell.float == nil && m.dockLit() }

// stripIn is the strip's tab while A is in it, else "". A float or a page over
// it closes back to it, so it hasn't been left.
func (m *Model) stripIn() string {
	if m.dock.in && m.dockHas() && m.dockRows() > 0 {
		return m.dock.tab
	}
	return ""
}

// dockShown is the strip's tab as the window shows it: the inside of its box.
func (m *Model) dockShown() (protocol.ShownTab, bool) {
	_, box := m.dockSplit(m.dockOver())
	if box.H == 0 || m.dock.tab == "" || m.nothingOpen() {
		return protocol.ShownTab{}, false
	}
	w, h := m.inFrame(box)
	return protocol.ShownTab{Tab: m.dock.tab, Cols: w, Rows: h}, true
}

// dockLayers draws the strip's box with its screen inside, and its details
// card over the bottom of the chat.
func (m *Model) dockLayers(layers []*lipgloss.Layer) []*lipgloss.Layer {
	_, box := m.dockSplit(m.dockOver())
	if box.H == 0 || m.sideCovers() {
		return layers
	}
	title, right := m.dockTitle()
	body := strings.Join(m.dockLines(), "\n")
	foot, _ := m.dockDecides(box)
	drawn := m.withFoot(m.frameBox(title, right, box.W, box.H, body, m.dockLit()), foot, box.W, m.dockLit())
	layers = append(layers, lipgloss.NewLayer(drawn).X(box.X).Y(box.Y))
	if n := m.dockCardRows(); n > 0 {
		w, h := m.sessionArea()
		ox, oy := m.sessionOrigin()
		card := lipgloss.NewStyle().Foreground(m.theme.Muted).Render(boxed(strings.Join(m.dock.card[:n], "\n"), w, n))
		layers = append(layers, lipgloss.NewLayer(card).X(ox).Y(oy+h-n))
	}
	return layers
}

// dockTitle is what the strip's top border says: its plugin's name and how
// many decisions wait on A here, by the badges of the sessions it has them from
// (dockAsks) as the bottom bar counts them, and at the right the key that goes in or back. A strip that
// keeps its box has the key that goes in on its own line.
func (m *Model) dockTitle() (title, right string) {
	title = "◆ " + m.dockName()
	if t, ok := m.tabInfo(m.focused); ok {
		if split, ok := m.shownSplit(); ok {
			title += " · " + m.dockWhose(split, t)
		}
		if n := decisionCount(m, m.dockAsks(t)); n > 0 {
			title += " · " + strconv.Itoa(n) + " waiting"
		}
	}
	if m.dockKeys() {
		if key := m.dockOwnKey(); key != "" {
			return title, key + " or esc back to Claude"
		}
		return title, "esc back to Claude"
	}
	if key := m.dockKey(); key != "" && !m.dock.keep && m.dockHas() {
		return title, key + " to answer"
	}
	return title, ""
}

// dockAsks is the sessions whose decisions t's strip has: its own, and under a
// project's main agent every one in the project.
func (m *Model) dockAsks(t protocol.TabInfo) []protocol.TabInfo {
	if t.Key != "main" || t.ProjectID == "" {
		return []protocol.TabInfo{t}
	}
	var out []protocol.TabInfo
	for _, o := range m.allTabs {
		if o.ProjectID == t.ProjectID {
			out = append(out, o)
		}
	}
	return out
}

// dockWhose is which pane of split the strip is for: t, as its pane's title
// has it. Its project goes in front when another project's pane is called the
// same, as every main agent is, and there's room beside the rest of the border.
func (m *Model) dockWhose(split layout.Panes, t protocol.TabInfo) string {
	const rest = 60 // the plugin, the count and the key at the right
	called := func(t protocol.TabInfo) string { return cmp.Or(harnessWord(m.projects, t), t.Key, tabTitle(t)) }
	name := called(t)
	whole := m.projectName(t.ProjectID) + crumbSep + name
	if ansi.StringWidth(whole)+rest <= m.shellLayout().Term.W && slices.ContainsFunc(split.Tabs(), func(id string) bool {
		o, ok := m.tabInfo(id)
		return ok && o.ProjectID != t.ProjectID && called(o) == name
	}) {
		return whole
	}
	return name
}

// dockName is the strip's plugin, as the box names it.
func (m *Model) dockName() string {
	p, _ := m.dockPanel()
	return cleanLine(cmp.Or(p.PluginName, p.Title))
}

// dockKey is the key that steps into the strip, "" with none.
func (m *Model) dockKey() string {
	return cmp.Or(m.dockOwnKey(), m.shortKeys(m.keymap.KeyFor(keys.FocusDown)))
}

// dockOwnKey is the key of the strip's own command, "" with none.
func (m *Model) dockOwnKey() string {
	c, ok := m.stripCommand()
	if !ok {
		return ""
	}
	return m.shortKeys(m.keymap.KeyFor(keys.Action(c.ID)))
}

// dockCardMinChat is the rows of chat the details card leaves.
const dockCardMinChat = 6

// dockCardRows is how many rows the card has over the chat: all its lines,
// when that leaves the chat 6 rows, else what does, and none when that is
// under 3.
func (m *Model) dockCardRows() int {
	if !m.dock.in || len(m.dock.card) == 0 || m.dock.cardOf != m.focused || m.dockRows() == 0 {
		return 0
	}
	_, h := m.sessionArea()
	room := h - dockCardMinChat
	if room < 3 {
		return 0
	}
	return min(len(m.dock.card), room)
}

// onDockCard reports whether window cell x, y is on the details card.
func (m *Model) onDockCard(x, y int) bool {
	n := m.dockCardRows()
	w, h := m.sessionArea()
	ox, oy := m.sessionOrigin()
	return within(Rect{X: ox, Y: oy + h - n, W: w, H: n}, x, y)
}

// dockWheel gives a wheel notch over the strip's box to its program, if it
// takes the wheel, and reports whether the notch was over the box.
func (m *Model) dockWheel(msg tea.MouseWheelMsg) bool {
	_, box := m.dockSplit(m.dockOver())
	if m.sideCovers() || !within(box, msg.X, msg.Y) {
		return false
	}
	area, _ := m.dockArea()
	s := m.screens[m.dock.tab]
	up := msg.Button == tea.MouseWheelUp
	if s != nil && s.wantsWheel && m.dockHas() && m.dockLines() != nil && within(area, msg.X, msg.Y) && (up || msg.Button == tea.MouseWheelDown) {
		m.toProgram(m.dock.tab, protocol.Message{Type: protocol.TypeWheel, Up: up, X: msg.X - area.X, Y: msg.Y - area.Y, Mod: int(msg.Mod)})
	}
	return true
}

// dockOut takes A's keys out of the strip.
func (m *Model) dockOut() {
	if m.dock.in {
		m.dock.in = false
		m.syncShow()
	}
}

// dockArea is where the strip's program draws in the window.
func (m *Model) dockArea() (Rect, bool) {
	_, box := m.dockSplit(m.dockOver())
	if box.H == 0 || m.sideCovers() {
		return Rect{}, false
	}
	w, h := m.inFrame(box)
	return Rect{X: box.X + 1, Y: box.Y + 1, W: w, H: h}, true
}

// pressDock gives press c to the strip's program when it tracks the mouse
// and the press is in it, and reports whether it did.
func (m *Model) pressDock(c tea.MouseClickMsg) bool {
	area, ok := m.dockArea()
	s := m.screens[m.dock.tab]
	if !ok || !m.dockHas() || s == nil || m.dockLines() == nil || !s.wantsMouse || !within(area, c.X, c.Y) || c.Mod.Contains(tea.ModShift) {
		return false
	}
	m.progPress = &progPress{tab: m.dock.tab, area: area, last: protocol.MouseEvent{Button: int(c.Button)}}
	m.sendProgMouse(protocol.MousePress, c.Mouse())
	return true
}
