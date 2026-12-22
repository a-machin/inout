package app

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// wantPin checks the window sent one pin, of text, to tab.
func (h *harness) wantPin(tab, text string) {
	h.t.Helper()
	var pins []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypePin {
			pins = append(pins, m)
		}
	}
	if len(pins) != 1 || pins[0].Tab != tab || pins[0].Text != text {
		h.t.Fatalf("pins sent %+v, want one to %s of %q", pins, tab, text)
	}
}

func TestPinSelection(t *testing.T) {
	h := copyHarness(t, testSettings(t), screenRows("first", "second", "third"), protocol.Cursor{})
	h.srv.take()
	h.copyKeys("V", "j", "p")
	h.wantPin("a", "first\nsecond")
	if h.m.mode != modeTab {
		t.Fatal("p didn't leave copy mode")
	}
	h.wantCopied()
	if p := h.plain(); !strings.Contains(p, "Pinned 2 lines") {
		t.Fatalf("after pinning:\n%s", p)
	}
}

func TestPinMotion(t *testing.T) {
	rows := screenRows("hello brave world", "", "para one a", "para one b", "", "next")
	for _, c := range []struct {
		keys []string
		want string
	}{
		{[]string{"p", "p"}, "hello brave world"},
		{[]string{"p", "i", "w"}, "brave"},
		{[]string{"2", "j", "p", "i", "p"}, "para one a\npara one b"},
	} {
		h := copyHarness(t, testSettings(t), rows, protocol.Cursor{X: 6})
		h.srv.take()
		h.copyKeys(c.keys...)
		h.wantPin("a", c.want)
		if !strings.Contains(h.plain(), "Pinned 1 line") && !strings.Contains(h.plain(), "Pinned 2 lines") {
			t.Errorf("%v: no pinned notice:\n%s", c.keys, h.plain())
		}
	}
}

// The server refusing a pin (a tab full of them) says why in the strip, in
// place of "Pinned".
func TestPinRefusedByServerShows(t *testing.T) {
	h := copyHarness(t, testSettings(t), screenRows("first", "second"), protocol.Cursor{})
	h.srv.take()
	h.copyKeys("p", "p")
	h.wantPin("a", "first")
	full := "this tab has 100 pins already; delete some with d in the pins list"
	h.server(protocol.Message{Type: protocol.TypeError, Text: full})
	if p := h.plain(); !strings.Contains(p, full) || strings.Contains(p, "Pinned") {
		t.Fatalf("after the server refused the pin:\n%s", p)
	}
}

func TestPinBlankIsRefused(t *testing.T) {
	h := copyHarness(t, testSettings(t), screenRows("", "text"), protocol.Cursor{})
	h.srv.take()
	h.copyKeys("p", "p")
	h.srv.none(t, protocol.TypePin)
	if p := h.plain(); !strings.Contains(p, "Nothing to pin") {
		t.Fatalf("after pinning a blank line:\n%s", p)
	}
}

func TestPinTooBig(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.m.pinText("a", strings.Repeat("x", 1<<20+1))
	h.srv.none(t, protocol.TypePin)
	if p := h.plain(); !strings.Contains(p, "Too big to pin (over 1 MB)") {
		t.Fatalf("after pinning too much:\n%s", p)
	}
}

// Text pinned from a shell in a float goes to the session under it, whose
// pins list A then sees.
// A shell in a float belongs to no tab, so nothing is pinned from it, least of
// all to the session behind it.
func TestNothingIsPinnedFromAFloatsShell(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 32)
	openFloat(t, h)
	h.server(screenOf("a", 29, map[int]string{0: "main-line"}))
	h.server(screenOf("fa", 21, map[int]string{0: "float-line"}))
	h.press("ctrl+x")
	h.srv.take()
	h.press("p", "p")
	h.srv.none(t, protocol.TypePin)
	if h.m.notice != noPinsHere {
		t.Errorf("it says %q", h.m.notice)
	}
}

func TestMouseCopyOffersPin(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.fill(screenRows("abcdef", "ghijkl"), protocol.Cursor{})
	h.mouseCopy()
	h.wantCopied("bcdef\nghi")
	if p := h.plain(); !strings.Contains(p, "Copied 2 lines · ^b P to pin") {
		t.Fatalf("after a mouse copy:\n%s", p)
	}
	if h.m.lastCopy == nil || h.m.lastCopy.tab != "a" || h.m.lastCopy.text != "bcdef\nghi" {
		t.Fatalf("last copy %+v", h.m.lastCopy)
	}
	// A copy from the keys forgets it.
	h.copyKeys("ctrl+x", "y", "y")
	if h.m.lastCopy != nil {
		t.Fatal("a copy from the keys kept the mouse copy to pin")
	}
}

