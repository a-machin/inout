package server

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/testprocs"
	"github.com/AaronMachin/inout/internal/work"
)

func TestMainIDListedTab(t *testing.T) {
	_, ts, _ := harnessTabServer(t)
	tab, err := ts.Open("", Opening{Kind: "claude", Key: "main", Project: "p", Root: true})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	if got := ts.mainID("p"); got != id {
		t.Fatalf("mainID(p) = %q, want %q", got, id)
	}
	if got := ts.mainID("q"); got != "" {
		t.Fatalf("mainID(q) = %q, want empty", got)
	}
}

func TestEnsureMainCountsAPendingMain(t *testing.T) {
	for name, pick := range map[string]func(*Tabs) map[string]store.TabRecord{
		"pending":   func(ts *Tabs) map[string]store.TabRecord { return ts.pending },
		"heldAside": func(ts *Tabs) map[string]store.TabRecord { return ts.heldAside },
	} {
		t.Run(name, func(t *testing.T) {
			_, ts, _ := harnessTabServer(t)
			ts.mu.Lock()
			m := pick(ts)
			if m == nil {
				ts.mu.Unlock()
				t.Fatal("map is nil")
			}
			m["x"] = store.TabRecord{ID: "x", ProjectID: "p", Key: "main", Kind: "claude"}
			ts.mu.Unlock()
			if got := ts.mainID("p"); got != "x" {
				t.Fatalf("mainID(p) = %q, want x", got)
			}
			if got := ts.mainID("q"); got != "" {
				t.Fatalf("mainID(q) = %q, want empty", got)
			}
		})
	}
}

// standingServer is a harness-tab server with a project store open.
func standingServer(t *testing.T) (*Server, *Tabs, string) {
	t.Helper()
	srv, ts, argv := harnessTabServer(t)
	w, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	srv.work = w
	return srv, ts, argv
}

// mainTabs is the listed tabs that are project's main agent.
func mainTabs(ts *Tabs, project string) []*Tab {
	var out []*Tab
	for _, tab := range ts.List() {
		if tab.Record.ProjectID == project && tab.Record.Key == "main" {
			out = append(out, tab)
		}
	}
	return out
}

func TestEnsureStandingCreatesMissing(t *testing.T) {
	srv, ts, argv := standingServer(t)
	srv.ensureStanding([]settings.StandingProject{{Name: "General", Prompt: "hello"}})
	list := srv.work.List()
	if len(list) != 1 || list[0].Name != "General" {
		t.Fatalf("projects = %+v", list)
	}
	p := list[0]
	tabs := mainTabs(ts, p.ID)
	if len(tabs) != 1 {
		t.Fatalf("main tabs = %d, want 1", len(tabs))
	}
	r := tabs[0].Record
	if r.Role != "standing" || r.Cwd != paths.ProjectDir(p.ID) {
		t.Fatalf("role %q cwd %q", r.Role, r.Cwd)
	}
	if p.Main != r.ID {
		t.Fatalf("Main = %q, want %q", p.Main, r.ID)
	}
	eventually(t, 5*time.Second, "the prompt in claude's argv", func() bool {
		b, _ := os.ReadFile(argv)
		return strings.Contains(string(b), "hello")
	})
}

