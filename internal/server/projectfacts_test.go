package server

import (
	"reflect"
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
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
		{"main's git repo beats a commoner one", "", []repoTab{main("/m", true), g("/a"), g("/a")}, "/m", true, []string{"/a", "/m"}},
		{"main not git falls to the commonest", "", []repoTab{main("/harness", false), g("/a"), g("/b"), g("/b")}, "/b", true, []string{"/a", "/b"}},
		{"tie picks the first", "", []repoTab{g("/b"), g("/a")}, "/b", true, []string{"/a", "/b"}},
		{"only non-git gives none", "", []repoTab{{Repo: "/x"}, main("/y", false)}, "", false, nil},
		{"worktrees of one repo are one repo", "", []repoTab{g("/r"), g("/r")}, "/r", false, nil},
		{"two repos are unsure, seen sorted", "", []repoTab{g("/z"), g("/a")}, "/z", true, []string{"/a", "/z"}},
	}
	for _, c := range cases {
		repo, unsure, seen := guessRepo(c.stored, c.tabs)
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
	}
	for i, t := range list {
		t.Record.Repo = "/r"
		if i == 4 {
			t.Record.Key = "main"
		}
	}
	got := projectInfos([]work.Project{{ID: "p", Name: "P"}}, list, nil, nil)[0]
	if got.Working != 2 || got.NeedsYou != 1 || got.Done != 1 || got.Flagged != 1 || got.Waiting != 2 {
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
