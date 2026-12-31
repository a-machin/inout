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
	says, in, up := h.m.notice, h.m.focused, h.m.OpenFloatNow()
	typeText(h, "xno")
	h.update(tea.PasteMsg{Content: "no"})
	sent := h.srv.take()
	if to := typedFor(sent); len(to) != 0 || slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeClose }) {
		h.t.Fatalf("typed straight after, %v was sent", sent)
	}
	if says == "" || h.m.notice != says || h.m.focused != in || h.m.OpenFloatNow() != up || h.m.mode != modeTab {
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
	"a shell in a float": floatsTypedIn["a shell in a float"],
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
			"a goto later": func(h *harness, step func(time.Duration)) {
				h.m.halfTyped = nil
				step(typingFor)
				land(h, "a2")
			}, // sent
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
	h.m.OpenScope(GlobalFloat, "harness")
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
	wantHarness(t, h, "once the tab came", "global-float")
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
				if h.m.focused != "b1" || h.m.notice != newTabEnded+". "+typeAgain {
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
	shell := protocol.TabInfo{ID: "fs", Name: "zsh", Kind: "shell", FloatShell: true}
	shell2 := protocol.TabInfo{ID: "fs2", Name: "zsh", Kind: "shell", FloatShell: true, Order: 2}
	for name, c := range map[string]struct {
		open, gone func(h *harness)
		says       string
	}{
		"a session": {func(h *harness) {}, func(h *harness) { listOf(h, "b1") }, "beta one ended. " + typeAgain},
		"the main harness": {func(h *harness) { floatsTypedIn["the harness"].open(h) },
			func(h *harness) { listOf(h, "h") }, "The global float closed: its program ended. " + typeAgain},
		"a floating shell": {func(h *harness) { listOf(h, "", shell); h.shells() },
			func(h *harness) { listOf(h, "") }, "zsh ended. " + typeAgain},
		"a first floating shell": {func(h *harness) { h.shells(); listOf(h, "", shell) },
			func(h *harness) { listOf(h, "") }, newTabEnded + ". " + typeAgain},
		"a floating shell refused": {func(h *harness) { h.shells() }, func(h *harness) {
			h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(h.t, protocol.TypeNew).ID, Text: "no room"})
		}, "1 character not sent. no room. " + typeAgain},
		"a session left by a goto": {func(h *harness) {}, func(h *harness) { land(h, "b3") }, "The window went to beta three. " + typeAgain},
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
			to := h.m.focused
			if f := h.m.openScope(); f != nil { // a shell's float goes on to its harness
				to = "h"
				answerHarness(h, protocol.Message{ID: f.ask}, to)
			}
			wantKeyTo(t, h, "after a pause", to)
		})
	}
	// Another floating shell shows in its place: not that one's either.
	h := columnWindow(t, BlockTerminal)
	listOf(h, "", shell, shell2)
	h.shells()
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

