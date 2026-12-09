package server

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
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
