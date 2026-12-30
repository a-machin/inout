package keys

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The shortcuts of the plugins InOut comes with say what they do, as its own
// do. "From the notes plugin." says nothing to somebody new.
func TestBuiltInPluginsShortcutsSayWhatTheyDo(t *testing.T) {
	files, err := filepath.Glob("../builtin/*/inout-plugin.toml")
	if err != nil || len(files) < 3 {
		t.Fatalf("%d manifests, %v", len(files), err)
	}
	command := regexp.MustCompile(`(?m)^\[\[commands\]\]\nid = "([^"]+)"`)
	there := map[string]bool{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range command.FindAllStringSubmatch(string(b), -1) {
			there[m[1]] = true
			u := setup(nil)
			u.Commands = []PluginCommand{{ID: m[1], Label: "Made up", Plugin: "made-up"}}
			for _, r := range u.Rows() {
				if string(r.Action) == m[1] && (r.About == "" || strings.HasPrefix(r.About, "From the")) {
					t.Errorf("%s only says %q", m[1], r.About)
				}
			}
		}
	}
	if len(there) < 9 {
		t.Errorf("only found %v", there)
	}
	for id := range commandWords {
		if !there[id] {
			t.Errorf("%s has words and is no command", id)
		}
	}
}
