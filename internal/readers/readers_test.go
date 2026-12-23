package readers

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestClaudesConversationsAreFoundInAHome(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", "-work")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "s1.jsonl"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := In(home).Named("claude")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := r.Find("s1", ""); err != nil || got.ID != "s1" {
		t.Fatalf("%+v %v", got, err)
	}
	// With no home there's nowhere to look, not even in the current folder.
	t.Chdir(home)
	if _, err := Claude("").Find("s1", ""); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("with no home: %v", err)
	}
}
