package app

// This file is scrolling back: the wheel, the rows of history the window
// holds to draw a scrolled-back view, and asking the server for them.
//
// Rows are named by line number: the lines that have dropped off the top of
// the tab's history plus the index from the oldest line held. A line keeps
// its number as more output comes, even once the history is full.

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// scrollback is where the window's view of a tab sits when it is off the live
// screen, and the history rows it holds to draw that: at most two screens of
// them, around the rows in view. m.scroll is the focused terminal's, and
// m.parked has those of the other panes of a split.
type scrollback struct {
	tab string
	on  bool // the view is off the live screen (scrolled back, or copy mode)
	top int  // the line number at the top of the view, while on
	// w and h are the size its program had: at another it draws again.
	w, h int

	styled map[int]string             // history rows to draw, by line number
	plain  map[int]protocol.PlainLine // the same rows as text (copy mode)
	asked  map[int]bool               // styled rows asked for and not yet come
	askedT map[int]bool               // plain rows asked for and not yet come
	spans  map[string]span            // requests not yet answered, by id
}

// span is the rows one history request asked for.
type span struct {
	from, to int
	plain    bool
}

func newScrollback(tab string) scrollback {
	return scrollback{
		tab:    tab,
		styled: map[int]string{}, plain: map[int]protocol.PlainLine{},
		asked: map[int]bool{}, askedT: map[int]bool{}, spans: map[string]span{},
	}
}

// scrollFrom takes the focused terminal's view off the live screen, with line
// top at its top.
func (m *Model) scrollFrom(top int) {
	m.scroll = newScrollback(m.termID())
	m.scroll.on, m.scroll.top = true, top
	m.scroll.w, m.scroll.h = m.programSize(m.termArea())
}

// programSize is the size of a program drawn in w by h cells: less the gutter
// with lineNumbers "always".
func (m *Model) programSize(w, h int) (int, int) { return w - m.shrinkFor(w, h), h }

// scrolledBack reports whether the view is off the live screen, not counting copy mode.
func (m *Model) scrolledBack() bool { return m.copy == nil && m.scroll.on }

// offLive reports whether the view is scrolled back or in copy mode.
func (m *Model) offLive() bool { return m.copy != nil || m.scroll.on }

// toLive puts the view back on the live screen and lets go of the history rows.
func (m *Model) toLive() { m.scroll = newScrollback("") }

// gens is each tab's and float's Gen, by id.
func gens(lists ...[]protocol.TabInfo) map[string]int {
	out := map[string]int{}
	for _, list := range lists {
		for _, t := range list {
			out[t.ID] = t.Gen
		}
	}
	return out
}

// reattached lets go of what the window holds by line number for a tab the
// server attached to a new terminal (its Gen moved on from old's): the
// history was rebuilt, so the numbers no longer name the same lines. A view
// of that tab off the live screen, scrolled back or in copy mode, returns
// to live. Other tabs' views stay where they are.
func (m *Model) reattached(old map[string]int) {
	for _, t := range append(slices.Clone(m.allTabs), m.floats...) {
		if gen, ok := old[t.ID]; !ok || gen == t.Gen {
			continue
		}
		delete(m.parked, t.ID)
		if (m.scroll.on && m.scroll.tab == t.ID) || (m.copy != nil && m.termID() == t.ID) {
			m.leaveCopy()
		}
		if m.pendingCopy != nil && m.pendingCopy.tab == t.ID {
			m.pendingCopy = nil
		}
	}
}

// screenTop is the line number of the first screen row drawn: copy mode's
// frozen screen, or the live one.
func (m *Model) screenTop() int {
	if m.copy != nil {
		return m.copy.base
	}
	if s := m.screens[m.termID()]; s != nil {
		return s.top()
	}
	return 0
}

// oldest is the line number of the oldest line the tab still holds.
func (m *Model) oldest() int {
	if s := m.screens[m.termID()]; s != nil {
		return s.dropped
	}
	return 0
}

// floor is the highest the view and copy mode's cursor can go: the oldest
// line the tab holds, or in copy mode the frozen screen's first row when
// that is older. The window keeps the frozen rows itself, so a program that
// clears its scrollback (CSI 3 J) drops lines the server no longer has but
// copy mode still shows.
func (m *Model) floor() int {
	if m.copy != nil && m.copy.past != nil {
		return m.copy.base // the history above isn't from then
	}
	if m.copy != nil {
		return min(m.oldest(), m.copy.base)
	}
	return m.oldest()
}

// viewTop is the line number at the top of the view.
func (m *Model) viewTop() int {
	if m.scroll.on {
		return m.scroll.top
	}
	return m.screenTop()
}

