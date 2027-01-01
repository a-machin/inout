package app

// These tests are about a key the user presses only ever reaching what's on screen
// with the keys, and what happens to one that can't: it's held, the bottom bar
// shows it, and it never goes to another program (typing.go, typingheld.go).

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// selfOpened is everything that opens over session a1 with nobody having
// pressed a key for it, and whether it's up.
var selfOpened = map[string]struct {
	come protocol.Message
	up   func(m *Model) bool
}{
	"a panel":    {pluginOpens["panel"].open, func(m *Model) bool { return m.OpenFloatNow() != nil }},
	"a space":    {pluginOpens["space"].open, func(m *Model) bool { return m.OpenFloatNow() != nil }},
	"an input":   {protocol.Message{Type: protocol.TypeInput, Tab: "a1", ID: "i1", Title: "Name", Plugin: "tally"}, func(m *Model) bool { return m.mode == modePluginInput }},
	"a pop-up":   {protocol.Message{Type: protocol.TypePopup, Tab: "a1", ID: "p1", Open: true, Name: "Ask", Text: "Go on?", Plugin: "tally", Choices: []protocol.Choice{{Key: "y", Label: "yes"}}}, func(m *Model) bool { return m.mode == modePluginPopup }},
	"a file":     {protocol.Message{Type: protocol.TypeOffer, Tab: "a1", ID: "o1", Path: "/tmp/x.md"}, func(m *Model) bool { return m.mode == modeOffer }},
	"space-open": {inSession["space-open"].open, func(m *Model) bool { return m.OpenFloatNow() != nil }},
}

// Enter in a session is often followed by more, so what comes by itself just
// after it waits for a second without a key. It would take what's typed next.
func TestWhatComesAfterEnterWaitsASecond(t *testing.T) {
	for name, c := range selfOpened {
		t.Run(name, func(t *testing.T) {
			h := waitWindow(t)
			step := h.clock()
			typeText(h, "go")
			h.press("enter")
			h.server(c.come)
			if c.up(h.m) {
				t.Fatal("it opened straight after enter")
			}
			if !h.m.typingTicking {
				t.Fatal("nothing will wake the window")
			}
			h.srv.take()
			step(typingPause / 2)
			typeText(h, "next")
			if to := typedFor(h.srv.take()); len(to) != 1 || to["a1"] != "next" {
				t.Fatalf("what was typed went to %v", to)
			}
			h.press("enter")
			step(typingPause)
			h.update(typingOverMsg{})
			if !c.up(h.m) {
				t.Fatal("it didn't open a second after enter")
			}
		})
	}
}

// What opens by itself has the keys only once the user can have seen it: a key in
// the moment after goes nowhere.
func TestAKeyJustAsSomethingOpensIsntItsOwn(t *testing.T) {
	for _, name := range []string{"a panel", "a space", "an input", "space-open"} {
		h := waitWindow(t)
		step := h.clock()
		typeText(h, "a")
		step(typingFor)
		h.server(selfOpened[name].come)
		if !selfOpened[name].up(h.m) {
			t.Fatalf("%s isn't up", name)
		}
		h.srv.take()
		step(offerArm / 2)
		typeText(h, "x")
		h.press("enter")
		if sent := h.srv.take(); len(typedFor(sent)) != 0 || !selfOpened[name].up(h.m) {
			t.Errorf("%s took the key: %v", name, sent)
		}
		if h.m.mode == modePluginInput && h.m.plugInput.input.Value() != "" {
			t.Errorf("%s has %q in it", name, h.m.plugInput.input.Value())
		}
	}
	// With nothing typed before it, it has them at once.
	h := waitWindow(t)
	h.clock()
	h.server(selfOpened["an input"].come)
	typeText(h, "x")
	if got := h.m.plugInput.input.Value(); got != "x" {
		t.Errorf("with the user not typing the input has %q", got)
	}
}

// In the strip only a box of its own plugin was asked for by the keys there.
func TestAnotherPluginsBoxWaitsForTheStrip(t *testing.T) {
	for _, plugin := range []string{"decisions", "tally", ""} {
		for name, come := range map[string]protocol.Message{
			"input":  {Type: protocol.TypeInput, ID: "i1", Title: "Name"},
			"pop-up": {Type: protocol.TypePopup, ID: "p1", Open: true, Name: "Ask", Choices: []protocol.Choice{{Key: "y", Label: "yes"}}},
		} {
			h := dockWindow(t)
			h.clock()
			h.m.dock.in = true
			h.m.Focus(BlockTerminal)
			typeText(h, "d")
			come.Tab, come.Plugin = h.m.focused, plugin
			h.server(come)
			p, _ := h.m.dockPanel()
			if got, want := h.m.mode != modeTab, plugin == p.Plugin; got != want {
				t.Errorf("%s of %q over the strip of %q: up %v, want %v", name, plugin, p.Plugin, got, want)
			}
		}
	}
}

