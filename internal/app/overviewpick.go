package app

// This file is what the overview has to pick up again, along the bottom of
// the page: the sessions that closed last, and the Asks. They're a few rows
// each. The palette finds any older session, and the prefix then A has every
// Ask.

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// asksList is the notes plugin's list of Asks.
const asksList = "notes.asks"

// The lists, left to right. pickNone is the highlight being on a card.
const (
	pickNone = iota
	pickClosed
	pickAsks
)

const (
	pickLeast = 3 // rows a list has room for, at the least and the most
	pickMost  = 5
	pickHead  = 2 // a blank row and the headings
)

// overviewPicks is the overview's hold on the two lists.
type overviewPicks struct {
	ask      string // the last ask for the closed sessions
	answered bool   // an ask has been
	closed   []protocol.FoundSession
	list     int                  // the list the highlight is in
	on       [pickAsks + 1]string // the row highlighted in each
	at       [pickAsks + 1]int    // its place, for when it goes
}

// pickedRow is one row of either list.
type pickedRow struct {
	id, text, right string
	bright          bool
	closed          string // the tab a closed session was in
}

// askClosed asks the server which sessions closed last.
func (p *overviewPage) askClosed(m *Model) {
	if m.takesFind() {
		m.askSeq++
		p.picks.ask = "recent-" + strconv.Itoa(m.askSeq)
		m.send(protocol.Message{Type: protocol.TypeFind, ID: p.picks.ask, Kind: "recent"})
	}
}

// overviewUp is the overview that's open, on top or under other floats; nil
// for none.
func (m *Model) overviewUp() *overviewPage {
	for _, f := range append(slices.Clone(m.shell.under), m.shell.float) {
		if p, ok := f.(*overviewPage); ok {
			return p
		}
	}
	return nil
}

// overviewAsks asks again for an open overview, as a tab has closed or the
// server is a new one. The server keeps one ask a window, so with the palette
// up that waits until it closes.
func (m *Model) overviewAsks() {
	if p := m.overviewUp(); p != nil && m.palette == nil {
		p.askClosed(m)
	}
}

// overviewFound takes the server's answer, if it's the overview's.
func (m *Model) overviewFound(msg protocol.Message) {
	if p := m.overviewUp(); p != nil && msg.ID == p.picks.ask {
		p.picks.closed, p.picks.answered = msg.Found, true
	}
}

// listsClosed reports whether the page can list the closed sessions: an older
// server can't say.
func (p *overviewPage) listsClosed(m *Model) bool { return p.picks.answered || m.takesFind() }

// pickRoom is how many rows each list has: none when a card wouldn't fit as
// well, or there's nothing here to list. It goes by the page's height and not
// by what's listed, so the cards never move.
func (p *overviewPage) pickRoom(m *Model) int {
	if _, asks := m.pluginListDef(asksList); !asks && !p.listsClosed(m) {
		return 0
	}
	cards := m.slotRect(p).H - 2 - overviewHead - pickHead - pickLeast
	if cards < cardHeight {
		return 0
	}
	return min(pickLeast+cards%cardHeight, pickMost)
}

// pickHeight is the rows of the page the lists take.
func (p *overviewPage) pickHeight(m *Model) int {
	if n := p.pickRoom(m); n > 0 {
		return pickHead + n
	}
	return 0
}

// pickRows is what list shows, at most what it has room for: the first ones,
// and the one highlighted when that has been pushed past them.
func (p *overviewPage) pickRows(m *Model, list int) []pickedRow {
	var out []pickedRow
	switch list {
	case pickClosed:
		for _, f := range p.picks.closed {
			label, project := m.foundLabel(f)
			row := pickedRow{id: f.Session, closed: f.Closed, text: label + " · " + project, bright: true}
			if f.At > 0 {
				row.right = m.noteWhen(f.At)
			}
			out = append(out, row)
		}
	case pickAsks:
		for _, r := range m.scopedRows(asksList) {
			row := pickedRow{id: r.ID, text: cleanLine(r.Text), bright: r.New}
			if r.Detail != "" {
				row.text += " · " + cleanLine(r.Detail)
			}
			if r.When > 0 {
				row.right = m.noteWhen(r.When)
			}
			out = append(out, row)
		}
	}
	room := p.pickRoom(m)
	if len(out) <= room {
		return out
	}
	if room > 0 && list == p.picks.list {
		if i := slices.IndexFunc(out, func(r pickedRow) bool { return r.id == p.picks.on[list] }); i >= room {
			out[room-1] = out[i]
		}
	}
	return out[:room]
}

