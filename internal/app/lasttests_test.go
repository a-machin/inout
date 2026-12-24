package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// The Session block says what's known of a session's failed tests once it has
// stopped working, and nothing when none failed.
func TestTheBlockSaysWhatIsKnownOfFailedTests(t *testing.T) {
	block := func(state, tests string) string {
		tab := protocol.TabInfo{Kind: "claude", Name: "Login page", State: state, Tests: tests, TestsAt: sessionNow.Unix()}
		var out []string
		for _, l := range blockLines(theme.Default(), sessionFacts{Tab: tab, Now: sessionNow}, 100, unbounded) {
			out = append(out, l.text())
		}
		return strings.Join(out, "\n")
	}
	const line = "TestSave failed, and passes without its change"
	want := "Tests at " + clockTime(sessionNow.Unix(), sessionNow) + ": " + line
	if got := block("done", line); !strings.Contains(got, want) {
		t.Errorf("no %q in\n%s", want, got)
	}
	if got := block("working", line); strings.Contains(got, line) {
		t.Errorf("while it works:\n%s", got)
	}
	if got := block("done", ""); strings.Contains(got, "Tests at") {
		t.Errorf("with none:\n%s", got)
	}
}
