package server

import (
	"bytes"
	"os"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// oldState writes tabs.json and work.json as the build before the redesign
// did, laid out as no save of ours would, and returns their bytes.
func oldState(t *testing.T) (tabs, projects []byte) {
	t.Helper()
	tabs = []byte(`[ {"id":"own","kind":"shell","projectId":"sd-1","order":1},
  {"id":"f","kind":"shell","floatOf":"own","order":2} ]`)
	projects = []byte(`[ {"id":"sd-1","name":"SD-1","created":1} ]`)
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
	if err := ws.SetLastTab("sd-1", "own"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadState(time.Now()); err != nil {
		t.Fatal(err)
	}
	wantFile(t, paths.Tabs()+".pre-redesign", tabs)
	wantFile(t, paths.ProjectsFile()+".pre-redesign", projects)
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
