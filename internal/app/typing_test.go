package app

// These tests are about A being in the middle of typing when something else
// moves the window or takes away what they type in (typing.go).

import (
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// midTypingIn are the floats a goto mustn't close mid-sentence, and where
// what's typed goes: a tab, or "" for InOut's own box.
var midTypingIn = map[string]struct {
	open func(h *harness)
	tab  string
}{
	"the harness":        floatsTypedIn["the harness"],
	"the floating space": floatsTypedIn["the floating space"],
	"the notes":          {typingPlaces["the notes"], "nt"},
	"the move picker":    {typingPlaces["the move picker"], ""},
}

// An agent's goto changes the tab under a float A is typing in, in the same
// project or another, and the rest of the sentence goes where it was going.
func TestAGotoMidSentenceLeavesTheFloat(t *testing.T) {
	for in, f := range midTypingIn {
		for _, to := range []string{"a2", "b3"} {
			t.Run(in+" to "+to, func(t *testing.T) {
				h := waitWindow(t)
				step := h.clock()
				f.open(h)
				up := h.m.OpenFloatNow()
				h.srv.take()
				typeText(h, "al")
				step(typingFor - time.Second)
				if to == "b3" {
					h.inProject("pb")
				}
				land(h, to)
				if h.m.OpenFloatNow() != up {
					t.Fatalf("%v is up, want %s", h.m.OpenFloatNow(), in)
				}
				typeText(h, "pha")
				sent := typedFor(h.srv.take())
				if f.tab == "" {
					sent[""] = typedIn(h.m)
				}
				if len(sent) != 1 || sent[f.tab] != "alpha" {
					t.Fatalf("what was typed went to %v, want alpha to %q", sent, f.tab)
				}
				if h.m.focused != to {
					t.Fatalf("%s is under it, want %s", h.m.focused, to)
				}
				h.m.CloseFloat()
				if h.m.focused != to || h.m.nothingOpen() {
					t.Fatalf("closing it goes to %s", h.m.focused)
				}
				if f.tab != "" { // the move picker goes back to column 2
					wantKeyTo(t, h, "once it's closed", to)
				}
			})
		}
	}
}

// With A not typing in it a goto closes it, and so does A's own move however
// lately they typed.
func TestAMoveClosesAFloatAIsntTypingIn(t *testing.T) {
	for in, f := range midTypingIn {
		for how, move := range map[string]func(h *harness, step func(time.Duration)){
			"a goto later":     func(h *harness, step func(time.Duration)) { step(typingFor); land(h, "a2") },
			"A's own, at once": func(h *harness, step func(time.Duration)) { h.m.focusAsInput("a2") },
		} {
			h := waitWindow(t)
			step := h.clock()
			f.open(h)
			typeText(h, "al")
			move(h, step)
			if up := h.m.OpenFloatNow(); up != nil || h.m.focused != "a2" {
				t.Errorf("%s, %s: %v is up over %s, want nothing over a2", in, how, up, h.m.focused)
			}
		}
	}
}

// A new project A asked for is ready while they type in the main harness: it
// stays, and what they typed for the new one goes to the new one.
func TestANewProjectLeavesTheHarnessTypedIn(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.Focus(BlockProjects)
	h.press("n")
	h.typed("Billing")
	h.press("enter")
	ask := h.srv.last(t, protocol.TypeNewProject)
	h.typed("for it")
	h.m.OpenHarness("")
	answerHarness(h, h.srv.last(t, protocol.TypeHarness), h.m.topHarnessID())
	up := h.m.OpenFloatNow()
	h.srv.take()
	h.typed("al")
	projects := append(s01Projects(), protocol.ProjectInfo{ID: "bx", Name: ask.Name, Main: "bm"})
	tabs := append(s01Tabs(), protocol.TabInfo{ID: "bm", Name: "main", Key: "main", Kind: "claude", ProjectID: "bx"})
	h.tabs(projects, tabs, "5j1")
	h.server(protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: "bm"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "bm", Focused: "bm"})
	h.tabs(projects, tabs, "bm")
	h.typed("pha")
	if h.m.OpenFloatNow() != up {
		t.Fatalf("%v is up, want the main harness", h.m.OpenFloatNow())
	}
	to := typedFor(h.srv.take())
	if len(to) != 2 || to[h.m.topHarnessID()] != "alpha" || to["bm"] != "for it" {
		t.Fatalf("what was typed went to %v", to)
	}
}

// A new tab that comes while A types in a harness they've opened since opens
// under it, and gets what was typed for it before.
func TestANewTabLeavesTheHarnessTypedIn(t *testing.T) {
	h := waitWindow(t)
	h.press("ctrl+t")
	typeText(h, "ls")
	floatsTypedIn["the harness"].open(h)
	typeText(h, "al")
	bring(h, overlayOf("ov", "a1"), tallyPanelTab, protocol.TabInfo{ID: "n1", Name: "zsh", Kind: "shell", ProjectID: "pa"})
	typeText(h, "pha")
	if to := typedFor(h.srv.take()); len(to) != 2 || to["h"] != "alpha" || to["n1"] != "ls" {
		t.Fatalf("what was typed went to %v", to)
	}
	wantHarness(t, h, "once the tab came", "harness:main")
}
