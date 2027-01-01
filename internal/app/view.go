package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/keys"
)

func (m *Model) View() tea.View {
	defer m.keepAnswers()()
	v := tea.NewView("")
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion // hover.go drops the moves that change nothing
	v.ReportFocus = true                 // so a drag whose release went to another app ends
	if m.theme.Paint {
		// The dark theme leaves the terminal's own background.
		v.BackgroundColor, v.ForegroundColor = m.theme.Background, m.theme.Text
	}
	if m.w <= 0 || m.h <= 0 {
		return v
	}
	sh := m.shellLayout()
	split, covered := m.mainSplit(), m.sideCovers()
	inPanes := m.panes() != nil
	tabW, tabH := m.sessionArea()
	ox, oy := m.sessionOrigin()
	// Layers are drawn lowest Z first: the columns and the terminal's frame,
	// the tab and its side view, then what sits over it (a float, the bottom
	// bar), then toasts and pop-ups.
	layers, top := m.columnsAsDrawn(sh)
	if m.framed() && !covered {
		layers = append(layers, lipgloss.NewLayer(m.frame()).X(split.Term.X).Y(split.Term.Y))
		layers = m.paneLayers(layers)
	}
	switch {
	case covered:
		// The side view is over all of it.
	case m.focused == "" && len(m.tabs) == 0:
		empty := m.noTabsText()
		layers = append(layers, lipgloss.NewLayer(lipgloss.NewStyle().Foreground(m.theme.Muted).Width(tabW).Render(empty)).X(ox).Y(oy))
	case m.openTabFloat() != nil:
		// The tab under the float stays live.
		if s := m.screens[m.focused]; s != nil && !m.nothingOpen() {
			g := m.shrinkFor(tabW, tabH)
			if g > 0 {
				layers = append(layers, lipgloss.NewLayer(m.liveGutterRows(m.focused, g, tabH)).X(ox).Y(oy))
			}
			lines := strings.Join(s.lines[:min(tabH, len(s.lines))], "\n")
			if m.termID() == m.focused || split.Beside || inPanes {
				// The float shows the same tab, at its own size, or a side view
				// has just opened: keep what's under it inside the terminal.
				lines = boxed(lines, tabW-g, tabH)
			}
			layers = append(layers, lipgloss.NewLayer(lines).X(ox+g).Y(oy))
		}
	case m.nothingOpen():
		// The window's project is empty: the tab focus was left on is
		// another project's, and the terminal shows nothing.
	case m.comesBack(m.focused):
		layers = append(layers, lipgloss.NewLayer(strings.Join(m.startingBody(m.comingText(m.focused), tabW, 1), "\n")).X(ox).Y(oy))
	case m.screens[m.focused] != nil || m.offLive():
		if m.gutter > 0 {
			layers = append(layers, lipgloss.NewLayer(m.gutterRows(tabH)).X(ox).Y(oy))
		}
		lines := strings.Join(m.tabRows(tabH), "\n")
		if split.Beside || inPanes {
			// The program's last screen is from before the side view opened
			// until it draws again, and wider than it has room for now. In a
			// split it may also be the size another window shows it at.
			lines = boxed(lines, tabW-m.gutter, tabH)
		}
		layers = append(layers, lipgloss.NewLayer(lines).X(ox+m.gutter).Y(oy))
	}
	layers = m.dockLayers(layers)
	layers = m.sideLayer(layers)
	layers = m.edgeLayers(layers)
	layers = m.dropLayers(layers)
	layers = m.overLayers(layers, sh)
	// The open float over the columns and the terminal, then the overlays.
	layers = m.floatLayers(layers)
	layers = m.grabLayers(layers)
	layers = m.railCardLayers(layers)
	if m.mode == modeProjectPicker {
		// As the tab history: over the tab.
		if box, x, y := m.pickerBox(); box != "" {
			layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(4))
		}
	}
	if m.mode == modeAgentPicker {
		if box, x, y := m.agentPickerBox(); box != "" {
			layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(4))
		}
	}
	if m.mode == modeTabHistory {
		// Over the tab and any toast.
		if box, x, y := m.tabHistoryBox(); box != "" {
			layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(4))
		}
	}
	if m.mode == modeOpened {
		// As the tab history: over the tab and any toast.
		if box, x, y := m.openedBox(); box != "" {
			layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(4))
		}
	}
	if m.mode == modePluginList {
		// As the tab history: over the tab and any toast.
		if box, x, y := m.pluginListBox(); box != "" {
			layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(4))
		}
	}
	if m.mode == modePluginInput {
		// As a plugin's list: over the tab and any toast.
		if box, x, y := m.pluginInputBox(); box != "" {
			layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(4))
		}
	}

	if m.mode == modePins {
		// Over the tab and any toast.
		if box, x, y := m.pinsBox(); box != "" {
			layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(4))
		}
	}
	if m.mode == modeCopyMenu {
		// Over the tab and any toast.
		box := m.copyMenuBox()
		x, y := m.centred(box)
		layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(4))
	}
	if over, dims := m.overDimmed(); dims {
		// What needs an answer draws over the screen dimmed (the tab keeps
		// updating underneath); the bottom bar stays as it is.
		layers = []*lipgloss.Layer{lipgloss.NewLayer(dimWith(m.compose(layers), behindDim, m.theme))}
		if over != nil {
			layers = append(layers, over.Z(3))
		}
	}
	layers = append(layers, top...)
	layers = append(layers, lipgloss.NewLayer(m.stripRow()).X(sh.Bar.X).Y(sh.Bar.Y).Z(1))
	if m.mode == modePrefix && m.popupShown {
		x, y, _, _ := m.popupRect()
		box, x, y := m.easeIn(m.popup(), x, y, easeFromCorner(m.set.KeyPopup.Corner))
		layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(3))
	}
	m.canvas, m.undrawn = m.paint(m.canvas, layers), false
	m.hoverLit()
	v.Content = m.canvas.Render()
	v.Cursor = m.cursor()
	return v
}

