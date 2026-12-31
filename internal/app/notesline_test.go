package app

import (
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A line of the notes typed into the session behind them closes the float,
// though the notes are half typed, and the next key is the session's.
func TestTheNotesFloatClosesOntoTheLine(t *testing.T) {
	open := func(t *testing.T) *harness {
		h := waitWindow(t)
		h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pa", Tabs: append(slices.Clone(listTabs), notesTabOf("nt", "pa"))})
		h.m.OpenScope(ProjectFloat, "notes")
		typeText(h, "do it")
		h.srv.take()
		return h
	}
	h := open(t)
	h.server(protocol.Message{Type: protocol.TypeUncover, Tab: h.m.focused, Input: true})
	if up := h.m.OpenFloatNow(); up != nil || h.m.shell.focus != BlockTerminal {
		t.Fatalf("%v is up, the keys in %v", up, h.m.shell.focus)
	}
	typeText(h, "!")
	if to := typedFor(h.srv.take()); len(to) != 1 || to[h.m.focused] != "!" {
		t.Errorf("typed into %v, want %s", to, h.m.focused)
	}

	h = open(t) // the window has gone on since: it stays
	h.server(protocol.Message{Type: protocol.TypeUncover, Tab: "elsewhere", Input: true})
	if h.m.OpenFloatNow() == nil {
		t.Error("the float closed over another session")
	}

	h = open(t) // the user has the palette up by now: it stays, and so does what's typed there
	h.press("ctrl+alt+p")
	up := h.m.OpenFloatNow()
	h.server(protocol.Message{Type: protocol.TypeUncover, Tab: h.m.focused, Input: true})
	if h.m.OpenFloatNow() != up {
		t.Error("the palette closed")
	}
}
