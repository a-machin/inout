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
	f := &testTabFloat{testFloat: testFloat{name: "harness:pa"}, tab: "am", inner: Rect{X: 80, Y: 5, W: 50, H: 20}}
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

// A new connection starts from the tab focus is on, though the old one was
// shown nothing.
func TestReconnectShowsTheTabLeftBehind(t *testing.T) {
	h := spaceWindow(t, "b1")
	openFloatOverNothing(t, h)
	h.m.CloseFloat()
	h.srv.take()
	h.update(reconnectedMsg{h.srv})
	wantShows(t, h, "reconnecting", "b1:b1")
	moveTo(h, "")
	moveTo(h, "pb")
	h.server(screenOf("b1", 48, map[int]string{0: "session b1"}))
	wantShows(t, h, "after its lists")
	if !strings.Contains(h.plain(), "session b1") {
		t.Fatal("the terminal doesn't show b1")
	}
	wantKeyTo(t, h, "after its lists", "b1")

	// The same when it was waiting for the server's tab.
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
		wantHarness(t, h, "once both have come", "harness:main")
		wantKeyTo(t, h, "once both have come", "h")
		// Only that move: the server's own next one is waited for.
		moveTo(h, "pa")
		if !h.m.awaiting {
			t.Fatal("the window didn't wait for the server's tab")
		}
		land(h, "a2")
		wantHarness(t, h, "at the server's tab", "")
		wantShows(t, h, "at the server's tab", "a2:a2")
	}
}

// The same on the way back from another project's harness, and with two
// moves on their way.
func TestHarnessOpenedAsTheWindowMovesBack(t *testing.T) {
	h := listWindow(t, "b1")
	h.m.OpenHarness("pa")
	answerHarness(h, h.srv.last(t, protocol.TypeHarness), "am")
	moveTo(h, "pa")
	h.press("ctrl+shift+s") // closed: the window asks for b1 again
	ask := askedHarness(t, h, "ctrl+space")
	moveTo(h, "pb")
	if h.m.awaiting {
		t.Fatal("the window waits for a screen that won't come")
	}
	answerHarness(h, ask, "h")
	wantShows(t, h, "back in Beta", "b1+h:h")

	h = listWindow(t, "a1")
	h.m.focusAsInput("b1")
	h.m.focusAsInput("a1")
	ask = askedHarness(t, h, "ctrl+space")
	moveTo(h, "pb")
	moveTo(h, "pa")
	if h.m.awaiting {
		t.Fatal("two moves: the window waits for a screen that won't come")
	}
	answerHarness(h, ask, "h")
	wantHarness(t, h, "two moves", "harness:main")
	wantShows(t, h, "two moves", "a1+h:h")
}
