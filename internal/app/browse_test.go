package app

import (
	"fmt"
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// TestTabBarBrowseKeepsTheScreensChrome looks round another project from
// the bar: the frame, strip, pins and plugin list rows stay the focused
// tab's, as the screen does.
func TestTabBarBrowseKeepsTheScreensChrome(t *testing.T) {
	for _, c := range []struct{ project, on, browse string }{
		{"", "loose", "sd-616"},
		{"sd-616", "main", ""},
	} {
		t.Run(c.on, func(t *testing.T) {
			tabs := slices.Clone(treeTabs)
			for i := range tabs {
				if tabs[i].ID == c.on {
					tabs[i].Decorations = []protocol.Decoration{{Plugin: "p", Slot: "strip", Text: "on " + c.on}}
					tabs[i].Pins = []protocol.PinInfo{{ID: "pin1", First: "pinned", Lines: 1}}
				}
			}
			h := treeWindow(t, Options{}, c.project, c.on, tabs)
			h.m.listRows = map[string][]protocol.ListRow{"l": {{ID: "a", Project: "/home/me/inout"}, {ID: "b"}}}
			type chrome struct {
				title, strip, colour string
				pins, rows           int
			}
			look := func() chrome {
				return chrome{h.m.frameTitle(), h.m.stripText(), fmt.Sprint(h.m.frameColour()), len(h.m.pinRows()), len(h.m.visibleRows("l"))}
			}
			before := look()
			if before.title == "" || before.strip == "" || before.pins != 1 {
				t.Fatalf("before browsing: %+v", before)
			}
			h.press("ctrl+shift+b")
			h.m.browseTo(c.browse)
			if after := look(); after != before {
				t.Fatalf("browsing %q: %+v; want %+v", c.browse, after, before)
			}
		})
	}
}

// TestTabBarServerMovesProjectWhileBrowsing has the server move the
// window's project while A browses, the focused tab not in it: the bar
// stays open with a selection enter can take.
func TestTabBarServerMovesProjectWhileBrowsing(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b")
	h.m.browseTo("sd-700")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: treeProjects, Project: "sd-616"})
	if h.m.browsing || h.m.mode != modeTabBar {
		t.Fatalf("browsing %v in mode %v; want the bar, not browsing", h.m.browsing, h.m.mode)
	}
	if h.m.barSel < 0 || h.m.barSel >= len(h.m.tabs) {
		t.Fatalf("selection %d of %d tabs", h.m.barSel, len(h.m.tabs))
	}
	h.press("enter")
	if h.m.mode != modeTab {
		t.Fatalf("enter left mode %v", h.m.mode)
	}
}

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

// TestTabBarNewTabInBrowsedProject opens a tab in the project A is
// browsing: the list stays on it, with a selection on one of its rows.
func TestTabBarNewTabInBrowsedProject(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b")
	h.m.browseTo("sd-616")
	h.press("j", "j", "j")
	was := h.m.tabs[h.m.barSelection()].ID
	tabs := slices.Insert(slices.Clone(treeTabs), 6, protocol.TabInfo{ID: "new", Name: "new", Kind: "shell", Cwd: "/home/me", ProjectID: "sd-616", Order: 6})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: treeProjects, Project: ""})
	if !h.m.browsing || h.m.barProject() != "sd-616" || h.m.focused != "loose" {
		t.Fatalf("browsing %v %q on %q; want still SD-616, on loose", h.m.browsing, h.m.barProject(), h.m.focused)
	}
	if !slices.ContainsFunc(h.m.tabs, func(t protocol.TabInfo) bool { return t.ID == "new" }) {
		t.Fatal("the bar doesn't show the new tab")
	}
	if i := h.m.barSelection(); i < 0 || i >= len(h.m.tabs) || h.m.tabs[i].ID != was {
		t.Fatalf("the bar highlights %d; want %s, where it was", i, was)
	}
}

// TestTabBarClickTabEndsBrowse clicks a browsed project's tab: the window
// goes there and the bar stops browsing.
func TestTabBarClickTabEndsBrowse(t *testing.T) {
	offScreen(t, "the tab bar")
	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.press("ctrl+shift+b")
	h.m.browseTo("sd-616")
	x, y := at(t, h, "1C1")
	h.srv.take()
	h.clicked(x, y)
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "1c1" {
		t.Fatalf("sent %+v, want a show of 1c1", s)
	}
	if h.m.browsing || h.m.mode != modeTab {
		t.Fatalf("browsing %v, mode %v; want the tab, not browsing", h.m.browsing, h.m.mode)
	}
}

// TestTabBarTopBarClickEndsBrowse clicks the top bar while browsing. The
// bell opens the notifications, leaving the bar, so browsing ends; needs
// you goes to a tab in another project, and browsing ends once the server
// moves the window there.
func TestTabBarTopBarClickEndsBrowse(t *testing.T) {
	offScreen(t, "the top bar")
	s := testSettings(t)
	s.TopBar = true
	start := func(t *testing.T) *harness {
		h := treeWindow(t, Options{Settings: s}, "", "loose", treeTabs)
		h.m.reads.Seen = noteAt(2, 20, 0)
		for _, n := range noteList()[:3] {
			h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{n}})
		}
		h.press("ctrl+shift+b")
		h.m.browseTo("sd-700")
		return h
	}
	t.Run("bell", func(t *testing.T) {
		h := start(t)
		bell := "N 3"
		if s.TabIcons == "emoji" {
			bell = "🔔 3"
		}
		x, y := at(t, h, bell)
		if y != 0 {
			t.Fatalf("the bell on row %d", y)
		}
		h.clicked(x, 0)
		if h.m.browsing || !h.m.notesShowing() {
			t.Fatalf("browsing %v, list showing %v; want the notifications, not browsing", h.m.browsing, h.m.notesShowing())
		}
	})
	t.Run("needs you", func(t *testing.T) {
		h := start(t)
		x, y := at(t, h, "● 1")
		if y != 0 {
			t.Fatalf("needs-you on row %d", y)
		}
		h.clicked(x+1, 0)
		if h.m.focused != "1c1" {
			t.Fatalf("on %q, want 1c1", h.m.focused)
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: treeProjects, Project: "sd-616"})
		if h.m.browsing || h.m.barProject() != "sd-616" {
			t.Fatalf("browsing %v %q; want the list on SD-616", h.m.browsing, h.m.barProject())
		}
	})
}
