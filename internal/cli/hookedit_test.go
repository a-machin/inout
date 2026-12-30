package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// edited runs the hook for a tool about to change file, with the server
// answering said, and gives what was sent and printed.
func edited(t *testing.T, tool string, input map[string]any, said string) (sent, printed string) {
	t.Helper()
	oldFind, oldCall := findClaude, call
	t.Cleanup(func() { findClaude, call = oldFind, oldCall })
	findClaude = func() int { return 4242 }
	call = func(_ context.Context, op, _ string, args, out any) error {
		if op == "hook" {
			b, _ := json.Marshal(args)
			sent = string(b)
			*out.(*hookAnswer) = hookAnswer{Taken: true, Context: said}
		}
		return nil
	}
	payload, err := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "session_id": "s", "tool_name": tool, "tool_input": input})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := Hook(bytes.NewReader(payload), &out, envOf(map[string]string{"INOUT_TAB_ID": "3"})); code != 0 {
		t.Fatalf("exit %d", code)
	}
	return sent, out.String()
}

func TestHookSaysWhereAnEditIs(t *testing.T) {
	file := filepath.Join(t.TempDir(), "keys.go")
	if err := os.WriteFile(file, []byte("package a\n\nfunc handleKey() {\n\tsecret := 1\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const spans = `"spans":[{"First":4,"Last":4,"Func":"handleKey"}]`
	sent, printed := edited(t, "Edit", map[string]any{"file_path": file, "old_string": "secret := 1", "new_string": "secret := 2"}, "InOut: another session")
	if !strings.Contains(sent, spans) {
		t.Errorf("sent %s", sent)
	}
	if strings.Contains(sent, "secret") {
		t.Errorf("what's in the file was sent: %s", sent)
	}
	// It adds to what Claude knows, and has no say in whether the edit runs.
	if want := `{"hookSpecificOutput":{"hookEventName":"PreToolUse","additionalContext":"InOut: another session"}}` + "\n"; printed != want {
		t.Errorf("printed %s, want %s", printed, want)
	}

	sent, printed = edited(t, "Write", map[string]any{"file_path": file, "content": "package a\n\nfunc handleKey() {\n\tsecret := 2\n}\n"}, "")
	if !strings.Contains(sent, spans) || printed != "" {
		t.Errorf("a Write sent %s and printed %q", sent, printed)
	}
}

func TestHookLeavesOutAnEditItCantPlace(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		tool  string
		input map[string]any
	}{
		"no such file":    {"Edit", map[string]any{"file_path": filepath.Join(dir, "gone.go"), "old_string": "a", "new_string": "b"}},
		"a folder":        {"Write", map[string]any{"file_path": dir, "content": "a"}},
		"a relative path": {"Write", map[string]any{"file_path": "a.go", "content": "a"}},
		"a read":          {"Read", map[string]any{"file_path": filepath.Join(dir, "gone.go")}},
	} {
		if sent, _ := edited(t, c.tool, c.input, ""); sent == "" || strings.Contains(sent, `"Edit":`) {
			t.Errorf("%s: sent %s", name, sent)
		}
	}
	if sent, _ := edited(t, "Write", map[string]any{"file_path": filepath.Join(dir, "new.go"), "content": "a"}, ""); !strings.Contains(sent, `"Edit":{"file":`) || strings.Contains(sent, "spans") {
		t.Errorf("a new file: sent %s", sent)
	}
}
