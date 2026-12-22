package app

import (
	"strings"
	"testing"
)

func TestPaletteSaysWhatItSearches(t *testing.T) {
	h := topWindow(t, 160, 44)
	h.press("ctrl+b", ":")
	if !strings.Contains(h.plain(), "⌕ "+paletteAsks) {
		t.Fatalf("no prompt:\n%s", h.plain())
	}
	h.press("x")
	if strings.Contains(h.plain(), paletteAsks) {
		t.Error("the prompt stays under what's typed")
	}
}

func TestPaletteSectionsArePartedWithRoom(t *testing.T) {
	h := topWindow(t, 160, 60)
	h.press("ctrl+b", ":")
	h.press("p", "l", "u", "g")
	res := h.m.paletteResults()
	plain, lines := paletteLines(res), h.m.paletteList(res)
	if len(plain) > h.m.paletteRows()-4 || len(lines) == len(plain) {
		t.Fatalf("%d lines, %d before, in %d rows", len(lines), len(plain), h.m.paletteRows())
	}
	// Going down the list lands on every result and nothing between.
	for i := range res {
		if h.m.palette.sel != i {
			t.Fatalf("on %d, want %d", h.m.palette.sel, i)
		}
		h.press("down")
	}
}
