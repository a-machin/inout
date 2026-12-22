package server

import (
	"sync"

	"github.com/AaronMachin/inout/internal/term"
)

// focusState is which tab each window has focused, so a tab's program can
// be told when it is shown and hidden (see moveFocus).
type focusState struct {
	mu    sync.Mutex
	of    map[focusSeat]string // the tab each window has focused
	count map[string]int       // how many windows have each tab focused
}

// focusSeat is one of the two tabs a window can have focused: the one it is
// on, and the plugin strip under it while that has the keys.
type focusSeat struct {
	c     *client
	strip bool
}

// moveFocus records that window c now has tab id focused ("" for none:
// its tabs are under a page of its own, or it went). A tab no other window
// has focused is told it was hidden (ESC [ O); a tab that no window had
// focused is told it was shown (ESC [ I). Both go through the tab's input
// queue, so they keep their order with keys, and only reach a program that
// turned on focus events (DECSET 1004).
func (s *Server) moveFocus(c *client, id string) { s.moveSeat(focusSeat{c: c}, id) }

// moveStrip is moveFocus for the strip under the session: id has the
// window's keys, "" when it doesn't.
func (s *Server) moveStrip(c *client, id string) { s.moveSeat(focusSeat{c: c, strip: true}, id) }

func (s *Server) moveSeat(seat focusSeat, id string) {
	c := seat.c
	f := &s.focus
	f.mu.Lock()
	defer f.mu.Unlock()
	c.mu.Lock()
	if c.closed {
		id = ""
	}
	c.mu.Unlock()
	if f.of == nil {
		f.of, f.count = map[focusSeat]string{}, map[string]int{}
	}
	old := f.of[seat]
	if old == id {
		return
	}
	if id == "" {
		delete(f.of, seat)
	} else {
		f.of[seat] = id
	}
	if old != "" {
		f.count[old]--
		if f.count[old] <= 0 {
			delete(f.count, old)
			s.focusReport(old, false)
		}
	}
	if id != "" {
		f.count[id]++
		if f.count[id] == 1 {
			s.focusReport(id, true)
		}
	}
}

// focusReport queues telling tab id's program it was shown (in) or hidden.
func (s *Server) focusReport(id string, in bool) {
	s.input(id, "a focus report", func(t *tabInput) {
		t.withTerm(s, func(tm *term.Term) { tm.Focus(in) })
	})
}
