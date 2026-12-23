package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// These tests are about a window in a project with no tabs.

// emptyProject is a window on b1 that has just picked ab-800, which has no
// tabs, and repo, the folder of its own it's given when withFolder.
func emptyProject(t *testing.T, withFolder bool) (srv *Server, ts *Tabs, ids map[string]string, c *testClient, repo string) {
	t.Helper()
	srv, ts, ids, c = projectWindow(t)
	if _, err := srv.work.Create("AB-800", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if withFolder {
		repo = t.TempDir()
		if err := srv.work.SetRepo("ab-800", repo); err != nil {
			t.Fatal(err)
		}
	}
	c.show(ids["b1"], 80, 24, ids["b1"])
	c.inProjectNow("ab-700")
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-800"})
	c.inProjectNow("ab-800")
	return srv, ts, ids, c, repo
}

func realDir(dir string) string { d, _ := filepath.EvalSymlinks(dir); return d }

// A new tab opens in the empty project A is in, at its top, in its folder,
// or the home folder when it has none: never beside the tab A left, or in
// that tab's folder.
func TestNewTabInAnEmptyProject(t *testing.T) {
	for _, withFolder := range []bool{true, false} {
		for _, when := range []string{"just picked", "after a float", "nothing shown"} {
			name := when + ", no folder"
			if withFolder {
				name = when
			}
			t.Run(name, func(t *testing.T) {
				srv, ts, ids, c, want := emptyProject(t, withFolder)
				if !withFolder {
					want, _ = os.UserHomeDir()
					if err := os.MkdirAll(want, 0o755); err != nil { // the test's own
						t.Fatal(err)
					}
				}
				switch when {
				case "after a float":
					shell := shellOf(t, ts, ids["harness"])
					c.over(srv, shell, "")
					c.show("", 80, 24)
					eventually(t, 5*time.Second, "the float to go", func() bool { return c.srvFocus(srv) == "" })
				case "nothing shown":
					c.show("", 80, 24)
				}
				added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: "shell"})
				r := ts.Get(added).Record
				if r.ProjectID != "ab-800" || r.Parent != "" {
					t.Errorf("the new tab is in %q under %q, want the top of ab-800", r.ProjectID, r.Parent)
				}
				if realDir(r.Cwd) != realDir(want) {
					t.Errorf("the new tab is in folder %s, want %s", r.Cwd, want)
				}
				if got := window(srv).projectNow(); got != "ab-800" {
					t.Errorf("the window went to %q", got)
				}
			})
		}
	}
}

// With a tab open in its project, or at the top level, a new tab opens
// beside or under the one A is on, as it did.
func TestNewTabWithAProjectsTabOpen(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	for tab, want := range map[string][2]string{"b1": {"ab-700", ids["b1"]}, "top": {"", ""}} {
		c.show(ids[tab], 80, 24, ids[tab])
		c.took()
		added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: "shell"})
		if r := ts.Get(added).Record; r.ProjectID != want[0] || r.Parent != want[1] {
			t.Errorf("from %s the new tab is in %q under %q, want %q", tab, r.ProjectID, r.Parent, want)
		}
	}
}

// In an empty project A is on no tab: the one left isn't shown, nor does
// anything that asks where A is find it, and its forum post may wake it.
func TestAWindowInAnEmptyProjectIsOnNoTab(t *testing.T) {
	srv, ts, ids, c, _ := emptyProject(t, true)
	w, b1 := window(srv), ids["b1"]
	c.took()
	if w.onNow() != "" || w.shows(b1) || srv.shownInWindow(b1) || len(srv.windowsOn(b1)) != 0 {
		t.Fatalf("on %q, shows b1 %v, b1 shown %v, windows on it %d; want none", w.onNow(), w.shows(b1), srv.shownInWindow(b1), len(srv.windowsOn(b1)))
	}
	srv.focus.mu.Lock()
	on := srv.focus.of[focusSeat{c: w}]
	srv.focus.mu.Unlock()
	if on != "" {
		t.Errorf("%q's program still has the focus", on)
	}
	// b1 moving project doesn't take the window along, nor does it ending.
	ts.update(b1, func(r *store.TabRecord) bool { r.ProjectID = "ab-616"; return true })
	c.took()
	ts.Close(b1)
	eventually(t, 5*time.Second, "b1 to go", func() bool { return ts.Get(b1) == nil })
	c.none("a screen moving the window", 300*time.Millisecond, func(m protocol.Message) bool { return m.Focused != "" })
	if w.projectNow() != "ab-800" || w.onNow() != "" {
		t.Errorf("after b1 ended the window is in %q on %q, want ab-800 on none", w.projectNow(), w.onNow())
	}
}

// Going back to the tab, or on to another, shows it at the size the window
// shows tabs.
func TestGoingFromAnEmptyProjectToATab(t *testing.T) {
	srv, _, ids, c, _ := emptyProject(t, true)
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-616"})
	c.next("the window to move to a tab", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Focused != "" })
	eventually(t, 5*time.Second, "the move to be over", func() bool { return window(srv).movingTo() == "" })
	c.show(ids["b1"], 91, 25, ids["b1"])
	c.inProjectNow("ab-700")
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-800"})
	c.inProjectNow("ab-800")
	if err := srv.goTo(ids["b1"]); err != nil {
		t.Fatal(err)
	}
	c.focusedOn(ids["b1"])
	wantOn(t, srv, "gone back", ids["b1"], 91, 25, "ab-700")
}

