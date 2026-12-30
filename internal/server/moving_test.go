package server

import (
	"net"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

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

// heardMove waits until the server is done telling the window of its move.
// The window has the screen naming the tab a moment before that, and until
// then a show that isn't A's input is ignored (see client.stale), which a
// test can send in time and a person can't.
func heardMove(t *testing.T, srv *Server) {
	t.Helper()
	eventually(t, 5*time.Second, "the window to hear of its move", func() bool { return window(srv).movingTo() == "" })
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
			wantOn(t, srv, "after the move", ids["b1"], 80, 24, "ab-700")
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
		}, "ab-616"},
		"a number": {func(c *testClient, ids map[string]string) {
			c.send(protocol.Message{Type: protocol.TypeGoToNumber, Index: 1})
		}, ""},
		"an empty project": {func(c *testClient, ids map[string]string) {
			c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-800"})
		}, "ab-800"},
		"a project with b1": {func(c *testClient, ids map[string]string) {
			c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-700"})
		}, "ab-700"},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _, ids, c, release := movingWindow(t)
			if _, err := srv.work.Create("AB-800", "", time.Now()); err != nil {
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
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-616"})
	c.took()
	release()
	c.focusedOn(ids["a2"])
	wantOn(t, srv, "after it", ids["a2"], 80, 24, "ab-616")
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
		wantOn(t, srv, "after it", ids["b1"], 80, 24, "ab-700")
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
		wantOn(t, srv, "connected again", ids["b1"], 80, 24, "ab-700")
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
		wantOn(t, srv, "after the wait", ids["b1"], 80, 24, "ab-700")
	})
}

// kept is the show the window is waiting to have counted, and its timer.
func (c *client) kept() (*protocol.Message, *time.Timer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ignored, c.ignoredTimer
}

// giveUpNow is the wait for the move going on running out now.
func (c *client) giveUpNow() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.movingSince = time.Now().Add(-moveWait)
	if c.ignoredTimer != nil {
		c.ignoredTimer.Reset(0)
	}
}

func (c *client) at() standing {
	c.mu.Lock()
	defer c.mu.Unlock()
	return standing{tab: c.base, project: c.project, float: c.focused}
}

// A tab whose program is stuck never has the window told it was moved
// there. The harness A dropped down meanwhile is up, so the server has the
// window there once the wait is over, though nothing more is sent.
func TestTheLastShowIgnoredCountsOnceTheMoveIsGivenUp(t *testing.T) {
	srv, _, ids, c, release := movingWindow(t)
	w := window(srv)
	c.show(ids["b2"], 80, 24, ids["b2"]) // not the last
	c.show(ids["harness"], 60, 15, ids["b1"], ids["harness"])
	c.took()
	if got := w.focusedNow(); got != ids["a2"] {
		t.Fatalf("on %q before the wait was over, want a2", got)
	}
	eventually(t, moveWait+5*time.Second, "the harness to be on", func() bool { return w.focusedNow() == ids["harness"] })
	if !w.shows(ids["harness"]) || w.shows(ids["a2"]) || w.movingTo() != "" {
		t.Errorf("shows the harness %v, a2 %v, moving to %q", w.shows(ids["harness"]), w.shows(ids["a2"]), w.movingTo())
	}
	release()
	c.none("a screen naming a2", 200*time.Millisecond, func(m protocol.Message) bool { return m.Focused == ids["a2"] })
	if m, timer := w.kept(); m != nil || timer != nil {
		t.Error("the show is still kept")
	}
}

// The harness dropped down over the tab the window is leaving is sent to it
// straight away, at its own size, and shows what the user types there, though the
// tab the window is moved to is stuck. The move goes on.
func TestAFloatOpenedDuringAMoveIsSentAtOnce(t *testing.T) {
	srv, _, ids, c, release := movingWindow(t)
	w := window(srv)
	still := func(when string) {
		t.Helper()
		if w.focusedNow() != ids["a2"] || w.onNow() != ids["a2"] || w.movingTo() != ids["a2"] {
			t.Fatalf("%s it's on %q over %q, moving to %q, want a2", when, w.focusedNow(), w.onNow(), w.movingTo())
		}
	}
	start := time.Now()
	c.show(ids["harness"], 60, 15, ids["b1"], ids["harness"])
	c.next("the harness's screen", func(m protocol.Message) bool {
		return m.Type == protocol.TypeScreen && m.Tab == ids["harness"] && m.Full && m.Rows == 15
	})
	c.typeText(ids["harness"], "hello")
	c.waitScreen(ids["harness"], "what's typed", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "hello") })
	if took := time.Since(start); took >= moveWait {
		t.Fatalf("it took %v, so only once the move was given up", took)
	}
	still("with the harness up")

	// The same again, and at another size.
	c.show(ids["harness"], 60, 15, ids["b1"], ids["harness"])
	c.show(ids["harness"], 70, 12, ids["b1"], ids["harness"])
	c.next("the harness at its new size", func(m protocol.Message) bool {
		return m.Type == protocol.TypeScreen && m.Tab == ids["harness"] && m.Full && m.Rows == 12
	})
	still("with the harness sized again")

	// Closed again before the window has heard, it's no longer shown.
	c.show(ids["b1"], 80, 24, ids["b1"])
	c.took()
	if w.shows(ids["harness"]) {
		t.Error("the harness still counts as shown once it's closed")
	}
	still("with the harness closed")

	// Up again as the window hears: it's shown over a2 from then on.
	c.show(ids["harness"], 60, 15, ids["b1"], ids["harness"])
	c.took()
	release()
	c.focusedOn(ids["a2"])
	eventually(t, 5*time.Second, "the move to be over", func() bool { return w.movingTo() == "" })
	c.show(ids["harness"], 60, 15, ids["a2"], ids["harness"])
	c.took()
	if at := w.at(); !w.shows(ids["harness"]) || at.float != ids["harness"] || at.tab != ids["a2"] {
		t.Errorf("shows the harness %v, at %+v; want the harness over a2", w.shows(ids["harness"]), at)
	}
}

