package boardview

import (
	"maps"
	"slices"
)

// This file is what goes over when the board tab's program is swapped for a
// new build of itself (tabprog.Swap): where the user is on the board. What they have
// typed doesn't: the swap waits until no box is up, and drafts are in files.

// place is where the user is.
type place struct {
	W, H                         int
	From                         string // the project the board was opened from
	Col, Row                     int
	Ref                          string // the card or heading the cursor is on
	Top                          [3]int
	Reading                      string
	Scroll                       int // how far down the open card is
	Filter                       string
	Archived                     bool
	AllDone                      []string
	Status, Waiting, WaitingSays string
}

// carry gives where the user is, ok only when nothing is half written or half
// done: a box, the editor or a question up, a card being dragged, a call out,
// keys waiting for one, or a draft that couldn't be put in its file. Nor is it
// while the lanes keep the places they had when the user last used the board, as
// the new one would show them in others.
func (m *Model) carry() (at any, ok bool) {
	if !m.loaded || m.resuming != nil || m.typing() || m.asking() || m.busy || len(m.queue) > 0 || m.pressID != "" || m.pendingG || m.held() || !m.draftsKept() {
		return nil, false
	}
	p := place{W: m.w, H: m.h, From: m.from, Col: m.col, Row: m.row, Top: m.top, Reading: m.reading, Filter: m.filter, Archived: m.archived,
		Status: m.status, Waiting: m.waiting, WaitingSays: m.waitingSays}
	if e, on := m.at(); on {
		p.Ref = e.ref
	}
	if m.reading != "" {
		p.Scroll = m.page.Top()
	}
	for _, project := range slices.Sorted(maps.Keys(m.allDone)) {
		if m.allDone[project] {
			p.AllDone = append(p.AllDone, project)
		}
	}
	return p, true
}

// draftsKept reports whether every draft is in its file.
func (m *Model) draftsKept() bool {
	if len(m.kept) == 0 {
		return true
	}
	filed := map[string]Draft{}
	for _, d := range m.Drafts.Load() {
		filed[d.key()] = d
	}
	for key, d := range m.kept {
		if filed[key] != d {
			return false
		}
	}
	return true
}

// resume has the view go on at p, once the board has been read (goOn).
func (m *Model) resume(p place) {
	if p.W > 0 && p.H > 0 {
		m.w, m.h = p.W, p.H
	}
	m.archived = p.Archived // the first read is asked for with the archived projects
	m.resuming = &p
}

// goOn goes to p, as far as it can before the cards are there.
func (m *Model) goOn(p *place) {
	m.from, m.col, m.row, m.focus = p.From, min(max(p.Col, 0), len(m.cols)-1), max(p.Row, 0), p.Ref
	m.reading, m.filter = p.Reading, p.Filter
	m.status, m.waiting, m.waitingSays = p.Status, p.Waiting, p.WaitingSays
	for _, project := range p.AllDone {
		m.allDone[project] = true
	}
}

// scrollBack scrolls to where p was, now that the cards are there.
func (m *Model) scrollBack(p *place) {
	m.top = p.Top
	m.followed = m.cursorAt() // it may have been scrolled away from the cursor
	if c, ok := m.current(); ok && m.reading != "" {
		m.page.Open(m.pageOf(c))
		m.page.ScrollTo(p.Scroll)
	}
}