// Copy mode's keys are its own: none of them ends the session, so one that
// ends by itself after any of them, however long after, takes no key with it.
func TestCopyModesKeysDontEndTheSession(t *testing.T) {
	for _, key := range []string{"j", "ctrl+d", "ctrl+c", "enter", "esc"} {
		for _, wait := range []time.Duration{0, time.Minute} {
			h := columnWindow(t, BlockTerminal)
			step := h.clock()
			h.server(screenOf(h.m.focused, 20, map[int]string{0: "one", 1: "two", 2: "three"}))
			h.copyKeys("ctrl+x")
			h.copyKeys(key)
			if h.m.mode != modeCopy {
				continue // it left copy mode
			}
			step(wait)
			listOf(h, "b1")
			h.srv.take()
			h.press("j")
			if to := keysTo(h.srv.take()); len(to) != 0 {
				t.Errorf("%s, then %v: the next key went to %q", key, wait, to)
			}
		}
	}
}

// Nobody can have read what shows next in the first moment, however long ago
// they last typed: a key then isn't for it. One after that is.
func TestAKeyJustAfterTheWindowMoves(t *testing.T) {
	for name, moves := range map[string]func(h *harness){
		"it ended": func(h *harness) { listOf(h, "b1") },
		"a goto":   func(h *harness) { land(h, "b3") },
	} {
		for _, quick := range []bool{true, false} {
			h := columnWindow(t, BlockTerminal)
			step := h.clock()
			typeText(h, "a")
			step(time.Minute)
			moves(h)
			if strings.Contains(h.m.notice, typeAgain) {
				t.Errorf("%s: it says %q to someone who isn't typing", name, h.m.notice)
			}
			if quick {
				step(typingPause / 2)
				wantKeyTo(t, h, name+", at once", "")
				if !strings.Contains(h.m.notice, typeAgain) {
					t.Errorf("%s: nothing says why: %q", name, h.m.notice)
				}
				continue
			}
			step(typingPause)
			wantKeyTo(t, h, name+", a second later", h.m.focused)
		}
	}
}

// draftFloats are the floats that hold a half-typed line, and the tab it's in.
var draftFloats = map[string]struct {
	open func(h *harness)
	tab  string
}{
	"the harness":        floatsTypedIn["the harness"],
	"a shell in a float": floatsTypedIn["a shell in a float"],
	"the notes": {func(h *harness) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pa", Tabs: append(slices.Clone(listTabs), notesTabOf("nt", "pa"))})
		h.m.OpenScope(ProjectFloat, "notes")
	}, "nt"},
}

// An agent's goto never closes a float with a line half typed in it, however
// long the user has stopped to think.
func TestAGotoLeavesAFloatWithALineHalfTyped(t *testing.T) {
	for in, f := range draftFloats {
		t.Run(in, func(t *testing.T) {
			h := waitWindow(t)
			step := h.clock()
			f.open(h)
			up := h.m.OpenFloatNow()
			h.srv.take()
			typeText(h, "al")
			step(10 * time.Minute)
			land(h, "a2")
			if h.m.OpenFloatNow() != up || h.m.focused != "a2" {
				t.Fatalf("%v is up over %s", h.m.OpenFloatNow(), h.m.focused)
			}
			if !strings.Contains(h.m.notice, "alpha two") {
				t.Errorf("nothing says the window moved: %q", h.m.notice)
			}
			typeText(h, "pha")
			if to := typedFor(h.srv.take()); len(to) != 1 || to[f.tab] != "alpha" {
				t.Fatalf("what was typed went to %v, want alpha to %s", to, f.tab)
			}
		})
	}
}

// Sent, or the user moving the window themselves, and the float closes as ever.
func TestAFloatWithNothingHalfTypedCloses(t *testing.T) {
	for how, then := range map[string]func(h *harness, step func(time.Duration)){
		"sent":           func(h *harness, step func(time.Duration)) { h.press("enter"); step(typingFor); land(h, "a2") },
		"ctrl+c":         func(h *harness, step func(time.Duration)) { h.press("ctrl+c"); step(typingFor); land(h, "a2") },
		"the user's own": func(h *harness, step func(time.Duration)) { h.m.focusAsInput("a2") },
		"another tab":    func(h *harness, step func(time.Duration)) { h.press("ctrl+shift+n"); step(typingFor); land(h, "a2") },
	} {
		h := waitWindow(t)
		step := h.clock()
		draftFloats["the harness"].open(h)
		typeText(h, "al")
		then(h, step)
		if up := h.m.OpenFloatNow(); up != nil || h.m.focused != "a2" {
			t.Errorf("%s: %v is up over %s", how, up, h.m.focused)
		}
	}
}

// Nor does an agent going to a floating shell take the place of that float.
func TestAGotoToAShellWaitsForTheHalfTypedLine(t *testing.T) {
	h := waitWindow(t)
	step := h.clock()
	bring(h, protocol.TabInfo{ID: "fs", Name: "zsh", Kind: "shell", FloatShell: true, ProjectID: "pa"})
	draftFloats["the harness"].open(h)
	typeText(h, "al")
	step(time.Minute)
	h.server(protocol.Message{Type: protocol.TypeShell, Tab: "fs"})
	h.update(typingOverMsg{})
	wantHarness(t, h, "half typed", "global-float")
	h.press("enter")
	if !h.m.typingTicking {
		t.Fatal("nothing will wake the window")
	}
	step(typingFor)
	h.update(typingOverMsg{})
	if h.m.termID() != "fs" {
		t.Fatalf("on %q once it was sent, want the shell", h.m.termID())
	}
}

// paused has a second go by with no key, and the window woken for it.
func paused(h *harness, step func(time.Duration)) {
	step(typingPause)
	h.update(stopOverMsg{})
}

