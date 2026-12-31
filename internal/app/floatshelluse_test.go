package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

func TestFloatShellSameAcrossProjects(t *testing.T) {
	h := listWindow(t, "a1")
	s1, s2 := ownShell("s1", "", "zsh", 20), ownShell("s2", "", "go", 21)
	toggled(t, h, s1, s2)
	wantShell(t, h, "the first time", GlobalFloat, "s1")
	h.press("ctrl+shift+n")
	h.shells()
	moveTo(h, "pb", s1, s2)
	land(h, "b1")
	h.srv.take()
	h.shells()
	wantShell(t, h, "in pb", GlobalFloat, "s2")
	sent := h.srv.take()
	if got := showsIn(sent); !slices.Equal(got, []string{"b1+s2:s2"}) || len(newMessages(sent)) != 0 {
		t.Fatalf("sent %+v, want s2 shown over b1 and nothing asked for", sent)
	}
	// Going to another tab closes it.
	h.m.SelectTab("b2")
	if h.m.OpenFloatNow() != nil || h.m.focused != "b2" {
		t.Fatalf("on %q with %v open", h.m.focused, h.m.OpenFloatNow())
	}
	h.shells()
	wantShell(t, h, "from there", GlobalFloat, "s2")
}

func TestFloatShellEscToShell(t *testing.T) {
	h := listWindow(t, "a1")
	toggled(t, h, ownShell("s1", "", "zsh", 20))
	h.srv.take()
	h.press("esc", "esc", "ctrl+shift+j", "ctrl+shift+k", "ctrl+shift+l", "x")
	if got := keysTo(h.srv.take()); !slices.Equal(got, slices.Repeat([]string{"s1"}, 6)) {
		t.Fatalf("the keys went to %q, want all six to s1", got)
	}
	wantShell(t, h, "after esc", GlobalFloat, "s1")
}

// The prefix then | hides it, and so does a click outside; its shells run on.
func TestFloatShellHides(t *testing.T) {
	for name, hide := range map[string]func(*harness){
		"prefix":        func(h *harness) { h.press("ctrl+b", "|") },
		"click outside": func(h *harness) { h.clicked(10, 20) },
	} {
		h := listWindow(t, "a1")
		toggled(t, h, ownShell("s1", "", "zsh", 20))
		h.srv.take()
		hide(h)
		if f := h.m.OpenFloatNow(); f != nil {
			t.Fatalf("%s: %v is open", name, f)
		}
		h.srv.none(t, protocol.TypeClose)
	}
}

// The session under it ending leaves it up, with its keys.
func TestFloatShellStaysWhenTheSessionUnderItEnds(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := ownShell("s1", "", "zsh", 20)
	toggled(t, h, s1)
	without(h, "a1", s1)
	wantShell(t, h, "a1 ended", GlobalFloat, "s1")
	wantKeyTo(t, h, "a1 ended", "s1")
	// A pin of that session goes with it, and the shell before it shows.
	s2 := ownShell("s2", "pa", "zsh", 20)
	h = listWindow(t, "a1")
	bring(h, s2, pinOf("p1", "a1", "pin1", "a pin", 21))
	h.m.goToShell("p1")
	without(h, "a1", s2)
	wantShell(t, h, "a1 ended with its pin", ProjectFloat, "s2")
}

// endShell is what the server does as the shell the window is focused on
// ends: the list without it, then focus on the tab under it, base, and
// nothing more when base is "".
func endShell(h *harness, base string, left ...protocol.TabInfo) {
	h.t.Helper()
	bring(h, left...)
	if base != "" {
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: base, Focused: base})
	}
}

