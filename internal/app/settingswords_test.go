package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// Whatever row is on, its name, value and sentences are whole, in a big
// window and a small one, and it says what's in use.
func wantWholeRows(t *testing.T, h *harness) {
	t.Helper()
	h.press("g", "g")
	for i, r := range h.m.settingsRows() {
		if i > 0 {
			h.press("j")
		}
		row := pageRow(t, h, r.label)
		value := strings.Trim(strings.TrimPrefix(strings.TrimPrefix(row, "│ "), r.label), " │")
		if strings.Contains(row, "…") || value == "" || value == "none" || value == "‹ none ›" {
			t.Errorf("%dx%d: %q shows as %q", h.m.w, h.m.h, r.label, row)
		}
		// Without its spaces, as a line can end at a hyphen.
		text := strings.NewReplacer("│", "", "\n", "", " ", "").Replace(strings.Join(pageLines(t, h), "\n"))
		if !strings.Contains(text, strings.ReplaceAll(r.about, " ", "")) {
			t.Errorf("%dx%d: what %q does is cut:\n%s", h.m.w, h.m.h, r.label, strings.Join(pageLines(t, h), "\n"))
		}
		if strings.Contains(text, "Appliesnow") {
			t.Errorf("%q says it applies now", r.label)
		}
	}
}

func TestSettingsPageCutsNothing(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 160, Height: 45}, {Width: 80, Height: 24}} {
		h, _ := settingsPageHarness(t, `{"sleepAfterHours": 24}`)
		h.update(size)
		wantWholeRows(t, h)
	}
}

func TestProjectPageCutsNothing(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 160, Height: 45}, {Width: 80, Height: 24}} {
		for _, set := range [][]settings.Value{
			{own("agent", "codex"), ofMain("sleepAfterHours", float64(24)), ofMain("notify", false)},
			{own("notify", false), own("sleepAfterHours", float64(24)), own("model", "opus"), ofMain("agent", "codex")},
		} {
			h := projectPage(t, set...)
			h.update(size)
			wantWholeRows(t, h)
		}
	}
}

// In a window too short for the whole description, the page still fits.
func TestSettingsPageFitsAShortWindow(t *testing.T) {
	for _, height := range []int{9, 10, 12, 16} {
		h, _ := settingsPageHarness(t, `{}`)
		h.update(tea.WindowSizeMsg{Width: 80, Height: height})
		box, _, _ := h.m.settingsBox()
		_, tabH := h.m.tabArea()
		if got := strings.Count(box, "\n") + 1; box != "" && got > tabH {
			t.Errorf("80x%d: the page is %d lines in %d", height, got, tabH)
		}
	}
}

// The row for other plugins' settings doesn't count those with rows.
func TestExtraPluginSettingsAreCounted(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"plugins": {"notes": {"recordModel": "sonnet"}, "garden": {"beds": 3}}}`)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
	goToRow(t, h, "Extra plugin settings")
	if r := pageRow(t, h, "Extra plugin settings"); !strings.Contains(r, "1 plugin set") {
		t.Errorf("row %q", r)
	}
}

// A project's page speaks of that project, not of projects in general.
func TestProjectPageAgentAndModelAreItsOwn(t *testing.T) {
	h := projectPage(t)
	for _, label := range []string{"Agent for new sessions", "Model for new sessions"} {
		goToRow(t, h, label)
		wantSaid(t, label, foot(t, h), "this project's new sessions")
	}
	goToRow(t, h, "Desktop notifications")
	wantSaid(t, "notifications", foot(t, h), "this project's sessions")
}
