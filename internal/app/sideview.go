package app

// This file is the side view: what an agent shows A beside its own session.
// The server names each tab's view in the tab list and sends its text apart,
// in either order. What the window draws is a third thing, taken from those
// two at the end of an Update (settleSide), as taking it can resize the
// session and that would end a selection or scrolling back. The view never
// takes the keys by itself, and nothing typed in it reaches the session.

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/side"
	"github.com/AaronMachin/inout/internal/side/draw"
	"github.com/AaronMachin/inout/internal/timetext"
)

// sideMark goes before a view's title, and is on the row of a session whose
// view isn't on screen.
const sideMark = "◫ "

// sideState is one tab's side view in this window.
type sideState struct {
	came  *side.View // the last one the server sent, nil once a list says it closed
	shown *side.View // the one the window draws, nil for none

	// in is A having been in it last, not in the session: one over the
	// session stays there with the keys in a column. big is A having made it
	// bigger, to cover the session at every width too. Both end as A goes back
	// to the session or leaves the tab (settleSide).
	in, big bool
	// closing is the Rev of the view A has asked to have closed, 0 for none.
	// One that comes after it is the agent's, with the same title too, as the
	// server's lists may skip the close between them.
	closing int64
	// asked is A having asked to close the view with this title. The agent may
	// refresh it just then, and when it goes after that it can have to wait
	// (sideHeld): the bar says so, once.
	asked bool

	top, across int // the first line and column that show

	// doc is docOf's text ready to lay out: formatted, or as it is when that
	// couldn't be done. While it waits to be (wants), doc is the one before it
	// with the same title, or the text as it is when there's none.
	doc   *draw.Doc
	docOf *side.View
	wants bool

	// lay is layOf's lines, laid out layW wide, and cut the part of them that
	// shows, as cutAs says. Both are kept, as a text can be long and the
	// session under A's hands draws all the time.
	lay   *draw.Layout
	layOf *draw.Doc
	layW  int
	cut   string
	cutAs sideCut
	left  sideLeft
}

// sideCut is what the rows on screen depend on.
type sideCut struct {
	of                *draw.Doc
	w, h, top, across int
}

// sideLeft is where A had scrolled to when the text went from formatted to
// plain or back, and the line that became: if they haven't moved since, the
// next change goes by this, so a text that's refreshed again and again
// doesn't creep.
type sideLeft struct {
	at          int // in the text, in bytes
	top, across int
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
	st.newest(msg.Side.Rev)
}

// newest is a view with rev having come or been listed: one later than A
// asked to close isn't theirs to see go.
func (st *sideState) newest(rev int64) {
	if rev > st.closing {
		st.closing = 0
	}
}

// close notes that A has asked to have the view that's drawn closed. The list
// may name a later one: with the same title the server closes that, and with
// another it stays, so it isn't A's to see go.
func (st *sideState) close(info *protocol.SideInfo) {
	st.closing, st.asked = st.shown.Rev, true
	if info != nil && info.Title == st.shown.Title {
		st.closing = max(st.closing, info.Rev)
	}
}

