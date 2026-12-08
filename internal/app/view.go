package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func (m *Model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.ReportFocus = true // so a drag whose release went to another app ends
	// Every key as an escape code, so shift+space arrives as itself and not
	// as a plain space. Alternate keys keep shifted symbols and other layouts
	// typing the right character. Release and repeat events stay off.
	v.KeyboardEnhancements.ReportAllKeysAsEscapeCodes = true
	v.KeyboardEnhancements.ReportAlternateKeys = true
	if m.w <= 0 || m.h <= 0 {
		return v
	}
	// Everything below works in the rows under the top bar (m.h), which is
	// put above the result at the end.
	barW := m.barWidth()
	tabW, tabH := m.tabArea()
	ox, oy := m.tabOrigin()
	// Layers are drawn lowest Z first: the tab, then what sits over it (a
	// float, the docked help, the sliding rail's fill, the strip), the
	// sliding rail, then toasts and pop-ups.
	layers := m.barLayers(barW)
	if m.framed() {
		layers = append(layers, lipgloss.NewLayer(m.frame()).X(barW))
	}
	switch {
	case m.homeShown():
		layers = append(layers, lipgloss.NewLayer(m.homeView(tabW, tabH)).X(ox).Y(oy))
	case m.focused == "" && len(m.tabs) == 0:
		empty := "No tabs. Ctrl+t for a new tab, or " + m.keymap.Prefix() + " c for Claude."
		layers = append(layers, lipgloss.NewLayer(lipgloss.NewStyle().Foreground(m.theme.Muted).Width(tabW).Render(empty)).X(ox).Y(oy))
	case m.floatShown || m.harnessUp:
		// The tab under the float or the harness stays live, and isn't dimmed.
		if s := m.screens[m.focused]; s != nil {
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
	case m.screens[m.focused] != nil || m.offLive():
		if m.gutter > 0 {
			layers = append(layers, lipgloss.NewLayer(m.gutterRows(tabH)).X(ox).Y(oy))
		}
		layers = append(layers, lipgloss.NewLayer(strings.Join(m.tabRows(tabH), "\n")).X(ox+m.gutter).Y(oy))
	}
	if pw := m.panelWidth(); pw > 0 {
		// Docked help or a panel, down the right beside the tab.
		box := m.helpBox
		if m.dock != dockHelp {
			box = m.panelBox
		}
		layers = append(layers, lipgloss.NewLayer(box()).X(m.w-pw).Z(1))
	}
	if box, x, y := m.tabPopup(); box != "" {
		// Beside the highlighted tab in tab bar mode; nothing is dimmed, and
		// the bar's keys work as ever.
		layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(2))
	}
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
		// updating underneath); the strip below stays as it is.
		under := lipgloss.NewCanvas(m.w, m.h)
		under.Compose(lipgloss.NewCompositor(layers...))
		layers = []*lipgloss.Layer{lipgloss.NewLayer(dimWith(under.Render(), behindDim, m.theme.Muted))}
		if over != nil {
			layers = append(layers, over.Z(3))
		}
	}
	layers = append(layers, lipgloss.NewLayer(m.stripRow()).Y(m.h-1).Z(1))
	if m.mode == modePrefix && m.popupShown {
		x, y, _, _ := m.popupRect()
		box, x, y := m.easeIn(m.popup(), x, y, easeFromCorner(m.set.KeyPopup.Corner))
		layers = append(layers, lipgloss.NewLayer(box).X(x).Y(y).Z(3))
	}
	canvas := lipgloss.NewCanvas(m.w, m.h)
	canvas.Compose(lipgloss.NewCompositor(layers...))
	v.Content = canvas.Render()
	v.Cursor = m.cursor()
	if top := m.topRows(); top > 0 {
		v.Content = m.topBarRow() + "\n" + v.Content
		if v.Cursor != nil {
			v.Cursor.Y += top
		}
	}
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
	ox, oy := m.termOrigin()
	termW, termH := m.termArea()
	x0 := ox + m.gutter
	if c := m.copy; c != nil {
		if c.search != nil {
			return tea.NewCursor(min(1+c.search.Cursor(), m.w-1), m.h-1)
		}
		x, y := x0+c.cur.col-c.pan, c.cur.row-m.viewTop()
		if y < 0 || y >= termH || x >= ox+termW {
			return nil
		}
		return tea.NewCursor(x, oy+y)
	}
	s := m.screens[m.termID()]
	if s == nil || s.cursor.Hidden || s.cursor.X >= termW-m.gutter {
		return nil
	}
	y := s.top() + s.cursor.Y - m.viewTop()
	if y >= termH {
		return nil
	}
	return tea.NewCursor(x0+s.cursor.X, oy+y)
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

// barLayers is the tab bar, barW wide, or while the rail slides the fill
// behind it and the sliding bar over that, both drawn over the tab, which
// keeps its size until the end.
func (m *Model) barLayers(barW int) []*lipgloss.Layer {
	if m.slide != nil {
		return []*lipgloss.Layer{
			lipgloss.NewLayer(m.slideGround(m.bodyRows())).Z(1),
			lipgloss.NewLayer(m.slidingBar(m.drawnBarWidth(), m.bodyRows())).Z(2),
		}
	}
	if barW > 0 {
		return []*lipgloss.Layer{lipgloss.NewLayer(m.tabBar(barW, m.bodyRows()))}
	}
	return nil
}
