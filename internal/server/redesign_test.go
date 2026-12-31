package server

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// oldState writes tabs.json and work.json as the build before the redesign
// did, laid out as no save of ours would, and returns their bytes.
func oldState(t *testing.T) (tabs, projects []byte) {
	t.Helper()
	tabs = []byte(`[ {"id":"own","kind":"shell","projectId":"ab-1","order":1},
  {"id":"f","kind":"shell","floatOf":"own","order":2} ]`)
	projects = []byte(`[ {"id":"ab-1","name":"AB-1","created":1} ]`)
	for path, b := range map[string][]byte{paths.Tabs(): tabs, paths.ProjectsFile(): projects} {
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return tabs, projects
}

func wantFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s is\n%s\nwant\n%s", path, got, want)
	}
}

// The first start keeps the old build's files as they were, for going back to
// it, and no later start touches the copies.
func TestFirstStartKeepsOldState(t *testing.T) {
	setup(t)
	tabs, projects := oldState(t)
	ws, records, err := loadState(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(paths.Tabs(), records); err != nil {
		t.Fatal(err)
	}
	if err := ws.SetLastTab("ab-1", "own"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadState(time.Now()); err != nil {
		t.Fatal(err)
	}
	wantFile(t, paths.Tabs()+".pre-redesign", tabs)
	wantFile(t, paths.ProjectsFile()+".pre-redesign", projects)
}

// A filesystem with no hard links still gets its copies, and one already there
// is still never replaced.
func TestKeepCopyWithoutHardLinks(t *testing.T) {
	was := hardLink
	t.Cleanup(func() { hardLink = was })
	hardLink = func(old, new string) error {
		return &os.LinkError{Op: "link", Old: old, New: new, Err: syscall.ENOTSUP}
	}
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a"), filepath.Join(dir, "a.copy")
	if err := os.WriteFile(from, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := keepCopy(from, to); err != nil {
		t.Fatal(err)
	}
	wantFile(t, to, []byte("old"))
	if err := os.WriteFile(from, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := keepCopy(from, to); err != nil {
		t.Fatal(err)
	}
	wantFile(t, to, []byte("old"))
	if left, _ := filepath.Glob(filepath.Join(dir, ".copy-*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

// With nothing saved before the first start there is nothing to keep, and a
// later start doesn't pass this build's files off as the old build's.
func TestFreshStartKeepsNoCopy(t *testing.T) {
	setup(t)
	if _, _, err := loadState(time.Now()); err != nil {
		t.Fatal(err)
	}
	oldState(t)
	if _, _, err := loadState(time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{paths.Tabs(), paths.ProjectsFile()} {
		if _, err := os.Stat(p + ".pre-redesign"); !os.IsNotExist(err) {
			t.Errorf("%s.pre-redesign: %v, want none", p, err)
		}
	}
}

// The old build didn't count what the user had read, so on the first start the posts
// already there are read; posts made after it are new as usual.
func TestFirstStartReadsOldForumPosts(t *testing.T) {
	setup(t)
	oldState(t)
	if err := os.MkdirAll(paths.ProjectDir("ab-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	forum, err := work.OpenForum(paths.ProjectDir("ab-1"))
	if err != nil {
		t.Fatal(err)
	}
	post := func() {
		t.Helper()
		if _, err := forum.Post(work.Post{Kind: "status", Text: "hello"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	seen := func() int {
		t.Helper()
		ws, _, err := loadState(time.Now())
		if err != nil {
			t.Fatal(err)
		}
		p, _ := ws.Get("ab-1")
		return p.ForumSeen
	}
	post()
	post()
	if n := seen(); n != 2 {
		t.Errorf("first start: %d posts seen, want 2", n)
	}
	post()
	if n := seen(); n != 2 {
		t.Errorf("next start: %d posts seen, want still 2", n)
	}
}

// A second file that can't be read doesn't replace the copy of the first.
func TestUnreadableCopiesAreAllKept(t *testing.T) {
	setup(t)
	kept := filepath.Join(paths.StateDir(), "kept.json")
	for path, load := range map[string]func(){
		paths.Tabs():         func() { loadRecords() },
		paths.ProjectsFile(): func() { loadProjects() },
		kept:                 func() { loadKept[string](kept, "list", 5).close() },
	} {
		for _, bad := range []string{"{first", "{second", "{third"} {
			if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
				t.Fatal(err)
			}
			load()
		}
		for name, want := range map[string]string{".unreadable": "{first", ".unreadable.2": "{second", ".unreadable.3": "{third"} {
			wantFile(t, path+name, []byte(want))
		}
	}
}

// A build that kept the last tab also counted what was read, so its unread
// posts are left unread.
func TestFirstStartLeavesACountingBuildsPosts(t *testing.T) {
	setup(t)
	ws, err := loadProjects()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Seen", "Never opened"} {
		if _, err := ws.Create(name, "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := ws.SetLastTab("seen", "abc"); err != nil {
		t.Fatal(err)
	}
	dir := paths.ProjectDir("never-opened")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	forum, err := work.OpenForum(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := forum.Post(work.Post{Kind: "note", Text: "new to the user"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	readOldPosts(ws)
	p, _ := ws.Get("never-opened")
	if p.ForumSeen != 0 {
		t.Fatalf("marked read: %d", p.ForumSeen)
	}
}
