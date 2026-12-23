package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// showsIn is what each show among sent shows, its tabs joined with "+" and
// an empty first one as "-", then the tab with focus after a colon.
func showsIn(sent []protocol.Message) []string {
	var out []string
	for _, m := range sent {
		if m.Type != protocol.TypeShow {
			continue
		}
		var tabs []string
		for _, s := range m.Shown {
			if s.Tab == "" {
				s.Tab = "-"
			}
			tabs = append(tabs, s.Tab)
		}
		out = append(out, strings.Join(tabs, "+")+":"+m.Focused)
	}
	return out
}

// wantShows checks the shows sent since the last look are want, in order.
func wantShows(t *testing.T, h *harness, when string, want ...string) {
	t.Helper()
	if got := showsIn(h.srv.take()); !slices.Equal(got, want) {
		t.Fatalf("%s: sent shows %q, want %q", when, got, want)
	}
}

// wantKeyTo checks where a key typed now goes: to tab, or "" for nowhere.
func wantKeyTo(t *testing.T, h *harness, when, tab string) {
	t.Helper()
	h.srv.take()
	h.press("x")
	got := strings.Join(keysTo(h.srv.take()), ",")
	if got != tab {
		t.Fatalf("%s: a key went to %q, want %q", when, got, tab)
	}
}

// stoppedTyping has A done with what they typed, so that a float they typed in
// closes when the server moves the window, and the keys work at once.
func (h *harness) stoppedTyping() {
	h.m.typedAway()
	h.m.halfTyped = nil
}

// land has the server send the screen that says the window is on tab now.
func land(h *harness, tab string) {
	h.t.Helper()
	s := screenOf(tab, 48, map[int]string{0: "session " + tab})
	s.Focused = tab
	h.server(s)
}

// The server takes the window to a tab of another project while a float is
// up: first its list, then, once the tab is resized, the screen that names
// it. A show between the two would stop that screen ever coming, so none is
// sent, not even for a resize; what was up stays up and has the keys.
func TestFloatWaitsForTheTabTheServerGoesTo(t *testing.T) {
	for _, everything := range []bool{false, true} {
		h := spaceWindow(t, "a1")
		if everything {
			h.m.SelectEverything()
		}
		openOverlay(t, h)
		moveTo(h, "pb", overlayOf("ov", "a1"))
		wantShows(t, h, "at the list")
		wantKeyTo(t, h, "at the list", "ov")
		moveTo(h, "pb", overlayOf("ov", "a1")) // another list, for something else
		h.m.sendShow()                         // as a resize does
		wantShows(t, h, "while it waits")
		h.stoppedTyping()
		land(h, "b3")
		wantShows(t, h, "at the screen", "b3:b3")
		if f := h.m.OpenFloatNow(); f != nil {
			t.Fatalf("%s is still open on b3", f.Name())
		}
		wantKeyTo(t, h, "at the screen", "b3")
		moveTo(h, "pb", overlayOf("ov", "a1"))
		wantShows(t, h, "after it")
	}
}

// Closing the float while it waits sends nothing either: the server still
// shows the tab under it, which has the keys until the screen comes.
func TestFloatClosedWhileTheServerMovesTheWindow(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	moveTo(h, "pb", overlayOf("ov", "a1"))
	h.m.CloseFloat()
	wantShows(t, h, "closing it")
	wantKeyTo(t, h, "closed", "a1")
	// The tab under it closing doesn't choose another.
	without := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == "a1" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: without, Projects: listProjects, Project: "pb"})
	wantShows(t, h, "a1 gone")
	land(h, "b3")
	wantShows(t, h, "at the screen", "b3:b3")
}

// The harness of project pa is up over b1 as the server goes to another tab
// of b1's project: the show waits there too.
func TestFloatWaitsForATabInItsOwnProject(t *testing.T) {
	h := spaceWindow(t, "b1")
	f := &testTabFloat{testFloat: testFloat{name: "project-float"}, tab: "am", inner: Rect{X: 80, Y: 5, W: 50, H: 20}}
	h.m.OpenFloat(f)
	wantShows(t, h, "opening it", "b1+am:am")
	moveTo(h, "pa")
	wantShows(t, h, "following it")
	moveTo(h, "pb")
	wantShows(t, h, "at the list")
	land(h, "b3")
	wantShows(t, h, "at the screen", "b3:b3")

	// And to b1 itself, which the window is already on.
	h = spaceWindow(t, "b1")
	h.m.OpenFloat(f)
	moveTo(h, "pa")
	moveTo(h, "pb")
	h.srv.take()
	land(h, "b1")
	wantShows(t, h, "at b1's screen", "b1:b1")
	wantKeyTo(t, h, "at b1's screen", "b1")
}

