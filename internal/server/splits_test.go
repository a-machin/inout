package server

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// pair is a and b side by side, a with twice the room.
func pair(a, b string) layout.Panes {
	return layout.Panes{Kids: []layout.Panes{{Tab: a, Share: 2}, {Tab: b, Share: 1}}}
}

func savedSplits(t *testing.T) []layout.Panes {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(paths.StateDir(), "splits.json"))
	if os.IsNotExist(err) {
		return nil
	}
	var all []layout.Panes
	if err == nil {
		err = json.Unmarshal(b, &all)
	}
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func saveSplits(t *testing.T, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(paths.StateDir(), "splits.json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// split changes the splits as a window does, and waits for its answer.
func (c *testClient) split(asked int, all ...layout.Panes) {
	c.t.Helper()
	c.send(protocol.Message{Type: protocol.TypeSplits, Splits: all, Asked: asked})
	c.wantSplits(asked, all...)
}

func (c *testClient) wantSplits(asked int, want ...layout.Panes) {
	c.t.Helper()
	m := c.next("the splits", isType(protocol.TypeSplits))
	if m.Asked != asked || !reflect.DeepEqual(m.Splits, want) {
		c.t.Fatalf("sent %+v asked %d, want %+v asked %d", m.Splits, m.Asked, want, asked)
	}
}

// serverWith is a server, with nothing listening, whose tabs are still to be
// brought back, but for held, whose program can't be spoken to.
func serverWith(t *testing.T, held string, ids ...string) *Server {
	t.Helper()
	ts := newTabs(t)
	ts.mu.Lock()
	for _, id := range ids {
		ts.pending[id], ts.returning[id] = store.TabRecord{ID: id}, true
	}
	if held != "" {
		ts.heldAside[held] = store.TabRecord{ID: held}
	}
	ts.mu.Unlock()
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	return srv
}

// sentSplits is the splits message waiting for c, which is taken.
func sentSplits(t *testing.T, c *client) protocol.Message {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, m := range c.queue {
		if m.Type == protocol.TypeSplits {
			c.queue = append(c.queue[:i:i], c.queue[i+1:]...)
			return m
		}
	}
	t.Fatal("no splits were sent")
	return protocol.Message{}
}

// The user's splits are there after a restart, sizes and all, and a new window has
// them before its first tab list, though no tab is back yet.
func TestSplitsSurviveARestart(t *testing.T) {
	dir := setup(t)
	r := runServer(t, dir)
	c := dial(t)
	c.hello()
	a, b := c.newTab("command", "sleep", "60"), c.newTab("command", "sleep", "60")
	c.split(1, pair(a, b))
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, r)

	runServer(t, dir)
	c = dial(t)
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	first := c.next("the splits or a tab list", func(m protocol.Message) bool {
		return m.Type == protocol.TypeSplits || m.Type == protocol.TypeTabs
	})
	if first.Type != protocol.TypeSplits || first.Asked != 0 || !reflect.DeepEqual(first.Splits, []layout.Panes{pair(a, b)}) {
		t.Fatalf("first came %s with %+v", first.Type, first.Splits)
	}

	// One that's really closed leaves it, and the split of one goes.
	c.waitBackAll(a, b)
	c.send(protocol.Message{Type: protocol.TypeClose, Tab: b})
	eventually(t, 10*time.Second, "the split to go", func() bool { return savedSplits(t) == nil })
}

// waitBackAll waits for a list in which every one of ids is back.
func (c *testClient) waitBackAll(ids ...string) {
	c.t.Helper()
	c.next("the tabs to be back", func(m protocol.Message) bool {
		if m.Type != protocol.TypeTabs {
			return false
		}
		back := 0
		for _, tab := range m.Tabs {
			for _, id := range ids {
				if tab.ID == id && !tab.Returning {
					back++
				}
			}
		}
		return back == len(ids)
	})
}

// Two windows share the splits. Whichever change arrives last wins, and both
// end up with it.
func TestSplitsInTwoWindows(t *testing.T) {
	setup(t)
	a, b, c, d := newID(), newID(), newID(), newID()
	srv := serverWith(t, "", a, b, c, d)
	one, two := idleClient(t, srv), idleClient(t, srv)
	srv.mu.Lock()
	srv.clients[one], srv.clients[two] = true, true
	srv.mu.Unlock()
	t.Cleanup(func() {
		srv.mu.Lock()
		delete(srv.clients, one)
		delete(srv.clients, two)
		srv.mu.Unlock()
	})
	// Each changes them before hearing of the other's.
	srv.takeSplits(one, protocol.Message{Splits: []layout.Panes{pair(a, b)}, Asked: 3})
	srv.takeSplits(two, protocol.Message{Splits: []layout.Panes{pair(c, d)}, Asked: 1})
	want := []layout.Panes{pair(c, d)}
	for w, asked := range map[*client]int{one: 3, two: 1} {
		if m := sentSplits(t, w); m.Asked != asked || !reflect.DeepEqual(m.Splits, want) {
			t.Errorf("a window was sent %+v asked %d, want %+v asked %d", m.Splits, m.Asked, want, asked)
		}
	}
	eventually(t, 5*time.Second, "the last to be saved", func() bool { return reflect.DeepEqual(savedSplits(t), want) })
}

// An older window sends no splits, so whatever it does the file stays.
func TestAWindowThatSendsNoSplitsLeavesThem(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	c.hello()
	a, b := c.newTab("command", "sleep", "60"), c.newTab("command", "sleep", "60")
	c.split(1, pair(a, b))
	old := dial(t)
	old.hello()
	old.show(a, 80, 24, a)
	old.waitBack(a)
	old.conn.Close()
	eventually(t, 5*time.Second, "the split to be saved", func() bool { return reflect.DeepEqual(savedSplits(t), []layout.Panes{pair(a, b)}) })
}

func TestSplitsWithTabsThatHaveGone(t *testing.T) {
	setup(t)
	a, b, c, d, gone := newID(), newID(), newID(), newID(), newID()
	three := pair(a, b).Beside(b, gone, layout.SideDown)
	saveSplits(t, asJSON(t, []layout.Panes{three, pair(c, gone+"x")}))
	srv := serverWith(t, "", a, b, c, d)
	if got := srv.splits.get(); len(got) != 1 || asJSON(t, got[0].Tabs()) != asJSON(t, []string{a, b}) {
		t.Fatalf("read %+v", got)
	}
	if got := savedSplits(t); !reflect.DeepEqual(got, srv.splits.get()) {
		t.Errorf("saved %+v", got)
	}
	// A window that hasn't heard yet that one has gone.
	w := idleClient(t, srv)
	srv.takeSplits(w, protocol.Message{Splits: []layout.Panes{pair(a, gone), pair(c, d)}, Asked: 1})
	if got := srv.splits.get(); !reflect.DeepEqual(got, []layout.Panes{pair(c, d)}) {
		t.Errorf("took %+v", got)
	}
}

// A tab whose program can't be spoken to isn't sent, and has its place again
// at the next start, unless the user changes its own split.
func TestSplitsKeepATabHeldAside(t *testing.T) {
	setup(t)
	a, b, c, d, held := newID(), newID(), newID(), newID(), newID()
	three := pair(a, b).Beside(b, held, layout.SideDown)
	for _, tc := range []struct {
		name            string
		was, sent, send layout.Panes // send is that split as the window sends it back
	}{
		{"of three", three, three.Without(held), three.Without(held)},
		{"of two", pair(a, held), layout.Panes{}, layout.Panes{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saveSplits(t, asJSON(t, []layout.Panes{tc.was}))
			srv := serverWith(t, held, a, b, c, d)
			w := idleClient(t, srv)
			srv.sendFirstSplits(w, "")
			var want, back []layout.Panes
			if len(tc.sent.Kids) > 0 {
				want, back = []layout.Panes{tc.sent}, []layout.Panes{tc.send}
			}
			if m := sentSplits(t, w); !reflect.DeepEqual(m.Splits, want) {
				t.Fatalf("sent %+v, want %+v", m.Splits, want)
			}
			srv.takeSplits(w, protocol.Message{Splits: append(back, pair(c, d)), Asked: 1})
			got := srv.splits.get()
			if len(got) != 2 || !(reflect.DeepEqual(got[0], tc.was) || reflect.DeepEqual(got[1], tc.was)) {
				t.Errorf("another split changed, and now there's %+v", got)
			}
			srv.takeSplits(w, protocol.Message{Splits: []layout.Panes{pair(b, a)}, Asked: 2})
			if got := srv.splits.get(); !reflect.DeepEqual(got, []layout.Panes{pair(b, a)}) {
				t.Errorf("the user changed that split, and now there's %+v", got)
			}
		})
	}
}

// A server letting go of its tabs has none listed, and drops none of them.
func TestSplitsStayAsTheServerStops(t *testing.T) {
	setup(t)
	a, b := newID(), newID()
	saveSplits(t, asJSON(t, []layout.Panes{pair(a, b)}))
	srv := serverWith(t, "", a, b)
	srv.tabs.DetachAll()
	w := idleClient(t, srv)
	srv.sendFirstSplits(w, "")
	want := []layout.Panes{pair(a, b)}
	if m := sentSplits(t, w); !reflect.DeepEqual(m.Splits, want) {
		t.Errorf("sent %+v", m.Splits)
	}
	srv.takeSplits(w, protocol.Message{Splits: []layout.Panes{pair(b, a)}, Asked: 1})
	eventually(t, 5*time.Second, "the last change to be saved", func() bool {
		return reflect.DeepEqual(savedSplits(t), []layout.Panes{pair(b, a)})
	})
}

func TestSplitsFileThatMakesNoSense(t *testing.T) {
	setup(t)
	a, b, c, d := newID(), newID(), newID(), newID()
	good := pair(a, b)
	leaf := func(tab string) layout.Panes { return layout.Panes{Tab: tab} }
	for name, tc := range map[string]struct {
		text string
		want []layout.Panes
	}{
		"cut short":         {`[{"kids":[`, nil},
		"not a list":        {`{}`, nil},
		"empty":             {``, nil},
		"a tab twice":       {asJSON(t, []layout.Panes{good, pair(b, c), pair(d, d)}), []layout.Panes{good}},
		"a pane of nothing": {asJSON(t, []layout.Panes{{Kids: []layout.Panes{leaf(c), leaf(d), {}}}, good}), []layout.Panes{good}},
		"a group of one":    {asJSON(t, []layout.Panes{{Kids: []layout.Panes{pair(c, d)}}, good}), []layout.Panes{good}},
		"a share under 0":   {asJSON(t, []layout.Panes{{Kids: []layout.Panes{leaf(c), {Tab: d, Share: -1}}}, good}), []layout.Panes{good}},
		"a huge share":      {asJSON(t, []layout.Panes{{Kids: []layout.Panes{leaf(c), {Tab: d, Share: 1 << 60}}}, good}), []layout.Panes{good}},
		"one tab":           {asJSON(t, []layout.Panes{leaf(c), good}), []layout.Panes{good}},
	} {
		t.Run(name, func(t *testing.T) {
			saveSplits(t, tc.text)
			srv := serverWith(t, "", a, b, c, d)
			if got := srv.splits.get(); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("read %+v, want %+v", got, tc.want)
			}
			srv.splitTabEnded(newID()) // one that was in no split
			if b, _ := os.ReadFile(splitsFile()); string(b) != tc.text {
				t.Errorf("the file is now %q", b)
			}
			w := idleClient(t, srv)
			srv.takeSplits(w, protocol.Message{Splits: []layout.Panes{pair(c, d)}, Asked: 1})
			eventually(t, 5*time.Second, "a change to be saved over it", func() bool {
				b, _ := os.ReadFile(splitsFile())
				return string(b) == asJSON(t, []layout.Panes{pair(c, d)})
			})
		})
	}
}

