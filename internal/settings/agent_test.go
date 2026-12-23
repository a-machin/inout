package settings

import (
	"os"
	"path/filepath"
	"testing"
)

// The default agent and model are read as written. One that would be an
// option on a command line, or break a line, counts as not set.
func TestLoadAgentAndModel(t *testing.T) {
	for _, tc := range []struct{ file, agent, model string }{
		{`{}`, "", ""},
		{`{"agent": "codex", "model": "some-model"}`, "codex", "some-model"},
		{`{"agent": "-codex", "model": "--help"}`, "", ""},
		{`{"agent": "co\ndex", "model": "a\rb"}`, "", ""},
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(tc.file), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if s.Agent != tc.agent || s.Model != tc.model {
			t.Errorf("%s: agent %q and model %q, want %q and %q", tc.file, s.Agent, s.Model, tc.agent, tc.model)
		}
	}
}