// With nothing open the server still says which tab it goes to, even the
// one focus was left on.
func TestNothingOpenWaitsForTheServersTab(t *testing.T) {
	for _, to := range []string{"b1", "b3"} {
		h := spaceWindow(t, "b1")
		openFloatOverNothing(t, h)
		h.m.CloseFloat()
		wantShows(t, h, "closing it", ":")
		moveTo(h, "pb")
		wantShows(t, h, "at the list")
		wantKeyTo(t, h, "at the list", "")
		land(h, to)
		wantShows(t, h, "at the screen", to+":"+to)
		wantKeyTo(t, h, "at the screen", to)
	}
}

// openFloatOverNothing puts a window on b1 in the empty project pc, with
// the harness's overlay ov open.
func openFloatOverNothing(t *testing.T, h *harness) {
	t.Helper()
	h.server(screenOf("b1", 48, map[int]string{0: "session b1"}))
	moveTo(h, "pc")
	h.press("ctrl+shift+d")
	bring(h, overlayOf("ov", "h"))
	if spaceUp(h) != "ov" {
		t.Fatal("the overlay isn't open")
	}
	h.srv.take()
}

// The first list after a new connection names no project, as the server
// hasn't been told yet what the window shows: no float closes for it.
func TestFloatsStayOverAReconnect(t *testing.T) {
	h := spaceWindow(t, "a1")
	f := openOverlay(t, h)
	h.update(reconnectedMsg{h.srv})
	wantShows(t, h, "reconnecting", "a1+ov:ov")
	moveTo(h, "", overlayOf("ov", "a1"))
	moveTo(h, "pa", overlayOf("ov", "a1"))
	if h.m.OpenFloatNow() != f {
		t.Fatal("the overlay went")
	}
	wantShows(t, h, "after its lists")
	wantKeyTo(t, h, "after its lists", "ov")

	// One with no tab, whose project can't be told.
	h = spaceWindow(t, "a1")
	record := &testFloat{name: "record"}
	h.m.OpenFloat(record)
	h.update(reconnectedMsg{h.srv})
	moveTo(h, "")
	moveTo(h, "pa")
	if record.closed != 0 {
		t.Fatal("the record went")
	}
	// The next move counts again.
	moveTo(h, "pc")
	if record.closed != 1 {
		t.Fatal("the record is still up in another project")
	}

	// With no tab at the top level, that first list isn't an empty project.
	var tabs []protocol.TabInfo
	for _, tab := range listTabs {
		if tab.ProjectID != "" {
			tabs = append(tabs, tab)
		}
	}
	tabs = append(tabs, overlayOf("ov", "a1"))
	h = spaceWindow(t, "a1")
	openOverlay(t, h)
	h.update(reconnectedMsg{h.srv})
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pa"})
	wantShows(t, h, "with nothing at the top level")
}

// With nothing open in an empty project, a new connection is shown no tab and
// asked for the project: the window is on no tab, a restart included.
// Waiting for the server's tab, it's shown the one focus is on.
func TestReconnectWithNothingOpenShowsNoTab(t *testing.T) {
	h := spaceWindow(t, "b1")
	openFloatOverNothing(t, h)
	h.m.CloseFloat()
	h.srv.take()
	h.update(reconnectedMsg{h.srv})
	sent := h.srv.take()
	if got := showsIn(sent); !slices.Equal(got, []string{":"}) {
		t.Fatalf("reconnecting: sent shows %q, want an empty one", got)
	}
	if at := len(sent) - 1; sent[at].Type != protocol.TypeProject || sent[at].Project != "pc" {
		t.Fatalf("reconnecting ended with %+v, want the project asked for", sent[at])
	}
	moveTo(h, "")
	moveTo(h, "pc")
	wantShows(t, h, "after its lists")
	wantKeyTo(t, h, "after its lists", "")

	// Waiting for the server's tab, it has one to show.
	h = spaceWindow(t, "a1")
	openOverlay(t, h)
	moveTo(h, "pb", overlayOf("ov", "a1"))
	h.srv.take()
	h.update(reconnectedMsg{h.srv})
	wantShows(t, h, "reconnecting as it waits", "a1+ov:ov")
}

// A tab arriving in an empty project opens nothing by itself: the terminal
// still has nothing open, keys and the wheel go nowhere, and the server is
// still shown nothing, until A picks a tab.
func TestNothingOpenUntilATabIsPicked(t *testing.T) {
	h := spaceWindow(t, "b1")
	openFloatOverNothing(t, h)
	h.m.screens["b1"].wantsWheel = true
	h.m.CloseFloat()
	wantShows(t, h, "closing it", ":")
	c1 := protocol.TabInfo{ID: "c1", Name: "gamma one", Kind: "shell", ProjectID: "pc"}
	bring(h, c1)
	wantShows(t, h, "c1 arriving")
	if p := h.plain(); strings.Contains(p, "session b1") || !strings.Contains(p, "Nothing open") {
		t.Fatalf("the terminal shows the session left behind:\n%s", p)
	}
	wantKeyTo(t, h, "c1 there", "")
	h.m.wheel(wheelUp())
	if sent := h.srv.take(); len(sent) != 0 {
		t.Fatalf("the wheel sent %+v", sent)
	}
	// The tab left behind going doesn't open another either.
	without := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == "b1" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(without, c1), Projects: listProjects, Project: "pc"})
	wantShows(t, h, "b1 gone")
	h.m.focusAsInput("c1")
	wantShows(t, h, "picking c1", "c1:c1")
	wantKeyTo(t, h, "picking c1", "c1")
}

