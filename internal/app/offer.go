package app

// This file is the offer pop-up: a file Claude offered from a tab (inout
// offer), shown over the dimmed screen while the window is on the tab, and
// the tab's Found list, which f in the tab bar brings back.

import (
	"image/color"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
)

// offerArm is how long after an offer's pop-up shows before its keys work,
// so a key A was already typing in the tab doesn't pick something. A pop-up
// A asked for (f) works at once.
const offerArm = 400 * time.Millisecond

// offerTitle and foundTitle are on the boxes' top edges.
const (
	offerTitle = " Claude wants you to look at "
	foundTitle = " Found on this tab "
)

// offerChoices are the pop-up's keys, what each sends, and its label.
var offerChoices = []struct{ key, choice, label string }{
	{"v", "view", "View"},
	{"e", "edit", "Edit"},
	{"y", "copy", "Copy full path"},
	{"n", "no", "Don't open"},
}

// offerPopup is an offer's pop-up as it shows.
type offerPopup struct {
	tab, id, path string
	line          int
	was           string    // what the item had been picked as ("" for an offer waiting)
	shown         time.Time // when it showed
	asked         bool      // brought back with f: keys work at once, and Esc goes back to the bar
}

// foundList is the numbered list f shows for a tab with several found files.
type foundList struct {
	tab   string
	items []protocol.FoundItem // newest first
}

// offerArrived takes an offer from the server: it waits its turn to show,
// unless it is showing, waiting already or was dealt with here.
func (m *Model) offerArrived(msg protocol.Message) {
	if m.offerDone[msg.ID] || (m.offer != nil && m.offer.id == msg.ID) {
		return
	}
	for _, o := range m.offers {
		if o.ID == msg.ID {
			return
		}
	}
	m.offers = append(m.offers, msg)
}

// offerPicked is another window's pick: the offer's pop-up closes here.
func (m *Model) offerPicked(msg protocol.Message) {
	m.offerDone[msg.ID] = true
	m.dropOffer(msg.ID)
	if m.offer != nil && m.offer.id == msg.ID {
		m.closeOffer(m.offer.asked)
	}
}

// dropOffer takes offer id out of those waiting to show.
func (m *Model) dropOffer(id string) {
	for i, o := range m.offers {
		if o.ID == id {
			m.offers = append(m.offers[:i:i], m.offers[i+1:]...)
			return
		}
	}
}

// syncOffer shows the next offer for the focused tab when nothing else is
// up, after every update. Offers for other tabs are dropped (the server
// offers them again when the window goes there), and an offer's pop-up
// closes, still waiting, when the window is moved off its tab.
func (m *Model) syncOffer() {
	if m.mode == modeOffer && !m.offer.asked && m.offer.tab != m.focused {
		m.closeOffer(false)
	}
	kept := m.offers[:0]
	for _, o := range m.offers {
		if o.Tab == m.focused {
			kept = append(kept, o)
		}
	}
	m.offers = kept
	if m.mode != modeTab || m.paletteUp() || m.helpUp() || m.link != linkUp || len(m.offers) == 0 {
		return
	}
	o := m.offers[0]
	m.offers = m.offers[1:]
	m.mode = modeOffer
	m.offer = &offerPopup{tab: o.Tab, id: o.ID, path: o.Path, line: o.Line, shown: m.now()}
	m.startEaseIn()
}

// closeOffer takes the pop-up down, back to the bar when it was asked for
// from there.
func (m *Model) closeOffer(toBar bool) {
	m.offer = nil
	m.mode = modeTab
	if toBar {
		m.mode = modeTabBar
	}
}

// offerKey is a key while an offer's pop-up shows.
func (m *Model) offerKey(k string) tea.Cmd {
	o := m.offer
	if !o.asked && m.now().Sub(o.shown) < offerArm {
		return nil
	}
	if k == "esc" {
		if o.asked {
			m.closeOffer(true)
			return nil
		}
		k = "n"
	}
	for _, c := range offerChoices {
		if c.key != k {
			continue
		}
		m.send(protocol.Message{Type: protocol.TypePick, Tab: o.tab, ID: o.id, Choice: c.choice, Text: o.was})
		m.offerDone[o.id] = true
		m.dropOffer(o.id)
		if c.choice == "copy" {
			if err := m.copyText(o.path); err != nil {
				m.notice = "Couldn't copy the path: " + err.Error()
			}
		}
		// View and Edit go to the tab they open.
		m.closeOffer(o.asked && (c.choice == "copy" || c.choice == "no"))
		return nil
	}
	return nil
}