// What's typed while it can't go anywhere is counted in the bottom bar, with
// the way out before the reason. After a pause it's dropped, and the bar
// says so.
func TestTypingHeldShowsInTheBar(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	typeText(h, "a")
	listOf(h, "b1")
	typeText(h, "hello wrl")
	h.press("backspace", "backspace")
	typeText(h, "orld")
	bar := h.m.barNotice()
	if !strings.HasPrefix(bar, typeAgain) || !strings.Contains(bar, "11 characters held") || !strings.Contains(bar, "beta one ended") {
		t.Errorf("the bar says %q", bar)
	}
	if !h.m.stopTicking {
		t.Fatal("nothing will wake the window")
	}
	h.srv.take()
	step(typingPause / 2)
	h.update(stopOverMsg{})
	if h.m.stoppedAt.IsZero() || !h.m.stopTicking {
		t.Fatal("the wait ended before the pause")
	}
	paused(h, step)
	if to := typedFor(h.srv.take()); len(to) != 0 {
		t.Fatalf("it went to %v", to)
	}
	if want := "11 characters not sent. beta one ended"; h.m.barNotice() != want {
		t.Errorf("after a pause the bar says %q, want %q", h.m.barNotice(), want)
	}
	wantKeyTo(t, h, "after a pause", h.m.focused)
	if h.m.barNotice() != "" {
		t.Errorf("still says %q", h.m.barNotice())
	}
}

// The program what was typed is for has the keys again: it gets it, in order.
func TestTypingHeldGoesBackToItsProgram(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	typeText(h, "a")
	land(h, "b3")
	typeText(h, "xy")
	h.update(tea.PasteMsg{Content: "z"})
	land(h, "b1")
	h.srv.take()
	paused(h, step)
	if to := typedFor(h.srv.take()); len(to) != 1 || to["b1"] != "xyz" {
		t.Fatalf("it went to %v, want xyz to b1", to)
	}
	if h.m.barNotice() != "" {
		t.Errorf("it says %q", h.m.barNotice())
	}
}

// A key can come after the pause and before the window has been woken for it.
// What's held goes first, or the bar says that it doesn't.
func TestAKeyBeforeThePauseIsNoticed(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	typeText(h, "a")
	land(h, "b3")
	typeText(h, "xy")
	land(h, "b1")
	h.srv.take()
	step(typingPause)
	typeText(h, "z")
	if to := typedFor(h.srv.take()); len(to) != 1 || to["b1"] != "xyz" {
		t.Errorf("it went to %v, want xyz to b1", to)
	}

	for name, next := range map[string]func(h *harness){
		"a key":   func(h *harness) { h.press("z") },
		"a paste": func(h *harness) { h.update(tea.PasteMsg{Content: "z"}) },
	} {
		h := columnWindow(t, BlockTerminal)
		step := h.clock()
		typeText(h, "a")
		listOf(h, "b1")
		typeText(h, "hello")
		h.srv.take()
		step(typingPause)
		next(h)
		if !strings.HasPrefix(h.m.notice, "5 characters not sent") {
			t.Errorf("%s: the bar says %q", name, h.m.notice)
		}
		h.srv.take()
		h.press("w")
		if h.m.notice != "" {
			t.Errorf("%s: still says %q", name, h.m.notice)
		}
	}
}

// Typing on through a refusal, the bar has one count for all of it.
func TestTypingThroughARefusalIsCountedOnce(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	h.srv.silent = true
	h.press("ctrl+t")
	typeText(h, "hello")
	refuse(h, "no room")
	typeText(h, " there")
	paused(h, step)
	if want := "11 characters not sent. no room"; h.m.notice != want {
		t.Errorf("the bar says %q, want %q", h.m.notice, want)
	}
}

// What's dropped is said even when the bar has come to say something else.
func TestWhatsDroppedIsSaidOverAnotherNotice(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	typeText(h, "a")
	listOf(h, "b1")
	typeText(h, "hello")
	h.m.notice = "Copied"
	paused(h, step)
	if want := "5 characters not sent. Copied"; h.m.notice != want {
		t.Errorf("the bar says %q, want %q", h.m.notice, want)
	}
}

// Typing while the server restarts is kept for the tab it was typed in, and
// sent once that's back. InOut's own keys aren't typing.
func TestTypingThroughAServerRestart(t *testing.T) {
	for in, tab := range map[string]string{"a session": "a1", "a float": "h", "the notes": "nt"} {
		t.Run(in, func(t *testing.T) {
			h := waitWindow(t)
			list := slices.Clone(listTabs)
			switch in {
			case "a float":
				floatsTypedIn["the harness"].open(h)
			case "the notes":
				list = append(list, notesTabOf("nt", "pa"))
				draftFloats[in].open(h)
			}
			next := newFake()
			h.m.connect = func(context.Context) (Server, error) { return next, nil }
			typeText(h, "a")
			cmd := h.update(serverGoneMsg{gen: h.m.gen})
			typeText(h, "b")
			h.update(tea.PasteMsg{Content: "c"})
			h.press("ctrl+b", "z") // the z is the prefix's
			typeText(h, "d")
			h.update(cmd())
			typeText(h, "e")
			if to := typedFor(next.take()); len(to) != 0 {
				t.Fatalf("typing went to %v before the list", to)
			}
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: list, Projects: listProjects, Project: "pa"})
			typeText(h, "f")
			if to := typedFor(next.take()); len(to) != 1 || to[tab] != "bcdef" {
				t.Fatalf("typing went to %v, want bcdef to %s", to, tab)
			}
		})
	}
}

