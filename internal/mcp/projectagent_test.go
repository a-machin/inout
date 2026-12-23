package mcp

import (
	"encoding/json"
	"testing"
)

func TestProjectCreatePassesOnAgentAndModel(t *testing.T) {
	f := startFake(t)
	f.answers["project-create"] = map[string]any{"project": "dig"}
	if got, bad := callTool(t, connect(t, "3"), "project_create", map[string]any{"name": "Dig", "shape": "planned", "agent": "codex", "model": "m"}); bad {
		t.Fatal(got)
	}
	var sent map[string]any
	calls := f.got()
	if len(calls) != 1 || json.Unmarshal(calls[0].Args, &sent) != nil || sent["agent"] != "codex" || sent["model"] != "m" {
		t.Fatalf("sent %+v", calls)
	}
}
