package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// budgetWindow is a window on a session of project p.
func budgetWindow(t *testing.T) *harness {
	t.Helper()
	h := col1Window(t, overviewProjects, finishTabs(), "o")
	h.srv.take()
	return h
}

func TestSettingABudget(t *testing.T) {
	h := budgetWindow(t)
	h.m.do(keys.UsageBudget)
	if out := h.plain(); !strings.Contains(out, "Stop at what % of the week?") {
		t.Fatalf("it doesn't ask:\n%s", out)
	}
	typeText(h, "85%")
	h.press("enter")
	if m := h.srv.last(t, protocol.TypeProjectSet); m.Project != "p" || m.Name != "weekBudget" || m.Text != "85" {
		t.Errorf("it sent %+v", m)
	}
	if h.m.mode != modeTab || h.m.budgeting != "" {
		t.Error("it's still asking")
	}
	for _, typed := range []string{"soup", "101", "-1", ""} {
		h.srv.take()
		h.m.do(keys.UsageBudget)
		typeText(h, typed)
		h.press("enter")
		h.srv.none(t, protocol.TypeProjectSet)
	}
}

// Renaming a tab after a budget was left unset renames the tab.
func TestRenamingAfterABudget(t *testing.T) {
	h := budgetWindow(t)
	h.m.do(keys.UsageBudget)
	h.press("esc", "esc") // vim's normal mode, then out
	h.m.do(keys.RenameTab)
	if out := h.plain(); h.m.budgeting != "" || !strings.Contains(out, "Rename") {
		t.Errorf("it asks for something else:\n%s", out)
	}
}

func TestTheSessionBlockSaysWhyItStopped(t *testing.T) {
	h := budgetWindow(t)
	projects := append([]protocol.ProjectInfo(nil), overviewProjects...)
	for i := range projects {
		if projects[i].ID == "p" {
			projects[i].Budget = "The week is at 85%. Stopped by your budget."
		}
	}
	h.tabs(projects, finishTabs(), "o")
	if out := h.plain(); !strings.Contains(out, "The week is at 85%.") {
		t.Errorf("it doesn't say:\n%s", out)
	}
	golden(t, h, "usage-budget")
}
