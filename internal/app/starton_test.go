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
	wantHarness(t, h, "at the first tabs", "harness:main")
	ask := h.srv.last(t, protocol.TypeHarness)
	if ask.Project != "" {
		t.Fatalf("asked for %q, want the main harness", ask.Project)
	}
	if h.m.focused != "h" { // the top level's first tab, as without it
		t.Fatalf("%q is under it, want h", h.m.focused)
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
	wantHarness(t, h, "once it has a size", "harness:main")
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
	wantHarness(t, h, "asked for one that has gone", "harness:main")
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
	if h.m.mode != modeHelp {
		t.Fatal("help didn't open")
	}
	h.first(quietTabs())
	if h.m.mode != modeHelp || h.m.OpenFloatNow() != nil {
		t.Errorf("mode %v, %v open; want only help", h.m.mode, h.m.OpenFloatNow())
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