// A key the connection wouldn't take is kept as well, ahead of the ones typed
// after it.
func TestAKeyThatCouldntBeSentIsKept(t *testing.T) {
	h := waitWindow(t)
	next := newFake()
	h.m.connect = func(context.Context) (Server, error) { return next, nil }
	h.m.srv = brokenServer{h.srv}
	typeText(h, "ab")
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	typeText(h, "c")
	h.update(cmd())
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pa"})
	if to := typedFor(next.take()); len(to) != 1 || to["a1"] != "abc" {
		t.Fatalf("typing went to %v, want abc to a1", to)
	}
}

// brokenServer is a server whose connection has gone.
type brokenServer struct{ *fakeServer }

func (brokenServer) Send(protocol.Message) error { return errors.New("broken pipe") }

// With a column in focus, or in the strip, nothing typed as the server
// restarts is for the session.
func TestTypingInAColumnThroughARestartIsntTheSessions(t *testing.T) {
	h := waitWindow(t)
	h.m.Focus(BlockList)
	next := newFake()
	h.m.connect = func(context.Context) (Server, error) { return next, nil }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	typeText(h, "jx")
	h.update(cmd())
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pa"})
	if to := typedFor(next.take()); len(to) != 0 {
		t.Fatalf("typing went to %v", to)
	}
}

// The main harness, opened before the server has brought it back after a Mac
// restart, stays open and has what was typed. The server is asked for it only
// then, as it may start it fresh.
func TestTheMainHarnessComingBackKeepsWhatsTyped(t *testing.T) {
	h := listWindow(t, "a1")
	list := slices.Clone(listTabs)
	i := tabIndex(list, h.m.topHarnessID())
	if i < 0 {
		t.Fatal("no main harness")
	}
	back := list[i]
	list[i] = comingBack(back)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: list, Projects: listProjects, Project: "pa"})
	h.srv.take()
	h.m.OpenScope(GlobalFloat, "harness")
	h.srv.none(t, protocol.TypeHarness)
	typeText(h, "mil")
	if to := typedFor(h.srv.take()); len(to) != 0 {
		t.Fatalf("typing went to %v before it was back", to)
	}
	relisted(h, back)
	ask := h.srv.last(t, protocol.TypeHarness)
	typeText(h, "k")
	answerHarness(h, ask, back.ID)
	if to := typedFor(h.srv.take()); len(to) != 1 || to[back.ID] != "milk" {
		t.Fatalf("typing went to %v, want milk to %s", to, back.ID)
	}
}

// Closing a session the server has yet to bring back asks for that at once.
func TestClosingASessionThatIsntBack(t *testing.T) {
	h := listWindow(t, "a1")
	relisted(h, comingBack(fromList("a2")))
	h.m.SelectTab("a2")
	h.srv.take()
	h.m.do(keys.CloseTab)
	if h.m.mode == modeConfirm {
		h.press("y") // its last state was working
	}
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "a2" {
		t.Fatalf("closed %q, want a2", c.Tab)
	}
}

// Enter, esc and ctrl+c don't ask for an agent's goto, so the first moment
// after one is held whichever came last, and after a program that ends long
// after them.
func TestAGotoAfterEnterIsHeldToo(t *testing.T) {
	for _, key := range []string{"enter", "esc", "ctrl+c"} {
		for _, wait := range []time.Duration{0, time.Minute} {
			h := columnWindow(t, BlockTerminal)
			step := h.clock()
			typeText(h, "go")
			h.press(key)
			step(wait)
			land(h, "b3")
			wantKeyTo(t, h, key+", then a goto", "")

			h = waitWindow(t)
			step = h.clock()
			draftFloats["the harness"].open(h)
			typeText(h, "al")
			h.press(key)
			step(wait + typingFor)
			h.m.halfTyped = nil // esc leaves the line there
			land(h, "a2")
			wantKeyTo(t, h, key+" in a float, then a goto", "")
		}
		h := columnWindow(t, BlockTerminal)
		step := h.clock()
		typeText(h, "go")
		h.press(key)
		step(10 * time.Minute)
		listOf(h, "b1")
		wantKeyTo(t, h, key+", ended much later", "")
	}
}

// The session ends under copy mode before any key in it.
func TestCopyModeWithNoKeyPressedInIt(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	h.server(screenOf(h.m.focused, 20, map[int]string{0: "one", 1: "two"}))
	typeText(h, "a")
	h.copyKeys("ctrl+x")
	step(time.Minute)
	listOf(h, "b1")
	wantKeyTo(t, h, "it ended", "")
}