// compose is layers drawn over one another on an empty window, as the text
// of a layer that something else goes over. It has a canvas of its own, so
// that both keep the rows that stay the same.
func (m *Model) compose(layers []*lipgloss.Layer) string {
	m.under = m.paint(m.under, layers)
	return m.under.Render()
}

// paint draws layers on c, or on a new canvas when the window's size isn't c's.
func (m *Model) paint(c *canvas, layers []*lipgloss.Layer) *canvas {
	if c == nil || c.Width() != m.w || c.Height() != m.h {
		c = newCanvas(m.w, m.h)
	}
	c.draw(layers)
	return c
}

// cursor is where the terminal's cursor goes: in the rename field or the
// search, on copy mode's cursor, or where the focused terminal's program has it.
func (m *Model) cursor() *tea.Cursor {
	c := m.cursorAt()
	if c == nil {
		return nil
	}
	switch m.mode {
	case modeRename, modePluginInput:
		return c // in a box of their own, drawn over the overlays
	}
	if m.shell.float == nil && within(overRect(m.shellLayout()), c.X, c.Y) {
		return nil // under the column that has slid out
	}
	if m.mode == modePrefix && m.popupShown {
		if x, y, w, h := m.popupRect(); within(Rect{X: x, Y: y, W: w, H: h}, c.X, c.Y) {
			return nil // under the prefix menu
		}
	}
	if _, r := m.railCardAt(); within(r, c.X, c.Y) {
		return nil // under the rail's card
	}
	for _, o := range m.shell.overlays {
		if within(m.overlayRect(o), c.X, c.Y) {
			return nil // under the toast or the list
		}
	}
	return c
}