// A float over a project the server empties onto closes, with Everything
// picked too, and the old session doesn't show.
func TestMovingToAnEmptyProjectWithEverythingPicked(t *testing.T) {
	h := spaceWindow(t, "a1")
	h.server(screenOf("a1", 48, map[int]string{0: "session a1"}))
	h.m.SelectEverything()
	openOverlay(t, h)
	moveTo(h, "pc", overlayOf("ov", "a1"))
	wantShows(t, h, "at the list", ":")
	if strings.Contains(h.plain(), "session a1") {
		t.Fatal("the terminal shows the session left behind")
	}
	wantKeyTo(t, h, "at the list", "")
}

func wheelUp() tea.MouseWheelMsg { return tea.MouseWheelMsg{X: 100, Y: 10, Button: tea.MouseWheelUp} }

// When the server's tab never comes (a show already on its way crossed the
// list), the window stops waiting and says what it shows. An earlier wait's
// time being up doesn't end a later one.
func TestWaitForTheServersTabEnds(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	moveTo(h, "pb", overlayOf("ov", "a1"))
	if h.m.awaitTimed != h.m.awaitSeq {
		t.Fatal("nothing times the wait")
	}
	first := awaitOverMsg{h.m.awaitSeq}
	h.m.CloseFloat()
	moveTo(h, "", overlayOf("ov", "a1")) // moved again
	h.update(first)
	wantShows(t, h, "the first wait's time up")
	h.update(awaitOverMsg{h.m.awaitSeq})
	wantShows(t, h, "time up", "a1:a1")

	// With the tab under it gone meanwhile, the project's first shows.
	h = spaceWindow(t, "a1")
	openOverlay(t, h)
	without := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == "a1" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: without, Projects: listProjects, Project: "pb"})
	wantShows(t, h, "a1 gone")
	h.update(awaitOverMsg{h.m.awaitSeq})
	wantShows(t, h, "time up", "b1:b1")
}

// A show that crossed the list takes the window back where it was: the
// wait ends there, and shows are sent again.
func TestWindowTakenBackStopsWaiting(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	moveTo(h, "pb", overlayOf("ov", "a1"))
	h.m.CloseFloat()
	wantShows(t, h, "while it waits")
	moveTo(h, "pa", overlayOf("ov", "a1"))
	wantShows(t, h, "back in pa", "a1:a1")
	wantKeyTo(t, h, "back in pa", "a1")
}

// The tab focus was left on can close while the window is in an empty
// project: picking Everything then shows one that's still there.
func TestEverythingAfterTheTabLeftBehindCloses(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	moveTo(h, "pc", overlayOf("ov", "a1"))
	without := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == "a1" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: without, Projects: listProjects, Project: "pc"})
	h.srv.take()
	h.m.SelectEverything()
	wantShows(t, h, "picking Everything", "h:h") // Gamma has none, so the first of any project's
	wantKeyTo(t, h, "picking Everything", "h")
}

// A goes to a tab in another project and opens the main harness before the
// server's list says the window has moved. No screen comes for a move the
// window asked for, so it doesn't wait for one, and the harness stays up.
func TestHarnessOpenedAsTheWindowMoves(t *testing.T) {
	for _, answered := range []bool{false, true} { // whether the harness came before the list
		h := listWindow(t, "a1")
		h.m.focusAsInput("b1")
		ask := askedHarness(t, h, "ctrl+space")
		if answered {
			answerHarness(h, ask, "h")
		}
		moveTo(h, "pb")
		if h.m.awaiting {
			t.Fatal("the window waits for a screen that won't come")
		}
		if !answered {
			answerHarness(h, ask, "h")
		}
		wantShows(t, h, "once both have come", "b1+h:h")
		wantHarness(t, h, "once both have come", "global-float")
		wantKeyTo(t, h, "once both have come", "h")
		// Only that move: the server's own next one is waited for.
		moveTo(h, "pa")
		if !h.m.awaiting {
			t.Fatal("the window didn't wait for the server's tab")
		}
		h.stoppedTyping()
		land(h, "a2")
		wantHarness(t, h, "at the server's tab", "")
		wantShows(t, h, "at the server's tab", "a2:a2")
	}
}