// A float that stays up over the empty project keeps the keys.
func TestPickingAnEmptyProjectUnderAFloat(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	if _, err := srv.work.Create("AB-800", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	c.show(ids["b1"], 80, 24, ids["b1"])
	shell := shellOf(t, ts, ids["harness"])
	c.over(srv, shell, ids["b1"])
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-800"})
	c.took()
	w := window(srv)
	if w.focusedNow() != shell || !w.shows(shell) || w.shows(ids["b1"]) || srv.shownInWindow(ids["b1"]) {
		t.Fatalf("focus on %q, shell shown %v, b1 shown %v", w.focusedNow(), w.shows(shell), w.shows(ids["b1"]))
	}
	ts.Close(shell)
	eventually(t, 5*time.Second, "the shell to go", func() bool { return w.focusedNow() != shell })
	if w.focusedNow() != "" || w.projectNow() != "ab-800" {
		t.Fatalf("on %q in %q, want none in ab-800", w.focusedNow(), w.projectNow())
	}
}

// What b1 needs A for while A looks at an empty project reaches them, and
// what it offers waits until they're back.
func TestWhatTheTabLeftForAnEmptyProjectNeeds(t *testing.T) {
	srv, ts, ids, c, _ := emptyProject(t, true)
	c.took()
	n := &notified{}
	srv.notify = n.notify
	b1 := ids["b1"]
	set := ts.cfg()
	set.Notify, set.Notifications = true, everyKind
	ts.setSettings(set)
	pid := pidOf(ts, b1)
	mustTake(t, ts, b1, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: t.TempDir()})
	mustTake(t, ts, b1, pid, claude.Event{Name: "Notification", SessionID: "s1", Message: "Approve?"})
	if got := n.take(); len(got) != 1 {
		t.Errorf("notified %q, want once", got)
	}
	if got, fail := lookCall(t, srv, b1, "Which region?"); got != "flagged" || fail != "" {
		t.Errorf("look answered %q, %q", got, fail)
	}
	if got := n.take(); len(got) != 1 {
		t.Errorf("a flag after the question notified %q, want once", got)
	}
	if line, _ := look(ts, b1); line != "Which region?" {
		t.Errorf("b1's line is %q", line)
	}
	file := filepath.Join(t.TempDir(), "plan.md")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.offer(b1, file, 0); err != nil {
		t.Fatal(err)
	}
	c.none("an offer or a note", 200*time.Millisecond, func(m protocol.Message) bool {
		return m.Type == protocol.TypeOffer || m.Type == protocol.TypeNote
	})
	c.show(b1, 80, 24, b1)
	c.next("the note", func(m protocol.Message) bool { return m.Type == protocol.TypeNote && m.Tab == b1 })
	c.next("the offer", func(m protocol.Message) bool { return m.Type == protocol.TypeOffer && m.Tab == b1 })
}

// A goto and A picking an empty project are taken at once, the goto with a
// step still to come as the pick is made. The window ends on the tab in its
// project, or on none in the empty one: never in the tab's project with
// nothing open.
func TestAGotoAsAPicksAnEmptyProject(t *testing.T) {
	pick := protocol.Message{Type: protocol.TypeProject, Project: "ab-800"}
	start := func(t *testing.T) (*Server, *client, string) {
		srv, _, ids, c := projectWindow(t)
		if _, err := srv.work.Create("AB-800", "", time.Now()); err != nil {
			t.Fatal(err)
		}
		c.show(ids["a2"], 80, 24, ids["a2"])
		c.inProjectNow("ab-616")
		return srv, window(srv), ids["b1"]
	}
	t.Run("the pick is last", func(t *testing.T) {
		_, w, b1 := start(t)
		w.mu.Lock()
		w.focusLocked(b1, 80, 24)
		w.mu.Unlock()
		w.switchProject(pick)
		w.follow(b1) // the goto's last step
		if w.focusedNow() != "" || w.projectNow() != "ab-800" {
			t.Fatalf("on %q in %q, want none in ab-800", w.focusedNow(), w.projectNow())
		}
	})
	t.Run("the goto is last", func(t *testing.T) {
		_, w, b1 := start(t)
		w.switchProject(pick) // in one step, so the goto is before or after all of it
		w.goTo(b1)
		if w.focusedNow() != b1 || w.projectNow() != "ab-700" {
			t.Fatalf("on %q in %q, want b1 in ab-700", w.focusedNow(), w.projectNow())
		}
	})
	t.Run("at the same moment", func(t *testing.T) {
		_, w, b1 := start(t)
		for range 200 {
			went := make(chan struct{})
			go func() { defer close(went); w.goTo(b1) }()
			w.switchProject(pick)
			<-went
			if on, in := w.focusedNow(), w.projectNow(); (on != b1 || in != "ab-700") && (on != "" || in != "ab-800") {
				t.Fatalf("on %q in %q, want b1 in ab-700 or none in ab-800", on, in)
			}
		}
	})
}

// A change to the tab a goto has just taken the window to, handled as A
// picks an empty project, doesn't take the window back there.
func TestAChangeToTheTabLeftAsAPicksAnEmptyProject(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	if _, err := srv.work.Create("AB-800", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("ab-616")
	w, b1 := window(srv), ids["b1"]
	bad := 0
	for range 300 {
		w.mu.Lock()
		w.followed = "ab-616" // the goto is yet to follow b1
		w.focusLocked(b1, 80, 24)
		w.mu.Unlock()
		stop, stopped := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(stopped)
			for {
				select {
				case <-stop:
					return
				default:
					w.followMoved(b1)
				}
			}
		}()
		w.switchProject(protocol.Message{Type: protocol.TypeProject, Project: "ab-800"})
		close(stop)
		<-stopped
		if w.focusedNow() != "" || w.projectNow() != "ab-800" {
			bad++
		}
	}
	if bad > 0 {
		t.Errorf("%d of 300 picks were undone", bad)
	}
}
