package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// topBarHarness is the toast harness's four tabs (two need A: one asks, one
// is flagged) in a window of w×h with the top bar on, on tab d. Three
// notifications are unseen, and a plugin has an item.
func topBarHarness(t *testing.T, w, h int) *harness {
	t.Helper()
	s := testSettings(t)
	s.TopBar = true
	s.KeyPopup.DelayMs = 0
	hh := start(t, s, w, h, waitTabs())
	hh.m.now = func() time.Time { return claudeNow }
	hh.press("ctrl+b", "4")
	hh.srv.take()
	hh.m.reads.Seen = noteAt(2, 20, 0)
	for _, n := range noteList()[:3] {
		hh.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{n}})
	}
	hh.server(protocol.Message{Type: protocol.TypeTabs, Tabs: waitTabs(), Topbar: []protocol.Decoration{
		{Plugin: "decisions", Slot: "topbar", Text: "◆ 4", Style: "accent", Command: "decisions.open"},
	}})
	hh.press("ctrl+b", "4")
	hh.srv.take()
	return hh
}

func TestTopBarOffRestoresTheLayout(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, lookTabs)
	if h.m.topRows() != 0 || h.m.h != 30 {
		t.Fatalf("top rows %d, h %d", h.m.topRows(), h.m.h)
	}
}

func TestTopBarPluginTextIsCutAndOneLine(t *testing.T) {
	h := topBarHarness(t, 120, 30)
	bad := []string{strings.Repeat("🎉", 5000), "ab\ncd\x1b[31mefghijkl", "a\x1b]0;x\x07b", strings.Repeat("x", 10<<10)}
	for _, text := range bad {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: waitTabs(), Topbar: []protocol.Decoration{
			{Plugin: "p", Slot: "topbar", Text: text, Style: "muted"}}})
		lines := strings.Split(h.plain(), "\n")
		if len(lines) != 30 {
			t.Fatalf("%q: the view is %d rows", text, len(lines))
		}
		if w := ansi.StringWidth(lines[0]); w != 120 {
			t.Fatalf("%q: the bar is %d columns", text, w)
		}
		items := h.m.topBarItems()
		if w := ansi.StringWidth(items[0].text); w > 8 {
			t.Fatalf("%q: item is %d columns", text, w)
		}
	}
}

func TestTopBarFitsNarrowWindows(t *testing.T) {
	for _, w := range []int{60, 30, 14, 6, 3} {
		h := topBarHarness(t, w, 12)
		for i, l := range strings.Split(h.plain(), "\n") {
			if got := ansi.StringWidth(l); got > w {
				t.Errorf("width %d: row %d is %d wide", w, i, got)
			}
		}
		if got := ansi.StringWidth(strings.Split(h.plain(), "\n")[0]); got != w {
			t.Errorf("width %d: the bar is %d wide", w, got)
		}
	}
}

func TestTopBarPopupsAndToastsStayUnderIt(t *testing.T) {
	h := topBarHarness(t, 120, 30)
	h.press("ctrl+alt+p")
	for i, l := range strings.Split(h.plain(), "\n") {
		// With no columns the bottom bar says how many decisions wait.
		if i > 0 && i < h.m.shellLayout().Bar.Y && strings.Contains(l, "◆ 4") {
			t.Fatalf("a bar item shows on row %d", i)
		}
	}
	if y := strings.Index(strings.Split(h.plain(), "\n")[0], "Command"); y >= 0 {
		t.Fatal("the palette drew over the bar")
	}
}
