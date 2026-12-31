package pane

import (
	"fmt"
	"slices"
)

// How an open decision scrolls in the strip when InOut can't give it all the
// rows it asks for. j and k take the scrolling with them, going through an
// option taller than the room before the next, and the wheel scrolls on its
// own. The title and what it takes to answer stay on top.

// headRow is the name of the title's rows and the note's.
const headRow = "head"

// stripView is what the scrolling last followed: when any of it changes, the
// selected option comes back into view.
type stripView struct {
	ring              string
	room, width, rows int
	line              int // the cursor's, in an edit's text
}

// scrollPane is a question's rows with room for them: head stays, and body
// scrolls in rows.
type scrollPane struct {
	head, body, pinned []Line
	rows               int
	width              int
}

func paneOf(lines []Line, room int) scrollPane {
	var foot []Line
	if len(lines) > room && room > 1 {
		lines, foot = splitFoot(lines)
		room -= len(foot)
	}
	n := 0
	for n < len(lines) && lines[n].Name == headRow {
		n++
	}
	if len(lines) <= room || n > room/3 {
		n = 0 // it fits, or the head would leave too little
	}
	return scrollPane{head: lines[:n], body: lines[n:], pinned: foot, rows: room - n}
}

// last is the furthest down it scrolls.
func (p scrollPane) last() int {
	if len(p.body) <= p.rows {
		return 0
	}
	return len(p.body) - p.rows + p.above(1)
}

// above is the rows that say how many are above, with it scrolled to top.
func (p scrollPane) above(top int) int {
	if top > 0 && (p.rows >= 4 || p.rows == 3 && hasItem(p.body)) {
		return 1
	}
	return 0
}

// span is the rows of body shown with it scrolled to top. Fewer than the rest
// leaves a row to say how many more there are.
func (p scrollPane) span(top int) (from, to int) {
	from = min(max(0, top), p.last())
	to = from + p.rows - p.above(from)
	if to >= len(p.body) {
		return from, len(p.body)
	}
	return from, max(from+1, to-1)
}

func (p scrollPane) draw(top int) []Line {
	from, to := p.span(top)
	more := func(arrow string, n int) Line {
		return plain(fmt.Sprintf("%s %s", arrow, plural(n, "more line", "more lines")), Style{Dim: true})
	}
	out := slices.Clone(p.head)
	if p.above(from) > 0 {
		out = append(out, more("↑", from))
	}
	shown, before, after := p.body[from:to], p.body[:from], p.body[to:]
	if p.above(from) > 0 {
		before = nil
	}
	if p.rows > 1 {
		after = nil
	}
	out = append(out, itemsHidden(before, shown, after, p.width)...)
	if to < len(p.body) && p.rows > 1 {
		out = append(out, more("↓", len(p.body)-to))
	}
	return append(out, p.pinned...)
}

// block is the rows of what ring is on: an option with all that's under it, or
// the line of an open box.
func (p scrollPane) block(ring string) (first, last int) {
	for i, l := range p.body {
		if ring == "" || l.Key != ring {
			continue
		}
		last = i
		for optOf(ring) > 0 && last+1 < len(p.body) && (p.body[last+1].Name == ring || p.body[last+1].Name == "") {
			last++
		}
		return i, last
	}
	return 0, 0
}

// reach is top moved as little as it takes to show rows first to last, or the
// first of them when they're more than fit.
func (p scrollPane) reach(top, first, last int) int {
	top, _ = p.span(top)
	for top < first {
		if _, to := p.span(top); last < to || top == p.last() {
			break
		}
		top++
	}
	return min(top, first)
}

// foot is where to scroll to for row last to be the lowest shown.
func (p scrollPane) foot(last int) int {
	top := max(0, last-p.rows)
	for {
		if _, to := p.span(top); last < to || top >= p.last() {
			return top
		}
		top++
	}
}

func (m Model) scrollPane() scrollPane {
	out := m.out()
	room := max(1, m.bodyRows()-len(out.Foot))
	p := paneOf(spaced(out.Lines, room, questionGaps...), room)
	p.width = m.questionWidth()
	return p
}

// followed keeps the selection in view once a key, a click, the size or a
// snapshot has moved something. As it opens or changes size it stays at the top
// while the option's own row shows there.
func (m Model) followed() Model {
	if !m.cfg.Strip || m.screen != screenDecision {
		return m
	}
	p := m.scrollPane()
	now := stripView{ring: m.ring(), room: p.rows, width: m.width, rows: len(p.body)}
	first, last := p.block(now.ring)
	if m.editing() {
		now.line = first
	}
	was := m.dv.seen
	if now == was {
		return m
	}
	m.dv.seen = now
	if was.ring == "" || was.room != now.room || was.width != now.width {
		m.dv.top, last = 0, first
	} else if was.ring == now.ring {
		last = first
	}
	from, to := p.span(m.dv.top)
	if m.dv.rising && last-first+1 > to-from {
		m.dv.top = p.foot(last) // k comes to a tall one from below
	} else {
		m.dv.top = p.reach(m.dv.top, first, last)
	}
	m.dv.rising = false
	return m
}

// scrollOn is j and k going through an option that is taller than the room, or
// on past the first or last of them. ok is false when it's the next option's
// turn.
func (m Model) scrollOn(by int, atEnd bool) (Model, bool) {
	p := m.scrollPane()
	first, last := p.block(m.ring())
	from, to := p.span(m.dv.top)
	tall := last-first+1 > to-from
	page := max(1, to-from-1)
	switch {
	case by > 0 && (tall && last >= to || atEnd && to < len(p.body)):
		m.dv.top = min(from+page, p.last())
	case by < 0 && (first < from || atEnd && from > 0):
		m.dv.top = max(0, from-page)
	default:
		return m, false
	}
	return m, true
}

// stripWheel is one step of the wheel, by -1 for up and 1 for down.
func (m Model) stripWheel(by int) Model {
	if m.screen == screenHeld && !m.blurred {
		return m.scrollHeld(by * wheelRows)
	}
	if m.screen != screenDecision || m.blurred {
		return m
	}
	p := m.scrollPane()
	from, _ := p.span(m.dv.top)
	m.dv.top = min(max(0, from+by*wheelRows), p.last())
	return m
}
