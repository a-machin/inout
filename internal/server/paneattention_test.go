package server

import (
	"os"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	weekly "github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// asksPermission has tab id's Claude start and ask for permission.
func asksPermission(t *testing.T, ts *Tabs, id string) {
	t.Helper()
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", NotificationType: "permission_prompt", Message: "Claude needs your permission"})
}

func TestNotificationsForAPane(t *testing.T) {
	for _, tc := range []struct {
		name string
		show func(t *testing.T, srv *Server, ts *Tabs, c *testClient, id, other string)
		want int
	}{
		{"in view", func(_ *testing.T, _ *Server, _ *Tabs, c *testClient, id, other string) { c.showPanes(other, id) }, 0},
		{"a minute after A last used InOut", func(_ *testing.T, srv *Server, _ *Tabs, c *testClient, id, other string) {
			c.showPanes(other, id)
			srv.setClock(func() time.Time { return time.Now().Add(61 * time.Second) })
		}, 1},
		{"under a float", func(t *testing.T, _ *Server, ts *Tabs, c *testClient, id, other string) {
			fl, err := ownedShell(ts, other, os.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			c.send(protocol.Message{Type: protocol.TypeShow, Focused: fl.Record.ID, Input: true, Shown: []protocol.ShownTab{
				{Tab: other, Cols: 60, Rows: 20}, {Tab: fl.Record.ID, Cols: 50, Rows: 15}, {Tab: id, Cols: 60, Rows: 20, Pane: true}}})
			c.took()
		}, 1},
		{"under a page", func(_ *testing.T, _ *Server, _ *Tabs, c *testClient, id, other string) {
			c.send(protocol.Message{Type: protocol.TypeShow, Focused: other, Input: true, Covered: true, Shown: []protocol.ShownTab{
				{Tab: other, Cols: 60, Rows: 20}, {Tab: id, Cols: 60, Rows: 20, Pane: true}}})
			c.took()
		}, 1},
		{"behind another app", func(_ *testing.T, _ *Server, _ *Tabs, c *testClient, id, other string) {
			c.send(protocol.Message{Type: protocol.TypeShow, Focused: other, Input: true, Behind: true, Shown: []protocol.ShownTab{
				{Tab: other, Cols: 60, Rows: 20}, {Tab: id, Cols: 60, Rows: 20, Pane: true}}})
			c.took()
		}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ts, n, id, other := notifyServer(t, true)
			c := pipeClient(t, srv)
			c.hello()
			tc.show(t, srv, ts, c, id, other)
			asksPermission(t, ts, id)
			if got := n.take(); len(got) != tc.want {
				t.Fatalf("notified %q, want %d", got, tc.want)
			}
		})
	}
}

// keysTo is showPanes without the wait, which drops what the server sends as
// the keys arrive.
func (c *testClient) keysTo(on string, others ...string) {
	c.t.Helper()
	shown := []protocol.ShownTab{{Tab: on, Cols: 60, Rows: 20}}
	for _, id := range others {
		shown = append(shown, protocol.ShownTab{Tab: id, Cols: 40, Rows: 10, Pane: true})
	}
	c.send(protocol.Message{Type: protocol.TypeShow, Shown: shown, Focused: on, Input: true})
}

func TestAFlagLightsAPaneUntilTheKeysGetThere(t *testing.T) {
	srv, ts, id, other, c := lookServer(t)
	c.showPanes(other, id)
	if got, fail := lookCall(t, srv, id, "Which region?"); fail != "" || got != "flagged" {
		t.Fatalf("look answered %q, %q", got, fail)
	}
	c.none("a note in a pane without the keys", 200*time.Millisecond, isType(protocol.TypeNote))
	if line, _ := look(ts, id); line != "Which region?" {
		t.Fatalf("the look is %q", line)
	}
	c.keysTo(id, other)
	if m := c.next("the note", isType(protocol.TypeNote)); m.Tab != id || m.Text != "Which region?" {
		t.Fatalf("note %+v", m)
	}
	eventually(t, 5*time.Second, "the look to clear", func() bool { line, _ := look(ts, id); return line == "" })
}

func TestAnOfferWaitsForThePaneToHaveTheKeys(t *testing.T) {
	srv, _, id, other, c, link, _ := offerServer(t)
	c.showPanes(other, id)
	offer, fail := offerCall(t, srv, id, link, 0)
	if fail != "" {
		t.Fatal(fail)
	}
	c.none("an offer for a pane without the keys", 200*time.Millisecond, isType(protocol.TypeOffer))
	c.keysTo(id, other)
	if m := c.next("the offer", isType(protocol.TypeOffer)); m.Tab != id || m.ID != offer {
		t.Fatalf("offer %+v", m)
	}
}

func TestAPluginInputWaitsForThePaneToHaveTheKeys(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", []string{"ui.popup"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	w := windowOn(t, srv, y)
	w.showPanes(y, x)
	id := showInput(t, srv, "fake", x, "Ask a question", "")
	w.none("an input for a pane without the keys", 200*time.Millisecond, isInput(id))
	w.keysTo(x, y)
	w.next("the input", isInput(id))
}

func TestAnImproverInAPaneStaysOpen(t *testing.T) {
	srv, ts, _, _ := improveServer(t)
	s, err := srv.openImprover(weekly.Opening{Key: "W52", Title: "x", Cwd: t.TempDir(), Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	ts.mu.Lock()
	ts.tabs[s.Tab].tab.Record.Claude = &claude.Session{State: claude.Done}
	ts.mu.Unlock()
	other, err := ts.New("command", t.TempDir(), "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	c := pipeClient(t, srv)
	c.hello()
	c.showPanes(other.Record.ID, s.Tab)
	srv.closeImprover(s.Tab)
	time.Sleep(200 * time.Millisecond)
	if ts.Get(s.Tab) == nil {
		t.Fatal("closed a session that is on screen")
	}
	c.showPanes(other.Record.ID)
	srv.closeImprover(s.Tab)
	eventually(t, 5*time.Second, "it to close once out of view", func() bool { return ts.Get(s.Tab) == nil })
}

func TestAskingForASpaceFromAPane(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	c.showPanes(ids["b1"], ids["a2"])
	for name, want := range map[string]string{
		"a2": "that tab is on screen, but the keys are in another pane",
		"b2": "no window is showing that tab",
	} {
		if err := srv.openNotesFrom(ids[name]); err == nil || err.Error() != want {
			t.Errorf("from %s: %v, want %q", name, err, want)
		}
	}
	if on := window(srv).focusedNow(); on != ids["b1"] {
		t.Errorf("the window went to %s", on)
	}
}

// With no split there's no other pane to speak of: b1 is under a float that
// shows a2.
func TestAskingForASpaceFromUnderAFloat(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	c.show(ids["a2"], 60, 20, ids["b1"], ids["a2"])
	c.took()
	if err := srv.openNotesFrom(ids["b1"]); err == nil || err.Error() != "no window is showing that tab" {
		t.Errorf("refused with %v", err)
	}
}

// A flag or a plugin's call in a pane in view is told as a question there is:
// its title shows it, and the desktop only once the user may be elsewhere.
func TestAFlagInAPaneInViewIsntToldOnTheDesktop(t *testing.T) {
	for name, call := range map[string]func(srv *Server, id string){
		"a flag":          func(srv *Server, id string) { _, _ = srv.look(id, "Which region?", false) },
		"a plugin's call": func(srv *Server, id string) { srv.waitsNews(id, "fake", "blocked on a decision") },
	} {
		for after, want := range map[time.Duration]int{0: 0, 61 * time.Second: 1} {
			srv, _, n, id, other := notifyServer(t, true)
			c := pipeClient(t, srv)
			c.hello()
			c.showPanes(other, id)
			srv.setClock(func() time.Time { return time.Now().Add(after) })
			call(srv, id)
			if got := n.take(); len(got) != want {
				t.Errorf("%s %v after the user last used InOut: notified %q, want %d", name, after, got, want)
			}
		}
	}
}
