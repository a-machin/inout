package activity

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/claude"
)

// parse reads data as session s's conversation. clipped has its first bytes
// beyond what is read.
func parse(t *testing.T, data string, clipped bool) (Result, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	opts := options{textMax: maxText}
	if clipped {
		opts.limit = int64(len(data)) - 3
	}
	return read(t.Context(), claude.NewReader(""), path, "s", opts)
}

func TestTranscript(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "project")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	log := `{"sessionId":"s","type":"user","timestamp":"2026-12-18T01:02:03Z","message":{"content":"Fix this"}}
{"sessionId":"s","type":"assistant","message":{"content":[{"type":"thinking","thinking":"hidden"},{"type":"text","text":"On it"},{"type":"tool_use","id":"a","name":"Edit","input":{"file_path":"a.go","old_string":"a\nb","new_string":""}},{"type":"tool_use","id":"b","name":"Edit","input":{"file_path":"b.go","old_string":"x","new_string":"y"}}]}}
{"sessionId":"s","type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b","is_error":true,"content":"hidden"},{"type":"text","text":"hidden"}]}}
{"sessionId":"s","type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"hidden"}]}}
{"sessionId":"s","type":"assistant","message":{"content":[{"type":"tool_use","id":"c","name":"Bash","input":{"command":"hidden"}}]}}
`
	if err := os.WriteFile(filepath.Join(dir, "s.jsonl"), []byte(log), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Read(t.Context(), claude.NewReader(root), "s")
	if err != nil || got.Partial || len(got.Events) != 5 {
		t.Fatalf("got %+v, %v", got, err)
	}
	ev := got.Events
	if ev[0].Label != "Bash" || ev[0].Detail != "No result recorded" || ev[1].Detail != "Failed" || ev[1].Edited || ev[1].Before != "" {
		t.Fatal(ev)
	}
	if !ev[2].Edited || ev[2].Path != "a.go" || ev[2].After != "" || ev[2].Before != "a\nb" || ev[2].Detail != "Completed" {
		t.Fatal(ev[2])
	}
	if ev[3].Label != "Reply" || ev[3].Detail != "On it" || ev[4].Label != "Prompt" || ev[4].At.Hour() != 1 {
		t.Fatal(ev)
	}
}

func TestSkipForeignSyntheticAndPartial(t *testing.T) {
	data := `{"sessionId":"other","type":"user","message":{"content":"foreign"}}
{"sessionId":"s","isSidechain":true,"type":"user","message":{"content":"side"}}
{"sessionId":"s","isMeta":true,"type":"user","message":{"content":"meta"}}
{"sessionId":"s","type":"user","message":{"content":"<task-notification>task"}}
malformed
{"sessionId":"s","type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"Edit","input":{"file_path":"x.go","new_string":"z"}}]}}
{"sessionId":"s","type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a"}]}}
{"sessionId":"s","type":"user","message":{"content":"partial`
	got, err := parse(t, data, false)
	if err != nil || !got.Partial || len(got.Events) != 1 || got.Events[0].Edited {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestReadLimits(t *testing.T) {
	const line = `{"sessionId":"s","type":"user","message":{"content":"sample"}}` + "\n"
	got, err := parse(t, strings.Repeat(line, 201), false)
	if err != nil || !got.Partial || len(got.Events) != 200 {
		t.Fatalf("got %d events, partial %v, %v", len(got.Events), got.Partial, err)
	}
	got, err = parse(t, "truncated\n"+line, true)
	if err != nil || !got.Partial || len(got.Events) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if s := excerpt(strings.Repeat("界", 2000)); !utf8.ValidString(s) || len(s) > maxText+3 {
		t.Fatal("broken excerpt")
	}
	root := t.TempDir()
	for _, s := range []string{"", "../s", "*", "a/b", "."} {
		if _, err := Read(t.Context(), claude.NewReader(root), s); !errors.Is(err, fs.ErrInvalid) {
			t.Fatalf("Read %q: %v", s, err)
		}
	}
	if _, err := Read(t.Context(), claude.NewReader(root), "absent"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Read(ctx, claude.NewReader(root), "s"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