// The same with two moves on their way, there and back.
func TestHarnessOpenedAsTheWindowMovesBack(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.focusAsInput("b1")
	h.m.focusAsInput("a1")
	ask := askedHarness(t, h, "ctrl+space")
	moveTo(h, "pb")
	moveTo(h, "pa")
	if h.m.awaiting {
		t.Fatal("two moves: the window waits for a screen that won't come")
	}
	answerHarness(h, ask, "h")
	wantHarness(t, h, "two moves", "global-float")
	wantShows(t, h, "two moves", "a1+h:h")
}

// without lists listTabs again less tab gone, with extra after them.
func without(h *harness, gone string, extra ...protocol.TabInfo) {
	h.t.Helper()
	tabs := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == gone })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(tabs, extra...), Projects: listProjects, Project: h.m.project})
}

// The session under a float ends while A types to the float: it stays up
// with the keys, over the session's neighbour, and closing it goes to that
// and to the block it was opened from.
func TestFloatStaysWhenTheSessionUnderItEnds(t *testing.T) {
	tally := protocol.TabInfo{ID: "pt", Kind: "command", PanelOf: "tally/tally", Running: true}
	other := overlayOf("ov", "a2")
	for _, c := range []struct {
		name, tab string
		extra     []protocol.TabInfo
		open      func(h *harness)
	}{
		{"main harness", "h", nil, func(h *harness) { openHarness(t, h, "h", "ctrl+space") }},
		{"panel", "pt", []protocol.TabInfo{tally}, func(h *harness) {
			h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: panelsInfo()})
			bring(h, tally)
			h.m.togglePanel("tally")
		}},
		{"another tab's popover", "ov", []protocol.TabInfo{other}, func(h *harness) {
			bring(h, other)
			h.m.showSpace(other)
		}},
	} {
		for _, from := range []BlockID{BlockTerminal, BlockList} {
			h := spaceWindow(t, "a1")
			h.m.Focus(from)
			c.open(h)
			f := h.m.OpenFloatNow()
			if f == nil || f.(TabFloat).Tab() != c.tab {
				t.Fatalf("%s: %v is open", c.name, f)
			}
			h.srv.take()
			without(h, "a1", c.extra...)
			if h.m.OpenFloatNow() != f {
				t.Fatalf("%s: %v is open once a1 ended", c.name, h.m.OpenFloatNow())
			}
			under := h.m.focused
			if under == "a1" || !h.m.isTab(under) || h.m.projectOf(under) != "pa" {
				t.Fatalf("%s: %q is under it, want a1's neighbour", c.name, under)
			}
			wantShows(t, h, c.name+": a1 ended", under+"+"+c.tab+":"+c.tab)
			wantKeyTo(t, h, c.name+": a1 ended", c.tab)
			h.m.CloseFloat()
			wantFocus(t, h, from, c.name+" closed")
			if h.m.focused != under || h.m.sentFocused != under {
				t.Fatalf("%s closed: on %q, the server told %q, want %q", c.name, h.m.focused, h.m.sentFocused, under)
			}
		}
	}
}

// Copy mode in a float goes on when the session under it ends, so its keys
// don't turn into typing.
func TestCopyModeInAFloatStaysWhenTheSessionUnderItEnds(t *testing.T) {
	h := spaceWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+space")
	h.server(screenOf("h", 46, map[int]string{0: "one"}))
	h.m.startCopy()
	without(h, "a1")
	h.srv.take()
	h.press("j")
	if h.m.mode != modeCopy {
		t.Fatal("copy mode ended")
	}
	h.srv.none(t, protocol.TypeKey)
}

// A space of the session that ended goes with it, even while the list still
// has its tab.
func TestSpaceGoesWithTheSessionThatEnds(t *testing.T) {
	for _, extra := range [][]protocol.TabInfo{nil, {overlayOf("ov", "a1")}} {
		h := spaceWindow(t, "a1")
		openOverlay(t, h)
		without(h, "a1", extra...)
		under := h.m.focused
		wantNoFloat(t, h, h.srv.take(), "ov", under)
		wantKeyTo(t, h, "a1 ended", under)
	}
}

// A float over a space that goes: the one under it goes too, and the top
// one stays.
func TestFloatOverASpaceThatGoes(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	h.m.OpenFloatOver(&testFloat{name: "top"})
	without(h, "a1")
	wantHarness(t, h, "a1 ended", "top")
	h.m.CloseFloat()
	wantHarness(t, h, "closing it", "")
}

// A harness whose own tab went closes, though it was what the terminal
// showed too.
func TestHarnessOverItselfEnds(t *testing.T) {
	h := spaceWindow(t, "h")
	openHarness(t, h, "h", "ctrl+space")
	without(h, "h")
	wantHarness(t, h, "h ended", "")
	wantKeyTo(t, h, "h ended", h.m.focused)
}

// The session under a harness ends while the window waits for the server's
// tab, which never comes: the harness stays up over the neighbour.
func TestFloatStaysWhenTheWaitEndsWithNoTab(t *testing.T) {
	h := spaceWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+space")
	moveTo(h, "pb")
	if !h.m.awaiting {
		t.Fatal("the window isn't waiting")
	}
	without(h, "a1")
	h.srv.take()
	h.update(awaitOverMsg{h.m.awaitSeq})
	wantHarness(t, h, "time up", "global-float")
	wantShows(t, h, "time up", "b1+h:h")
	wantKeyTo(t, h, "time up", "h")
}

