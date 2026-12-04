package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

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

func TestPinFromFloatGoesToOwner(t *testing.T) {
	h := start(t, testSettings(t), 120, 32, threeTabs)
	openFloat(t, h)
	h.server(screenOf("a", 29, map[int]string{0: "main-line"}))
	h.server(screenOf("fa", 21, map[int]string{0: "float-line"}))
	h.press("ctrl+x")
	h.srv.take()
	h.press("p", "p")
	h.wantPin("a", "float-line")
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