// wheel handles a wheel notch: the program gets it when it asks for the
// wheel, else the window scrolls its own view.
func (m *Model) wheel(msg tea.MouseWheelMsg) {
	id := m.termID()
	if id == "" || m.nothingOpenTerm() || m.link != linkUp || (m.mode != modeTab && m.mode != modeCopy) {
		return
	}
	up := msg.Button == tea.MouseWheelUp
	if !up && msg.Button != tea.MouseWheelDown {
		return
	}
	if s := m.screens[m.termID()]; !m.offLive() && s != nil && s.wantsWheel {
		ox, oy := m.termOrigin()
		x, y := max(msg.X-ox-m.gutter, 0), max(msg.Y-oy, 0)
		m.send(protocol.Message{Type: protocol.TypeWheel, Tab: id, Up: up, X: x, Y: y, Mod: int(msg.Mod)})
		return
	}
	if up {
		m.scrollBy(wheelstep.Lines())
	} else {
		m.scrollBy(-wheelstep.Lines())
	}
}

// scrollBy moves the view n lines further back (n < 0 towards the live
// screen). In copy mode the cursor stays in view.
func (m *Model) scrollBy(n int) {
	s := m.screens[m.termID()]
	if s == nil || m.rewindWheel(n) {
		return
	}
	sb := &m.scroll
	if !sb.on {
		m.scrollFrom(m.screenTop())
	}
	sb.top = max(sb.top-n, m.floor())
	if m.copy != nil {
		sb.top = min(sb.top, m.copy.base)
		m.copy.keepInView(m)
	} else if sb.top >= s.top() {
		m.toLive()
		return
	}
	m.fetch()
}

// screenChanged keeps a view that is off the live screen where it is when
// a screen for the focused tab comes: the rows under it don't move, history
// that has dropped off is let go, and lines that have scrolled into history
// below the view's top are asked for.
func (m *Model) screenChanged() {
	if !m.scroll.on {
		return
	}
	if m.copy != nil && m.copy.past != nil {
		m.copy.past.gone = true
	}
	floor := m.floor()
	m.scroll.top = max(m.scroll.top, floor)
	if m.copy != nil {
		m.copy.cur.row = max(m.copy.cur.row, floor)
		m.copy.anchor.row = max(m.copy.anchor.row, floor)
	}
	m.fetch()
}

// window is the rows the window holds around the view sb: half a screen
// either side of it.
func (m *Model) window(sb *scrollback) (lo, hi int) {
	h := sb.h
	if sb == &m.scroll {
		_, h = m.termArea()
	}
	return sb.top - h/2, sb.top + h + h/2
}

// histRows is the history rows of sb's tab: from the oldest it holds up to the
// first on its screen, the frozen one in copy mode.
func (m *Model) histRows(sb *scrollback) (from, to int) {
	if sb == &m.scroll {
		return max(m.oldest(), min(m.floor(), m.screenTop())), m.screenTop()
	}
	if s := m.screens[sb.tab]; s != nil {
		return s.dropped, s.top()
	}
	return 0, 0
}

// fetch is fetchFor the focused terminal's view.
func (m *Model) fetch() { m.fetchFor(&m.scroll) }

// fetchFor asks for the history rows the view sb needs that the window doesn't
// hold, and lets go of those it no longer needs.
func (m *Model) fetchFor(sb *scrollback) {
	if !sb.on {
		return
	}
	lo, hi := m.window(sb)
	for i := range sb.styled {
		if i < lo || i >= hi {
			delete(sb.styled, i)
		}
	}
	for i := range sb.plain {
		if i < lo || i >= hi {
			delete(sb.plain, i)
		}
	}
	from, to := m.histRows(sb)
	lo, hi = max(lo, from), min(hi, to)
	m.askMissing(sb, lo, hi, false)
	if m.copy != nil && sb == &m.scroll {
		m.askMissing(sb, lo, hi, true)
	}
}

