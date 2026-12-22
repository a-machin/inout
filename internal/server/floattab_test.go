package server

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/work"
)

// This file tests what a window showing a project's own tabs in a float
// needs: opening one without going to it, a tab in a float leaving the window
// where it is, and a program saying it had no use for esc.

// fixedTabs are the messages for a project's own tabs. Each tab's kind is its
// message's type.
var fixedTabs = []string{protocol.TypeForum, protocol.TypeBoard, protocol.TypeNotes}

// tabsOfKind is project's tabs of kind.
func tabsOfKind(ts *Tabs, kind, project string) (ids []string) {
	for _, tab := range ts.List() {
		if r := tab.Record; r.Kind == kind && r.ProjectID == project {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

// stayedFor waits for the answer to the ask named id, checking that the
// window had a list with the tab first, and was never taken to another tab.
func (c *testClient) stayedFor(id string) protocol.Message {
	c.t.Helper()
	var listed []string
	answer := c.next("the answer to "+id, func(m protocol.Message) bool {
		switch {
		case m.Type == protocol.TypeTabs:
			listed = tabIDs(m.Tabs)
		case m.Type == protocol.TypeScreen && m.Focused != "":
			c.t.Fatalf("%s took the window to %s", id, m.Focused)
		}
		return m.ID == id
	})
	if answer.Type != protocol.TypeError && !slices.Contains(listed, answer.Tab) {
		c.t.Fatalf("answered %s with tab %q before a list with it: %v", id, answer.Tab, listed)
	}
	return answer
}

func TestStayOpensTheTabAndLeavesTheWindow(t *testing.T) {
	for _, kind := range fixedTabs {
		t.Run(kind, func(t *testing.T) {
			srv, ts, ids, c := projectWindow(t)
			for _, p := range []string{"sd-616", "sd-700"} {
				if err := os.MkdirAll(paths.ProjectDir(p), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			c.show(ids["a2"], 80, 24, ids["a2"])
			in, shown := false, false // they come in either order
			c.next("a2's screen, in its project", func(m protocol.Message) bool {
				in = in || m.Type == protocol.TypeTabs && m.Project == "sd-616"
				shown = shown || m.Type == protocol.TypeScreen && m.Tab == ids["a2"]
				return in && shown
			})

			first := ""
			for _, ask := range []struct{ id, project string }{{"new", "sd-616"}, {"again", "sd-616"}, {"another", "sd-700"}} {
				c.send(protocol.Message{Type: kind, ID: ask.id, Project: ask.project, Stay: true})
				got := c.stayedFor(ask.id)
				if open := tabsOfKind(ts, kind, ask.project); got.Type != kind || got.Project != ask.project || !slices.Equal(open, []string{got.Tab}) {
					t.Fatalf("%s: answered %+v, with %v open", ask.id, got, open)
				}
				if ask.id == "new" {
					first = got.Tab
				} else if same := got.Tab == first; same != (ask.id == "again") {
					t.Fatalf("%s: answered %s, after %s", ask.id, got.Tab, first)
				}
			}
			time.Sleep(50 * time.Millisecond) // for a move that comes after the answer
			wantOn(t, srv, "after asking", ids["a2"], 80, 24, "sd-616")
		})
	}
}

// The top level has notes to open, and no forum or board.
func TestStayAtTheTopLevel(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	if err := os.MkdirAll(paths.Harness(), 0o700); err != nil {
		t.Fatal(err)
	}
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	for _, kind := range fixedTabs {
		c.send(protocol.Message{Type: kind, ID: kind + "-top", Stay: true})
		got := c.stayedFor(kind + "-top")
		if kind == protocol.TypeNotes {
			if got.Type != kind || got.Project != "" || !slices.Equal(tabsOfKind(ts, kind, ""), []string{got.Tab}) {
				t.Errorf("notes: answered %+v", got)
			}
		} else if got.Type != protocol.TypeError || !strings.Contains(got.Text, "top level has no "+kind) {
			t.Errorf("%s: answered %+v, want it refused", kind, got)
		}
	}
	wantOn(t, srv, "after asking", ids["a2"], 80, 24, "sd-616")
}

func TestStayFailsForAnArchivedProject(t *testing.T) {
	srv, ts, _, c := projectWindow(t)
	if err := srv.work.Archive("sd-700"); err != nil {
		t.Fatal(err)
	}
	for _, kind := range fixedTabs {
		c.send(protocol.Message{Type: kind, ID: kind + "-1", Project: "sd-700", Stay: true})
		if got := c.stayedFor(kind + "-1"); got.Type != protocol.TypeError || !strings.Contains(got.Text, "is archived") {
			t.Errorf("%s: answered %+v, want it refused", kind, got)
		}
		if open := tabsOfKind(ts, kind, "sd-700"); len(open) != 0 {
			t.Errorf("%s: tabs %v opened for an archived project", kind, open)
		}
	}
}

// The window says when it shows the forum, so opening it with Stay leaves
// its posts new. Going to it doesn't.
func TestStayLeavesTheForumsPostsNew(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	if err := os.MkdirAll(paths.ProjectDir("sd-616"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.postToForum("sd-616", work.Post{From: work.From{Key: aKey}, Kind: "note", Text: "Hello"}); err != nil {
		t.Fatal(err)
	}
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	seen := func() int { p, _ := srv.work.Get("sd-616"); return p.ForumSeen }
	c.send(protocol.Message{Type: protocol.TypeForum, ID: "f1", Project: "sd-616", Stay: true})
	forum := c.stayedFor("f1").Tab
	if n := seen(); n != 0 {
		t.Fatalf("%d posts seen after opening the forum with Stay, want 0", n)
	}
	c.send(protocol.Message{Type: protocol.TypeForum, ID: "f2", Project: "sd-616"})
	c.focusedOn(forum)
	if n := seen(); n != 1 {
		t.Fatalf("%d posts seen after going to the forum, want 1", n)
	}
}

func TestNotesWithoutStayGoesThere(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	if err := os.MkdirAll(paths.ProjectDir("sd-700"), 0o700); err != nil {
		t.Fatal(err)
	}
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	c.send(protocol.Message{Type: protocol.TypeNotes, ID: "n1", Project: "sd-700"})
	notes := c.movedTo("", "sd-700")
	if r := ts.Get(notes).Record; r.Kind != "notes" || r.ProjectID != "sd-700" {
		t.Fatalf("moved to %+v", r)
	}
	c.none("an answer, though the window was moved", 200*time.Millisecond, func(m protocol.Message) bool { return m.ID == "n1" })
}

// A tab shown over another leaves the window in the project of the one under
// it, or where it was with nothing under it.
func TestFloatTabDoesNotMoveTheWindow(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	if _, err := srv.work.Create("SD-800", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	wantIn := func(when, project string) {
		t.Helper()
		if got := window(srv).projectNow(); got != project {
			t.Fatalf("%s: the window is in %q, want %q", when, got, project)
		}
	}
	for _, name := range []string{"b1", "top", "harness"} {
		c.over(srv, ids[name], ids["a2"])
		wantIn(name+" over a2", "sd-616")
	}

	// It ending goes back to the tab under it.
	c.over(srv, ids["b1"], ids["a2"])
	ts.Close(ids["b1"])
	c.focusedOn(ids["a2"])
	wantOn(t, srv, "b1 ended", ids["a2"], 80, 24, "sd-616")

	// A window that connects again with one up is where the tab under it is.
	c.conn.Close()
	eventually(t, 5*time.Second, "the window to go", func() bool { return len(srv.clientsNow()) == 0 })
	c = pipeClient(t, srv)
	c.hello()
	c.over(srv, ids["b2"], ids["a2"])
	wantIn("connected again", "sd-616")

	// In a project with no tabs there's nothing under it.
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "sd-800"})
	c.inProjectNow("sd-800")
	c.over(srv, ids["b2"], "")
	wantIn("b2 over nothing", "sd-800")

	// Gone to, it moves the window as any tab does.
	c.show(ids["b2"], 80, 24, ids["b2"])
	c.inProjectNow("sd-700")
}

func TestFloatTabIsNotTheLastTab(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	inProject(ts, ids["top"], "sd-616", "", "", "") // a second session there that isn't its main agent
	lastIs := func(when, project, want string) {
		t.Helper()
		eventually(t, 5*time.Second, "the last tabs to be saved", srv.lastTabs.idle)
		if p, _ := srv.work.Get(project); p.LastTab != want {
			t.Fatalf("%s: %s's last tab is %q, want %q", when, project, p.LastTab, want)
		}
	}
	c.show(ids["b2"], 80, 24, ids["b2"])
	c.inProjectNow("sd-700")
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	lastIs("on a2", "sd-616", ids["a2"])
	c.over(srv, ids["top"], ids["a2"])
	lastIs("with one of its own over a2", "sd-616", ids["a2"])
	c.over(srv, ids["b1"], ids["a2"])
	lastIs("with another project's over a2", "sd-700", ids["b2"])
	lastIs("with another project's over a2", "sd-616", ids["a2"])
}

func TestEscUnusedReachesOnlyWindowsShowingIt(t *testing.T) {
	srv, _, ids, on := projectWindow(t)
	main, a2 := ids["main"], ids["a2"]
	on.show(main, 80, 24, main)
	inFloat, under, elsewhere, covered := pipeClient(t, srv), pipeClient(t, srv), pipeClient(t, srv), pipeClient(t, srv)
	for _, w := range []*testClient{inFloat, under, elsewhere, covered} {
		w.hello()
	}
	inFloat.show(main, 80, 24, a2, main)
	under.show(a2, 80, 24, main, a2)
	elsewhere.show(a2, 80, 24, a2)
	covered.send(protocol.Message{Type: protocol.TypeShow, Shown: []protocol.ShownTab{{Tab: main, Cols: 80, Rows: 24}}, Focused: main, Covered: true})
	showing := func(id string) (n int) {
		for _, w := range srv.windows() {
			if w.shows(id) {
				n++
			}
		}
		return n
	}
	eventually(t, 5*time.Second, "every window to show its tabs", func() bool { return showing(main) == 4 && showing(a2) == 3 })

	if got, errText := opCall(t, srv, "esc-unused", main, nil); errText != "" || got != "ok" {
		t.Fatalf("esc-unused: %q %q", got, errText)
	}
	isEsc := func(m protocol.Message) bool { return m.Type == protocol.TypeEscUnused }
	for name, w := range map[string]*testClient{"on it": on, "with it in a float": inFloat, "with it under a float": under} {
		if m := w.next("esc-unused in the window "+name, isEsc); m.Tab != main {
			t.Errorf("the window %s was told of %q, want %q", name, m.Tab, main)
		}
	}
	elsewhere.none("esc-unused for a tab it doesn't show", 200*time.Millisecond, isEsc)
	covered.none("esc-unused with a page over the tab", 50*time.Millisecond, isEsc)

	// No window showing it isn't the program's mistake: A may have just left.
	if got, errText := opCall(t, srv, "esc-unused", ids["b1"], nil); errText != "" || got != "ok" {
		t.Errorf("with no window on it: %q %q", got, errText)
	}
	on.none("esc-unused for a tab no window shows", 200*time.Millisecond, isEsc)
	if _, errText := opCall(t, srv, "esc-unused", "", nil); !strings.Contains(errText, "InOut tab") {
		t.Errorf("from outside InOut: %q", errText)
	}
}

// Switching project goes by the tab under a float, not the one in it: the
// window goes to a tab of the project's even with another of its tabs up.
func TestSwitchingProjectUnderAFloatTab(t *testing.T) {
	for _, tc := range []struct{ name, float, project, want string }{
		{"a project's tab", "b1", "sd-700", "b2"},
		{"the main harness", "harness", "", "harness"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, ids, c := projectWindow(t)
			c.show(ids["b2"], 80, 24, ids["b2"]) // sd-700's last tab
			c.inProjectNow("sd-700")
			c.show(ids["a2"], 80, 24, ids["a2"])
			c.inProjectNow("sd-616")
			c.over(srv, ids[tc.float], ids["a2"])
			c.send(protocol.Message{Type: protocol.TypeProject, Project: tc.project})
			c.movedTo(ids[tc.want], tc.project)
			wantOn(t, srv, "after the switch", ids[tc.want], 80, 24, tc.project)
		})
	}

	// With the tab under it in the project already, nothing moves.
	srv, _, ids, c := projectWindow(t)
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	c.over(srv, ids["b1"], ids["a2"])
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "sd-616"})
	c.none("a move to another tab", 200*time.Millisecond, func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Focused != "" })
	if w := window(srv); w.focusedNow() != ids["b1"] || w.projectNow() != "sd-616" {
		t.Fatalf("on %q in %q, want b1 still over a2 in sd-616", w.focusedNow(), w.projectNow())
	}
}

// A tab that has ended, or notes that are closing, by the time the answer goes
// is in no list, so the ask fails.
func TestStayFailsForATabThatHasGone(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	if err := os.MkdirAll(paths.ProjectDir("sd-616"), 0o700); err != nil {
		t.Fatal(err)
	}
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	forum, err := srv.ensureForumTab("sd-616")
	if err != nil {
		t.Fatal(err)
	}
	closeAndWait(t, ts, forum)
	notes, err := srv.ensureNotesTab("sd-616")
	if err != nil {
		t.Fatal(err)
	}
	// As leaveLocked leaves it, with its editor still to end.
	ts.mu.Lock()
	ts.tabs[notes].leaving = true
	ts.mu.Unlock()
	for kind, tab := range map[string]string{protocol.TypeForum: forum, protocol.TypeNotes: notes} {
		window(srv).goToOrStay(protocol.Message{Type: kind, ID: kind + "-1", Project: "sd-616", Stay: true}, tab)
		if got := c.stayedFor(kind + "-1"); got.Type != protocol.TypeError || got.Text == "" {
			t.Errorf("%s: answered %+v, want it refused", kind, got)
		}
	}
	wantOn(t, srv, "after asking", ids["a2"], 80, 24, "sd-616")
}

// A window showing the tab is told its program used the esc.
func TestEscUsedIsToldToTheWindow(t *testing.T) {
	srv, _, ids, on := projectWindow(t)
	main := ids["main"]
	on.show(main, 80, 24, main)
	eventually(t, 5*time.Second, "the window to show it", func() bool {
		return slices.ContainsFunc(srv.windows(), func(w *client) bool { return w.shows(main) })
	})
	if got, errText := opCall(t, srv, "esc-used", main, nil); errText != "" || got != "ok" {
		t.Fatalf("esc-used: %q %q", got, errText)
	}
	on.next("esc-used", func(m protocol.Message) bool { return m.Type == protocol.TypeEscUsed && m.Tab == main })
}
