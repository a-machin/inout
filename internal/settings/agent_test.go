package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The default agent and model are read as written. One that can't be used is
// a problem, so that starting a session says so rather than starting Claude.
func TestLoadAgentAndModel(t *testing.T) {
	for _, tc := range []struct{ file, agent, model string }{
		{`{}`, "", ""},
		{`{"agent": "codex", "model": "some-model"}`, "codex", "some-model"},
		{`{"agent": "-codex", "model": "--help"}`, "", ""},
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
		if wrong := strings.Contains(tc.file, "--help"); wrong != (len(s.Problems) == 2) {
			t.Errorf("%s: problems %v", tc.file, s.Problems)
		}
	}
}
