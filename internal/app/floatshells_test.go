package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// pinOf is the tab of owner's pin.
func pinOf(id, owner, pin, name string, order int) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: name, Kind: "command", Cwd: "/home/me/one", FloatOf: owner, Pin: pin, Running: true, Order: order}
}

// wantShell checks that scope's float is open and shows shell or pin id.
func wantShell(t *testing.T, h *harness, when string, scope FloatScope, id string) {
	t.Helper()
	wantScope(t, h, when, scope, id)
	if got := h.m.openScope().Tab(); got != id {
		t.Fatalf("%s: the float shows tab %q, want %q", when, got, id)
	}
}

// wantComing checks that scope's float waits for a shell or a pin.
func wantComing(t *testing.T, h *harness, when string, scope FloatScope) {
	t.Helper()
	wantScope(t, h, when, scope, "")
	if got := h.m.openScope().Tab(); got != "" {
		t.Fatalf("%s: the float shows tab %q, want none yet", when, got)
	}
}

// columnKeys is the tabs in the open float's column, in order.
func columnKeys(h *harness) []string {
	var out []string
	for _, r := range h.m.openScope().rows(h.m) {
		if r.Key != "" {
			out = append(out, r.Key)
		}
	}
	return out
}

// clickRow clicks the row of the open float's column that has text in it.
func clickRow(t *testing.T, h *harness, text string) {
	t.Helper()
	col := h.m.openScope().column(h.m)
	for y, row := range strings.Split(h.plain(), "\n") {
		if strings.Contains(cutCells(row, col.X, col.W), text) {
			h.clicked(col.X+2, y)
			return
		}
	}
	t.Fatalf("no row says %q:\n%s", text, h.plain())
}

// refuse has the server refuse what the window last asked for as a new tab.
func refuse(h *harness, why string) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(h.t, protocol.TypeNew).ID, Text: why})
}

// goesToShell is the server's ask to show shell id of project (inout goto).
func goesToShell(h *harness, id, project string) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeShell, Tab: id, Project: project})
}