// cursorAt is where the cursor goes before anything drawn over it is taken
// into account.
func (m *Model) cursorAt() *tea.Cursor {
	if m.link != linkUp {
		return nil
	}
	if m.mode == modeRename {
		before := len(m.fieldWords())
		_, _, at := m.barField(m.input, before)
		return tea.NewCursor(min(before+at, m.w-1), m.h-1)
	}

	if m.mode == modePluginInput {
		return m.pluginInputCursor()
	}
	if m.mode == modeConfirm || m.mode == modeOffer || m.mode == modePluginPopup || m.mode == modeTabHistory || m.mode == modeOpened || m.mode == modeProjectPicker || m.mode == modeAgentPicker || m.mode == modePluginList || m.mode == modePins || m.mode == modeSplitSide || m.mode == modeCard || m.mode == modeArrange || m.mode == modeGrab || m.mode == modeCopyMenu {
		return nil
	}
	return m.typedAt()
}

// typedAt is where the cursor is, or goes back to once the box or list over it
// has closed.
func (m *Model) typedAt() *tea.Cursor {
	if c := m.copy; c != nil && c.search != nil {
		_, _, at := m.barField(c.search, 1)
		return tea.NewCursor(min(1+at, m.w-1), m.h-1)
	}
	if f := m.shell.float; f != nil {
		return m.floatCursor(f) // the terminal's cursor is under it
	}
	if m.nothingOpenTerm() || m.sideCovers() {
		return nil
	}
	if x, y, ok := m.termCursor(); ok {
		return tea.NewCursor(x, y)
	}
	return nil
}

// termCursor is where the focused terminal's cursor is in the window: copy
// mode's, or its program's. ok is false when it shows none, or it's outside
// the rows that show.
func (m *Model) termCursor() (x, y int, ok bool) {
	ox, oy := m.termOrigin()
	termW, _ := m.termArea()
	termH := m.termShownRows()
	if c := m.copy; c != nil {
		if m.stepping() {
			return 0, 0, false
		}
		x, y = m.gutter+c.cur.col-c.pan, c.cur.row-m.viewTop()
		return ox + x, oy + y, y >= 0 && y < termH && x < termW
	}
	s := m.screens[m.termID()]
	if s == nil || s.cursor.Hidden || s.cursor.X >= termW-m.gutter {
		return 0, 0, false
	}
	y = s.top() + s.cursor.Y - m.viewTop()
	return ox + m.gutter + s.cursor.X, oy + y, y < termH
}

// behindDim is how much the screen is dimmed behind what needs an answer.
const behindDim = 0.3

// overDimmed reports whether the screen is dimmed, as it is behind an
// offer's pop-up, a plugin's popup and a y/n question, and the box drawn over it. A float dims for itself
// (Float.Dims); the key popup and toasts never do.
func (m *Model) overDimmed() (*lipgloss.Layer, bool) {
	switch m.mode {
	case modeOffer:
		box := m.offerBox()
		x, y := m.centred(box)
		box, x, y = m.easeIn(box, x, y, easeCentre)
		return lipgloss.NewLayer(box).X(x).Y(y), true
	case modePluginPopup:
		box := m.pluginPopupBox()
		x, y := m.centred(box)
		box, x, y = m.easeIn(box, x, y, easeCentre)
		return lipgloss.NewLayer(box).X(x).Y(y), true
	case modeConfirm:
		box := m.confirmBox()
		x, y := m.centred(box)
		box, x, y = m.easeIn(box, x, y, easeCentre)
		return lipgloss.NewLayer(box).X(x).Y(y), true
	}
	return nil, false
}

// noTabsText is what an empty window says: how to open something in it.
func (m *Model) noTabsText() string {
	var ways []string
	for _, w := range []struct {
		action keys.Action
		opens  string
	}{{keys.NewTab, "a shell"}, {keys.NewClaudeTab, "Claude"}, {keys.NewAgentTab, "another agent"}} {
		if k := m.rowKey(w.action); k != "" {
			ways = append(ways, k+" for "+w.opens)
		}
	}
	switch says := "Nothing open. " + strings.Join(ways, ", "); len(ways) {
	case 0:
		return "Nothing open. The palette opens a shell, Claude or another agent."
	case 3:
		return says + "."
	default:
		return says + ". The palette has the rest."
	}
}
