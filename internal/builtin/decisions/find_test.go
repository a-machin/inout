package decisions

import (
	"cmp"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// Where a forum post's id is looked for: the asking project's repo, then for
// a project with no repo its own decisions, and from an InOut that says
// neither, the current tab's repo. Never anywhere else.
func TestWhereALinkedDecisionIsLookedFor(t *testing.T) {
	repo, cwd := t.TempDir(), t.TempDir()
	key := func(dir string) string {
		d, err := store.Dir("/home", dir)
		if err != nil {
			t.Fatal(err)
		}
		return filepath.Base(d)
	}
	w := world{root: "/root", tabs: map[string]tabRecord{"t1": {ID: "t1", Project: cwd}},
		every: []store.Located{
			{Repo: "other-00000000", Decision: &store.Decision{ID: "d1", Project: "AB-1"}},
			{Repo: "mine-11111111", Decision: &store.Decision{ID: "d1", Project: "AB-2"}},
		}}
	for _, c := range []struct {
		name          string
		s             showing
		folder, where string
	}{
		{"the project's repo", showing{find: "d1", project: "AB-2", repo: repo, tab: "t1"}, "/root/" + key(repo), filepath.Base(repo)},
		{"a project with no repo", showing{find: "d1", project: "AB-2", tab: "t1"}, "/root/mine-11111111", "AB-2"},
		{"a project with nothing", showing{find: "d1", project: "AB-3", tab: "t1"}, noFolder, "AB-3"},
		{"neither said", showing{find: "d1", tab: "t1"}, "/root/" + key(cwd), store.RepoName(key(cwd))},
		{"no tab either", showing{find: "d1"}, noFolder, ""},
	} {
		if folder, where := findIn(w, c.s); folder != c.folder || where != c.where {
			t.Errorf("%s: %q %q, want %q %q", c.name, folder, where, c.folder, c.where)
		}
	}
}

// A draft saved by any view is marked in every list: serve says which
// decisions have one on disk.
func TestADraftOnDiskIsSaid(t *testing.T) {
	root := t.TempDir()
	l := store.Located{Repo: "mine-11111111", Decision: &store.Decision{ID: "d1"}}
	if toPane(root, l).Drafted {
		t.Fatal("drafted with no file")
	}
	dir := filepath.Join(root, l.Repo)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "d1.draft.json"), []byte(`{"answer":"half"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !toPane(root, l).Drafted {
		t.Fatal("the draft isn't said")
	}
}

// The strip's "all decisions (n)" counts what waits for the user, as the bar does:
// an answer not sent yet is counted nowhere.
func TestTheStripCountsOnlyWhatWaits(t *testing.T) {
	every := []store.Located{
		{Repo: "r-11111111", Decision: &store.Decision{ID: "d1", State: "open", Section: "needs-you"}},
		{Repo: "r-11111111", Decision: &store.Decision{ID: "d2", State: "ready", Section: "needs-you"}},
		{Repo: "r-11111111", Decision: &store.Decision{ID: "d3", State: "sent", Section: "needs-you"}},
	}
	h, r := standalone(t, world{root: "/root", every: every})
	strip := r.connectAs(pane.Hello{Window: "w1", Mode: "strip", Tab: "t1"})
	h.Request()
	s := strip.until("a snapshot", func(s pane.Snapshot) bool { return s.Total > 0 })
	if s.Total != 1 {
		t.Fatalf("total %d, want 1", s.Total)
	}
}

// The strip is told the key that steps into it, from the settings file its own
// program is given: serve isn't.
func TestTheStripIsToldItsKey(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"keys":{"decisions.session":"ctrl+alt+j"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, r := standalone(t, world{root: "/root", tabs: map[string]tabRecord{"t1": {ID: "t1", Kind: "claude"}}})
	strip := r.connectAs(pane.Hello{Window: "w1", Mode: "strip", Tab: "t1", Settings: file})
	s := strip.until("its key", func(s pane.Snapshot) bool { return s.StripKey != nil })
	if *s.StripKey != "^⌥j" {
		t.Errorf("told %q", *s.StripKey)
	}
}

// A heading names a repository, not its folder, with the InOut project when
// there is one; only a folder that is no repository keeps its path, from ~.
func TestHeadingsNameTheRepository(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo, plain := filepath.Join(home, "code", "inout"), filepath.Join(home, "scraps")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	d := func(id, session string) store.Located {
		return store.Located{Repo: "inout-11111111", Decision: &store.Decision{ID: id, Session: session, State: "open", Section: "needs-you"}}
	}
	w := world{root: "/root", every: []store.Located{d("d1", "A"), d("d2", "B")}, step: func(string, string) int { return 0 }, tabs: map[string]tabRecord{
		"t1": {ID: "t1", Order: 1, Session: "A", Project: repo, ProjectName: "inside-the-session"},
		"t2": {ID: "t2", Order: 2, Session: "B", Project: plain},
	}}
	var got []string
	for _, p := range everyFor(w) {
		got = append(got, cmp.Or(p.Label, p.Name))
	}
	if want := "inout · inside-the-session|~/scraps"; strings.Join(got, "|") != want {
		t.Errorf("headings %q, want %q", got, want)
	}
	if got := placeOf(map[string]tabRecord{"B": {Project: repo}}, "B", "", "/root/inout-11111111"); got.Project != "inout" {
		t.Errorf("place %q", got.Project)
	}
}