// The tab under the space moving project takes the window along, with the
// space still up.
func TestFloatShellStaysWhenTheTabUnderItMoves(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := ownShell("s1", "", "zsh", 20)
	toggled(t, h, s1)
	tabs := append(slices.Clone(listTabs), s1)
	for i := range tabs {
		if tabs[i].ID == "a1" {
			tabs[i].ProjectID = "pb"
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pb"})
	wantShell(t, h, "a1 moved", GlobalFloat, "s1")
	if h.m.awaiting || h.m.focused != "a1" || h.m.project != "pb" {
		t.Fatalf("on %q in %q, waiting %v; want a1 in pb", h.m.focused, h.m.project, h.m.awaiting)
	}
	wantKeyTo(t, h, "a1 moved", "s1")
}

// The space's shells are still there after a reconnect, and one asked for
// from the old server is forgotten.
func TestFloatShellOverAReconnect(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := ownShell("s1", "", "zsh", 20)
	toggled(t, h, s1)
	h.press("ctrl+t")
	h.update(reconnectedMsg{h.srv})
	bring(h, s1)
	wantShell(t, h, "reconnected", GlobalFloat, "s1")
	bring(h) // s1 ends: nothing else is on its way
	wantScope(t, h, "s1 ended", GlobalFloat, "harness")
}

// With no session open the space still opens.
func TestFloatShellWithNothingOpen(t *testing.T) {
	h := listWindow(t, "b1")
	s1 := ownShell("s1", "", "zsh", 20)
	moveTo(h, "pc", s1)
	h.srv.take()
	h.shells()
	wantShell(t, h, "over nothing", GlobalFloat, "s1")
	wantShows(t, h, "over nothing", "-+s1:s1")
	h.press("ctrl+t")
	if n := h.srv.last(t, protocol.TypeNew); n.Tab != "" || !n.FloatShell || n.Project != "" {
		t.Fatalf("sent %+v, want a shell from no tab", n)
	}
}

// shellScreen is what the golden's shell shows.
var shellScreen = []string{
	"~/code/decisions $ go test ./pane",
	"ok      github.com/AaronMachin/decisions/pane   0.412s",
	"~/code/decisions $ git status --short",
	" M pane/send.go",
	" M pane/send_test.go",
	"~/code/decisions $ ",
}

// The wheel and a selection in it are the shell's, as in the terminal.
func TestFloatShellMouseIsTheShells(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.set.LineNumbers = "off"
	toggled(t, h, ownShell("s1", "", "zsh", 20), ownShell("s2", "", "go", 21))
	in := h.m.openScope().Inner(h.m)
	msg := screenOf("s1", in.H, map[int]string{0: "pick me"})
	msg.WantsWheel = true
	h.server(msg)
	h.srv.take()
	h.update(tea.MouseWheelMsg{X: in.X + 2, Y: in.Y, Button: tea.MouseWheelUp})
	if w := h.srv.last(t, protocol.TypeWheel); w.Tab != "s1" || w.X != 2 || w.Y != 0 {
		t.Fatalf("wheel %+v, want s1's top row", w)
	}
	h.update(click(in.X, in.Y))
	h.update(drag(in.X+3, in.Y))
	h.update(release(in.X+3, in.Y))
	if len(h.copied) != 1 || h.copied[0] != "pick" {
		t.Fatalf("copied %q", h.copied)
	}
}

// A Claude that finishes in the shell A is looking at brings no toast, though
// the shell is the main harness's; one in a shell that's hidden does.
func TestFloatShellNoToastForTheShellShowing(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := ownShell("s1", "", "zsh", 20)
	s1.State = "working"
	toggled(t, h, s1)
	done := s1
	done.State = "done"
	bring(h, done)
	if h.m.toast != nil {
		t.Fatalf("toast %+v for the shell showing", h.m.toast)
	}
	bring(h, s1)
	h.shells()
	bring(h, done)
	if h.m.toast == nil {
		t.Fatal("no toast for a hidden shell")
	}
}

// In a project with nothing open, a shell ending keeps the window there.
func TestFloatShellEndingOverNothing(t *testing.T) {
	h := listWindow(t, "b1")
	s1 := ownShell("s1", "", "zsh", 20)
	moveTo(h, "pc", s1)
	h.shells()
	h.srv.take()
	endShell(h, "")
	h.srv.none(t, protocol.TypeProject)
	wantScope(t, h, "the shell ended", GlobalFloat, "harness")
	if h.m.project != "pc" || !h.m.nothingOpen() || h.m.awaiting {
		t.Fatalf("in %q, waiting %v; want pc with nothing open", h.m.project, h.m.awaiting)
	}
}

// needsYou is shell t with a Claude in it waiting on A since since.
func needsYou(t protocol.TabInfo, since int64) protocol.TabInfo {
	t.State, t.NeedsYou, t.Since = "needs_you", "which branch?", since
	return t
}

// bringQuiet sends quietTabs and extra as the server's list: only extra can
// be waiting on A.
func bringQuiet(h *harness, extra ...protocol.TabInfo) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(quietTabs(), extra...), Projects: listProjects, Project: h.m.project})
}