// A line half typed is still there when its float opens again, and gone when
// it's rubbed out or was the answer to something Claude asked.
func TestWhatCountsAsHalfTyped(t *testing.T) {
	for name, c := range map[string]struct {
		do    func(h *harness)
		stays bool
	}{
		"opened again": {func(h *harness) { typeText(h, "hel"); h.press("ctrl+space", "ctrl+space") }, true},
		"rubbed out":   {func(h *harness) { typeText(h, "al"); h.press("backspace", "backspace") }, false},
		"some left":    {func(h *harness) { typeText(h, "al"); h.press("backspace") }, true},
		"ctrl+u":       {func(h *harness) { typeText(h, "al"); h.press("ctrl+u") }, false},
		"an answer": {func(h *harness) {
			list := slices.Clone(listTabs)
			list[tabIndex(list, "h")].State = "needs_you"
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: list, Projects: listProjects, Project: "pa"})
			typeText(h, "1")
		}, false},
		"a reply to a question in chat": {func(h *harness) {
			list := slices.Clone(listTabs)
			list[tabIndex(list, "h")].State, list[tabIndex(list, "h")].InChat = "needs_you", true
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: list, Projects: listProjects, Project: "pa"})
			typeText(h, "1")
		}, true},
	} {
		h := waitWindow(t)
		step := h.clock()
		draftFloats["the harness"].open(h)
		c.do(h)
		if ask := h.m.openScope(); ask != nil && ask.ask != "" {
			answerHarness(h, protocol.Message{ID: ask.ask}, "h")
		}
		step(time.Minute)
		land(h, "a2")
		if got := h.m.OpenFloatNow() != nil; got != c.stays {
			t.Errorf("%s: the float is up %v, want %v", name, got, c.stays)
		}
	}
}

// What's typed while the link is down is typing like any other: a goto just
// after it leaves the float, and it survives the link dropping again.
func TestTypingOfflineIsTyping(t *testing.T) {
	drop := func(h *harness, next *fakeServer) func() {
		h.m.connect = func(context.Context) (Server, error) { return next, nil }
		cmd := h.update(serverGoneMsg{gen: h.m.gen})
		return func() { h.update(cmd()) }
	}
	list := protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pa"}
	h := waitWindow(t)
	step := h.clock()
	draftFloats["the harness"].open(h)
	next := newFake()
	back := drop(h, next)
	typeText(h, "hello wo")
	back()
	h.server(list)
	step(time.Minute)
	land(h, "a2")
	typeText(h, "rld")
	if to := typedFor(next.take()); len(to) != 1 || to["h"] != "hello world" {
		t.Errorf("typing went to %v, want hello world to h", to)
	}

	h = waitWindow(t)
	back = drop(h, newFake())
	typeText(h, "bcd")
	back()
	h.m.srv = brokenServer{newFake()}
	h.server(list)
	next = newFake()
	back = drop(h, next)
	typeText(h, "e")
	back()
	h.server(list)
	if to := typedFor(next.take()); len(to) != 1 || to["a1"] != "bcde" {
		t.Errorf("after a second drop typing went to %v, want bcde to a1", to)
	}
}

// What a float holds for a tab that's coming back isn't cut short by the link
// dropping.
func TestAFloatHoldingThroughADrop(t *testing.T) {
	h := listWindow(t, "a1")
	back := fromList(h.m.topHarnessID())
	relisted(h, comingBack(back))
	h.m.OpenScope(GlobalFloat, "harness")
	typeText(h, "mil")
	next := newFake()
	h.m.connect = func(context.Context) (Server, error) { return next, nil }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	typeText(h, "k")
	h.update(cmd())
	relisted(h, comingBack(back))
	relisted(h, back)
	if f := h.m.openScope(); f != nil && f.ask != "" {
		answerHarness(h, protocol.Message{ID: f.ask}, back.ID)
	}
	if to := typedFor(next.take()); len(to) != 1 || to[back.ID] != "milk" {
		t.Fatalf("typing went to %v, want milk to %s", to, back.ID)
	}
}

// The prefix pressed as the link drops is still waiting for its key after, and
// says so.
func TestThePrefixAcrossADrop(t *testing.T) {
	h := waitWindow(t)
	next := newFake()
	h.m.connect = func(context.Context) (Server, error) { return next, nil }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	h.press("ctrl+b")
	h.update(cmd())
	if h.m.mode != modePrefix || !h.m.popupShown {
		t.Fatalf("mode %v, its keys showing %v", h.m.mode, h.m.popupShown)
	}
	h.press("c")
	next.none(t, protocol.TypeKey)
}

// A panel that came mid-word opens a second after enter, not when the wait for
// the word would have ended.
func TestEnterShortensTheWait(t *testing.T) {
	h := waitWindow(t)
	h.clock()
	typeText(h, "g")
	h.server(pluginOpens["panel"].open)
	was := h.m.typingDue
	h.press("enter")
	if !h.m.typingDue.Before(was) {
		t.Fatal("the window wakes no sooner")
	}
}

// One of InOut's keys, or a click, ends the wait: what was held is dropped, and
// the bar says so.
func TestAKeyOfInOutsDropsWhatsHeld(t *testing.T) {
	for how, do := range map[string]func(h *harness){
		"the prefix": func(h *harness) { h.press("ctrl+b") },
		"a click":    func(h *harness) { x, y := h.m.tabOrigin(); h.clicked(x+2, y+2) },
	} {
		h := columnWindow(t, BlockTerminal)
		h.clock()
		typeText(h, "a")
		listOf(h, "b1")
		typeText(h, "hello")
		h.srv.take()
		do(h)
		if to := typedFor(h.srv.take()); len(to) != 0 || h.m.barNotice() != "5 characters not sent" {
			t.Errorf("%s: it went to %v, and the bar says %q", how, to, h.m.barNotice())
		}
	}
}

