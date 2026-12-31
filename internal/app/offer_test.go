package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

const offerPath = "/home/me/inout/docs/plan.md"

func offerMsg(id string) protocol.Message {
	return protocol.Message{Type: protocol.TypeOffer, Tab: "b", ID: id, Path: offerPath, Line: 12}
}

// pick is the pick the window sent last.
func picked(t *testing.T, h *harness) protocol.Message {
	t.Helper()
	return h.srv.last(t, protocol.TypePick)
}

func TestOfferShowsThePopup(t *testing.T) {
	h, _ := noteHarness(t)
	h.server(offerMsg("o1"))
	p := h.plain()
	for _, want := range []string{"Claude wants you to look at", offerPath, "v  View", "e  Edit", "y  Copy full path", "n  Don't open"} {
		if !strings.Contains(p, want) {
			t.Fatalf("the pop-up has no %q:\n%s", want, p)
		}
	}
	// Centred over the tab area.
	x, y := at(t, h, offerPath)
	ox, oy := h.m.tabOrigin()
	tabW, tabH := h.m.tabArea()
	if x < ox+tabW/2-40 || x > ox+tabW/2 || y < oy+tabH/2-5 || y > oy+tabH/2+2 {
		t.Fatalf("the path is at %d,%d: want it near the middle of the tab area (%d,%d %dx%d)", x, y, ox, oy, tabW, tabH)
	}
}

// Text from Claude is shown on one line, control characters gone.
func TestOfferPathIsOneLine(t *testing.T) {
	h, _ := noteHarness(t)
	h.server(protocol.Message{Type: protocol.TypeOffer, Tab: "b", ID: "o1", Path: "/tmp/a\nb\x1b[31m.md"})
	if p := h.plain(); !strings.Contains(p, "/tmp/a b[31m.md") {
		t.Fatalf("the path isn't shown on one line:\n%s", p)
	}
}

// Keys in the first 400 ms do nothing, so typing in the tab doesn't pick one.
func TestOfferKeysWaitFor400ms(t *testing.T) {
	h, now := noteHarness(t)
	h.server(offerMsg("o1"))
	h.srv.take()
	*now = now.Add(399 * time.Millisecond)
	h.press("v", "n", "esc")
	h.srv.none(t, protocol.TypePick)
	h.srv.none(t, protocol.TypeKey)
	if !strings.Contains(h.plain(), "Don't open") {
		t.Fatal("a key in the first 400 ms closed the pop-up")
	}
	*now = now.Add(offerArm) // from the last of them
	h.press("v")
	if p := picked(t, h); p.Tab != "b" || p.ID != "o1" || p.Choice != "view" || p.Text != "" {
		t.Fatalf("pick %+v", p)
	}
	if strings.Contains(h.plain(), "Don't open") {
		t.Fatal("the pop-up is still up after a pick")
	}
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "j" {
		t.Fatal("after a pick keys go to the tab again")
	}
}

func TestOfferCopyWritesThePath(t *testing.T) {
	h, now := noteHarness(t)
	h.server(offerMsg("o1"))
	*now = now.Add(time.Second)
	h.press("y")
	if p := picked(t, h); p.Choice != "copy" {
		t.Fatalf("pick %+v", p)
	}
	if !slices.Equal(h.copied, []string{offerPath}) {
		t.Fatalf("copied %q", h.copied)
	}
}

func TestOfferEscIsDontOpen(t *testing.T) {
	h, now := noteHarness(t)
	h.server(offerMsg("o1"))
	*now = now.Add(time.Second)
	h.press("esc")
	if p := picked(t, h); p.Choice != "no" {
		t.Fatalf("pick %+v", p)
	}
}