// Someone who never splits never has the file, and it goes with the last split.
func TestNoSplitsNoFile(t *testing.T) {
	setup(t)
	a, b := newID(), newID()
	srv := serverWith(t, "", a, b)
	exists := func() bool { _, err := os.Stat(splitsFile()); return err == nil }
	srv.splitTabEnded(a)
	if exists() {
		t.Fatal("a file with no split")
	}
	w := idleClient(t, srv)
	srv.takeSplits(w, protocol.Message{Splits: []layout.Panes{pair(a, b)}, Asked: 1})
	eventually(t, 5*time.Second, "the file", exists)
	srv.takeSplits(w, protocol.Message{Asked: 2})
	eventually(t, 5*time.Second, "the file to go", func() bool { return !exists() })
}

// Lists sent while a window says hello, as when tabs are coming back, never
// reach it before the splits.
func TestSplitsComeBeforeAnyList(t *testing.T) {
	setup(t)
	srv := serverWith(t, "", newID(), newID())
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
				srv.resendTabs()
			}
		}
	}()
	defer func() { close(stop); <-stopped }()
	for range 50 {
		ours, theirs := net.Pipe()
		c := newTestClient(t, ours)
		srv.addClient(theirs)
		c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
		first := c.next("the splits or a tab list", func(m protocol.Message) bool {
			return m.Type == protocol.TypeSplits || m.Type == protocol.TypeTabs
		})
		ours.Close()
		if first.Type != protocol.TypeSplits {
			t.Fatal("a tab list came first")
		}
	}
}

