package app

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// quietTabs is listTabs with nothing waiting on A.
func quietTabs() []protocol.TabInfo {
	tabs := slices.Clone(listTabs)
	for i := range tabs {
		if tabs[i].State == "needs_you" {
			tabs[i].State = "done"
		}
	}
	return tabs
}

// newWindow is a 200×50 window that has had no tabs yet, told to open on
// tab needsYou.
func newWindow(t *testing.T, needsYou string) *harness {
	t.Helper()
	h := &harness{t: t, srv: newFake()}
	h.m = New(h.srv, Options{Settings: testSettings(t), Home: "/home/me", NeedsYou: needsYou})
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	return h
}

// first sends the window tabs, at the top level as a new connection is.
func (h *harness) first(tabs []protocol.TabInfo) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects})
}

func TestStartsOnMainHarness(t *testing.T) {
	h := newWindow(t, "")
	h.first(quietTabs())
	wantHarness(t, h, "at the first tabs", "global-float")
	ask := h.srv.last(t, protocol.TypeHarness)
	if ask.Project != "" {
		t.Fatalf("asked for %q, want the main harness", ask.Project)
	}
	if h.m.focused != "l1" { // the top level's first tab but the harness
		t.Fatalf("%q is under it, want l1", h.m.focused)
	}
	answerHarness(h, ask, "h")
	wantKeyTo(t, h, "once it's ready", "h")
	h.press("ctrl+space")
	// Never again: not at a later list, nor after a reconnect.
	h.first(quietTabs())
	wantHarness(t, h, "at a later list", "")
	h.update(reconnectedMsg{h.srv})
	h.first(quietTabs())
	wantHarness(t, h, "after a reconnect", "")
}

// The size can come after the tabs: the harness waits for it.
func TestStartsOnMainHarnessBeforeItsSize(t *testing.T) {
	h := &harness{t: t, srv: newFake()}
	h.m = New(h.srv, Options{Settings: testSettings(t), Home: "/home/me"})
	h.first(quietTabs())
	h.srv.none(t, protocol.TypeHarness)
	if h.m.notice != "" {
		t.Fatalf("notice %q", h.m.notice)
	}
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	wantHarness(t, h, "once it has a size", "global-float")
	h.press("ctrl+space")
	h.update(tea.WindowSizeMsg{Width: 190, Height: 50})
	wantHarness(t, h, "resized", "")
}

func TestStartsOnWaitingSession(t *testing.T) {
	flagged := quietTabs()
	for i := range flagged {
		if flagged[i].ID == "a1" {
			flagged[i].Look, flagged[i].LookAt = "which tag?", 5
		}
	}
	both := slices.Clone(flagged)
	for i := range both {
		if both[i].ID == "b3" {
			both[i].State, both[i].Since = "needs_you", 9 // after a1
		}
	}
	for _, c := range []struct {
		name, openOn string
		tabs         []protocol.TabInfo
		want         string
	}{
		{"one that needs A", "", listTabs, "b3"},
		{"one that flagged itself", "", flagged, "a1"},
		{"the longest waiting", "", both, "a1"},
		{"the one asked for", "b3", both, "b3"},
		{"asked for one that isn't waiting", "b1", quietTabs(), "b1"},
		{"asked for one that has gone", "gone", both, "a1"},
	} {
		h := newWindow(t, c.openOn)
		h.first(c.tabs)
		if f := h.m.OpenFloatNow(); f != nil || h.m.focused != c.want {
			t.Errorf("%s: %v open, on %q; want nothing over %q", c.name, f, h.m.focused, c.want)
		}
		h.srv.none(t, protocol.TypeHarness)
		h.first(quietTabs())
		wantHarness(t, h, c.name+": at a later list", "")
	}
	// The one asked for has gone and nothing waits: the harness.
	h := newWindow(t, "gone")
	h.first(quietTabs())
	wantHarness(t, h, "asked for one that has gone", "global-float")
}

func TestStartsEmpty(t *testing.T) {
	noHarness := slices.DeleteFunc(quietTabs(), func(t protocol.TabInfo) bool { return t.Role == "harness" })
	for _, tabs := range [][]protocol.TabInfo{nil, noHarness} {
		h := newWindow(t, "")
		h.first(tabs)
		h.first(quietTabs()) // one made later doesn't open by itself
		wantHarness(t, h, "with no harness tab", "")
		h.srv.none(t, protocol.TypeHarness)
	}
}

