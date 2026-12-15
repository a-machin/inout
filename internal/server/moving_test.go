package server

import (
	"net"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// These tests are about a show that crosses the server's own move of the
// window: one sent before the window heard of it doesn't undo it.

// held stops tab id taking input until the func it gives is called, so a
// window being moved there isn't told yet.
func held(t *testing.T, srv *Server, id string) (release func()) {
	t.Helper()
	hold, in := make(chan struct{}), make(chan struct{})
	if !srv.input(id, "a test's hold", func(*tabInput) { close(in); <-hold }) {
		t.Fatal("the tab isn't taking input")
	}
	<-in
	done := false
	release = func() {
		if !done {
			done = true
			close(hold)
		}
	}
	t.Cleanup(release)
	return release
}

// movingWindow is a window on b1 being moved to a2, which it hasn't heard.
func movingWindow(t *testing.T) (srv *Server, ts *Tabs, ids map[string]string, c *testClient, release func()) {
	t.Helper()
	srv, ts, ids, c = projectWindow(t)
	c.show(ids["b1"], 80, 24, ids["b1"])
	c.next("b1's screen", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == ids["b1"] })
	release = held(t, srv, ids["a2"])
	window(srv).goTo(ids["a2"])
	if got := window(srv).movingTo(); got != ids["a2"] {
		t.Fatalf("moving to %q, want a2", got)
	}
	return srv, ts, ids, c, release
}

func (c *client) movingTo() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.moving
}

// took waits for the server to have handled everything the window sent.
func (c *testClient) took() {
	c.t.Helper()
	c.send(protocol.Message{Type: protocol.TypeNotifications, ID: "took"})
	c.next("an answer", func(m protocol.Message) bool { return m.Type == protocol.TypeNotifications && m.ID == "took" })
}

func TestAShowSentBeforeAMoveDoesntUndoIt(t *testing.T) {
	for name, show := range map[string]func(c *testClient, ids map[string]string){
		"the tab it was on": func(c *testClient, ids map[string]string) { c.show(ids["b1"], 90, 24, ids["b1"]) },
		"nothing":           func(c *testClient, _ map[string]string) { c.show("", 0, 0) },
		"a float closed":    func(c *testClient, ids map[string]string) { c.show(ids["harness"], 60, 15, ids["b1"], ids["harness"]) },
	} {
		t.Run(name, func(t *testing.T) {
			srv, _, ids, c, release := movingWindow(t)
			show(c, ids)
			c.took()
			if got := window(srv).focusedNow(); got != ids["a2"] {
				t.Fatalf("the show took the window to %q", got)
			}
			release()
			c.focusedOn(ids["a2"])
			eventually(t, 5*time.Second, "the move to be over", func() bool { return window(srv).movingTo() == "" })
			// From then on shows count.
			c.show(ids["b1"], 80, 24, ids["b1"])
			c.took()
			wantOn(t, srv, "after the move", ids["b1"], 80, 24, "sd-700")
		})
	}
}

// What A does counts, though the window hasn't heard of the move: it ends
// there, and the window isn't told of it after all.
func TestAsOwnInputCountsDuringAMove(t *testing.T) {
	for name, c2 := range map[string]struct {
		act  func(c *testClient, ids map[string]string)
		want string
	}{
		"a click": {func(c *testClient, ids map[string]string) {
			c.send(protocol.Message{Type: protocol.TypeShow, Focused: ids["main"], Input: true,
				Shown: []protocol.ShownTab{{Tab: ids["main"], Cols: 80, Rows: 24}}})
		}, "sd-616"},
		"a number": {func(c *testClient, ids map[string]string) {
			c.send(protocol.Message{Type: protocol.TypeGoToNumber, Index: 1})
		}, ""},
		"an empty project": {func(c *testClient, ids map[string]string) {
			c.send(protocol.Message{Type: protocol.TypeProject, Project: "sd-800"})
		}, "sd-800"},
		"a project with b1": {func(c *testClient, ids map[string]string) {
			c.send(protocol.Message{Type: protocol.TypeProject, Project: "sd-700"})
		}, "sd-700"},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _, ids, c, release := movingWindow(t)
			if _, err := srv.work.Create("SD-800", "", time.Now()); err != nil {
				t.Fatal(err)
			}
			c2.act(c, ids)
			c.took()
			eventually(t, 5*time.Second, "the move to end", func() bool { return window(srv).movingTo() != ids["a2"] })
			release()
			c.none("a screen naming a2", 200*time.Millisecond, func(m protocol.Message) bool { return m.Focused == ids["a2"] })
			if got := window(srv).projectNow(); c2.want != "" && got != c2.want {
				t.Fatalf("in project %q, want %q", got, c2.want)
			}
		})
	}
}

// Picking the project the window is being moved into changes nothing: it's
// still told which tab it's on.
func TestPickingTheProjectOfAMove(t *testing.T) {
	srv, _, ids, c, release := movingWindow(t)
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "sd-616"})
	c.took()
	release()
	c.focusedOn(ids["a2"])
	wantOn(t, srv, "after it", ids["a2"], 80, 24, "sd-616")
}

