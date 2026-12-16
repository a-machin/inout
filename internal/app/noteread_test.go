package app

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

func TestReadByFloor(t *testing.T) {
	r := noteReads{Seen: 100}
	if !r.read(protocol.Notification{At: 100}, "t1") {
		t.Error("an entry at the floor should be read")
	}
	if r.read(protocol.Notification{At: 101}, "t1") {
		t.Error("an entry after the floor should be unread")
	}
}

func TestReadByVisit(t *testing.T) {
	r := noteReads{Visited: map[string]int64{"t1": 200}}
	if !r.read(protocol.Notification{At: 150}, "t1") {
		t.Error("t1 at 150 was before the visit at 200")
	}
	if r.read(protocol.Notification{At: 250}, "t1") {
		t.Error("t1 at 250 is after the visit")
	}
	if r.read(protocol.Notification{At: 150}, "t2") {
		t.Error("t2 was never visited")
	}
}

func TestReadTablessByShown(t *testing.T) {
	r := noteReads{Shown: 200, Visited: map[string]int64{"t1": 999}}
	if !r.read(protocol.Notification{At: 150}, "") {
		t.Error("a tabless entry before Shown should be read")
	}
	if r.read(protocol.Notification{At: 250}, "") {
		t.Error("a tabless entry after Shown should be unread")
	}
}

func TestReadsMergeKeepsLaterVisit(t *testing.T) {
	a := noteReads{Seen: 5, Shown: 9, Visited: map[string]int64{"t1": 100, "t2": 300}}
	b := noteReads{Seen: 7, Shown: 2, Visited: map[string]int64{"t1": 200}}
	got := mergeReads(a, b)
	if got.Visited["t1"] != 200 || got.Visited["t2"] != 300 || len(got.Visited) != 2 {
		t.Errorf("visited %v", got.Visited)
	}
	if got.Seen != 7 || got.Shown != 9 {
		t.Errorf("seen %d shown %d", got.Seen, got.Shown)
	}
}

func TestPruneDropsBeforeYesterday(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)
	yesterday := time.Date(2026, 12, 14, 0, 0, 0, 0, time.Local).UnixMilli()
	r := noteReads{Visited: map[string]int64{
		"old":  yesterday - 1,
		"edge": yesterday,
		"new":  now.UnixMilli(),
		"open": yesterday - 1,
	}}
	r.prune(now, nil)
	if len(r.Visited) != 4 {
		t.Errorf("with no tabs yet some went: %v", r.Visited)
	}
	r.prune(now, []protocol.TabInfo{{ID: "open"}})
	if _, ok := r.Visited["old"]; ok {
		t.Error("a closed session's visit from before yesterday should go")
	}
	if r.Visited["open"] != yesterday-1 {
		t.Error("an open session's visit should stay, however old")
	}
	if r.Visited["edge"] != yesterday || r.Visited["new"] == 0 {
		t.Errorf("visited %v", r.Visited)
	}
}

func TestSavedReadsSurviveRestart(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{Settings: testSettings(t), AppState: paths.AppState()}
	h := startWith(t, o, 120, 30, waitTabs())
	at := time.Now().UnixMilli()
	h.m.reads.visit("t1", at)
	h.m.reads.Shown = at
	h.m.rememberState()
	h2 := startWith(t, o, 120, 30, waitTabs())
	if h2.m.reads.Visited["t1"] != at || h2.m.reads.Shown != at {
		t.Fatalf("reloaded %+v", h2.m.reads)
	}
}

func TestSavingKeepsAnotherWindowsVisit(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{Settings: testSettings(t), AppState: paths.AppState()}
	h := startWith(t, o, 120, 30, waitTabs())
	at := time.Now().UnixMilli()
	saveAppState(paths.AppState(), appState{NotesVisited: map[string]int64{"other": at}})
	h.m.reads.visit("mine", at)
	h.m.rememberState()
	st := loadAppState(paths.AppState())
	if st.NotesVisited["other"] != at || st.NotesVisited["mine"] != at {
		t.Fatalf("saved %+v", st.NotesVisited)
	}
}

func TestClosingNoLongerMovesSeen(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, waitTabs())
	h.m.reads.Seen = 1234
	h.press("ctrl+b", "N")
	h.press("ctrl+b", "N")
	if h.m.reads.Seen != 1234 {
		t.Fatalf("closing moved the floor to %d", h.m.reads.Seen)
	}
}

func TestListHidesWhenYouGoSomewhere(t *testing.T) {
	h := noteListHarness(t)
	h.press("ctrl+b", "N")
	if !h.m.notesShowing() {
		t.Fatal("the list isn't showing")
	}
	before := h.m.Selection().Tab
	h.press("ctrl+shift+p")
	if h.m.Selection().Tab == before {
		t.Fatalf("ctrl+shift+p stayed on %q", before)
	}
	if h.m.notesShowing() || strings.Contains(h.plain(), "NOTIFICATIONS") {
		t.Fatalf("the list stayed after going to %q", h.m.Selection().Tab)
	}
}

