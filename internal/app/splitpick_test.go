package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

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
	if h.m.notice != "zsh is out of the split, and still open in the sessions list" {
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
	if got := h.listed(palTakeOut); !slices.Equal(got, []string{"ab1b", "ab1c"}) { // the one the user is in last
		t.Fatalf("to take out: %v", got)
	}
	if rows := rowsOf(h); !strings.Contains(rows[3], "IN THIS SPLIT") || !strings.Contains(rows[4], "Take out Expired sign-in prompt 1B") {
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
	notes := []protocol.TabInfo{{ID: "n", Name: "notes", Kind: "notes"}}
	refused("one tab", start(t, testSettings(t), 200, 50, notes), "No other tab is open")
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

// atTheSide is palWindow on ab1c with ab1b picked, asking for its side.
func atTheSide(t *testing.T) *harness {
	t.Helper()
	h := splitList(t)
	h.srv.take()
	typeText(h, "expired")
	h.press("enter")
	if h.m.mode != modeSplitSide || h.m.paletteUp() {
		t.Fatalf("mode %d, notice %q", h.m.mode, h.m.notice)
	}
	return h
}

func (h *harness) wantNothingAdded(when string) {
	h.t.Helper()
	if len(h.m.splits) != 0 || h.m.mode != modeTab {
		h.t.Errorf("%s: splits %+v, mode %d", when, h.m.splits, h.m.mode)
	}
	h.srv.none(h.t, protocol.TypeKey)
}

func TestPickATabThenASide(t *testing.T) {
	for keys, side := range map[string]layout.Side{"h left": layout.SideLeft, "j down": layout.SideDown, "k up": layout.SideUp, "l right": layout.SideRight} {
		for _, k := range strings.Fields(keys) {
			h := atTheSide(t)
			h.press(k)
			want := layout.OnePane("ab1c").Beside("ab1c", "ab1b", side)
			if len(h.m.splits) != 1 || !slices.Equal(h.m.splits[0].Tabs(), want.Tabs()) || h.m.splits[0].Stacked != want.Stacked {
				t.Errorf("%s: %+v", k, h.m.splits)
			}
			if h.m.focused != "ab1c" || h.m.shell.focus != BlockTerminal || h.m.mode != modeTab {
				t.Errorf("%s: on %s, mode %d", k, h.m.focused, h.m.mode)
			}
			h.srv.none(t, protocol.TypeKey)
			h.press("x")
			h.wantSent(k+", then typing", protocol.TypeKey+":ab1c")
		}
	}
}

func TestEnterTakesTheFirstSideWithRoom(t *testing.T) {
	h := atTheSide(t)
	h.press("enter")
	if got := h.m.splits; len(got) != 1 || got[0].Stacked || got[0].Tabs()[1] != "ab1b" {
		t.Fatalf("with room on the right: %+v", got)
	}
	h = atTheSide(t)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 40})
	h.press("enter")
	if got := h.m.splits; len(got) != 1 || !got[0].Stacked || got[0].Tabs()[1] != "ab1b" {
		t.Fatalf("with room below only: %+v", got)
	}
	h = atTheSide(t)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 14})
	h.press("enter")
	if h.wantNothingAdded("with no room left"); h.m.notice != noPaneRoom {
		t.Errorf("notice %q", h.m.notice)
	}
}

func TestAThirdPane(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.m.AddPane("ab1b", "ab1c", layout.SideRight)
	h.m.openSplitPicker()
	typeText(h, "main")
	h.press("enter", "j")
	if got := h.m.panes(); len(got) != 3 || got[1].Tab != "sdm" || got[1].Y <= got[0].Y || h.m.focused != "ab1c" {
		t.Fatalf("on %s: %v, notice %q", h.m.focused, got, h.m.notice)
	}
}

func TestATabMovesFromAnotherSplit(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.m.AddPane("dr5k", "dr5f", layout.SideRight)
	h.m.openSplitPicker()
	typeText(h, "5K")
	h.press("enter", "l")
	if len(h.m.splits) != 1 || !slices.Equal(h.m.splits[0].Tabs(), []string{"ab1c", "dr5k"}) {
		t.Fatalf("splits %+v", h.m.splits)
	}
}