// Moved away and back before it heard of either, the window is already on
// the tab and says nothing more, so what it said meanwhile counts.
func TestAMoveAwayAndBackKeepsWhatTheWindowSaid(t *testing.T) {
	for name, back := range map[string]func(srv *Server, ts *Tabs, ids map[string]string){
		"moved back":   func(srv *Server, _ *Tabs, ids map[string]string) { window(srv).goTo(ids["b1"]) },
		"the tab ends": func(_ *Server, ts *Tabs, ids map[string]string) { ts.Close(ids["a2"]) },
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, ids, c, release := movingWindow(t)
			if name == "the tab ends" {
				for _, id := range []string{"main", "top", "b2"} { // so b1 is what's next to a2
					ts.Close(ids[id])
					eventually(t, 5*time.Second, id+" to go", func() bool { return ts.Get(ids[id]) == nil })
				}
				time.Sleep(100 * time.Millisecond) // for the server's order
			}
			shell := shellOf(t, ts, ids["b1"])
			c.send(protocol.Message{Type: protocol.TypeShow, Focused: shell,
				Shown: []protocol.ShownTab{{Tab: ids["b1"], Cols: 91, Rows: 25}, {Tab: shell, Cols: 60, Rows: 15}}})
			c.took()
			back(srv, ts, ids)
			eventually(t, 5*time.Second, "the window to be back", func() bool { return window(srv).onNow() != ids["a2"] })
			release() // only now, or the window hears it was moved to a2
			if on := window(srv).onNow(); on != ids["b1"] {
				t.Fatalf("went on to %q, not b1", on)
			}
			eventually(t, 5*time.Second, "the shell to be shown", func() bool { return window(srv).focusedNow() == shell && window(srv).shows(shell) })
			if w, h, _ := window(srv).shownSize(ids["b1"]); w != 91 || h != 25 {
				t.Fatalf("b1 is shown at %dx%d, want 91x25", w, h)
			}
		})
	}
}

// The move is over, whichever way it ends.
func TestAMoveIsNeverLeftGoing(t *testing.T) {
	t.Run("the tab ends", func(t *testing.T) {
		srv, ts, ids, c, release := movingWindow(t)
		ts.Close(ids["a2"])
		eventually(t, 5*time.Second, "a move to the next", func() bool { return window(srv).focusedNow() != ids["a2"] })
		release()
		eventually(t, 5*time.Second, "the move to be over", func() bool { return window(srv).movingTo() == "" })
		c.show(ids["b1"], 80, 24, ids["b1"])
		c.took()
		wantOn(t, srv, "after it", ids["b1"], 80, 24, "sd-700")
	})
	t.Run("the tab had ended", func(t *testing.T) {
		srv, _, _, _, release := movingWindow(t)
		release()
		window(srv).goTo("gone")
		eventually(t, 5*time.Second, "the move to be over", func() bool { return window(srv).movingTo() == "" })
	})
	t.Run("a second move", func(t *testing.T) {
		srv, _, ids, c, release := movingWindow(t)
		main := held(t, srv, ids["main"])
		window(srv).goTo(ids["main"])
		release()
		time.Sleep(100 * time.Millisecond)
		c.show(ids["b1"], 80, 24, ids["b1"])
		c.took()
		if w := window(srv); w.focusedNow() != ids["main"] || w.movingTo() != ids["main"] {
			t.Fatalf("on %q, moving to %q, want main", w.focusedNow(), w.movingTo())
		}
		main()
		c.focusedOn(ids["main"])
		eventually(t, 5*time.Second, "the move to be over", func() bool { return window(srv).movingTo() == "" })
	})
	t.Run("it can't be written", func(t *testing.T) {
		srv, _, ids, c, release := movingWindow(t)
		w := window(srv)
		c.conn.Close()
		release()
		eventually(t, 5*time.Second, "the move to be over", func() bool { return w.movingTo() == "" })
		// The window's next connection starts with none.
		c = pipeClient(t, srv)
		c.hello()
		eventually(t, 5*time.Second, "the old window to go", func() bool { return len(srv.clientsNow()) == 1 })
		c.show(ids["b1"], 80, 24, ids["b1"])
		c.took()
		wantOn(t, srv, "connected again", ids["b1"], 80, 24, "sd-700")
	})
	t.Run("it's too long", func(t *testing.T) {
		// A message the encoder refuses is dropped and the window stays.
		ours, theirs := net.Pipe()
		defer ours.Close()
		srv, _, _, _ := projectWindow(t)
		w := newClient(srv, theirs, "long")
		w.moving, w.movingSince = "x", time.Now()
		q := &queuedScreen{msg: protocol.Message{Type: protocol.TypeScreen, Tab: "x", Focused: "x",
			Text: string(make([]byte, protocol.MaxLine+1))}, written: make(chan struct{})}
		w.screens = append(w.screens, q)
		go w.write()
		defer w.drop()
		eventually(t, 5*time.Second, "the move to be over", func() bool { return w.movingTo() == "" })
	})
	t.Run("the tab is stuck", func(t *testing.T) {
		srv, _, ids, c, _ := movingWindow(t)
		w := window(srv)
		w.mu.Lock()
		w.movingSince = time.Now().Add(-moveWait - time.Second)
		w.mu.Unlock()
		c.show(ids["b1"], 80, 24, ids["b1"])
		c.took()
		wantOn(t, srv, "after the wait", ids["b1"], 80, 24, "sd-700")
	})
}