// When two tabs of a split go together the windows are sent the sizes of the
// rest after the list, as they may have worked them out in another order.
func TestTabsOfASplitThatGoTogether(t *testing.T) {
	setup(t)
	a, b, c, d := newID(), newID(), newID(), newID()
	srv := serverWith(t, "", a, b, c, d)
	w := idleClient(t, srv)
	srv.mu.Lock()
	srv.clients[w] = true
	srv.mu.Unlock()
	t.Cleanup(func() { srv.mu.Lock(); delete(srv.clients, w); srv.mu.Unlock() })
	all := layout.OnePane(a).Beside(a, b, layout.SideRight).Beside(b, c, layout.SideDown).Beside(c, d, layout.SideRight)
	srv.takeSplits(w, protocol.Message{Splits: []layout.Panes{all}, Asked: 1})
	srv.tabs.mu.Lock()
	for _, id := range []string{c, b} {
		srv.tabs.reachedLocked(id)
	}
	srv.tabs.mu.Unlock()
	srv.handle(Event{EventRemoved, c})
	srv.splitTabEnded(c)
	srv.splitTabEnded(b) // before its event, as it may be
	srv.handle(Event{EventRemoved, b})
	want := srv.splits.get()
	if len(want) != 1 || !reflect.DeepEqual(want[0].Tabs(), []string{a, d}) {
		t.Fatalf("splits %+v", want)
	}
	w.mu.Lock()
	last := w.queue[len(w.queue)-1]
	w.mu.Unlock()
	if last.Type != protocol.TypeSplits || !reflect.DeepEqual(last.Splits, want) {
		t.Fatalf("sent last: %s %+v, want the splits %+v", last.Type, last.Splits, want)
	}
	if got := savedSplits(t); !reflect.DeepEqual(got, want) {
		t.Errorf("saved %+v, want %+v", got, want)
	}
}

