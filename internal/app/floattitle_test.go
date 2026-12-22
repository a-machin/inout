package app

import (
	"strings"
	"testing"
)

func TestFloatTitleNamesBothScopes(t *testing.T) {
	h := listWindow(t, "a1")
	h.press(`ctrl+\`)
	title := scopeTitle(h)
	inTurn(t, title, "Global", "Alpha › Project harness", "×")
	col := h.m.openScope().column(h.m)
	if top := strings.Split(h.plain(), "\n")[col.Y-1]; strings.Contains(cutCells(top, col.X, col.W), "harness") {
		t.Errorf("no blank row under the title: %q", top)
	}
	r := h.m.slotRect(h.m.openScope())
	x, y := cellOf(t, h, "Global │")
	h.clicked(x+1, y)
	wantScope(t, h, "a click on Global", GlobalFloat, "harness")
	inTurn(t, scopeTitle(h), "Global › Main harness", "Alpha", "×")
	x, _ = cellOf(t, h, "│ Alpha ─")
	h.clicked(x+2, r.Y)
	wantScope(t, h, "a click on the project", ProjectFloat, "harness")
	h.clicked(r.X+r.W-3, r.Y)
	wantNone(t, h, "a click on ×")
	wantKeyTo(t, h, "a click on ×", "a1")
}

func TestFloatTitleAtTopLevelAndNarrow(t *testing.T) {
	h := listWindow(t, "l1")
	h.press("ctrl+|")
	if got := scopeTitle(h); strings.Contains(got, "│ ") || !strings.Contains(got, "Global › Main harness") {
		t.Errorf("at the top level: %q", got)
	}
	h = listWindow(t, "a1")
	h.update(windowSize(80, 24))
	h.press(`ctrl+\`)
	if got := scopeTitle(h); !strings.Contains(got, "×") {
		t.Errorf("at 80 columns: %q", got)
	}
}
