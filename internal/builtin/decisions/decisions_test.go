package decisions

import (
	"slices"
	"testing"

	pluginapi "github.com/AaronMachin/inout/internal/plugin"
)

// InOut takes the manifest as it is in the binary, with each tool's schema and the
// instructions, and has a program for every command it names.
func TestTheBuiltInIsWhole(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	t.Setenv("INOUT_BIN", "/opt/inout")
	b, ok := pluginapi.FindBuiltin("decisions")
	if !ok {
		t.Fatal("it isn't registered")
	}
	m, err := pluginapi.BuiltinManifest(b)
	if err != nil {
		t.Fatal(err)
	}
	if m.InstructionsText == "" || len(m.MCPTools) == 0 {
		t.Errorf("instructions %q, %d tools", m.InstructionsText, len(m.MCPTools))
	}
	var commands [][]string
	for _, s := range m.Spaces {
		commands = append(commands, s.Command)
	}
	for _, p := range m.Panels {
		commands = append(commands, p.Command)
	}
	for _, h := range m.ClaudeHooks {
		commands = append(commands, h.Command)
	}
	for _, c := range commands {
		if len(c) < 4 || !slices.Equal(c[:3], []string{"/opt/inout", "builtin", "decisions"}) || b.Programs[c[3]] == nil {
			t.Errorf("no program for %q", c)
		}
	}
}