// ctrl+shift+g opens the float on a shell whose Claude waits on A, and goes
// round from the one showing.
func TestFloatShellGoToAWaitingShell(t *testing.T) {
	h := listWindow(t, "a1")
	s1, s2, s3 := ownShell("s1", "", "zsh", 20), ownShell("s2", "", "claude", 21), ownShell("s3", "", "old", 22)
	bringQuiet(h, s1, needsYou(s2, 1), needsYou(s3, 2))
	h.m.toast = nil
	if got := h.m.waitingOrder(); !slices.Equal(got, []string{"s2", "s3"}) {
		t.Fatalf("waiting %q, want s2 then s3", got)
	}
	h.srv.take()
	h.press("ctrl+shift+g")
	wantShell(t, h, "from a1", GlobalFloat, "s2")
	h.srv.none(t, protocol.TypeHarness)
	if h.m.focused != "a1" {
		t.Fatalf("%q is under it, want a1", h.m.focused)
	}
	wantKeyTo(t, h, "from a1", "s2")
	h.press("ctrl+shift+g")
	wantShell(t, h, "from s2", GlobalFloat, "s3")
	h.press("ctrl+shift+g")
	wantShell(t, h, "round again", GlobalFloat, "s2")

	// With only the one showing waiting there's nowhere to go.
	bringQuiet(h, s1, needsYou(s2, 1), s3)
	h.press("ctrl+shift+g")
	wantShell(t, h, "only s2 waits", GlobalFloat, "s2")

	// The tab under the float isn't where A is, so it can be gone to.
	tabs := append(waiting("a1"), s1, needsYou(s2, 9), s3)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pa"})
	h.m.toast = nil
	h.press("ctrl+shift+g")
	if h.m.OpenFloatNow() != nil || h.m.focused != "a1" {
		t.Fatalf("%v open over %q, want a1 alone", h.m.OpenFloatNow(), h.m.focused)
	}
}

// A plugin's space still stands for its tab.
func TestFloatShellWaitingPluginSpaceIsItsOwner(t *testing.T) {
	h := listWindow(t, "a1")
	bringQuiet(h, needsYou(notesOf("n1", "b1", 20), 1))
	if got := h.m.waitingOrder(); !slices.Equal(got, []string{"b1"}) {
		t.Fatalf("waiting %q, want b1", got)
	}
}

// A shell's toast names the shell, and ctrl+shift+g goes to it. Neither
// shows for the shell A is looking at.
func TestFloatShellToastIsAboutTheShell(t *testing.T) {
	h := listWindow(t, "a1")
	s1, s2 := ownShell("s1", "", "zsh", 20), ownShell("s2", "", "scratch claude", 21)
	bringQuiet(h, s1, s2)
	bringQuiet(h, s1, needsYou(s2, 1))
	if h.m.toast == nil || h.m.toast.tab != "s2" || h.m.shownToast() == nil {
		t.Fatalf("toast %+v, want one about s2 showing", h.m.toast)
	}
	if s := h.plain(); !strings.Contains(s, "● scratch claude · needs you") || !strings.Contains(s, "which branch?") {
		t.Fatalf("the toast doesn't name the shell:\n%s", s)
	}
	h.press("ctrl+shift+g")
	wantShell(t, h, "from the toast", GlobalFloat, "s2")
	if h.m.toast != nil {
		t.Fatalf("toast %+v for the shell showing", h.m.toast)
	}

	// Going to it any other way takes its toast down too.
	bringQuiet(h, s1, s2)
	h.press("ctrl+shift+p")
	bringQuiet(h, s1, needsYou(s2, 2))
	if shellShows(h) != "s1" || h.m.shownToast() == nil {
		t.Fatalf("on %q with toast %+v, want s1 and one about s2", shellShows(h), h.m.toast)
	}
	h.press("ctrl+shift+n")
	if shellShows(h) != "s2" || h.m.toast != nil {
		t.Fatalf("on %q with toast %+v, want s2 and none", shellShows(h), h.m.toast)
	}
}

