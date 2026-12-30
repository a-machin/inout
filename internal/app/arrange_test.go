package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// arranging is splitWindow, a with the keys and b on its right, being arranged.
func arranging(t *testing.T) *harness {
	t.Helper()
	h := splitWindow(t)
	h.press("ctrl+b", "Z")
	if h.m.mode != modeArrange {
		t.Fatalf("mode %d, notice %q", h.m.mode, h.m.notice)
	}
	h.srv.take()
	return h
}

// arrangingThree is arranging with c under b.
func arrangingThree(t *testing.T) *harness {
	t.Helper()
	h := splitWindow(t)
	h.m.AddPane("c", "b", layout.SideDown)
	h.press("ctrl+b", "Z")
	h.srv.take()
	return h
}

// wantNoKeys checks that no program has been sent a key, a paste or the mouse.
func (h *harness) wantNoKeys() {
	h.t.Helper()
	for _, kind := range []string{protocol.TypeKey, protocol.TypePaste, protocol.TypeMouse, protocol.TypeWheel} {
		h.srv.none(h.t, kind)
	}
}

func (h *harness) wantWidths(when string, want ...int) {
	h.t.Helper()
	var got []int
	for _, p := range h.m.panes() {
		got = append(got, p.W)
	}
	if !slices.Equal(got, want) {
		h.t.Fatalf("%s: widths %v, want %v", when, got, want)
	}
}

func TestArrangeResizes(t *testing.T) {
	h := arranging(t)
	h.press("l")
	h.wantWidths("l in the left pane", 69, 62)
	h.wantShown("each press tells the programs", "a", protocol.ShownTab{Tab: "a", Cols: 67, Rows: 47}, protocol.ShownTab{Tab: "b", Cols: 60, Rows: 47, Pane: true})
	h.wantPanes("l", h.m.panes()...)
	h.press("h", "h")
	h.wantWidths("h twice", 61, 70)
	h.press("ctrl+shift+l", "h")
	h.wantWidths("h in the right pane", 57, 74)
	if h.m.focused != "b" || h.m.mode != modeArrange {
		t.Fatalf("on %s, mode %d", h.m.focused, h.m.mode)
	}
	h.press("j")
	if h.wantWidths("j", 57, 74); h.m.notice != noPaneAbove {
		t.Errorf("notice %q", h.m.notice)
	}
	h.wantNoKeys()
}

func TestArrangeResizesRows(t *testing.T) {
	h := arrangingThree(t)
	h.press("ctrl+shift+l", "j")
	if p := h.m.panes(); p[1].H != 26 || p[2].H != 23 {
		t.Fatalf("panes %v", p)
	}
}

func TestArrangeStopsAtTheLeastSize(t *testing.T) {
	h := arranging(t)
	for range 20 {
		h.press("l")
	}
	if h.wantWidths("as far as it goes", 89, 42); h.m.notice != noFurther {
		t.Errorf("notice %q", h.m.notice)
	}
	h.press("h")
	if h.wantWidths("back", 85, 46); h.m.notice != "" {
		t.Errorf("notice %q", h.m.notice)
	}
}

