package app

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

func TestAddPaneOnEachSide(t *testing.T) {
	for side, want := range map[layout.Side][]string{
		layout.SideLeft: {"b", "a"}, layout.SideUp: {"b", "a"}, layout.SideRight: {"a", "b"}, layout.SideDown: {"a", "b"},
	} {
		h := start(t, testSettings(t), 200, 50, threeTabs)
		if !h.m.AddPane("b", "a", side) {
			t.Fatalf("side %d: %s", side, h.m.notice)
		}
		if got := h.m.splits[0]; !slices.Equal(got.Tabs(), want) || got.Stacked != (side == layout.SideUp || side == layout.SideDown) {
			t.Errorf("side %d: %+v", side, got)
		}
		if h.m.focused != "a" {
			t.Errorf("side %d: the keys went to %s", side, h.m.focused)
		}
	}
}

func TestAddPaneSaysWhyNot(t *testing.T) {
	h := start(t, testSettings(t), 100, 14, threeTabs)
	if h.m.AddPane("b", "a", layout.SideDown) || h.m.notice != noPaneRoom || len(h.m.splits) != 0 {
		t.Fatalf("notice %q, splits %v", h.m.notice, h.m.splits)
	}
}

func TestTakingOutThePaneWithTheKeysGivesThemToTheNext(t *testing.T) {
	h := splitWindow(t)
	h.m.AddPane("c", "b", layout.SideDown)
	h.srv.take()
	h.m.mode = modeRename // whoever calls it ends their own mode
	h.m.TakeOutPane("a")
	if h.m.mode != modeRename {
		t.Errorf("mode %d", h.m.mode)
	}
	h.m.mode = modeTab
	if h.m.focused != "b" || len(h.m.panes()) != 2 || h.m.splitWith("a") >= 0 || !h.m.isTab("a") {
		t.Fatalf("focused %s, panes %v", h.m.focused, h.m.panes())
	}
	if h.m.notice != "zsh is out of the split, and still open" {
		t.Errorf("notice %q", h.m.notice)
	}
	h.m.TakeOutPane("c")
	h.wantAlone("the last but one out", "b")
	if len(h.m.splits) != 0 {
		t.Errorf("splits %v", h.m.splits)
	}
	h.srv.none(t, protocol.TypeClose)
}

func TestTakingOutAnotherPaneKeepsTheKeys(t *testing.T) {
	h := splitWindow(t)
	h.m.TakeOutPane("b")
	h.wantAlone("b out", "a")
	h.m.notice = ""
	h.m.TakeOutPane("c")
	if h.m.notice != "" {
		t.Errorf("a tab in no split says %q", h.m.notice)
	}
}

// With no room to show the split, the keys still go to one that was in it.
func TestTakingOutInAWindowTooNarrow(t *testing.T) {
	h := splitWindow(t)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.wantAlone("too narrow", "a")
	h.m.TakeOutPane("a")
	h.wantAlone("a out", "b")
}

func TestSidesFor(t *testing.T) {
	for _, c := range []struct {
		w, h int
		want []layout.Side
	}{
		{200, 50, []layout.Side{layout.SideRight, layout.SideDown, layout.SideLeft, layout.SideUp}},
		{200, 15, []layout.Side{layout.SideRight, layout.SideLeft}},
		{80, 40, []layout.Side{layout.SideDown, layout.SideUp}},
		{80, 14, nil},
	} {
		h := start(t, testSettings(t), c.w, c.h, threeTabs)
		h.srv.take()
		for _, tab := range []string{"", "b"} {
			if got := h.m.sidesFor(tab, "a"); !slices.Equal(got, c.want) {
				t.Errorf("%dx%d (%+v) for %q: %v, want %v", c.w, c.h, h.m.splitArea(), tab, got, c.want)
			}
		}
		if len(h.m.splits) != 0 || len(h.srv.take()) != 0 {
			t.Errorf("%dx%d: asking changed something", c.w, c.h)
		}
	}
}

func TestPaneNames(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	for id, want := range map[string]string{
		"h": "Main harness", "loose": "scratch shell · Top level", "sdf": "Forum · AB-616",
		"sdm": "Project harness · Session policy", "ab1b": "Expired sign-in prompt 1B · AB-616",
	} {
		tab, _ := h.m.tabInfo(id)
		if got := h.m.paneName(tab); got != want {
			t.Errorf("%s is %q, want %q", id, got, want)
		}
	}
}