// sidesListed follows a tab list: a text that came before it is of a view
// that has closed when the list names none, and a tab that has gone takes
// its view with it.
func (m *Model) sidesListed() {
	for id, st := range m.sides {
		if !m.isTab(id) {
			delete(m.sides, id)
		} else if info := m.sideInfo(id); info == nil {
			st.came = nil
		} else {
			st.newest(info.Rev)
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
			st.in, st.big = false, false // coming back to a session shows the session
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
	case !m.listed(was.focused) && was.closing, !drawn && was.side.closing != 0:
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
// the open session's changed. While sideHeld that one waits to open or go, as
// those change the session's size, unless A is who closed it. One in place of
// another doesn't.
func (m *Model) takeSides() bool {
	changed := false
	for id, st := range m.sides {
		goes := st.next(m.sideInfo(id)) == nil
		resizes := (st.shown == nil) != goes
		if id == m.focused && resizes && m.sideHeld() && !(st.closing != 0 && st.came == nil) {
			if goes && st.asked && m.offLive() {
				m.notice, st.asked = "The side view closes once you scroll back down", false
				if m.copy != nil {
					m.notice = "The side view closes once you leave copy mode"
				}
			}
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
		st.top, st.across, st.left = 0, 0, sideLeft{}
		st.doc, st.lay, st.layOf = nil, nil, nil
		st.asked = false
	}
	st.shown = now
	return true
}

// sideHeld reports whether the open session's view waits to open or go: A is
// scrolled back, in copy mode or selecting, has rows of a selection still to
// come, or holds the mouse in the program. Resizing the session would end
// the first three and move what's under the pointer in the last.
func (m *Model) sideHeld() bool {
	return m.offLive() || m.grab != nil || m.pendingCopy != nil || m.progPress != nil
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
	return st.big || !m.sideCanGrow()
}

// mainSplit is where the open session and its view go. With no view the
// session has the whole main area, less the strip's box under it. In a split it
// has its pane, and its view the whole main area once the user goes to it, as with
// no room for both.
func (m *Model) mainSplit() layout.Split {
	main := m.shellLayout().Term
	if m.panes() != nil {
		s := layout.Split{Term: m.paneRect(m.focused)}
		if m.sideCovers() {
			s.Side = main
		}
		return s
	}
	split := layout.Split{Term: main}
	if m.openSide() != nil {
		split = layout.SplitMain(main, m.sideCovers())
	}
	split.Term, _ = m.dockSplit(split.Term)
	return split
}

// sessionArea is the session's size in the window, inside its border:
// tabArea less what its view and the strip take.
func (m *Model) sessionArea() (w, h int) {
	return m.inFrame(m.mainSplit().Term)
}

// sessionOrigin is where the session's top left cell is: at the main area's
// left whatever view is beside it, or in its pane.
func (m *Model) sessionOrigin() (x, y int) {
	if m.panes() == nil {
		return m.tabOrigin()
	}
	r := m.paneRect(m.focused)
	return r.X + 1, r.Y + 1
}

// sessionAreaOf is sessionArea for tab id, which the window may be on the
// way to, with nothing open until it's there.
func (m *Model) sessionAreaOf(id string) (w, h int) {
	main := m.paneRect(id)
	if m.panesWith(id) != nil {
		return m.inFrame(main)
	}
	if st := m.sides[id]; st != nil && st.shown != nil && m.framed() {
		main = layout.SplitMain(main, false).Term
	}
	above, _ := m.dockSplit(main)
	return m.inFrame(above)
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
	if m.sideInfo(tab) == nil {
		return false
	}
	return tab != m.focused || m.openSide() == nil || m.mainSplit().Side.W == 0
}

// inSide reports whether the keys go to the side view: it has focus, with no
// float over it.
func (m *Model) inSide() bool { return m.shell.float == nil && m.shell.focus == BlockSide }

// sideKeeps reports whether a key or paste for the session goes nowhere: its
// view has the keys, or covers it.
func (m *Model) sideKeeps() bool {
	return m.inSide() || m.shell.float == nil && m.sideCovers()
}

// goToSide gives the open session's view the keys, closing any float, or says
// why it can't.
func (m *Model) goToSide() {
	if m.notice = m.noSide(); m.notice == "" {
		m.dropFloats()
		m.Focus(BlockSide)
	}
}

// goToSideOf is goToSide for harness, which a float shows: it goes there in the
// main area first, as that's where its view is drawn.
func (m *Model) goToSideOf(harness string) {
	if m.sideInfo(harness) == nil {
		m.notice = "This harness has no side view"
		return
	}
	m.SelectTab(harness)
	m.Focus(BlockTerminal)
	m.goToSide()
}

// noSide is why A can't go to the open session's view, "" when they can.
func (m *Model) noSide() string {
	st, info := m.sides[m.focused], m.sideInfo(m.focused)
	switch {
	case m.nothingOpen() || info == nil:
		return "This session has no side view"
	case st == nil || st.shown == nil && st.next(info) == nil:
		return "The side view is still on its way"
	case !m.framed():
		return tooSmallFor("the side view")
	}
	return ""
}

// toSide reports whether action a takes A to the open session's view now: its
// own key, or the one for the block to the right.
func (m *Model) toSide(a keys.Action) bool {
	switch a {
	case keys.SideView:
		return m.noSide() == ""
	case keys.FocusRight:
		return m.shell.float == nil && m.blockTowards(dirRight) == BlockSide
	}
	return false
}

// sideKey is the key that goes to the view, as the session's title shows it
// while the view is hidden.
func (m *Model) sideKey() string { return shortPrefixKey(m.keymap.KeyFor(keys.SideView)) }

// sideTitle is the session's title for w cells, in two parts with a space
// between: its own, and the view's while that's hidden, else "". Its own loses
// its repo, then its project, before any of the session's name is cut.
func (m *Model) sideTitle(w int) (head, mark string) {
	tab, ok := m.openTab()
	if !ok {
		return m.frameTitle(), ""
	}
	for parts := m.titleParts(tab); ; parts = parts[1:] {
		title, fits := strings.Join(parts, crumbSep), false
		if m.sideViewHidden(tab.ID) {
			head, mark = withSideMark(title, cleanWhole(tab.Side.Title), m.sideKey(), w)
			fits = head == title
		} else {
			head, fits = title, ansi.StringWidth(title) <= w
		}
		if fits || len(parts) == 1 {
			return head, mark
		}
	}
}

// onSideMark reports whether window cell x, y is on the view's part of the
// session's title, which is a button.
func (m *Model) onSideMark(x, y int) bool {
	t := m.mainSplit().Term
	if !m.framed() || y != t.Y {
		return false
	}
	room := t.W - 2 - ansi.StringWidth(m.unsplitButton(m.focused, t.W-2))
	head, mark, _ := m.frameEdge(room)
	from := t.X + 2 + ansi.StringWidth(head) + 1 // after the corner and a space
	return x >= from && x < min(from+ansi.StringWidth(mark), t.X+1+room)
}

// withSideMark is head, and the mark with title and key to go after it. When
// the two are over w, title is cut first, down to a few letters, then head:
// what says there's a view stays.
func withSideMark(head, title, key string, w int) (cut, mark string) {
	const least = 9
	if key != "" {
		key = " " + key
	}
	room := w - ansi.StringWidth(" "+sideMark+key)
	title = ansi.Truncate(title, max(room-ansi.StringWidth(head), least), "…")
	head = ansi.Truncate(head, max(room-ansi.StringWidth(title), 0), "…")
	return head, sideMark + title + key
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

// sideSync is the most markdown that's formatted as the window draws it, in
// bytes. The slowest text of that size takes under 50 ms. More than that is
// done beside the window (formatSide), as it can take sideWait and over.
const sideSync = 3 << 10

// sideWait is how long formatting a text can take before it's stopped, and the
// text stays plain.
const sideWait = time.Second

// The first line of a text that took longer, and of one that couldn't be
// formatted at all.
const (
	sideSlow   = "Plain text: formatting took too long"
	sideBroken = "Plain text: this couldn't be formatted"
)

// sideFormat is a text being formatted beside the window. There's one at a
// time, and the next starts once it has stopped.
type sideFormat struct{ of *side.View }

// Messages about the text being formatted: what came of it, and that it has
// had its time.
type (
	sideFormatted struct {
		by  *sideFormat
		doc *draw.Doc
		err error // doc is nil
	}
	sideTimeUp struct{ by *sideFormat }
)

// ready has the text to lay out in doc. A long one is plain until it has been
// formatted, or what was there before when that had the same title, so a
// refresh doesn't flicker.
func (st *sideState) ready(m *Model) {
	if st.docOf == st.shown {
		return
	}
	st.docOf = st.shown
	st.wants = st.shown.Format == side.Markdown && len(st.shown.Text) > sideSync
	if !st.wants {
		doc, err := draw.Parse(context.Background(), *st.shown, m.sideStyles())
		st.formatted(m, doc, err)
	} else if st.doc == nil || !st.doc.Formatted() {
		st.doc = draw.Plain(*st.shown, m.sideStyles(), "")
	}
}

// formatted takes what came of formatting the text. With an err it stays plain
// and says why.
func (st *sideState) formatted(m *Model, doc *draw.Doc, err error) {
	note := sideSlow
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		note = sideBroken
		log.Printf("app: couldn't format a side view: %v", err)
	}
	if err != nil {
		doc = draw.Plain(*st.shown, m.sideStyles(), note)
	}
	st.doc, st.wants = doc, false
}

// formatSide starts on the open view's text when it waits to be formatted and
// no other is being done.
func (m *Model) formatSide() tea.Cmd {
	st := m.openSide()
	if st == nil || m.sideFormat != nil {
		return nil
	}
	st.ready(m)
	if !st.wants {
		return nil
	}
	by, styles, format := &sideFormat{of: st.shown}, m.sideStyles(), m.formatView
	m.sideFormat = by
	return tea.Batch(
		func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), sideWait)
			defer cancel()
			doc, err := format(ctx, *by.of, styles)
			return sideFormatted{by, doc, err}
		},
		tea.Tick(sideWait, func(time.Time) tea.Msg { return sideTimeUp{by} }),
	)
}

// sideDone takes what came of formatting a text, unless that was too late or
// the view has gone. The next one can start now.
func (m *Model) sideDone(msg sideFormatted) {
	m.sideFormat = nil
	for _, st := range m.sides {
		if st.wants && st.docOf == msg.by.of && st.shown == msg.by.of {
			st.formatted(m, msg.doc, msg.err)
		}
	}
}

// sideLate leaves the text being formatted plain for good, and says so in it.
func (m *Model) sideLate(msg sideTimeUp) {
	if m.sideFormat != msg.by {
		return // it was done in time
	}
	for _, st := range m.sides {
		if st.wants && st.docOf == msg.by.of && st.shown == msg.by.of {
			st.formatted(m, nil, context.DeadlineExceeded)
		}
	}
}

// fit lays the text out for w×h cells, and brings the place in it back inside
// one that has become shorter or narrower.
func (st *sideState) fit(m *Model, w, h int) {
	st.ready(m)
	if st.layOf != st.doc || st.layW != w {
		was, wasOf := st.lay, st.layOf
		st.lay, st.layOf, st.layW = st.doc.Lay(w), st.doc, w
		if was != nil && wasOf != st.doc && !(wasOf.Formatted() && st.doc.Formatted()) {
			st.refind(was, wasOf.Formatted())
			st.clamp(w, h)
			st.left.top = st.top
		}
	}
	st.clamp(w, h)
}

// clamp brings the place back inside the text.
func (st *sideState) clamp(w, h int) {
	st.top = max(min(st.top, len(st.lay.Lines)-h), 0)
	st.across = max(min(st.across, st.lay.Wide-w), 0)
}

// refind keeps A on what they were reading as the lines change from was,
// formatted or plain, to the other. Those are different lines, so it goes by
// where in the text they're from. Plain text has no sideways to go, so how far
// A was in the formatted one is kept for when it's back.
func (st *sideState) refind(was *draw.Layout, formatted bool) {
	if st.top != st.left.top {
		st.left.at = was.Place(st.top)
	}
	if formatted {
		st.left.across = st.across
	}
	st.top, st.across = st.lay.Line(st.left.at), st.left.across
}

// rows is the part of the view that shows, w×h cells.
func (st *sideState) rows(m *Model, w, h int) string {
	st.fit(m, w, h)
	as := sideCut{of: st.doc, w: w, h: h, top: st.top, across: st.across}
	if st.cutAs != as {
		var rows []string
		for _, l := range st.lay.Lines[st.top:min(st.top+h, len(st.lay.Lines))] {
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
	line, across = draw.Near(line, across, w)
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

// sideText is the size of the open view's text on screen, inside its border
// and the cell either side (View). It's under 1 when the view isn't on screen.
func (m *Model) sideText() (w, h int) {
	r := m.mainSplit().Side
	return r.W - 4, r.H - 2
}

// sideStep is how many columns h and l move.
const sideStep = 4

// sideMost is more lines or steps than a view's text can have: a count typed
// is cut to it, so it can't overflow.
const sideMost = 1 << 20

// moveSide moves down rows and right columns through the open view's text, as
// far as it goes.
func (m *Model) moveSide(down, right int) {
	st := m.openSide()
	w, h := m.sideText()
	if st == nil || w < 1 || h < 1 {
		return
	}
	st.fit(m, w, h) // so it moves from what A sees
	st.top += down
	st.across += right
	st.fit(m, w, h)
}

// sideCanGrow reports whether there's room for the view beside the session,
// so that making it bigger or smaller changes something. In a split there never
// is.
func (m *Model) sideCanGrow() bool {
	return m.panes() == nil && layout.SplitMain(m.shellLayout().Term, false).Beside
}

// growSide makes the open view fill the main area, or go back beside the
// session. With no room there it fills it already.
func (m *Model) growSide() {
	if st := m.openSide(); st != nil && m.sideCanGrow() {
		st.big = !st.big
	}
}

// askCloseSide asks before closing the open view. It's about the one A sees
// now: by the time they answer it may have gone, and the server leaves one
// with another title alone. One that has gone already and was waiting for the
// session (sideHeld) needn't wait any more.
func (m *Model) askCloseSide() {
	st, tab := m.openSide(), m.focused
	if st == nil {
		return
	}
	title := st.shown.Title
	m.ask(`Close "`+cleanWhole(title)+`"?`, "The agent can open it again.", "close", "keep it", func() tea.Cmd {
		if m.sideInfo(tab) != nil {
			m.send(protocol.Message{Type: protocol.TypeSideClose, Tab: tab, Title: title})
		} else if st := m.sides[tab]; st != nil && st.shown != nil {
			st.close(nil)
		}
		return nil
	})
}

// sideBlock is the view as a block. It takes every key and paste, so none
// goes on to the session, nor does what it does in a list.
type sideBlock struct{ emptyBlock }

func (sideBlock) Title(m *Model) (left, right string) {
	st := m.openSide()
	if st == nil {
		return "", ""
	}
	at := timetext.Time(st.shown.At.In(m.now().Location()))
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

// Key has the moves, with counts, and z. They come before listKey's own, which
// has 1-9 as rows to go to, z as the start of za, and h and l going to the
// block beside. The other keys are Do's.
func (sideBlock) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	if k.String() == "z" {
		m.nav.Reset()
		m.growSide()
		return true, nil
	}
	move, n, ok := m.nav.Feed(k.String())
	if !ok {
		return m.nav.Pending(), nil
	}
	n = min(n, sideMost)
	_, h := m.sideText()
	half := max(h/2, 1)
	switch move {
	case keys.Down:
		m.moveSide(n, 0)
	case keys.Up:
		m.moveSide(-n, 0)
	case keys.HalfPageDown:
		m.moveSide(half*n, 0)
	case keys.HalfPageUp:
		m.moveSide(-half*n, 0)
	case keys.Top:
		m.moveSide(-sideMost, 0)
	case keys.Bottom:
		m.moveSide(sideMost, 0)
	case keys.Left:
		m.moveSide(0, -sideStep*n)
	case keys.Right:
		m.moveSide(0, sideStep*n)
	default:
		return false, nil
	}
	return true, nil
}

// Do is going back and closing. Any other list key has no meaning here and is
// dropped.
func (sideBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) {
	switch a {
	case keys.ListBack:
		m.typedAway() // listKey has it as typing, which a view that goes now would stop
		m.Focus(BlockTerminal)
	case keys.CloseTab:
		m.askCloseSide()
	}
	return true, nil
}

func (sideBlock) Wheel(m *Model, delta int) { m.moveSide(delta, 0) }

// Hints are the bottom bar's buttons while the view has focus, the way back
// last, as a narrow bar keeps that. Left and right are one each, as there's no
// wheel for them, and show when the text is wider than the view.
func (sideBlock) Hints(m *Model) []Hint {
	st := m.openSide()
	w, h := m.sideText()
	if st == nil || w < 1 || h < 1 {
		return nil
	}
	st.fit(m, w, h)
	hints := []Hint{
		{Key: m.dropMoves(), Label: "scroll"}, {Key: "x", Label: "close", Press: "x"},
	}
	if m.sideCanGrow() {
		label := "bigger"
		if st.big {
			label = "smaller"
		}
		hints = append(hints, Hint{Key: "z", Label: label, Press: "z"})
	}
	if st.lay.Wide > w {
		left, right := "h", "l"
		if !m.set.Vim {
			left, right = "←", "→"
		}
		hints = append(hints, Hint{Key: left, Label: "left", Press: "left"}, Hint{Key: right, Label: "right", Press: "right"})
	}
	return append(hints, Hint{Key: "esc", Label: "back", Press: "esc"})
}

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
