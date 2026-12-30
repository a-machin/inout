package holder

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnterReal(t *testing.T) {
	was, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(was)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir, other := filepath.Join(base, "site"), filepath.Join(base, "other")
	for _, d := range []string{filepath.Join(dir, "web"), filepath.Join(other, "web")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	web := filepath.Join(dir, "web")
	if err := enterReal(web); err != nil {
		t.Errorf("the folder itself: %v", err)
	}
	if err := os.Rename(dir, dir+"-was"); err != nil {
		t.Fatal(err)
	}
	if enterReal(web) == nil {
		t.Error("one that's gone is let through")
	}
	if err := os.Symlink(other, dir); err != nil {
		t.Fatal(err)
	}
	if enterReal(web) == nil {
		t.Error("one reached through a link is let through")
	}
}