// A window too small for the float says so and stays where it is.
func TestFloatShellGoToAWaitingShellTooSmall(t *testing.T) {
	h := listWindow(t, "a1")
	bringQuiet(h, needsYou(ownShell("s1", "", "zsh", 20), 1))
	h.m.toast = nil
	h.update(tea.WindowSizeMsg{Width: 20, Height: 5})
	h.m.goToNeedsYou()
	if h.m.OpenFloatNow() != nil || h.m.focused != "a1" || h.m.notice != "The window is too small for the global float" {
		t.Fatalf("%v open over %q, notice %q", h.m.OpenFloatNow(), h.m.focused, h.m.notice)
	}
}

// A shell its Claude flagged is named by the toast and by NEEDS YOU, and
// ctrl+shift+g goes to it, not to the session that opened it.
func TestAFlaggedShellIsNamedItself(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := ownShell("s1", "", "scratch claude", 20)
	bringQuiet(h, s1)
	lit := s1
	lit.Look, lit.LookAt = "Run it?", 1
	bringQuiet(h, lit)
	if h.m.toast == nil || h.m.toast.tab != "s1" || h.m.shownToast() == nil {
		t.Fatalf("toast %+v, want one about s1 showing", h.m.toast)
	}
	if s := h.plain(); !strings.Contains(s, "scratch claude") || !strings.Contains(s, "Run it?") {
		t.Fatalf("the toast doesn't name the shell:\n%s", s)
	}
	w := h.m.waitingSessions()
	if len(w) != 1 || w[0].tab.ID != "s1" || w[0].glyph != "✦" || !strings.HasPrefix(h.m.waitingText(w[0].tab, 40), "scratch claude ·") {
		t.Fatalf("NEEDS YOU lists %+v, want the shell alone, flagged", w)
	}
	h.m.toast = nil
	h.press("ctrl+shift+g")
	wantShell(t, h, "from a1", GlobalFloat, "s1")
}

// The line a scratch shell's Claude flagged it with shows while A looks at
// that shell, whether A was there already or has just opened it. One for a
// shell that isn't showing draws nothing.
func TestAShellsLineShowsOverIt(t *testing.T) {
	h := listWindow(t, "a1")
	s1, s2 := ownShell("s1", "", "zsh", 20), ownShell("s2", "", "scratch claude", 21)
	note := func(tab, line string) {
		h.server(protocol.Message{Type: protocol.TypeNote, Tab: tab, Text: line})
	}
	bringQuiet(h, s1, s2)
	note("s2", "Too early")
	if strings.Contains(h.plain(), "Too early") {
		t.Fatal("a note for a shell shows with no shell open")
	}

	// Opening a flagged one: the server answers the show with its line.
	lit := s2
	lit.Look, lit.LookAt = "Run it?", 1
	bringQuiet(h, s1, lit)
	h.m.toast = nil
	h.press("ctrl+shift+g")
	wantShell(t, h, "from a1", GlobalFloat, "s2")
	bringQuiet(h, s1, s2)
	note("s2", "Run it?")
	if p := h.plain(); !strings.Contains(p, "Run it?") || !strings.Contains(p, "✦ scratch claude · flagged") {
		t.Fatalf("the line doesn't show over the shell opened:\n%s", p)
	}

	// Already there.
	note("s2", "And this?")
	if !strings.Contains(h.plain(), "And this?") {
		t.Fatalf("the line doesn't show over the shell A is in:\n%s", h.plain())
	}
	// Another shell's doesn't, and the tab's under it does, as it did.
	note("s1", "Elsewhere")
	if strings.Contains(h.plain(), "Elsewhere") {
		t.Fatal("a hidden shell's line shows over another shell")
	}
	note("a1", "Under it")
	if !strings.Contains(h.plain(), "Under it") {
		t.Fatal("the line of the tab under the shell doesn't show")
	}
}

// ownShell is a shell named name that belongs to a float: project's, or "" for
// a global one.
func ownShell(id, project, name string, order int) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: name, Kind: "shell", Cwd: "/home/me/one", FloatShell: true, ProjectID: project, Order: order}
}

