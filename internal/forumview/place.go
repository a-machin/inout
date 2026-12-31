package forumview

import (
	"maps"
	"slices"
	"strings"
)

// This file is what goes over when the forum tab's program is swapped for a
// new build of itself (tabprog.Swap): where the user is in the forum. What they have
// written doesn't: the swap waits until there's none.

// place is where the user is.
type place struct {
	W, H     int
	Cursor   string
	Above    int // lines from the top of the window to the cursor's row
	Top      int
	Open     string
	Scroll   int // how far down the open post is
	NewFrom  string
	Unfolded []string
	Read     []string
	Writing  bool
	Kind     string
	Status   string
}

// carry gives where the user is, ok only when nothing is half written: text in the
// box, or a post on its way or waiting to come back to it.
func (m *Model) carry() (at any, ok bool) {
	if !m.loaded || m.resuming != nil || strings.TrimSpace(m.box.Value()) != "" || len(m.failed) > 0 || m.sending > 0 {
		return nil, false
	}
	p := place{W: m.w, H: m.h, Cursor: m.cursor, Top: m.top, Open: m.open, NewFrom: m.newFrom, Writing: m.writing, Kind: kinds[m.kind], Status: m.status}
	if strings.HasPrefix(p.Status, "Can't read") {
		p.Status = "" // the new one says so itself, while it's so
	}
	if m.goTo != "" {
		p.Cursor = m.goTo // a post of their own that hasn't been read yet
	} else if i := m.cursorRow(); i >= 0 {
		p.Above = m.laid().rows[i].y - m.top
	}
	if m.open != "" {
		p.Scroll = m.pager.Top()
	}
	for id, is := range m.unfolded {
		if is {
			p.Unfolded = append(p.Unfolded, id)
		}
	}
	p.Read = slices.Sorted(maps.Keys(m.read))
	return p, true
}

// resume has the view go on at p, once the posts have been read (goOn).
func (m *Model) resume(p place) {
	if p.W > 0 && p.H > 0 {
		m.w, m.h = p.W, p.H
	}
	m.resuming = &p
	for _, id := range p.Unfolded {
		m.unfolded[id] = true
	}
	for _, id := range p.Read {
		m.read[id] = true
	}
	if m.writing = p.Writing; m.writing {
		m.box.Focus()
	}
	m.setKind(max(slices.Index(kinds, p.Kind), 0)) // a note, for a kind there no longer is
}

// goOn goes to the place to go on at, now that the posts are there, and gives
// how far its row was from the top of the window.
func (m *Model) goOn() (above int) {
	p := *m.resuming
	m.resuming = nil
	m.newFrom, m.status = p.NewFrom, p.Status
	if _, ok := m.at[p.Cursor]; ok || strings.HasPrefix(p.Cursor, "+") {
		m.cursor, m.top = p.Cursor, p.Top
	}
	if _, ok := m.at[p.Open]; ok {
		m.open = p.Open
		page, _ := m.post()
		m.pager.Open(page)
		m.pager.ScrollTo(p.Scroll)
	}
	if m.writing {
		m.settle() // the box is empty, and answers the open post
	}
	return p.Above
}
