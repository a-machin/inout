package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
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
		text := strings.Join(strings.Fields(strings.NewReplacer("│", " ", "\n", " ").Replace(strings.Join(pageLines(t, h), "\n"))), " ")
		if !strings.Contains(text, strings.Join(strings.Fields(r.about), " ")) {
			t.Errorf("%dx%d: what %q does is cut:\n%s", h.m.w, h.m.h, r.label, strings.Join(pageLines(t, h), "\n"))
		}
		if strings.Contains(text, "Applies now") {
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
		h := projectPage(t, own("agent", "codex"), ofMain("sleepAfterHours", float64(24)))
		h.update(size)
		wantWholeRows(t, h)
	}
}
