package work

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
)

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", dir)
	path := filepath.Join(dir, "projects.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

var t0 = time.Unix(1700000000, 0)

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"SD-616":            "sd-616",
		"Dev Env":           "dev-env",
		"  Fix: the bar!  ": "fix-the-bar",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCreateMakesFolder(t *testing.T) {
	s, _ := newStore(t)
	p, err := s.Create("SD-616", "SD-616", t0)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "sd-616" || p.Created != t0.Unix() || p.Ticket != "SD-616" {
		t.Fatalf("project = %+v", p)
	}
	if fi, err := os.Stat(filepath.Join(paths.ProjectDir("sd-616"), "briefs")); err != nil || !fi.IsDir() {
		t.Fatalf("briefs folder missing: %v", err)
	}
	if l := s.List(); len(l) != 1 || l[0].ID != "sd-616" {
		t.Fatalf("list = %+v", l)
	}
}

func TestCreateSameNameGetsSuffix(t *testing.T) {
	s, _ := newStore(t)
	s.Create("SD-616", "", t0)
	p, err := s.Create("SD-616", "", t0)
	if err != nil || p.ID != "sd-616-2" {
		t.Fatalf("got %+v, %v", p, err)
	}
}

func TestFindByNameIgnoresCase(t *testing.T) {
	s, _ := newStore(t)
	first, err := s.Create("General", "", t0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Create("general", "", t0.Add(time.Hour))
	if err != nil || second.ID != "general-2" {
		t.Fatalf("got %+v, %v", second, err)
	}
	got, ok := s.FindByName("  GENERAL ")
	if !ok || got.ID != first.ID {
		t.Fatalf("got %+v, %v, want %s", got, ok, first.ID)
	}
	if _, ok := s.FindByName("nope"); ok {
		t.Fatal("found a project that does not exist")
	}
}

func TestFindByNameIncludesArchived(t *testing.T) {
	s, _ := newStore(t)
	p, err := s.Create("InOut", "", t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Archive(p.ID); err != nil {
		t.Fatal(err)
	}
	got, ok := s.FindByName("inout")
	if !ok || !got.Archived {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestStoreSurvivesReopen(t *testing.T) {
	s, path := newStore(t)
	s.Create("One", "T-1", t0)
	if err := s.SetMain("one", "tab9"); err != nil {
		t.Fatal(err)
	}
	if err := s.Archive("one"); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := s2.Get("one")
	if !ok || p.Main != "tab9" || !p.Archived || p.Ticket != "T-1" || p.Created != t0.Unix() {
		t.Fatalf("reopened = %+v, %v", p, ok)
	}
}

func TestListArchivedLast(t *testing.T) {
	s, _ := newStore(t)
	s.Create("a", "", t0)
	s.Create("b", "", t0)
	s.Create("c", "", t0)
	s.Archive("a")
	var ids []string
	for _, p := range s.List() {
		ids = append(ids, p.ID)
	}
	if len(ids) != 3 || ids[0] != "b" || ids[1] != "c" || ids[2] != "a" {
		t.Fatalf("order = %v", ids)
	}
}

func TestUnknownProject(t *testing.T) {
	s, _ := newStore(t)
	if err := s.SetMain("nope", "x"); err == nil {
		t.Error("SetMain on unknown id should fail")
	}
	if err := s.Archive("nope"); err == nil {
		t.Error("Archive on unknown id should fail")
	}
	if _, ok := s.Get("nope"); ok {
		t.Error("Get on unknown id")
	}
}

func TestOpenRejectsBadFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "projects.json")
	os.WriteFile(path, []byte(`{"/x": "#fff"}`), 0o600)
	if _, err := Open(path); err == nil {
		t.Fatal("a colours file is not a projects store")
	}
}

func TestFindByNamePrefersLive(t *testing.T) {
	s, _ := newStore(t)
	old, err := s.Create("General", "", t0)
	if err != nil {
		t.Fatal(err)
	}
	live, err := s.Create("general", "", t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Archive(old.ID); err != nil {
		t.Fatal(err)
	}
	got, ok := s.FindByName("General")
	if !ok || got.ID != live.ID || got.Archived {
		t.Fatalf("got %+v, %v, want the live %s", got, ok, live.ID)
	}
}

func TestFindByNameOnlyArchivedMatches(t *testing.T) {
	s, _ := newStore(t)
	a, _ := s.Create("General", "", t0)
	b, _ := s.Create("general", "", t0.Add(time.Hour))
	for _, id := range []string{a.ID, b.ID} {
		if err := s.Archive(id); err != nil {
			t.Fatal(err)
		}
	}
	got, ok := s.FindByName("General")
	if !ok || got.ID != a.ID || !got.Archived {
		t.Fatalf("got %+v, %v, want the oldest, archived", got, ok)
	}
}

func TestOpenReadsTodaysFile(t *testing.T) {
	s, path := newStore(t)
	old := `[{"id":"p1","name":"A","created":1,"main":"t1"}]`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := s.Get("p1")
	if !ok || p.ID != "p1" || p.Name != "A" || p.Main != "t1" {
		t.Fatalf("got %+v, %v", p, ok)
	}
	if p.Repo != "" || p.ForumSeen != 0 || p.LastTab != "" {
		t.Fatalf("new fields not zero: %+v", p)
	}
}

func TestSettersSurviveReopen(t *testing.T) {
	s, path := newStore(t)
	s.Create("One", "", t0)
	if err := s.SetRepo("one", "/r"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetForumSeen("one", 3); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLastTab("one", "t2"); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s2.Get("one")
	if p.Repo != "/r" || p.ForumSeen != 3 || p.LastTab != "t2" {
		t.Fatalf("reopened = %+v", p)
	}
	if s.SetRepo("nope", "x") == nil || s.SetForumSeen("nope", 1) == nil || s.SetLastTab("nope", "x") == nil {
		t.Fatal("unknown id should error")
	}
}

func TestRestoreClearsArchived(t *testing.T) {
	s, path := newStore(t)
	s.Create("One", "", t0)
	if err := s.Archive("one"); err != nil {
		t.Fatal(err)
	}
	if err := s.Restore("one"); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Get("one"); p.Archived {
		t.Fatalf("still archived: %+v", p)
	}
	if err := s.Restore("nope"); err == nil {
		t.Error("Restore on unknown id should fail")
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := s2.Get("one"); p.Archived {
		t.Fatalf("archived again after reopen: %+v", p)
	}
}

// Restoring an archived project while a live one has its name would make
// two live projects with one name, so it is refused, naming the clash.
func TestRestoreRefusesANameInUse(t *testing.T) {
	s, _ := newStore(t)
	old, err := s.Create("Foo", "", t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Archive(old.ID); err != nil {
		t.Fatal(err)
	}
	live, err := s.Create("foo ", "", t0)
	if err != nil {
		t.Fatal(err)
	}
	err = s.Restore(old.ID)
	if err == nil || !strings.Contains(err.Error(), `"Foo"`) || !strings.Contains(err.Error(), "foo") {
		t.Fatalf("Restore = %v, want a refusal naming the clash", err)
	}
	if p, _ := s.Get(old.ID); !p.Archived {
		t.Fatalf("restored anyway: %+v", p)
	}
	if err := s.Archive(live.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Restore(old.ID); err != nil {
		t.Fatalf("Restore once the other is archived: %v", err)
	}
}

func TestRenameRules(t *testing.T) {
	s, path := newStore(t)
	s.Create("One", "", t0)
	s.Create("Two", "", t0)
	s.Create("Old", "", t0)
	s.Archive("old")

	if err := s.Rename("one", "  Uno \n"); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Get("one"); p.Name != "Uno" || p.ID != "one" {
		t.Fatalf("after a trimmed rename: %+v", p)
	}
	if err := s.Rename("one", "Uno"); err != nil {
		t.Errorf("renaming to its own name: %v", err)
	}
	if err := s.Rename("one", "UNO"); err != nil {
		t.Errorf("renaming to its own name in another case: %v", err)
	}
	if err := s.Rename("one", " \t"); err == nil {
		t.Error("an empty name should be refused")
	}
	if err := s.Rename("one", " two "); err == nil {
		t.Error("a name a live project has should be refused")
	}
	if err := s.Rename("one", "Old"); err != nil {
		t.Errorf("a name only an archived project has: %v", err)
	}
	if err := s.Rename("nope", "Whatever"); err == nil {
		t.Error("an unknown id should be refused")
	}
	if p, _ := s.Get("one"); p.Name != "Old" {
		t.Fatalf("refusals changed the name: %+v", p)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := s2.Get("one"); p.Name != "Old" {
		t.Fatalf("after reopen: %+v", p)
	}
}

// LastRepo is kept apart from the repo A chose, survives a reopen, and goes
// when the chosen repo is set or cleared.
func TestLastRepo(t *testing.T) {
	s, path := newStore(t)
	s.Create("One", "", t0)
	if err := s.SetLastRepo("one", "/r"); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := s2.Get("one"); p.LastRepo != "/r" || p.Repo != "" {
		t.Fatalf("reopened = %+v", p)
	}
	if err := s2.SetRepo("one", ""); err != nil {
		t.Fatal(err)
	}
	if p, _ := s2.Get("one"); p.LastRepo != "" {
		t.Fatalf("after clearing the repo = %+v", p)
	}
	if s2.SetLastRepo("nope", "/r") == nil {
		t.Fatal("unknown id should error")
	}
}