func TestSideQuestionInTheBar(t *testing.T) {
	h := atTheSide(t)
	bar := h.bar()
	for _, want := range []string{"Put Expired sign-in prompt 1B", "h left", "j below", "k above", "l right", "⏎ right", "esc cancel"} {
		if !strings.Contains(bar, want) {
			t.Errorf("no %q in %q", want, bar)
		}
	}
	h.m.set.KeyHints = false
	if !strings.Contains(h.bar(), "h left") {
		t.Errorf("with keyHints off: %q", h.bar())
	}
	h.m.set.KeyHints = true
	h.update(tea.WindowSizeMsg{Width: 80, Height: 40})
	if bar = h.bar(); strings.Contains(bar, "left") || strings.Contains(bar, "right") || !strings.Contains(bar, "⏎ below") {
		t.Errorf("with room above and below only: %q", bar)
	}
	if h.m.View().Cursor != nil {
		t.Error("a cursor in the program, which gets no keys")
	}
}

func TestASideWithoutRoom(t *testing.T) {
	h := atTheSide(t)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 40})
	h.press("l")
	if h.m.notice != noPaneRoom || h.m.mode != modeSplitSide || len(h.m.splits) != 0 {
		t.Fatalf("notice %q, mode %d, splits %v", h.m.notice, h.m.mode, h.m.splits)
	}
	h.press("j")
	if len(h.m.splits) != 1 {
		t.Fatal("no second go")
	}
}

func TestEscAtTheSideChangesNothing(t *testing.T) {
	h := atTheSide(t)
	h.press("esc")
	h.wantNothingAdded("esc")
	h.wantAlone("esc", "ab1c")
}

func TestOtherKeysAtTheSideReachNothing(t *testing.T) {
	h := atTheSide(t)
	h.press("x", "1", "ctrl+b", "ctrl+c")
	h.srv.none(t, protocol.TypeKey)
	if h.m.mode != modeSplitSide || h.m.focused != "ab1c" {
		t.Fatalf("mode %d", h.m.mode)
	}
}

func TestThePickedTabClosesAtTheSide(t *testing.T) {
	h := atTheSide(t)
	left := slices.DeleteFunc(slices.Clone(palTabs), func(t protocol.TabInfo) bool { return t.ID == "ab1b" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: left, Projects: palProjects, Project: "sd"})
	h.press("h")
	if h.wantNothingAdded("closed"); h.m.notice != "That tab has closed" {
		t.Errorf("notice %q", h.m.notice)
	}
}

func TestTheWindowMovesAtTheSide(t *testing.T) {
	h := atTheSide(t)
	msg := screenOf("dr5k", 47, nil)
	msg.Focused = "dr5k"
	h.server(msg)
	now := palNow.Add(2 * typingPause)
	h.m.now = func() time.Time { return now }
	h.press("h")
	if h.wantNothingAdded("moved"); h.m.notice != splitMovedAway {
		t.Errorf("notice %q", h.m.notice)
	}
}

func TestSideQuestionKeepsEverySide(t *testing.T) {
	h := atTheSide(t)
	h.update(tea.WindowSizeMsg{Width: 90, Height: 40})
	for _, want := range []string{"Put Expired", "h left", "j below", "k above", "l right", "⏎ right", "esc cancel"} {
		if bar := h.bar(); !strings.Contains(bar, want) {
			t.Errorf("no %q in %q (%v)", want, bar, h.m.sidesFor("ab1b", "ab1c"))
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: palTabs[:5], Projects: palProjects, Project: "sd"})
	if bar := h.bar(); !strings.Contains(bar, "That tab has closed") || strings.Contains(bar, "left") {
		t.Errorf("with the tab closed: %q", bar)
	}
}

func TestPrefixSFromStartToEnd(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.press("ctrl+b", "s")
	typeText(h, "expired")
	h.press("enter", "l")
	if got := h.m.panes(); len(got) != 2 || h.m.focused != "ab1c" {
		t.Fatalf("on %s: %v, notice %q", h.m.focused, got, h.m.notice)
	}
	h.press("ctrl+b", "s")
	typeText(h, "expired")
	h.press("enter")
	h.wantAlone("taken out", "ab1c")
	h.srv.none(t, protocol.TypeKey)
}

func TestPrefixSFromAColumn(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.m.Focus(BlockList)
	h.press("ctrl+b", "s")
	typeText(h, "expired")
	h.press("enter", "l")
	if len(h.m.splits) != 1 || h.m.shell.focus != BlockList || h.m.focused != "ab1c" {
		t.Fatalf("splits %v, focus %v", h.m.splits, h.m.shell.focus)
	}
	// Taking out the open one leaves the keys in the column too.
	h.m.TakeOutPane("ab1c")
	if h.m.shell.focus != BlockList || h.m.focused != "ab1b" {
		t.Fatalf("focus %v on %s", h.m.shell.focus, h.m.focused)
	}
}

