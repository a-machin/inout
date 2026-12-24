package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// twoWaiting has two sessions waiting on A, the window on neither.
func twoWaiting() []protocol.TabInfo {
	tabs := sessionTabs()
	for i := range tabs {
		switch tabs[i].ID {
		case "a":
			tabs[i].State = "needs_you"
		case "k":
			tabs[i].State, tabs[i].Since = "needs_you", ago(0)
		}
	}
	return tabs
}

func TestReviewingRemembersWhereItStarted(t *testing.T) {
	h := sessionWindow(t, "f", twoWaiting())
	if strings.Contains(h.plain(), "G back to") {
		t.Fatal("a way back before going anywhere")
	}
	h.press("ctrl+b", "g")
	h.press("ctrl+b", "g")
	if h.m.focused != "k" {
		t.Fatalf("two hops went to %q", h.m.focused)
	}
	if !strings.Contains(h.plain(), "^b G back to 2F1 Dashboard") {
		t.Fatalf("the bar doesn't offer the way back:\n%s", h.plain())
	}
	h.press("ctrl+b", "G")
	if h.m.focused != "f" || strings.Contains(h.plain(), "G back to") {
		t.Fatalf("back is at %q:\n%s", h.m.focused, h.plain())
	}
}

func TestReviewingBackByClickOrByHand(t *testing.T) {
	h := sessionWindow(t, "f", twoWaiting())
	x, y := cellOf(t, h, "● 2 need you")
	h.clicked(x+1, y)
	if h.m.focused != "a" {
		t.Fatalf("a click on the count went to %q", h.m.focused)
	}
	h.m.barChanged = h.m.barChanged.Add(-doubleClick)
	x, y = cellOf(t, h, "back to 2F1")
	h.clicked(x, y)
	if h.m.focused != "f" {
		t.Fatalf("a click on the way back went to %q", h.m.focused)
	}
	h.press("ctrl+b", "g")
	h.m.SelectTab("f")
	h.update(nil)
	if strings.Contains(h.plain(), "G back to") {
		t.Fatalf("back by hand, the way back stays:\n%s", h.plain())
	}
}

func TestDraggingASessionShowsWhereItGoes(t *testing.T) {
	h := listWindow(t, "a1")
	x, y := cellOf(t, h, "3 Beta")
	h.update(click(40, 12))
	h.update(drag(x, y))
	if !strings.Contains(h.plain(), "Move alpha two to Beta") {
		t.Fatalf("no word of where it goes:\n%s", h.plain())
	}
	h.update(drag(100, 20))
	if strings.Contains(h.plain(), "Move alpha") {
		t.Fatal("it says so off the projects")
	}
	h.update(drag(x, y))
	h.update(release(x, y))
	if strings.Contains(h.plain(), "Move alpha") {
		t.Fatal("it says so after the release")
	}
}
