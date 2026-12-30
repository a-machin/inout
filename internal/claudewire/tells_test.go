package claudewire

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTellsAtStart(t *testing.T) {
	const group = `{"hooks":[{"type":"command","command":"\"/opt/x/inout\" hook"}]}`
	for name, c := range map[string]struct {
		settings string
		want     bool
	}{
		"the hook":         {`{"hooks":{"SessionStart":[` + group + `]}}`, true},
		"an empty matcher": {`{"hooks":{"SessionStart":[{"matcher":"","hooks":[{"type":"command","command":"\"/opt/x/inout\" hook"}]}]}}`, true},
		"only on startup":  {`{"hooks":{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"\"/opt/x/inout\" hook"}]}]}}`, false},
		"every hook off":   {`{"disableAllHooks":true,"hooks":{"SessionStart":[` + group + `]}}`, false},
		"not off":          {`{"disableAllHooks":false,"hooks":{"SessionStart":[` + group + `]}}`, true},
		"another event":    {`{"hooks":{"Stop":[` + group + `]}}`, false},
		"somebody else's":  {`{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"say hi"}]}]}}`, false},
		"no hooks":         {`{}`, false},
		"broken":           {`{"hooks":`, false},
		"not an object":    {`[]`, false},
	} {
		file := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(file, []byte(c.settings), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := TellsAtStart(file); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if TellsAtStart(filepath.Join(t.TempDir(), "none")) {
		t.Error("with no file it said yes")
	}
}