func TestPinHistoryRegionWaits(t *testing.T) {
	h := copyHarness(t, testSettings(t), numbered(50), protocol.Cursor{Y: 8})
	h.copyKeys("k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "V", "j")
	h.srv.take()
	h.update(key("p"))
	var asked protocol.Message
	for _, m := range h.srv.take() {
		switch m.Type {
		case protocol.TypeHistory:
			asked = m
		case protocol.TypePin:
			t.Fatalf("pinned before the history came: %+v", m)
		}
	}
	if asked.ID == "" {
		t.Fatal("no history asked for")
	}
	h.server(h.historyReply(asked))
	h.wantPin("a", "line 40\nline 41")
}

// mouseCopy drags over tab a's first two rows from the second column, which
// copies "bcdef\nghi" from screenRows("abcdef", "ghijkl") with vim on.
func (h *harness) mouseCopy() {
	h.t.Helper()
	h.update(tea.MouseClickMsg{X: testTabX + 1, Y: testTabY, Button: tea.MouseLeft})
	h.pump()
	g := h.m.gutter
	h.update(tea.MouseMotionMsg{X: testTabX + g + 2, Y: testTabY + 1, Button: tea.MouseLeft})
	h.update(tea.MouseReleaseMsg{X: testTabX + g + 2, Y: testTabY + 1, Button: tea.MouseLeft})
	h.pump()
}

func TestPalettePinsCopiedText(t *testing.T) {
	h := start(t, noVim(t), 120, testWinH, threeTabs)
	h.fill(screenRows("abcdef", "ghijkl"), protocol.Cursor{})
	h.press("ctrl+alt+p")
	typeText(h, "pin copied")
	if strings.Contains(h.plain(), "Pin copied text") {
		t.Fatal("the palette offers to pin with nothing copied")
	}
	h.press("esc")
	h.mouseCopy()
	h.wantCopied("bcdef\ngh") // vim off: the drag ends before the cell it stops on
	h.srv.take()
	h.press("ctrl+alt+p")
	typeText(h, "pin copied")
	h.press("enter")
	h.wantPin("a", "bcdef\ngh")
	if h.m.lastCopy != nil {
		t.Fatal("the mouse copy can still be pinned after pinning it")
	}
}

// pinTabs is threeTabs with pins on tab a, oldest first, as the server lists them.
func pinTabs(pins ...protocol.PinInfo) []protocol.TabInfo {
	tabs := threeTabs[:3:3]
	tabs = append([]protocol.TabInfo(nil), tabs...)
	tabs[0].Pins = pins
	return tabs
}

// pinsHarness is a window on tab a, whose pins are p1 (one line, 9:00) and
// p2 (three lines, 10:30), with the list dropped.
func pinsHarness(t *testing.T) *harness {
	t.Helper()
	h := start(t, testSettings(t), 120, 32, threeTabs)
	h.m.now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.Local) }
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: pinTabs(
		protocol.PinInfo{ID: "p1", First: "older pin", Lines: 1, At: time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local).UnixMilli()},
		protocol.PinInfo{ID: "p2", First: "newer pin", Lines: 3, At: time.Date(2026, 12, 4, 10, 30, 0, 0, time.Local).UnixMilli()},
	)})
	h.press("ctrl+b", "P")
	if h.m.mode != modePins {
		t.Fatalf("prefix P left the window in mode %v", h.m.mode)
	}
	return h
}

// pinRows is the pins box's rows as drawn, trailing space cut.
func pinRows(t *testing.T, h *harness) []string {
	t.Helper()
	box, x, y := h.m.pinsBox()
	if box == "" {
		t.Fatalf("no pins list in\n%s", h.plain())
	}
	lines := strings.Split(h.plain(), "\n")
	w := ansi.StringWidth(strings.Split(ansi.Strip(box), "\n")[0])
	var rows []string
	for i := range strings.Split(box, "\n") {
		rows = append(rows, strings.TrimRight(ansi.Cut(lines[y+i], x, x+w), " "))
	}
	return rows
}