// What A did before the tabs came stays as it is.
func TestStartLeavesWhatAHasDone(t *testing.T) {
	for _, tabs := range [][]protocol.TabInfo{quietTabs(), listTabs} {
		h := newWindow(t, "")
		f := &testFloat{name: "f"}
		h.m.OpenFloat(f)
		h.first(tabs)
		if h.m.OpenFloatNow() != f || f.closed != 0 {
			t.Errorf("%v is open, want the float A opened", h.m.OpenFloatNow())
		}
	}
	h := newWindow(t, "")
	h.press("ctrl+shift+?")
	if !h.m.helpUp() {
		t.Fatal("help didn't open")
	}
	h.first(quietTabs())
	if !h.m.helpUp() || len(h.m.shell.under) != 0 {
		t.Errorf("%v open over %v; want only help", h.m.OpenFloatNow(), h.m.shell.under)
	}
	h = newWindow(t, "")
	h.press("ctrl+t")
	h.first(quietTabs())
	wantHarness(t, h, "with a new tab asked for", "")
}

// A window with no room for the harness opens without it, saying nothing.
func TestStartsInATooSmallWindow(t *testing.T) {
	h := newWindow(t, "")
	h.update(tea.WindowSizeMsg{Width: 60, Height: 6})
	h.first(quietTabs())
	wantHarness(t, h, "at 6 rows", "")
	if h.m.notice != "" {
		t.Errorf("notice %q", h.m.notice)
	}
}

// With no other tab at the top level, the one under the harness is its own.
func TestStartsOnTheOnlyTopLevelTab(t *testing.T) {
	h := newWindow(t, "")
	h.first(slices.DeleteFunc(quietTabs(), func(t protocol.TabInfo) bool { return t.ID == "l1" || t.ID == "l2" }))
	wantHarness(t, h, "with no loose tab", "global-float")
	if h.m.focused != "h" {
		t.Fatalf("%q is under it, want h", h.m.focused)
	}
}

// withNotes is tabs with the top level's notes after its harness.
func withNotes(tabs []protocol.TabInfo) []protocol.TabInfo {
	at := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == "h" }) + 1
	return slices.Insert(tabs, at, protocol.TabInfo{ID: "n", Kind: "notes", Name: "Notes", Order: tabs[at-1].Order})
}

// The top level's notes aren't what's under the harness while there's another
// tab: A would close the harness and type in them.
func TestStartsWithNotesOpen(t *testing.T) {
	for want, gone := range map[string][]string{"l1": nil, "n": {"l1", "l2"}} {
		h := newWindow(t, "")
		h.first(slices.DeleteFunc(withNotes(quietTabs()), func(t protocol.TabInfo) bool { return slices.Contains(gone, t.ID) }))
		wantHarness(t, h, "with the notes open", "global-float")
		if h.m.focused != want {
			t.Errorf("without %v, %q is under it, want %s", gone, h.m.focused, want)
		}
	}
}

// waiting is quietTabs with ids waiting on A, the first the longest.
func waiting(ids ...string) []protocol.TabInfo {
	tabs := quietTabs()
	for i := range tabs {
		if at := slices.Index(ids, tabs[i].ID); at >= 0 {
			tabs[i].State, tabs[i].Since = "needs_you", int64(at+1)
		}
	}
	return tabs
}

// A main harness that has waited longest, or is the tab asked for, opens as
// its float. A project's main agent opens as a tab.
func TestStartsOnAWaitingHarness(t *testing.T) {
	for _, c := range []struct {
		name, openOn string
		tabs         []protocol.TabInfo
		float, under string
	}{
		{"the main harness waits longest", "", waiting("h", "b3"), "global-float", "l1"},
		{"the main harness waits, not longest", "", waiting("b3", "h"), "", "b3"},
		{"asked for the main harness", "h", waiting("b3"), "global-float", "l1"},
		{"a project's main agent waits", "", waiting("am"), "", "am"},
	} {
		h := newWindow(t, c.openOn)
		h.first(c.tabs)
		wantHarness(t, h, c.name, c.float)
		if h.m.focused != c.under {
			t.Errorf("%s: on %q, want %q", c.name, h.m.focused, c.under)
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: c.tabs, Projects: listProjects, Project: projectIn(c.under)})
		wantHarness(t, h, c.name+": at a later list", c.float)
	}
}

// ctrl+shift+g opens a waiting main harness as its float, and pressed again
// goes on to the next session waiting.
func TestGoToNeedsYouOpensTheHarness(t *testing.T) {
	h := listWindow(t, "a1")
	list := func(tabs []protocol.TabInfo) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pa"})
		h.m.toast = nil // the toast for what changed
		h.srv.take()
	}
	list(waiting("h", "am"))
	ask := askedHarness(t, h, "ctrl+shift+g")
	wantHarness(t, h, "ctrl+shift+g", "global-float")
	if h.m.focused != "a1" {
		t.Fatalf("%q is under it, want a1", h.m.focused)
	}
	answerHarness(h, ask, "h")
	h.press("ctrl+shift+g")
	wantHarness(t, h, "again", "")
	wantKeyTo(t, h, "again", "am") // a project's main agent is a tab
	h.srv.take()
	h.press("ctrl+shift+g")
	wantHarness(t, h, "from am", "global-float")

	// The session under it is the next when it's the one that waits.
	answerHarness(h, h.srv.last(t, protocol.TypeHarness), "h")
	h.press("ctrl+shift+g")
	wantHarness(t, h, "with am under it", "")
	wantKeyTo(t, h, "with am under it", "am")

	// Nothing else waiting: nothing happens, its own toast up or not.
	list(waiting("h"))
	f := openHarness(t, h, "h", "ctrl+shift+g")
	for _, toasted := range []bool{false, true} {
		if toasted {
			h.m.toast = &toast{tab: "h", kind: toastNeedsYou, until: h.m.now().Add(toastFor)}
		}
		h.srv.take()
		h.press("ctrl+shift+g")
		if sent := h.srv.take(); h.m.OpenFloatNow() != f || len(sent) != 0 {
			t.Fatalf("nothing else waiting (toast %v): %v open, sent %+v", toasted, h.m.OpenFloatNow(), sent)
		}
	}
}