func TestArrangeSwaps(t *testing.T) {
	h := arranging(t)
	h.press("L")
	h.wantPanes("L", layout.Pane{Tab: "b", Rect: leftPane}, layout.Pane{Tab: "a", Rect: rightPane})
	h.wantShown("a keeps the keys", "a", protocol.ShownTab{Tab: "a", Cols: 64, Rows: 47}, protocol.ShownTab{Tab: "b", Cols: 63, Rows: 47, Pane: true})
	h.press("L")
	if h.m.panes()[1].Tab != "a" || h.m.notice != "No pane that way" {
		t.Errorf("panes %v, notice %q", h.m.panes(), h.m.notice)
	}
	h.press("H")
	h.wantPanes("H", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
	h.wantNoKeys()
}

func TestArrangeEnds(t *testing.T) {
	for _, k := range []string{"esc", "enter"} {
		h := arranging(t)
		h.press("l", k)
		h.wantNoKeys()
		if h.m.mode != modeTab {
			t.Fatalf("%s: mode %d", k, h.m.mode)
		}
		h.press("l")
		if got := h.srv.last(t, protocol.TypeKey); got.Tab != "a" {
			t.Errorf("%s: then a key goes to %+v", k, got)
		}
		h.wantWidths(k, 69, 62)
	}
}

func TestNothingElseReachesAProgramWhileArranging(t *testing.T) {
	h := arranging(t)
	h.takesMouse("a", "b")
	h.press("q", "1", "space", "ctrl+c", "ctrl+b", "s", "ctrl+t", "up", "tab")
	h.update(tea.PasteMsg{Content: "rm\n"})
	for _, x := range []int{leftPane.X + 5, rightPane.X + 5} {
		h.update(tea.MouseClickMsg{X: x, Y: 10, Button: tea.MouseLeft})
		h.update(tea.MouseReleaseMsg{X: x, Y: 10, Button: tea.MouseLeft})
		h.update(tea.MouseWheelMsg{X: x, Y: 10, Button: tea.MouseWheelUp})
	}
	h.wantSent("keys, a paste, clicks and the wheel")
	if h.m.mode != modeArrange || h.m.focused != "a" {
		t.Fatalf("mode %d on %s", h.m.mode, h.m.focused)
	}
	h.wantPanes("after all that", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
	// Nothing lies to the left of a: the keys don't go to a column.
	h.press("ctrl+shift+h")
	if h.m.shell.focus != BlockTerminal || h.m.mode != modeArrange {
		t.Errorf("focus %v, mode %d", h.m.shell.focus, h.m.mode)
	}
}

func TestArrangeInTheBar(t *testing.T) {
	h := arranging(t)
	h.m.set.KeyHints = false
	for _, w := range []int{200, 160} {
		h.update(tea.WindowSizeMsg{Width: w, Height: 50})
		for _, want := range []string{"Arrange", "h j k l resize", "H J K L swap", "z fill", "x take out", "esc done"} {
			if !strings.Contains(h.bar(), want) {
				t.Errorf("%d wide: no %q in %q", w, want, h.bar())
			}
		}
	}
	if h.m.View().Cursor != nil {
		t.Error("a cursor in the program, which gets no keys")
	}
	h.update(tea.MouseClickMsg{X: ansi.StringWidth(h.bar()[:strings.Index(h.bar(), "esc done")]), Y: 49, Button: tea.MouseLeft})
	if h.m.mode != modeTab {
		t.Errorf("a click on esc: mode %d", h.m.mode)
	}
}

// A split of two stacked panes shows in a window of 80 columns, so the bar has
// to fit there too.
func TestArrangeFitsTheBarOfANarrowWindow(t *testing.T) {
	h := start(t, testSettings(t), 80, 40, threeTabs)
	h.m.AddPane("b", "a", layout.SideDown)
	h.press("ctrl+b", "Z")
	for _, want := range []string{"Arrange", "resize", "swap", "z fill", "x take out", "esc done"} {
		if !strings.Contains(h.bar(), want) {
			t.Errorf("no %q in %q", want, h.bar())
		}
	}
}

func TestArrangeSaysWhyNot(t *testing.T) {
	h := splitWindow(t)
	h.m.SelectTab("c")
	h.press("ctrl+b", "Z")
	if h.m.mode != modeTab || h.m.notice != notSplit+" · ^b s splits it" {
		t.Errorf("in no split: mode %d, %q", h.m.mode, h.m.notice)
	}
	h.m.SelectTab("a")
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.press("ctrl+b", "Z")
	if h.m.mode != modeTab || h.m.notice != noSplitRoom {
		t.Errorf("too small: mode %d, %q", h.m.mode, h.m.notice)
	}
	h = palWindow(t, "sd", "ab1c")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: palTabs, Project: "e",
		Projects: append(slices.Clone(palProjects), protocol.ProjectInfo{ID: "e", Name: "Empty"})})
	h.press("ctrl+b", "Z")
	if h.m.mode != modeTab || h.m.notice != noSplitSession {
		t.Errorf("nothing open: mode %d, %q", h.m.mode, h.m.notice)
	}
	h.wantNoKeys()
}

