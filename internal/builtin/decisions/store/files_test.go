package store

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// aged sets a path's time to a while ago, as what was only just written is
// read again.
func aged(t *testing.T, path string, ago time.Duration) {
	t.Helper()
	at := time.Now().Add(-ago)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAnUnchangedFileIsOpenedOnce(t *testing.T) {
	c := newFileCache()
	p := filepath.Join(t.TempDir(), "d1.json")
	put(t, p, "one")
	aged(t, p, time.Hour)
	for range 3 {
		if b, err := c.ReadFile(p); err != nil || string(b) != "one" {
			t.Fatalf("got %q, %v", b, err)
		}
	}
	if n := c.opens.Load(); n != 1 {
		t.Errorf("opened %d times, want 1", n)
	}
}

func TestAChangedFileIsReadAtOnce(t *testing.T) {
	c := newFileCache()
	dir := t.TempDir()
	p := filepath.Join(dir, "d1.json")
	want := func(text string) {
		t.Helper()
		if b, err := c.ReadFile(p); err != nil || string(b) != text {
			t.Fatalf("got %q, %v, want %q", b, err, text)
		}
	}
	put(t, p, "one")
	aged(t, p, time.Hour)
	want("one")
	// Replaced by a rename, with the same size and the same time.
	info, _ := os.Stat(p)
	tmp := filepath.Join(dir, "tmp")
	put(t, tmp, "two")
	os.Chtimes(tmp, info.ModTime(), info.ModTime())
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
	want("two")
	// Written in place, the same size.
	put(t, p, "six")
	want("six")
	put(t, p, "ten")
	want("ten")
	os.Remove(p)
	if _, err := c.ReadFile(p); !os.IsNotExist(err) {
		t.Fatalf("a file that has gone: %v", err)
	}
	if len(c.files) != 0 {
		t.Error("a file that has gone is still kept")
	}
}

func TestACallerCannotChangeWhatIsKept(t *testing.T) {
	c := newFileCache()
	dir := t.TempDir()
	p := filepath.Join(dir, "d1.json")
	put(t, p, "one")
	aged(t, p, time.Hour)
	aged(t, dir, time.Hour)
	for range 2 {
		b, _ := c.ReadFile(p)
		if string(b) != "one" {
			t.Fatalf("got %q", b)
		}
		b[0] = 'X'
		es, _ := c.ReadDir(dir)
		if len(es) != 1 || es[0].Name() != "d1.json" {
			t.Fatalf("got %v", es)
		}
		es[0] = nil
	}
}

func TestAFolderIsListedAgainOnlyWhenItChanges(t *testing.T) {
	c := newFileCache()
	dir := t.TempDir()
	names := func() (out []string) {
		t.Helper()
		es, err := c.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			out = append(out, e.Name())
		}
		return
	}
	put(t, filepath.Join(dir, "d1.json"), "one")
	aged(t, dir, time.Hour)
	names()
	names()
	if n := c.opens.Load(); n != 1 {
		t.Errorf("listed %d times, want 1", n)
	}
	put(t, filepath.Join(dir, "d2.json"), "two")
	if got := names(); !slices.Equal(got, []string{"d1.json", "d2.json"}) {
		t.Errorf("after an add: %v", got)
	}
	// Two changes too close together for the folder's time to tell apart.
	put(t, filepath.Join(dir, "d3.json"), "three")
	info, _ := os.Stat(dir)
	names()
	put(t, filepath.Join(dir, "d4.json"), "four")
	os.Chtimes(dir, info.ModTime(), info.ModTime())
	if got := names(); len(got) != 4 {
		t.Errorf("a change in the same moment was missed: %v", got)
	}
	os.Remove(filepath.Join(dir, "d1.json"))
	if got := names(); len(got) != 3 {
		t.Errorf("after a delete: %v", got)
	}
}

func TestAFileListedKeepsSayingWhatItIsNow(t *testing.T) {
	c := newFileCache()
	dir := t.TempDir()
	p := filepath.Join(dir, "d1.json")
	put(t, p, "one")
	aged(t, dir, time.Hour)
	c.ReadDir(dir)
	put(t, p, "longer")
	es, _ := c.ReadDir(dir)
	info, err := es[0].Info()
	if err != nil || info.Size() != 6 {
		t.Fatalf("got %v, %v, want the size it has now", info, err)
	}
}

// Two writes in one tick of the disk's clock look the same, so what was
// only just written is read again.
func TestTwoWritesInTheSameMomentAreBothSeen(t *testing.T) {
	c := newFileCache()
	p := filepath.Join(t.TempDir(), "d1.json")
	at := time.Now().Add(-time.Hour)
	c.now = func() time.Time { return at.Add(10 * time.Millisecond) }
	for _, text := range []string{"one", "two"} {
		put(t, p, text)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		if b, err := c.ReadFile(p); err != nil || string(b) != text {
			t.Fatalf("got %q, %v, want %q", b, err, text)
		}
	}
}
