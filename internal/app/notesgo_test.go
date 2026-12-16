package app

import (
	"slices"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// Going from the notifications list to what isn't a tab: the main harness
// and the floating space's shells, which open as floats.

// askingWindow is a w×hh window on tab a, with the main harness (top) and a
// scratch shell (fa) both waiting on A, the harness longest, and the history
// that says so.
func askingWindow(t *testing.T, w, hh int) *harness {
	t.Helper()
	h := start(t, testSettings(t), w, hh, threeTabs)
	h.m.now = func() time.Time { return claudeNow }
	tabs := withShells(floatOf("fa", "top", 3))
	i, j := tabIndex(tabs, "top"), tabIndex(tabs, "fa")
	tabs[i].State, tabs[i].NeedsYou, tabs[i].Since = "needs_you", "start 2A?", claudeNow.Unix()-120
	tabs[j].Name, tabs[j].State, tabs[j].NeedsYou, tabs[j].Since = "try a fix", "needs_you", "run ls?", claudeNow.Unix()-60
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: []protocol.Notification{
		{At: claudeNow.UnixMilli() - 60_000, Tab: "fa", Name: "try a fix", Kind: protocol.NotifyNeedsYou, Text: "run ls?"},
		{At: claudeNow.UnixMilli() - 120_000, Tab: "top", Name: "harness", Kind: protocol.NotifyNeedsYou, Text: "start 2A?"},
	}})
	h.m.reads.Seen = claudeNow.Add(-time.Hour).UnixMilli()
	h.m.clearToast()
	return h
}

func unreadTabs(h *harness) []string {
	var out []string
	for _, r := range h.m.notesRowsNow() {
		if r.Unread {
			out = append(out, r.Tab)
		}
	}
	return out
}

// listWidths are a wide window, one with the strip, one with the rail and
// one with the terminal alone.
var listWidths = []int{160, 125, 100, 70}

func TestListGoesToAScratchShell(t *testing.T) {
	for _, w := range listWidths {
		h := askingWindow(t, w, 30)
		h.press("ctrl+b", "N")
		h.clicked(noteListAt(h).X+4, noteListRowAt(t, h, "run ls?"))
		if spaceShows(h) != "fa" || h.m.Selection().Tab != "a" {
			t.Fatalf("%d wide: the space shows %q with %q behind it", w, spaceShows(h), h.m.Selection().Tab)
		}
		if h.m.notes != nil {
			t.Errorf("%d wide: the list stayed over the shell", w)
		}
		if got := unreadTabs(h); !slices.Equal(got, []string{"top"}) {
			t.Errorf("%d wide: unread %v after looking at the shell", w, got)
		}
		h.press("x")
		if k := h.srv.last(t, protocol.TypeKey); k.Tab != "fa" {
			t.Errorf("%d wide: a key went to %q, want the shell", w, k.Tab)
		}
	}
}

func TestListOpensTheMainHarnessAsAFloat(t *testing.T) {
	for _, w := range listWidths {
		h := askingWindow(t, w, 30)
		h.press("ctrl+b", "N")
		h.srv.take()
		h.clicked(noteListAt(h).X+4, noteListRowAt(t, h, "start 2A?"))
		answerHarness(h, h.srv.last(t, protocol.TypeHarness), "top")
		if f := harnessUp(h); f == nil || f.Tab() != "top" || h.m.Selection().Tab != "a" {
			t.Fatalf("%d wide: open float %+v with %q behind it", w, h.m.OpenFloatNow(), h.m.Selection().Tab)
		}
		if h.m.notes != nil {
			t.Errorf("%d wide: the list stayed over the harness", w)
		}
		if got := unreadTabs(h); !slices.Equal(got, []string{"fa"}) {
			t.Errorf("%d wide: unread %v after looking at the harness", w, got)
		}
	}
}

// ctrl+shift+g with the list up and all of it read goes on to what has
// waited longest, and the list gives way to the float it opens.
func TestCtrlShiftGFromAReadListHidesItForAFloat(t *testing.T) {
	h := askingWindow(t, 160, 30)
	h.m.reads.Seen = claudeNow.UnixMilli()
	h.press("ctrl+b", "N", "ctrl+shift+g")
	if harnessUp(h) == nil || h.m.notes != nil {
		t.Fatalf("float %+v, list up %v", h.m.OpenFloatNow(), h.m.notes != nil)
	}
}

