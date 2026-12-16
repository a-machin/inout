package app

// This file is the side view: what an agent shows A beside its own session.
// The server names each tab's view in the tab list and sends its text apart,
// in either order. What the window draws is a third thing, taken from those
// two at the end of an Update (settleSide), as taking it can resize the
// session and that would end a selection or scrolling back. The view never
// takes the keys by itself, and nothing typed in it reaches the session.

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/side"
	"github.com/AaronMachin/inout/internal/side/draw"
)

// sideMark goes before a view's title.
const sideMark = "◫ "

// sideState is one tab's side view in this window.
type sideState struct {
	came  *side.View // the last one the server sent, nil once a list says it closed
	shown *side.View // the one the window draws, nil for none

	big bool // A has made it bigger: it covers the main area at every width
	// in is A having been in it last, not in the session: it still covers
	// the session with the keys in a column, until A leaves the tab.
	in      bool
	closing bool // A has asked to have the one that's drawn closed

	top, across int // the first line and column that show

	// lines is linesOf's text drawn linesW wide, and cut the part of it that
	// shows, as cutAs says. Both are kept, as a text can be long and the
	// session under A's hands draws all the time.
	lines   []string
	linesOf *side.View
	linesW  int
	cut     string
	cutAs   sideCut
}

// sideCut is what the rows on screen depend on.
type sideCut struct {
	of                *side.View
	w, h, top, across int
}

// sideInfo is what the tab list says of tab id's view, nil for none.
func (m *Model) sideInfo(id string) *protocol.SideInfo {
	if i := tabIndex(m.allTabs, id); i >= 0 {
		return m.allTabs[i].Side
	}
	return nil
}

// next is the view to draw by what has come so far, info being the tab
// list's word on it: the newest text, but not before the list names it.
func (st *sideState) next(info *protocol.SideInfo) *side.View {
	switch {
	case info == nil || st.came == nil:
		return nil
	case st.came.Rev > info.Rev:
		return st.shown
	}
	return st.came
}

// sideArrived is a view's text from the server.
func (m *Model) sideArrived(msg protocol.Message) {
	if msg.Side == nil {
		return
	}
	st := m.sides[msg.Tab]
	if st == nil {
		st = &sideState{}
		m.sides[msg.Tab] = st
	}
	st.came = msg.Side
}

// sidesListed follows a tab list: a text that came before it is of a view
// that has closed when the list names none, and a tab that has gone takes
// its view with it.
func (m *Model) sidesListed() {
	for id, st := range m.sides {
		if !m.isTab(id) {
			delete(m.sides, id)
		} else if m.sideInfo(id) == nil {
			st.came = nil
		}
	}
}

// settleSide is the end of every Update: the window draws what has come,
// tells the server the session's new size, and the keys leave a view that
// isn't there any more.
func (m *Model) settleSide() {
	if m.takeSides() {
		m.syncShow()
	}
	if m.shell.focus == BlockSide && (m.shell.sideTab != m.focused || !m.focusable(BlockSide)) {
		m.Focus(BlockTerminal)
	}
	if m.shell.back == BlockSide && m.shell.focus != BlockSide {
		m.shell.back = BlockTerminal // nor do they go back to it when a float closes
	}
	for id, st := range m.sides {
		if id != m.focused || m.shell.focus == BlockTerminal {
			st.in = false // coming back to a session shows the session
		}
	}
}

// sideGone follows settleSide, was being where the keys were before the
// message: a view that went by itself while A was typing in it, or that the
// server took the window off, stops their typing, as keysGone does for a
// session. The rest of it would go to the session that has the keys now.
// What A does themselves has ended their typing already (typedAway).
func (m *Model) sideGone(was keysAt) {
	if was.side == nil || m.shell.focus != BlockTerminal || m.shell.float != nil || !m.stoppedAt.IsZero() || !m.midTyping() {
		return
	}
	st := m.sides[was.focused]
	drawn := st != nil && st.shown != nil
	why := "The side view closed"
	switch {
	case !m.listed(was.focused) && was.closing, !drawn && was.side.closing:
		return // A closed it, or its session
	case !m.listed(was.focused):
		why = was.name + " ended"
	case m.focused != was.focused:
		why = m.wentOn()
	case drawn:
		return // it's still there, but the window has no room for a border
	}
	if m.notice != "" && m.notice != was.notice {
		why = m.notice // what took it away has said already
	}
	m.stopTyping(why)
}

// takeSides has the window draw each tab's newest view, and reports whether
// the open session's changed. That one waits while sideHeld.
func (m *Model) takeSides() bool {
	changed := false
	for id, st := range m.sides {
		if id == m.focused && m.sideHeld() {
			continue
		}
		if m.takeSide(id, st) && id == m.focused {
			changed = true
		}
	}
	return changed
}

