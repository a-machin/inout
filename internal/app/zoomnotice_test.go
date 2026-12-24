package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
)

// Hiding the columns says how to get them back, with the key as it's set,
// the first time in a window. Showing them takes the words away.
func TestHidingTheColumnsSaysHowToGetThemBack(t *testing.T) {
	h := listWindow(t, "b2")
	h.press("ctrl+b", "z")
	if want := "The columns are hidden. ^b z shows them"; h.m.notice != want || !strings.Contains(shellBarText(h), want) {
		t.Fatalf("it says %q, the bar %q", h.m.notice, shellBarText(h))
	}
	h.m.do(keys.Zoom)
	if h.m.notice != "" {
		t.Errorf("with them back it still says %q", h.m.notice)
	}
	h.press("ctrl+b", "z")
	if h.m.notice != "" {
		t.Errorf("the second time it says %q", h.m.notice)
	}
}

// In a window too narrow for the columns there's nothing to hide.
func TestHidingNoColumnsSaysNothing(t *testing.T) {
	h := listWindow(t, "b2")
	h.resize(70, 30)
	h.m.do(keys.Zoom)
	if h.m.notice != "" {
		t.Errorf("it says %q", h.m.notice)
	}
}
