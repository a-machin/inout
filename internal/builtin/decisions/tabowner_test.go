package decisions

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/calls"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
)

// The decisions tab belongs to no session: it goes by the session the window
// the user last focused is on.

// on is whether a snapshot is the tab's with the user on tab here, whose session's
// group is first.
func on(here, session string) func(pane.Snapshot) bool {
	return func(s pane.Snapshot) bool {
		return s.Overlay != nil && s.Overlay.Here == here && len(s.Overlay.Groups) == 2 && s.Overlay.Groups[0].Session == session
	}
}

func TestTheTabFollowsWhereItWasShown(t *testing.T) {
	h, r := standalone(t, overlayTwoTabWorld)
	tab := r.connectAs(pane.Hello{Mode: "tab"})
	board := r.connectAs(pane.Hello{Mode: "tab-board"})
	mark := ""
	shown := func(what, window, id, session string) {
		t.Helper()
		h.Shown(tabSpace, window, id, "", "", "")
		s := tab.until(what, func(s pane.Snapshot) bool { return on(id, session)(s) && s.Overlay.Shown != mark })
		if s.Overlay.Shown == "" {
			t.Errorf("%s: no mark", what)
		}
		mark = s.Overlay.Shown
		board.until(what+" on the big picture", func(s pane.Snapshot) bool {
			return s.Overlay != nil && s.Overlay.Here == id && s.Overlay.Shown == mark
		})
	}
	shown("tab 1", "w1", "t1", "s1")
	shown("tab 2", "w2", "t2", "s2")
	// A window moving to another session isn't the tab being shown.
	h.Focus("w2", "t1")
	h.Notice(tabKey, "after")
	if s := tab.until("the notice", func(s pane.Snapshot) bool { return s.Notice == "after" }); !on("t2", "s2")(s) || s.Overlay.Shown != mark {
		t.Errorf("after window/focus: here %q, mark %q", s.Overlay.Here, s.Overlay.Shown)
	}
	// The same window from the same session is a new showing all the same.
	shown("tab 2 again", "w2", "t2", "s2")
}

func TestAnotherSpaceShownIsNotTheTab(t *testing.T) {
	h, _ := standalone(t, overlayTwoTabWorld)
	h.Shown("decisions.other", "w1", "t1", "", "", "")
	h.Shown(tabSpace, "", "t1", "", "", "")
	if h.shown != (showing{}) {
		t.Errorf("shown %+v", h.shown)
	}
}

// A program that outlives serve has the marks of the last one.
func TestMarksAreNewAfterARestart(t *testing.T) {
	seen := map[string]bool{}
	for range 3 {
		h, _ := standalone(t, overlayTwoTabWorld)
		for range 3 {
			h.Shown(tabSpace, "w1", "t1", "", "", "")
			if seen[h.shown.mark] || h.shown.mark == "" {
				t.Errorf("mark %q again", h.shown.mark)
			}
			seen[h.shown.mark] = true
		}
	}
}

// serve hears it from InOut as it does window/focus, by asking for it.
func TestServeAsksForSpaceShown(t *testing.T) {
	if !slices.Contains(subscribe, "space/shown") {
		t.Errorf("subscribes to %v", subscribe)
	}
	r := startServeWith(t, twoTabs, reopenAnswers)
	p := (&paneRig{t: t, dir: r.dir}).connectAs(pane.Hello{Mode: "tab"})
	r.notify("space/shown", map[string]any{"space": "decisions.overlay", "window": "w1", "tab": "t1"})
	p.until("tab 1", func(s pane.Snapshot) bool { return s.Overlay != nil && s.Overlay.Here == "t1" && s.Overlay.Shown != "" })
}

func TestATabConnectingLateGetsTheSessionAIsOn(t *testing.T) {
	h, r := standalone(t, overlayTwoTabWorld)
	h.Shown(tabSpace, "w2", "t2", "", "", "")
	h.Shown(tabSpace, "w1", "t1", "", "", "")
	s := r.connectAs(pane.Hello{Mode: "tab"}).until("the first", func(pane.Snapshot) bool { return true })
	if !on("t1", "s1")(s) {
		t.Errorf("first snapshot %+v", s.Overlay)
	}
}

// Before InOut says where the user is, or on a tab serve doesn't know, there's no
// session to put first: newest first, as for any overlay with no owner.
func TestTheTabWithNoKnownSessionSaysSo(t *testing.T) {
	h, r := standalone(t, overlayTwoTabWorld)
	tab := r.connectAs(pane.Hello{Mode: "tab"})
	tab.until("newest first", on("", "s2"))
	h.Shown(tabSpace, "w1", "t1", "", "", "")
	tab.until("tab 1", on("t1", "s1"))
	h.Shown(tabSpace, "w1", "t9", "", "", "")
	tab.until("a tab serve doesn't know", on("", "s2"))
}

func TestThePaneIsNotToldWhereAIs(t *testing.T) {
	h, r := standalone(t, overlayTwoTabWorld)
	h.Focus("w1", "t1")
	s := r.connect("w1").until("the pane's", func(s pane.Snapshot) bool { return s.Tab.ID == "t1" })
	if s.Overlay != nil {
		t.Errorf("the pane was sent %+v", s.Overlay)
	}
}