// shells opens the global float on the shell it was last on, else on its
// first one, else on a new one, and closes it when it's open.
func (h *harness) shells() {
	h.t.Helper()
	m := h.m
	if f := m.openScope(); f != nil && f.scope == GlobalFloat {
		m.CloseFloat()
	} else if tabs := shellTabs(m, GlobalFloat, ""); len(tabs) == 0 {
		m.OpenScope(GlobalFloat, "harness")
		if m.openScope() != nil {
			h.press("ctrl+t")
		}
	} else {
		id := m.lastFloatTab["|"]
		if tabIndex(tabs, id) < 0 {
			id = tabs[0].ID
		}
		m.OpenScope(GlobalFloat, id)
	}
	h.update(harnessSlowMsg{}) // what every message is followed by
}

// toggled opens the global float on the first of the shells the server has.
func toggled(t *testing.T, h *harness, shells ...protocol.TabInfo) *scopeFloat {
	t.Helper()
	bring(h, shells...)
	h.shells()
	if h.m.openScope() == nil {
		t.Fatalf("%v is open, want the global float", h.m.OpenFloatNow())
	}
	return h.m.openScope()
}

// shellUp reports whether one of the two floats is open on a shell or a pin,
// or on one still to come, and shellShows is which, "" for none yet.
func shellUp(h *harness) bool {
	f := h.m.openScope()
	return f != nil && f.onShell(h.m)
}

func shellShows(h *harness) string {
	if !shellUp(h) {
		return ""
	}
	return h.m.openScope().on
}

// A float's own shell is in no list of sessions.
func TestFloatShellIsNotASession(t *testing.T) {
	h := listWindow(t, "a1")
	before := len(h.m.allTabs)
	bring(h, ownShell("s1", "pa", "zsh", 20), ownShell("s2", "", "htop", 21))
	if len(h.m.allTabs) != before || tabIndex(h.m.tabs, "s1") >= 0 || tabIndex(h.m.allTabs, "s2") >= 0 {
		t.Fatalf("the sessions are %+v", h.m.allTabs)
	}
}

// A shell ending leaves the window on the tab under the float and in its
// project.
func TestFloatShellEndingLeavesTheWindow(t *testing.T) {
	s1, s2 := ownShell("s1", "", "zsh", 20), ownShell("s2", "", "go", 21)
	h := listWindow(t, "a1")
	toggled(t, h, s1, s2)
	h.srv.take()
	endShell(h, "a1", s2)
	wantShell(t, h, "one of two ended", GlobalFloat, "s2")
	wantOn(t, h, "pa", "a1", "one of two ended")
	if h.m.awaiting {
		t.Fatal("it waits for the server to move it")
	}
	wantShows(t, h, "one of two ended", "a1+s2:s2")
	wantKeyTo(t, h, "one of two ended", "s2")

	// The server taking the window to the main harness straight after, as
	// inout goto does, is obeyed.
	h.stoppedTyping()
	moveTo(h, "", s2)
	land(h, "h")
	wantOn(t, h, "", "h", "going to the harness")
}

// A global shell, or a pin of a top level session, never takes the window to
// the top level: not by opening, next and previous, closing or ending.
func TestFloatShellKeepsTheProject(t *testing.T) {
	h := listWindow(t, "a1")
	s1, pin := ownShell("s1", "", "zsh", 20), pinOf("p1", "l1", "pin1", "a pin", 22)
	in := func(when, tab string) {
		t.Helper()
		wantScope(t, h, when, GlobalFloat, tab)
		wantOn(t, h, "pa", "a1", when)
		if h.m.showMoved || h.m.awaiting {
			t.Fatalf("%s: show moves to %q (%v), waiting %v", when, h.m.showTo, h.m.showMoved, h.m.awaiting)
		}
	}
	toggled(t, h, s1, pin)
	in("opened", "s1")
	h.press("ctrl+shift+n")
	in("next, a pin of l1's", "p1")
	h.press("ctrl+b", "x")
	in("the pin closed", "s1")
	bring(h, s1)
	in("the pin gone", "s1")
	endShell(h, "a1")
	in("the shell ended", "harness")
}

