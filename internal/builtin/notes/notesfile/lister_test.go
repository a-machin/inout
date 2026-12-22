package notesfile

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func writeNote(t testing.TB, dir, id, body, claude string) string {
	t.Helper()
	path := filepath.Join(dir, id+".md")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if claude != "" {
		if err := os.WriteFile(ClaudeJSON(path), []byte(claude), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// A Lister gives what List does after every kind of change to a note, and
// reads only the notes that changed.
func TestListerSeesEveryChange(t *testing.T) {
	dir := t.TempDir()
	path := writeNote(t, dir, "20261201-aaaa", "# One\nbody\n", `{"title":"First","summary":"s","hashtags":["x"]}`)
	writeNote(t, dir, "20261201-bbbb", "# Two\nbody\n", "")
	empty := writeNote(t, dir, "20261201-cccc", "# Empty\n", "")
	var l Lister
	same := func(what string, read int) {
		t.Helper()
		before := l.reads
		got, err := l.List(dir)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := List(dir)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("after %s it gave %+v, want %+v", what, got, want)
		}
		if n := l.reads - before; n != read {
			t.Fatalf("after %s it read %d notes, want %d", what, n, read)
		}
	}
	touch := func(p, body string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(time.Hour)
		os.Chtimes(p, at, at)
	}
	same("the first look", 3)
	same("nothing", 0)
	touch(path, "# Uno\nbody\n")
	same("a new heading", 1)
	touch(ClaudeJSON(path), `{"title":"Again","summary":"s","hashtags":["y"]}`)
	same("a new record", 1)
	touch(ClaudeMD(empty), "written")
	same("a record for an empty note", 1)
	os.Remove(ClaudeMD(empty))
	same("that record going", 1)
	os.Remove(path)
	same("a note going", 0)
	if len(l.kept) != 2 {
		t.Errorf("it keeps %d notes, want 2", len(l.kept))
	}
	got, _ := l.List(dir)
	got[0].Title = "changed"
	same("a caller changing what it was given", 0)
}

func BenchmarkLister(b *testing.B) {
	dir := b.TempDir()
	for i := range 200 {
		writeNote(b, dir, fmt.Sprintf("20261201-%04x", i), "# Note\nbody\n", fmt.Sprintf(`{"title":"T%d","summary":"s","hashtags":["x"],"log":%q}`, i, make([]byte, 4000)))
	}
	b.Run("every note read", func(b *testing.B) {
		for b.Loop() {
			List(dir)
		}
	})
	var l Lister
	l.List(dir)
	b.Run("nothing changed", func(b *testing.B) {
		for b.Loop() {
			l.List(dir)
		}
	})
}