// takeSide is takeSides for one tab. The same title keeps A's place in the
// text, as it's the same thing refreshed, and a new one starts at the top.
func (m *Model) takeSide(id string, st *sideState) bool {
	was, now := st.shown, st.next(m.sideInfo(id))
	switch {
	case now == nil && st.came == nil:
		delete(m.sides, id)
		return was != nil
	case now == nil:
		m.sides[id] = &sideState{came: st.came}
		return was != nil
	case was != nil && was.Rev == now.Rev:
		return false
	case was == nil || was.Title != now.Title:
		st.top, st.across = 0, 0
	}
	st.shown, st.closing = now, false
	return true
}

// sideHeld reports whether a change to the open session's view waits: A is
// scrolled back, in copy mode or selecting, has rows of a selection still to
// come, or holds the mouse in the program. Resizing the session would end
// the first three and move what's under the pointer in the last.
func (m *Model) sideHeld() bool {
	return m.offLive() || m.pendingCopy != nil || m.progPress != nil
}

// openSide is the open session's view as the window draws it, nil for none.
// A main area with no room for a border has no room for one either.
func (m *Model) openSide() *sideState {
	st := m.sides[m.focused]
	if st == nil || st.shown == nil || !m.framed() || m.nothingOpen() {
		return nil
	}
	return st
}

// sideCovers reports whether the view is over the session: A made it bigger,
// or there's no room for both, and they're in it or went from it to a
// column. With the keys in the terminal the session always shows.
func (m *Model) sideCovers() bool {
	st := m.openSide()
	if st == nil {
		return false
	}
	switch m.shell.focus {
	case BlockTerminal:
		return false
	case BlockSide:
		if m.shell.sideTab != m.focused {
			return false // the window has just left the one with the keys
		}
	default:
		if !st.in {
			return false
		}
	}
	return st.big || !layout.SplitMain(m.shellLayout().Term, false).Beside
}

// mainSplit is where the open session and its view go. With no view the
// session has the whole main area.
func (m *Model) mainSplit() layout.Split {
	main := m.shellLayout().Term
	if m.openSide() == nil {
		return layout.Split{Term: main}
	}
	return layout.SplitMain(main, m.sideCovers())
}

// sessionArea is the session's size in the window, inside its border:
// tabArea less what its view takes.
func (m *Model) sessionArea() (w, h int) { return m.inFrame(m.mainSplit().Term) }

// sessionOrigin is where the session's top left cell is. It's at the main
// area's left whatever is beside it.
func (m *Model) sessionOrigin() (x, y int) { return m.tabOrigin() }

// sessionAreaOf is sessionArea for tab id, which the window may be on the
// way to, with nothing open until it's there.
func (m *Model) sessionAreaOf(id string) (w, h int) {
	main := m.shellLayout().Term
	if st := m.sides[id]; st == nil || st.shown == nil || !m.framed() {
		return m.inFrame(main)
	}
	return m.inFrame(layout.SplitMain(main, false).Term)
}

// inFrame is the size inside r's border, when blocks there have one.
func (m *Model) inFrame(r Rect) (w, h int) {
	if m.framed() {
		return max(r.W-2, 1), max(r.H-2, 1)
	}
	return max(r.W, 1), max(r.H, 1)
}

// sideViewHidden reports whether tab has a side view that isn't on screen:
// it has no room, it waits for A to be done (sideHeld), or the tab isn't
// the open one.
func (m *Model) sideViewHidden(tab string) bool {
	info := m.sideInfo(tab)
	if info == nil {
		return false
	}
	st := m.openSide()
	if tab != m.focused || st == nil || m.mainSplit().Side.W == 0 {
		return true
	}
	next := st.next(info)
	return next != nil && next.Title != st.shown.Title
}

// sideKeeps reports whether a key or paste for the session goes nowhere: its
// view has the keys, or covers it.
func (m *Model) sideKeeps() bool {
	return m.shell.float == nil && (m.shell.focus == BlockSide || m.sideCovers())
}

// sideKey is the prefix key that goes to the view, as a title shows it, ""
// until there is one.
func (m *Model) sideKey() string { return "" }

// sideTitle is the session's title w cells wide at most, with the view's
// after it while that's hidden.
func (m *Model) sideTitle(title string, w int) string {
	tab, ok := m.openTab()
	if !ok || !m.sideViewHidden(tab.ID) {
		return title
	}
	return withSideMark(title, cleanWhole(tab.Side.Title), m.sideKey(), w)
}

// withSideMark is head, then the mark, title and key. When that's over w,
// title is cut first, down to a few letters, then head: what says there's a
// view stays.
func withSideMark(head, title, key string, w int) string {
	const least = 9
	if key != "" {
		key = " " + key
	}
	room := w - ansi.StringWidth(" "+sideMark+key)
	title = ansi.Truncate(title, max(room-ansi.StringWidth(head), least), "…")
	head = ansi.Truncate(head, max(room-ansi.StringWidth(title), 0), "…")
	return head + " " + sideMark + title + key
}

