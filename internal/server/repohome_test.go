package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/work"
)

func TestRepoProjects(t *testing.T) {
	srv, _, _ := harnessTabServer(t)
	st, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	srv.work = st
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"One", "Elsewhere", "Gone", "Home"} {
		_, err := st.Create(name, "", time.Unix(1, 0))
		must(err)
	}
	must(st.SetRepo("one", "/r"))
	must(st.SetRepo("elsewhere", "/other"))
	must(st.SetRepo("gone", "/r"))
	must(st.Archive("gone"))
	must(st.SetHome("home", "/r"))
	var got []string
	for _, p := range srv.repoProjects("/r") {
		got = append(got, p.ID)
	}
	if want := []string{"home", "one"}; !slices.Equal(got, want) {
		t.Fatalf("repoProjects(/r) = %v, want %v", got, want)
	}
	if got := srv.repoProjects(""); got != nil {
		t.Fatalf("repoProjects of no repo = %v, want none", got)
	}
}

// memoryOf is what's in project's memory.md, "none" without one.
func memoryOf(project string) string {
	b, err := os.ReadFile(filepath.Join(paths.ProjectDir(project), "memory.md"))
	if err != nil {
		return "none"
	}
	return string(b)
}

// A standing project whose cwd is in a git repo is that repo's home from
// launch, a worktree counting as its main checkout, and its main agent
// starts in the repo role.
func TestEnsureStandingMakesARepoHome(t *testing.T) {
	repo := gitRepo(t, "app")
	sub := filepath.Join(repo, "sub")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	wt := repo + "-wt"
	gitIn(t, repo, "worktree", "add", "-q", wt, "-b", "wt")
	for name, cwd := range map[string]string{"root": repo, "subfolder": sub, "worktree": wt} {
		t.Run(name, func(t *testing.T) {
			srv, ts, _ := standingServer(t)
			srv.ensureStanding([]settings.StandingProject{{Name: "App", Cwd: cwd}})
			p, ok := srv.work.HomeOf(repo)
			if !ok || p.Name != "App" {
				t.Fatalf("home of %s is %+v (%v), want App", repo, p, ok)
			}
			tabs := mainTabs(ts, p.ID)
			if len(tabs) != 1 || tabs[0].Record.Role != "repo" || tabs[0].Record.Cwd != cwd {
				t.Fatalf("main tabs %+v, want one in the repo role in %s", tabs, cwd)
			}
			if got := memoryOf(p.ID); !strings.Contains(got, "\n## For good\n") || !strings.Contains(got, "\n## For now\n") {
				t.Fatalf("memory.md is %q", got)
			}
		})
	}
}

// A repo has one home: the first entry in it. The second still starts, as
// an ordinary standing project. A role an entry names is kept, and a cwd
// outside git, or none, makes no home.
func TestEnsureStandingHomesOnlyTheFirst(t *testing.T) {
	repo, other := gitRepo(t, "app"), gitRepo(t, "other")
	srv, ts, _ := standingServer(t)
	srv.ensureStanding([]settings.StandingProject{
		{Name: "App", Cwd: repo}, {Name: "App too", Cwd: repo}, {Name: "Other", Cwd: other, Role: "builder"},
		{Name: "Plain", Cwd: t.TempDir()}, {Name: "General"},
	})
	want := map[string][2]string{"App": {repo, "repo"}, "App too": {"", "standing"}, "Other": {other, "builder"},
		"Plain": {"", "standing"}, "General": {"", "standing"}}
	list := srv.work.List()
	if len(list) != len(want) {
		t.Fatalf("projects %+v", list)
	}
	for _, p := range list {
		tabs := mainTabs(ts, p.ID)
		if len(tabs) != 1 {
			t.Fatalf("%s has %d main agents", p.Name, len(tabs))
		}
		if got := [2]string{p.Home, tabs[0].Record.Role}; got != want[p.Name] {
			t.Errorf("%s has home and role %v, want %v", p.Name, got, want[p.Name])
		}
		if (memoryOf(p.ID) != "none") != (p.Home != "") {
			t.Errorf("%s (home %q) has memory %q", p.Name, p.Home, memoryOf(p.ID))
		}
	}
}

// A launch leaves what's there: a running main agent's role, a memory
// already written, and the home of a project whose entry now points
// somewhere else.
func TestEnsureStandingLeavesWhatIsThere(t *testing.T) {
	repo, other := gitRepo(t, "app"), gitRepo(t, "other")
	srv, ts, _ := standingServer(t)
	srv.ensureStanding([]settings.StandingProject{{Name: "App"}})
	p, _ := srv.work.FindByName("App")
	if err := os.WriteFile(filepath.Join(paths.ProjectDir(p.ID), "memory.md"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv.ensureStanding([]settings.StandingProject{{Name: "App", Cwd: repo}})
	srv.ensureStanding([]settings.StandingProject{{Name: "App", Cwd: other}})
	if p, _ = srv.work.Get(p.ID); p.Home != repo {
		t.Fatalf("home %q, want %q", p.Home, repo)
	}
	if tabs := mainTabs(ts, p.ID); len(tabs) != 1 || tabs[0].Record.Role != "standing" {
		t.Fatalf("main tabs %+v, want the standing one it had", tabs)
	}
	// A checkout that has been moved: the entry's new place is its home.
	if err := os.Rename(repo, repo+"-gone"); err != nil {
		t.Fatal(err)
	}
	srv.ensureStanding([]settings.StandingProject{{Name: "App", Cwd: other}})
	if p, _ = srv.work.Get(p.ID); p.Home != other || p.Repo != other {
		t.Fatalf("after the repo moved its home is %q and repo %q, want %q", p.Home, p.Repo, other)
	}
	if got := memoryOf(p.ID); got != "mine" {
		t.Fatalf("memory.md is now %q", got)
	}
}

// A repo that has a home keeps it, even while that project is archived, and
// an entry with home false never becomes one: "Weekly improvements" isn't
// ~/inout's home whether it is listed first, or InOut is archived.
func TestEnsureStandingNeverTakesAHome(t *testing.T) {
	repo := gitRepo(t, "inout")
	no := false
	weekly := settings.StandingProject{Name: "Weekly improvements", Cwd: repo, Home: &no}
	later := settings.StandingProject{Name: "Later", Cwd: repo}
	inout := settings.StandingProject{Name: "InOut", Cwd: repo}
	srv, ts, _ := standingServer(t)
	homes := func(when string) {
		t.Helper()
		for _, p := range srv.work.List() {
			if want := map[string]string{"InOut": repo}[p.Name]; p.Home != want {
				t.Fatalf("%s: %s is the home of %q, want %q", when, p.Name, p.Home, want)
			}
		}
	}
	srv.ensureStanding([]settings.StandingProject{weekly})
	homes("weekly alone")
	srv.ensureStanding([]settings.StandingProject{weekly, inout, later})
	homes("weekly first")
	if _, ok := srv.work.HomeOf(repo); !ok {
		t.Fatal("InOut isn't the repo's home")
	}
	w, _ := srv.work.FindByName("Weekly improvements")
	if tabs := mainTabs(ts, w.ID); len(tabs) != 1 || tabs[0].Record.Role != "standing" {
		t.Fatalf("weekly's main tabs %+v, want one standing", tabs)
	}
	p, _ := srv.work.FindByName("InOut")
	if err := srv.work.Archive(p.ID); err != nil {
		t.Fatal(err)
	}
	srv.ensureStanding([]settings.StandingProject{weekly, inout, later})
	homes("InOut archived")
	if err := srv.work.RestoreAt(p.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	homes("InOut restored")
}