func TestPrefixSInAFloat(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.press("ctrl+\\")
	if h.m.openScope() == nil {
		t.Fatal("no project float")
	}
	h.press("ctrl+b", "s")
	if h.m.paletteUp() || h.m.mode != modeTab || h.m.notice != "That key works on a session, not in a float" {
		t.Fatalf("notice %q", h.m.notice)
	}
}

func TestPrefixSInANarrowWindow(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.m.AddPane("ab1b", "ab1c", layout.SideRight)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.press("ctrl+b", "s")
	typeText(h, "expired")
	h.press("enter")
	if len(h.m.splits) != 0 || h.m.focused != "ab1c" {
		t.Fatalf("splits %v on %s, notice %q", h.m.splits, h.m.focused, h.m.notice)
	}
}

// A tab that's open but can't go in isn't "No matches".
func TestSplitListWithoutRoomSaysSo(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.m.AddPane("ab1b", "ab1c", layout.SideRight)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.m.openSplitPicker()
	typeText(h, "5K")
	if p := h.plain(); !strings.Contains(p, noPaneRoom) || strings.Contains(p, "No matches") {
		t.Fatalf("the list:\n%s", p)
	}
	h.press("enter")
	if h.m.notice != noPaneRoom || len(h.m.splits) != 1 {
		t.Errorf("notice %q, splits %v", h.m.notice, h.m.splits)
	}
}

// A harness visited lately has no session row, so RECENT finds it for itself.
func TestSplitListRecentLeavesOutThePanes(t *testing.T) {
	h := palWindow(t, "sd", "sdm")
	h.m.goToTab("ab1c")
	h.m.AddPane("sdm", "ab1c", layout.SideLeft)
	h.m.openSplitPicker()
	if got := h.listed(palSession); slices.Contains(got, "sdm") {
		t.Fatalf("offers a pane again: %v\n%s", got, h.plain())
	}
}

// Typing is to add a tab: a pane's own row is highlighted only when nothing
// else matches by name, or the user types that it's to be taken out.
func TestTypingInASplitPicksATabToAdd(t *testing.T) {
	for _, c := range []struct{ with, typed, want string }{
		{"ab1b", "t", "dr5k"}, // Text box, not Take out
		{"sdf", "forum", "drf"},
		{"sdm", "main", "drm"},
		{"h", "harness", "sdm"},
		{"ab1b", "expired", "ab1b"},
		{"ab1b", "take out exp", "ab1b"},
		{"sdf", "take out forum", "sdf"},
	} {
		h := palWindow(t, "sd", "ab1c")
		h.m.AddPane(c.with, "ab1c", layout.SideRight)
		h.m.openSplitPicker()
		typeText(h, c.typed)
		if got := h.picked(); got.tabID != c.want {
			t.Errorf("with %s, %q picks %q\n%s", c.with, c.typed, got.label, h.plain())
		}
	}
}

// What was said in another tab comes later, and never takes the highlight from
// a pane's own name.
func TestAFoundTabLeavesTheTakeOutRowPicked(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.srv.finds = true
	h.m.AddPane("ab1b", "ab1c", layout.SideRight)
	h.m.openSplitPicker()
	typeText(h, "expired")
	h.finds(protocol.FoundSession{Tab: "dr5k", Name: "x", Line: "it had expired"})
	if got := h.picked(); got.kind != palTakeOut {
		t.Errorf("picks %q", got.label)
	}
}

func TestAPaneAddedFromTheSideViewShows(t *testing.T) {
	h := splitWithView(t)
	h.m.TakeOutPane("b")
	h.press("ctrl+b", "v")
	if !h.m.inSide() {
		t.Fatal("not in the view")
	}
	h.press("ctrl+b", "s")
	typeText(h, "logs")
	h.press("enter", "l")
	if h.m.inSide() || h.m.shell.focus != BlockTerminal || h.m.sideCovers() || len(h.m.panes()) != 2 {
		t.Fatalf("focus %v, panes %v, notice %q\n%s", h.m.shell.focus, h.m.panes(), h.m.notice, h.plain())
	}
}

func TestNothingIsAddedWithNothingOpen(t *testing.T) {
	empty := protocol.Message{Type: protocol.TypeTabs, Tabs: palTabs, Project: "e",
		Projects: append(slices.Clone(palProjects), protocol.ProjectInfo{ID: "e", Name: "Empty"})}
	h := atTheSide(t)
	h.server(empty)
	h.press("h")
	if h.wantNothingAdded("at the side"); h.m.notice != splitMovedAway {
		t.Errorf("at the side: %q", h.m.notice)
	}
	h = splitList(t)
	h.server(empty)
	typeText(h, "expired")
	h.press("enter")
	if h.wantNothingAdded("at the list"); h.m.notice != splitMovedAway {
		t.Errorf("at the list: %q", h.m.notice)
	}
}

