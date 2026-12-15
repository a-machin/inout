package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/layout"
)

func (m *Model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.ReportFocus = true // so a drag whose release went to another app ends
	if m.w <= 0 || m.h <= 0 {
		return v
	}
	sh := m.shellLayout()
	tabW, tabH := m.tabArea()
	ox, oy := m.tabOrigin()
	// Layers are drawn lowest Z first: the columns and the terminal's frame,
	// the tab, then what sits over it (a float, the bottom bar), then
	// toasts and pop-ups.
	var layers []*lipgloss.Layer
	if sh.Mode == layout.ShellFull {
		layers = m.columnLayers(sh)
	}
	if m.framed() {
		layers = append(layers, lipgloss.NewLayer(m.frame()).X(sh.Term.X).Y(sh.Term.Y))
	}
	switch {
	case m.focused == "" && len(m.tabs) == 0:
		empty := "No tabs. Ctrl+t for a new tab, or " + m.keymap.Prefix() + " c for Claude."
		layers = append(layers, lipgloss.NewLayer(lipgloss.NewStyle().Foreground(m.theme.Muted).Width(tabW).Render(empty)).X(ox).Y(oy))
	case m.floatShown || m.harnessUp || m.openTabFloat() != nil:
		// The tab under the float or the harness stays live.
		if s := m.screens[m.focused]; s != nil && !m.nothingOpen() {
			g := m.shrinkFor(tabW, tabH)
			if g > 0 {
				layers = append(layers, lipgloss.NewLayer(m.liveGutterRows(m.focused, g, tabH)).X(ox).Y(oy))
			}
			layers = append(layers, lipgloss.NewLayer(strings.Join(s.lines[:min(tabH, len(s.lines))], "\n")).X(ox+g).Y(oy))
		}
		if m.shownFloat() != "" {
			x, y, _, _ := m.floatRect()
			layers = append(layers, lipgloss.NewLayer(m.floatBox()).X(x).Y(y).Z(1))
		}
		if m.harnessUp {
			x, y, _, _ := m.harnessRect()
			layers = append(layers, lipgloss.NewLayer(m.harnessBox()).X(x).Y(y).Z(1))
		}
	case m.nothingOpen():
		// The window's project is empty: the tab focus was left on is
		// another project's, and the terminal shows nothing.
	case m.screens[m.focused] != nil || m.offLive():
		if m.gutter > 0 {
			layers = append(layers, lipgloss.NewLayer(m.gutterRows(tabH)).X(ox).Y(oy))
		}
		layers = append(layers, lipgloss.NewLayer(strings.Join(m.tabRows(tabH), "\n")).X(ox+m.gutter).Y(oy))
	}
	// The open float over the columns and the terminal, then the overlays.
	layers = m.floatLayers(layers)
	if t := m.shownToast(); t != nil {
		// Over the tab; nothing is dimmed, and keys still go to the tab.
		if box, x, y := m.toastBox(t); box != "" {
			layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(3))
		}
	}
	if m.mode == modeNotifications {
		// Over the tab and any toast; nothing is dimmed.
		if box, x, y := m.notesBox(); box != "" {
			layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(4))
		}
	}
	if m.mode == modeProjectPicker {
		// As the tab history: over the tab, or the home page.
		if box, x, y := m.pickerBox(); box != "" {
			layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(4))
		}
	}
	if m.mode == modeTabHistory {
		// As the notification list: over the tab and any toast.
		if box, x, y := m.tabHistoryBox(); box != "" {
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
	if m.mode == modeSettings {
		// As the tab history: over the tab and any toast.
		if box, x, y := m.settingsBox(); box != "" {
			layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(4))
		}
	}
	if m.mode == modePins {
		// As the notification list: over the tab and any toast.
		if box, x, y := m.pinsBox(); box != "" {
			layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(4))
		}
	}
	if over, dims := m.overDimmed(); dims {
		// What needs an answer draws over the screen dimmed (the tab keeps
		// updating underneath); the bottom bar stays as it is.
		under := lipgloss.NewCanvas(m.w, m.h)
		under.Compose(lipgloss.NewCompositor(layers...))
		layers = []*lipgloss.Layer{lipgloss.NewLayer(dimWith(under.Render(), behindDim, m.theme.Muted))}
		if over != nil {
			layers = append(layers, over.Z(3))
		}
	}
	layers = append(layers, lipgloss.NewLayer(m.stripRow()).X(sh.Bar.X).Y(sh.Bar.Y).Z(1))
	if m.mode == modePrefix && m.popupShown {
		x, y, _, _ := m.popupRect()
		box, x, y := m.easeIn(m.popup(), x, y, easeFromCorner(m.set.KeyPopup.Corner))
		layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(3))
	}
	canvas := lipgloss.NewCanvas(m.w, m.h)
	canvas.Compose(lipgloss.NewCompositor(layers...))
	v.Content = canvas.Render()
	v.Cursor = m.cursor()
	return v
}

