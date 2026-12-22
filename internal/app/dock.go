package app

import (
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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

// dockState is the plugin strip under the open session's terminal: tab is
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
	hidden  bool     // its plugin hid it
	pending string   // session whose strip should receive the keys after a jump
	in      bool     // A's keys go to the strip
	full    bool     // it has the whole session box, drawn over the chat
	card    []string // the details card's lines, drawn over the bottom of the chat
}

// dockMarker is the link the strip's program puts in each frame to say
// which session the frame is for.
var dockMarker = regexp.MustCompile(`\x1b\]8;[^;\x1b\x07]*;inout://strip/([^\x1b\x07]*)(?:\x1b\\|\x07)`)

// dockLines is the strip's screen as it may be drawn: blank while its frame
// is still another session's.
func (m *Model) dockLines() []string {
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
	if m.dock.hidden {
		m.dock.hidden = false
		m.sendPanel(c.Panel, true, false)
	}
	m.Focus(BlockTerminal)
	m.sendCommand(c.ID, m.focused)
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

// dockChatMin is the rows of chat the terminal always keeps beside a strip.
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
		m.dock = dockState{panel: p.ID}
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
	case !msg.Open:
		m.dock = dockState{panel: m.dock.panel, hidden: !msg.Exited}
		m.sendPanel(msg.Name, false, false) // the server still has it open here
		if !msg.Exited {
			break
		}
		m.dockExits = slices.DeleteFunc(m.dockExits, func(at time.Time) bool { return m.now().Sub(at) > time.Minute })
		if len(m.dockExits) < dockRestarts {
			m.dockExits = append(m.dockExits, m.now())
			m.sendPanel(msg.Name, true, false)
		}
	case m.dock.hidden:
		// A tab named here may be the one being closed: the server names
		// the new one once told.
		m.dock.hidden = false
		m.sendPanel(msg.Name, true, false)
	case msg.Tab != "":
		m.dock.tab = msg.Tab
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
	m.dock.want, m.dock.of = msg.Rows, target
	if msg.Rows <= 0 {
		m.dock.pending = ""
		m.dockOut()
	}
	m.syncShow()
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
	if m.dock.tab == "" || m.nothingOpen() {
		return
	}
	m.dock.pending = ""
	if m.dockCapacity() > 0 {
		m.Focus(BlockTerminal)
		m.dock.in = true
		m.syncShow()
	}
}

// setDock gives the strip its tab and the rows it asks for.
func (m *Model) setDock(tab string, want int) {
	m.dock = dockState{tab: tab, want: want, of: m.focused}
}

// dockRows leaves the strip at one line until entered. A full-screen
// strip covers the chat without resizing the shell underneath.
func (m *Model) dockRows() int {
	n := m.dockCapacity()
	if !m.dock.in || m.dock.full {
		return min(n, 1)
	}
	return n
}

// dockCapacity is how many rows the strip has: what it asked for, up to 70% of
// the session's box and never so many that less than dockChatMin rows of
// chat are left once the line between them is drawn. 0 for no strip, or no
// room for one.
func (m *Model) dockCapacity() int {
	if m.dock.tab == "" || m.dock.want <= 0 || m.dock.of != m.focused || !m.framed() {
		return 0
	}
	_, inner := m.inFrame(m.paneRect(m.focused))
	most := min(inner*70/100, inner-1-dockChatMin)
	if most < 1 {
		return 0
	}
	return min(m.dock.want, most)
}

// dockTaken is the rows the strip takes from the session's box: its own and
// the line between it and the chat.
func (m *Model) dockTaken() int {
	if n := m.dockRows(); n > 0 {
		return n + 1
	}
	return 0
}

// dockEnter steps into the strip from the terminal: keys then go to its
// program. False when there is no strip to step into.
func (m *Model) dockEnter() bool {
	if m.dockRows() == 0 || m.shell.focus != BlockTerminal || m.dock.in {
		return false
	}
	m.dock.in = true
	m.syncShow()
	return true
}

// dockLeave steps out of the strip. ctrl+shift+k does it whatever the
// plugin is doing, so a hung one can never hold the keys.
func (m *Model) dockLeave() bool {
	was := m.dock.in
	m.dockOut()
	return was
}