// A tab whose program ended while no server ran is listed at first, and leaves
// its split once the server finds that out.
func TestSplitsWithATabThatEndedMeanwhile(t *testing.T) {
	setup(t)
	a, b, ended := newID(), newID(), newID()
	saveSplits(t, asJSON(t, []layout.Panes{pair(a, b).Beside(b, ended, layout.SideDown)}))
	if err := os.MkdirAll(filepath.Dir(paths.HolderExit(ended)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.HolderExit(ended), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ts := newTabs(t)
	ts.pending[a], ts.returning[a] = store.TabRecord{ID: a}, true
	ts.pending[b], ts.returning[b] = store.TabRecord{ID: b}, true
	records := prepareStart(ts, []store.TabRecord{{ID: ended, Kind: "command", Argv: []string{"true"}}})
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	if !srv.splits.get()[0].Has(ended) {
		t.Fatal("it went before it was reached")
	}
	ts.restore(records)
	if got := srv.splits.get(); len(got) != 1 || !reflect.DeepEqual(got[0].Tabs(), []string{a, b}) || !reflect.DeepEqual(savedSplits(t), got) {
		t.Errorf("now %+v, saved %+v", got, savedSplits(t))
	}
}

// With no tabs at all, as when tabs.json can't be read, the file stays.
func TestSplitsStayWithNoTabs(t *testing.T) {
	setup(t)
	text := asJSON(t, []layout.Panes{pair(newID(), newID())})
	saveSplits(t, text)
	srv := serverWith(t, "")
	srv.splitTabEnded(newID()) // one opened since, and closed
	if b, _ := os.ReadFile(splitsFile()); string(b) != text {
		t.Errorf("the file is now %q", b)
	}
}

// waiting is what's queued for w of these types, oldest first, which is taken.
func waiting(w *client) []protocol.Message {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []protocol.Message
	for _, m := range w.queue {
		if m.Type == protocol.TypeSplits || m.Type == protocol.TypeTabs {
			out = append(out, m)
		}
	}
	w.queue = nil
	return out
}

// splitsWindow is an idle window that srv sends things to.
func splitsWindow(t *testing.T, srv *Server) *client {
	t.Helper()
	w := idleClient(t, srv)
	srv.mu.Lock()
	srv.clients[w] = true
	srv.mu.Unlock()
	t.Cleanup(func() { srv.mu.Lock(); delete(srv.clients, w); srv.mu.Unlock() })
	return w
}

// Splits sent again before a new window has read any still come before its
// first list, and the newest come last.
func TestSplitsSentAgainStayBeforeTheFirstList(t *testing.T) {
	setup(t)
	a, b, c := newID(), newID(), newID()
	srv := serverWith(t, "", a, b, c)
	srv.splits.set([]layout.Panes{pair(a, b)}, false)
	w := splitsWindow(t, srv)
	srv.sendFirstSplits(w, "")
	srv.sendTabsTo([]*client{w})
	for _, p := range []layout.Panes{pair(b, c), pair(a, c)} {
		srv.takeSplits(idleClient(t, srv), protocol.Message{Splits: []layout.Panes{p}, Asked: 1})
	}
	got := waiting(w)
	if len(got) != 3 || got[0].Type != protocol.TypeSplits || got[1].Type != protocol.TypeTabs || !reflect.DeepEqual(got[2].Splits, []layout.Panes{pair(a, c)}) {
		t.Fatalf("%d waiting: %+v", len(got), got)
	}
}

// Two tabs closed while they're coming back go from the split then, in the
// order the user closed them, and not when a start gets to them.
func TestTabsClosedWhileComingBackLeaveTheirSplit(t *testing.T) {
	setup(t)
	a, b, c, d := newID(), newID(), newID(), newID()
	srv := serverWith(t, "", a, b, c, d)
	w := splitsWindow(t, srv)
	all := layout.OnePane(a).Beside(a, b, layout.SideRight).Beside(b, c, layout.SideDown).Beside(c, d, layout.SideRight)
	srv.takeSplits(w, protocol.Message{Splits: []layout.Panes{all}, Asked: 1})
	for _, id := range []string{c, b} {
		srv.tabs.CloseFor(id, "closed in a test")
		srv.handle(<-srv.tabs.Events())
	}
	want := []layout.Panes{all.Without(c).Without(b)}
	if got := srv.splits.get(); !reflect.DeepEqual(got, want) {
		t.Fatalf("splits %+v, want %+v", got, want)
	}
	if got := waiting(w); !reflect.DeepEqual(got[len(got)-1].Splits, want) {
		t.Fatalf("sent last: %+v, want %+v", got[len(got)-1], want)
	}
	srv.splitTabEnded(b)
	srv.splitTabEnded(c)
	if got := savedSplits(t); !reflect.DeepEqual(got, want) {
		t.Errorf("saved %+v, want %+v", got, want)
	}
}

// When a second tab has gone by the time the first is told of, the list that
// comes just before the splits is without both.
func TestSplitsNeverComeBeforeTheirList(t *testing.T) {
	setup(t)
	a, b, c := newID(), newID(), newID()
	srv := serverWith(t, "", a, b, c)
	w := splitsWindow(t, srv)
	srv.takeSplits(w, protocol.Message{Splits: []layout.Panes{pair(a, b).Beside(b, c, layout.SideDown)}, Asked: 1})
	srv.sendTabsTo([]*client{w}) // with all three
	srv.tabs.mu.Lock()
	srv.tabs.reachedLocked(b)
	srv.tabs.reachedLocked(c)
	srv.tabs.mu.Unlock()
	srv.splitTabGone(b)
	got := waiting(w)
	last := got[len(got)-1]
	if last.Type != protocol.TypeSplits || len(last.Splits) != 0 {
		t.Fatalf("last came %+v", last)
	}
	for _, m := range got {
		for _, tab := range m.Tabs {
			if tab.ID == b || tab.ID == c {
				t.Errorf("a list before the splits still has %s", tab.ID)
			}
		}
	}
}