// What arrives from the shell or harness A has open is read already, and
// stays so once it closes.
func TestWhatComesFromAnOpenFloatIsRead(t *testing.T) {
	h := askingWindow(t, 160, 30)
	h.m.reads.Seen = claudeNow.UnixMilli()
	h.m.goToWaitingTab("fa")
	h.m.now = func() time.Time { return claudeNow.Add(time.Minute) }
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: claudeNow.UnixMilli() + 60_000, Tab: "fa", Kind: protocol.NotifyDone}}})
	if got := unreadTabs(h); len(got) != 0 {
		t.Fatalf("unread %v with the shell open", got)
	}
	h.press(`ctrl+\`)
	if got := unreadTabs(h); spaceShown(h) || len(got) != 0 {
		t.Fatalf("unread %v after closing it", got)
	}
}

// A session's notes or plugin space being up isn't A looking at the session.
func TestAPluginsSpaceDoesntReadItsSession(t *testing.T) {
	h := askingWindow(t, 160, 30)
	h.m.floats = append(h.m.floats, protocol.TabInfo{ID: "sp", FloatOf: "top", Space: "tally.main"})
	if id := h.m.floatSeen(&floatSpace{shown: "sp"}); id != "" {
		t.Errorf("a plugin's space counts as seeing %q", id)
	}
	if id := h.m.floatSeen(&floatSpace{shown: "fa"}); id != "fa" {
		t.Errorf("the shell counts as seeing %q", id)
	}
}

// A shell being closed is still listed by the server, but can't be gone to.
func TestAShellBeingClosedIsntInNeedsYou(t *testing.T) {
	h := askingWindow(t, 160, 30)
	h.m.spaceClosing = map[string]time.Time{"fa": claudeNow}
	for _, r := range h.m.notesRowsNow() {
		if r.Tab == "fa" && r.Relative {
			t.Fatalf("it's still pinned: %+v", r)
		}
	}
	h.m.goToNote(noteRow{Tab: "fa"})
	if h.m.notice != "That session has closed" || spaceShown(h) {
		t.Fatalf("notice %q, space open %v", h.m.notice, spaceShown(h))
	}
}

// An old visit to a shell still open is kept, as a tab's is.
func TestPruneKeepsVisitsToOpenShells(t *testing.T) {
	h := askingWindow(t, 160, 30)
	old := claudeNow.AddDate(0, 0, -5).UnixMilli()
	r := noteReads{Visited: map[string]int64{"fa": old, "gone": old}}
	r.prune(claudeNow, h.m.everyTab())
	if len(r.Visited) != 1 || r.Visited["fa"] != old {
		t.Errorf("visits %v", r.Visited)
	}
}

func TestPluginToastAboutAScratchShellShows(t *testing.T) {
	h := askingWindow(t, 160, 30)
	h.m.pluginToast(protocol.Message{Tab: "fa", Text: "2 decisions", Name: "Decisions"})
	if h.m.shownToast() == nil {
		t.Fatal("no toast")
	}
	h.press("ctrl+shift+g")
	if spaceShows(h) != "fa" {
		t.Errorf("the space shows %q", spaceShows(h))
	}
}

// Looking at a shell reads its rows for good, not just while it's open.
func TestRowsStayReadOnceTheFloatCloses(t *testing.T) {
	h := askingWindow(t, 160, 30)
	h.press(`ctrl+\`)
	if spaceShows(h) != "fa" {
		t.Fatalf("the space shows %q", spaceShows(h))
	}
	h.press(`ctrl+\`)
	if got := unreadTabs(h); spaceShown(h) || !slices.Equal(got, []string{"top"}) {
		t.Fatalf("unread %v after closing the shell", got)
	}
}

// A window too small for a float says so, and the list stays.
func TestListStaysWhenTheFloatDoesntFit(t *testing.T) {
	for _, tab := range []string{"top", "fa"} {
		h := askingWindow(t, 160, 30)
		h.press("ctrl+b", "N")
		h.resize(24, 6)
		h.m.notice = ""
		h.m.goToNote(noteRow{Tab: tab})
		if h.m.OpenFloatNow() != nil || h.m.notice == "" || h.m.notes == nil {
			t.Errorf("%s: float %+v, notice %q, list up %v", tab, h.m.OpenFloatNow(), h.m.notice, h.m.notes != nil)
		}
	}
}

// A click on a row or the toast after ctrl+b ends the prefix, so the next
// key is typed into the float.
func TestGoingToAFloatEndsThePrefix(t *testing.T) {
	h := askingWindow(t, 160, 30)
	h.press("ctrl+b", "N", "ctrl+b")
	h.clicked(noteListAt(h).X+4, noteListRowAt(t, h, "run ls?"))
	h.srv.take()
	h.press("N")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "fa" || h.m.notes != nil {
		t.Errorf("the key went to %q, list up %v", k.Tab, h.m.notes != nil)
	}
}

// The list gives way to a harness gone to from Everything's waiting row.
func TestEverythingsWaitingHarnessHidesTheList(t *testing.T) {
	h := askingWindow(t, 160, 30)
	h.press("ctrl+b", "N")
	h.m.goToWaiting("top")
	answerHarness(h, h.srv.last(t, protocol.TypeHarness), "top")
	if h.m.Selection().Tab != "top" || h.m.OpenFloatNow() != nil || h.m.notes != nil {
		t.Errorf("on %+v, float %+v, list up %v", h.m.Selection(), h.m.OpenFloatNow(), h.m.notes != nil)
	}
}

// Going to the shell that's already showing ends copy mode, as going
// anywhere does.
func TestGoingToTheShellShowingEndsCopyMode(t *testing.T) {
	h := askingWindow(t, 160, 30)
	h.press(`ctrl+\`)
	h.server(screenOf("fa", 5, map[int]string{0: "some text"}))
	h.press("ctrl+b", "N", "ctrl+b", "[")
	if h.m.copy == nil {
		t.Fatal("not in copy mode")
	}
	h.m.goToNote(noteRow{Tab: "fa"})
	if h.m.copy != nil || h.m.mode != modeTab {
		t.Errorf("copy %v, mode %v", h.m.copy != nil, h.m.mode)
	}
}
