package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// visit goes to sessions 1-9 by number, in order.
func visit(h *harness, numbers ...string) {
	h.t.Helper()
	for _, n := range numbers {
		h.press("ctrl+b", n)
	}
}

func recentRows(h *harness) []string {
	var ids []string
	for _, it := range h.m.paletteResults() {
		if it.group() == paletteRecent {
			ids = append(ids, it.tabID)
		}
	}
	return ids
}

func TestPaletteListsRecentSessionsFirst(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	visit(h, "2", "3")
	h.press("ctrl+b", ":")
	if got := recentRows(h); !slices.Equal(got, []string{"b", "a"}) {
		t.Fatalf("recent rows %v, want b, a (newest first, without the one open)", got)
	}
	res := h.m.paletteResults()
	sessions := slices.DeleteFunc(slices.Clone(res), func(it palItem) bool { return it.group() != paletteSessions })
	if res[0].tabID != "b" || len(sessions) != 1 || sessions[0].tabID != "c" {
		t.Fatalf("want Recent, and Sessions without those, got %+v", res[:3])
	}
	h.press("enter")
	if h.m.focused != "b" || h.m.shell.focus != BlockTerminal {
		t.Fatalf("enter went to %q, focus %v", h.m.focused, h.m.shell.focus)
	}
}

func TestPaletteRecentRowClicks(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	visit(h, "2")
	h.press("ctrl+b", ":")
	x, y, _, _ := h.m.paletteRect()
	h.clicked(x+3, y+headedBoxTop+1) // the first row under RECENT
	if h.m.focused != "a" {
		t.Fatalf("clicking the recent row went to %q", h.m.focused)
	}
}

func TestPreviousSessionToggles(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	visit(h, "3")
	h.press("ctrl+b", "tab")
	if h.m.focused != "a" {
		t.Fatalf("previous session went to %q, want a", h.m.focused)
	}
	h.press("ctrl+b", "tab")
	if h.m.focused != "c" {
		t.Fatalf("twice goes back, got %q", h.m.focused)
	}
}

func TestBrowsingColumnTwoIsNotAVisit(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	visit(h, "2")
	h.press("ctrl+shift+b", "j", "k", "j")
	if got := h.m.recent; !slices.Equal(got, []string{"b", "a"}) {
		t.Fatalf("recent %v after moving through column 2", got)
	}
}

func TestPreviousSessionSkipsClosedTabs(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	visit(h, "2", "3")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{threeTabs[0], threeTabs[2]}})
	h.press("ctrl+b", "tab")
	if h.m.focused != "a" {
		t.Fatalf("went to %q, want a as b has closed", h.m.focused)
	}
}

func TestRecentSessionsAreRemembered(t *testing.T) {
	o := Options{Settings: testSettings(t), AppState: filepath.Join(t.TempDir(), "app.json")}
	h := startWith(t, o, 120, 30, threeTabs)
	visit(h, "3")
	again := startWith(t, o, 120, 30, threeTabs)
	if got := again.m.recent; len(got) < 2 || got[0] != "a" || got[1] != "c" {
		t.Fatalf("a new window remembers %v", got)
	}
}

func TestPaletteFindsSessionsByState(t *testing.T) {
	tabs := slices.Clone(threeTabs)
	tabs[1].State = "needs_you"
	tabs[2].State = "working"
	h := start(t, testSettings(t), 120, 30, tabs)
	h.press("ctrl+b", ":")
	typeInto(h, "waiting")
	if got := sessionRows(h); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("waiting found %v", got)
	}
	h.press("ctrl+alt+p", "ctrl+b", ":")
	typeInto(h, "logs working")
	if got := sessionRows(h); !slices.Equal(got, []string{"c"}) {
		t.Fatalf("name and state words found %v", got)
	}
}

func TestPalettePreviewsTheHighlightedSession(t *testing.T) {
	tabs := slices.Clone(threeTabs)
	tabs[1].State, tabs[1].NeedsYou = "needs_you", "Include the new plugin?"
	h := start(t, testSettings(t), 120, 30, tabs)
	h.press("ctrl+b", ":")
	typeInto(h, "claude")
	if !containsLine(h, "● needs you", "Include the new plugin?") {
		t.Fatalf("no preview line:\n%s", h.plain())
	}
}

// containsLine reports whether some line of the window has every part.
func containsLine(h *harness, parts ...string) bool {
	return slices.ContainsFunc(strings.Split(h.plain(), "\n"), func(l string) bool {
		return !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(l, p) })
	})
}

func typeInto(h *harness, s string) {
	h.t.Helper()
	for _, r := range s {
		if r == ' ' {
			h.update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
			continue
		}
		h.press(string(r))
	}
}

func sessionRows(h *harness) []string {
	var ids []string
	for _, it := range h.m.paletteResults() {
		if it.kind == palSession {
			ids = append(ids, it.tabID)
		}
	}
	return ids
}
