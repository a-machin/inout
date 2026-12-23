package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// The Session block names the agent when the server says it isn't the default.
func TestBlockNamesTheAgent(t *testing.T) {
	block := func(tab protocol.TabInfo) string {
		var rows []string
		for _, l := range blockLines(theme.Default(), sessionFacts{Tab: tab, Now: sessionNow}, 60, unbounded) {
			rows = append(rows, l.text())
		}
		return strings.Join(rows, "\n")
	}
	other := protocol.TabInfo{Kind: "agent", Name: "1B1 Sign-in", RoleLabel: "Builder", Cwd: "/srv", Running: true,
		Agent: "Codex"}
	if got := block(other); !strings.HasPrefix(got, "1B1 Sign-in · Builder · Codex\n") || strings.Contains(got, "· agent") {
		t.Errorf("another agent's tab says\n%s", got)
	}
	other.Agent = "" // the default
	if got := block(other); strings.Contains(got, "Codex") {
		t.Errorf("the default agent is named:\n%s", got)
	}
	named := protocol.TabInfo{Kind: "agent", Name: "Codex", Cwd: "/srv", Agent: "Codex"}
	if got := block(named); strings.Count(got, "Codex") != 1 {
		t.Errorf("a tab named after its agent says\n%s", got)
	}
	claude := protocol.TabInfo{Kind: "claude", Name: "x", State: "working", Agent: "Claude"}
	if got := block(claude); !strings.HasPrefix(got, "x · Claude\n") {
		t.Errorf("a Claude that isn't the default says\n%s", got)
	}
}