func TestPinsListDrops(t *testing.T) {
	h := pinsHarness(t)
	rows := pinRows(t, h)
	if !strings.Contains(rows[0], " Pins") {
		t.Fatalf("header %q", rows[0])
	}
	_, x, y := h.m.pinsBox()
	tabW, _ := h.m.tabArea()
	ox, oy := h.m.tabOrigin()
	if y != oy || x < ox || x > ox+tabW/2 {
		t.Fatalf("the list is at %d,%d; want the top centre of the tab area", x, y)
	}
	for i, want := range []string{"10:30  newer pin  +2 lines", "09:00  older pin"} {
		if !strings.Contains(rows[1+i], want) {
			t.Fatalf("row %d is %q, want %q in it", i, rows[1+i], want)
		}
	}
	if strings.Contains(rows[2], "+") {
		t.Fatalf("a one-line pin says it has more: %q", rows[2])
	}
	h.press("ctrl+b", "P")
	if h.m.mode != modeTab {
		t.Fatal("prefix P again didn't close the list")
	}
	h.press("ctrl+b", "P")
	h.press("esc")
	if h.m.mode != modeTab {
		t.Fatal("esc didn't close the list")
	}
}

func TestPinsListCopiedRow(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.fill(screenRows("abcdef", "ghijkl"), protocol.Cursor{})
	h.mouseCopy()
	h.srv.take()
	h.press("ctrl+b", "P")
	rows := pinRows(t, h)
	if !strings.Contains(rows[1], "Pin what you just copied (2 lines)") {
		t.Fatalf("first row %q", rows[1])
	}
	h.press("enter")
	h.wantPin("a", "bcdef\nghi")
}

// A mouse copy the clipboard refused can't be pinned from the list.
func TestPinsListNoCopiedRowWhenCopyFailed(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.m.clipboard = func(string) error { return errors.New("no pbcopy") }
	h.fill(screenRows("abcdef", "ghijkl"), protocol.Cursor{})
	h.mouseCopy()
	h.press("ctrl+b", "P")
	if p := h.plain(); strings.Contains(p, "Pin what you just copied") {
		t.Fatalf("a failed copy is offered to pin:\n%s", p)
	}
}

func TestPinsEnterOpens(t *testing.T) {
	h := pinsHarness(t)
	h.srv.take()
	h.press("j", "enter")
	n := h.srv.last(t, protocol.TypeNew)
	if n.FloatOf != "a" || n.Pin != "p1" {
		t.Fatalf("enter sent %+v, want new with floatOf a and pin p1", n)
	}
	if h.m.mode != modeTab || !shellUp(h) {
		t.Fatalf("after enter: mode %v, float shown %v", h.m.mode, shellUp(h))
	}
	float := pinOf("fa", "a", "p1", "older pin", 3)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(pinTabs(h.m.tabs[0].Pins...), float)})
	if got := shellShows(h); got != "fa" {
		t.Fatalf("the float shows %q, want the pin", got)
	}
	if !strings.Contains(h.plain(), "Global › older pin") {
		t.Fatalf("the float isn't titled with the pin:\n%s", h.plain())
	}
	// Opening it again shows it, asking for nothing.
	h.shells()
	h.press("ctrl+b", "P", "j")
	h.srv.take()
	h.press("enter")
	h.srv.none(t, protocol.TypeNew)
	if got := shellShows(h); !shellUp(h) || got != "fa" {
		t.Fatalf("opening it again shows %q", got)
	}
}

func TestPinsDelete(t *testing.T) {
	h := pinsHarness(t)
	h.srv.take()
	h.press("d")
	u := h.srv.last(t, protocol.TypeUnpin)
	if u.Tab != "a" || u.Pin != "p2" {
		t.Fatalf("d sent %+v, want unpin of p2 on a", u)
	}
	if rows := pinRows(t, h); strings.Contains(strings.Join(rows, "\n"), "newer pin") || !strings.Contains(rows[1], "older pin") {
		t.Fatalf("after d:\n%s", strings.Join(rows, "\n"))
	}
}

func TestPinsEmpty(t *testing.T) {
	h := start(t, testSettings(t), 120, 32, threeTabs)
	h.press("ctrl+b", "P")
	rows := pinRows(t, h)
	said := strings.Join(strings.Fields(strings.NewReplacer("│", "", "╭", "", "╰", "").Replace(strings.Join(rows[1:len(rows)-1], " "))), " ")
	if said != "No pins yet. Select text in copy mode (ctrl+x) and press p." {
		t.Fatalf("empty list:\n%s", strings.Join(rows, "\n"))
	}
}

