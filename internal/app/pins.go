package app

// This file is pins: text pinned to a tab from copy mode or after a mouse
// copy, kept on the server with the tab, and the list of a tab's pins.

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// maxPin is the most text one pin holds; the server refuses more.
const maxPin = 1 << 20

// copied is a mouse copy that can still be pinned: the tab it goes to
// (pinsTab where it was copied) and the text.
type copied struct {
	tab, text string
}

// pinText pins text to tab and says so in the strip. Blank text and text
// over 1 MB aren't sent.
func (m *Model) pinText(tab, text string) {
	switch {
	case strings.TrimSpace(text) == "":
		m.notice = "Nothing to pin"
		return
	case len(text) > maxPin:
		m.notice = "Too big to pin (over 1 MB)"
		return
	case tab == "":
		return
	}
	m.send(protocol.Message{Type: protocol.TypePin, Tab: tab, Text: text})
	// Counted as the pins list counts, without blank lines at either end.
	if n := strings.Count(strings.TrimSpace(text), "\n") + 1; n == 1 {
		m.notice = "Pinned 1 line"
	} else {
		m.notice = "Pinned " + strconv.Itoa(n) + " lines"
	}
}

// pinCopied pins the last mouse copy to the tab it was copied in, once.
func (m *Model) pinCopied() {
	c := m.lastCopy
	if c == nil {
		m.notice = "Nothing copied with the mouse to pin"
		return
	}
	m.lastCopy = nil
	m.pinText(c.tab, c.text)
}

// pinList is the pins list while it shows: the focused tab's pins dropped
// from the top centre of the tab area, as the notification list is.
type pinList struct {
	tab      string // whose pins these are
	on       string // the highlighted pin's id, "" for the offer to pin
	sel, top int
	nav      *keys.Nav
	prefixed bool            // the prefix was pressed, so the next key may be P
	gone     map[string]bool // pins deleted here that the server may still list
}

// pinsTitle is the box's top edge.
const pinsTitle = " Pins "

// pinRow is one row of the list: the offer to pin the last mouse copy, or
// a pin.
type pinRow struct {
	copied bool
	pin    protocol.PinInfo
}

// pinsTab is the tab whose pins A would see and add to: the one in front. In
// a float that's its harness, forum, board or notes, and for a shell or pin
// that belongs to a session, that session. Any other shell of a float, or a
// plugin's tab in one, has no pins: it's "" there, and with nothing open.
func (m *Model) pinsTab() string {
	f := m.openScope()
	if f == nil {
		return m.Selection().Tab
	}
	if _, ok := m.tabInfo(f.tab); ok {
		return f.tab
	}
	if t, ok := m.toastTab(f.tab); ok && t.Space == "" {
		return t.FloatOf
	}
	return ""
}

// noPinsHere is what a key for pins says where there are none to have.
const noPinsHere = "A shell in a float has no pins"

// openPins drops the pins list of the tab in front (pinsTab).
func (m *Model) openPins() {
	tab := m.pinsTab()
	if tab == "" {
		return
	}
	m.pins = &pinList{tab: tab, nav: keys.NewNav(m.set.Vim), gone: map[string]bool{}}
	m.mode, m.popupShown = modePins, false
	m.pinsClamp(m.pinRows())
}

// closePins takes the list down.
func (m *Model) closePins() {
	m.pins = nil
	if m.mode == modePins {
		m.mode = modeTab
	}
}

// pinRows is what the list shows: the last mouse copy from this tab, to
// pin, then the tab's pins, newest first.
func (m *Model) pinRows() []pinRow {
	var rows []pinRow
	if c := m.lastCopy; c != nil && c.tab == m.pinsTab() {
		rows = append(rows, pinRow{copied: true})
	}
	if tab, ok := m.tabInfo(m.pinsTab()); ok {
		pins := tab.Pins
		for j := len(pins) - 1; j >= 0; j-- {
			if m.pins == nil || !m.pins.gone[pins[j].ID] {
				rows = append(rows, pinRow{pin: pins[j]})
			}
		}
	}
	return rows
}