// dockKeys reports whether A's keys go to the strip now.
func (m *Model) dockKeys() bool {
	// A float over the strip has them, and gives them back as it closes.
	return m.dock.in && m.shell.float == nil && m.dockRows() > 0 && m.shell.focus == BlockTerminal
}

// dockShown is the strip's tab as the window shows it: as wide as the
// session and as tall as it has rows.
func (m *Model) dockShown() (protocol.ShownTab, bool) {
	rows := m.dockRows()
	if rows == 0 || m.nothingOpen() {
		return protocol.ShownTab{}, false
	}
	w, inner := m.inFrame(m.paneRect(m.focused))
	if m.dock.full {
		rows = inner
	}
	return protocol.ShownTab{Tab: m.dock.tab, Cols: w, Rows: rows}, true
}

// dockLayers draws the line between the chat and the strip, and the strip's
// screen under it, inside the terminal block. The line is the block's
// colour, so it shows when A is in the strip.
func (m *Model) dockLayers(layers []*lipgloss.Layer) []*lipgloss.Layer {
	rows := m.dockRows()
	if rows == 0 || m.sideCovers() {
		return layers
	}
	w, h := m.sessionArea()
	ox, oy := m.sessionOrigin()
	if m.dock.full {
		var body []string
		if lines := m.dockLines(); lines != nil {
			_, inner := m.inFrame(m.paneRect(m.focused))
			body = append(body, lines[:min(inner, len(lines))]...)
		}
		_, inner := m.inFrame(m.paneRect(m.focused))
		for len(body) < inner {
			body = append(body, "")
		}
		return append(layers, lipgloss.NewLayer(boxed(strings.Join(body, "\n"), w, inner)).X(ox).Y(oy).Z(1))
	}
	line := lipgloss.NewStyle().Foreground(m.frameColour()).Render(strings.Repeat("─", w))
	layers = append(layers, lipgloss.NewLayer(line).X(ox).Y(oy+h))
	var body []string
	if lines := m.dockLines(); lines != nil {
		body = append(body, lines[:min(rows, len(lines))]...)
	}
	for len(body) < rows {
		body = append(body, "")
	}
	layers = append(layers, lipgloss.NewLayer(boxed(strings.Join(body, "\n"), w, rows)).X(ox).Y(oy+h+1))
	if n := m.dockCardRows(); n > 0 {
		card := lipgloss.NewStyle().Foreground(m.theme.Muted).Render(boxed(strings.Join(m.dock.card[:n], "\n"), w, n))
		layers = append(layers, lipgloss.NewLayer(card).X(ox).Y(oy+h-n))
	}
	return layers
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

// dockOut takes A's keys, and the whole box if it had it, out of the strip.
func (m *Model) dockOut() {
	if m.dock.in {
		m.dock.in, m.dock.full = false, false
		m.syncShow()
	}
}

// dockArea is where the strip's program draws in the window.
func (m *Model) dockArea() (Rect, bool) {
	rows := m.dockRows()
	if rows == 0 || m.sideCovers() {
		return Rect{}, false
	}
	ox, oy := m.sessionOrigin()
	w, h := m.sessionArea()
	if m.dock.full {
		_, inner := m.inFrame(m.paneRect(m.focused))
		return Rect{X: ox, Y: oy, W: w, H: inner}, true
	}
	return Rect{X: ox, Y: oy + h + 1, W: w, H: rows}, true
}

// pressDock gives press c to the strip's program when it tracks the mouse
// and the press is in it, and reports whether it did.
func (m *Model) pressDock(c tea.MouseClickMsg) bool {
	area, ok := m.dockArea()
	s := m.screens[m.dock.tab]
	if !ok || s == nil || m.dockLines() == nil || !s.wantsMouse || !within(area, c.X, c.Y) || c.Mod.Contains(tea.ModShift) {
		return false
	}
	m.progPress = &progPress{tab: m.dock.tab, area: area, last: protocol.MouseEvent{Button: int(c.Button)}}
	m.sendProgMouse(protocol.MousePress, c.Mouse())
	return true
}