func TestSidesStayInTheBarBesideANotice(t *testing.T) {
	h := atTheSide(t)
	h.update(tea.WindowSizeMsg{Width: 90, Height: 14})
	h.press("j")
	bar := h.bar()
	for _, want := range []string{noPaneRoom, "h left", "l right", "⏎ right", "esc cancel"} {
		if !strings.Contains(bar, want) {
			t.Errorf("no %q in %q", want, bar)
		}
	}
}

func TestSplitListWithNothingLeftToAdd(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, append(threeTabs[:1:1], protocol.TabInfo{ID: "n", Name: "notes", Kind: "notes", Order: 1}))
	h.m.AddPane("n", "a", layout.SideRight)
	h.m.openSplitPicker()
	if p := h.plain(); !strings.Contains(p, "Take a tab out of this split") {
		t.Fatalf("the list:\n%s", p)
	}
}

func TestClicksInTheListAndOnTheSides(t *testing.T) {
	h := splitList(t)
	typeText(h, "expired")
	x, y, _, _ := h.m.paletteRect()
	h.update(tea.MouseClickMsg{X: x + 4, Y: y + headedBoxTop + 1, Button: tea.MouseLeft})
	if h.m.mode != modeSplitSide || h.m.splitting.tab != "ab1b" {
		t.Fatalf("mode %d", h.m.mode)
	}
	h.update(tea.MouseReleaseMsg{X: x + 4, Y: y + headedBoxTop + 1, Button: tea.MouseLeft})
	h.update(tea.MouseClickMsg{X: ansi.StringWidth(h.bar()[:strings.Index(h.bar(), "h left")]), Y: 49, Button: tea.MouseLeft})
	if len(h.m.splits) != 1 || h.m.splits[0].Tabs()[0] != "ab1b" || h.m.focused != "ab1c" {
		t.Fatalf("splits %+v, mode %d, notice %q", h.m.splits, h.m.mode, h.m.notice)
	}
}

// Nothing but its own keys and hints is for the question: a paste could be
// sent with its newline, and a press on the strip could pick an answer.
func TestAPasteAndAPressAtTheSideReachNothing(t *testing.T) {
	h := atTheSide(t)
	h.update(tea.PasteMsg{Content: "hl\n"})
	h.wantSent("a paste")
	if h.m.mode != modeSplitSide || len(h.m.splits) != 0 {
		t.Errorf("after a paste: mode %d, splits %v", h.m.mode, h.m.splits)
	}

	h = dockWindow(t)
	h.takesMouse("a1", "dt")
	h.m.openSplitPicker()
	h.press("enter")
	if h.m.mode != modeSplitSide {
		t.Fatalf("mode %d, notice %q", h.m.mode, h.m.notice)
	}
	h.srv.take()
	box, term := dockBox(h), h.m.mainSplit().Term
	for _, at := range [][2]int{{box.X + 3, box.Y + 1}, {term.X + 3, term.Y + 3}} {
		h.update(tea.MouseClickMsg{X: at[0], Y: at[1], Button: tea.MouseLeft})
		h.update(tea.MouseReleaseMsg{X: at[0], Y: at[1], Button: tea.MouseLeft})
	}
	h.wantSent("two presses")
	if h.m.dock.in || h.m.mode != modeSplitSide {
		t.Errorf("in the strip %v, mode %d", h.m.dock.in, h.m.mode)
	}
	h.pointAt("PROJECTS")
	for y := range 20 {
		h.point(5, y)
		if got := h.lit(); got != "" {
			t.Errorf("row %d lights %q", y, got)
		}
	}
}

func TestTheSideAfterReconnecting(t *testing.T) {
	h := atTheSide(t)
	h.update(serverGoneMsg{h.m.gen})
	h.press("h")
	srv := newFake()
	h.update(reconnectedMsg{srv})
	h.srv = srv
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: palTabs, Projects: palProjects, Project: "sd"})
	if len(h.m.splits) != 0 || h.m.mode != modeSplitSide {
		t.Fatalf("a key while the server was away: splits %v, mode %d", h.m.splits, h.m.mode)
	}
	h.press("h")
	if len(h.m.splits) != 1 {
		t.Fatalf("notice %q", h.m.notice)
	}
}
