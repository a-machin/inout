package app

import (
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// named is the server moving the window to tab id.
func named(h *harness, id string) {
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: id, Focused: id})
}

// The session A was on ends as they reopen a closed tab, so the server names
// the one next to it first. What they type waits for the reopened one.
func TestAReopenedTabIsTheOneAsked(t *testing.T) {
	for _, old := range []bool{false, true} {
		h := columnWindow(t, BlockTerminal)
		h.srv.old, h.srv.silent = old, true
		h.press("ctrl+shift+t")
		ask := h.srv.last(t, protocol.TypeReopen).ID
		typeText(h, "ls")
		named(h, "b2")
		typeText(h, " -l")
		if to := typedFor(h.srv.take()); len(to) != 0 {
			t.Fatalf("old %v: at the next session, %v was sent", old, to)
		}
		newTabCame(h)
		if !old {
			h.server(protocol.Message{Type: protocol.TypeNew, ID: ask, Tab: "new"})
		}
		named(h, "new")
		if to := typedFor(h.srv.take()); len(to) != 1 || to["new"] != "ls -l" {
			t.Errorf("old %v: what was typed went to %v, want ls -l to new", old, to)
		}
	}
}

// Its conversation is open already: the server names that tab.
func TestAReopenedTabThatIsOpenAlready(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+shift+t")
	typeText(h, "ls")
	h.server(protocol.Message{Type: protocol.TypeNew, ID: h.srv.last(t, protocol.TypeReopen).ID, Tab: "b3"})
	// What the server says with it may come before the screen does.
	h.server(protocol.Message{Type: protocol.TypeToast, Name: "InOut", Text: "its folder has gone"})
	named(h, "b3")
	if to := typedFor(h.srv.take()); len(to) != 1 || to["b3"] != "ls" {
		t.Errorf("what was typed went to %v, want ls to b3", to)
	}
}

// A reopened tab that ends at once leaves the keys working, once A pauses.
func TestAReopenedTabThatEndsAtOnce(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+shift+t")
	typeText(h, "lost")
	h.server(protocol.Message{Type: protocol.TypeNew, ID: h.srv.last(t, protocol.TypeReopen).ID, Tab: "gone"})
	if h.m.notice != reopenedEnded+". "+typeAgain {
		t.Errorf("it says %q", h.m.notice)
	}
	h.stillTyping()
	typeText(h, "kept")
	if to := typedFor(h.srv.take()); len(to) != 1 || to["b1"] != "kept" {
		t.Errorf("what was typed went to %v, want only kept, to b1", to)
	}
}

// A forum on its way isn't the session named before it, nor another
// project's forum.
func TestAForumIsTheOneAsked(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+b", "f")
	typeText(h, "jj")
	named(h, "b2")
	named(h, "fa")
	typeText(h, "k")
	if to := typedFor(h.srv.take()); len(to) != 0 {
		t.Fatalf("before the forum came, %v was sent", to)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pb",
		Tabs: append(finished(), protocol.TabInfo{ID: "fb", Kind: "forum", ProjectID: "pb"})})
	named(h, "fb")
	if to := typedFor(h.srv.take()); len(to) != 1 || to["fb"] != "jjk" {
		t.Errorf("what was typed went to %v, want jjk to fb", to)
	}
}
