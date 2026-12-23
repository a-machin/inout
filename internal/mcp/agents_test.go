package mcp

import (
	"encoding/json"
	"testing"
)

// new_tab and start_session pass on the agent and model asked for, and a
// new_tab that names one without a kind isn't a shell.
func TestAgentAndModelReachTheServer(t *testing.T) {
	for _, tc := range []struct {
		tool string
		args map[string]any
		op   string
		want map[string]any
	}{
		{"new_tab", map[string]any{"agent": "codex", "model": "m", "prompt": "go"}, "new-tab",
			map[string]any{"kind": "agent", "agent": "codex", "model": "m", "prompt": "go"}},
		{"new_tab", map[string]any{"model": "m"}, "new-tab", map[string]any{"kind": "agent", "model": "m"}},
		{"new_tab", map[string]any{"kind": "claude", "model": "m"}, "new-tab", map[string]any{"kind": "claude", "model": "m"}},
		{"new_tab", map[string]any{}, "new-tab", map[string]any{"kind": "shell"}},
		{"start_session", map[string]any{"role": "builder", "agent": "codex", "model": "m"}, "start-session",
			map[string]any{"role": "builder", "agent": "codex", "model": "m"}},
	} {
		f := startFake(t)
		f.answers[tc.op] = "4f2a"
		if got, bad := callTool(t, connect(t, "3"), tc.tool, tc.args); bad || got != "4f2a" {
			t.Errorf("%s %v answered %q", tc.tool, tc.args, got)
		}
		calls := f.got()
		var sent map[string]any
		if len(calls) != 1 || calls[0].Op != tc.op || json.Unmarshal(calls[0].Args, &sent) != nil {
			t.Fatalf("%s %v called %+v", tc.tool, tc.args, calls)
		}
		if got, want := asJSON(t, sent), asJSON(t, tc.want); got != want {
			t.Errorf("%s %v sent %s, want %s", tc.tool, tc.args, got, want)
		}
	}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
