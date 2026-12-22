package app

// These tests are about a key Ash presses only ever reaching what's on screen
// with the keys, and what happens to one that can't: it's held, the bottom bar
// shows it, and it never goes to another program (typing.go, typingheld.go).

import (
	"context"
	"errors"
	"slices"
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

// What opens by itself has the keys only once Ash can have seen it: a key in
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
		t.Errorf("with Ash not typing the input has %q", got)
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

// draftIn are the floats that hold a half-typed line, and the tab it's in.
var draftIn = map[string]struct {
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
// long Ash has stopped to think.
func TestAGotoLeavesAFloatWithALineHalfTyped(t *testing.T) {
	for in, f := range draftIn {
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

// Sent, or Ash moving the window themselves, and the float closes as ever.
func TestAFloatWithNothingHalfTypedCloses(t *testing.T) {
	for how, then := range map[string]func(h *harness, step func(time.Duration)){
		"sent":        func(h *harness, step func(time.Duration)) { h.press("enter"); step(typingFor); land(h, "a2") },
		"ctrl+c":      func(h *harness, step func(time.Duration)) { h.press("ctrl+c"); step(typingFor); land(h, "a2") },
		"Ash's own":   func(h *harness, step func(time.Duration)) { h.m.focusAsInput("a2") },
		"another tab": func(h *harness, step func(time.Duration)) { h.press("ctrl+shift+n"); step(typingFor); land(h, "a2") },
	} {
		h := waitWindow(t)
		step := h.clock()
		draftIn["the harness"].open(h)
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
	draftIn["the harness"].open(h)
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

// What's typed while it can't go anywhere shows in the bottom bar, whole,
// with the way out before the reason. After a pause it's dropped, and the bar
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
	if !strings.HasPrefix(bar, typeAgain) || !strings.Contains(bar, `"hello world"`) || !strings.Contains(bar, "beta one ended") {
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
	if want := `Not sent: "hello world". beta one ended`; h.m.barNotice() != want {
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
				draftIn[in].open(h)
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
