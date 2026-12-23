package app

import (
	"slices"
	"strings"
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

// splitList is palWindow on ab1c with the list for a split open.
func splitList(t *testing.T) *harness {
	t.Helper()
	h := palWindow(t, "sd", "ab1c")
	h.m.openSplitPicker()
	if !h.m.paletteUp() {
		t.Fatalf("no list: %q", h.m.notice)
	}
	return h
}

// listed is the tabs with a row of kind in the list, in order.
func (h *harness) listed(kind palKind) []string {
	var out []string
	for _, it := range h.m.paletteResults() {
		if it.kind == kind {
			out = append(out, it.tabID)
		}
	}
	return out
}

func (h *harness) picked() palItem {
	h.t.Helper()
	res := h.m.paletteResults()
	if len(res) == 0 {
		h.t.Fatalf("no rows:\n%s", h.plain())
	}
	return res[h.m.palette.sel]
}

func TestSplitListHasEveryOtherOpenTab(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	tabs := append(slices.Clone(palTabs),
		protocol.TabInfo{ID: "sdb", Name: "Board", Kind: "board", ProjectID: "sd"},
		protocol.TabInfo{ID: "sdn", Name: "Notes", Kind: "notes", ProjectID: "sd"},
		protocol.TabInfo{ID: "kept", Name: "Kept open", Kind: "claude", ProjectID: "old"})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: palProjects, Project: "sd"})
	h.m.openSplitPicker()
	var want []string
	for _, tab := range tabs {
		if tab.ID != "ab1c" {
			want = append(want, tab.ID)
		}
	}
	got := h.listed(palSession)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("listed %v, want %v", got, want)
	}
	if len(h.m.paletteResults()) != len(want) {
		t.Fatalf("something but tabs is listed:\n%s", h.plain())
	}
	rows := rowsOf(h)
	if !strings.Contains(rows[1], "Pick a tab to put beside 1C Session policy prompt") || indexOfRow(rows, "MAIN AGENTS AND PAGES") < 0 {
		t.Fatalf("the list:\n%s", h.plain())
	}
	// This project's own come first, its main agent before its pages.
	at := slices.IndexFunc(h.m.paletteResults(), func(it palItem) bool { return it.page })
	if first := h.m.paletteResults()[at]; first.tabID != "sdm" {
		t.Errorf("the first page is %s", first.tabID)
	}
}

func TestSplitListFromABuilderHasItsMainAgent(t *testing.T) {
	for on, c := range map[string][2]string{"ab1c": {"main", "sdm"}, "sdm": {"1C", "ab1c"}} {
		h := palWindow(t, "sd", on)
		h.m.openSplitPicker()
		typeText(h, c[0])
		if got := h.picked().tabID; got != c[1] {
			t.Errorf("on %s, %q picks %s, want %s:\n%s", on, c[0], got, c[1], h.plain())
		}
	}
}

func TestSplitListTakesOut(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.m.AddPane("ab1b", "ab1c", layout.SideRight)
	h.m.openSplitPicker()
	if got := h.listed(palTakeOut); !slices.Equal(got, []string{"ab1c", "ab1b"}) {
		t.Fatalf("to take out: %v", got)
	}
	if rows := rowsOf(h); !strings.Contains(rows[3], "IN THIS SPLIT") || !strings.Contains(rows[5], "Take out Expired sign-in prompt 1B") {
		t.Fatalf("the list:\n%s", h.plain())
	}
	if h.picked().kind == palTakeOut {
		t.Error("enter straight away would take one out")
	}
	typeText(h, "expired")
	if res := h.m.paletteResults(); len(res) != 1 || res[0].kind != palTakeOut || res[0].tabID != "ab1b" {
		t.Fatalf("a pane's own name:\n%s", h.plain())
	}
	h.srv.take()
	h.press("enter")
	h.wantAlone("taken out", "ab1c")
	if len(h.m.splits) != 0 || !h.m.isTab("ab1b") || h.m.mode != modeTab || h.m.paletteUp() {
		t.Fatalf("splits %v, mode %d", h.m.splits, h.m.mode)
	}
	h.srv.none(t, protocol.TypeClose)
}