// picked is the list and the row the highlight is on: the same row while it's
// listed, else the one now in its place.
func (p *overviewPage) picked(m *Model) (list, row int) {
	k := &p.picks
	rows := p.pickRows(m, k.list)
	if len(rows) == 0 {
		return pickNone, 0
	}
	i := slices.IndexFunc(rows, func(r pickedRow) bool { return r.id == k.on[k.list] })
	if i < 0 {
		i = max(min(k.at[k.list], len(rows)-1), 0)
	}
	k.on[k.list], k.at[k.list] = rows[i].id, i
	return k.list, i
}

// pickKey is a key for the lists, and false for one that's the cards'.
func (p *overviewPage) pickKey(m *Model, key string) (bool, tea.Cmd) {
	list, row := p.picked(m)
	k := &p.picks
	k.list = list
	switch key {
	case "tab", "shift+tab":
		step := 1
		if key == "shift+tab" {
			step = pickAsks
		}
		for range pickAsks + 1 { // past a list with nothing in it
			k.list = (k.list + step) % (pickAsks + 1)
			if k.list == pickNone || len(p.pickRows(m, k.list)) > 0 {
				break
			}
		}
		return true, nil
	}
	if list == pickNone {
		return false, nil
	}
	rows := p.pickRows(m, list)
	switch key {
	case "up":
		if row == 0 {
			k.list = pickNone
			return true, nil
		}
		k.on[list] = rows[row-1].id
	case "down":
		k.on[list] = rows[min(row+1, len(rows)-1)].id
	case "left", "right":
		to := map[string]int{"left": pickClosed, "right": pickAsks}[key]
		if there := p.pickRows(m, to); len(there) > 0 {
			k.list, k.on[to] = to, there[min(row, len(there)-1)].id
		}
	case "enter":
		return true, p.pickUp(m, list, row)
	case "space": // there's no screen to peek at
	default:
		return false, nil
	}
	return true, nil
}

// pickUp resumes a closed session in its own project, or has the notes plugin
// go to an Ask or reopen it.
func (p *overviewPage) pickUp(m *Model, list, row int) tea.Cmd {
	if m.link != linkUp {
		return nil // nothing would hear it: the page stays until there's a server
	}
	r := p.pickRows(m, list)[row]
	if list == pickClosed {
		m.askReopenOf(protocol.Message{Tab: r.closed, Session: r.id})
		return nil
	}
	m.pickAsk(r.id, m.listTab())
	return nil
}

// pickRect is where list is on the page, its headings and rows, from the
// page's top left.
func (p *overviewPage) pickRect(m *Model, list int) Rect {
	r, h := m.slotRect(p), p.pickHeight(m)
	w := (r.W - 2) / 2
	return Rect{X: 1 + (list-pickClosed)*w, Y: r.H - 1 - h, W: w, H: h}
}

// pickAt is the list and row at x, y of the page.
func (p *overviewPage) pickAt(m *Model, x, y int) (list, row int, ok bool) {
	for _, list := range []int{pickClosed, pickAsks} {
		r := p.pickRect(m, list)
		if row := y - r.Y - pickHead; within(r, x, y) && row >= 0 && row < len(p.pickRows(m, list)) {
			return list, row, true
		}
	}
	return pickNone, 0, false
}

// pickClick is a click that's on no card: on a row, it's picked up.
func (p *overviewPage) pickClick(m *Model, x, y int) tea.Cmd {
	list, row, ok := p.pickAt(m, x, y)
	if !ok {
		return nil
	}
	return p.pickUp(m, list, row)
}