func TestArrangeInAFloat(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.m.AddPane("ab1b", "ab1c", layout.SideRight)
	h.press("ctrl+\\")
	h.press("ctrl+b", "Z")
	if h.m.mode != modeTab || h.m.notice != "That key works on a session, not in a float" {
		t.Fatalf("mode %d, notice %q", h.m.mode, h.m.notice)
	}
}

// The lit border is to say which pane the keys are about.
func TestArrangeFromAnotherBlock(t *testing.T) {
	h := splitWindow(t)
	h.m.Focus(BlockList)
	h.press("ctrl+b", "Z", "l")
	h.wantWidths("from a column", 69, 62)
	if h.m.shell.focus != BlockTerminal {
		t.Errorf("focus %v", h.m.shell.focus)
	}
	h = splitWithView(t)
	h.press("ctrl+b", "v")
	if !h.m.inSide() {
		t.Fatal("not in the view")
	}
	h.press("ctrl+b", "Z", "l")
	h.wantWidths("from the side view", 69, 62)
}

func TestArrangeFromTheStrip(t *testing.T) {
	h, _ := stripSplit(t, layout.SideRight)
	if !h.m.dockEnter() {
		t.Fatal("not in the strip")
	}
	h.press("ctrl+b", "Z")
	if h.m.dock.in || h.m.mode != modeArrange {
		t.Fatalf("in the strip %v, mode %d", h.m.dock.in, h.m.mode)
	}
}

func TestFillThePanelAndBack(t *testing.T) {
	h := arranging(t)
	h.press("l", "z")
	h.wantAlone("z", "a")
	h.wantShown("the rest aren't on screen", "a", protocol.ShownTab{Tab: "a", Cols: 129, Rows: 47})
	if v := h.plain(); strings.Contains(v, "bbbbb") || !strings.Contains(h.bar(), "z show all") || strings.Contains(h.bar(), "resize") {
		t.Errorf("the screen:\n%s", v)
	}
	h.press("h", "L")
	h.wantAlone("nothing to resize or swap with", "a")
	h.press("z")
	h.wantWidths("sizes are kept", 69, 62)
	h.wantShown("z again", "a", protocol.ShownTab{Tab: "a", Cols: 67, Rows: 47}, protocol.ShownTab{Tab: "b", Cols: 60, Rows: 47, Pane: true})
	h.wantNoKeys()
}

func TestAFilledPanelIsRemembered(t *testing.T) {
	h := arranging(t)
	h.press("z", "esc")
	h.m.SelectTab("c")
	h.update(nil)
	h.wantAlone("elsewhere", "c")
	h.m.SelectTab("a")
	h.update(nil)
	h.wantAlone("back", "a")
	h.press("ctrl+b", "Z")
	if h.m.mode != modeArrange {
		t.Fatalf("mode %d, notice %q", h.m.mode, h.m.notice)
	}
	h.press("z", "esc")
	if len(h.m.panes()) != 2 {
		t.Fatal("z didn't bring them back")
	}
}

// Going to another pane shows them all, and coming back does too.
func TestAnotherPaneEndsFilling(t *testing.T) {
	h := arranging(t)
	h.press("z", "esc")
	h.m.SelectTab("b")
	h.update(nil)
	h.wantPanes("on b", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
	h.m.SelectTab("a")
	h.update(nil)
	h.wantPanes("back on a", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
}

func TestAddingAPaneEndsFilling(t *testing.T) {
	h := arranging(t)
	h.press("z", "esc")
	if !h.m.AddPane("c", "a", layout.SideDown) {
		t.Fatal(h.m.notice)
	}
	if got := h.m.panes(); len(got) != 3 {
		t.Fatalf("panes %v", got)
	}
}

func TestAnotherPaneClosingDoesntEndFilling(t *testing.T) {
	h := arrangingThree(t)
	h.press("z")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs[:2]})
	h.wantAlone("c closed", "a")
	h.press("z")
	if len(h.m.panes()) != 2 {
		t.Fatalf("panes %v", h.m.panes())
	}
}

