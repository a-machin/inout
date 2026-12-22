package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// harnesses is a window on project p with its harness, the main one and a
// session, each harness named for its tab as the server names it.
func harnesses(t *testing.T) *harness {
	t.Helper()
	tabs := []protocol.TabInfo{
		{ID: "th", Role: "harness", Name: "Harness", Kind: "claude", State: "done"},
		{ID: "m", Key: "main", Name: "Decisions revamp", Title: "Planner", ProjectID: "p", Kind: "claude", State: "working"},
	}
	return colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "Decisions revamp", Main: "m", Working: 1}}, "p")
}

// A harness is called "Project harness" or "Main harness", never by its
// tab's name (rule 19).
func TestHarnessIsCalledByWhatItIs(t *testing.T) {
	h := harnesses(t)
	for _, c := range []struct{ tab, title, block string }{
		{"m", "Decisions revamp › Project harness", "Project harness"},
		{"th", "Top level › Main harness", "Main harness"},
	} {
		h.m.focused = c.tab
		if got := h.m.frameTitle(); got != c.title {
			t.Errorf("title %q, want %q", got, c.title)
		}
		tab, _ := h.m.tabInfo(c.tab)
		if got := sessionName(nil, tab); got != c.block {
			t.Errorf("Session block and close prompt say %q, want %q", got, c.block)
		}
	}
}

// Archiving names a running harness the same way.
func TestArchivePromptNamesTheProjectHarness(t *testing.T) {
	h := harnesses(t)
	h.m.Focus(BlockProjects)
	h.press("a")
	if got := h.m.notice; !strings.Contains(got, "stops Project harness") {
		t.Errorf("notice %q", got)
	}
}

// Toasts and Notifications list every project's tabs, so a project's
// harness says whose it is, as column 2's Everything does.
func TestToastAndNoticesNameTheHarness(t *testing.T) {
	h := harnesses(t)
	for id, want := range map[string]string{"m": "Project harness · Decisions revamp", "th": "Main harness"} {
		tab, _ := h.m.tabInfo(id)
		if got := h.m.whoOf(tab); got != want {
			t.Errorf("%s is %q, want %q", id, got, want)
		}
	}
}
