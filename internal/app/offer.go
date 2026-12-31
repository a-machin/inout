package app

// This file is the offer pop-up: a file Claude offered from a tab (inout
// offer), shown over the dimmed screen while the window is on the tab.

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
	"github.com/AaronMachin/inout/internal/unseen"
)

// offerArm is how long after an offer's pop-up shows before its keys work,
// so a key A was already typing in the tab doesn't pick something.
const offerArm = 400 * time.Millisecond

// offerTitle is on the pop-up's top edge.
const offerTitle = " Claude wants you to look at "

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
	shown         time.Time // when it showed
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
		m.closeOffer()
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
	if m.mode == modeOffer && m.offer.tab != m.focused {
		m.closeOffer()
	}
	kept := m.offers[:0]
	for _, o := range m.offers {
		if o.Tab == m.focused {
			kept = append(kept, o)
		}
	}
	m.offers = kept
	if m.mode != modeTab || m.typing() || m.midNote() || m.midSentence() || m.link != linkUp || len(m.offers) == 0 {
		return
	}
	o := m.offers[0]
	m.offers = m.offers[1:]
	m.mode = modeOffer
	m.offer = &offerPopup{tab: o.Tab, id: o.ID, path: o.Path, line: o.Line, shown: m.now()}
	m.startEaseIn()
}

// closeOffer takes the pop-up down.
func (m *Model) closeOffer() {
	m.offer = nil
	m.mode = modeTab
}

// offerKey is a key while an offer's pop-up shows.
func (m *Model) offerKey(k string) tea.Cmd {
	o := m.offer
	if m.now().Sub(o.shown) < offerArm {
		if oneLetter(k) && !m.clicking {
			m.notForBox()
		}
		return nil
	}
	pick := func(choice string) tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypePick, Tab: o.tab, ID: o.id, Choice: choice})
		m.offerDone[o.id] = true
		m.dropOffer(o.id)
		if choice == "copy" {
			m.copyText(o.path, func(err error) {
				if err != nil {
					m.notice = "Couldn't copy the path: " + err.Error()
				}
			})
		}
		// View and Edit go to the tab they open.
		m.closeOffer()
		return nil
	}
	if k == "esc" {
		return pick("no")
	}
	for _, c := range offerChoices {
		if c.key == k {
			return m.answerWith(k, func() tea.Cmd { return pick(c.choice) })
		}
	}
	if oneLetter(k) {
		m.notForBox() // the start of a word
	}
	return nil
}

// offerHints are the bottom bar's buttons while an offer's pop-up shows.
func offerHints() []Hint {
	return []Hint{
		{Key: "v", Label: "view", Press: "v"}, {Key: "e", Label: "edit", Press: "e"},
		{Key: "y", Label: "copy path", Press: "y"}, {Key: "n/esc", Label: "don't open", Press: "n"},
	}
}

// offerBox draws the offer's pop-up.
func (m *Model) offerBox() string {
	t := m.theme
	o := m.offer
	base := lipgloss.NewStyle().Background(t.Raised)
	muted, text, keyStyle := base.Foreground(t.Muted), base.Foreground(t.Text), base.Foreground(t.Focus).Bold(true)
	path, hidden := unseen.Count(o.path)
	path = claude.OneLine(path) + unseen.Note(hidden) // with any escape code's letters, as they're in its name
	rows := []string{text.Bold(true).Render(path)}
	if o.line > 0 {
		rows = append(rows, muted.Render("line "+strconv.Itoa(o.line)))
	}
	rows = append(rows, "")
	for _, c := range offerChoices {
		key, label := keyStyle, text
		if m.answerFaded(c.key) {
			key, label = muted, muted
		}
		rows = append(rows, key.Render(c.key)+base.Render("  ")+label.Render(c.label))
	}
	footer := ""
	if n := len(m.offers); n > 0 {
		footer = " " + strconv.Itoa(n) + " more waiting "
	}
	return m.raisedBox(offerTitle, footer, rows)
}

// raisedBox puts rows in a box on the raised background, with title on its
// top edge and footer (when not "") on its bottom one, no wider than the
// tab area: a row too long is cut, keeping its end (a path's file name).
func (m *Model) raisedBox(title, footer string, rows []string) string {
	return m.raisedBoxIn(m.theme.Focus, title, footer, rows)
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