// pinsClamp keeps the selection on a row and in view.
func (m *Model) pinsClamp(rows []pinRow) {
	l := m.pins
	l.sel = max(min(l.sel, len(rows)-1), 0)
	n := m.pinsShown(len(rows))
	l.top = max(min(l.top, l.sel), l.sel-n+1)
	l.top = max(min(l.top, len(rows)-n), 0)
	if l.sel < len(rows) {
		l.on = rows[l.sel].pin.ID
	}
}

// followPins follows what changed under the list: it closes once the window
// has left its tab, and the highlight stays on its pin as others come and go.
func (m *Model) followPins() {
	l := m.pins
	if l == nil {
		return
	}
	if m.pinsTab() != l.tab {
		m.closePins()
		return
	}
	rows := m.pinRows()
	if at := slices.IndexFunc(rows, func(r pinRow) bool { return r.pin.ID == l.on }); at >= 0 {
		l.sel = at
	}
	m.pinsClamp(rows)
}

// pinsShown is how many of n rows show at once: at most about half the
// window's height, less the box's two edges.
func (m *Model) pinsShown(n int) int {
	_, tabH := m.tabArea()
	return max(min(n, m.h/2-2, tabH-2), 1)
}

// pinsKey is a key while the list shows.
func (m *Model) pinsKey(k string) tea.Cmd {
	l := m.pins
	if l.prefixed {
		l.prefixed = false
		if a, ok := m.keymap.AfterPrefix(k); ok && a == keys.Pins {
			m.closePins()
		}
		return nil
	}
	if k == m.keymap.Prefix() {
		l.prefixed = true
		return nil
	}
	rows := m.pinRows()
	if k == "d" {
		m.pinsDelete(rows)
		m.pinsClamp(m.pinRows())
		return nil
	}
	move, count, ok := l.nav.Feed(k)
	if !ok {
		return nil
	}
	count = max(count, 1)
	page := max(m.pinsShown(len(rows))/2, 1)
	switch move {
	case keys.Up:
		l.sel -= count
	case keys.Down:
		l.sel += count
	case keys.HalfPageUp:
		l.sel -= page
	case keys.HalfPageDown:
		l.sel += page
	case keys.Top:
		l.sel = 0
	case keys.Bottom:
		l.sel = len(rows) - 1
	case keys.Accept:
		m.pinsOpen(rows)
	case keys.Cancel:
		m.closePins()
	}
	if m.pins != nil {
		m.pinsClamp(m.pinRows())
	}
	return nil
}

// pinsHints are the bottom bar's buttons while the list shows. The last mouse
// copy isn't a pin yet: enter pins it, and there's nothing to delete.
func (m *Model) pinsHints() []Hint {
	rows := m.pinRows()
	if sel := m.pins.sel; sel < len(rows) && rows[sel].copied {
		return m.dropHints("pin", len(rows))
	}
	return m.dropHints("open", len(rows), Hint{Key: "d", Label: "delete", Press: "d"})
}

// pinsOpen acts on the selected row: the last mouse copy is pinned and the
// list stays to show it; a pin opens in its project's float and the list
// closes.
func (m *Model) pinsOpen(rows []pinRow) {
	l := m.pins
	if l.sel < 0 || l.sel >= len(rows) {
		return
	}
	if r := rows[l.sel]; r.copied {
		m.pinCopied()
	} else {
		m.closePins()
		m.openPin(l.tab, r.pin.ID)
	}
}

// pinsDelete deletes the selected pin, with no question: its text is short
// and the list is right there. The offer to pin the last copy stays.
func (m *Model) pinsDelete(rows []pinRow) {
	l := m.pins
	if l.sel < 0 || l.sel >= len(rows) || rows[l.sel].copied {
		return
	}
	id := rows[l.sel].pin.ID
	l.gone[id] = true
	m.send(protocol.Message{Type: protocol.TypeUnpin, Tab: l.tab, Pin: id})
}