// While the link is down the bar says how much is kept.
func TestReconnectingShowsWhatsHeld(t *testing.T) {
	h := waitWindow(t)
	h.m.connect = func(context.Context) (Server, error) { return newFake(), nil }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	if got := h.m.reconnectNotice(); got != "Reconnecting…" {
		t.Errorf("with nothing typed it says %q", got)
	}
	typeText(h, "hello")
	if got := h.m.reconnectNotice(); got != "Reconnecting… · 5 characters kept, sent when back" {
		t.Errorf("it says %q", got)
	}
	h.update(cmd())
	list := slices.Clone(listTabs)
	list[tabIndex(list, "a1")].Returning = true
	tabs := protocol.Message{Type: protocol.TypeTabs, Tabs: list, Projects: listProjects, Project: "pa"}
	h.server(tabs)
	typeText(h, "more")
	if got := h.m.barNotice(); got != "9 characters kept, sent when it's back" {
		t.Errorf("with the session still to come it says %q", got)
	}
	tabs.Tabs = listTabs
	h.server(tabs)
	if got := h.m.barNotice(); got != "" {
		t.Errorf("once it's back it says %q", got)
	}
}

// Another plugin's box waits for typing in a plugin's float, and its own
// doesn't.
func TestABoxOverAPluginsFloat(t *testing.T) {
	for plugin, up := range map[string]bool{"decisions": true, "tally": false} {
		h := waitWindow(t)
		h.clock()
		h.server(pluginOpens["space"].open)
		typeText(h, "x")
		h.server(protocol.Message{Type: protocol.TypeInput, Tab: "a1", ID: "i1", Title: "Name", Plugin: plugin})
		if got := h.m.mode == modePluginInput; got != up {
			t.Errorf("%s's box over the decisions float: up %v, want %v", plugin, got, up)
		}
	}
}

// Past the limit what's held is dropped whole, never sent in part.
func TestTooMuchHeldIsNeverSentInPart(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	typeText(h, "a")
	land(h, "b3")
	typeText(h, "x")
	h.update(tea.PasteMsg{Content: strings.Repeat("y", heldMax)})
	typeText(h, "z")
	land(h, "b1")
	h.srv.take()
	paused(h, step)
	if to := typedFor(h.srv.take()); len(to) != 0 {
		t.Fatalf("part of it went to %v", to)
	}
	if bar, want := h.m.barNotice(), strconv.Itoa(heldMax+2)+" characters not sent"; !strings.HasPrefix(bar, want) {
		t.Errorf("the bar says %q", bar)
	}
}

// What's held may be a password, so no part of the window ever shows it:
// while typing is stopped, once it's dropped, and while the link is down.
func TestWhatsHeldIsNeverShown(t *testing.T) {
	const secret = "hunter2"
	never := func(h *harness, when string) {
		t.Helper()
		if strings.Contains(h.plain(), secret) || strings.Contains(h.m.notice, secret) {
			t.Errorf("%s: it's on screen:\n%s", when, h.plain())
		}
	}
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	typeText(h, "a")
	listOf(h, "b1")
	typeText(h, secret)
	h.update(tea.PasteMsg{Content: secret})
	never(h, "held")
	if !strings.Contains(h.plain(), "14 characters held") {
		t.Errorf("the bar doesn't say how much:\n%s", h.plain())
	}
	paused(h, step)
	never(h, "dropped")

	h = waitWindow(t)
	h.m.connect = func(context.Context) (Server, error) { return newFake(), nil }
	h.update(serverGoneMsg{gen: h.m.gen})
	typeText(h, secret)
	never(h, "reconnecting")
	if !strings.Contains(h.plain(), "7 characters kept, sent when back") {
		t.Errorf("the bar doesn't say how much:\n%s", h.plain())
	}
}

// stripWindow has the keys in the decisions strip under a1.
func stripWindow(t *testing.T) (*harness, func(time.Duration)) {
	h := dockWindow(t)
	step := h.clock()
	h.m.dock.in = true
	h.m.Focus(BlockTerminal)
	return h, step
}

// What's typed in the strip isn't for the session when the strip goes, unless
// the key was one that answers. Nor is it when the window has been elsewhere
// and back.
func TestTheStripGoingEndsTyping(t *testing.T) {
	hidden := protocol.Message{Type: protocol.TypePanel, Name: "strip"}
	exited := hidden
	exited.Exited = true
	for name, gone := range map[string]protocol.Message{"hidden": hidden, "exited": exited,
		"no rows": {Type: protocol.TypeDock, Name: "strip", Focused: "a1"}} {
		for key, want := range map[string]string{"d": "", "1": "a1", "enter": "a1", "esc": "a1"} {
			h, _ := stripWindow(t)
			h.press(key)
			h.server(gone)
			wantKeyTo(t, h, name+" after "+key, want)
		}
	}

	h, _ := stripWindow(t)
	typeText(h, "d")
	h.m.connect = func(context.Context) (Server, error) { return h.srv, nil }
	h.update(h.update(serverGoneMsg{gen: h.m.gen})())
	wantKeyTo(t, h, "a restart", "")

	h, step := stripWindow(t)
	typeText(h, "d")
	land(h, "a2")
	h.srv.take()
	typeText(h, "secret")
	land(h, "a1")
	paused(h, step)
	if to := typedFor(h.srv.take()); len(to) != 0 {
		t.Errorf("after a goto and back it went to %v", to)
	}
}

