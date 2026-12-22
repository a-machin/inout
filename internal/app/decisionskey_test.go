package app

import (
	"strings"
	"testing"
)

func TestSessionDecisionsKey(t *testing.T) {
	h := dockWindow(t)
	h.press("ctrl+b", "i")
	if !h.m.dockKeys() {
		t.Fatalf("the keys aren't in the strip:\n%s", h.plain())
	}
	h.press("ctrl+shift+k")
	h.m.Focus(BlockList)
	h.press("ctrl+b", "i")
	if !h.m.dockKeys() {
		t.Fatal("from a column it doesn't get there")
	}
	bare := listWindow(t, "a1")
	bare.press("ctrl+b", "i")
	if !strings.Contains(bare.plain(), "No decisions for this session") {
		t.Fatalf("no strip, no word:\n%s", bare.plain())
	}
}
