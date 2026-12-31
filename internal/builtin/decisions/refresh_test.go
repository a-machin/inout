package decisions

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/calls"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
)

// Opening a file costs milliseconds on a Mac with some security software, so a
// refresh opens only what changed: with nothing changed, nothing, however
// many decisions, sessions and repositories there are. What it shows is
// still what is on disk now.
func TestARefreshOpensOnlyWhatChanged(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := store.Root(home)
	fillStore(t, home, 3, 20)
	record := func(repo, session, title, now string) {
		t.Helper()
		if err := store.WriteSession(filepath.Join(root, repo), &store.SessionRecord{Version: 1, Session: session, Title: title, Now: &store.SessionNow{Text: now}}); err != nil {
			t.Fatal(err)
		}
	}
	repo := "repo0-00000000"
	for _, s := range []string{"s0-0", "s1-0", "s2-0"} {
		record("repo"+s[1:2]+"-0000000"+s[1:2], s, "Title of "+s, "building")
	}
	// What was only just written is read again, so make it all older.
	old := time.Now().Add(-time.Hour)
	filepath.WalkDir(root, func(p string, _ fs.DirEntry, _ error) error { return os.Chtimes(p, old, old) })

	tab := tabRecord{ID: "t1", Number: 1, Session: "s0-0", ProjectID: "p", ProjectName: "p", Key: "main"}
	ar := newAround(quietHost{}, root, func() ([]store.Located, int, error) { return readEvery(home) }, func() time.Time { return time.Time{} }, realClock{})
	ar.tabs["t1"] = tab
	look := func() (w world, every []pane.Project, o *pane.Overlay) {
		t.Helper()
		ar.refresh(false)
		ar.signature(time.Time{}) // the poll
		e, _, ok := ar.Last(time.Time{})
		if !ok {
			t.Fatal("around has no last read")
		}
		w = world{root: root, tabs: ar.Tabs(), every: e, title: tools.SessionTitle, step: func(string, string) int { return 2 }}
		return w, everyFor(w), overlayFor(w, "t1", nil)
	}
	look()
	opensNothing(t, "a refresh", func() { look() })

	// A new decision, an answer and a session's new title all show at once.
	st := store.Open(filepath.Join(root, repo))
	if err := st.Add(&store.Decision{Version: 1, Session: "s0-0", Section: "needs-you", Kind: "choice", Title: "New", State: "open"}); err != nil {
		t.Fatal(err)
	}
	d, err := st.Read("d10")
	if err != nil {
		t.Fatal(err)
	}
	d.State = "ready"
	if err := st.Write(d); err != nil {
		t.Fatal(err)
	}
	record("repo1-00000001", "s1-0", "Another title", "testing")
	record(repo, "s0-0", "Mine", "reviewing")
	w, every, o := look()
	states := map[string]string{}
	for _, l := range w.every {
		if l.Repo == repo {
			states[l.Decision.ID] = l.Decision.State
		}
	}
	if states["d21"] != "open" || states["d10"] != "ready" {
		t.Errorf("d21 is %q and d10 %q, want open and ready", states["d21"], states["d10"])
	}
	names := map[string]string{}
	for _, p := range every {
		for _, tb := range p.Tabs {
			names[tb.Session] = tb.Name
		}
	}
	if names["s1-0"] != "Another title" {
		t.Errorf("s1-0 is called %q", names["s1-0"])
	}
	for _, g := range o.Groups {
		if g.Session == "s0-0" && (g.Now != "reviewing" || g.Project == nil || g.Project.Harness != "reviewing") {
			t.Errorf("s0-0 says %q, its project %+v, want reviewing", g.Now, g.Project)
		}
	}
}

// opensNothing fails unless f opens no file or folder. It has a few goes, as
// the count is the whole process's and another test's serve may be stopping.
func opensNothing(t *testing.T, what string, f func()) {
	t.Helper()
	var n int64
	for range 5 {
		was := store.Opens()
		f()
		if n = store.Opens() - was; n == 0 {
			return
		}
	}
	t.Errorf("%s with nothing changed opened %d files and folders, want none", what, n)
}

// Each read a refresh or a tool call makes goes through what the store
// keeps: it is counted the first time and opens nothing the second.
func TestEveryReadIsKept(t *testing.T) {
	const repo, session = "repo0-00000000", "s0-0"
	for _, c := range []struct {
		name  string
		opens int64 // at least, the first time
		read  func(home, root, data string)
	}{
		{"the poll", 3, func(home, root, _ string) {
			(&around{root: root}).signature(time.Time{})
		}},
		{"every decision's folders", 3 + 40, func(home, _, _ string) { newEveryCache().Every(home) }},
		{"a tool's decisions", 1 + 20, func(_, root, _ string) { store.Open(filepath.Join(root, repo)).All() }},
		{"a session's title", 1, func(_, root, _ string) { tools.SessionTitle(filepath.Join(root, repo), session) }},
		{"the harness", 2, func(_, root, _ string) { harnessSummary(root, session) }},
		{"the looks", 1, func(_, _, data string) { NewLooked(data).All() }},
		{"the last look", 1, func(_, _, data string) { calls.NewSeen(data).LastLooked() }},
		{"the steps", 1, func(_, _, data string) { threshold.NewSteps(data).For("", "p") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, data := t.TempDir(), t.TempDir()
			fillStore(t, home, 2, 20)
			if err := NewLooked(data).Mark([]string{session}, time.Now()); err != nil {
				t.Fatal(err)
			}
			if err := calls.NewSeen(data).Looked(time.Now()); err != nil {
				t.Fatal(err)
			}
			if err := threshold.NewSteps(data).SetProject("p", 3); err != nil {
				t.Fatal(err)
			}
			old := time.Now().Add(-time.Hour)
			for _, dir := range []string{home, data} {
				filepath.WalkDir(dir, func(p string, _ fs.DirEntry, _ error) error { return os.Chtimes(p, old, old) })
			}
			read := func() { c.read(home, store.Root(home), data) }
			was := store.Opens()
			read()
			if n := store.Opens() - was; n < c.opens {
				t.Errorf("the first read opened %d through the store, want %d or more", n, c.opens)
			}
			opensNothing(t, c.name, read)
		})
	}
}

// Each read is the caller's own to change.
func TestTwoReadsShareNothing(t *testing.T) {
	home := t.TempDir()
	fillStore(t, home, 1, 2)
	st := store.Open(filepath.Join(store.Root(home), "repo0-00000000"))
	time.Sleep(60 * time.Millisecond) // so that it is kept
	st.All()
	first, _, _ := st.All()
	again, _, _ := st.All()
	first[0].Options[0].Label = "changed"
	if again[0].Options[0].Label != "One" {
		t.Error("two reads share a decision")
	}
}