// A float's key opens something new for A to type in, so it works while what
// they type is ignored, and ends that.
func TestFloatKeysWorkWhileTypingIsStopped(t *testing.T) {
	for _, k := range []string{`ctrl+\`, `ctrl+shift+\`} {
		h := columnWindow(t, BlockTerminal)
		h.m.stopTyping("It ended")
		h.press(k)
		if h.m.openScope() == nil || !h.m.stoppedAt.IsZero() {
			t.Errorf("%s: %v is open, typing stopped %v", k, h.m.OpenFloatNow(), !h.m.stoppedAt.IsZero())
		}
	}
}

// With A not typing, a session that ends leaves the keys as they are, but for
// the first moment (TestAKeyJustAfterTheWindowMoves).
func TestASessionEndsWithANotTyping(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	typeText(h, "a")
	step(typingFor)
	listOf(h, "b1")
	step(typingPause)
	wantKeyTo(t, h, "a second later", h.m.focused)
}

// endsA1 has session a1 end, with the overlay's tab and the panel's.
func endsA1(h *harness) {
	tabs := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == "a1" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pa", Tabs: append(tabs, tallyPanelTab)})
}

// The session under what A types in ends, or a new tab does: their box is
// still there, and has the rest.
func TestTheBoxATypesInStays(t *testing.T) {
	n1 := protocol.TabInfo{ID: "n1", Name: "zsh", Kind: "shell", ProjectID: "pa"}
	for _, in := range []string{"palette", "help", "search", "a project's new name", "a new project's name", "a text box on settings"} {
		for _, isNew := range []bool{false, true} {
			h := waitWindow(t)
			if isNew {
				h.press("ctrl+t")
				bring(h, overlayOf("ov", "a1"), tallyPanelTab, n1)
				if h.m.focused != "n1" {
					t.Fatalf("on %s", h.m.focused)
				}
			}
			typingPlaces[in](h)
			typeText(h, "al")
			if isNew {
				bring(h, overlayOf("ov", "a1"), tallyPanelTab)
			} else {
				endsA1(h)
			}
			h.srv.take()
			typeText(h, "p")
			h.update(tea.PasteMsg{Content: "ha"})
			if got := typedIn(h.m); got != "alpha" {
				t.Errorf("%s, a new tab %v: typed %q, want alpha; it says %q", in, isNew, got, h.m.notice)
			}
			if to := typedFor(h.srv.take()); len(to) != 0 {
				t.Errorf("%s, a new tab %v: keys went to %v", in, isNew, to)
			}
		}
	}
	// Help with no search in it: its keys still work.
	h := waitWindow(t)
	h.press("ctrl+shift+?")
	h.press("down")
	endsA1(h)
	if h.press("/"); h.m.help.search == nil {
		t.Error("help's keys are ignored")
	}
}

// A moves through column 2 as a new tab ends: its keys still work.
func TestANewTabEndsWithAInColumn2(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+t")
	listOf(h, "", protocol.TabInfo{ID: "new", Name: "zsh", Kind: "shell", ProjectID: "pb"})
	h.m.Focus(BlockList)
	listOf(h, "new")
	if !h.m.stoppedAt.IsZero() || h.m.notice != newTabEnded {
		t.Errorf("stopped %v, it says %q", !h.m.stoppedAt.IsZero(), h.m.notice)
	}
	wantFocus(t, h, BlockList, "once it's gone")
}

// InOut's own box goes by itself, and what A types on goes nowhere: not to
// the session under it, nor to column 2 as commands.
func TestTheBoxATypesInGoes(t *testing.T) {
	goTo := func(h *harness) { land(h, "a2") }
	otherProject := func(h *harness) { h.inProject("pb") }
	archived := func(h *harness) {
		projects := slices.Clone(listProjects)
		for i := range projects {
			projects[i].Archived = projects[i].ID == "pa"
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Projects: projects, Project: "pa", Tabs: listTabs})
	}
	input := func(h *harness) {
		h.server(protocol.Message{Type: protocol.TypeInput, Tab: "a1", ID: "i1", Title: "Note"})
	}
	ended := "alpha one ended. " + typeAgain
	went := "The window went to alpha two. " + typeAgain
	for name, c := range map[string]struct {
		open, gone func(h *harness)
		says       string
	}{
		"a session's name, it ends":         {typingPlaces["a session's new name"], endsA1, ended},
		"a session's name, another project": {typingPlaces["a session's new name"], otherProject, "The window went to Beta. " + typeAgain},
		"a tab's name, it ends":             {typingPlaces["a tab's new name"], endsA1, ended},
		"copy mode, its session ends":       {typingPlaces["copy mode's search"], endsA1, ended},
		"copy mode, a goto":                 {typingPlaces["copy mode's search"], goTo, went},
		"the move picker":                   {typingPlaces["the move picker"], endsA1, ended},
		"the move picker's name":            {typingPlaces["the move picker's new name"], endsA1, ended},
		"a project's name, archived":        {typingPlaces["a project's new name"], archived, "Alpha was archived. " + typeAgain},
		"a plugin's input, closed": {input, func(h *harness) {
			h.server(protocol.Message{Type: protocol.TypeInputClose, ID: "i1"})
		}, `"Note" closed. ` + typeAgain},
		"a plugin's input, a goto": {input, goTo, went},
	} {
		for _, typed := range []string{"", "al"} {
			if typed == "" && name[:8] == "a plugin" {
				continue // it came by itself, and A hasn't typed in it
			}
			t.Run(name+typed, func(t *testing.T) {
				h := waitWindow(t)
				c.open(h)
				typeText(h, typed)
				c.gone(h)
				if h.m.notice != c.says {
					t.Errorf("it says %q, want %q", h.m.notice, c.says)
				}
				h.stillTyping()
				if h.m.Focus(BlockTerminal); h.m.mode == modeTab {
					wantKeyTo(t, h, "after a pause", h.m.focused)
				}
			})
		}
	}
	// Left alone for a while first, the keys work a moment later.
	h := waitWindow(t)
	step := h.clock()
	typingPlaces["copy mode's search"](h)
	typeText(h, "al")
	step(typingFor)
	land(h, "a2")
	step(typingPause)
	wantKeyTo(t, h, "with A not typing", "a2")
}

// A plugin takes down its own space or panel as A types in it: the rest goes
// nowhere. After a key that ends things, A did it.
func TestAPluginHidesWhatATypesIn(t *testing.T) {
	noPanels := *panelsInfo()
	noPanels.Panels = nil
	for name, c := range map[string]struct {
		kind string
		gone protocol.Message
	}{
		"a space hidden":   {"space", pluginOpens["space"].gone},
		"a panel hidden":   {"panel", pluginOpens["panel"].gone},
		"a panel let go":   {"panel", protocol.Message{Type: protocol.TypePanel, Name: "tally", Open: true, Tab: "pt"}},
		"a panel's plugin": {"panel", protocol.Message{Type: protocol.TypePlugins, Plugins: &noPanels}},
	} {
		for _, last := range []string{"", "esc", "ctrl+c", "enter", "ctrl+d"} {
			h := waitWindow(t)
			h.server(pluginOpens[c.kind].open)
			up := h.m.OpenFloatNow()
			says := h.m.called(up) + " closed. " + typeAgain
			typeText(h, "al")
			if last != "" {
				h.press(last)
			}
			h.server(c.gone)
			if f := h.m.OpenFloatNow(); f != nil {
				t.Fatalf("%s: %s is up", name, f.Name())
			}
			if last != "" {
				wantKeyTo(t, h, name+" after "+last, "a1")
				continue
			}
			if h.m.notice != says {
				t.Errorf("%s: it says %q, want %q", name, h.m.notice, says)
			}
			h.stillTyping()
			wantKeyTo(t, h, name+" after a pause", "a1")
		}
	}
}

// Ctrl+c and esc are A ending it too, so the next session's keys work at
// once. A new tab still goes back to where they asked for it.
func TestAEndsItWithCtrlCOrEsc(t *testing.T) {
	for _, last := range []string{"ctrl+c", "esc"} {
		h := columnWindow(t, BlockTerminal)
		typeText(h, "al")
		h.press(last)
		listOf(h, "b1")
		wantKeyTo(t, h, last, h.m.focused)

		h = columnWindow(t, BlockTerminal)
		h.press("ctrl+t")
		listOf(h, "", protocol.TabInfo{ID: "new", Name: "zsh", Kind: "shell", ProjectID: "pb"})
		h.press(last)
		listOf(h, "new")
		if h.m.focused != "b1" || h.m.notice != newTabEnded {
			t.Errorf("%s in a new tab: on %s, it says %q", last, h.m.focused, h.m.notice)
		}
		wantKeyTo(t, h, last+" in a new tab", "b1")
	}
}

// Q in a plugin's float is A closing it, whether its plugin hides it or its
// program ends: what they type next reaches the session. Anywhere else q is
// a letter, and typing stops.
func TestQClosesAPluginsFloat(t *testing.T) {
	for name, c := range map[string]struct {
		kind string
		gone func(h *harness)
	}{
		"a space hidden":  {"space", func(h *harness) { h.server(pluginOpens["space"].gone) }},
		"a space's end":   {"space", func(h *harness) { bring(h, tallyPanelTab) }},
		"a panel hidden":  {"panel", func(h *harness) { h.server(pluginOpens["panel"].gone) }},
		"a panel's end":   {"panel", func(h *harness) { bring(h, overlayOf("ov", "a1")) }},
		"a q in the text": {"", func(h *harness) { endsA1(h) }},
	} {
		h := waitWindow(t)
		if c.kind != "" {
			h.server(pluginOpens[c.kind].open)
		}
		h.press("q")
		c.gone(h)
		if f := h.m.OpenFloatNow(); f != nil {
			t.Fatalf("%s: %s is up", name, f.Name())
		}
		if c.kind == "" {
			h.stillTyping()
			continue
		}
		h.srv.take()
		typeText(h, "hello")
		if to := typedFor(h.srv.take()); len(to) != 1 || to["a1"] != "hello" {
			t.Errorf("%s: hello went to %v, and it says %q", name, to, h.m.notice)
		}
	}
	// A scratch shell and a harness aren't a plugin's to close.
	shell := protocol.TabInfo{ID: "fs", Name: "zsh", Kind: "shell", FloatShell: true}
	for name, c := range map[string]struct{ open, gone func(h *harness) }{
		"the harness":     {floatsTypedIn["the harness"].open, func(h *harness) { listOf(h, "h") }},
		"a scratch shell": {func(h *harness) { listOf(h, "", shell); h.shells() }, func(h *harness) { listOf(h, "") }},
	} {
		h := columnWindow(t, BlockTerminal)
		c.open(h)
		h.press("q")
		c.gone(h)
		if h.m.stoppedAt.IsZero() {
			t.Errorf("%s: typing goes on after q", name)
		}
	}
}

// What nobody asked for waits while A types in a session too: a file Claude
// offers, a plugin's pop-up and a plugin's input would take the rest.
func TestPopupsWaitWhileATypesInASession(t *testing.T) {
	for name, c := range map[string]struct {
		come protocol.Message
		is   mode
	}{
		"a file Claude offers": {protocol.Message{Type: protocol.TypeOffer, Tab: "b1", ID: "o1", Path: "/tmp/x.md"}, modeOffer},
		"a plugin's pop-up":    {protocol.Message{Type: protocol.TypePopup, Tab: "b1", ID: "p1", Open: true, Name: "Ask", Text: "Go on?", Choices: []protocol.Choice{{Key: "y", Label: "yes"}}}, modePluginPopup},
		"a plugin's input":     {protocol.Message{Type: protocol.TypeInput, Tab: "b1", ID: "i1", Title: "Name"}, modePluginInput},
	} {
		h := columnWindow(t, BlockTerminal)
		step := h.clock()
		c.come.Tab = h.m.focused
		typeText(h, "half a sent")
		h.server(c.come)
		if h.m.mode == c.is {
			t.Fatalf("%s: it came as A typed", name)
		}
		h.srv.take()
		typeText(h, "en")
		if to := keysTo(h.srv.take()); len(to) != 2 {
			t.Fatalf("%s: the keys went to %q", name, to)
		}
		step(typingFor)
		h.m.typingTicking = false
		h.update(typingOverMsg{})
		if h.m.mode != c.is {
			t.Fatalf("%s: it didn't come once A had stopped: mode %v", name, h.m.mode)
		}
	}
}

// The prefix starts something new too: swallowed, the key after it would go
// to the session.
func TestThePrefixWorksWhileTypingIsStopped(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	h.m.stopTyping("It ended")
	h.srv.take()
	h.press("ctrl+b")
	step(typingPause + time.Second)
	h.press("c")
	h.srv.none(t, protocol.TypeKey)
}

// Moving about in copy mode as its session ends doesn't send the next keys
// to whatever shows next.
func TestASessionEndingUnderCopyModeStopsTyping(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.clock()
	h.server(screenOf(h.m.focused, 20, map[int]string{0: "one", 1: "two", 2: "three"}))
	h.copyKeys("ctrl+x")
	if h.m.mode != modeCopy {
		t.Fatalf("not in copy mode: %v", h.m.mode)
	}
	h.copyKeys("j", "k", "j")
	listOf(h, "b1")
	h.srv.take()
	h.press("j")
	h.srv.none(t, protocol.TypeKey)
}