// ctrl+t, prefix t and a click on + New shell each ask for a shell of the
// float that's open: the project's, or a global one in the open tab's folder.
// It shows once it comes.
func TestNewShellGoesToTheOpenFloat(t *testing.T) {
	for name, ask := range map[string]func(h *harness){
		"ctrl+t":   func(h *harness) { h.press("ctrl+t") },
		"prefix t": func(h *harness) { h.press("ctrl+b", "t") },
		"a click":  func(h *harness) { clickRow(t, h, "+ New shell") },
	} {
		for _, c := range []struct {
			key, project, tab string
			scope             FloatScope
		}{{`ctrl+\`, "pa", "", ProjectFloat}, {"ctrl+|", "", "a1", GlobalFloat}} {
			h := listWindow(t, "a1")
			h.press(c.key)
			h.srv.take()
			ask(h)
			n := h.srv.last(t, protocol.TypeNew)
			if n.Kind != "shell" || !n.FloatShell || n.Project != c.project || n.Tab != c.tab || n.FloatOf != "" || n.ID == "" {
				t.Fatalf("%s, %s: sent %+v, want a shell of %q", name, c.key, n, c.project)
			}
			wantComing(t, h, name, c.scope)
			if !strings.Contains(h.plain(), "Starting a shell") || !strings.Contains(scopeTitle(h), "› New shell") {
				t.Errorf("%s, %s: nothing says it's starting:\n%s", name, c.key, h.plain())
			}
			bring(h, ownShell("s1", c.project, "zsh", 20))
			wantShell(t, h, name+", it came", c.scope, "s1")
			wantKeyTo(t, h, name, "s1")
			wantOn(t, h, "pa", "a1", name)
			if title := scopeTitle(h); !strings.Contains(title, " › zsh ") {
				t.Errorf("%s, %s: the title is %q", name, c.key, title)
			}
		}
	}
	// A new Claude is a session still, and the float gives way to it.
	h := listWindow(t, "a1")
	h.press(`ctrl+\`, "ctrl+b", "c")
	wantNone(t, h, "prefix c")
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "claude" || n.FloatShell {
		t.Errorf("prefix c sent %+v", n)
	}
}

// Each float has its own shells, then its pins, in order, and no plugin's
// space. A shell whose project isn't there is with the global ones, so there's
// always a float that has it.
func TestShellsOfAnotherProjectDontShow(t *testing.T) {
	h := listWindow(t, "a1")
	bring(h, pinOf("pa1", "a2", "p1", "panic: oops", 20), ownShell("sa2", "pa", "htop", 23), ownShell("sa1", "pa", "zsh", 21),
		ownShell("sb", "pb", "make", 22), ownShell("sg", "", "top", 24), pinOf("pl", "l1", "p2", "a line", 19),
		notesOf("n1", "a1", 18), ownShell("lost", "gone", "zsh", 25))
	h.press(`ctrl+\`)
	if got, want := columnKeys(h), []string{"harness", "notes", "forum", "board", "sa1", "sa2", "pa1"}; !slices.Equal(got, want) {
		t.Errorf("Alpha's float has %q, want %q", got, want)
	}
	h.press("ctrl+|")
	if got, want := columnKeys(h), []string{"harness", "notifications", "settings", "sg", "lost", "pl"}; !slices.Equal(got, want) {
		t.Errorf("the global float has %q, want %q", got, want)
	}
	if n := len(h.m.FloatingSpaceTabs()); n != 7 {
		t.Errorf("FloatingSpaceTabs has %d, want every shell and pin", n)
	}
	h.press("ctrl+|")
	h.m.goToTab("b1")
	h.follow(h.m.allWithFloats())
	h.press(`ctrl+\`)
	if got, want := columnKeys(h), []string{"harness", "notes", "forum", "board", "sb"}; !slices.Equal(got, want) {
		t.Errorf("Beta's float has %q, want %q", got, want)
	}
	// Next, previous and the numbers go through them all.
	for _, c := range [][]string{{"ctrl+shift+p", "sb"}, {"ctrl+shift+p", "board"}, {"ctrl+shift+n", "sb"}, {"ctrl+shift+n", "harness"}} {
		h.press(c[0])
		wantScope(t, h, c[0], ProjectFloat, c[1])
	}
	h.press("ctrl+b", "1")
	wantScope(t, h, "prefix 1", ProjectFloat, "harness")
	h.press("ctrl+b", "5")
	wantShell(t, h, "prefix 5", ProjectFloat, "sb")
	h.press("ctrl+b", "5")
	if h.m.notice != "Already on make" {
		t.Errorf("prefix 5 again: notice %q", h.m.notice)
	}
	// Closed and opened again it's on the shell it was last on.
	h.press(`ctrl+\`, `ctrl+\`)
	wantShell(t, h, "opened again", ProjectFloat, "sb")
	h.srv.none(t, protocol.TypeNew)
}

// allWithFloats is every tab the server last listed but the panels'.
func (m *Model) allWithFloats() []protocol.TabInfo {
	return append(slices.Clone(m.allTabs), m.floats...)
}

// What's typed while a shell is made is for that one. It goes nowhere once A
// has gone to another tab, asked for another shell or closed the float, and
// the shell then doesn't come to the front by itself.
func TestKeysHeldForANewShell(t *testing.T) {
	s1, s2, s3 := ownShell("s1", "pa", "zsh", 20), ownShell("s2", "pa", "zsh", 21), ownShell("s3", "pa", "zsh", 22)
	open := func() *harness {
		h := listWindow(t, "a1")
		bring(h, s1)
		h.m.goToShell("s1")
		wantShell(t, h, "before", ProjectFloat, "s1")
		h.srv.take()
		h.press("ctrl+t")
		return h
	}
	h := open()
	h.press("l", "s")
	h.update(tea.PasteMsg{Content: "pasted"})
	if sent := h.srv.take(); len(keysTo(sent)) != 0 {
		t.Fatalf("sent %+v before it came", sent)
	}
	bring(h, s1, s2)
	wantShell(t, h, "it came", ProjectFloat, "s2")
	sent := h.srv.take()
	if got := keysTo(sent); !slices.Equal(got, []string{"s2", "s2"}) {
		t.Fatalf("the keys went to %q, want both to s2", got)
	}
	if last := sent[len(sent)-1]; last.Type != protocol.TypePaste || last.Tab != "s2" {
		t.Errorf("last sent %+v, want the paste to s2", last)
	}

	for name, c := range map[string]struct {
		away func(h *harness)
		on   string // where the float is then, "-" for closed
	}{
		"another tab":  {func(h *harness) { h.press("ctrl+b", "1") }, "harness"},
		"back to s1":   {func(h *harness) { clickRow(t, h, "5 ⌗") }, "s1"},
		"next":         {func(h *harness) { h.press("ctrl+shift+n") }, "harness"}, // from s1, where it was asked for
		"closed":       {func(h *harness) { h.press(`ctrl+\`) }, "-"},
		"prefix x":     {func(h *harness) { h.press("ctrl+b", "x") }, "-"},
		"global float": {func(h *harness) { h.press("ctrl+|") }, "harness"},
	} {
		h := open()
		h.press("r", "m")
		c.away(h)
		h.srv.take()
		bring(h, s1, s2)
		if got := keysTo(h.srv.take()); len(got) != 0 {
			t.Errorf("%s: what was held went to %q", name, got)
		}
		on := "-"
		if f := h.m.openScope(); f != nil {
			on = f.on
		}
		if on != c.on {
			t.Errorf("%s: the float is on %q, want %q", name, on, c.on)
		}
	}

	// Two asked for one after the other: the last one shows, and each gets what
	// was typed for it, whichever comes first.
	for _, secondFirst := range []bool{false, true} {
		h = open()
		h.srv.silent = true
		first := h.srv.last(t, protocol.TypeNew).ID
		h.press("a", "ctrl+t", "b")
		second := h.srv.last(t, protocol.TypeNew).ID
		bring(h, s1, s2, s3)
		answers := []protocol.Message{{Type: protocol.TypeNew, ID: first, Tab: "s2"}, {Type: protocol.TypeNew, ID: second, Tab: "s3"}}
		if secondFirst {
			slices.Reverse(answers)
		}
		h.srv.take()
		h.server(answers[0])
		if secondFirst {
			wantShell(t, h, "the second came first", ProjectFloat, "s3")
		} else {
			wantComing(t, h, "the first of two", ProjectFloat)
		}
		h.server(answers[1])
		wantShell(t, h, "both came", ProjectFloat, "s3")
		if to := typedFor(h.srv.take()); len(to) != 2 || to["s2"] != "a" || to["s3"] != "b" {
			t.Errorf("second first %v: what was typed went to %v, want a to s2 and b to s3", secondFirst, to)
		}
		wantKeyTo(t, h, "both came", "s3")
	}

	// One of the two refused, late, ended at once or cut off: what was typed
	// for it goes nowhere, and the other still gets its own.
	for name, c := range map[string]struct {
		ends   func(h *harness, first, second string)
		says   string
		on     string
		s2, s3 string
	}{
		"the first refused": {func(h *harness, first, second string) {
			h.server(protocol.Message{Type: protocol.TypeError, ID: first, Text: "no room"})
			h.server(protocol.Message{Type: protocol.TypeNew, ID: second, Tab: "s3"})
		}, "1 character not sent. no room", "s3", "", "b"},
		"the second refused": {func(h *harness, first, second string) {
			h.server(protocol.Message{Type: protocol.TypeError, ID: second, Text: "no room"})
			h.server(protocol.Message{Type: protocol.TypeNew, ID: first, Tab: "s2"})
		}, "1 character not sent. no room. " + typeAgain, "s1", "a", ""},
		"the first ended": {func(h *harness, first, second string) {
			h.server(protocol.Message{Type: protocol.TypeNew, ID: first, Tab: "gone"})
			h.server(protocol.Message{Type: protocol.TypeNew, ID: second, Tab: "s3"})
		}, "1 character not sent. " + newTabEnded, "s3", "", "b"},
		"the first late": {func(h *harness, first, second string) {
			h.server(protocol.Message{Type: protocol.TypeNew, ID: second, Tab: "s3"})
			h.m.now = func() time.Time { return time.Now().Add(awaitFor) }
			h.update(tabLateMsg{})
			h.server(protocol.Message{Type: protocol.TypeNew, ID: first, Tab: "s2"})
		}, "1 character not sent. " + newTabLate, "s3", "", "b"},
		"a reconnect": {func(h *harness, first, second string) {
			h.update(reconnectedMsg{h.srv})
			bring(h, s1, s2, s3)
			h.server(protocol.Message{Type: protocol.TypeNew, ID: first, Tab: "s2"})
		}, "2 characters not sent. " + newTabLate + ". " + typeAgain, "s1", "", ""},
	} {
		h = open()
		h.srv.silent = true
		first := h.srv.last(t, protocol.TypeNew).ID
		h.press("a", "ctrl+t", "b")
		second := h.srv.last(t, protocol.TypeNew).ID
		bring(h, s1, s2, s3)
		h.srv.take()
		c.ends(h, first, second)
		to := typedFor(h.srv.take())
		if to["s2"] != c.s2 || to["s3"] != c.s3 || to["s1"] != "" {
			t.Errorf("%s: what was typed went to %v", name, to)
		}
		wantShell(t, h, name, ProjectFloat, c.on)
		if h.m.notice != c.says {
			t.Errorf("%s: notice %q, want %q", name, h.m.notice, c.says)
		}
	}

	// Another window's shell isn't the one asked for.
	h = open()
	h.srv.silent = true
	h.press("x")
	bring(h, s1, s2)
	wantComing(t, h, "someone else's shell", ProjectFloat)
	if got := keysTo(h.srv.take()); len(got) != 0 {
		t.Fatalf("with someone else's shell a key went to %q", got)
	}

	// Typing past what's kept says so.
	h = open()
	h.update(tea.PasteMsg{Content: strings.Repeat("x", heldMax+1)})
	if !strings.Contains(h.m.notice, "still starting") {
		t.Errorf("past what's kept: notice %q", h.m.notice)
	}
}

// Refused, never coming, ended at once or cut off by a reconnect, the float
// goes back to the tab A asked from. What was typed for it goes nowhere, nor
// does what A types straight after.
func TestNewShellRefusedGoesBack(t *testing.T) {
	s1, s2 := ownShell("s1", "pa", "zsh", 20), ownShell("s2", "pa", "htop", 21)
	for name, c := range map[string]struct {
		ends func(h *harness)
		says string
	}{
		"refused": {func(h *harness) { refuse(h, "no room") }, "no room. " + typeAgain},
		"late": {func(h *harness) {
			h.m.now = func() time.Time { return time.Now().Add(awaitFor) }
			h.update(tabLateMsg{})
		}, newTabLate + ". " + typeAgain},
		"ended at once": {func(h *harness) {
			h.server(protocol.Message{Type: protocol.TypeNew, ID: h.srv.last(t, protocol.TypeNew).ID, Tab: "gone"})
		}, newTabEnded + ". " + typeAgain},
		"reconnected": {func(h *harness) {
			h.update(reconnectedMsg{h.srv})
			bring(h, s1, s2)
		}, newTabLate + ". " + typeAgain},
	} {
		for _, from := range []string{"s2", "harness"} {
			h := listWindow(t, "a1")
			bring(h, s1, s2)
			h.m.OpenScope(ProjectFloat, from)
			h.press("ctrl+t", "q")
			c.ends(h)
			wantScope(t, h, name, ProjectFloat, from)
			if want := "1 character not sent. " + c.says; h.m.notice != want {
				t.Errorf("%s: notice %q, want %q", name, h.m.notice, want)
			}
			h.srv.none(t, protocol.TypeKey)
			wantKeyTo(t, h, name+", still typing", "")
			h.rests()
			wantKeyTo(t, h, name+", after a pause", h.m.openScope().found(h.m))
		}
	}
	// The one A asked from has ended too: what's next to it shows.
	h := listWindow(t, "a1")
	bring(h, s1, s2)
	h.m.goToShell("s1")
	h.press("ctrl+t")
	ask := h.srv.last(t, protocol.TypeNew)
	bring(h, s2)
	wantComing(t, h, "s1 ended", ProjectFloat)
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "no"})
	wantShell(t, h, "refused with s1 gone", ProjectFloat, "s2")
	// A refusal of one A has asked past changes nothing.
	h.press("ctrl+t")
	first := h.srv.last(t, protocol.TypeNew)
	h.press("ctrl+t")
	h.server(protocol.Message{Type: protocol.TypeError, ID: first.ID, Text: "no"})
	wantComing(t, h, "the first of two refused", ProjectFloat)
}

// Prefix x asks before it ends a shell something runs in. An idle one and a
// pin, which only shows text, close at once. The window leaves a shell before
// it's closed, so the server has no focus to move.
func TestCloseShellAsksWhenRunning(t *testing.T) {
	busy, idle := ownShell("s1", "pa", "npm run dev", 20), ownShell("s2", "pa", "zsh", 21)
	busy.Running = true
	pin := pinOf("p1", "a1", "pin1", "panic: oops", 22)
	open := func(id string) *harness {
		h := listWindow(t, "a1")
		bring(h, busy, idle, pin)
		h.m.goToShell(id)
		wantShell(t, h, "before", ProjectFloat, id)
		h.srv.take()
		h.press("ctrl+b", "x")
		return h
	}
	h := open("s1")
	h.srv.none(t, protocol.TypeClose)
	if !strings.Contains(h.plain(), "Close npm run dev?") {
		t.Fatalf("no question:\n%s", h.plain())
	}
	h.arm()
	h.press("n")
	wantShell(t, h, "kept", ProjectFloat, "s1")
	h.srv.none(t, protocol.TypeClose)
	h.press("ctrl+b", "x")
	h.arm()
	h.srv.take()
	h.press("y")
	wantShell(t, h, "closed", ProjectFloat, "s2")
	if sent := h.srv.take(); len(sent) != 2 || sent[0].Type != protocol.TypeShow || sent[0].Focused != "s2" || sent[1].Type != protocol.TypeClose || sent[1].Tab != "s1" {
		t.Fatalf("sent %+v, want a show of s2 and then s1 closed", sent)
	}
	bring(h, busy, idle, pin) // it's still exiting
	if got := columnKeys(h); slices.Contains(got, "s1") {
		t.Errorf("the column has %q, with s1 closing", got)
	}
	wantKeyTo(t, h, "still exiting", "s2")

	for id, next := range map[string]string{"s2": "p1", "p1": "s2"} {
		h := open(id)
		if c := h.srv.last(t, protocol.TypeClose); c.Tab != id || h.m.mode == modeConfirm {
			t.Errorf("%s: sent %+v, mode %v; want it closed with no question", id, c, h.m.mode)
		}
		wantShell(t, h, id+" closed", ProjectFloat, next)
	}

	// One that won't close is back in the column after a while.
	h = open("s2")
	h.m.now = func() time.Time { return time.Now().Add(spaceClosingFor) }
	bring(h, busy, idle, pin)
	if got := columnKeys(h); !slices.Contains(got, "s2") {
		t.Errorf("s2 didn't close, and the column has %q", got)
	}
	// What was running ended while the question was up: there's nothing to close.
	h = open("s1")
	bring(h, idle, pin)
	h.arm()
	h.srv.take()
	h.press("y")
	h.srv.none(t, protocol.TypeClose)
}

// Prefix x on a permanent tab puts the float away. The tab stays.
func TestClosingAPermanentTabClosesTheFloat(t *testing.T) {
	for _, k := range []string{`ctrl+\`, "ctrl+|"} {
		h := listWindow(t, "a1")
		bring(h, ownShell("s1", "pa", "zsh", 20), ownShell("s2", "", "zsh", 21))
		h.press(k, "ctrl+b", "x")
		wantNone(t, h, k)
		h.srv.none(t, protocol.TypeClose)
		if h.m.mode != modeTab {
			t.Errorf("%s: mode %v, want nothing asked", k, h.m.mode)
		}
		wantOn(t, h, "pa", "a1", k)
	}
}

// When the shell showing ends, the next one shows, then the one before, and
// the harness after the last. What A was typing in it stops there.
func TestShellEndingShowsTheNext(t *testing.T) {
	for _, c := range []struct {
		scope            FloatScope
		project, harness string
	}{{ProjectFloat, "pa", "am"}, {GlobalFloat, "", "h"}} {
		s1, s2, s3 := ownShell("s1", c.project, "zsh", 20), ownShell("s2", c.project, "htop", 21), ownShell("s3", c.project, "make", 22)
		h := listWindow(t, "a1")
		bring(h, s1, s2, s3)
		h.m.goToShell("s2")
		h.press("x")
		bring(h, s1, s3)
		wantShell(t, h, "s2 ended", c.scope, "s3")
		if h.m.notice != "htop ended. "+typeAgain {
			t.Errorf("s2 ended: notice %q", h.m.notice)
		}
		wantKeyTo(t, h, "s2 ended as A typed", "")
		h.rests()
		wantKeyTo(t, h, "once A has paused", "s3")
		h.stoppedTyping()
		bring(h, s1)
		wantShell(t, h, "s3 ended", c.scope, "s1")
		wantKeyTo(t, h, "s3 ended with A not typing", "s1")
		h.srv.take()
		bring(h)
		wantScope(t, h, "the last ended", c.scope, "harness")
		if c.scope == GlobalFloat {
			answerHarness(h, h.srv.last(t, protocol.TypeHarness), "h")
		}
		wantKeyTo(t, h, "the last ended as A typed", "")
		h.rests()
		wantKeyTo(t, h, "once A has paused", c.harness)
		wantOn(t, h, "pa", "a1", "the last ended")

		// A ended it: the keys work at once.
		h = listWindow(t, "a1")
		bring(h, s1, s2)
		h.m.goToShell("s1")
		h.press("e", "enter")
		bring(h, s2)
		wantKeyTo(t, h, "ended with enter", "s2")
	}

	// A new one A never pressed enter in, that ends at once, goes back to where
	// A asked from. One that has been there a while is like any other.
	h := listWindow(t, "a1")
	s1, s2 := ownShell("s1", "pa", "zsh", 20), ownShell("s2", "pa", "zsh", 21)
	bring(h, s1)
	h.press(`ctrl+\`, "ctrl+t")
	bring(h, s1, s2)
	wantShell(t, h, "a new one", ProjectFloat, "s2")
	bring(h, s1)
	wantScope(t, h, "it ended at once", ProjectFloat, "harness")
	if h.m.notice != newTabEnded+". "+typeAgain {
		t.Errorf("it ended at once: notice %q", h.m.notice)
	}

	h = listWindow(t, "a1")
	step := h.clock()
	s3 := ownShell("s3", "pa", "make", 22)
	bring(h, s1)
	h.press(`ctrl+\`, "ctrl+t")
	bring(h, s1, s2)
	bring(h, s1, s2, s3)
	step(typingFor)
	bring(h, s1, s3)
	wantShell(t, h, "it ended later", ProjectFloat, "s3")

	// A pin goes with its session when that moves to another project.
	h = listWindow(t, "a1")
	pin := pinOf("p1", "a2", "pin1", "panic: oops", 22)
	bring(h, pin)
	h.m.goToShell("p1")
	h.press("x")
	tabs := append(slices.Clone(listTabs), pin)
	tabs[tabIndex(tabs, "a2")].ProjectID = "pb"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pa"})
	wantScope(t, h, "its session moved", ProjectFloat, "harness")
	wantKeyTo(t, h, "its session moved as A typed", "")
}

// The global shells go on without the main harness, and the float stays on
// one when the harness ends.
func TestGlobalShellsOutliveTheHarness(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := ownShell("s1", "", "zsh", 20)
	bring(h, s1)
	h.m.goToShell("s1")
	without(h, "h", s1)
	wantShell(t, h, "the harness ended", GlobalFloat, "s1")
	h.srv.none(t, protocol.TypeHarness)
	wantKeyTo(t, h, "the harness ended", "s1")
	h.press("ctrl+t")
	if n := h.srv.last(t, protocol.TypeNew); !n.FloatShell || n.Project != "" {
		t.Errorf("with no harness ctrl+t sent %+v", n)
	}
}

// A pin opens in the float of the project its session is in, or the global
// one for a top level session, and is asked for when its tab isn't there.
// What's typed for it goes nowhere when it doesn't come.
func TestPinOpensInItsProjectsFloat(t *testing.T) {
	for _, c := range []struct {
		on      string
		scope   FloatScope
		project string
		column  []string
	}{
		{"a1", ProjectFloat, "pa", []string{"harness", "notes", "forum", "board", "s1", "p1"}},
		{"l1", GlobalFloat, "", []string{"harness", "notifications", "settings", "s1", "p1"}},
	} {
		for _, over := range []string{"", `ctrl+\`, "ctrl+|"} {
			h := listWindow(t, c.on)
			s1, pin := ownShell("s1", c.project, "zsh", 30), pinOf("p1", c.on, "pin1", "panic: oops", 21)
			bring(h, s1)
			if over != "" {
				h.press(over)
			}
			h.srv.take()
			h.m.openPin(c.on, "pin1")
			sent := h.srv.take()
			news := newMessages(sent)
			if len(news) != 1 || news[0].FloatOf != c.on || news[0].Pin != "pin1" || news[0].FloatShell {
				t.Fatalf("on %s: sent %+v, want its pin", c.on, news)
			}
			if over == "" && slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeHarness }) {
				t.Errorf("on %s: the main harness was asked for", c.on)
			}
			wantComing(t, h, c.on, c.scope)
			h.press("q")
			bring(h, s1, pin)
			wantShell(t, h, c.on+", it came", c.scope, "p1")
			if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"p1"}) {
				t.Errorf("on %s: the key went to %q", c.on, got)
			}
			if got := columnKeys(h); !slices.Equal(got, c.column) {
				t.Errorf("on %s: the column has %q, want %q", c.on, got, c.column)
			}
			h.press("ctrl+b", "2")
			h.m.openPin(c.on, "pin1")
			wantShell(t, h, "there already", c.scope, "p1")
			h.srv.none(t, protocol.TypeNew)
		}
	}
	h := listWindow(t, "a1")
	h.m.openPin("a1", "pin1")
	h.press("q")
	refuse(h, "that pin has gone")
	wantNone(t, h, "refused with no float before it")
	if h.m.notice != "1 character not sent. that pin has gone. "+typeAgain {
		t.Errorf("notice %q", h.m.notice)
	}
	wantKeyTo(t, h, "refused", "")
}

// Going to a shell of another project takes the window there first, to the
// tab the server says, and opens the float once it's there. What A types
// meanwhile is the shell's.
func TestGoToAShellInAnotherProject(t *testing.T) {
	sb := ownShell("sb", "pb", "zsh", 20)
	open := func() *harness {
		h := listWindow(t, "a1")
		bring(h, sb)
		h.press("ctrl+|") // it gives way
		h.srv.take()
		h.m.goToShell("sb")
		return h
	}
	h := open()
	if p := h.srv.last(t, protocol.TypeProject); p.Project != "pb" {
		t.Fatalf("asked for project %q, want pb", p.Project)
	}
	wantNone(t, h, "on the way")
	h.press("l", "s")
	moveTo(h, "pb", sb)
	wantNone(t, h, "at the list")
	if sent := h.srv.take(); len(keysTo(sent)) != 0 || len(showsIn(sent)) != 0 {
		t.Fatalf("before the window is there it sent %+v", sent)
	}
	land(h, "b1")
	wantShell(t, h, "there", ProjectFloat, "sb")
	wantOn(t, h, "pb", "b1", "going to sb")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"sb", "sb"}) {
		t.Fatalf("the keys went to %q, want both to sb", got)
	}
	h.press(`ctrl+\`)
	wantKeyTo(t, h, "closed", "b1")

	// A has gone elsewhere: it never opens.
	for name, away := range map[string]func(h *harness){
		"a tab":       func(h *harness) { h.m.SelectTab("a2") },
		"a project":   func(h *harness) { h.m.SelectProject("pc") },
		"a float":     func(h *harness) { h.press("ctrl+|") },
		"a new tab":   func(h *harness) { h.press("ctrl+t") },
		"a column":    func(h *harness) { h.press("ctrl+shift+h") },
		"the palette": func(h *harness) { h.press("ctrl+alt+p") },
		"too long ago": func(h *harness) {
			h.m.now = func() time.Time { return time.Now().Add(awaitFor) }
			h.update(tabLateMsg{})
		},
	} {
		h := open()
		away(h)
		moveTo(h, "pb", sb)
		land(h, "b1")
		if f := h.m.openScope(); f != nil && f.on == "sb" {
			t.Errorf("%s: the shell opened all the same", name)
		}
		h.press("esc", "esc")
		h.update(nil)
		if f := h.m.openScope(); f != nil && f.on == "sb" {
			t.Errorf("%s: the shell opened later", name)
		}
	}
	// A window with no room for it stays where it is.
	h = listWindow(t, "a1")
	bring(h, sb)
	h.update(tea.WindowSizeMsg{Width: 120, Height: 6})
	h.srv.take()
	h.m.goToShell("sb")
	h.srv.none(t, protocol.TypeProject)
	if h.m.notice != "The window is too small for the project float" {
		t.Errorf("too small: notice %q", h.m.notice)
	}
}

// The server's ask to go to a shell opens its float on it, in place of
// another one, and from another project once the window is there.
func TestShellMessageOpensItsFloat(t *testing.T) {
	sa, sb, sg := ownShell("sa", "pa", "zsh", 20), ownShell("sb", "pb", "zsh", 21), ownShell("sg", "", "zsh", 22)
	for _, over := range []string{"", `ctrl+\`, "ctrl+|"} {
		for _, c := range []struct {
			id, project string
			scope       FloatScope
		}{{"sa", "pa", ProjectFloat}, {"sg", "", GlobalFloat}} {
			h := listWindow(t, "a1")
			bring(h, sa, sb, sg)
			if over != "" {
				h.press(over)
			}
			if over == "ctrl+|" {
				answerHarness(h, h.srv.last(t, protocol.TypeHarness), "h")
			}
			goesToShell(h, c.id, c.project)
			wantShell(t, h, "goto "+c.id, c.scope, c.id)
			wantOn(t, h, "pa", "a1", "goto "+c.id)
			h.srv.none(t, protocol.TypeProject)
		}
		h := listWindow(t, "a1")
		bring(h, sa, sb, sg)
		if over != "" {
			h.press(over)
		}
		if over == "ctrl+|" {
			answerHarness(h, h.srv.last(t, protocol.TypeHarness), "h")
		}
		goesToShell(h, "sb", "pb")
		if p := h.srv.last(t, protocol.TypeProject); p.Project != "pb" {
			t.Fatalf("asked for project %q, want pb", p.Project)
		}
		moveTo(h, "pb", sa, sb, sg)
		land(h, "b1")
		wantShell(t, h, "goto sb", ProjectFloat, "sb")
		wantKeyTo(t, h, "goto sb", "sb")
	}
	h := listWindow(t, "a1")
	goesToShell(h, "gone", "pb")
	wantNone(t, h, "a shell that isn't there")
	h.srv.none(t, protocol.TypeProject)
}

// While A types, in a session, a float or the palette, an agent's goto to a
// shell waits: neither the window nor the float moves until they've stopped.
func TestShellMessageWaitsForTyping(t *testing.T) {
	sa, sb := ownShell("sa", "pa", "zsh", 20), ownShell("sb", "pb", "zsh", 21)
	for in, c := range map[string]struct {
		open, done func(h *harness)
		tab        string
	}{
		"a session":   {func(h *harness) {}, func(h *harness) {}, "a1"},
		"a float":     {func(h *harness) { h.press(`ctrl+\`) }, func(h *harness) { h.press("enter") }, "am"},
		"the palette": {func(h *harness) { h.press("ctrl+alt+p") }, func(h *harness) { h.press("esc", "esc") }, ""},
	} {
		for _, to := range []struct{ id, project string }{{"sa", "pa"}, {"sb", "pb"}} {
			t.Run(in+" to "+to.id, func(t *testing.T) {
				h := listWindow(t, "a1")
				step := h.clock()
				bring(h, sa, sb)
				c.open(h)
				typeText(h, "al")
				up := h.m.OpenFloatNow()
				h.srv.take()
				goesToShell(h, to.id, to.project)
				typeText(h, "pha")
				sent := h.srv.take()
				if h.m.OpenFloatNow() != up || slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeProject }) {
					t.Fatalf("it moved as A typed: %v open, sent %+v", h.m.OpenFloatNow(), sent)
				}
				if typed := typedFor(sent); c.tab != "" && typed[c.tab] != "pha" {
					t.Fatalf("what was typed went to %v, want pha to %s", typed, c.tab)
				}
				c.done(h)
				step(typingFor)
				h.update(typingOverMsg{})
				if to.id == "sb" {
					if p := h.srv.last(t, protocol.TypeProject); p.Project != "pb" {
						t.Fatalf("asked for project %q, want pb", p.Project)
					}
					moveTo(h, "pb", sa, sb)
					land(h, "b1")
				}
				wantShell(t, h, "once A has stopped", ProjectFloat, to.id)
			})
		}
	}

	// A starts typing in the session the window went to: the float waits for
	// that too.
	h := listWindow(t, "a1")
	step := h.clock()
	bring(h, sb)
	goesToShell(h, "sb", "pb")
	moveTo(h, "pb", sb)
	h.press("x")
	land(h, "b1")
	h.rests()
	h.press("y")
	h.update(nil)
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s opened as A typed", f.Name())
	}
	step(typingFor)
	h.update(typingOverMsg{})
	wantShell(t, h, "after the typing there", ProjectFloat, "sb")

	// However long that is: the wait for the window was over when it landed.
	h = listWindow(t, "a1")
	step = h.clock()
	bring(h, sb)
	goesToShell(h, "sb", "pb")
	moveTo(h, "pb", sb)
	h.press("x")
	land(h, "b1")
	h.rests()
	for range 5 {
		h.press("y")
		step(awaitFor / 4)
		h.update(tabLateMsg{})
		if cmd := h.m.lateTick(); cmd != nil {
			t.Fatal("it wakes the window again and again for a shell that can't be late")
		}
		wantNone(t, h, "as A types on")
	}
	step(typingFor)
	h.update(typingOverMsg{})
	wantShell(t, h, "after the long typing there", ProjectFloat, "sb")

	// One that has ended by then opens nothing.
	h = listWindow(t, "a1")
	step = h.clock()
	bring(h, sb)
	typeText(h, "al")
	goesToShell(h, "sb", "pb")
	bring(h)
	step(typingFor)
	h.update(typingOverMsg{})
	wantNone(t, h, "it ended while A typed")
	h.srv.none(t, protocol.TypeProject)
}

// A asks for a shell and types for it: an agent's goto, from before or after,
// waits for the shell to come and for the typing in it.
func TestShellMessageWaitsForANewShell(t *testing.T) {
	s1, s2 := ownShell("s1", "pa", "zsh", 20), ownShell("s2", "pa", "zsh", 21)
	sa, sb := ownShell("sa", "pa", "zsh", 30), ownShell("sb", "pb", "zsh", 31)
	for _, to := range []struct{ id, project string }{{"sa", "pa"}, {"sb", "pb"}} {
		for _, gotoFirst := range []bool{true, false} {
			for _, slow := range []bool{false, true} { // the shell takes longer to come than A is typing for
				for _, held := range []string{"rm", ""} { // typed before it came, or only after
					t.Run(fmt.Sprintf("%s, goto first %v, slow %v, held %q", to.id, gotoFirst, slow, held), func(t *testing.T) {
						h := listWindow(t, "a1")
						step := h.clock()
						bring(h, s1, sa, sb)
						h.m.goToShell("s1")
						h.srv.take()
						typeText(h, "al")
						if gotoFirst {
							goesToShell(h, to.id, to.project)
						}
						h.press("ctrl+t")
						if !gotoFirst {
							goesToShell(h, to.id, to.project)
						}
						typeText(h, held)
						wantComing(t, h, "before it came", ProjectFloat)
						if slow {
							step(typingFor)
							h.update(typingOverMsg{})
							wantComing(t, h, "still before it came", ProjectFloat)
						}
						bring(h, s1, s2, sa, sb)
						wantShell(t, h, "it came", ProjectFloat, "s2")
						step(typingFor - time.Second)
						h.update(typingOverMsg{})
						typeText(h, " -i")
						sent := h.srv.take()
						if got := typedFor(sent); len(got) != 2 || got["s1"] != "al" || got["s2"] != held+" -i" {
							t.Fatalf("what A typed went to %v", got)
						}
						if slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeProject }) {
							t.Fatal("the window set off as A typed")
						}
						h.press("enter") // or it's half typed
						step(typingFor)
						h.update(typingOverMsg{})
						if to.id == "sb" {
							moveTo(h, "pb", s1, s2, sa, sb)
							land(h, "b1")
						}
						wantShell(t, h, "once A has stopped", ProjectFloat, to.id)
					})
				}
			}
		}
	}
}

// A project with nothing open in it has a float too.
func TestGoToAShellInAnEmptyProject(t *testing.T) {
	sc := ownShell("sc", "pc", "zsh", 20)
	for name, ask := range map[string]func(h *harness){
		"A":        func(h *harness) { h.m.goToShell("sc") },
		"an agent": func(h *harness) { goesToShell(h, "sc", "pc") },
	} {
		h := listWindow(t, "a1")
		bring(h, sc)
		h.srv.take()
		ask(h)
		if p := h.srv.last(t, protocol.TypeProject); p.Project != "pc" {
			t.Fatalf("%s: asked for project %q, want pc", name, p.Project)
		}
		wantNone(t, h, name+", on the way")
		moveTo(h, "pc", sc)
		wantShell(t, h, name, ProjectFloat, "sc")
		wantNotPulledToATab(t, h)
		wantKeyTo(t, h, name, "sc")
		if !h.m.nothingOpen() || h.m.project != "pc" {
			t.Errorf("%s: in %q with %q open", name, h.m.project, h.m.Selection().Tab)
		}
	}
}

// wantNotPulledToATab checks that no show sent has a session under the float.
func wantNotPulledToATab(t *testing.T, h *harness) {
	t.Helper()
	for _, s := range showsIn(h.srv.take()) {
		if !strings.HasPrefix(s, "-+") && s != ":" {
			t.Fatalf("the show %q takes the window back", s)
		}
	}
}

// A shell that has gone before the window arrives opens nothing, and what was
// typed for it goes nowhere.
func TestGoToAShellThatEnds(t *testing.T) {
	sb := ownShell("sb", "pb", "zsh", 20)
	h := listWindow(t, "a1")
	bring(h, sb)
	h.m.goToShell("sb")
	h.press("l")
	moveTo(h, "pb")
	if h.m.notice != "1 character not sent. That shell has ended. "+typeAgain {
		t.Errorf("notice %q", h.m.notice)
	}
	h.srv.take()
	land(h, "b1")
	wantNone(t, h, "the shell ended on the way")
	if got := keysTo(h.srv.take()); len(got) != 0 {
		t.Errorf("what was typed went to %q", got)
	}
	// Gone before A asked.
	h = listWindow(t, "a1")
	h.m.goToShell("sb")
	wantNone(t, h, "a shell that isn't there")
	h.srv.none(t, protocol.TypeProject)
}

// A window opens on a shell that waits on A: a global one over the top level's
// first tab, and a project's in its project. The server names the shell.
func TestStartOnAWaitingShell(t *testing.T) {
	sg, sb, sc := ownShell("sg", "", "claude", 20), ownShell("sb", "pb", "claude", 21), ownShell("sc", "pc", "claude", 22)
	for _, openOn := range []string{"", "its own"} {
		named := func(id string) string {
			if openOn == "" {
				return ""
			}
			return id
		}
		h := newWindow(t, named("sg"))
		h.first(append(quietTabs(), needsYou(sg, 1), sb))
		wantShell(t, h, "a global one", GlobalFloat, "sg")
		wantOn(t, h, "", "l1", "opening on sg")
		h.srv.none(t, protocol.TypeHarness)
		h.press("ctrl+|")
		h.first(append(quietTabs(), needsYou(sg, 1), sb))
		wantNone(t, h, "at a later list")

		h = newWindow(t, named("sb"))
		h.first(append(quietTabs(), sg, needsYou(sb, 1)))
		if p := h.srv.last(t, protocol.TypeProject); p.Project != "pb" {
			t.Fatalf("asked for project %q, want pb", p.Project)
		}
		wantNone(t, h, "before it's in pb")
		moveTo(h, "pb", sg, needsYou(sb, 1))
		land(h, "b1")
		wantShell(t, h, "a project's", ProjectFloat, "sb")
		wantOn(t, h, "pb", "b1", "opening on sb")

		h = newWindow(t, named("sc"))
		h.first(append(quietTabs(), needsYou(sc, 1)))
		moveTo(h, "pc", needsYou(sc, 1))
		wantShell(t, h, "an empty project's", ProjectFloat, "sc")
	}

	// Another tab that has waited longer is what it opens on, and the main
	// harness is still the harness.
	h := newWindow(t, "")
	h.first(append(waiting("b3"), needsYou(sg, 9)))
	wantNone(t, h, "b3 waits longer")
	wantOn(t, h, "", "b3", "b3 waits longer")
	h = newWindow(t, "h")
	h.first(append(waiting("h"), needsYou(sg, 5)))
	wantScope(t, h, "the harness waits longest", GlobalFloat, "harness")

	// The size can come after the tabs.
	h = &harness{t: t, srv: newFake()}
	h.m = New(h.srv, Options{Settings: testSettings(t), Home: "/home/me", NeedsYou: "sg"})
	h.first(append(quietTabs(), needsYou(sg, 1)))
	wantNone(t, h, "with no size")
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	wantShell(t, h, "once it has a size", GlobalFloat, "sg")
}

// A project float opened just after A picked an empty project stays as the
// project's list comes, with nothing typed in it. One of the project they
// left doesn't.
func TestFloatOpenedOnTheWayToAnEmptyProjectStays(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.SelectProject("pc")
	h.press(`ctrl+\`)
	moveTo(h, "pc")
	wantScope(t, h, "at the list", ProjectFloat, "harness")
	if got := h.m.openScope().project; got != "pc" {
		t.Fatalf("it's the float of %q, want Gamma's", got)
	}
	h.press(`ctrl+\`)
	wantNone(t, h, "its key again")
	if !h.m.nothingOpen() {
		t.Errorf("on %q, want nothing open", h.m.Selection().Tab)
	}
	h = listWindow(t, "a1")
	h.press(`ctrl+\`)
	moveTo(h, "pc")
	wantNone(t, h, "taken from Alpha to Gamma")
}

// A shell whose Claude needs A, or flagged it, has the mark in its row in
// place of its own.
func TestWaitingShellHasItsMark(t *testing.T) {
	h := listWindow(t, "a1")
	lit := ownShell("s2", "pa", "logs", 21)
	lit.Look, lit.LookAt = "see this", 5
	bringQuiet(h, needsYou(ownShell("s1", "pa", "claude", 20), 1), lit, ownShell("s3", "pa", "zsh", 22))
	h.press(`ctrl+\`)
	p := h.plain()
	for _, want := range []string{" SHELLS", "5 ● claude", "6 ✦ logs", "7 ⌗ zsh", "+ New shell"} {
		if !strings.Contains(p, want) {
			t.Errorf("the column doesn't say %q:\n%s", want, p)
		}
	}
	// ctrl+shift+g goes round what waits, the shells too.
	h.m.toast = nil
	h.press("ctrl+shift+g")
	wantShell(t, h, "what needs A", ProjectFloat, "s1")
}

// The bottom bar has the shells' keys first and the way out last, each with
// what a click on it runs. Close shell is there only with one showing.
func TestShellHints(t *testing.T) {
	h := listWindow(t, "a1")
	bring(h, ownShell("s1", "pa", "zsh", 20), pinOf("p1", "a1", "pin1", "oops", 21))
	labels := func() (out []string) {
		for _, hint := range h.m.barHints() {
			out = append(out, hint.Label)
		}
		return out
	}
	h.press(`ctrl+\`)
	if got, want := labels(), []string{"new shell", "next tab", "previous tab", "copy mode", "more keys", "palette", "help", "close"}; !slices.Equal(got, want) {
		t.Errorf("on the harness the hints are %q, want %q", got, want)
	}
	h.press("ctrl+b", "5")
	if got, want := labels(), []string{"new shell", "close shell", "next tab", "previous tab", "copy mode", "more keys", "palette", "help", "close"}; !slices.Equal(got, want) {
		t.Errorf("on a shell the hints are %q, want %q", got, want)
	}
	h.srv.take()
	h.m.runHint(h.m.barHints()[1])
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "s1" {
		t.Errorf("a click on close shell closed %q", c.Tab)
	}
	if got := labels()[1]; got != "close pin" {
		t.Errorf("on a pin the second hint is %q", got)
	}
	h.m.runHint(Hint{Action: keys.NewTab})
	wantComing(t, h, "a click on new shell", ProjectFloat)
	hints := h.m.barHints()
	h.m.runHint(hints[len(hints)-1])
	wantNone(t, h, "a click on close")
}

// newMessages is the new messages in sent.
func newMessages(sent []protocol.Message) []protocol.Message {
	return slices.DeleteFunc(slices.Clone(sent), func(m protocol.Message) bool { return m.Type != protocol.TypeNew })
}

// A note open in nvim from before the notes were the project's shows beside
// the shells of its session's project, so A can save it. Closing it asks, as
// what's in it may not be saved. Other plugins' spaces don't show.
func TestOldNotesShowBesideTheShells(t *testing.T) {
	old := protocol.TabInfo{ID: "on", Name: "Notes", Kind: "command", FloatOf: "a1", Space: "notes/notes.notes", Running: true, Order: 20}
	asks := old
	asks.ID, asks.Space = "as", "notes/notes.asks"
	h := listWindow(t, "a1")
	bring(h, ownShell("s1", "pa", "zsh", 30), old, asks)
	h.press(`ctrl+\`, "ctrl+b", "5")
	wantShell(t, h, "the old notes", ProjectFloat, "on")
	if !strings.Contains(h.plain(), "5 ✎ Notes (old)") || !strings.Contains(h.plain(), "6 ⌗ zsh") {
		t.Errorf("the column doesn't list them:\n%s", h.plain())
	}
	h.srv.take()
	typeText(h, ":w")
	if got := typedFor(h.srv.take())["on"]; got != ":w" {
		t.Errorf("they got %q", got)
	}
	h.press("ctrl+b", "x")
	h.srv.none(t, protocol.TypeClose)
	h.arm()
	h.press("y")
	if m := h.srv.last(t, protocol.TypeClose); m.Tab != "on" {
		t.Errorf("closed %q", m.Tab)
	}
}