func TestEnsureStandingGivesExistingProjectAMain(t *testing.T) {
	srv, ts, _ := standingServer(t)
	p, err := srv.work.Create("InOut", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	srv.ensureStanding([]settings.StandingProject{{Name: "InOut", Cwd: dir}})
	if n := len(srv.work.List()); n != 1 {
		t.Fatalf("projects = %d", n)
	}
	tabs := mainTabs(ts, p.ID)
	if len(tabs) != 1 || tabs[0].Record.Cwd != dir {
		t.Fatalf("main tabs = %+v", tabs)
	}
}

func TestEnsureStandingReusesExistingByName(t *testing.T) {
	srv, ts, _ := standingServer(t)
	p, _ := srv.work.Create("general", "", time.Now())
	srv.ensureStanding([]settings.StandingProject{{Name: "General"}})
	if n := len(srv.work.List()); n != 1 {
		t.Fatalf("projects = %d", n)
	}
	if len(mainTabs(ts, p.ID)) != 1 {
		t.Fatal("no main in the existing project")
	}
}

func TestEnsureStandingLeavesArchived(t *testing.T) {
	srv, ts, _ := standingServer(t)
	p, _ := srv.work.Create("General", "", time.Now())
	if err := srv.work.Archive(p.ID); err != nil {
		t.Fatal(err)
	}
	srv.ensureStanding([]settings.StandingProject{{Name: "General"}})
	got := srv.work.List()
	if len(got) != 1 || !got[0].Archived {
		t.Fatalf("projects = %+v", got)
	}
	if n := len(ts.List()); n != 0 {
		t.Fatalf("tabs = %d", n)
	}
}

func TestEnsureStandingTwiceOneMain(t *testing.T) {
	srv, ts, _ := standingServer(t)
	list := []settings.StandingProject{{Name: "General"}}
	srv.ensureStanding(list)
	srv.ensureStanding(list)
	p, _ := srv.work.FindByName("General")
	if n := len(mainTabs(ts, p.ID)); n != 1 {
		t.Fatalf("main tabs = %d", n)
	}
}

func TestEnsureStandingStaleMainField(t *testing.T) {
	srv, ts, _ := standingServer(t)
	p, _ := srv.work.Create("InOut", "", time.Now())
	if err := srv.work.SetMain(p.ID, "gone"); err != nil {
		t.Fatal(err)
	}
	srv.ensureStanding([]settings.StandingProject{{Name: "InOut"}})
	tabs := mainTabs(ts, p.ID)
	if len(tabs) != 1 {
		t.Fatalf("main tabs = %d", len(tabs))
	}
	if got, _ := srv.work.Get(p.ID); got.Main != tabs[0].Record.ID {
		t.Fatalf("Main = %q", got.Main)
	}
}

func TestEnsureStandingSkipsBadEntry(t *testing.T) {
	srv, ts, _ := standingServer(t)
	srv.ensureStanding([]settings.StandingProject{
		{Name: "A", Role: "nosuchrole"},
		{Name: "B", Cwd: "/no/such/dir"},
		{Name: " "},
		{Name: "C", Role: "harness"},
		{Name: "D"},
	})
	list := srv.work.List()
	if len(list) != 1 || list[0].Name != "D" {
		t.Fatalf("projects = %+v", list)
	}
	if len(mainTabs(ts, list[0].ID)) != 1 {
		t.Fatal("D has no main")
	}
}

func TestExpandHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{"~": home, "~/x": home + "/x", "/a": "/a", "~x": "~x"} {
		if got := expandHome(in); got != want {
			t.Errorf("expandHome(%q) = %q, want %q", in, got, want)
		}
	}
}

// startStandingServer sets up a server that opens the harness and a standing
// General project, with the fake claude on PATH.
func startStandingServer(t *testing.T) (string, settings.Settings) {
	t.Helper()
	dir := setup(t)
	harnessAtStart, standingAtStart = true, true
	t.Cleanup(func() { harnessAtStart, standingAtStart = false, false })
	if err := roles.InstallBuiltins(paths.Roles()); err != nil {
		t.Fatal(err)
	}
	bin, err := testprocs.FakeClaude(filepath.Join(dir, "fakebin"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	s := testSettings
	s.StandingProjects = []settings.StandingProject{{Name: "General"}}
	return dir, s
}

// generalMains is the main tabs in tabs, with the harness left out.
func generalMains(tabs []protocol.TabInfo) []string {
	var out []string
	for _, tab := range tabs {
		if tab.Key == "main" && tab.ProjectID != "" {
			out = append(out, tab.ID)
		}
	}
	return out
}

// waitGeneralMain waits for a tab list with the harness and one main.
func waitGeneralMain(c *testClient, tabs []protocol.TabInfo) []protocol.TabInfo {
	ok := func(tabs []protocol.TabInfo) bool { return len(tabs) == 2 && len(generalMains(tabs)) == 1 }
	if ok(tabs) {
		return tabs
	}
	return c.next("the harness and General's main", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && ok(m.Tabs)
	}).Tabs
}

func TestRunStandingNoDuplicateAfterRestart(t *testing.T) {
	dir, s := startStandingServer(t)
	srv := runServerWith(t, dir, s)
	c := dial(t)
	tabs := waitGeneralMain(c, c.hello())
	want := tabIDs(tabs)
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)

	runServerWith(t, dir, s)
	dial(t).helloRestored(want...)
	time.Sleep(time.Second) // time for a second main to open, if one would
	tabs = dial(t).hello()
	if len(tabs) != 2 || len(generalMains(tabs)) != 1 {
		t.Fatalf("after the restart the tabs are %+v, want the harness and one main", tabs)
	}
	w, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(w.List()); n != 1 {
		t.Fatalf("%d projects after the restart, want 1: %+v", n, w.List())
	}
}