// The tab after a in the list is n, in no split. The server is told of the
// hidden panes, so that it goes to the same one (vanished).
func TestThePaneThatFillsThePanelClosingGoesToAnotherOfItsSplit(t *testing.T) {
	n := protocol.TabInfo{ID: "n", Name: "notes on paper", Kind: "shell"}
	list := []protocol.TabInfo{threeTabs[0], n, threeTabs[1], threeTabs[2]}
	h := start(t, testSettings(t), 200, 50, list)
	h.m.SplitBeside("b", "a", layout.SideRight)
	h.m.SplitBeside("c", "b", layout.SideDown)
	all := h.m.panes()
	h.m.fillPanel()
	h.view()
	show := h.srv.last(t, protocol.TypeShow)
	if len(show.Shown) != 1 || len(show.HiddenPanes) != 2 || show.HiddenPanes[0].Tab != "b" || show.HiddenPanes[1].Tab != "c" {
		t.Fatalf("shown %v, behind it %v", show.Shown, show.HiddenPanes)
	}
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: list[1:]})
	if h.m.focused != "b" || len(h.m.panes()) != 2 {
		t.Fatalf("on %s, panes %v (they were %v)", h.m.focused, h.m.panes(), all)
	}
	// The server has b at the size it's shown at now, so it's sized once.
	now := h.srv.last(t, protocol.TypeShow).Shown
	if was := show.HiddenPanes[0]; now[0].Cols != was.Cols || now[0].Rows != was.Rows {
		t.Fatalf("b was to be %v and is %v", was, now[0])
	}
	// With one pane left, and with none hidden, there's nothing more to say.
	h.m.fillPanel()
	show = h.srv.last(t, protocol.TypeShow)
	if len(show.HiddenPanes) != 1 || show.HiddenPanes[0].Cols != show.Shown[0].Cols || show.HiddenPanes[0].Rows != show.Shown[0].Rows {
		t.Fatalf("shown %v, behind it %v", show.Shown, show.HiddenPanes)
	}
	h.m.fillPanel()
	if show = h.srv.last(t, protocol.TypeShow); len(show.HiddenPanes) != 0 {
		t.Fatalf("behind %v with every pane on screen", show.HiddenPanes)
	}
}

// A window too small for the split hides the others as filling does.
func TestAPaneWithNoRoomForTheOthersClosingGoesToOneOfThem(t *testing.T) {
	h := splitWindow(t)
	h.m.SplitBeside("c", "a", layout.SideLeft) // c, a, b, and c is after b in the list
	h.m.SelectTab("b")
	h.update(tea.WindowSizeMsg{Width: 120, Height: 50})
	if len(h.m.panes()) != 0 {
		t.Fatalf("there's room for %v", h.m.panes())
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{threeTabs[0], threeTabs[2]}})
	if h.m.focused != "a" {
		t.Fatalf("on %s", h.m.focused)
	}
}

// With a pane filling the panel, its side view can sit beside it, as with no split.
func TestAFilledPanelTakesItsSideView(t *testing.T) {
	h := splitWithView(t)
	h.press("ctrl+b", "Z", "z", "esc")
	h.update(nil)
	if !h.m.mainSplit().Beside {
		t.Errorf("%+v", h.m.mainSplit())
	}
}

func TestArrangeTakesOut(t *testing.T) {
	h := arrangingThree(t)
	h.press("x")
	if h.m.focused != "b" || len(h.m.panes()) != 2 || h.m.mode != modeArrange || !h.m.isTab("a") {
		t.Fatalf("on %s, panes %v, mode %d", h.m.focused, h.m.panes(), h.m.mode)
	}
	if h.m.notice != "zsh is out of the split, and still open in the sessions list" {
		t.Errorf("notice %q", h.m.notice)
	}
	h.press("x")
	h.wantAlone("the last but one out", "c")
	h.wantStillArranging("no split left")
}

