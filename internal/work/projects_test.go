package work

import (
	"errors"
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
		"AB-642":            "ab-642",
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
	p, err := s.Create("AB-642", "AB-642", t0)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "ab-642" || p.Created != t0.Unix() || p.Ticket != "AB-642" {
		t.Fatalf("project = %+v", p)
	}
	if fi, err := os.Stat(filepath.Join(paths.ProjectDir("ab-642"), "briefs")); err != nil || !fi.IsDir() {
		t.Fatalf("briefs folder missing: %v", err)
	}
	if l := s.List(); len(l) != 1 || l[0].ID != "ab-642" {
		t.Fatalf("list = %+v", l)
	}
}

func TestCreateSameNameGetsSuffix(t *testing.T) {
	s, _ := newStore(t)
	s.Create("AB-642", "", t0)
	p, err := s.Create("AB-642", "", t0)
	if err != nil || p.ID != "ab-642-2" {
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
	if err := s.RestoreAt("one", t0); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Get("one"); p.Archived {
		t.Fatalf("still archived: %+v", p)
	}
	if err := s.RestoreAt("nope", t0); err == nil {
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
	err = s.RestoreAt(old.ID, t0)
	if err == nil || !strings.Contains(err.Error(), `"Foo"`) || !strings.Contains(err.Error(), "foo") {
		t.Fatalf("Restore = %v, want a refusal naming the clash", err)
	}
	if p, _ := s.Get(old.ID); !p.Archived {
		t.Fatalf("restored anyway: %+v", p)
	}
	if err := s.Archive(live.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreAt(old.ID, t0); err != nil {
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
	if err := s.FinishMain("one"); err != nil { // its main agent was closed first
		t.Fatal(err)
	}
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
	if p.Archived || p.ArchivedAt != 0 || p.Active != t2.Unix() || p.MainFinished {
		t.Fatalf("restored = %+v", p)
	}
	if err := s.RestoreAt("one", t0); err != nil {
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

// A session waking brings its project back whatever its name: a taken one
// gets a number.
func TestRestoreRenamed(t *testing.T) {
	s, _ := newStore(t)
	for _, name := range []string{"Foo", "Free"} {
		if _, err := s.Create(name, "", t0); err != nil {
			t.Fatal(err)
		}
		if err := s.ArchiveAt(Slug(name), t0); err != nil {
			t.Fatal(err)
		}
	}
	s.Create("foo", "", t0)
	s.Create("Foo (2)", "", t0)
	for id, want := range map[string]string{"foo": "Foo (3)", "free": "Free"} {
		if err := s.RestoreRenamed(id, t0.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if p, _ := s.Get(id); p.Archived || p.Name != want || p.Active != t0.Add(time.Hour).Unix() {
			t.Fatalf("restored %+v, want it called %q", p, want)
		}
	}
	if s.RestoreRenamed("ghost", t0) == nil {
		t.Fatal("an unknown id was restored")
	}
}

// Only a project that archived itself keeps its tabs, until it's back.
func TestTabsKept(t *testing.T) {
	s, _ := newStore(t)
	s.Create("One", "", t0)
	kept := func() bool { p, _ := s.Get("one"); return p.TabsKept }
	if ok, err := s.ArchiveIfQuiet("one", 0, t0); !ok || err != nil || !kept() {
		t.Fatalf("archived itself: %v, %v, kept %v", ok, err, kept())
	}
	if err := s.RestoreAt("one", t0); err != nil || kept() {
		t.Fatalf("restored: %v, kept %v", err, kept())
	}
	if ok, err := s.ArchiveIfQuiet("one", t0.Unix(), t0); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := s.ArchiveAt("one", t0); err != nil || kept() {
		t.Fatalf("archived by hand: %v, kept %v", err, kept())
	}
}

// Projects from before activity was kept start their clock at the upgrade.
func TestStartClocks(t *testing.T) {
	s, _ := newStore(t)
	s.Create("Old", "", t0)
	s.Create("Used", "", t0)
	s.Create("Gone", "", t0)
	s.ArchiveAt("gone", t0)
	s.Touch("used", t0.Add(time.Hour))
	if err := s.StartClocks(t0.Add(48 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int64{"old": t0.Add(48 * time.Hour).Unix(), "used": t0.Add(time.Hour).Unix(), "gone": 0} {
		if p, _ := s.Get(id); p.Active != want {
			t.Errorf("%s is active at %d, want %d", id, p.Active, want)
		}
	}
}

// KeepRepo fills in a repo nobody chose, and leaves a chosen one or a repo's
// home alone.
func TestKeepRepo(t *testing.T) {
	s, _ := newStore(t)
	for _, name := range []string{"Free", "Chosen", "Home"} {
		if _, err := s.Create(name, "", t0); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(s.SetLastRepo("free", "/old"), s.SetRepo("chosen", "/c"), s.SetHome("home", "/h")); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"free": "/r", "chosen": "/c", "home": ""} {
		if err := s.KeepRepo(id, "/r"); err != nil {
			t.Fatal(err)
		}
		if p, _ := s.Get(id); p.Repo != want || p.LastRepo != "" {
			t.Errorf("%s: %+v, want repo %q", id, p, want)
		}
	}
}

// A name is kept as it was typed, and two that look the same can't both be used.
func TestRenameKeepsWhatWasTyped(t *testing.T) {
	s, _ := newStore(t)
	s.Create("One", "", t0)
	s.Create("Two", "", t0)
	const typed = "\u05d0\u05d1\u200f (v2)  10\u00a0km"
	if err := s.Rename("one", typed); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Get("one"); p.Name != typed {
		t.Errorf("it's %+q", p.Name)
	}
	if err := s.Rename("two", "\u05d0\u05d1 (v2)  10\u00a0km"); err == nil {
		t.Error("another can look the same")
	}
	if p, ok := s.FindByName("\u05d0\u05d1 (V2)  10\u00a0km"); !ok || p.ID != "one" {
		t.Errorf("by what shows of it, found %+v", p)
	}
	if err := s.Rename("one", strings.Repeat("a", 201)); err == nil || !strings.Contains(err.Error(), "at most 200") {
		t.Errorf("a long one gave %v", err)
	}
}

// A project with the name itself comes before an older one that only looks the same.
func TestFindByNamePrefersTheNameItself(t *testing.T) {
	s, _ := newStore(t)
	older, err := s.Create("Egg timer", "", t0)
	if err != nil {
		t.Fatal(err)
	}
	named, err := s.Create("Egg  timer", "", t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"egg  timer": named.ID, "Egg timer": older.ID, "Egg\u00a0timer": older.ID} {
		if got, ok := s.FindByName(name); !ok || got.ID != want {
			t.Errorf("%+q is %+v, want %s", name, got, want)
		}
	}
	if err := s.Archive(named.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.FindByName("Egg  timer"); got.ID != named.ID {
		t.Errorf("the archived one's name gave %s", got.ID)
	}
}