// The plugin hands the keys back when the last decision goes by itself, and says
// why. The user's next key was for that one, whatever their last was. With no
// reason they left or answered, so it's for the session.
func TestTheStripHandingTheKeysBackHoldsTyping(t *testing.T) {
	left := protocol.Message{Type: protocol.TypeDock, Name: "strip", Leave: true}
	went := left
	went.Text = "d1 was withdrawn"
	for _, key := range []string{"", "p", "1", "enter", "esc"} {
		h, step := stripWindow(t)
		if key != "" {
			h.press(key)
		}
		h.server(went)
		if !strings.Contains(h.m.notice, went.Text) {
			t.Errorf("after %q the bar says %q", key, h.m.notice)
		}
		wantKeyTo(t, h, "handed back after "+key, "")
		h.srv.take()
		h.press("enter")
		if to := keysTo(h.srv.take()); len(to) != 0 {
			t.Errorf("after %q an enter went to %v", key, to)
		}
		paused(h, step)
		if to := keysTo(h.srv.take()); len(to) != 0 {
			t.Errorf("after %q what was held went to %v", key, to)
		}
		wantKeyTo(t, h, "after a pause", "a1")

		h, _ = stripWindow(t)
		if key != "" {
			h.press(key)
		}
		h.server(left)
		wantKeyTo(t, h, "left after "+key, "a1")
	}
}

// The plugin keeps the last answer a few seconds so it can be undone, and gives
// the keys back only then. What's typed next is a message to Claude.
func TestTypingAfterTheLastAnswerReachesTheSession(t *testing.T) {
	for _, wait := range []time.Duration{100 * time.Millisecond, 4900 * time.Millisecond, 6 * time.Second} {
		h, step := stripWindow(t)
		h.press("1", "enter")
		step(wait)
		h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Leave: true})
		h.srv.take()
		typeText(h, "quick reply")
		if to := typedFor(h.srv.take()); to["a1"] != "quick reply" {
			t.Errorf("given back after %v, typing went to %v", wait, to)
		}
	}
}

// With a float or a box over the strip the keys are for that, and held once it
// has gone.
func TestTheStripHandingBackUnderSomethingHoldsOnceThatGoes(t *testing.T) {
	went := protocol.Message{Type: protocol.TypeDock, Name: "strip", Leave: true, Text: "d1 was withdrawn"}
	under := func(over string) (*harness, func(time.Duration)) {
		h, step := stripWindow(t)
		h.press("ctrl+b")
		if over == "help" {
			h.press("?")
		}
		h.server(went)
		if !h.m.stoppedAt.IsZero() {
			t.Errorf("typing in %s over the strip was stopped", over)
		}
		return h, step
	}
	for _, over := range []string{"help", "the prefix"} {
		h, step := under(over)
		h.press("esc")
		if h.m.shell.float != nil || h.m.mode != modeTab {
			t.Fatalf("%s is still up", over)
		}
		wantKeyTo(t, h, "once "+over+" has gone", "")
		paused(h, step)
		wantKeyTo(t, h, "and after a pause", "a1")
	}

	// A question that comes up as the first thing goes has the keys next, and
	// the hold is kept for when it goes too.
	h, step := under("help")
	h.server(protocol.Message{Type: protocol.TypeAsk, ID: "q1", Open: true, Name: "Archive the project Kitchen timer?",
		Choices: []protocol.Choice{{Key: "y", Label: "archive it"}, {Key: "n", Label: "don't"}}})
	h.press("esc")
	step(time.Minute)
	h.update(nil)
	if h.m.mode != modeConfirm {
		t.Fatalf("the question isn't up: mode %v", h.m.mode)
	}
	if !h.m.stoppedAt.IsZero() || h.m.dock.handed == "" {
		t.Error("the hold was used up under the question")
	}
	h.m.confirm, h.m.mode = nil, modeTab
	h.update(nil)
	wantKeyTo(t, h, "once the question has gone", "")

	// Another decision taking the place of the one they were on is the strip's to
	// hold, but it can't tell that a float was over it.
	next := protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focused: "a1", Keep: true, Text: "d1 was withdrawn"}
	h, step = stripWindow(t)
	h.server(next)
	wantKeyTo(t, h, "with nothing over the strip", "dt")
	h.press("ctrl+b", "?")
	h.server(next)
	step(time.Minute)
	h.press("esc")
	wantKeyTo(t, h, "with the next one under the help", "")
	paused(h, step)
	wantKeyTo(t, h, "and after a pause", "dt")

	// Its program ending meanwhile changes nothing.
	h, _ = under("help")
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Exited: true})
	h.press("esc")
	wantKeyTo(t, h, "with the strip started again", "")

	// Going on from it is meant: what's typed next is for where they went.
	h, _ = under("help")
	h.m.dockLeave()
	h.m.CloseFloat()
	h.update(nil)
	wantKeyTo(t, h, "after leaving", "a1")

	// A click beside the help only closes it, as esc does, so it's held too, and
	// the bar says why. A click on the chat after that is going on to it.
	h, step = under("help")
	at := h.m.progArea()
	h.clicked(at.X, at.Y)
	if h.m.shell.float != nil {
		t.Fatal("the click beside the help didn't close it")
	}
	if !strings.Contains(h.m.notice, "d1 was withdrawn") {
		t.Errorf("after a click beside the help the bar says %q", h.m.notice)
	}
	wantKeyTo(t, h, "after a click beside the help", "")
	paused(h, step)
	wantKeyTo(t, h, "and after a pause", "a1")

	h, _ = under("help")
	h.clicked(at.X, at.Y)
	h.clicked(at.X, at.Y)
	wantKeyTo(t, h, "after a second click, on the chat", "a1")
}

