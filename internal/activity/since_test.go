package activity

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/conversation"
)

// countedReader counts the files read.
type countedReader struct {
	conversation.Reader
	reads int
}

func (r *countedReader) ReadBack(path string, limit int64, want conversation.Want, entry func(*conversation.Entry) bool) (bool, error) {
	r.reads++
	return r.Reader.ReadBack(path, limit, want, entry)
}

// A session is read again when its own file or a subagent's has changed, and
// not otherwise.
func TestReadEditsSinceReadsOnlyWhatChanged(t *testing.T) {
	root := t.TempDir()
	at := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	write := func(name, file string) {
		t.Helper()
		path := filepath.Join(root, "project", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Minute)
		line := toolLines("e", "Edit", `{"file_path":"`+file+`","old_string":"p","new_string":"q"}`, at.Format(time.RFC3339), false)
		if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	r := &countedReader{Reader: claude.NewReader(root)}
	was := ""
	look := func(what string, reads, events int) {
		t.Helper()
		r.reads = 0
		out, now, err := ReadEditsSince(t.Context(), r, "s", was)
		if err != nil {
			t.Fatal(err)
		}
		if r.reads != reads || len(out.Events) != events || now == "" || (now == was) != (reads == 0) {
			t.Fatalf("%s: read %d files, want %d, for %d edits, want %d; version %q, was %q", what, r.reads, reads, len(out.Events), events, now, was)
		}
		was = now
	}
	write("s.jsonl", "one.go")
	look("the first time", 1, 1)
	look("nothing changed", 0, 0)
	write("s.jsonl", "two.go") // as long as before, but later
	look("the session changed", 1, 1)
	write("s/subagents/agent-a.jsonl", "sub.go")
	look("a subagent started", 2, 2)
	look("nothing changed since", 0, 0)
	write("s/subagents/agent-a.jsonl", "sub.go")
	look("a subagent changed", 2, 2)
}

// failingReader can't read the subagents' files.
type failingReader struct{ conversation.Reader }

func (r failingReader) ReadBack(path string, limit int64, want conversation.Want, entry func(*conversation.Entry) bool) (bool, error) {
	if filepath.Base(filepath.Dir(path)) == "subagents" {
		return false, os.ErrPermission
	}
	return r.Reader.ReadBack(path, limit, want, entry)
}

// With a file that couldn't be read there's no version, so it's tried again.
func TestReadEditsSinceTriesAFailedFileAgain(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "project", "s", "subagents")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	line := []byte(toolLines("e", "Edit", `{"file_path":"one.go","old_string":"p","new_string":"q"}`, "2026-12-18T00:00:00Z", false))
	for _, path := range []string{filepath.Join(root, "project", "s.jsonl"), filepath.Join(sub, "agent-a.jsonl")} {
		if err := os.WriteFile(path, line, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, now, err := ReadEditsSince(t.Context(), failingReader{claude.NewReader(root)}, "s", "")
	if err != nil || len(out.Events) != 1 || !out.Partial || now != "" {
		t.Fatalf("%d edits, partial %v, version %q, %v", len(out.Events), out.Partial, now, err)
	}
}
