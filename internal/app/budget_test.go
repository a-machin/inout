package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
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
	if out := h.plain(); !strings.Contains(out, "Stop at what % of weekly usage?") {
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
	h.update(tea.WindowSizeMsg{Width: 80, Height: 40})
	for _, typed := range []string{"soup", "101", "-1", ""} {
		h.srv.take()
		h.m.do(keys.UsageBudget)
		typeText(h, typed)
		h.press("enter")
		h.srv.none(t, protocol.TypeProjectSet)
		if typed == "" {
			continue
		}
		// It stays open: what's typed next is for it, not the session.
		if out := h.plain(); h.m.mode != modeRename || !strings.Contains(out, "0 to 100, 0 for none") {
			t.Fatalf("after %q:\n%s", typed, out)
		}
		h.press("ctrl+u")
		typeText(h, "70")
		if strings.Contains(h.plain(), "0 to 100") {
			t.Error("it still says so once more is typed")
		}
		h.press("enter")
		if m := h.srv.last(t, protocol.TypeProjectSet); m.Text != "70" || h.m.mode != modeTab {
			t.Errorf("then it sent %+v", m)
		}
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

// In a short block the budget has one row, and none while the session asks
// something, which matters more.
func TestTheBudgetLineGivesWay(t *testing.T) {
	draw := func(tab protocol.TabInfo) string {
		tab.ProjectID = "p"
		projects := []protocol.ProjectInfo{{ID: "p", Name: "Recipe app", Budget: "The week is at 85%. Stopped by your budget."}}
		var out []string
		for _, l := range blockLines(theme.Default(), sessionFacts{Tab: tab, Now: sessionNow, Projects: projects}, 34, 5) {
			out = append(out, l.text())
		}
		return strings.Join(out, "\n")
	}
	if got := draw(textBoxTab()); !strings.Contains(got, "The week is at 85%") || strings.Contains(got, "\nyour budget") {
		t.Errorf("in 5 rows:\n%s", got)
	}
	asks := withTab(textBoxTab(), func(tab *protocol.TabInfo) { tab.State, tab.NeedsYou = "needs_you", "Drop the old box?" })
	if got := draw(asks); strings.Contains(got, "The week") || !strings.Contains(got, "Drop the old box?") {
		t.Errorf("asking, in 5 rows:\n%s", got)
	}
}
