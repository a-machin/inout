package app

// These tests are about A being in the middle of typing when something else
// moves the window or takes away what they type in (typing.go).

import (
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// rests has A leave the keys alone for long enough that they work again.
func (h *harness) rests() { h.m.stoppedAt = h.m.stoppedAt.Add(-typingPause) }

// stillTyping has A type on, though what they typed in has gone: it goes
// nowhere, and the bottom bar still says what happened. Then they pause.
func (h *harness) stillTyping() {
	h.t.Helper()
	h.srv.take()
	says, in := h.m.notice, h.m.focused
	typeText(h, "xno")
	h.update(tea.PasteMsg{Content: "no"})
	sent := h.srv.take()
	if to := typedFor(sent); len(to) != 0 || slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeClose }) {
		h.t.Fatalf("typed straight after, %v was sent", sent)
	}
	if says == "" || h.m.notice != says || h.m.focused != in || h.m.OpenFloatNow() != nil || h.m.mode != modeTab {
		h.t.Fatalf("typed straight after: it says %q, then %q, on %s", says, h.m.notice, h.m.focused)
	}
	h.rests()
}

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

// listOf has the server list the column window's tabs less gone, with more.
func listOf(h *harness, gone string, more ...protocol.TabInfo) {
	tabs := slices.DeleteFunc(finished(), func(t protocol.TabInfo) bool { return t.ID == gone })
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pb", Tabs: append(tabs, more...)})
}

// A new shell is listed, gone to and ends: the window is back on the session
// A asked from, with the keys in the block they asked from. The server may
// have named the next session before it heard.
func TestANewShellThatEndsOnceItsHere(t *testing.T) {
	mine := protocol.TabInfo{ID: "new", Name: "zsh", Kind: "shell", ProjectID: "pb"}
	for _, b := range []BlockID{BlockProjects, BlockList, BlockTerminal} {
		for _, typed := range []bool{true, false} {
			t.Run(blockNames[b], func(t *testing.T) {
				h := columnWindow(t, b)
				h.press("ctrl+t")
				if typed {
					typeText(h, "lo")
				}
				listOf(h, "", mine)
				if h.m.focused != "new" {
					t.Fatalf("on %s", h.m.focused)
				}
				if typed {
					typeText(h, "st")
				}
				listOf(h, "new")
				if h.m.focused != "b1" || h.m.notice != newTabEnded {
					t.Fatalf("on %s, it says %q", h.m.focused, h.m.notice)
				}
				wantFocus(t, h, b, "once it's gone")
				h.stillTyping()
			})
		}
	}
}

// Enter, ctrl+d and closing it are A ending the new shell themselves: the
// next session, as for any other, and the keys work at once.
func TestANewShellAEndsThemselves(t *testing.T) {
	mine := protocol.TabInfo{ID: "new", Name: "zsh", Kind: "shell", ProjectID: "pb"}
	for how, end := range map[string]func(h *harness){
		"enter":     func(h *harness) { typeText(h, "exit"); h.press("enter") },
		"ctrl+d":    func(h *harness) { h.press("ctrl+d") },
		"its close": func(h *harness) { typeText(h, "ls"); h.press("ctrl+b", "x") },
	} {
		h := columnWindow(t, BlockTerminal)
		h.press("ctrl+t")
		tabs := finished()
		at := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == "b1" })
		h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pb", Tabs: slices.Insert(tabs, at+1, mine)})
		end(h)
		listOf(h, "new")
		if h.m.focused == "b1" || h.m.notice != "" {
			t.Errorf("%s: on %s, it says %q", how, h.m.focused, h.m.notice)
		}
		wantKeyTo(t, h, how, h.m.focused)
	}
}

// What A types in goes away by itself, and the rest of it goes nowhere.
func TestWhatATypesInGoesAway(t *testing.T) {
	shell := protocol.TabInfo{ID: "fs", Name: "zsh", Kind: "shell", FloatOf: "h"}
	shell2 := protocol.TabInfo{ID: "fs2", Name: "zsh", Kind: "shell", FloatOf: "h", Order: 2}
	for name, c := range map[string]struct {
		open, gone func(h *harness)
		says       string
	}{
		"a session": {func(h *harness) {}, func(h *harness) { listOf(h, "b1") }, "beta one has ended"},
		"the main harness": {func(h *harness) { floatsTypedIn["the harness"].open(h) },
			func(h *harness) { listOf(h, "h") }, "The harness closed: its program ended"},
		"a floating shell": {func(h *harness) { listOf(h, "", shell); h.press(`ctrl+\`) },
			func(h *harness) { listOf(h, "") }, "The floating space closed: its program ended"},
		"a first floating shell": {func(h *harness) { h.press(`ctrl+\`); listOf(h, "", shell) },
			func(h *harness) { listOf(h, "") }, newTabEnded},
		"a floating shell refused": {func(h *harness) { h.press(`ctrl+\`) }, func(h *harness) {
			h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(h.t, protocol.TypeNew).ID, Text: "no room"})
		}, "no room"},
		"a session left by a goto": {func(h *harness) {}, func(h *harness) { land(h, "b3") }, "The window went to beta three"},
	} {
		t.Run(name, func(t *testing.T) {
			h := columnWindow(t, BlockTerminal)
			c.open(h)
			typeText(h, "a")
			c.gone(h)
			if h.m.notice != c.says {
				t.Errorf("it says %q, want %q", h.m.notice, c.says)
			}
			// The server's word on a key that was on its way when it went.
			h.server(protocol.Message{Type: protocol.TypeError, Text: "no such tab"})
			if h.m.notice != c.says {
				t.Errorf("then it says %q, want %q", h.m.notice, c.says)
			}
			h.stillTyping()
			wantKeyTo(t, h, "after a pause", h.m.focused)
		})
	}
	// Another floating shell shows in its place: not that one's either.
	h := columnWindow(t, BlockTerminal)
	listOf(h, "", shell, shell2)
	h.press(`ctrl+\`)
	typeText(h, "a")
	on := h.m.termID()
	gone := []protocol.TabInfo{shell2}
	if on == "fs2" {
		gone[0] = shell
	}
	listOf(h, "", gone...)
	wantKeyTo(t, h, "another shows", "")
	h.rests()
	wantKeyTo(t, h, "after a pause", gone[0].ID)
}

// A project's last session ends with its notes up: what A types on goes
// nowhere, not to the session in another project the window goes to.
func TestTheNotesCloseWithTheLastSession(t *testing.T) {
	h := notesWindow(t, "b1")
	openNotesFloat(t, h, "b1")
	typeText(h, "milk")
	h.srv.take()
	tabs := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ProjectID == "pb" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pa"})
	land(h, "a1")
	h.stillTyping()
	wantKeyTo(t, h, "after a pause", "a1")
}

// With A not typing, a session that ends leaves the keys as they are.
func TestASessionEndsWithANotTyping(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	typeText(h, "a")
	step(typingFor)
	listOf(h, "b1")
	wantKeyTo(t, h, "at once", h.m.focused)
}