// Another window's pick closes the pop-up here.
func TestOfferClosedByAnotherWindowsPick(t *testing.T) {
	h, _ := noteHarness(t)
	h.server(offerMsg("o1"))
	h.server(offerMsg("o2"))
	h.server(protocol.Message{Type: protocol.TypePick, Tab: "b", ID: "o1", Choice: "copy"})
	if p := h.plain(); !strings.Contains(p, "Don't open") {
		t.Fatalf("the second offer should show now:\n%s", p)
	}
	h.server(protocol.Message{Type: protocol.TypePick, Tab: "b", ID: "o2", Choice: "no"})
	if p := h.plain(); strings.Contains(p, "Don't open") {
		t.Fatalf("another window's picks left a pop-up up:\n%s", p)
	}
	h.srv.none(t, protocol.TypePick)
}

// The same offer sent again (the window came back to the tab) shows once.
func TestOfferSentTwiceShowsOnce(t *testing.T) {
	h, now := noteHarness(t)
	h.server(offerMsg("o1"))
	h.server(offerMsg("o1"))
	*now = now.Add(time.Second)
	h.press("n")
	if strings.Contains(h.plain(), "Don't open") {
		t.Fatal("the offer showed twice")
	}
}

// An offer for another tab waits: the server offers it again on arrival.
func TestOfferForAnotherTabDoesntShow(t *testing.T) {
	h, _ := noteHarness(t)
	h.server(protocol.Message{Type: protocol.TypeOffer, Tab: "a", ID: "o1", Path: offerPath})
	if strings.Contains(h.plain(), "Don't open") {
		t.Fatal("an offer from tab a shows over tab b")
	}
}

// The screen behind the pop-up is dimmed; the strip isn't.
func TestOfferDimsTheScreenBehind(t *testing.T) {
	h, _ := noteHarness(t)
	before := screenOfView(h)
	h.server(offerMsg("o1"))
	after := screenOfView(h)
	ox, oy := h.m.tabOrigin()
	for _, c := range []struct {
		what string
		x, y int
	}{{"the bar", 3, 1}, {"the tab's first row", ox, oy}, {"the green mark", ox, oy + 4}} {
		was := before.CellAt(c.x, c.y)
		now := after.CellAt(c.x, c.y)
		if was.Content != now.Content {
			t.Fatalf("%s changed from %q to %q", c.what, was.Content, now.Content)
		}
		if sameColour(was.Style.Fg, now.Style.Fg) {
			t.Errorf("%s at %d,%d isn't dimmed: %v", c.what, c.x, c.y, now.Style.Fg)
		}
	}
	x, y := at(t, h, "Don't open")
	wantCell(t, after, "the pop-up's label", x, y, theme.Default().Text, nil)
}

// A close confirmation draws over a dimmed screen, its box undimmed.
func TestConfirmDrawsOverADimmedScreen(t *testing.T) {
	h, _ := noteHarness(t)
	before := screenOfView(h)
	h.press("ctrl+b", "x")
	if !strings.Contains(h.plain(), "Close stage 1 plan?") {
		t.Fatalf("no confirmation:\n%s", h.plain())
	}
	after := screenOfView(h)
	ox, oy := h.m.tabOrigin()
	for _, c := range []struct {
		what string
		x, y int
	}{{"the bar", 3, 1}, {"the tab's first row", ox, oy}} {
		if sameColour(before.CellAt(c.x, c.y).Style.Fg, after.CellAt(c.x, c.y).Style.Fg) {
			t.Errorf("%s isn't dimmed", c.what)
		}
	}
	x, y := at(t, h, "Close stage 1 plan?")
	wantCell(t, after, "the title", x, y, theme.Default().Focus, nil)
}

// The key popup never dims what's under it.
func TestKeyPopupDoesntDim(t *testing.T) {
	h, _ := noteHarness(t)
	before := screenOfView(h)
	h.press("ctrl+b")
	after := screenOfView(h)
	ox, oy := h.m.tabOrigin()
	if !sameColour(before.CellAt(ox, oy).Style.Fg, after.CellAt(ox, oy).Style.Fg) {
		t.Error("the key popup dimmed the tab")
	}
}