func TestSplitListSaysATabIsInAnotherSplit(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.m.AddPane("dr5k", "dr5f", layout.SideRight)
	h.m.openSplitPicker()
	const says = "In another split: it leaves that one and comes here"
	if strings.Contains(h.plain(), says) {
		t.Fatalf("said of a tab in none:\n%s", h.plain())
	}
	typeText(h, "5K")
	if !strings.Contains(h.plain(), says) {
		t.Fatalf("on dr5k:\n%s", h.plain())
	}
}

func TestSplitListHistoryIsOpenTabsOnly(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.srv.finds = true
	h.m.openSplitPicker()
	typeText(h, "expired")
	if ask := h.finds(certs, protocol.FoundSession{Tab: "ab1c", Name: "x"}, protocol.FoundSession{Tab: "ab1b", Name: "x"},
		protocol.FoundSession{Tab: "dr5k", Name: "x", Line: "it had expired"}, protocol.FoundSession{Tab: "gone", Name: "x"}); ask.Kind != "open" {
		t.Errorf("asked %+v", ask)
	}
	if got := h.listed(palFound); !slices.Equal(got, []string{"dr5k"}) {
		t.Fatalf("found %v", got)
	}
}

func TestSplitListHasNoFilters(t *testing.T) {
	h := splitList(t)
	was := len(h.m.paletteResults())
	for _, k := range []string{"alt+t", "alt+s"} {
		h.press(k)
		if h.m.palette.history.only != openOnly || len(h.m.paletteResults()) != was {
			t.Errorf("%s changed the list", k)
		}
	}
}

func TestSplitListEscChangesNothing(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.m.set.Vim = false
	h.m.openSplitPicker()
	h.srv.take()
	h.press("esc")
	if h.m.paletteUp() || h.m.mode != modeTab || len(h.m.splits) != 0 || h.m.focused != "ab1c" {
		t.Fatalf("mode %d, splits %v", h.m.mode, h.m.splits)
	}
	h.wantAlone("after esc", "ab1c")
}

func TestSplitRefusedBeforeTheList(t *testing.T) {
	refused := func(name string, h *harness, want string) {
		t.Helper()
		if h.m.openSplitPicker(); h.m.shell.float != nil || h.m.notice != want {
			t.Errorf("%s: float %v, notice %q, want %q", name, h.m.shell.float, h.m.notice, want)
		}
	}
	refused("no room", start(t, testSettings(t), 80, 14, threeTabs), noPaneRoom)
	refused("one tab", start(t, testSettings(t), 200, 50, threeTabs[:1]), "No other tab is open")
	refused("none", start(t, testSettings(t), 200, 50, nil), "Open a session first")

	// In a split there's still one to take out.
	h := splitWindow(t)
	h.update(tea.WindowSizeMsg{Width: 200, Height: 15})
	h.m.AddPane("c", "a", layout.SideRight)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(threeTabs[:3:3], protocol.TabInfo{ID: "d", Name: "tests", Kind: "shell", Order: 3})})
	h.m.openSplitPicker()
	if got := h.m.paletteResults(); len(got) != 3 || got[0].kind != palTakeOut || !strings.Contains(h.plain(), "Take a tab out of this split") {
		t.Fatalf("a full split:\n%s", h.plain())
	}
}

func TestSplitListAfterTheWindowMoved(t *testing.T) {
	h := splitList(t)
	typeText(h, "expired")
	msg := screenOf("dr5k", 47, nil)
	msg.Focused = "dr5k"
	h.server(msg)
	h.press("enter")
	if h.m.notice != "The session changed, so nothing was added" || h.m.mode != modeTab || h.m.splitting != nil {
		t.Fatalf("notice %q, mode %d", h.m.notice, h.m.mode)
	}
}

func TestOrdinaryPaletteHasNoneOfThis(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.m.AddPane("ab1b", "ab1c", layout.SideRight)
	h.m.openPalette(false)
	for _, it := range h.m.paletteResults() {
		if it.kind == palTakeOut || it.page {
			t.Errorf("row %q", it.label)
		}
	}
	h.press("alt+t")
	if h.m.palette.history.only != openOnly {
		t.Error("no filter")
	}
}
