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

func TestTouchMovesActiveForwardOnly(t *testing.T) {
	s, path := newStore(t)
	s.Create("One", "", t0)
	if err := s.Touch("one", t0.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := s.Touch("one", t0.Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	p, _ := s.Get("one")
	if p.Active != t0.Add(10*time.Second).Unix() {
		t.Fatalf("Active = %d", p.Active)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, _ = s2.Get("one")
	if p.Active != t0.Add(10*time.Second).Unix() {
		t.Fatalf("reloaded Active = %d", p.Active)
	}
	if err := s.Touch("nope", t0); err == nil {
		t.Fatal("Touch of an unknown project should fail")
	}
}

func TestLastActiveFallsBackToCreated(t *testing.T) {
	s, path := newStore(t)
	data := `[{"id":"old","name":"Old","created":1700000000}]`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.Get("old")
	if !p.LastActive().Equal(time.Unix(p.Created, 0)) || p.LastActive().Unix() != 1700000000 {
		t.Fatalf("LastActive = %v", p.LastActive())
	}
}

func TestArchiveAtAndRestore(t *testing.T) {
	s, _ := newStore(t)
	s.Create("One", "", t0)
	t1 := t0.Add(time.Hour)
	if err := s.ArchiveAt("one", t1); err != nil {
		t.Fatal(err)
	}
	p, _ := s.Get("one")
	if !p.Archived || p.ArchivedAt != t1.Unix() {
		t.Fatalf("archived = %+v", p)
	}
	t2 := t0.Add(2 * time.Hour)
	if err := s.RestoreAt("one", t2); err != nil {
		t.Fatal(err)
	}
	p, _ = s.Get("one")
	if p.Archived || p.ArchivedAt != 0 || p.Active != t2.Unix() {
		t.Fatalf("restored = %+v", p)
	}
	if err := s.Restore("one"); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"ArchiveAt": s.ArchiveAt("ghost", t1),
		"RestoreAt": s.RestoreAt("ghost", t1),
	} {
		if err == nil || !strings.Contains(err.Error(), "ghost") {
			t.Fatalf("%s on unknown id: %v", name, err)
		}
	}
}

// ArchiveIfQuiet archives only while Active is still what the caller read
// and the project isn't archived already.
func TestArchiveIfQuiet(t *testing.T) {
	s, path := newStore(t)
	s.Create("One", "", t0)
	if err := s.Touch("one", t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	read := t0.Add(time.Hour).Unix()
	if err := s.Touch("one", t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	t1 := t0.Add(30 * time.Hour)
	if ok, err := s.ArchiveIfQuiet("one", read, t1); ok || err != nil {
		t.Fatalf("archived after a touch: %v, %v", ok, err)
	}
	if p, _ := s.Get("one"); p.Archived {
		t.Fatal("archived after a touch")
	}
	if ok, err := s.ArchiveIfQuiet("one", t0.Add(2*time.Hour).Unix(), t1); !ok || err != nil {
		t.Fatalf("not archived: %v, %v", ok, err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := s2.Get("one"); !p.Archived || p.ArchivedAt != t1.Unix() {
		t.Fatalf("reloaded %+v", p)
	}
	if ok, err := s.ArchiveIfQuiet("one", t0.Add(2*time.Hour).Unix(), t1.Add(time.Hour)); ok || err != nil {
		t.Fatalf("archived again: %v, %v", ok, err)
	}
	if p, _ := s.Get("one"); p.ArchivedAt != t1.Unix() {
		t.Fatalf("archiving again moved ArchivedAt: %+v", p)
	}
	if _, err := s.ArchiveIfQuiet("ghost", 0, t1); err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("unknown id: %v", err)
	}
}