// However often the link drops, a tab gets what was typed for it in the order
// it was typed.
func TestTypingKeepsItsOrderThroughTwoDrops(t *testing.T) {
	h := listWindow(t, "a1")
	back := fromList(h.m.topHarnessID())
	relisted(h, back)
	h.m.OpenScope(GlobalFloat, "harness")
	if f := h.m.openScope(); f.ask != "" {
		answerHarness(h, protocol.Message{ID: f.ask}, back.ID)
	}
	var next *fakeServer
	for _, typed := range []string{"ab", "ef"} {
		next = newFake()
		srv := next
		h.m.connect = func(context.Context) (Server, error) { return srv, nil }
		cmd := h.update(serverGoneMsg{gen: h.m.gen})
		typeText(h, typed)
		h.update(cmd())
		relisted(h, comingBack(back))
		if typed == "ab" {
			typeText(h, "cd")
		}
	}
	relisted(h, back)
	if f := h.m.openScope(); f != nil && f.ask != "" {
		answerHarness(h, protocol.Message{ID: f.ask}, back.ID)
	}
	if to := typedFor(next.take()); len(to) != 1 || to[back.ID] != "abcdef" {
		t.Fatalf("typing went to %v, want abcdef to %s", to, back.ID)
	}
}

// Too much for a tab that's to come back is dropped whole, enter included, and
// the bar doesn't say it's kept.
func TestTooMuchTypedOfflineIsNeverSentInPart(t *testing.T) {
	h := waitWindow(t)
	next := newFake()
	h.m.connect = func(context.Context) (Server, error) { return next, nil }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	typeText(h, "rm ")
	h.update(tea.PasteMsg{Content: strings.Repeat("y", heldMax)})
	h.press("enter")
	if got := h.m.reconnectNotice(); got != "Reconnecting… · too much typed to keep, so none is sent" {
		t.Errorf("the bar says %q", got)
	}
	h.update(cmd())
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pa"})
	next.none(t, protocol.TypeKey)
	next.none(t, protocol.TypePaste)
	typeText(h, "x")
	if to := typedFor(next.take()); to["a1"] != "x" {
		t.Errorf("once it's back typing went to %v", to)
	}
}

// The link dropping while typing is stopped takes nothing out of the middle.
func TestTheLinkDroppingWhileTypingIsHeld(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	typeText(h, "a")
	land(h, "b3")
	typeText(h, "one")
	land(h, "b1")
	next := newFake()
	h.m.connect = func(context.Context) (Server, error) { return next, nil }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	typeText(h, "two")
	if got := h.m.reconnectNotice(); got != "Reconnecting… · 6 characters held" {
		t.Errorf("the bar says %q", got)
	}
	paused(h, step)
	typeText(h, "three")
	h.update(cmd())
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: finished(), Projects: listProjects, Project: "pb"})
	if to := typedFor(next.take()); len(to) != 1 || to["b1"] != "onetwothree" {
		t.Errorf("typing went to %v, want onetwothree to b1", to)
	}
}

// A half-typed line goes with the tab it's in, and with the notes closing, as
// those are saved.
func TestAHalfTypedLineGoesWithItsTab(t *testing.T) {
	h := waitWindow(t)
	step := h.clock()
	draftFloats["the notes"].open(h)
	typeText(h, "al")
	f := h.m.openScope()
	h.m.CloseFloat()
	h.m.OpenScope(f.scope, f.on)
	step(time.Minute)
	if h.m.midLine() {
		t.Error("the notes opened again still count as half typed")
	}

	h = waitWindow(t)
	draftFloats["the harness"].open(h)
	typeText(h, "al")
	h.m.openScope().tab = "h9"
	if h.m.midLine() {
		t.Error("a new harness counts as half typed")
	}
}

// Enter in a forum or a board can be what asked for a goto, so what's typed
// next is for where it went.
func TestAGotoThatEnterAskedFor(t *testing.T) {
	h := waitWindow(t)
	h.clock()
	was := h.m.keysNow()
	was.asks, was.program = true, true
	h.m.lastTyped = lastTyped{key: "enter", at: h.m.now()}
	was.typed = h.m.lastTyped
	h.m.focused = "a2"
	h.m.keysGone(was)
	if !h.m.stoppedAt.IsZero() {
		t.Error("typing is stopped")
	}
}

// A q in the middle of a word doesn't quit when the server can't be reached.
func TestQInAWordDoesntQuit(t *testing.T) {
	h := waitWindow(t)
	step := h.clock()
	h.m.connect = func(context.Context) (Server, error) { return nil, errors.New("gone") }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	typeText(h, "se")
	h.update(cmd())
	if h.m.link != linkUnreachable {
		t.Fatalf("link %v", h.m.link)
	}
	if h.m.key(key("q")) != nil {
		t.Error("q quit mid-word")
	}
	step(typingPause)
	if h.m.key(key("q")) == nil {
		t.Error("q after a pause didn't quit")
	}
}