func (p *overviewPage) pickHover(m *Model, x, y int) hoverSpot {
	list, _, ok := p.pickAt(m, x, y)
	if !ok {
		return hoverSpot{}
	}
	r := p.pickRect(m, list)
	return rowSpot(r.X, y, r.W)
}

// pickHints is the key that goes to the lists, when it goes anywhere.
func (p *overviewPage) pickHints(m *Model) []Hint {
	if len(p.pickRows(m, pickClosed))+len(p.pickRows(m, pickAsks)) == 0 {
		return nil
	}
	return []Hint{{Key: "⇥", Label: "lists below", Press: "tab"}}
}

// listHints is what the keys do with the highlight in list. Tab goes on to
// the Asks, or back to the cards.
func (p *overviewPage) listHints(m *Model, list int) []Hint {
	pick, next := "open", "sessions"
	if list == pickClosed {
		pick = "resume"
		if len(p.pickRows(m, pickAsks)) > 0 {
			next = "quick questions"
		}
	}
	return []Hint{{Key: "⏎", Label: pick, Press: "enter"}, {Key: "⇥", Label: next, Press: "tab"}, {Key: "esc", Label: "close", Press: "esc"}}
}

// asksOne is how to ask the first Ask: its key, or the palette without one.
func (m *Model) asksOne() string {
	if k := m.rowKey("notes.ask"); k != "" {
		return k + " asks one"
	}
	return "The palette asks one"
}

// withPicks is the page's body with the lists along its bottom, h rows in all.
func (p *overviewPage) withPicks(m *Model, body []string, h int) []string {
	room := p.pickRoom(m)
	if room == 0 {
		return body
	}
	for len(body) < h-room-pickHead+1 {
		body = append(body, "")
	}
	left, right := p.pickLines(m, pickClosed, room), p.pickLines(m, pickAsks, room)
	for i := range left {
		body = append(body, left[i]+right[i])
	}
	return body
}

// pickLines draws list: its heading and then room rows.
func (p *overviewPage) pickLines(m *Model, list, room int) []string {
	w := p.pickRect(m, list).W
	if _, asks := m.pluginListDef(asksList); list == pickAsks && !asks || list == pickClosed && !p.listsClosed(m) {
		return slices.Repeat([]string{strings.Repeat(" ", w)}, room+1)
	}
	plain, muted := lipgloss.NewStyle(), lipgloss.NewStyle().Foreground(m.theme.Muted)
	title, none := "Closed tabs", ""
	if p.picks.answered {
		none = "Nothing closed yet"
	}
	if list == pickAsks {
		title, none = "Quick questions", "None yet. "+m.asksOne()
		if note := cleanLine(m.listNotes[asksList]); note != "" {
			title += " · " + note
		}
	}
	out := []string{fitStyled(" "+plain.Foreground(m.theme.Text).Bold(true).Render(title), w, plain)}
	rows := p.pickRows(m, list)
	if len(rows) == 0 {
		out = append(out, fitStyled(" "+muted.Render(none), w, plain))
	}
	onList, onRow := p.picked(m)
	for i, r := range rows {
		bg := plain
		if list == onList && i == onRow {
			bg = bg.Background(m.theme.Selected)
		}
		words := bg.Foreground(m.theme.Muted)
		if r.bright {
			words = bg.Foreground(m.theme.Text)
		}
		end := r.right + " "
		if r.right != "" {
			end = " " + end
		}
		textW := max(w-1-ansi.StringWidth(end), 0)
		text := ansi.Truncate(r.text, textW, "…")
		text += strings.Repeat(" ", textW-ansi.StringWidth(text))
		out = append(out, fitStyled(words.Render(" "+text)+bg.Foreground(m.theme.Muted).Render(end), w, bg))
	}
	for len(out) < room+1 {
		out = append(out, strings.Repeat(" ", w))
	}
	return out
}