func TestListHidesWhenTheSessionChangesBySomeOtherRoute(t *testing.T) {
	h := noteListHarness(t)
	h.press("ctrl+b", "N")
	h.m.SelectTab("b") // column 1 and column 2 go this way
	if h.m.notesShowing() {
		t.Fatal("SelectTab left the list up")
	}
	h.press("ctrl+b", "N")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "c", Focused: "c"}) // the server moves the window
	if h.m.Selection().Tab != "c" {
		t.Fatalf("on %q: the server's move didn't land", h.m.Selection().Tab)
	}
	if h.m.notesShowing() {
		t.Fatal("a move by the server left the list up")
	}
}

func TestListStaysWhenOnlyTheScopeChanges(t *testing.T) {
	h := noteListHarness(t)
	h.press("ctrl+b", "N")
	h.m.SelectEverything()
	if !h.m.notesShowing() {
		t.Fatal("picking Everything hid the list: the session didn't change")
	}
}

func TestSwitchingSessionsReadsItsRows(t *testing.T) {
	h := noteListHarness(t)
	unread := func(tab string) bool {
		for _, r := range noteRows(h.m.noteInput()) {
			if r.Tab == tab && r.Heading == "" && r.Unread {
				return true
			}
		}
		return false
	}
	if !unread("b") {
		t.Fatal("b's done row should start unread")
	}
	h.m.SelectTab("b") // as a click in column 2 does
	if h.m.Selection().Tab != "b" {
		t.Fatalf("on %q", h.m.Selection().Tab)
	}
	if unread("b") {
		t.Fatal("going to b left its rows unread")
	}
	if h.m.reads.Visited["b"] == 0 {
		t.Fatalf("visited %v", h.m.reads.Visited)
	}
}

func TestLeavingASessionReadsWhatArrivedWhileYouWereOnIt(t *testing.T) {
	h := noteListHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: claudeNow.UnixMilli() - 1000, Tab: "d", Name: "zsh", Kind: protocol.NotifyDone, Text: "Claude has finished"}}})
	h.press("ctrl+shift+p")
	if h.m.Selection().Tab == "d" {
		t.Fatal("still on d")
	}
	for _, r := range noteRows(h.m.noteInput()) {
		if r.Tab == "d" && r.Unread {
			t.Fatalf("d's row is unread after leaving it: %+v", r)
		}
	}
}

func TestSelectionHookIgnoresNoSession(t *testing.T) {
	h := noteListHarness(t)
	h.m.reads.Visited = nil
	h.m.notesOnSelect(Selection{Tab: "b"}, Selection{Tab: ""})
	if _, ok := h.m.reads.Visited[""]; ok || h.m.reads.Visited["b"] == 0 {
		t.Fatalf("visited %v: want b, not an empty id", h.m.reads.Visited)
	}
	h.m.reads.Visited = nil
	h.m.notesOnSelect(Selection{Tab: "b", Project: "x"}, Selection{Tab: "b", Project: "y"})
	if len(h.m.reads.Visited) != 0 {
		t.Fatalf("a move within one session recorded %v", h.m.reads.Visited)
	}
}

func TestGoingSomewhereSavesTheVisit(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{Settings: testSettings(t), AppState: paths.AppState()}
	h := noteStart(t, o, 120, 30, noteTabs())
	h.m.SelectTab("b")
	if st := loadAppState(paths.AppState()); st.NotesVisited["b"] != claudeNow.UnixMilli() {
		t.Fatalf("saved %+v", st.NotesVisited)
	}
}

// secondWindow is another window on the same app.json, on tab on, with the
// history the server has.
func secondWindow(t *testing.T, o Options, on string, tabs []protocol.TabInfo, history []protocol.Notification) *harness {
	t.Helper()
	h := startWith(t, o, 120, 30, nil)
	h.m.now = func() time.Time { return claudeNow }
	h.m.openOn = on
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	if got := h.m.Selection().Tab; got != on {
		t.Fatalf("the second window is on %q, want %s", got, on)
	}
	h.server(protocol.Message{Type: protocol.TypeNotifications, ID: notesAsk, Notifications: history})
	return h
}

// unreadRow reports whether tab has an unread row.
func unreadRow(h *harness, tab string) bool {
	for _, r := range h.m.notesRowsNow() {
		if r.Tab == tab && r.Unread {
			return true
		}
	}
	return false
}

