package notesview

import (
	"os"
	"path/filepath"
	"testing"
)

// Saving notes kept as a link (a synced folder) writes the file it points at,
// which keeps its mode.
func TestWriteKeepsLinkAndMode(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "synced.md"), filepath.Join(dir, "notes.md")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := (diskFiles{"n": link}).Write("n", "new"); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is no longer a link: %v, %v", st.Mode(), err)
	}
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Errorf("the linked file holds %q", b)
	}
	if st, err := os.Stat(target); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v; want 0600", st.Mode(), err)
	}
}

// The new text is on disk before it replaces the old, so a power cut leaves
// one whole file or the other.
func TestWriteSyncsBeforeRenaming(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	was := syncFile
	t.Cleanup(func() { syncFile = was })
	synced := ""
	syncFile = func(f *os.File) error {
		b, _ := os.ReadFile(path)
		synced = string(b)
		return f.Sync()
	}
	if _, err := (diskFiles{"n": path}).Write("n", "new"); err != nil {
		t.Fatal(err)
	}
	if synced != "old" {
		t.Errorf("notes held %q at the sync, want the old text", synced)
	}
}