// The server can send one list for two moves, there and back. What the
// window noted of them doesn't count for a later goto to the same project:
// it waits for that tab.
func TestOldMoveDoesntSkipALaterWait(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.focusAsInput("b1")
	h.m.focusAsInput("a1")
	moveTo(h, "pa") // one list for both
	h.m.SelectProject("pc")
	h.srv.last(t, protocol.TypeProject)
	moveTo(h, "pc")
	openHarness(t, h, "h", "ctrl+space")
	moveTo(h, "pa") // a goto to a2
	if !h.m.awaiting {
		t.Fatal("the window didn't wait for the tab the goto names")
	}
	land(h, "a2")
	wantHarness(t, h, "at a2", "")
	wantKeyTo(t, h, "at a2", "a2")
}

// The same once the server has named the window's tab since.
func TestServerNamingTheTabEndsAnOldMove(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.focusAsInput("b1")
	h.m.focusAsInput("a1")
	moveTo(h, "pa")
	land(h, "a1")   // a goto to the tab it's on
	moveTo(h, "pc") // the server's own move
	openHarness(t, h, "h", "ctrl+space")
	moveTo(h, "pa")
	if !h.m.awaiting {
		t.Fatal("the window didn't wait for the tab the server goes to")
	}
}

// askTabs is listTabs with Alpha's Ask tab (the server puts it before the
// main agent, column 2 after), c1 as Gamma's only session, and each tab's
// Order, by which the server leaves a project with none left: b3 is next
// after c1.
func askTabs() []protocol.TabInfo {
	tabs := slices.Clone(listTabs)
	at := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == "am" })
	tabs = slices.Insert(tabs, at, protocol.TabInfo{ID: "ask", Name: "Ask", Kind: "claude", ProjectID: "pa"})
	tabs = append(tabs, protocol.TabInfo{ID: "c1", Name: "gamma one", Kind: "shell", ProjectID: "pc"})
	for i := range tabs {
		tabs[i].Order = 10 * i
		if tabs[i].ID == "c1" {
			tabs[i].Order = 95 // between b2 and b3
		}
	}
	return tabs
}

// askWindow is a window on tab on of askTabs.
func askWindow(t *testing.T, on, project string) *harness {
	t.Helper()
	h := listWindow(t, on)
	h.m.openOn = on
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: askTabs(), Projects: listProjects, Project: project})
	if h.m.focused != on {
		t.Fatalf("on %q, want %q", h.m.focused, on)
	}
	h.srv.take()
	return h
}

// listLess has the server list askTabs less gone, the window in project.
func listLess(h *harness, project string, gone ...string) {
	h.t.Helper()
	tabs := slices.DeleteFunc(askTabs(), func(t protocol.TabInfo) bool { return slices.Contains(gone, t.ID) })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: project})
}

// The server's focus is the session under Claude's record, and under a
// harness that's still starting. When that session ends the server picks
// the next tab and names it in a screen: the float stays up over that tab
// with its keys, and a goto after it, however soon, still closes it.
func TestFloatStaysOverTheServersNextTab(t *testing.T) {
	for _, c := range []struct {
		name, on, in string // the session that ends, and its project
		next, to     string // the server's next tab, and its project
	}{
		{"same project", "ask", "pa", "am", "pa"},
		{"another project", "c1", "pc", "b3", "pb"},
	} {
		for _, order := range []string{"list then screen", "screen then list", "one list", "goto at once"} {
			for _, float := range []string{"record", "global-float"} {
				when := c.name + ", " + order + ", " + float
				h := askWindow(t, c.on, c.in)
				var ask protocol.Message
				if float == "record" {
					h.m.OpenFloat(&testFloat{name: "record"})
				} else {
					ask = askedHarness(t, h, "ctrl+space")
					h.press("x")
				}
				h.srv.take()
				if order != "one list" {
					listLess(h, c.in, c.on)
				}
				if order == "goto at once" {
					h.stoppedTyping()
					land(h, "a2")
					wantHarness(t, h, when, "")
					if h.m.focused != "a2" {
						t.Fatalf("%s: on %q, want a2", when, h.m.focused)
					}
					continue
				}
				if order == "screen then list" {
					land(h, c.next)
				}
				listLess(h, c.to, c.on)
				if order != "screen then list" {
					land(h, c.next)
				}
				wantHarness(t, h, when, float)
				if h.m.focused != c.next || h.m.awaiting {
					t.Fatalf("%s: %q is under it (waiting: %v), want %q", when, h.m.focused, h.m.awaiting, c.next)
				}
				wantShows(t, h, when, c.next+":"+c.next)
				if float != "record" {
					answerHarness(h, ask, "h")
					sent := h.srv.take()
					if got := keysTo(sent); !slices.Equal(got, []string{"h"}) {
						t.Fatalf("%s: the held key went to %q, want h", when, got)
					}
				}
				h.stoppedTyping()
				land(h, "a2")
				wantHarness(t, h, when+", a later goto", "")
				wantKeyTo(t, h, when+", a later goto", "a2")
			}
		}
	}
}

