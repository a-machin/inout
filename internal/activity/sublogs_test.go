package activity

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
)

// With more subagent logs than are read, the newest by time are kept,
// whatever their names.
func TestReadEditsKeepsTheNewestSubagentLogs(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "project", "s", "subagents")
	if err := os.MkdirAll(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "project", "s.jsonl"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	for i := range maxSubLogs + 1 {
		// Names run the other way to age: the first by name is the newest.
		path := filepath.Join(sub, fmt.Sprintf("agent-%02d.jsonl", i))
		at := start.Add(time.Duration(maxSubLogs-i) * time.Minute)
		line := toolLines("e", "Edit", fmt.Sprintf(`{"file_path":"%02d.go","old_string":"p","new_string":"q"}`, i), at.Format(time.RFC3339), false)
		if err := os.WriteFile(path, []byte(line), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ReadEdits(t.Context(), claude.NewReader(root), "s")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Events) != maxSubLogs || got.Events[0].Path != "00.go" || !got.Partial {
		t.Fatalf("%d events, first %+v, partial %v", len(got.Events), got.Events[0], got.Partial)
	}
}