// cursor is where the terminal's cursor goes: in the rename field or the
// search, on copy mode's cursor, or where the focused terminal's program has it.
func (m *Model) cursor() *tea.Cursor {
	if m.link != linkUp {
		return nil
	}
	if m.mode == modeRename {
		return tea.NewCursor(min(renamePrefixWidth+m.input.Cursor(), m.w-1), m.h-1)
	}
	if m.mode == modePalette {
		if m.easing(m.now()) {
			return nil // the box is still growing round it
		}
		return m.paletteCursor()
	}
	if m.mode == modeHelp {
		if s := m.help.search; s != nil {
			return tea.NewCursor(min(1+s.Cursor(), m.w-1), m.h-1)
		}
		return nil
	}
	if m.mode == modeSettings {
		return m.settingsCursor() // in the text box, as in the rename
	}
	if m.mode == modePluginInput {
		return m.pluginInputCursor()
	}
	if m.mode == modeHome {
		return m.homeCursor()
	}
	if m.mode == modeConfirm || m.mode == modeTabBar || m.mode == modeOffer || m.mode == modeFound || m.mode == modePluginPopup || m.mode == modeNotifications || m.mode == modeTabHistory || m.mode == modeProjectPicker || m.mode == modePluginList || m.mode == modeCommand || m.mode == modePins {
		return nil
	}
	if m.panelKeys() {
		return m.panelCursor()
	}
	if c := m.copy; c != nil && c.search != nil {
		return tea.NewCursor(min(1+c.search.Cursor(), m.w-1), m.h-1)
	}
	if f := m.shell.float; f != nil {
		return m.floatCursor(f) // the terminal's cursor is under it
	}
	if m.nothingOpenTerm() {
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

// overDimmed reports whether the screen is dimmed, as it is behind the
// palette, the help pop-up, an offer's pop-up, the found list, the command
// box and a y/n question, and the box drawn over it.
// The key popup, toasts, the float and docked help never dim it.
func (m *Model) overDimmed() (*lipgloss.Layer, bool) {
	switch m.mode {
	case modePalette:
		x, y, _, _ := m.paletteRect()
		box, x, y := m.easeIn(m.paletteBox(), x, y, easeCentre)
		return lipgloss.NewLayer(box).X(x).Y(y), true
	case modeOffer:
		box := m.offerBox()
		x, y := m.centred(box)
		box, x, y = m.easeIn(box, x, y, easeCentre)
		return lipgloss.NewLayer(box).X(x).Y(y), true
	case modeFound:
		box := m.foundBox()
		x, y := m.centred(box)
		box, x, y = m.easeIn(box, x, y, easeCentre)
		return lipgloss.NewLayer(box).X(x).Y(y), true
	case modePluginPopup:
		box := m.pluginPopupBox()
		x, y := m.centred(box)
		box, x, y = m.easeIn(box, x, y, easeCentre)
		return lipgloss.NewLayer(box).X(x).Y(y), true
	case modeHelp:
		if m.helpPanelShown() {
			return nil, false
		}
		x, y, _, _ := m.helpRect()
		box, x, y := m.easeIn(m.helpBox(), x, y, easeCentre)
		return lipgloss.NewLayer(box).X(x).Y(y), true
	case modeCommand:
		box := m.commandBox()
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
