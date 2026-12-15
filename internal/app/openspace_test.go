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