func TestPinsClick(t *testing.T) {
	h := pinsHarness(t)
	_, x, y := h.m.pinsBox()
	h.srv.take()
	h.clicked(x+3, y+2) // the second row: p1
	if n := h.srv.last(t, protocol.TypeNew); n.Pin != "p1" {
		t.Fatalf("the click sent %+v", n)
	}
	h.shells()
	h.press("ctrl+b", "P")
	h.clicked(0, 0)
	if h.m.mode != modeTab {
		t.Fatal("a click outside didn't close the list")
	}
}

// A pin opened on an empty space that the server refuses hides the space
// again, so typing goes to the tab rather than nowhere, once A has paused.
func TestPinsRefusedOpenHidesEmptySpace(t *testing.T) {
	h := pinsHarness(t)
	h.srv.take()
	h.press("j", "enter")
	n := h.srv.last(t, protocol.TypeNew)
	h.server(protocol.Message{Type: protocol.TypeError, ID: n.ID, Text: "no view program is set to show a pin"})
	if shellUp(h) {
		t.Fatal("the refused pin left the empty space showing")
	}
	wantKeyTo(t, h, "at once, as if typing", "")
	h.rests()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a" {
		t.Fatalf("a key went to %q, want the main tab a", k.Tab)
	}
}

// The pins list's hints name j/k only when vim keys are on.
func TestPinsHintsShowTheKeysThatWork(t *testing.T) {
	for vim, want := range map[bool]string{true: "j/k move", false: "↑/↓ move"} {
		s := testSettings(t)
		s.Vim = vim
		h := start(t, s, 120, 32, pinTabs(protocol.PinInfo{ID: "p1", First: "a pin", Lines: 1, At: 1}))
		h.press("ctrl+b", "P")
		if got := barText(h); !strings.Contains(got, want) {
			t.Errorf("vim %v: the hints are %q, want %q", vim, got, want)
		}
	}
}

// "Pinned N lines" counts lines as the pins list does, leaving out blank
// lines at either end.
func TestPinnedCountIgnoresBlankEnds(t *testing.T) {
	h := start(t, testSettings(t), 120, 32, threeTabs)
	for text, want := range map[string]string{
		"\n  \nfirst\nsecond\n\n": "Pinned 2 lines",
		"only\n\n":                "Pinned 1 line",
		"a\n\nb":                  "Pinned 3 lines",
	} {
		h.m.pinText("a", text)
		if h.m.notice != want {
			t.Errorf("pinning %q says %q, want %q", text, h.m.notice, want)
		}
	}
}

// A pin made while the list shows doesn't move the highlight to another, so d
// deletes the one A is on.
func TestPinsDeleteAfterANewPin(t *testing.T) {
	h := pinsHarness(t)
	h.press("j") // on p1
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: pinTabs(
		protocol.PinInfo{ID: "p1", First: "older pin", Lines: 1},
		protocol.PinInfo{ID: "p2", First: "newer pin", Lines: 3},
		protocol.PinInfo{ID: "p3", First: "brand new", Lines: 1},
	)})
	h.srv.take()
	h.press("d")
	if got := h.srv.last(t, protocol.TypeUnpin); got.Tab != "a" || got.Pin != "p1" {
		t.Errorf("unpinned %q of %q, want p1 of a", got.Pin, got.Tab)
	}
}

// The list is one tab's: it closes when the window leaves that tab.
func TestPinsCloseWhenTheirTabGoes(t *testing.T) {
	h := pinsHarness(t)
	tabs := slices.Clone(threeTabs[1:])
	tabs[0].Pins = []protocol.PinInfo{{ID: "q1", First: "b pin", Lines: 1}}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	if h.m.pins != nil || h.m.mode == modePins {
		t.Errorf("the list still shows, mode %v on %q", h.m.mode, h.m.focused)
	}
}

// A float is in front, so the pins of the session behind it don't open over it.
func TestPinsDoesNothingOverAFloat(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 32)
	openFloat(t, h)
	h.m.do(keys.Pins)
	if h.m.pins != nil || h.m.mode == modePins {
		t.Error("pins opened over the float")
	}
}