// showFound is f in the tab bar on tab at: its newest found file's pop-up,
// or with several, the list to pick one from.
func (m *Model) showFound(at int) {
	if at < 0 || at >= len(m.tabs) {
		return
	}
	tab := m.tabs[at]
	n := len(tab.FoundItems)
	switch n {
	case 0:
		m.notice = "Claude hasn't found anything on this tab."
	case 1:
		m.askOffer(tab.ID, tab.FoundItems[0])
	default:
		items := make([]protocol.FoundItem, n)
		for i, f := range tab.FoundItems {
			items[n-1-i] = f
		}
		m.found = &foundList{tab: tab.ID, items: items}
		m.mode = modeFound
		m.startEaseIn()
	}
}

// askOffer shows found file f's pop-up, asked for from the bar.
func (m *Model) askOffer(tab string, f protocol.FoundItem) {
	m.found = nil
	m.mode = modeOffer
	m.offer = &offerPopup{tab: tab, id: f.ID, path: f.Path, line: f.Line, was: f.Picked, shown: m.now(), asked: true}
	m.startEaseIn()
}

// foundKey is a key while the found list shows: a number picks one (0 is
// the tenth), Esc goes back to the bar.
func (m *Model) foundKey(k string) tea.Cmd {
	if k == "esc" {
		m.found = nil
		m.mode = modeTabBar
		return nil
	}
	for i, f := range m.found.items {
		if foundNumber(i) == k {
			m.askOffer(m.found.tab, f)
			return nil
		}
	}
	return nil
}

// foundNumber is the key for the found list's row i: 1 to 9, then 0.
func foundNumber(i int) string {
	return strconv.Itoa((i + 1) % 10)
}

// offerBox draws the offer's pop-up.
func (m *Model) offerBox() string {
	t := m.theme
	o := m.offer
	base := lipgloss.NewStyle().Background(t.Raised)
	muted, text, keyStyle := base.Foreground(t.Muted), base.Foreground(t.Text), base.Foreground(t.Accent).Bold(true)
	path := claude.OneLine(o.path)
	rows := []string{text.Bold(true).Render(path)}
	if o.line > 0 {
		rows = append(rows, muted.Render("line "+strconv.Itoa(o.line)))
	}
	rows = append(rows, "")
	for _, c := range offerChoices {
		rows = append(rows, keyStyle.Render(c.key)+base.Render("  ")+text.Render(c.label))
	}
	footer := ""
	if n := len(m.offers); n > 0 && !o.asked {
		footer = " " + strconv.Itoa(n) + " more waiting "
	}
	return m.raisedBox(offerTitle, footer, rows)
}

// foundBox draws the found list.
func (m *Model) foundBox() string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	muted, text, keyStyle := base.Foreground(t.Muted), base.Foreground(t.Text), base.Foreground(t.Accent).Bold(true)
	var rows []string
	for i, f := range m.found.items {
		row := keyStyle.Render(foundNumber(i)) + base.Render("  ") + text.Render(claude.OneLine(f.Path))
		if f.Picked != "" {
			row += muted.Render("  " + f.Picked)
		}
		rows = append(rows, row)
	}
	return m.raisedBox(foundTitle, " esc back ", rows)
}

// raisedBox puts rows in a box on the raised background, with title on its
// top edge and footer (when not "") on its bottom one, no wider than the
// tab area: a row too long is cut, keeping its end (a path's file name).
func (m *Model) raisedBox(title, footer string, rows []string) string {
	return m.raisedBoxIn(m.theme.Accent, title, footer, rows)
}

// raisedBoxIn is raisedBox with its edge, title and footer in colour.
func (m *Model) raisedBoxIn(colour color.Color, title, footer string, rows []string) string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	edge := base.Foreground(colour)
	tabW, _ := m.tabArea()
	limit := max(tabW-4, 1)
	inner := max(ansi.StringWidth(title), ansi.StringWidth(footer))
	for _, r := range rows {
		inner = max(inner, ansi.StringWidth(r))
	}
	inner = min(inner, limit)
	e := t.Edge
	line := func(left, label, right string, fill string) string {
		label = ansi.Truncate(label, inner+2, "")
		return edge.Render(left) + edge.Bold(true).Render(label) +
			edge.Render(strings.Repeat(fill, inner+2-ansi.StringWidth(label))+right)
	}
	out := []string{line(e.TopLeft, title, e.TopRight, e.Top)}
	for _, r := range rows {
		if w := ansi.StringWidth(r); w > inner {
			r = "…" + ansi.TruncateLeft(r, w-inner+1, "")
		}
		out = append(out, edge.Render(e.Left)+base.Render(" ")+fitStyled(r, inner, base)+base.Render(" ")+edge.Render(e.Right))
	}
	out = append(out, line(e.BottomLeft, footer, e.BottomRight, e.Bottom))
	return strings.Join(out, "\n")
}

// centred is where a box goes: the middle of the tab area.
func (m *Model) centred(box string) (x, y int) {
	ox, oy := m.tabOrigin()
	tabW, tabH := m.tabArea()
	return ox + max((tabW-lipgloss.Width(box))/2, 0), oy + max((tabH-lipgloss.Height(box))/2, 0)
}
