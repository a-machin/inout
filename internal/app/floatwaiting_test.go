package app

import (
	"strings"
	"testing"
)

// floatAsks is harnessTabs with a Claude in a global float shell asking too.
func floatAsks(t *testing.T) *harness {
	t.Helper()
	tabs, projects := harnessTabs()
	sh := globalShell("fsh", 9)
	sh.State, sh.Since = "needs_you", sec(colNow)
	h := colWindow(t, append(tabs, sh), projects, "p1")
	h.m.SelectEverything()
	return h
}

// The bottom bar counts a Claude asking in a float shell, as column 1 lists it.
func TestBarCountsAFloatShellWaiting(t *testing.T) {
	h := floatAsks(t)
	if n, want := h.m.waiting(), len(h.m.waitingOrder()); n != want || want != 3 {
		t.Errorf("waiting is %d, waitingOrder has %d, want 3", n, want)
	}
	if row := shellBarText(h); !strings.Contains(row, "● 3 waiting") {
		t.Errorf("the bar says %q", row)
	}
}
