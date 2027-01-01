package app

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

func shortText(f sessionFacts, w int) string {
	var out []string
	for _, l := range shortLines(theme.Default(), f, w, false) {
		out = append(out, l.text())
	}
	return strings.Join(out, "\n")
}

func TestShortSessionBlock(t *testing.T) {
	f := eightSteps()
	f.Tab.Since = 0
	f.Tab.Record.Now, f.Tab.Record.UpdatedAt = "wiring the keys", 0
	f.Tab.PromptAt, f.Tab.Auto, f.Tab.Decorations = 0, nil, nil
	f.Tab.ContextUsed, f.Tab.ContextWindow = 40, 100
	if got, want := shortText(f, 60), "wiring the keys\n◌ working · step 5 of 8 · context 40%"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got := shortText(f, 33); strings.Contains(got, "40%") || !strings.Contains(got, "working · step 5 of 8") {
		t.Errorf("with no room for \"context 40%%\" it's %q", got)
	}
	f.Tab.Record.Now = ""
	if got := shortText(f, 60); !strings.HasPrefix(got, "step 5\n") {
		t.Errorf("with nothing said it's its step: %q", got)
	}
	f.Tab.Look = "Which of the two?"
	if got := shortText(f, 60); !strings.HasPrefix(got, "Which of the two?\n") {
		t.Errorf("a flag doesn't show: %q", got)
	}
	f.Tab.Look, f.Tab.State, f.Tab.Stopped = "", "error", "usage limit"
	if got := shortText(f, 60); !strings.HasPrefix(got, "✗ stopped: usage limit") || !strings.Contains(got, "\nstep 5 of 8") {
		t.Errorf("stopped: %q", got)
	}
	for _, w := range []int{20, 33} {
		for _, l := range strings.Split(shortText(f, w), "\n") {
			if n := len([]rune(l)); n > w {
				t.Errorf("%q is %d wide in %d", l, n, w)
			}
		}
	}
}

// The key opens every session's whole summary, and again shuts it. Going to the
// block opens it too.
func TestSessionSummaryOpens(t *testing.T) {
	h := sessionWindow(t, "k", sessionTabs())
	whole := func() bool { return strings.Contains(sessionText(h), "Plan ▰") }
	if whole() {
		t.Fatalf("it starts open:\n%s", sessionText(h))
	}
	h.press("ctrl+b", "'")
	if !whole() {
		t.Fatalf("the key doesn't open it:\n%s", sessionText(h))
	}
	h.m.SelectTab("f")
	if !whole() {
		t.Errorf("the next session's is shut:\n%s", sessionText(h))
	}
	h.press("ctrl+b", "'")
	if whole() {
		t.Error("the key doesn't shut it")
	}
	h.m.Focus(BlockSession)
	if !whole() {
		t.Error("it's shut with the keys in it")
	}
}

// A click on what it says opens it, and the rows over it stay where they are.
func TestClickOpensTheSessionSummary(t *testing.T) {
	h := sessionWindow(t, "a", sessionTabs())
	x, y := cellOf(t, h, "fix the race in the ack")
	h.clicked(x, y)
	if h.m.FocusedBlock() != BlockSession || !strings.Contains(sessionText(h), "1A1 Sending") {
		t.Errorf("it isn't open:\n%s", sessionText(h))
	}
}

// What stopped a whole project shows in the short block too, unless it asks something.
func TestShortBlockSaysWhyNothingMoves(t *testing.T) {
	f := eightSteps()
	f.Tab.ProjectID, f.CarryAt = "p", f.Now.Add(time.Hour).Unix()
	f.Projects = []protocol.ProjectInfo{{ID: "p", Name: "Recipe app", Budget: "The week is at 85%. Stopped by your budget."}}
	if got := shortText(f, 33); !strings.Contains(got, "The week is at 85%.") || !strings.Contains(got, "Carrying on at ") || strings.Count(got, "\n") != 3 {
		t.Errorf("it says\n%s", got)
	}
	f.Tab.NeedsYou = "Which of the two?"
	if got := shortText(f, 33); strings.Contains(got, "85%") || strings.Contains(got, "Carrying") {
		t.Errorf("asking, it says\n%s", got)
	}
}

func TestShortBlockOfAShell(t *testing.T) {
	f := sessionFacts{Tab: protocol.TabInfo{ID: "z", Name: "zsh", Kind: "shell", Cwd: "/home/me/inout", Running: true}, Now: sessionNow, Home: "/home/me"}
	if got := shortText(f, 40); got != "~/inout" {
		t.Errorf("%q", got)
	}
}