// wantStillArranging checks that with no split left, every key stops here until esc.
func (h *harness) wantStillArranging(when string) {
	h.t.Helper()
	if h.m.mode != modeArrange || !strings.Contains(h.bar(), "Nothing to arrange") || !strings.Contains(h.bar(), "esc done") || strings.Contains(h.bar(), "resize") {
		h.t.Fatalf("%s: mode %d, bar %q", when, h.m.mode, h.bar())
	}
	h.press("l", "L", "z", "x", "esc")
	h.wantNoKeys()
	if h.m.mode != modeTab {
		h.t.Fatalf("%s: esc left mode %d", when, h.m.mode)
	}
}

func TestTakingOutTheFilledPane(t *testing.T) {
	h := arrangingThree(t)
	h.press("z", "x")
	if h.m.focused != "b" || len(h.m.panes()) != 2 {
		t.Fatalf("on %s, panes %v", h.m.focused, h.m.panes())
	}
}

func TestATabClosesWhileArranging(t *testing.T) {
	without := func(id string) protocol.Message {
		return protocol.Message{Type: protocol.TypeTabs, Tabs: slices.DeleteFunc(slices.Clone(threeTabs), func(t protocol.TabInfo) bool { return t.ID == id })}
	}
	h := arrangingThree(t)
	h.server(without("a"))
	h.press("j")
	if h.m.mode != modeArrange || h.m.focused != "b" || h.m.panes()[0].H != 26 {
		t.Fatalf("the pane with the keys closed: mode %d on %s, panes %v", h.m.mode, h.m.focused, h.m.panes())
	}
	h.wantNoKeys()
	for _, gone := range []string{"a", "b"} {
		h := arranging(t)
		h.server(without(gone))
		h.wantStillArranging(gone + " closed")
	}
}

func TestTheWindowTurnsTooSmallWhileArranging(t *testing.T) {
	h := arranging(t)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(h.bar(), noSplitRoom) || strings.Contains(h.bar(), "resize") {
		t.Errorf("bar %q", h.bar())
	}
	h.press("l", "L", "z")
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	h.wantPanes("wide again", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "b", Rect: rightPane})
	h.wantNoKeys()
}

// A press on the strip could answer something, and one in a column goes away.
func TestAPressOutsideThePanesWhileArranging(t *testing.T) {
	h, other := stripSplit(t, layout.SideRight)
	h.takesMouse("a1", other, "dt")
	h.press("ctrl+b", "Z")
	h.srv.take()
	box := dockBox(h)
	for _, at := range [][2]int{{box.X + 3, box.Y + 1}, {5, 5}, {40, 5}} {
		h.update(tea.MouseClickMsg{X: at[0], Y: at[1], Button: tea.MouseLeft})
		h.update(tea.MouseReleaseMsg{X: at[0], Y: at[1], Button: tea.MouseLeft})
	}
	h.wantSent("presses")
	if h.m.dock.in || h.m.mode != modeArrange || h.m.shell.focus != BlockTerminal || h.m.focused != "a1" {
		t.Errorf("in the strip %v, mode %d, focus %v on %s", h.m.dock.in, h.m.mode, h.m.shell.focus, h.m.focused)
	}
}

// A tab dropped on the pane that fills the panel shows beside it, where it lit.
func TestDropOnAFilledPanel(t *testing.T) {
	h := arranging(t)
	h.press("z", "esc")
	h.dragTab("c", wholePanel.X+5, 20)
	d, ok := h.m.dropPane()
	if !ok || d.at != "a" || d.pane != wholePanel {
		t.Fatalf("%+v, %v", d, ok)
	}
	h.update(tea.MouseReleaseMsg{X: wholePanel.X + 5, Y: 20, Button: tea.MouseLeft})
	if len(h.m.panes()) != 3 || h.m.paneRect("c") != d.rect {
		t.Fatalf("panes %v, lit %v", h.m.panes(), d.rect)
	}
}

