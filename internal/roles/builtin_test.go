package roles

import (
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
)

// may reports whether role r can use tool: listed (or every tool when none
// are) and not disallowed, as a whole tool or a rule on it (`Bash(git
// push:*)` limits Bash, it doesn't take it away).
func (r Role) may(tool string) bool {
	if slices.Contains(r.DisallowedTools, tool) {
		return false
	}
	return len(r.Tools) == 0 || slices.Contains(r.agentTools(), tool)
}

// TestBuiltinRolesLoad checks the roles InOut ships: each parses, is named
// after its file, and the read-only ones and the writer can't do what
// their prompts say they won't.
func TestBuiltinRolesLoad(t *testing.T) {
	files, err := fs.Glob(builtins, "builtin/*.md")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"builder", "harness", "planner", "reviewer", "scout", "standing", "writer"}
	var got []string
	loaded := map[string]Role{}
	for _, f := range files {
		name := strings.TrimSuffix(path.Base(f), ".md")
		got = append(got, name)
		data, err := builtins.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		r, err := parse(string(data))
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if r.Name != name {
			t.Errorf("%s: its name field says %q", f, r.Name)
		}
		if strings.Contains(r.Prompt, "placeholder") {
			t.Errorf("%s is still a placeholder", f)
		}
		if strings.Contains(r.Prompt+r.Description, "—") {
			t.Errorf("%s has an em-dash", f)
		}
		loaded[name] = r
	}
	if !slices.Equal(got, want) {
		t.Fatalf("builtin roles %v, want %v", got, want)
	}
	for _, name := range []string{"reviewer", "scout"} {
		for _, tool := range []string{"Edit", "Write", "NotebookEdit"} {
			if loaded[name].may(tool) {
				t.Errorf("%s can use %s", name, tool)
			}
		}
	}
	if r := loaded["writer"]; r.may("Bash") {
		t.Errorf("writer can use Bash (tools %v)", r.Tools)
	}
	if r := loaded["writer"]; !slices.Contains(r.DisallowedTools, "mcp__claude_ai_Slack__slack_send_message") {
		t.Errorf("writer can send Slack messages (disallowed %v)", r.DisallowedTools)
	}
	if r := loaded["scout"]; r.Model != "haiku" {
		t.Errorf("scout's model is %q, want haiku", r.Model)
	}
}
