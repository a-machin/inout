package app

import (
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// TestTabBarAcceptWithNoSelection is enter in the bar with no tab
// selected: nothing to go to, and no crash.
func TestTabBarAcceptWithNoSelection(t *testing.T) {
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b")
	h.m.barSel = -1
	h.srv.take()
	h.press("enter")
	if h.m.mode != modeTab || h.m.focused != "loose" {
		t.Fatalf("mode %v on %q; want the tab, still loose", h.m.mode, h.m.focused)
	}
}

// TestTabBarGotoInOwnProjectEndsBrowse is a goto to a tab in the window's
// own project while A browses another: focus moves, and the list goes back
// to the tab's project.
func TestTabBarGotoInOwnProjectEndsBrowse(t *testing.T) {
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b")
	h.m.browseTo("sd-616")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "h", Focused: "h"})
	if h.m.focused != "h" {
		t.Fatalf("on %q, want h", h.m.focused)
	}
	if h.m.browsing || h.m.barProject() != "" {
		t.Fatalf("browsing %v %q; want the list on the top level", h.m.browsing, h.m.barProject())
	}
	if i := h.m.barSelection(); i < 0 || h.m.tabs[i].ID != "h" {
		t.Fatalf("the bar highlights %d; want h", i)
	}
}