// One that fills the panel in its own split goes in another as any tab does.
func TestDroppingAPaneThatFillsItsOwnSplit(t *testing.T) {
	h := arranging(t)
	h.press("z", "esc")
	h.m.SelectTab("c")
	h.update(nil)
	h.dragTab("a", wholePanel.X+5, 20)
	d, ok := h.m.dropPane()
	if !ok || d.rect != leftPane {
		t.Fatalf("%+v, %v", d, ok)
	}
	h.update(tea.MouseReleaseMsg{X: wholePanel.X + 5, Y: 20, Button: tea.MouseLeft})
	h.wantPanes("dropped", layout.Pane{Tab: "a", Rect: leftPane}, layout.Pane{Tab: "c", Rect: rightPane})
	h.m.SelectTab("a")
	h.update(nil)
	if len(h.m.panes()) != 2 {
		t.Fatal("it fills the panel again")
	}
}

// Each press that changes the split tells the server once, which keeps it.
func TestArrangingIsKept(t *testing.T) {
	h := keptWindow(t, beside("a", "b"))
	h.press("ctrl+b", "Z")
	for _, k := range []string{"l", "L", "x"} {
		h.srv.take()
		h.press(k)
		if got := h.sentSplits(); len(got) != 1 || !reflect.DeepEqual(got[0].Splits, h.m.splits) {
			t.Errorf("%s: told %+v, want %+v once", k, got, h.m.splits)
		}
	}
	h.m.AddPane("b", "a", layout.SideRight)
	h.srv.take()
	h.press("z", "z")
	if got := h.sentSplits(); len(got) != 0 {
		t.Errorf("filling the panel told %+v", got)
	}
	h.press("h", "h", "h", "h", "h", "h")
	h.srv.take()
	h.press("h")
	if got := h.sentSplits(); len(got) != 0 {
		t.Errorf("a press that moves nothing told %+v", got)
	}
}

func TestTheWheelOverAnythingWhileArranging(t *testing.T) {
	h, other := stripSplit(t, layout.SideRight)
	h.takesMouse("a1", other, "dt")
	h.press("ctrl+b", "Z")
	h.srv.take()
	box := dockBox(h)
	for _, at := range [][2]int{{box.X + 3, box.Y + 1}, {5, 5}, {40, 5}} {
		h.update(tea.MouseWheelMsg{X: at[0], Y: at[1], Button: tea.MouseWheelDown})
	}
	h.wantSent("the wheel")
}

// An esc while the server is away still ends it, or what's typed next would
// take a pane out at its first x.
func TestEscWhileReconnectingEndsArranging(t *testing.T) {
	for _, k := range []string{"esc", "enter"} {
		h := arranging(t)
		h.update(serverGoneMsg{h.m.gen})
		h.press("l", "x")
		h.update(tea.PasteMsg{Content: "rm\n"})
		if h.m.mode != modeArrange {
			t.Fatalf("mode %d", h.m.mode)
		}
		h.press(k)
		if h.m.mode != modeTab {
			t.Fatalf("%s: mode %d", k, h.m.mode)
		}
		srv := newFake()
		h.update(reconnectedMsg{srv})
		h.srv = srv
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs})
		h.wantWidths(k, 65, 66)
		h.wantNoKeys()
	}
}

func TestAPluginsSpaceWaitsForArrangingToEnd(t *testing.T) {
	h := startTally(t, notesInfo)
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	h.focusTab("a")
	if !h.m.AddPane(h.otherTab("a"), "a", layout.SideRight) {
		t.Fatal(h.m.notice)
	}
	h.press("ctrl+b", "Z")
	h.server(protocol.Message{Type: protocol.TypeOpenSpace, Tab: "a", Space: "x.notes"})
	if h.m.shell.float != nil {
		t.Fatal("it opened over the split")
	}
	now := h.m.now()
	h.m.now = func() time.Time { return now }
	h.press("l", "esc")
	h.srv.take()
	h.press("h", "i")
	if h.m.shell.float != nil {
		t.Fatal("it took what was typed straight after")
	}
	if got := h.srv.last(t, protocol.TypeKey); got.Tab == "fx" {
		t.Fatalf("a key went to %+v", got)
	}
	now = now.Add(2 * typingFor)
	h.update(typingOverMsg{})
	if h.m.openSpaceFloat() == nil {
		t.Fatal("it never opened")
	}
}