// sideLayer is layers with the open session's view over them, where it has a
// place.
func (m *Model) sideLayer(layers []*lipgloss.Layer) []*lipgloss.Layer {
	r := m.mainSplit().Side
	if box := m.drawBlock(m.shell.side, r, m.shell.focus == BlockSide); box != "" {
		layers = append(layers, lipgloss.NewLayer(box).X(r.X).Y(r.Y))
	}
	return layers
}

// rows is the part of the view that shows, w×h cells. The place in it is
// brought back inside a text that has become shorter.
func (st *sideState) rows(m *Model, w, h int) string {
	if st.linesOf != st.shown || st.linesW != w {
		st.lines = draw.Lines(*st.shown, w, m.sideStyles())
		st.linesOf, st.linesW = st.shown, w
	}
	st.top = max(min(st.top, len(st.lines)-h), 0)
	as := sideCut{of: st.shown, w: w, h: h, top: st.top, across: st.across}
	if st.cutAs != as {
		var rows []string
		for _, l := range st.lines[st.top:min(st.top+h, len(st.lines))] {
			rows = append(rows, sideRow(l, st.across, w))
		}
		st.cut, st.cutAs = strings.Join(rows, "\n"), as
	}
	return st.cut
}

// sideRow is the w cells of line from column across, with … at the right
// when there's more. A wide character half off the left is a space, so what
// follows it stays in its column.
func sideRow(line string, across, w int) string {
	total := ansi.StringWidth(line)
	if across >= total {
		return ""
	}
	row := ansi.Cut(line, across, total)
	if ansi.StringWidth(row) > total-across { // it keeps the character whole
		row = " " + ansi.Cut(line, across+1, total)
	}
	return ansi.Truncate(row, w, "…")
}

// sideStyles are the view's, in greys only: InOut's colours mean things, and
// nothing an agent shows may pass for one.
func (m *Model) sideStyles() draw.Styles {
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	return draw.Styles{
		Text: text, Muted: lipgloss.NewStyle().Foreground(m.theme.Muted),
		Heading: text.Bold(true), Code: text.Background(m.theme.Raised),
	}
}

// sideBlock is the view as a block: drawn, and somewhere for the keys to be.
// It takes every key and paste, so none goes on to the session.
type sideBlock struct{ emptyBlock }

func (sideBlock) Title(m *Model) (left, right string) {
	st := m.openSide()
	if st == nil {
		return "", ""
	}
	at := st.shown.At.In(m.now().Location()).Format("15:04")
	return sideEdge(cleanWhole(st.shown.Title), at, m.mainSplit().Side.W-2)
}

// sideEdge is the two ends of the view's top edge, w cells between its
// corners: its title, and when it's from, at. That's how A knows it's old,
// so the title is cut to leave room for it. With under ten cells left for a
// title that needs more, the time goes alone, and then not at all.
func sideEdge(title, at string, w int) (left, right string) {
	const least = 10
	for _, right := range []string{"from the agent, " + at, at} {
		// edgeTitle's spaces and one cell of edge take five.
		room := w - 5 - ansi.StringWidth(sideMark+right)
		if room >= min(least, ansi.StringWidth(title)) {
			return sideMark + ansi.Truncate(title, room, "…"), right
		}
	}
	return sideMark + title, ""
}

func (sideBlock) Rows(m *Model, w, avail int) int { return 0 }

func (sideBlock) View(m *Model, w, h int, focused bool) string {
	st := m.openSide()
	if st == nil || w < 3 || h < 1 {
		return ""
	}
	// A cell either side of the text, as it's read and not typed in.
	return " " + strings.ReplaceAll(st.rows(m, w-2, h), "\n", "\n ")
}

func (sideBlock) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd)   { return true, nil }
func (sideBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) { return true, nil }
func (sideBlock) Hints(m *Model) []Hint                             { return nil }

// Paste drops what's pasted, which is still A typing here.
func (sideBlock) Paste(m *Model, text string) bool {
	m.nowTyping("")
	return true
}

// Focusable is whether the window draws a view or could: one that waits for
// A (sideHeld) can have the keys, as going to it is their own doing.
func (sideBlock) Focusable(m *Model) bool {
	st := m.sides[m.focused]
	return st != nil && m.framed() && !m.nothingOpen() && (st.shown != nil || st.next(m.sideInfo(m.focused)) != nil)
}

// Focused is A going to the view, so one that was waiting shows at once.
func (sideBlock) Focused(m *Model, from BlockID) {
	st := m.sides[m.focused]
	m.shell.sideTab, st.in = m.focused, true
	if st.shown == nil && m.takeSide(m.focused, st) {
		m.syncShow()
	}
}
