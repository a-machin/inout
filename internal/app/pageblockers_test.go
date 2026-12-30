package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// sweep draws the bar at every width, with and without a notice, and wants a
// row no wider than the bar.
func sweep(t *testing.T, h *harness, what string) {
	t.Helper()
	for _, notice := range []string{"", "That key works on a session, not in a float"} {
		for w := 1; w < 200; w++ {
			h.update(windowSize(w, 30))
			h.m.notice = notice
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("%s at %d, notice %q: %v", what, w, notice, r)
					}
				}()
				if got, bar := ansi.StringWidth(h.m.stripRow()), h.m.shellLayout().Bar.W; got > bar {
					t.Fatalf("%s at %d, notice %q: row %d in a bar of %d", what, w, notice, got, bar)
				}
			}()
		}
	}
}

// A short bar is measured by the program's hint it keeps, not by help, which
// goes first.
func TestAShortBarNeverOverflows(t *testing.T) {
	long := []protocol.TabHint{{Key: "j/k", Label: "options"}, {Key: "1-2", Label: "pick"}, {Key: "t", Label: "talk"}, {Key: "esc", Label: "back to Claude"}}

	h := inStrip(t)
	tabs := slices.Clone(h.m.allTabs)
	tabs[tabIndex(tabs, "a1")].Decorations = []protocol.Decoration{{Plugin: decisionsPlugin, Slot: "tab.badge", Text: "◆ 1"}}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: h.m.project})
	h.m.panelTabs = []protocol.TabInfo{{ID: "dt", Kind: "panel", Hints: long}}
	sweep(t, h, "the strip")

	h = decisionWindow(t, "a2")
	h.m.allTabs[tabIndex(h.m.allTabs, h.m.focused)].Hints = long
	sweep(t, h, "another session blocked")
}

// A terminal in a float over a page is what A is typing in, so the show isn't
// covered. Until its tab is here there's only the page, which is.
func TestATerminalFloatOverAPageIsLookedAt(t *testing.T) {
	for _, page := range []string{"w", "y", "V"} {
		h := decisionWindow(t)
		h.press("ctrl+b")
		loadActivity(h, h.press(page))
		ask := askedHarness(t, h, "ctrl+space")
		if !h.m.covered() {
			t.Errorf("%s: not covered while the harness is coming", page)
		}
		answerHarness(h, ask, "h")
		if h.m.openTabFloat() == nil || h.m.termID() != "h" {
			t.Fatalf("%s: no harness float over the page: %T", page, h.m.shell.float)
		}
		if s := h.srv.last(t, protocol.TypeShow); h.m.covered() || s.Covered || s.Focused != "h" {
			t.Errorf("%s: covered %v, show %+v", page, h.m.covered(), s)
		} else if len(s.Shown) != 2 || !s.Shown[0].Hidden || s.Shown[1].Hidden {
			t.Errorf("%s: only the session under the page is hidden, not %+v", page, s.Shown)
		}
		if got := h.m.looking(); slices.Contains(got, h.m.Selection().Tab) {
			t.Errorf("%s: looking at %v", page, got)
		}
	}
}

// The session behind "What sessions are waiting for" isn't being looked at.
func TestWhoIsWaitingIsAPage(t *testing.T) {
	h := decisionWindow(t, "b2")
	h.m.SelectTab("b2")
	h.m.do(keys.WhoWaits)
	if got := h.m.looking(); !h.m.covered() || slices.Contains(got, "b2") {
		t.Errorf("covered %v, looking at %v", h.m.covered(), got)
	}
	if got := shellBarText(h); !strings.Contains(got, "go to it") {
		t.Errorf("bar under it %q", got)
	}
}

// The session a page hides isn't one A can see, so it counts as waiting and
// the key goes to it.
func TestAPageDoesNotHideTheWaitingCount(t *testing.T) {
	h := decisionWindow(t, "b2")
	h.m.SelectTab("b2")
	if h.m.Selection().Tab != "b2" || strings.Contains(shellBarText(h), "go to it") {
		t.Fatalf("on %q, bar %q", h.m.Selection().Tab, shellBarText(h))
	}
	h.press("ctrl+b", "w")
	if got := shellBarText(h); !strings.Contains(got, "go to it") {
		t.Fatalf("bar under the overview %q", got)
	}
	h.press("ctrl+shift+g")
	if h.m.OpenFloatNow() != nil || h.m.Selection().Tab != "b2" {
		t.Fatalf("after the key: float %T, tab %q", h.m.OpenFloatNow(), h.m.Selection().Tab)
	}
}

// Changes takes the place of a float it's opened over: stacked on one, the
// session it hides would still count as the one A is on.
func TestChangesOpenedOverAFloatReplacesIt(t *testing.T) {
	for _, under := range []string{"timeline", "peek", "global", "project"} {
		h := activityWindow(t)
		switch under {
		case "timeline":
			loadActivity(h, h.press("ctrl+b", "Y"))
		case "peek":
			h.m.openPeek([]string{"a"}, "a")
		case "global":
			h.m.OpenScope(GlobalFloat, "harness")
		case "project":
			h.press("ctrl+\\")
		}
		if h.m.shell.float == nil {
			t.Fatalf("%s: nothing opened", under)
		}
		loadActivity(h, h.press("ctrl+b", "V"))
		if !h.m.onChanges() || len(h.m.shell.under) != 0 {
			t.Fatalf("%s: float %T over %d", under, h.m.shell.float, len(h.m.shell.under))
		}
		if !h.m.covered() || h.m.here() != "" || slices.Contains(h.m.looking(), "a") || h.m.shell.session.about(h.m) != "" {
			t.Errorf("%s: covered %v, here %q, looking %v", under, h.m.covered(), h.m.here(), h.m.looking())
		}
	}
}

// Going to what needs A from a page keeps the session under it as the way
// back.
func TestTheWayBackFromAPage(t *testing.T) {
	for _, page := range []string{"w", "y", "V"} {
		h := decisionWindow(t, "a2")
		from := h.m.Selection().Tab
		h.press("ctrl+b")
		loadActivity(h, h.press(page))
		h.press("ctrl+shift+g")
		if h.m.Selection().Tab != "a2" || h.m.reviewFrom != from || from == "a2" {
			t.Errorf("%s: on %q, way back %q, want %q", page, h.m.Selection().Tab, h.m.reviewFrom, from)
		}
	}
}
