package server

import (
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// The user goes to b1, in another project. A list that goes out while the server is
// still taking the window there names the project it was in, and says it's from
// before the move, so the window passes over the project it names.
func TestAListSentDuringAMoveIsFromBeforeIt(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	show := func(tab string, asked int) {
		c.send(protocol.Message{Type: protocol.TypeShow, Focused: tab, Input: true, Asked: asked,
			Shown: []protocol.ShownTab{{Tab: tab, Cols: 60, Rows: 20}}})
	}
	show(ids["a2"], 1)
	c.inProjectNow("ab-616")
	c.took() // or what's left of that show waits for the lock below too

	w := window(srv)
	srv.focus.mu.Lock() // the show waits for it half way
	show(ids["b1"], 2)
	taken := time.Now().Add(5 * time.Second)
	for {
		w.mu.Lock()
		took := w.took
		w.mu.Unlock()
		if took == 2 {
			break
		}
		if time.Now().After(taken) {
			srv.focus.mu.Unlock()
			t.Fatal("the show was never taken")
		}
		time.Sleep(time.Millisecond)
	}
	srv.sendTabsTo([]*client{w})
	during := c.inProjectNow("ab-616") // before the next list can take its place
	srv.focus.mu.Unlock()
	if during.Asked > 2 {
		t.Errorf("a list from the project left has Asked %d, as if it were from after move 2", during.Asked)
	}

	c.next("the list saying the window has moved", func(m protocol.Message) bool {
		if m.Type != protocol.TypeTabs {
			return false
		}
		if m.Project == "ab-700" && m.Asked != 3 {
			t.Errorf("the list from after the move has Asked %d, want 3", m.Asked)
		}
		return m.Project == "ab-700"
	})
}
