package server

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

func TestGuessRepo(t *testing.T) {
	g := func(r string) repoTab { return repoTab{Repo: r, Git: true} }
	main := func(r string, git bool) repoTab { return repoTab{Repo: r, Git: git, Main: true} }
	cases := []struct {
		name   string
		stored string
		tabs   []repoTab
		repo   string
		unsure bool
		seen   []string
	}{
		{"stored wins, never unsure", "/s", []repoTab{g("/a"), g("/b")}, "/s", false, []string{"/a", "/b"}},
		{"main's git repo beats a commoner one", "", []repoTab{main("/m", true), g("/a"), g("/a")}, "/m", false, []string{"/a", "/m"}},
		{"the home folder gives way to a repo in it", "", []repoTab{main("/home", true), g("/home"), g("/home/a")}, "/home/a", false, nil},
		{"and doesn't make up for two others", "", []repoTab{main("/home", true), g("/home/a"), g("/home/b")}, "/home/a", true, []string{"/home/a", "/home/b"}},
		{"but is the repo when there's no other", "", []repoTab{main("/home", true), g("/home")}, "/home", false, nil},
		{"main not git falls to the commonest", "", []repoTab{main("/harness", false), g("/a"), g("/b"), g("/b")}, "/b", true, []string{"/a", "/b"}},
		{"tie picks the first", "", []repoTab{g("/b"), g("/a")}, "/b", true, []string{"/a", "/b"}},
		{"only non-git gives none", "", []repoTab{{Repo: "/x"}, main("/y", false)}, "", false, nil},
		{"worktrees of one repo are one repo", "", []repoTab{g("/r"), g("/r")}, "/r", false, nil},
		{"two repos are unsure, seen sorted", "", []repoTab{g("/z"), g("/a")}, "/z", true, []string{"/a", "/z"}},
	}
	for _, c := range cases {
		repo, unsure, seen := guessRepo(c.stored, "/home", c.tabs)
		if repo != c.repo || unsure != c.unsure || !reflect.DeepEqual(seen, c.seen) {
			t.Errorf("%s: got (%q, %v, %v), want (%q, %v, %v)", c.name, repo, unsure, seen, c.repo, c.unsure, c.seen)
		}
	}
}

func TestProjectInfoCounts(t *testing.T) {
	tab := func(id string, s *claude.Session) *Tab {
		return &Tab{Record: store.TabRecord{ID: id, ProjectID: "p", Claude: s}, RepoGit: true}
	}
	list := []*Tab{
		tab("1", &claude.Session{State: claude.Working}),
		tab("2", &claude.Session{State: claude.Working, Look: "flagged"}),
		tab("3", &claude.Session{State: claude.NeedsYou}),
		tab("4", &claude.Session{State: claude.Done}),
		tab("5", nil),
		tab("6", &claude.Session{State: claude.NeedsYou, Look: "flagged"}),
	}
	for i, t := range list {
		t.Record.Repo = "/r"
		if i == 4 {
			t.Record.Key = "main"
		}
	}
	got := projectInfos([]work.Project{{ID: "p", Name: "P"}}, list, nil, nil)[0]
	if got.Working != 2 || got.NeedsYou != 2 || got.Done != 1 || got.Flagged != 1 || got.Waiting != 3 {
		t.Fatalf("counts = %+v", got)
	}
	if got.Repo != "/r" || got.RepoStored || got.RepoUnsure || got.RepoSeen != nil {
		t.Fatalf("repo = %+v", got)
	}
	got = projectInfos([]work.Project{{ID: "p", Repo: "/s"}}, list, nil, nil)[0]
	if got.Repo != "/s" || !got.RepoStored {
		t.Fatalf("stored repo = %+v", got)
	}
}

// A project's forum, notes and board tabs start in the home folder, whatever
// repo its sessions are in, so they say nothing of its repo.
func TestOnlySessionsAndShellsGiveARepo(t *testing.T) {
	tab := func(id, kind, repo string) *Tab {
		return &Tab{Record: store.TabRecord{ID: id, ProjectID: "p", Kind: kind, Repo: repo}, RepoGit: true}
	}
	list := []*Tab{tab("1", "claude", "/r"), tab("2", "forum", "/other"), tab("3", "notes", "/other"), tab("4", "board", "/other")}
	panel := tab("5", "command", "/other")
	panel.Record.PanelOf = "1"
	list = append(list, panel)
	if got := projectInfos([]work.Project{{ID: "p"}}, list, nil, nil)[0]; got.Repo != "/r" || got.RepoUnsure || got.RepoSeen != nil {
		t.Fatalf("got %+v", got)
	}
	list = append(list, tab("6", "shell", "/s"))
	if got := projectInfos([]work.Project{{ID: "p"}}, list, nil, nil)[0]; !got.RepoUnsure {
		t.Fatalf("a shell in another repo: %+v", got)
	}
}

// The repo kept from when a project was archived shows only while none of its
// tabs is in a git repo, and never as one A chose.
func TestLastRepoShowsWhenNoTabGivesOne(t *testing.T) {
	in := func(repo string, git bool) []*Tab {
		return []*Tab{{Record: store.TabRecord{ID: "1", ProjectID: "p", Repo: repo}, RepoGit: git}}
	}
	for name, c := range map[string]struct {
		p      work.Project
		list   []*Tab
		repo   string
		stored bool
	}{
		"no tabs":               {work.Project{ID: "p", LastRepo: "/old"}, nil, "/old", false},
		"a tab outside git":     {work.Project{ID: "p", LastRepo: "/old"}, in("/folder", false), "/old", false},
		"a tab in another repo": {work.Project{ID: "p", LastRepo: "/old"}, in("/new", true), "/new", false},
		"A chose one":           {work.Project{ID: "p", Repo: "/chosen", LastRepo: "/old"}, nil, "/chosen", true},
	} {
		got := projectInfos([]work.Project{c.p}, c.list, nil, nil)[0]
		if got.Repo != c.repo || got.RepoStored != c.stored || got.RepoUnsure {
			t.Errorf("%s: %+v, want repo %q, stored %v", name, got, c.repo, c.stored)
		}
	}
}

// A project archived and restored is under the repo it was in before,
// though its tabs have closed, and still is after a second time round with
// no session started in between.
func TestRestoredProjectKeepsItsRepo(t *testing.T) {
	srv, ts, _, dir := callServer(t)
	p, err := srv.work.Create("Tidy up", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "kitchen-timer")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q")
	if repo, err = filepath.EvalSymlinks(repo); err != nil {
		t.Fatal(err)
	}
	tab, err := ts.New("command", repo, "worker", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	inProject(ts, id, p.ID, "builder", "1B1", "Worker")
	info := func() protocol.ProjectInfo { return projectInfos(srv.work.List(), ts.List(), nil, nil)[0] }
	eventually(t, 5*time.Second, "the tab's repo", func() bool { return info().Repo == repo })

	for _, round := range []string{"first", "second"} {
		if err := srv.archiveProject(p.ID, nil); err != nil {
			t.Fatal(err)
		}
		eventually(t, 5*time.Second, "the project's tab to close", func() bool { return ts.Get(id) == nil })
		if err := srv.work.RestoreAt(p.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		if got := info(); got.Archived || got.Repo != repo || got.RepoStored || got.RepoUnsure {
			t.Fatalf("restored the %s time: %+v, want repo %s, not stored", round, got, repo)
		}
	}
}
