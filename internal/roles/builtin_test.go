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