// pinsClick is a click while the list shows: a row opens as Enter would,
// and anywhere outside the box closes the list.
func (m *Model) pinsClick(x, y int) {
	box, bx, by := m.pinsBox()
	w, h := lipgloss.Width(box), lipgloss.Height(box)
	if box == "" || x < bx || x >= bx+w || y < by || y >= by+h {
		m.closePins()
		return
	}
	rows := m.pinRows()
	l := m.pins
	if j := y - by - 1; j >= 0 && j < min(m.pinsShown(len(rows)), len(rows)-l.top) && x > bx && x < bx+w-1 {
		l.sel = l.top + j
		m.pinsOpen(rows)
		if m.pins != nil {
			m.pinsClamp(m.pinRows())
		}
	}
}

// pinsEmpty is what the list says when the tab has no pins.
func (m *Model) pinsEmpty() string {
	k := m.keymap.DirectKey(keys.CopyMode)
	if k == "" {
		k = m.keymap.KeyFor(keys.CopyMode)
	}
	where := shortPrefixKey(k)
	if where == "" {
		where = labelInPalette(keys.CopyMode)
	}
	return "No pins yet. Select text with the mouse, then open this again to pin it. In copy mode (" + where + "), p pins what's selected."
}

// pinsBox draws the list, and where its top left goes: the top centre of
// the tab area, as the notification list. It is "" when the area has no
// room.
func (m *Model) pinsBox() (box string, x, y int) {
	l := m.pins
	if l == nil {
		return "", 0, 0
	}
	t := m.theme
	tabW, tabH := m.tabArea()
	ox, oy := m.tabOrigin()
	limit := min(toastWidth, tabW-toastMargin)
	if limit < 12 || tabH < 3 {
		return "", 0, 0
	}
	inner := limit - 4 // the edges, and a space inside each
	base := lipgloss.NewStyle().Background(t.Raised)
	all := m.pinRows()
	m.pinsClamp(all)
	end := min(l.top+m.pinsShown(len(all)), len(all))
	whenW := 0
	for _, r := range all[l.top:end] {
		if !r.copied {
			whenW = max(whenW, ansi.StringWidth(m.noteWhen(r.pin.At)))
		}
	}
	var rows []string
	for i := l.top; i < end; i++ {
		r := all[i]
		bg := base
		if i == l.sel {
			bg = lipgloss.NewStyle().Background(t.Selected)
		}
		st := bg.Foreground(t.Text)
		var row string
		if r.copied {
			n := strings.Count(m.lastCopy.text, "\n") + 1
			lines := "1 line"
			if n > 1 {
				lines = strconv.Itoa(n) + " lines"
			}
			row = bg.Foreground(t.Focus).Render("Pin what you just copied (" + lines + ")")
		} else {
			when := m.noteWhen(r.pin.At)
			row = bg.Foreground(t.Muted).Render(when+strings.Repeat(" ", max(whenW-ansi.StringWidth(when), 0))+"  ") +
				st.Render(cleanLine(r.pin.First))
			if more := r.pin.Lines - 1; more > 0 {
				lines := "+1 line"
				if more > 1 {
					lines = "+" + strconv.Itoa(more) + " lines"
				}
				row += bg.Foreground(t.Muted).Render("  " + lines)
			}
		}
		rows = append(rows, fitStyled(ansi.Truncate(row, inner, "…"), inner, bg))
	}
	if len(rows) == 0 {
		for _, line := range strings.Split(ansi.Wordwrap(m.pinsEmpty(), inner, ""), "\n") {
			rows = append(rows, fitStyled(base.Foreground(t.Muted).Render(line), inner, base))
		}
	}
	box = m.raisedBox(ansi.Truncate(pinsTitle, inner, ""), "", rows)
	w := lipgloss.Width(box)
	return box, ox + max((tabW-w)/2, 0), oy
}
