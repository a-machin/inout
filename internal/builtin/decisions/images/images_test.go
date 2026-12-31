package images

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewPathIsInsideImagesFolder(t *testing.T) {
	data := t.TempDir()
	now := time.Date(2026, 12, 9, 15, 4, 5, 0, time.UTC)
	p, err := NewPath(data, now)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(p) != Dir(data) {
		t.Fatalf("path %q not in %q", p, Dir(data))
	}
	if !strings.HasPrefix(filepath.Base(p), "20261209-150405-") || !strings.HasSuffix(p, ".png") {
		t.Fatalf("name %q", filepath.Base(p))
	}
	fi, err := os.Stat(Dir(data))
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("folder: %v %v", fi, err)
	}
}

func TestCopyInKeepsExtension(t *testing.T) {
	data := t.TempDir()
	src := filepath.Join(t.TempDir(), "shot.JPG")
	if err := os.WriteFile(src, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := CopyIn(data, src, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(p) != Dir(data) || strings.ToLower(filepath.Ext(p)) != ".jpg" {
		t.Fatalf("got %q", p)
	}
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "abc" {
		t.Fatalf("content %q %v", b, err)
	}
}

func TestIsImagePathAcceptsDroppedForms(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "a.png")
	spaced := filepath.Join(dir, "my shot.WEBP")
	txt := filepath.Join(dir, "a.txt")
	for _, f := range []string{plain, spaced, txt} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	folder := filepath.Join(dir, "d.png")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	yes := []string{
		plain,
		"  " + plain + "\n",
		"'" + plain + "'",
		`"` + plain + `"`,
		"file://" + plain,
		strings.ReplaceAll(spaced, " ", `\ `),
	}
	for _, s := range yes {
		if !IsImagePath(s) {
			t.Errorf("should accept %q", s)
		}
	}
	no := []string{txt, folder, filepath.Join(dir, "missing.png"), "", "hello"}
	for _, s := range no {
		if IsImagePath(s) {
			t.Errorf("should reject %q", s)
		}
	}
}

func TestSweepRemovesOnlyOld(t *testing.T) {
	data := t.TempDir()
	now := time.Now()
	if err := os.MkdirAll(Dir(data), 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(Dir(data), "old.png")
	fresh := filepath.Join(Dir(data), "new.png")
	for _, f := range []string{old, fresh} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	os.Chtimes(old, now, now.Add(-31*24*time.Hour))
	os.Chtimes(fresh, now, now.Add(-24*time.Hour))
	n, err := Sweep(data, now, Keep)
	if err != nil || n != 1 {
		t.Fatalf("removed %d, err %v", n, err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("old file still there")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("new file gone")
	}
}

func TestSweepMissingFolder(t *testing.T) {
	n, err := Sweep(t.TempDir(), time.Now(), Keep)
	if err != nil || n != 0 {
		t.Fatalf("got %d, %v", n, err)
	}
}

// With no data folder (INOUT_PLUGIN_DATA unset) nothing may touch ./images.
func TestEmptyDataFolderTouchesNothing(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	old := filepath.Join(cwd, "images", "old.go")
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	long := time.Now().Add(-365 * 24 * time.Hour)
	if err := os.Chtimes(old, long, long); err != nil {
		t.Fatal(err)
	}
	if n, err := Sweep("", time.Now(), Keep); n != 0 || err != nil {
		t.Fatalf("Sweep: %d %v", n, err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("sweep removed %s: %v", old, err)
	}
	if p, err := NewPath("", time.Now()); err == nil {
		t.Fatalf("NewPath gave %q, want an error", p)
	}
	src := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, err := CopyIn("", src, time.Now()); err == nil {
		t.Fatalf("CopyIn gave %q, want an error", p)
	}
	entries, _ := os.ReadDir(filepath.Join(cwd, "images"))
	if len(entries) != 1 {
		t.Fatalf("./images has %d files, want only old.go", len(entries))
	}
}

// An image in a draft isn't swept just after the draft is sent.
func TestRestoreKeepsAnOldImageFromTheSweep(t *testing.T) {
	data, now := t.TempDir(), time.Now()
	p, err := NewPath(data, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-29 * 24 * time.Hour)
	os.Chtimes(p, old, old)
	if got := Restore(data, filepath.Base(p), "missing"); got != p {
		t.Fatalf("%q, want %q", got, p)
	}
	if n, _ := Sweep(data, now.Add(2*24*time.Hour), Keep); n != 0 {
		t.Error("swept two days later")
	}
}