// What arrives in the session A is watching is read in every window, and
// after a restart.
func TestWhatYouWatchedArriveStaysRead(t *testing.T) {
	float := protocol.TabInfo{ID: "f1", Name: "space", Kind: "shell", FloatOf: "d"}
	tabs := append(noteTabs(), float)
	for _, c := range []struct {
		name, tab, typ string
		at             int64
	}{
		{"pushed", "d", protocol.TypeNotified, noteAt(3, 13, 59)},
		{"pushed, the server's clock ahead", "d", protocol.TypeNotified, claudeNow.UnixMilli() + 5000},
		{"pushed from its float", "f1", protocol.TypeNotified, noteAt(3, 13, 59)},
		{"in a reply", "d", protocol.TypeNotifications, noteAt(3, 13, 59)},
		{"in a reply from its float", "f1", protocol.TypeNotifications, noteAt(3, 13, 59)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("INOUT_STATE_DIR", t.TempDir())
			o := Options{Settings: testSettings(t), AppState: paths.AppState()}
			saveAppState(paths.AppState(), appState{NotesSeen: noteAt(3, 0, 0)}) // a window that started that day
			h := noteStart(t, o, 120, 30, tabs)
			history := []protocol.Notification{{At: c.at, Tab: c.tab, Name: "zsh", Kind: protocol.NotifyDone, Text: "Claude has finished"}}
			h.server(protocol.Message{Type: c.typ, Notifications: history})
			if unreadRow(secondWindow(t, o, "b", tabs, history), "d") {
				t.Fatalf("unread in a second window; saved %v", loadAppState(paths.AppState()).NotesVisited)
			}
		})
	}
}

// What arrives in another session is no visit, and saves nothing.
func TestWhatArrivesElsewhereIsNoVisit(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{Settings: testSettings(t), AppState: paths.AppState()}
	h := noteStart(t, o, 120, 30, noteTabs())
	h.m.reads.Seen = noteAt(3, 10, 0)
	before := loadAppState(paths.AppState()).NotesVisited
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: noteAt(3, 13, 59), Tab: "b", Name: "ring buffer", Kind: protocol.NotifyDone, Text: "Claude has finished"}}})
	if after := loadAppState(paths.AppState()).NotesVisited; !maps.Equal(before, after) {
		t.Fatalf("saved %v, was %v", after, before)
	}
	if !unreadRow(h, "b") {
		t.Fatal("b's entry is read though A isn't on it")
	}
}

// A question A looked at on Friday is still read on Monday, and one A never
// looked at is still unread.
func TestAQuestionLookedAtStaysReadOverAWeekend(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{Settings: testSettings(t), AppState: paths.AppState()}
	asked := claudeNow.AddDate(0, 0, -3)
	tabs := noteTabs()
	tabs[0].Since, tabs[2].LookAt = asked.Unix(), asked.Unix() // a asked, c flagged
	history := []protocol.Notification{
		{At: asked.UnixMilli(), Tab: "a", Name: "access logs PR", Kind: protocol.NotifyNeedsYou, Text: "push the fix?"},
		{At: asked.UnixMilli(), Tab: "c", Name: "README", Kind: protocol.NotifyLook, Text: "read the install steps"},
	}
	saveAppState(paths.AppState(), appState{NotesSeen: asked.Add(-time.Hour).UnixMilli(),
		NotesVisited: map[string]int64{"a": asked.Add(time.Minute).UnixMilli(), "closed": asked.UnixMilli()}})
	check := func(h *harness, when string) {
		t.Helper()
		if unreadRow(h, "a") {
			t.Errorf("%s: the question A looked at is unread again", when)
		}
		if !unreadRow(h, "c") {
			t.Errorf("%s: the one A never looked at is read", when)
		}
	}
	h := secondWindow(t, o, "d", tabs, history)
	check(h, "on Monday")
	h.m.SelectTab("b")  // saves
	h.m.rememberState() // and so does this
	check(secondWindow(t, o, "d", tabs, history), "after a save")
	if st := loadAppState(paths.AppState()); st.NotesVisited["closed"] != 0 {
		t.Errorf("a closed session's old visit was kept: %v", st.NotesVisited)
	}
}

// Saving before the tabs have come drops no visit.
func TestSavingBeforeTheTabsComeKeepsVisits(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	old := claudeNow.AddDate(0, 0, -3).UnixMilli()
	saveAppState(paths.AppState(), appState{NotesSeen: 1, NotesVisited: map[string]int64{"a": old}})
	h := startWith(t, Options{Settings: testSettings(t), AppState: paths.AppState()}, 120, 30, nil)
	h.m.now = func() time.Time { return claudeNow }
	h.m.saveReads()
	h.m.rememberState()
	if st := loadAppState(paths.AppState()); st.NotesVisited["a"] != old {
		t.Fatalf("saved %v", st.NotesVisited)
	}
}

// Two windows saving at once don't share a temporary file: every save works
// and none leaves a file behind.
func TestWindowsSavingAtOnceAllSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	errs := make(chan error, 200)
	var wg sync.WaitGroup
	for range 200 {
		wg.Go(func() { errs <- saveAppState(path, appState{NotesSeen: 1}) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Fatalf("%d files left, want only app.json", len(left))
	}
}