// A shell being closed stays in the server's list until its program exits.
// The float is done with it at once.
func TestFloatShellClosingIsLeftOut(t *testing.T) {
	h := listWindow(t, "a1")
	now := clocked(h)
	s1, s2 := ownShell("s1", "", "zsh", 20), ownShell("s2", "", "zsh", 21)
	toggled(t, h, s1)
	h.press("ctrl+b", "x")
	wantScope(t, h, "its only shell closing", GlobalFloat, "harness")
	h.press("ctrl+t", "l")
	bring(h, s1) // still exiting
	wantComing(t, h, "still exiting", GlobalFloat)
	h.srv.take()
	bring(h, s1, s2)
	wantShell(t, h, "the new one comes", GlobalFloat, "s2")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"s2"}) {
		t.Fatalf("the key went to %q, want s2", got)
	}
	if n := len(h.m.FloatingSpaceTabs()); n != 2 {
		t.Fatalf("FloatingSpaceTabs has %d, want both", n)
	}
	// Once it has left the list, nothing is remembered of it.
	*now = now.Add(time.Second)
	bring(h, s2)
	if len(h.m.spaceClosing) != 0 {
		t.Fatalf("still remembers %v", h.m.spaceClosing)
	}
}

// Closed while a shell is made, the float opens again on the tab that showed.
func TestFloatClosedWhileAShellIsMade(t *testing.T) {
	h := listWindow(t, "a1")
	toggled(t, h, ownShell("s1", "", "zsh", 20), ownShell("s2", "", "zsh", 21))
	h.press("ctrl+shift+n", "ctrl+t", "ctrl+|", "ctrl+|")
	wantShell(t, h, "closed and back", GlobalFloat, "s2")
}

// With more shells than the column has rows for, the one showing is in view,
// + New shell stays on the last row, and a click lands on the row drawn there.
func TestManyShellsScroll(t *testing.T) {
	h := listWindow(t, "a1")
	var shells []protocol.TabInfo
	for i := range 60 {
		shells = append(shells, ownShell("s"+strconv.Itoa(i), "pa", "shell "+strconv.Itoa(i), 20+i))
	}
	bring(h, shells...)
	h.m.goToShell("s59")
	if p := h.plain(); !strings.Contains(p, "⌗ shell 59") || !strings.Contains(p, "+ New shell") || strings.Contains(p, "⌗ shell 5 ") {
		t.Fatalf("the column:\n%s", p)
	}
	clickRow(t, h, "⌗ shell 40")
	wantShell(t, h, "a click", ProjectFloat, "s40")
}

// The server names a session whose pin waits on A: the window opens on the pin.
func TestStartsOnAWaitingPin(t *testing.T) {
	h := newWindow(t, "l1")
	h.first(append(quietTabs(), needsYou(pinOf("p1", "l1", "pin1", "a pin", 20), 1)))
	wantShell(t, h, "l1's pin waits", GlobalFloat, "p1")
}

func TestFloatShellsGolden(t *testing.T) {
	h := shellsLook(t)
	golden(t, h, "float-shells")
}

// shellsLook is a 130×40 window with its project's float open on the first of
// two shells, with a pin after them.
func shellsLook(t *testing.T) *harness {
	t.Helper()
	h := s01Window(t, "1a1")
	h.update(tea.WindowSizeMsg{Width: 130, Height: 40})
	s1, s2, pin := ownShell("s1", "dec", "zsh", 90), ownShell("s2", "dec", "npm run dev", 91), pinOf("p1", "1a1", "pin1", "panic: runtime error", 92)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(s01Tabs()), s1, s2, pin), Projects: s01Projects(), Project: h.m.project})
	h.m.goToShell("s1")
	wantShell(t, h, "open", ProjectFloat, "s1")
	fillScreen(h, "s1", h.m.openScope().Inner(h.m).H, shellScreen)
	return h
}

// A goto typed in the float leaves it up, and the bar says that the keys still
// go to it, not to the session that now shows round it.
func TestTheBarSaysTheKeysAreStillTheFloats(t *testing.T) {
	h := listWindow(t, "a1")
	toggled(t, h, ownShell("s1", "", "zsh", 20))
	typeText(h, "goto")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a2", Focused: "a2"})
	wantShell(t, h, "after the goto", GlobalFloat, "s1")
	if !strings.Contains(h.m.notice, "your keys still go to the global float over it") {
		t.Errorf("it says %q", h.m.notice)
	}
}
