package roles

import (
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestBuiltinRolesLoad checks the roles InOut ships: each parses, is named
// after its file, and none limits its tools (every role is a full agent;
// its prompt says what it mustn't do).
func TestBuiltinRolesLoad(t *testing.T) {
	files, err := fs.Glob(builtins, "builtin/*.md")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"builder", "harness", "improver", "planner", "repo", "reviewer", "scout", "standing", "writer"}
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
		head, _, _ := strings.Cut(strings.TrimPrefix(string(data), "---\n"), "\n---\n")
		var fm struct {
			Tools      any `yaml:"tools"`
			Disallowed any `yaml:"disallowedTools"`
			InOut      struct {
				MCP    any `yaml:"mcp"`
				Skills any `yaml:"skills"`
			} `yaml:"inout"`
		}
		if err := yaml.Unmarshal([]byte(head), &fm); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if fm.Tools != nil || fm.Disallowed != nil || fm.InOut.MCP != nil || fm.InOut.Skills != nil {
			t.Errorf("%s still limits its tools: %+v", f, fm)
		}
		loaded[name] = r
	}
	if !slices.Equal(got, want) {
		t.Fatalf("builtin roles %v, want %v", got, want)
	}
	if r := loaded["scout"]; r.Model != "haiku" {
		t.Errorf("scout's model is %q, want haiku", r.Model)
	}
}

// The roles whose main agents direct say so, and no role says otherwise. The
// ones that do a piece of work aren't told to hand it on.
func TestBuiltinRolesSayWhoDoesTheWork(t *testing.T) {
	for name, directs := range map[string]bool{"harness": true, "planner": true, "repo": true, "standing": true,
		"builder": false, "writer": false, "scout": false, "reviewer": false, "improver": false} {
		data, err := builtins.ReadFile("builtin/" + name + ".md")
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if got := strings.Contains(text, "You direct the work and never do it"); got != directs {
			t.Errorf("%s says it directs: %v", name, got)
		}
		for _, old := range []string{"small things yourself", "small things itself", "Leave finished sessions"} {
			if strings.Contains(text, old) {
				t.Errorf("%s still says %q", name, old)
			}
		}
	}
}