// The last session of a project ends under the running main harness: closing
// the harness shows the tab the window fell to, as with no float up.
func TestLastSessionEndsUnderTheHarness(t *testing.T) {
	h := askWindow(t, "c1", "pc")
	openHarness(t, h, "h", "ctrl+space")
	h.srv.take()
	listLess(h, "pc", "c1") // the server's focus is the harness: it moves nothing
	wantShows(t, h, "c1 ended", "b3+h:h")
	listLess(h, "pc", "c1")
	h.m.CloseFloat()
	wantShows(t, h, "closing it", "b3:b3")
	wantKeyTo(t, h, "closing it", "b3")
	listLess(h, "pb", "c1")
	wantShows(t, h, "in Beta")

	// Picking the empty project still has nothing open.
	h.m.SelectProject("pc")
	listLess(h, "pc", "c1")
	if !h.m.nothingOpen() {
		t.Fatalf("%q is open in the empty project", h.m.focused)
	}
}

// Another project's float, left up as A was typing in it, is over a session
// that ends: what's next is that session's neighbour, where the window is, not
// one in the float's project.
func TestSessionEndsUnderAnotherProjectsFloat(t *testing.T) {
	h := listWindow(t, "a1")
	h.press(`ctrl+\`, "x")
	moveTo(h, "pb")
	land(h, "b1")
	h.srv.take()
	without(h, "b1")
	wantHarness(t, h, "b1 ended", "project-float")
	wantShows(t, h, "b1 ended", "b2+am:am")
	h.m.CloseFloat()
	wantShows(t, h, "closing it", "b2:b2")
}

// Lists with no tabs at all repeat no show.
func TestNoTabsRepeatsNoShow(t *testing.T) {
	h := listWindow(t, "a1")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: panelsInfo()})
	tally := protocol.TabInfo{ID: "pt", Kind: "command", PanelOf: "tally/tally", Running: true}
	bring(h, tally)
	h.m.togglePanel("tally")
	only := protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{tally}, Projects: listProjects, Project: "pa"}
	h.server(only)
	h.srv.take()
	h.server(only)
	wantShows(t, h, "the same list again")
}

// The first show of a new connection names the tab left behind, which takes
// the window to that tab's project. A window in an empty project asks to go
// back there, with a float up or not, and stays.
func TestReconnectStaysInAnEmptyProject(t *testing.T) {
	asked := func(h *harness) []string {
		var to []string
		for _, m := range h.srv.take() {
			switch m.Type {
			case protocol.TypeShow:
				to = append(to, "show")
			case protocol.TypeProject:
				to = append(to, m.Project)
			}
		}
		return to
	}
	notOnB1 := func(when string, sent []protocol.Message) {
		t.Helper()
		for _, m := range sent {
			if m.Type == protocol.TypeShow && len(m.Shown) > 0 && m.Shown[0].Tab == "b1" {
				t.Fatalf("%s: show %+v takes the window back to b1", when, m)
			}
		}
	}
	for _, float := range []bool{false, true} {
		h := spaceWindow(t, "b1")
		h.m.SelectProject("pc")
		moveTo(h, "pc")
		if float {
			openHarness(t, h, "h", "ctrl+space")
		}
		h.srv.take()
		h.update(reconnectedMsg{h.srv})
		if got := asked(h); !slices.Equal(got, []string{"show", "pc"}) {
			t.Fatalf("float %v: reconnecting sent %q, want a show, then to go to pc", float, got)
		}
		moveTo(h, "")
		moveTo(h, "pb")
		moveTo(h, "pc")
		h.m.CloseFloat()
		notOnB1("after its lists", h.srv.take())
		if at := h.m.Selection(); at.Project != "pc" || at.Tab != "" {
			t.Fatalf("float %v: the window is at %+v, want nothing open in pc", float, at)
		}
		wantKeyTo(t, h, "back in pc", "")
	}

	// A float closed before the server has answered doesn't undo it, nor
	// does a resize.
	for name, act := range map[string]func(h *harness){
		"close":  func(h *harness) { h.m.CloseFloat() },
		"resize": func(h *harness) { h.update(tea.WindowSizeMsg{Width: 190, Height: 50}) },
	} {
		h := spaceWindow(t, "b1")
		h.m.SelectProject("pc")
		moveTo(h, "pc")
		openHarness(t, h, "h", "ctrl+space")
		h.update(reconnectedMsg{h.srv})
		h.srv.take()
		act(h)
		notOnB1(name, h.srv.take())
		moveTo(h, "")
		moveTo(h, "pb")
		moveTo(h, "pc")
		if at := h.m.Selection(); at.Project != "pc" || at.Tab != "" || h.m.awaiting {
			t.Fatalf("%s: the window is at %+v (waiting %v), want nothing open in pc", name, at, h.m.awaiting)
		}
		wantKeyTo(t, h, name, "")
	}

	// With a session open it asks for nothing.
	h := spaceWindow(t, "b1")
	h.update(reconnectedMsg{h.srv})
	if got := asked(h); !slices.Equal(got, []string{"show"}) {
		t.Fatalf("reconnecting on b1 sent %q, want only a show", got)
	}
}

// Someone else opens a tab in the empty project A picked: nothing opens, and
// a float coming and going over it leaves A there.
func TestATabArrivingInAPickedEmptyProject(t *testing.T) {
	h := spaceWindow(t, "b1")
	h.server(screenOf("b1", 48, map[int]string{0: "session b1"}))
	h.m.SelectProject("pc")
	moveTo(h, "pc")
	c1 := protocol.TabInfo{ID: "c1", Name: "gamma one", Kind: "shell", ProjectID: "pc"}
	bring(h, c1)
	if p := h.plain(); strings.Contains(p, "session b1") || !strings.Contains(p, "Nothing open") {
		t.Fatalf("the terminal shows b1 in pc:\n%s", p)
	}
	wantKeyTo(t, h, "c1 there", "")
	h.m.OpenScope(GlobalFloat, "harness")
	h.m.CloseFloat()
	wantNotPulledTo(t, h.srv.take())
	wantKeyTo(t, h, "the harness closed", "")
	h.m.focusAsInput("c1")
	wantShows(t, h, "picking c1", "c1:c1")
}

// A picks an empty project just as the server takes the window to b1. The
// server takes the pick first and the window's show of b1 after it, so that
// is where both end up: the list for the pick, in between, doesn't leave
// nothing open.
func TestAShowSentAfterAnEmptyProjectIsPicked(t *testing.T) {
	h := spaceWindow(t, "a1")
	moveTo(h, "pb") // the server's goto
	h.m.SelectProject("pc")
	land(h, "b1")
	wantShows(t, h, "at b1's screen", "b1:b1")
	moveTo(h, "pc") // the pick
	wantShows(t, h, "at the pick's list")
	moveTo(h, "pb") // the show
	wantShows(t, h, "at the show's list")
	wantKeyTo(t, h, "after both", "b1")

	// A pick answered before any show leaves nothing behind.
	h = spaceWindow(t, "b1")
	h.m.SelectProject("pc")
	moveTo(h, "pc")
	h.m.focusAsInput("b1")
	moveTo(h, "pb")
	if h.m.showMoved {
		t.Fatal("the window still expects a move")
	}
	wantKeyTo(t, h, "back on b1", "b1")
}

// The session A left for an empty project ends before the server has taken the
// pick. The window doesn't tell the server it's on the next session there,
// which the server would take last, and A would be back in the project they left.
func TestTheSessionLeftForAnEmptyProjectEnds(t *testing.T) {
	a9 := protocol.TabInfo{ID: "a9", Name: "alpha nine", Kind: "shell", ProjectID: "pa"}
	keys := map[string]string{"nothing": ""}
	for open, name := range windowFloats {
		keys[name] = open
	}
	for over, open := range keys {
		going := func(gone bool) *harness {
			h := spaceWindow(t, "a1")
			bring(h, a9)
			h.m.focusAsInput("a9")
			h.m.SelectProject("pc")
			if open != "" {
				h.press(open)
				wantFloat(t, h, "on the way", over)
			}
			if !h.m.goingEmpty() {
				t.Fatalf("not on the way to pc: %+v", h.m.Selection())
			}
			h.srv.take()
			if gone {
				bring(h) // a9 has gone, and the pick is still on its way
				wantNotPulledTo(t, h.srv.take())
			}
			return h
		}

		for _, gone := range []bool{true, false} { // or one list says both
			h := going(gone)
			moveTo(h, "pc")
			wantNotPulledTo(t, h.srv.take())
			if at := h.m.Selection(); at.Project != "pc" || !h.m.nothingOpen() {
				t.Fatalf("with %s over it the window is at %+v, want pc with nothing open", over, at)
			}
		}

		// Never answered, or refused, A is on the next session.
		for _, no := range []func(*Model){(*Model).pickLate, (*Model).projectRefused} {
			h := going(true)
			no(h.m)
			if !slices.ContainsFunc(h.srv.take(), func(m protocol.Message) bool {
				return m.Type == protocol.TypeShow && len(m.Shown) > 0 && m.Shown[0].Tab == h.m.focused
			}) || h.m.projectOf(h.m.focused) != "pa" || h.m.nothingOpen() {
				t.Fatalf("with %s over it and no answer the window is at %+v", over, h.m.Selection())
			}
		}
	}
}

// A goes from an empty project to b1, back to it and to b1 again before the
// server answers, then its three lists come. The last show named b1, so the
// window is on b1: it doesn't wait to be told of a tab.
func TestBackOnATabBeforeTheServerAnswers(t *testing.T) {
	h := spaceWindow(t, "b1")
	h.m.SelectProject("pc")
	moveTo(h, "pc")
	h.m.SelectProject("pb")
	h.m.SelectProject("pc")
	h.m.SelectProject("pb")
	for _, p := range []string{"pb", "pc", "pb"} {
		moveTo(h, p)
	}
	if at := h.m.Selection(); at.Project != "pb" || at.Tab != "b1" || h.m.awaiting {
		t.Fatalf("the window is at %+v (waiting %v), want b1", at, h.m.awaiting)
	}
	wantKeyTo(t, h, "back on b1", "b1")
}

// Connecting again in an empty project, the show names no tab: naming the
// one A left would put its flag out.
func TestConnectingAgainInAnEmptyProjectNamesNoTab(t *testing.T) {
	h := spaceWindow(t, "b1")
	h.m.SelectProject("pc")
	moveTo(h, "pc")
	h.srv.take()
	h.update(reconnectedMsg{h.srv})
	wantShows(t, h, "connecting again", ":")
	moveTo(h, "")
	moveTo(h, "pc")
	if at := h.m.Selection(); at.Project != "pc" || at.Tab != "" {
		t.Fatalf("the window is at %+v, want nothing open in pc", at)
	}
}

// Connecting again when the empty project can't be gone back to as it was:
// the window always ends somewhere.
func TestConnectingAgainWhenTheEmptyProjectChanged(t *testing.T) {
	var noTop, noB1 []protocol.TabInfo
	for _, tab := range listTabs {
		if tab.ProjectID != "" {
			noTop = append(noTop, tab)
		}
		if tab.ID != "b1" {
			noB1 = append(noB1, tab)
		}
	}
	again := func(project string, tabs []protocol.TabInfo) (*harness, string) {
		h := spaceWindow(t, "b1")
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pb"})
		h.m.landProject(project)
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: project})
		if !h.m.nothingOpen() {
			t.Fatalf("something is open in %q", project)
		}
		h.srv.take()
		h.update(reconnectedMsg{h.srv})
		sent := h.srv.take()
		if got := showsIn(sent); !slices.Equal(got, []string{":"}) {
			t.Fatalf("in %q: sent shows %q, want an empty one", project, got)
		}
		i := slices.IndexFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeProject })
		if i < 0 || sent[i].Project != project {
			t.Fatalf("in %q: the project wasn't asked for: %+v", project, sent)
		}
		return h, sent[i].ID
	}
	list := func(h *harness, project string, tabs []protocol.TabInfo) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: project})
	}

	// The project has gone: to the tab A left for it, with tabs at the top
	// level or none, or to another when that has gone too.
	for name, c := range map[string]struct {
		tabs []protocol.TabInfo
		gone bool
	}{"tabs at the top": {listTabs, false}, "none at the top": {noTop, false}, "b1 gone too": {noB1, true}} {
		before := c.tabs
		if c.gone {
			before = listTabs
		}
		h, ask := again("pc", before)
		list(h, "", c.tabs)
		h.srv.take()
		h.server(protocol.Message{Type: protocol.TypeError, ID: ask, Text: "no project pc"})
		shows := showsIn(h.srv.take())
		list(h, h.m.projectOf(h.m.focused), c.tabs) // the server's answer
		if h.m.nothingOpen() || !h.m.isTab(h.m.focused) || c.gone == (h.m.focused == "b1") ||
			len(shows) == 0 || shows[len(shows)-1] != h.m.focused+":"+h.m.focused {
			t.Errorf("%s: on %q (nothing open %v), shows %q", name, h.m.focused, h.m.nothingOpen(), shows)
		}
	}

	// It gained a tab: the server goes to that, and so does the window.
	h, _ := again("pc", listTabs)
	c1 := append(slices.Clone(listTabs), protocol.TabInfo{ID: "c1", Name: "gamma one", Kind: "shell", ProjectID: "pc"})
	list(h, "", c1)
	list(h, "pc", c1)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "c1", Focused: "c1"})
	if h.m.focused != "c1" || h.m.nothingOpen() || h.m.awaiting {
		t.Errorf("gained a tab: on %q, nothing open %v", h.m.focused, h.m.nothingOpen())
	}
	wantKeyTo(t, h, "gained a tab", "c1")

	// Nothing open at the top level stays so.
	h, _ = again("", noTop)
	list(h, "", noTop)
	if h.m.project != "" || !h.m.nothingOpen() || h.m.picked {
		t.Errorf("at the top level: in %q, nothing open %v, picked %v", h.m.project, h.m.nothingOpen(), h.m.picked)
	}
	wantKeyTo(t, h, "at the top level", "")
}
