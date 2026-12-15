package app

import (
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
	}}
	r.prune(now)
	if _, ok := r.Visited["old"]; ok {
		t.Error("a visit from before yesterday should go")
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
	h.m.rememberDock()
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
	h.m.rememberDock()
	st := loadAppState(paths.AppState())
	if st.NotesVisited["other"] != at || st.NotesVisited["mine"] != at {
		t.Fatalf("saved %+v", st.NotesVisited)
	}
}

func TestClosingNoLongerMovesSeen(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, waitTabs())
	h.m.reads.Seen, h.m.notesSeen = 1234, 1234
	h.press("ctrl+b", "N")
	h.press("esc")
	if h.m.reads.Seen != 1234 || h.m.notesSeen != 1234 {
		t.Fatalf("closing moved the floor to %d / %d", h.m.reads.Seen, h.m.notesSeen)
	}
}