// The popovers these were are gone. Taken for a pane, one would be a pane
// in no window.
func TestServeTurnsAwayAProgramItDoesNotKnow(t *testing.T) {
	h, r := standalone(t, overlayTwoTabWorld)
	for _, mode := range []string{"overlay", "board", "dashboard", "other"} {
		c, err := net.Dial("unix", filepath.Join(r.dir, pane.Socket))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		b, _ := json.Marshal(pane.Hello{Mode: mode, Window: "w1"})
		c.Write(append(b, '\n'))
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if got, err := io.ReadAll(c); err != nil || len(got) > 0 {
			t.Errorf("%s: read %q, %v, want the connection closed", mode, got, err)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.conns) != 0 || len(h.windows) != 0 {
		t.Errorf("%d connections and windows %v kept", len(h.conns), h.windows)
	}
}

func TestThePopoverActionsAreGone(t *testing.T) {
	x := holdRig(t)
	x.h.Focus("w1", "t1")
	for _, do := range []string{"dismiss", "board", "dashboard"} {
		x.h.apply(tabKey, pane.Action{Do: do})
		eq(t, do, x.notice(tabKey), `No action called "`+do+`".`)
	}
	eq(t, "space calls", len(x.host.with("space/open", ""))+len(x.host.with("space/hide", "")), 0)
}

func TestASendFromTheTabIsHeldByTheSessionAIsOn(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where the config lives", "s2", readyWith(1)))
	x.h.Shown(tabSpace, "w1", "t1", "", "", "")
	o := x.r.connectAs(pane.Hello{Mode: "tab"})
	o.act(pane.Action{Do: "send", Tab: "t2", Session: "s2"})
	x.running(1)
	hd := x.holds.Running()[0]
	eq(t, "owner", hd.Owner, "t1")
	eq(t, "tab", hd.Tab, "t2")
}

// p in the tab opens the panel in the window the tab is shown in, though
// another was focused since.
func TestThePanelOpensInTheWindowTheTabIsIn(t *testing.T) {
	x := holdRig(t)
	x.h.Focus("w1", "t1")
	x.h.Shown(tabSpace, "w1", "t1", "", "", "")
	x.h.Focus("w2", "t1")
	x.h.apply(tabKey, pane.Action{Do: "every"})
	x.h.mu.Lock()
	defer x.h.mu.Unlock()
	if want := map[string]string{"w1": "every"}; !reflect.DeepEqual(x.h.views, want) {
		t.Errorf("views %v, want %v", x.h.views, want)
	}
}

// One look from the tab is for both of its lists: each goes on showing the
// calls since the look before.
func TestOneLookListsTheSameCallsInBothLists(t *testing.T) {
	seen := calls.NewSeen(shortDir(t))
	if err := seen.Looked(time.Now().Add(-time.Hour).Truncate(time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	call := func(id string, ago time.Duration) store.Located {
		return store.Located{Repo: "r", Decision: &store.Decision{ID: id, Session: "s1", Kind: "choice", Section: "claudes-call", State: "ready",
			DecidedBy: "claude", Title: id, CreatedAt: time.Now().Add(-ago).UTC().Format(time.RFC3339Nano)}}
	}
	// The store says the last look was just now, as it is once looked at.
	w := world{root: "/r", tabs: twoTabWorld.tabs, looked: time.Now(),
		every: []store.Located{call("d1", 30*time.Minute), call("d2", 2*time.Hour)}}
	_, r := standaloneWith(t, w, paneDeps{seen: seen})
	tab := r.connectAs(pane.Hello{Mode: "tab"})
	board := r.connectAs(pane.Hello{Mode: "tab-board"})
	none := func(s pane.Snapshot) bool { return s.Overlay != nil && len(s.Overlay.Calls) == 0 }
	tab.until("no calls before the look", none)
	board.until("no calls before the look", none)
	tab.act(pane.Action{Do: "looked"})
	one := func(s pane.Snapshot) bool {
		return s.Overlay != nil && len(s.Overlay.Calls) == 1 && s.Overlay.Calls[0].ID == "d1"
	}
	tab.until("the call since the last look", one)
	board.until("the same call on the big picture", one)
	if got := seen.LastLooked(); time.Since(got) > 10*time.Second {
		t.Errorf("seen reads %v, want about now", got)
	}
}

// A store that can't be read says nothing about what waits, so nothing is
// sent, and it's read again soon.
func TestAFailedReadSendsNoSnapshot(t *testing.T) {
	was := readAgain
	readAgain = 20 * time.Millisecond
	t.Cleanup(func() { readAgain = was })
	var failed atomic.Bool
	failed.Store(true)
	dir := shortDir(t)
	w := overlayTwoTabWorld
	w.step, w.title = func(string, string) int { return 2 }, func(string, string) string { return "" }
	h, err := listenPanes(dir, func() world {
		if failed.Load() {
			return world{root: w.root, tabs: w.tabs, failed: true}
		}
		return w
	}, newStepKeeper(threshold.NewSteps(dir), &fakeHost{}, func() map[string]tabRecord { return w.tabs }, func() {}), &fakeHost{}, paneDeps{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &paneRig{t: t, dir: dir}
	tab, docked := r.connectAs(pane.Hello{Mode: "tab"}), r.connect("w1")
	select {
	case s := <-tab.snaps:
		t.Errorf("the tab was sent %+v", s)
	case s := <-docked.snaps:
		t.Errorf("the pane was sent %+v", s)
	case <-time.After(150 * time.Millisecond):
	}
	failed.Store(false)
	tab.until("the list once it reads", func(s pane.Snapshot) bool { return s.Overlay != nil && len(s.Overlay.Groups) == 2 })
}

func TestReadWorldSaysWhenTheReadFailed(t *testing.T) {
	old := readEvery
	readEvery = func(string) ([]store.Located, int, error) { return nil, 0, errors.New("too many open files") }
	t.Cleanup(func() { readEvery = old })
	t.Setenv("HOME", t.TempDir())
	ar := newAround(&fakeHost{}, "/r", func() ([]store.Located, int, error) { return nil, 0, nil }, func() time.Time { return time.Time{} }, realClock{})
	defer ar.Close()
	if w := readWorld(ar, newEnv(shortDir(t), findHome()), findHome(), func() time.Time { return time.Time{} }, NewLooked(shortDir(t))); !w.failed {
		t.Error("the world looks empty, not unread")
	}
}

// The tab's number is the ◆ on the top bar, not how many rows the list has.
func TestTheTabHasTheTopBarsNumber(t *testing.T) {
	w := overlayTwoTabWorld
	old := overlayDec("d3", "s-closed", time.Now().Add(-30*24*time.Hour).UTC().Format(time.RFC3339Nano))
	ready := overlayDec("d4", "s1", "2026-12-09T11:00:00.000Z")
	ready.Decision.State = "ready"
	w.every = append(slices.Clone(w.every), old, ready)
	_, r := standalone(t, w)
	for _, mode := range []string{"tab", "tab-board"} {
		s := r.connectAs(pane.Hello{Mode: mode}).until("the first", func(s pane.Snapshot) bool { return s.Overlay != nil })
		if s.Overlay.Waiting != 2 {
			t.Errorf("%s: waiting %d, want 2", mode, s.Overlay.Waiting)
		}
	}
	host := &fakeHost{}
	ar := newAround(host, w.root, func() ([]store.Located, int, error) { return w.every, 0, nil }, func() time.Time { return time.Now() }, realClock{})
	defer ar.Close()
	for _, t := range w.tabs {
		ar.TabChanged(t)
	}
	ar.Refresh()
	bar := ""
	for _, c := range host.with("tab/decorate", "") {
		if c["slot"] == "topbar" {
			bar, _ = c["text"].(string)
		}
	}
	if bar != "◆2" {
		t.Errorf("top bar %q", bar)
	}
}

func TestDecisionOpensOnlyInDestinationStrip(t *testing.T) {
	w := overlayTwoTabWorld
	h, r := standaloneWith(t, w, paneDeps{root: w.root})
	h.Focus("w1", "t1")
	h.Shown(tabSpace, "w1", "t1", "", "", "")
	h.Focus("w2", "t2")
	strip := r.connectAs(pane.Hello{Mode: "strip", Window: "w1"})
	other := r.connectAs(pane.Hello{Mode: "strip", Window: "w2"})
	panel := r.connect("w1")
	strip.until("old tab", func(s pane.Snapshot) bool { return s.Tab.ID == "t1" })
	other.until("other window", func(s pane.Snapshot) bool { return s.Tab.ID == "t2" })
	panel.until("old panel", func(s pane.Snapshot) bool { return s.Tab.ID == "t1" })
	a := pane.Action{Do: "open-strip", Folder: "/r/inout-0123abcd", ID: "d2", Tab: "t2"}
	want := "decision:" + a.Folder + "/" + a.ID
	h.apply(tabKey, a)
	h.Refresh() // The jump can reach serve before window/focus.
	h.Focus("w1", "t2")
	check := func(p *testPane, what, view string) {
		t.Helper()
		s := p.until(what, func(pane.Snapshot) bool { return true })
		if s.Tab.ID != "t2" || s.View != view {
			t.Fatalf("%s got tab %q view %q, want t2 %q", what, s.Tab.ID, s.View, view)
		}
	}
	check(strip, "the strip", want)
	check(panel, "the panel", "")
	h.Notice("w2", "check")
	check(other, "the other window", "")
	h.apply(tabKey, a)
	strip.until("same decision requested again", func(s pane.Snapshot) bool { return s.View == want })
	h.Notice("w1", "check")
	if s := strip.until("subsequent update", func(s pane.Snapshot) bool { return s.Notice == "check" }); s.View != "" {
		t.Errorf("the strip received the selection again: %q", s.View)
	}
}