// With a page of the window's own over the float, nobody is looking at it,
// so it doesn't count as shown.
func TestAFloatCoveredDuringAMoveIsNotShown(t *testing.T) {
	srv, _, ids, c, _ := movingWindow(t)
	c.send(protocol.Message{Type: protocol.TypeShow, Focused: ids["harness"], Covered: true,
		Shown: []protocol.ShownTab{{Tab: ids["b1"], Cols: 80, Rows: 24}, {Tab: ids["harness"], Cols: 60, Rows: 15}}})
	c.took()
	if window(srv).shows(ids["harness"]) {
		t.Error("the harness counts as shown")
	}
}

// Whatever comes after it takes the place of the show ignored, which never
// counts then, even if its wait had just run out.
func TestWhatComesAfterAnIgnoredShowCancelsIt(t *testing.T) {
	for name, act := range map[string]func(t *testing.T, srv *Server, c *testClient, ids map[string]string, release func()){
		"a newer show": func(_ *testing.T, _ *Server, c *testClient, ids map[string]string, _ func()) {
			c.show(ids["a2"], 80, 24, ids["a2"])
			c.took()
		},
		"a newer show ignored too": func(_ *testing.T, _ *Server, c *testClient, ids map[string]string, _ func()) {
			c.show(ids["b1"], 80, 24, ids["b1"])
			c.took()
		},
		"a click": func(_ *testing.T, _ *Server, c *testClient, ids map[string]string, _ func()) {
			c.send(protocol.Message{Type: protocol.TypeShow, Focused: ids["main"], Input: true,
				Shown: []protocol.ShownTab{{Tab: ids["main"], Cols: 80, Rows: 24}}})
			c.took()
		},
		"an empty project": func(t *testing.T, srv *Server, c *testClient, _ map[string]string, _ func()) {
			if _, err := srv.work.Create("AB-800", "", time.Now()); err != nil {
				t.Fatal(err)
			}
			c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-800"})
			c.took()
		},
		"a second move": func(t *testing.T, srv *Server, _ *testClient, ids map[string]string, _ func()) {
			held(t, srv, ids["main"])
			window(srv).goTo(ids["main"])
		},
		"the window hearing": func(t *testing.T, srv *Server, _ *testClient, _ map[string]string, release func()) {
			w := window(srv)
			release()
			eventually(t, 5*time.Second, "the move to be over", func() bool { return w.movingTo() == "" })
		},
		"the connection closing": func(t *testing.T, srv *Server, c *testClient, _ map[string]string, _ func()) {
			w := window(srv)
			c.conn.Close()
			eventually(t, 5*time.Second, "the window to go", func() bool { return len(srv.clientsNow()) == 0 })
			if m, timer := w.kept(); m != nil || timer != nil {
				t.Error("the show is still kept")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _, ids, c, release := movingWindow(t)
			w := window(srv)
			c.show(ids["harness"], 60, 15, ids["b1"], ids["harness"])
			c.took()
			m, timer := w.kept()
			if m == nil || timer == nil {
				t.Fatal("the show isn't kept")
			}
			act(t, srv, c, ids, release)
			if timer.Stop() {
				t.Error("its timer was still going")
			}
			was := w.at()
			w.showLate(m) // its wait ran out just before
			if now := w.at(); now != was || now.float == ids["harness"] {
				t.Errorf("it took the window from %+v to %+v", was, now)
			}
		})
	}
}

// A second move that isn't heard of either has a wait of its own, and what
// the window said before it counts after that.
func TestASecondMoveGivenUp(t *testing.T) {
	srv, _, ids, c, _ := movingWindow(t)
	w := window(srv)
	c.show(ids["harness"], 60, 15, ids["b1"], ids["harness"])
	c.took()
	held(t, srv, ids["main"])
	w.goTo(ids["main"])
	w.giveUpNow()
	eventually(t, 5*time.Second, "the harness to be on", func() bool { return w.focusedNow() == ids["harness"] })
}

// The real window, sent to a tab whose program is stuck, with the harness
// dropped down before it hears: both sides have it there once the move is
// given up, and once it's closed and the tab takes input again.
func TestJoinedHarnessDuringAMoveGivenUp(t *testing.T) {
	j := join(t, false)
	j.put(false)
	a2 := j.ids["a2"]
	release := held(t, j.srv, j.ids["b1"])
	j.goTo(j.ids["b1"])
	// With the harness open before this list comes, the window says nothing
	// until it has waited for b1 itself.
	eventually(t, 5*time.Second, "the window to hear of b1's project", func() bool { return j.window().project == "pb" })
	j.ctrl(tea.KeySpace)
	w := j.srv.clientsNow()[0]
	eventually(t, 10*time.Second, "the harness to be up", func() bool {
		f := j.window().float
		m, _ := w.kept()
		return f != "" && f != "starting" && m != nil && m.Focused == f
	})
	w.giveUpNow()
	up := j.window()
	eventually(t, 5*time.Second, "the server to have the harness up", func() bool { return j.server() == up })
	if up.tab != a2 {
		t.Errorf("the harness is over %q, want a2", up.tab)
	}
	j.ctrl(tea.KeySpace)
	release()
	if win, s := j.agree(); win != s || win != (standing{tab: a2, project: "pa"}) {
		t.Errorf("after it closed the window is at %+v, the server at %+v, want a2", win, s)
	}
	j.tidy()
}
