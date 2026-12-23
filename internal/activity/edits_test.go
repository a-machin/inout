package activity

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
)

func toolLines(id, name, input, at string, failed bool) string {
	return `{"sessionId":"s","type":"assistant","timestamp":"` + at + `","message":{"content":[{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":` + input + `}]}}
{"sessionId":"s","type":"user","timestamp":"` + at + `","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","is_error":` + strconv.FormatBool(failed) + `}]}}
`
}

func TestReadEdits(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "project", "s", "subagents")
	if err := os.MkdirAll(sub, 0700); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 20<<10)
	main := toolLines("m", "MultiEdit", `{"file_path":"a.go","edits":[{"old_string":"one","new_string":"two"},{"old_string":"three","new_string":"four"}]}`, "2026-12-18T01:00:00Z", false) +
		toolLines("w", "Write", `{"file_path":"new.go","content":"package new\n"}`, "2026-12-18T02:00:00Z", false) +
		toolLines("f", "Edit", `{"file_path":"bad.go","old_string":"a","new_string":"b"}`, "2026-12-18T03:00:00Z", true) +
		toolLines("c", "Edit", `{"file_path":"big.go","old_string":"a","new_string":"`+long+`"}`, "2026-12-18T04:00:00Z", false) +
		`{"sessionId":"s","type":"user","message":{"content":"a prompt, not an edit"}}
`
	child := strings.ReplaceAll(toolLines("z", "Edit", `{"file_path":"child.go","old_string":"p","new_string":"q"}`, "2026-12-18T05:00:00Z", false),
		`"sessionId":"s",`, `"sessionId":"s","isSidechain":true,`)
	for path, data := range map[string]string{filepath.Join(root, "project", "s.jsonl"): main, filepath.Join(sub, "agent-1.jsonl"): child} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ReadEdits(t.Context(), claude.NewReader(root), "s")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, e := range got.Events {
		if !e.Edited {
			t.Fatalf("not an edit: %+v", e)
		}
		paths = append(paths, e.Path)
	}
	if strings.Join(paths, " ") != "child.go big.go new.go a.go a.go" {
		t.Fatalf("paths %v", paths)
	}
	ev := got.Events
	if !ev[0].Sub || ev[1].Sub {
		t.Fatal("only the subagent's edit is marked as one")
	}
	if !ev[1].Clipped || len(ev[1].After) > maxEditText+3 || ev[0].Clipped {
		t.Fatalf("clipping: %v, %d", ev[1].Clipped, len(ev[1].After))
	}
	if !ev[2].Written || ev[2].Before != "" || ev[2].After != "package new\n" {
		t.Fatalf("write: %+v", ev[2])
	}
	if ev[3].Before != "three" || ev[4].Before != "one" {
		t.Fatalf("a multi edit, newest first: %+v %+v", ev[3], ev[4])
	}

	all, err := Read(t.Context(), claude.NewReader(root), "s")
	if err != nil {
		t.Fatal(err)
	}
	edited := 0
	for _, e := range all.Events {
		if e.Edited {
			edited++
		}
	}
	if edited != 4 {
		t.Fatalf("the timeline marks %d edits, want the Write and both of the MultiEdit's and the big one", edited)
	}
}