// The frame says what's so: the keys aren't the program's while arranging, and
// a pane that fills the panel hides others.
func TestTheFrameWhileArranging(t *testing.T) {
	h := arrangingThree(t)
	top := func() string { return ansi.Strip(h.view()[0]) }
	if !strings.Contains(top(), " arranging ") || strings.Contains(top(), termFocusNote) {
		t.Errorf("arranging: %q", top())
	}
	h.press("z", "esc")
	if !strings.Contains(top(), "2 panes hidden · "+termFocusNote) {
		t.Errorf("filled: %q", top())
	}
	h.m.Focus(BlockList)
	if !strings.Contains(top(), "2 panes hidden") || strings.Contains(top(), termFocusNote) {
		t.Errorf("with the keys in a column: %q", top())
	}
	h.m.Focus(BlockTerminal)
	h.m.TakeOutPane("c")
	if !strings.Contains(top(), "1 pane hidden · ") {
		t.Errorf("one left: %q", top())
	}
	title := ansi.StringWidth(h.m.frameTitle())
	if _, _, right := h.m.frameEdge(title + 25); right != "1 pane hidden" {
		t.Errorf("without room for both: %q", right)
	}
}

// A window too small for the split says what it hides too, or the other panes
// would seem to have gone.
func TestTheFrameWithoutRoomForTheSplit(t *testing.T) {
	h := arrangingThree(t)
	h.press("esc")
	top := func() string { return ansi.Strip(h.view()[0]) }
	if strings.Contains(top(), "hidden") {
		t.Fatalf("with room: %q", top())
	}
	h.update(tea.WindowSizeMsg{Width: 120, Height: 50}) // 82 for the panel
	if !strings.Contains(top(), "2 panes hidden") {
		t.Errorf("without room: %q", top())
	}
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	if strings.Contains(top(), "hidden") {
		t.Errorf("with room again: %q", top())
	}
}

// The title is cut to leave room for the count of hidden panes, and a pane
// that's scrolled back says both.
func TestHiddenPanesShowBesideALongTitle(t *testing.T) {
	h := arrangingThree(t)
	h.press("z", "esc")
	h.m.allTabs = slices.Clone(h.m.allTabs) // other tests' too
	i := slices.IndexFunc(h.m.allTabs, func(t protocol.TabInfo) bool { return t.ID == h.m.focused })
	h.m.allTabs[i].Name = strings.Repeat("long name ", 30)
	top := func() string { return ansi.Strip(h.view()[0]) }
	if !strings.Contains(top(), "long name") || !strings.Contains(top(), "2 panes hidden") {
		t.Fatalf("with the keys: %q", top())
	}
	h.m.Focus(BlockList)
	if !strings.Contains(top(), "long name") || !strings.Contains(top(), "2 panes hidden") {
		t.Fatalf("with the keys in a column: %q", top())
	}
	withHistory(h, h.m.focused)
	h.update(tea.MouseWheelMsg{X: 150, Y: 20, Button: tea.MouseWheelUp})
	if want := "2 panes hidden · " + linesBack(wheelstep.Lines()); !strings.Contains(top(), want) || !strings.Contains(top(), "long name") {
		t.Fatalf("scrolled back, want %q: %q", want, top())
	}
}

// Where the title only just leaves room for the note of where the keys go, the
// note is left out: run straight on from the title it reads as part of it.
func TestTheFocusNoteNeverRunsIntoTheTitle(t *testing.T) {
	h := start(t, testSettings(t), 200, 40, lookTabs)
	h.m.Focus(BlockTerminal)
	title, _, _ := h.m.frameEdge(150)
	least := ansi.StringWidth(title) + ansi.StringWidth(termFocusNote)
	for spare, want := range map[int]string{2: "", 4: "", 5: termFocusNote} {
		if _, _, got := h.m.frameEdge(least + spare); got != want {
			t.Errorf("with %d cells to spare it's %q", spare, got)
		}
	}
	h.m.mode = modeArrange
	if _, _, got := h.m.frameEdge(least); got != "arranging" {
		t.Errorf("arranging says %q", got)
	}
}