// A toast about the main harness goes to its float, and one about a session
// to its tab.
func TestGoToNeedsYouHarnessToast(t *testing.T) {
	h := listWindow(t, "a1")
	for _, c := range []struct{ tab, float, on string }{{"h", "global-float", "a1"}, {"b1", "", "b1"}} {
		h.m.toast = &toast{tab: c.tab, kind: toastDone, until: h.m.now().Add(toastFor)}
		h.press("ctrl+shift+g")
		wantHarness(t, h, "toast about "+c.tab, c.float)
		if h.m.focused != c.on || h.m.toast != nil {
			t.Fatalf("toast about %s: on %q, toast %+v", c.tab, h.m.focused, h.m.toast)
		}
	}
}

// With nothing waiting ctrl+shift+g leaves any float up.
func TestGoToNeedsYouLeavesAFloatWithNothingWaiting(t *testing.T) {
	h := newWindow(t, "l1")
	h.first(quietTabs())
	f := &testFloat{name: "f", pass: map[string]bool{"ctrl+shift+g": true}}
	h.m.OpenFloat(f)
	h.press("ctrl+shift+g")
	if h.m.OpenFloatNow() != f || f.closed != 0 {
		t.Fatalf("%v is open, want the float", h.m.OpenFloatNow())
	}
}

// With three waiting, ctrl+shift+g goes round all of them, longest first,
// from the one A is on.
func TestGoToNeedsYouGoesRound(t *testing.T) {
	h := listWindow(t, "a1")
	list := func(project string) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: waiting("a2", "b1", "b3"), Projects: listProjects, Project: project})
		h.m.toast = nil // the toast for what changed
	}
	list("pa")
	for _, want := range []string{"a2", "b1", "b3", "a2", "b1"} {
		h.press("ctrl+shift+g")
		if h.m.focused != want {
			t.Fatalf("went to %q, want %s", h.m.focused, want)
		}
		list(projectIn(want))
	}
}

// From a harness, the main one's float or the project's in the main area, the
// round goes on from its own tab.
func TestGoToNeedsYouGoesRoundFromTheHarness(t *testing.T) {
	for _, c := range []struct{ tab, key string }{{"am", "ctrl+shift+s"}, {"h", "ctrl+space"}} {
		h := listWindow(t, "a1")
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: waiting("a1", c.tab, "b3"), Projects: listProjects, Project: "pa"})
		h.m.toast = nil
		if c.tab == "h" {
			openHarness(t, h, c.tab, c.key)
		} else {
			h.press(c.key)
		}
		h.press("ctrl+shift+g")
		wantHarness(t, h, "from "+c.tab, "")
		if h.m.focused != "b3" {
			t.Fatalf("from %s it went to %q, want b3", c.tab, h.m.focused)
		}
	}
}

// Under any other float the one A is on is the tab the terminal shows.
func TestGoToNeedsYouGoesRoundUnderAnotherFloat(t *testing.T) {
	h := listWindow(t, "b3")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: waiting("a1", "b3", "b1"), Projects: listProjects, Project: "pb"})
	h.m.toast = nil
	h.m.OpenFloat(&testFloat{name: "f", pass: map[string]bool{"ctrl+shift+g": true}})
	h.press("ctrl+shift+g")
	if h.m.focused != "b1" || h.m.OpenFloatNow() != nil {
		t.Fatalf("went to %q with %v open, want b1 and nothing", h.m.focused, h.m.OpenFloatNow())
	}
}

// With search open before the tabs come, the harness doesn't open over it
// and take what A is typing.
func TestStartLeavesSearchOpen(t *testing.T) {
	h := newWindow(t, "")
	h.m.Focus(BlockProjects)
	h.press("/")
	if h.m.searching() == nil {
		t.Fatal("search didn't open")
	}
	h.first(quietTabs())
	wantHarness(t, h, "with search open", "")
	typeText(h, "alpha")
	if b := h.m.searching(); b == nil || b.q.Value() != "alpha" {
		t.Fatalf("search %+v, want alpha typed in it", b)
	}
}
