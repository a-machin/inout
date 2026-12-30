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

// In a short block it takes one row, and none while the session asks something,
// so the question is there to read.
func TestTheTestsLineGivesWay(t *testing.T) {
	tab := protocol.TabInfo{Kind: "claude", Name: "Login page", State: "done", Record: &protocol.SessionRecord{Summary: strings.Repeat("Adding the sign-in form. ", 6)}, Tests: "TestSave failed, and passes without zebra", TestsAt: sessionNow.Unix()}
	block := func(h int) string {
		var out []string
		for _, l := range blockLines(theme.Default(), sessionFacts{Tab: tab, Now: sessionNow}, 33, h) {
			out = append(out, l.text())
		}
		return strings.Join(out, "\n")
	}
	if got := block(5); !strings.Contains(got, "Tests at") || strings.Contains(got, "zebra") {
		t.Errorf("5 rows, want one of them:\n%s", got)
	}
	if got := block(12); !strings.Contains(got, "zebra") {
		t.Errorf("12 rows, want all of it:\n%s", got)
	}
	tab.State, tab.NeedsYou = "needs_you", "Push it?"
	if got := block(5); !strings.Contains(got, "Push it?") || strings.Contains(got, "Tests at") {
		t.Errorf("5 rows, asking:\n%s", got)
	}
	if got := block(12); !strings.Contains(got, "Push it?") || !strings.Contains(got, "Tests at") {
		t.Errorf("12 rows, asking:\n%s", got)
	}
}
