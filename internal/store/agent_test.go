package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/agent"
)

// A tab's agent comes back whole, and a record without one is written with
// no mention of it, as before.
func TestSaveAgent(t *testing.T) {
	c, err := agent.Shipped().Choose(agent.Levels{Session: agent.Pick{Agent: "codex", Model: "some-model"}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "tabs.json")
	if err := Save(path, []TabRecord{{ID: "a", Kind: "agent", Agent: &c}, {ID: "b", Kind: "claude"}}); err != nil {
		t.Fatal(err)
	}
	tabs, err := LoadTabs(path)
	if err != nil {
		t.Fatal(err)
	}
	got := tabs[0].Agent
	if got == nil || got.Agent.ID() != "codex" || got.Model != "some-model" || got.ModelFrom != agent.FromSession || !got.Agent.Can(agent.FirstMessage) {
		t.Fatalf("the agent came back as %+v", got)
	}
	if tabs[1].Agent != nil {
		t.Fatalf("a tab with none got %+v", tabs[1].Agent)
	}
	b, _ := os.ReadFile(path)
	if n := strings.Count(string(b), `"agent": {`); n != 2 { // the choice and the agent in it, for the first tab only
		t.Fatalf("%d agents in %s", n, b)
	}
}
