package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// copyMenuHarness is the menu open on tab b, a Claude, with nothing said yet of its
// last answer and link.
func copyMenuHarness(t *testing.T, w, hi int) *harness {
	t.Helper()
	tabs := slices.Clone(lookTabs)
	for i := range tabs {
		if tabs[i].ID == "b" {
			tabs[i].Branch, tabs[i].Cwd = "oven-timer", "/tmp/bakery/oven"
		}
	}
	h := start(t, testSettings(t), w, hi, tabs)
	h.press("ctrl+b", "2")
	h.showRows("b", "⏺ The oven is hot.")
	h.press("ctrl+b", "k")
	return h
}

// toCopy answers the window's ask.
func (h *harness) toCopy(answer, link string) {
	h.t.Helper()
	ask := h.srv.last(h.t, protocol.TypeToCopy)
	h.server(protocol.Message{Type: protocol.TypeToCopy, ID: ask.ID, Tab: ask.Tab, Text: answer, Link: link})
}

func TestTheCopyMenuCopiesEach(t *testing.T) {
	for key, want := range map[string]string{
		"a": "The oven is hot.\n\nPut the loaf in.", "b": "oven-timer", "f": "/tmp/bakery/oven", "l": "https://example.com/loaf",
	} {
		h := copyMenuHarness(t, 120, 30)
		h.toCopy("The oven is hot.\n\nPut the loaf in.", "https://example.com/loaf")
		p := h.plain()
		for _, says := range []string{"a  Last answer  The oven is hot.", "b  Branch       oven-timer", "f  Folder       /tmp/bakery/oven", "l  Last link    https://example.com/loaf"} {
			if !strings.Contains(p, says) {
				t.Fatalf("no %q:\n%s", says, p)
			}
		}
		h.srv.take()
		h.press(key)
		h.wantCopied(want)
		h.wantNothingTyped()
		if h.m.mode != modeTab || strings.Contains(h.plain(), "Last answer") {
			t.Errorf("%s left the menu up:\n%s", key, h.plain())
		}
	}
}

// What a and l copy comes from the server, and a key pressed before it does is
// done once it has.
func TestTheCopyMenuWaitsForItsAnswer(t *testing.T) {
	h := copyMenuHarness(t, 120, 30)
	h.press("a")
	if h.m.mode != modeCopyMenu {
		t.Fatalf("it's gone:\n%s", h.plain())
	}
	h.server(protocol.Message{Type: protocol.TypeToCopy, ID: "another", Tab: "b", Text: "Not this."})
	h.toCopy("The oven is hot.", "")
	h.wantCopied("The oven is hot.")
	if h.m.mode != modeTab || !strings.Contains(h.plain(), "Copied the last answer") {
		t.Errorf("mode %v:\n%s", h.m.mode, h.plain())
	}
	h.srv.take()
	h.press("x")
	if got := h.pasted(); len(got) != 1 {
		t.Errorf("what's typed next is held: %q", got)
	}
}

// A server that won't say leaves nothing to wait for.
func TestTheCopyMenuIsRefused(t *testing.T) {
	h := copyMenuHarness(t, 120, 30)
	h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(t, protocol.TypeToCopy).ID, Text: "no"})
	h.press("a")
	if !strings.Contains(h.plain(), "There's no answer here to copy") {
		t.Errorf("it still waits:\n%s", h.plain())
	}
}

func TestTheCopyMenuSaysWhatIsMissing(t *testing.T) {
	h := copyMenuHarness(t, 120, 30)
	h.toCopy("", "")
	h.press("l")
	if h.m.mode != modeCopyMenu || !strings.Contains(h.plain(), "There's no link here to copy") {
		t.Errorf("a missing link:\n%s", h.plain())
	}
	h.press("a")
	if !strings.Contains(h.plain(), "There's no answer here to copy") {
		t.Errorf("a missing answer:\n%s", h.plain())
	}
	h.press("esc")
	if h.m.mode != modeTab {
		t.Error("esc left it up")
	}
}

// It works by the arrows and by the mouse alone, and its own key closes it.
func TestTheCopyMenuByArrowsAndMouse(t *testing.T) {
	h := copyMenuHarness(t, 120, 30)
	h.toCopy("Hot.", "https://example.com/loaf")
	h.press("down", "enter")
	h.wantCopied("oven-timer")

	h.press("ctrl+b", "k")
	x, y := h.m.centred(h.m.copyMenuBox())
	h.clicked(x+4, y+3)
	h.wantCopied("/tmp/bakery/oven")

	h.press("ctrl+b", "k")
	h.clicked(1, 1)
	if h.m.mode != modeTab {
		t.Error("a click outside left it up")
	}
	h.press("ctrl+b", "k", "ctrl+b", "f")
	h.wantNothingTyped()
	if h.m.mode != modeCopyMenu {
		t.Error("a key of the window's was taken as the menu's f")
	}
	h.press("ctrl+b", "k")
	if h.m.mode != modeTab {
		t.Error("its own key left it up")
	}
}

// Another tab's things are never copied for this one's.
func TestTheCopyMenuGoesWithItsTab(t *testing.T) {
	h := copyMenuHarness(t, 120, 30)
	h.m.goTo("a")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: h.m.allTabs})
	if h.m.mode == modeCopyMenu || h.m.copyMenu != nil {
		t.Error("it stayed up over another tab")
	}
}

func TestTheCopyMenuLook(t *testing.T) {
	h := copyMenuHarness(t, 120, 30)
	h.toCopy("The oven is hot.\n\nPut the loaf in.", "https://example.com/recipes/a-long-one/with/a/lot/of/steps/in/it/to/read")
	golden(t, h, "copymenu")
	small := copyMenuHarness(t, 42, 8)
	small.toCopy("The oven is hot, so put the loaf in now.", "")
	golden(t, small, "copymenu-small")
}