// askMissing asks for the rows in [lo, hi) that sb neither holds nor has asked for.
func (m *Model) askMissing(sb *scrollback, lo, hi int, plain bool) {
	have, asked := func(i int) bool { _, ok := sb.styled[i]; return ok }, sb.asked
	if plain {
		have, asked = func(i int) bool { _, ok := sb.plain[i]; return ok }, sb.askedT
	}
	first, last := -1, -1
	for i := lo; i < hi; i++ {
		if !have(i) && !asked[i] {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return
	}
	for i := first; i <= last; i++ {
		asked[i] = true
	}
	m.reqSeq++
	id := "scroll-" + strconv.Itoa(m.reqSeq)
	sb.spans[id] = span{from: first, to: last + 1, plain: plain}
	m.send(protocol.Message{Type: protocol.TypeHistory, ID: id, Tab: sb.tab, From: first, Count: last + 1 - first, Plain: plain})
}

// historyReply takes the server's answer to a history request.
func (m *Model) historyReply(msg protocol.Message) {
	switch {
	case strings.HasPrefix(msg.ID, snapAsk):
		m.snapReply(msg)
		return
	case m.pendingCopy != nil && msg.ID == m.pendingCopy.id:
		m.finishCopy(msg)
		return
	case m.find != nil && msg.ID == m.find.id:
		m.searchReply(msg)
		return
	}
	sb := m.askedBy(msg.ID)
	if sb == nil || msg.Tab != sb.tab {
		return
	}
	sp := sb.spans[msg.ID]
	sb.dropSpan(msg.ID)
	lo, hi := m.window(sb)
	_, live := m.histRows(sb)
	hi = min(hi, live)
	keep := func(row int) bool { return row >= lo && row < hi }
	if sp.plain {
		for i, l := range msg.PlainLines {
			if row := msg.From + i; keep(row) {
				sb.plain[row] = l
			}
		}
		return
	}
	for row, l := range msg.Lines {
		if keep(row) {
			sb.styled[row] = l
		}
	}
}

// askedBy is the view that asked for history with request id, nil for none.
func (m *Model) askedBy(id string) *scrollback {
	if _, ok := m.scroll.spans[id]; ok {
		return &m.scroll
	}
	for _, sb := range m.parked {
		if _, ok := sb.spans[id]; ok {
			return sb
		}
	}
	return nil
}

// dropSpan forgets request id: its rows may be asked for again.
func (sb *scrollback) dropSpan(id string) {
	sp := sb.spans[id]
	delete(sb.spans, id)
	for i := sp.from; i < sp.to; i++ {
		if sp.plain {
			delete(sb.askedT, i)
		} else {
			delete(sb.asked, i)
		}
	}
}

// historyFailed drops a request the server couldn't answer.
func (m *Model) historyFailed(id string) {
	switch {
	case m.pendingCopy != nil && id == m.pendingCopy.id:
		m.pendingCopy = nil
	case m.find != nil && id == m.find.id:
		m.find = nil
	default:
		if sb := m.askedBy(id); sb != nil {
			sb.dropSpan(id)
		}
	}
}

// tabRows is the styled rows to draw in the tab area: the live screen, or
// the scrolled-back view, or copy mode's frozen view with its selection,
// panned sideways to keep copy mode's cursor in view.
func (m *Model) tabRows(tabH int) []string {
	if m.grab != nil {
		return m.grab.rows[:min(tabH, len(m.grab.rows))]
	}
	s := m.screens[m.termID()]
	if !m.offLive() {
		if s == nil {
			return nil
		}
		return s.lines[:min(tabH, len(s.lines))]
	}
	if m.copy == nil {
		return m.scroll.rows(s, tabH)
	}
	top, base := m.viewTop(), m.screenTop()
	rows := make([]string, tabH)
	for y := range rows {
		line := top + y
		switch {
		case line < base:
			rows[y] = m.scroll.styled[line]
		case line-base < len(m.copy.snapshot):
			rows[y] = m.copy.snapshot[line-base]
		}
		rows[y] = m.copy.highlight(line, rows[y], m.theme)
		if m.copy.pan > 0 {
			rows[y] = ansi.TruncateLeft(rows[y], m.copy.pan, "")
		}
	}
	return rows
}

// rows is the h styled rows of the scrolled-back view: history, then what
// shows of the live screen s.
func (sb *scrollback) rows(s *screen, h int) []string {
	rows, live := make([]string, h), 0
	if s != nil {
		live = s.top()
	}
	for y := range rows {
		line := sb.top + y
		if line < live {
			rows[y] = sb.styled[line]
		} else if s != nil && line-live < len(s.lines) {
			rows[y] = s.lines[line-live]
		}
	}
	return rows
}

// scrolledText is how far the view is scrolled back, as the bottom bar says it.
func (m *Model) scrolledText() string { return "↑ " + m.linesBack() }

// linesBack is how far back the view is: "12 lines back".
func (m *Model) linesBack() string { return linesBack(m.screenTop() - m.viewTop()) }

func linesBack(back int) string {
	unit := "lines"
	if back == 1 {
		unit = "line"
	}
	return strconv.Itoa(back) + " " + unit + " back"
}

// promptsOf is the lines where A's prompts start in tab or float id, as the
// server last sent them.
func (m *Model) promptsOf(id string) []int {
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.floats} {
		for _, t := range list {
			if t.ID == id {
				return t.Prompts
			}
		}
	}
	return nil
}

// promptFrom is the prompt line before from ([) or after it (]) that the
// tab still holds and that isn't past last, and whether there is one.
func (m *Model) promptFrom(from, last int, back bool) (int, bool) {
	floor, found, best := m.floor(), false, 0
	for _, p := range m.promptsOf(m.termID()) {
		if p < floor || p > last {
			continue // dropped off the history, or not there yet
		}
		if back && p < from && (!found || p > best) || !back && p > from && (!found || p < best) {
			found, best = true, p
		}
	}
	return best, found
}

// jumpPrompt goes to the previous ([, back) or next prompt line. Copy mode
// moves its cursor there. Scrolled back, the view's top row goes there,
// and a next prompt on the live screen, or none after the view, is the live
// screen.
func (m *Model) jumpPrompt(back bool) {
	if c := m.copy; c != nil {
		if line, ok := m.promptFrom(c.cur.row, m.lastRow(), back); ok {
			c.cur = pos{line, 0}
			m.showCursor()
			m.fetch()
		}
		return
	}
	s := m.screens[m.termID()]
	if s == nil || !m.scroll.on {
		return
	}
	line, ok := m.promptFrom(m.scroll.top, s.top()+len(s.lines)-1, back)
	switch {
	case !ok && back:
		return
	case !ok || line >= s.top():
		m.toLive()
		return
	}
	m.scroll.top = line
	m.fetch()
}
