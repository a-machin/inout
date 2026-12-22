package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditDraft(t *testing.T) {
	text := "the brief\n\nwith 'quotes'"
	for name, c := range map[string]struct {
		file   string // "" for the prompt box's own
		answer draftAnswer
		err    error
		editor bool // the user's editor opens
		after  string
	}{
		"A pressed it":       {answer: draftAnswer{}, editor: true, after: "my draft"},
		"no server":          {err: errors.New("down"), editor: true, after: "my draft"},
		"reading":            {answer: draftAnswer{Mine: true}, after: "my draft"},
		"replacing":          {answer: draftAnswer{Mine: true, Text: &text}, after: text},
		"a plan, not a box":  {file: "plan.md", answer: draftAnswer{Mine: true, Text: &text}, after: "my draft"},
		"a plan, A's ctrl+g": {file: "plan.md", editor: true, after: "my draft"},
	} {
		t.Run(name, func(t *testing.T) {
			if c.file == "" {
				c.file = "claude-prompt-1234-ab.md"
			}
			path := filepath.Join(t.TempDir(), c.file)
			os.WriteFile(path, []byte("my draft"), 0o600)
			var ops []string
			var asked struct {
				Box  bool
				Text string
			}
			var opened []string
			oldCall, oldOpen := call, openEditor
			defer func() { call, openEditor = oldCall, oldOpen }()
			call = func(_ context.Context, op, caller string, args, out any) error {
				ops = append(ops, op+" "+caller)
				if op == "draft-open" {
					b, _ := json.Marshal(args)
					json.Unmarshal(b, &asked)
					b, _ = json.Marshal(c.answer)
					json.Unmarshal(b, out)
				}
				return c.err
			}
			openEditor = func(program string, args []string) error { opened = append([]string{program}, args...); return nil }
			env := envOf(map[string]string{"INOUT_TAB_ID": "t1", "INOUT_EDITOR": "/bin/code"})
			var stderr bytes.Buffer
			if code := EditDraft([]string{"-w", "-g", path + ":1"}, &stderr, env); code != 0 || stderr.Len() > 0 {
				t.Fatalf("exit %d, %s", code, &stderr)
			}
			if b, _ := os.ReadFile(path); string(b) != c.after {
				t.Errorf("the file has %q", b)
			}
			if want := "/bin/code -w -g " + path + ":1"; c.editor != (strings.Join(opened, " ") == want) {
				t.Errorf("opened %q", opened)
			}
			if box := strings.HasPrefix(c.file, "claude-prompt"); asked.Box != box || box && asked.Text != "my draft" {
				t.Errorf("asked %+v", asked)
			}
			if saved := len(ops) == 2 && ops[1] == "draft-saved t1"; saved != (c.after == text) {
				t.Errorf("calls %q", ops)
			}
			if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".*")); len(left) > 0 {
				t.Errorf("left %q behind", left)
			}
		})
	}
}