func TestRunStandingReopensClosedMain(t *testing.T) {
	dir, s := startStandingServer(t)
	srv := runServerWith(t, dir, s)
	c := dial(t)
	first := generalMains(waitGeneralMain(c, c.hello()))[0]
	c.send(protocol.Message{Type: protocol.TypeClose, Tab: first})
	c.next("the main to go", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && !slices.Contains(tabIDs(m.Tabs), first)
	})
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)

	runServerWith(t, dir, s)
	c = dial(t)
	tabs := c.hello()
	if g := generalMains(tabs); len(g) != 1 || g[0] == first {
		tabs = c.next("a new General main", func(m protocol.Message) bool {
			g := generalMains(m.Tabs)
			return m.Type == protocol.TypeTabs && len(g) == 1 && g[0] != first
		}).Tabs
	}
	if g := generalMains(tabs); len(g) != 1 || g[0] == first {
		t.Fatalf("mains after the restart %v, want one other than %s", g, first)
	}
}

// A main agent whose program ended while no server ran is saved as a tab, so
// it must be found gone, and not taken for one coming back, before the start
// asks whether the project has a main agent.
func TestRunStandingReplacesAMainFoundEnded(t *testing.T) {
	dir, s := startStandingServer(t)
	harnessAtStart = false
	s.ReopenTabs = true
	w, err := work.Open(paths.ProjectsFile())
	must(t, err)
	p, err := w.Create("General", "", time.Now())
	must(t, err)
	exit := paths.HolderExit("gone1")
	must(t, os.MkdirAll(filepath.Dir(exit), 0o700))
	must(t, os.WriteFile(exit, []byte(`{"code":0}`+"\n"), 0o600))
	// Tabs ahead of it, so it's still waiting its turn as the server starts.
	var recs []store.TabRecord
	for i := range 8 {
		recs = append(recs, store.TabRecord{ID: fmt.Sprintf("shell%d", i), Kind: "shell", Cwd: dir, Argv: []string{"/bin/sh"}, Order: i})
	}
	recs = append(recs, store.TabRecord{ID: "gone1", Kind: "claude", Role: "standing", Key: "main", ProjectID: p.ID, Cwd: dir, Order: 8})
	must(t, store.Save(paths.Tabs(), recs))

	runServerWith(t, dir, s)
	c := dial(t)
	isNew := func(tabs []protocol.TabInfo) bool {
		g := generalMains(tabs)
		return len(g) == 1 && g[0] != "gone1"
	}
	if !isNew(c.hello()) {
		c.next("a new General main", func(m protocol.Message) bool { return m.Type == protocol.TypeTabs && isNew(m.Tabs) })
	}
}

func TestEnsureStandingEmptyListDoesNothing(t *testing.T) {
	for name, list := range map[string][]settings.StandingProject{
		"nil":   nil,
		"empty": {},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, _ := standingServer(t)
			srv.ensureStanding(list)
			if n := len(srv.work.List()); n != 0 {
				t.Fatalf("projects = %d", n)
			}
			if n := len(ts.List()); n != 0 {
				t.Fatalf("tabs = %d", n)
			}
		})
	}
}

// A closed main brought back from tab history is the project's main only
// when the project has none; otherwise it is an ordinary session.
func TestReopenClosedMainWhenProjectHasAnother(t *testing.T) {
	srv, ts, _ := standingServer(t)
	p, _ := srv.work.Create("General", "", time.Now())
	e := settings.StandingProject{Name: "General"}
	first, err := srv.ensureMain(p, e)
	if err != nil || first == "" {
		t.Fatalf("first main %q, %v", first, err)
	}
	closeAndWait(t, ts, first)
	second, err := srv.ensureMain(p, e)
	if err != nil || second == "" {
		t.Fatalf("second main %q, %v", second, err)
	}
	got, err := ts.Reopen(first, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Tab.Record.Key != "" {
		t.Fatalf("reopened key %q, want none", got.Tab.Record.Key)
	}
	if got.Tab.Record.ProjectID != p.ID {
		t.Fatalf("reopened project %q, want %q", got.Tab.Record.ProjectID, p.ID)
	}
	if mains := mainTabs(ts, p.ID); len(mains) != 1 || mains[0].Record.ID != second {
		t.Fatalf("main tabs = %+v, want only %s", mains, second)
	}
}

func TestReopenClosedMainWhenProjectHasNone(t *testing.T) {
	srv, ts, _ := standingServer(t)
	p, _ := srv.work.Create("General", "", time.Now())
	first, err := srv.ensureMain(p, settings.StandingProject{Name: "General"})
	if err != nil || first == "" {
		t.Fatalf("main %q, %v", first, err)
	}
	closeAndWait(t, ts, first)
	got, err := ts.Reopen(first, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Tab.Record.Key != "main" {
		t.Fatalf("reopened key %q, want main", got.Tab.Record.Key)
	}
	if n := len(mainTabs(ts, p.ID)); n != 1 {
		t.Fatalf("main tabs = %d", n)
	}
}
