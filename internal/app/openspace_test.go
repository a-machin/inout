package app

import (
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A program in the tab asks for a space: the window opens it over the tab
// as if A had asked, and shows it.
func TestOpenSpaceFromTheServer(t *testing.T) {
	h := startTally(t, notesInfo)
	h.focusTab("a")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeOpenSpace, Tab: "a", Space: "x.notes"})
	var asked protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNew {
			asked = m
		}
	}
	if asked.FloatOf != "a" || asked.Space != "x.notes" {
		t.Fatalf("new %+v, want one for a's x.notes", asked)
	}
	if h.m.openSpaceFloat() == nil {
		t.Fatal("the space didn't show")
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(notesOf("fx", "a", 3))})
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "fx" {
		t.Fatalf("show %+v, want fx", show)
	}

	// Asked again while it shows: it stays open, never toggled closed.
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeOpenSpace, Tab: "a", Space: "x.notes"})
	if spaceUp(h) != "fx" {
		t.Fatalf("showing %q, want fx still", spaceUp(h))
	}
	h.srv.none(t, protocol.TypeNew)

	// Hidden but open: asking shows it, without a second one.
	h.m.CloseFloat()
	h.m.syncShow()
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeOpenSpace, Tab: "a", Space: "x.notes"})
	if spaceUp(h) != "fx" {
		t.Fatalf("showing %q, want fx", spaceUp(h))
	}
	h.srv.none(t, protocol.TypeNew)
}

// A tab the window isn't on, or a space it doesn't know, is ignored.
func TestOpenSpaceIgnoredElsewhere(t *testing.T) {
	h := startTally(t, notesInfo)
	h.focusTab("a")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeOpenSpace, Tab: "b", Space: "x.notes"})
	h.server(protocol.Message{Type: protocol.TypeOpenSpace, Tab: "a", Space: "x.nothing"})
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatal("a space showed")
	}
	h.srv.none(t, protocol.TypeNew)
}

// A space asked for closes the window's own float first, so only one is up,
// and has the keys, wherever they went before. One that isn't opened here
// closes nothing.
func TestOpenSpaceClosesTheFloat(t *testing.T) {
	h := startTally(t, notesInfo)
	h.focusTab("a")
	f := &testFloat{name: "f"}
	h.m.OpenFloat(f)
	h.server(protocol.Message{Type: protocol.TypeOpenSpace, Tab: "b", Space: "x.notes"})
	if h.m.OpenFloatNow() != f {
		t.Fatal("a space for another tab closed the float")
	}
	h.m.shell.back = BlockList
	h.server(protocol.Message{Type: protocol.TypeOpenSpace, Tab: "a", Space: "x.notes"})
	if h.m.openSpaceFloat() == nil || f.closed != 1 {
		t.Fatalf("float %v (f closed %d), want the space", h.m.OpenFloatNow(), f.closed)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(notesOf("fx", "a", 3))})
	wantKeysTo(t, h, "fx", "a space opening")
}

// A program asks for its space while A types in the palette: the palette
// keeps the keys, and the space opens once it closes. On another tab by
// then, it waits for its own.
func TestOpenSpaceWaitsWhileATypes(t *testing.T) {
	ask := protocol.Message{Type: protocol.TypeOpenSpace, Tab: "a1", Space: "decisions.overlay"}
	h := spaceWindow(t, "a1")
	h.press("ctrl+alt+p")
	typeText(h, "al")
	h.server(ask)
	typeText(h, "pha")
	if !h.m.paletteUp() || typedIn(h.m) != "alpha" {
		t.Fatalf("palette up %v with %q typed, want it up with alpha", h.m.paletteUp(), typedIn(h.m))
	}
	h.srv.none(t, protocol.TypeNew)
	closeTyping(t, h)
	if f := h.m.openSpaceFloat(); f == nil || f.owner != "a1" {
		t.Fatalf("%+v is open, want a1's space", h.m.OpenFloatNow())
	}
	if m := h.srv.last(t, protocol.TypeNew); m.FloatOf != "a1" || m.Space != "decisions.overlay" {
		t.Fatalf("asked for %+v, want a1's space", m)
	}

	h = spaceWindow(t, "a1")
	h.press("ctrl+alt+p")
	h.server(ask)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a2", Focused: "a2"})
	closeTyping(t, h)
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s opened over a2", f.Name())
	}
	h.m.focusAsInput("a1")
	h.update(nil)
	if h.m.openSpaceFloat() == nil {
		t.Fatal("the space didn't open back on a1")
	}
}
