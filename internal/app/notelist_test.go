package app

import (
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

var noteNow = time.Date(2026, 12, 15, 11, 0, 0, 0, time.Local)

func rowAt(h, m int) int64 {
	return time.Date(2026, 12, 15, h, m, 0, 0, time.Local).UnixMilli()
}

func rowTexts(rows []noteRow) []string {
	var out []string
	for _, r := range rows {
		if r.Heading != "" {
			out = append(out, r.Heading)
		} else {
			out = append(out, r.Glyph+" "+r.Tab)
		}
	}
	return out
}

func wantRows(t *testing.T, rows []noteRow, want ...string) {
	t.Helper()
	got := rowTexts(rows)
	if len(got) != len(want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rows %q, want %q", got, want)
		}
	}
}

func TestRowsPinNeedsYouOldestFirst(t *testing.T) {
	rows := noteRows(noteInput{
		Tabs: []protocol.TabInfo{
			{ID: "t1", State: "needs_you", Since: 100},
			{ID: "t2", Look: "see this", LookAt: 50, Attention: []protocol.Attention{{Source: "agent", Text: "see this"}}},
		},
		Now: noteNow,
	})
	wantRows(t, rows, "NEEDS YOU", "✦ t2", "● t1", "SINCE YOU LOOKED")
}

func TestRowsNeedsYouText(t *testing.T) {
	rows := noteRows(noteInput{
		Tabs:     []protocol.TabInfo{{ID: "t1", Name: "5J1", State: "needs_you", Since: 100, NeedsYou: "wants to run make test", ProjectID: "p1"}},
		Projects: []protocol.ProjectInfo{{ID: "p1", Name: "Decisions revamp"}},
		Now:      noteNow,
	})
	r := rows[1]
	if r.What != "wants to run make test" || r.Project != "Decisions revamp" || !r.Relative {
		t.Errorf("row %+v", r)
	}
}

func TestRowsSinceYouLookedNewestFirstAndToday(t *testing.T) {
	yesterday := time.Date(2026, 12, 14, 23, 0, 0, 0, time.Local).UnixMilli()
	rows := noteRows(noteInput{
		History: []protocol.Notification{
			{At: rowAt(9, 55), Kind: protocol.NotifyDone, Tab: "a"},
			{At: rowAt(10, 58), Kind: protocol.NotifyDone, Tab: "b"},
			{At: yesterday, Kind: protocol.NotifyDone, Tab: "c"},
		},
		Now: noteNow,
	})
	wantRows(t, rows, "SINCE YOU LOOKED", "✓ b", "✓ a")
}

func TestRowsSkipPinnedSessionsEntries(t *testing.T) {
	rows := noteRows(noteInput{
		History: []protocol.Notification{{At: rowAt(10, 0), Kind: protocol.NotifyNeedsYou, Tab: "t1"}},
		Tabs:    []protocol.TabInfo{{ID: "t1", State: "needs_you", Since: 100}},
		Now:     noteNow,
	})
	wantRows(t, rows, "NEEDS YOU", "● t1", "SINCE YOU LOOKED")
}

func TestRowsGlyphs(t *testing.T) {
	cases := []struct {
		n    protocol.Notification
		want string
	}{
		{protocol.Notification{Kind: protocol.NotifyNeedsYou}, "●"},
		{protocol.Notification{Kind: protocol.NotifyLook}, "✦"},
		{protocol.Notification{Kind: protocol.NotifyDone}, "✓"},
		{protocol.Notification{Kind: protocol.NotifyStarted}, "◌"},
		{protocol.Notification{Kind: protocol.NotifyForum}, "#"},
		{protocol.Notification{Kind: protocol.NotifyPlugin, Plugin: "Decisions"}, "◆"}, // the manifest's name, as the server sends it
		{protocol.Notification{Kind: protocol.NotifyStopped}, "·"},
		{protocol.Notification{Kind: protocol.NotifyOffer}, "·"},
		{protocol.Notification{Kind: protocol.NotifyInOut}, "·"},
		{protocol.Notification{Kind: protocol.NotifyPlugin, Plugin: "tally"}, "·"},
	}
	for _, c := range cases {
		if got := noteGlyph(c.n); got != c.want {
			t.Errorf("%s/%s glyph %q, want %q", c.n.Kind, c.n.Plugin, got, c.want)
		}
	}
}

func TestRowsFoldForumPerProject(t *testing.T) {
	rows := noteRows(noteInput{
		History: []protocol.Notification{
			{At: rowAt(10, 0), Kind: protocol.NotifyForum, Tab: "a"},
			{At: rowAt(10, 5), Kind: protocol.NotifyForum, Tab: "a"},
			{At: rowAt(10, 6), Kind: protocol.NotifyForum, Tab: "a"},
		},
		Tabs:     []protocol.TabInfo{{ID: "a", ProjectID: "P"}},
		Projects: []protocol.ProjectInfo{{ID: "P", Name: "Proj", ForumNew: 2}},
		Now:      noteNow,
	})
	if len(rows) != 3 {
		t.Fatalf("rows %+v", rows)
	}
	if !rows[1].Unread || rows[1].Count != 2 || rows[1].ForumProject != "P" {
		t.Errorf("unread row %+v", rows[1])
	}
	if rows[2].Unread || rows[2].Count != 1 || rows[2].ForumProject != "P" {
		t.Errorf("read row %+v", rows[2])
	}
}

func TestRowsProjectSurvivesAClosedTab(t *testing.T) {
	rows := noteRows(noteInput{
		History: []protocol.Notification{
			{At: rowAt(10, 0), Kind: protocol.NotifyDone, Tab: "gone", Project: "P"},
			{At: rowAt(10, 5), Kind: protocol.NotifyForum, Tab: "gone", Project: "P"},
		},
		Projects: []protocol.ProjectInfo{{ID: "P", Name: "Proj"}},
		Now:      noteNow,
	})
	if len(rows) != 3 || rows[1].ForumProject != "P" || rows[2].Project != "Proj" {
		t.Errorf("rows %+v", rows)
	}
}

func TestRowsForumFoldsToOneRowAndSkipsProjectless(t *testing.T) {
	rows := noteRows(noteInput{
		History: []protocol.Notification{
			{At: rowAt(10, 0), Kind: protocol.NotifyForum, Tab: "a"},
			{At: rowAt(10, 5), Kind: protocol.NotifyForum, Tab: "b"},
			{At: rowAt(10, 6), Kind: protocol.NotifyForum, Tab: "c"},
		},
		Tabs:     []protocol.TabInfo{{ID: "a", ProjectID: "P"}, {ID: "b", ProjectID: "P"}},
		Projects: []protocol.ProjectInfo{{ID: "P", Name: "Proj"}},
		Now:      noteNow,
	})
	if len(rows) != 2 || rows[1].Count != 2 || rows[1].ForumProject != "P" || rows[1].Project != "Proj" || rows[1].Unread {
		t.Errorf("rows %+v", rows)
	}
}

func TestRowsFloatEntryIsItsParent(t *testing.T) {
	in := noteInput{
		History: []protocol.Notification{{At: rowAt(10, 0), Kind: protocol.NotifyDone, Tab: "f1"}},
		Tabs:    []protocol.TabInfo{{ID: "t1"}, {ID: "f1", FloatOf: "t1", Space: "tally.main"}},
		Now:     noteNow,
	}
	rows := noteRows(in)
	if rows[1].Tab != "t1" || !rows[1].Unread {
		t.Fatalf("row %+v", rows[1])
	}
	in.Reads.visit("t1", rowAt(10, 30))
	if noteRows(in)[1].Unread {
		t.Error("visiting t1 should read it")
	}
}

func TestRowsOpenSessionCountsAsVisited(t *testing.T) {
	in := noteInput{
		History: []protocol.Notification{{At: noteNow.UnixMilli() - 1, Kind: protocol.NotifyDone, Tab: "t1"}},
		Tabs:    []protocol.TabInfo{{ID: "t1"}},
		Open:    []string{"t1"},
		Now:     noteNow,
	}
	if noteRows(in)[1].Unread {
		t.Error("an entry for the open session should be read")
	}
	if in.Reads.Visited != nil {
		t.Error("input reads were changed")
	}
}

func TestUnreadCount(t *testing.T) {
	rows := []noteRow{
		{Heading: "NEEDS YOU"},
		{Unread: true},
		{Heading: "SINCE YOU LOOKED"},
		{Unread: true}, {Unread: false}, {Unread: true},
	}
	if got := noteUnread(rows); got != 3 {
		t.Errorf("unread %d, want 3", got)
	}
}

func TestRowsPinnedFlagRow(t *testing.T) {
	in := noteInput{
		History: []protocol.Notification{{At: rowAt(10, 0), Kind: protocol.NotifyLook, Tab: "t1"}},
		Tabs:    []protocol.TabInfo{{ID: "t1", Name: "R1", Look: "check this", LookAt: 1234, Attention: []protocol.Attention{{Source: "agent", Text: "check this"}}}},
		Now:     noteNow,
	}
	r := noteRows(in)[1]
	if r.What != "flagged you: check this" || r.Glyph != "✦" || r.At != 1234*1000 || !r.Unread {
		t.Fatalf("row %+v", r)
	}
	in.Reads.visit("t1", rowAt(10, 30))
	if noteRows(in)[1].Unread {
		t.Error("visiting t1 should make its pinned row read")
	}
}

func TestRowsFloatOnlyWaitingPinnedAsParent(t *testing.T) {
	rows := noteRows(noteInput{
		Tabs: []protocol.TabInfo{
			{ID: "t1", Name: "5J1", ProjectID: "P"},
			{ID: "f1", FloatOf: "t1", Space: "tally.main", State: "needs_you", Since: 500, NeedsYou: "wants to run ls"},
		},
		Projects: []protocol.ProjectInfo{{ID: "P", Name: "Proj"}},
		Now:      noteNow,
	})
	wantRows(t, rows, "NEEDS YOU", "● t1", "SINCE YOU LOOKED")
	r := rows[1]
	if r.Who != "5J1" || r.What != "wants to run ls" || r.At != 500*1000 || r.Project != "Proj" {
		t.Errorf("row %+v", r)
	}
}

func TestRowsFloatEntryUsesParentsProject(t *testing.T) {
	rows := noteRows(noteInput{
		History:  []protocol.Notification{{At: rowAt(10, 0), Kind: protocol.NotifyDone, Tab: "f1"}},
		Tabs:     []protocol.TabInfo{{ID: "t1", ProjectID: "P"}, {ID: "f1", FloatOf: "t1", Space: "tally.main"}},
		Projects: []protocol.ProjectInfo{{ID: "P", Name: "Proj"}},
		Now:      noteNow,
	})
	if rows[1].Project != "Proj" {
		t.Errorf("row %+v", rows[1])
	}
}

// The server puts the poster's tab on a forum entry. A post by a session A
// has looked at isn't a new question from it.
func TestRowsForumPostDoesntMakeAPinnedRowUnread(t *testing.T) {
	in := noteInput{
		History: []protocol.Notification{
			{At: rowAt(10, 30), Kind: protocol.NotifyForum, Tab: "t1", Project: "P"},
			{At: rowAt(10, 0), Kind: protocol.NotifyNeedsYou, Tab: "t1", Project: "P"},
		},
		Tabs:     []protocol.TabInfo{{ID: "t1", ProjectID: "P", State: "needs_you", Since: rowAt(10, 0) / 1000}},
		Projects: []protocol.ProjectInfo{{ID: "P", Name: "Proj", ForumNew: 1}},
		Reads:    noteReads{Visited: map[string]int64{"t1": rowAt(10, 10)}},
		Now:      noteNow,
	}
	if r := noteRows(in)[1]; r.Unread {
		t.Fatalf("a forum post made the pinned row unread: %+v", r)
	}
	in.Reads = noteReads{}
	if r := noteRows(in)[1]; !r.Unread {
		t.Fatalf("never visited, the question should be unread: %+v", r)
	}
}

// With a full history the oldest entries have been dropped, so a waiting
// session with none goes by when it asked.
func TestRowsPinnedWithItsEntryDroppedFromTheHistory(t *testing.T) {
	asked := time.Date(2026, 12, 11, 10, 0, 0, 0, time.Local)
	in := noteInput{
		Tabs: []protocol.TabInfo{{ID: "t1", State: "needs_you", Since: asked.Unix()}, {ID: "t2"}},
		Now:  noteNow,
	}
	for i := range notesKept {
		in.History = append(in.History, protocol.Notification{At: rowAt(10, 0) - int64(i), Kind: protocol.NotifyDone, Tab: "t2"})
	}
	if r := noteRows(in)[1]; r.Tab != "t1" || !r.Unread {
		t.Fatalf("never looked at: %+v", r)
	}
	in.Reads.visit("t1", asked.Add(time.Minute).UnixMilli())
	if r := noteRows(in)[1]; r.Unread {
		t.Fatalf("looked at since: %+v", r)
	}
}

// A scratch shell's owner is only who it outlives, so its rows are its own.
func TestRowsScratchShellIsItself(t *testing.T) {
	in := noteInput{
		History: []protocol.Notification{
			{At: rowAt(10, 5), Kind: protocol.NotifyNeedsYou, Tab: "f1"},
			{At: rowAt(10, 0), Kind: protocol.NotifyDone, Tab: "f1"},
		},
		Tabs: []protocol.TabInfo{
			{ID: "top", Name: "harness", Role: "harness"},
			{ID: "f1", Name: "try a fix", FloatOf: "top", State: "needs_you", Since: 500, NeedsYou: "wants to run ls"},
		},
		Now: noteNow,
	}
	rows := noteRows(in)
	wantRows(t, rows, "NEEDS YOU", "● f1", "SINCE YOU LOOKED", "✓ f1")
	if rows[1].Who != "try a fix" || rows[1].What != "wants to run ls" || rows[3].Who != "try a fix" {
		t.Errorf("rows %+v", rows)
	}
	in.Reads.visit("top", rowAt(10, 30))
	if r := noteRows(in); !r[1].Unread || !r[3].Unread {
		t.Error("looking at the harness read the shell's rows")
	}
	in.Reads.visit("f1", rowAt(10, 30))
	if r := noteRows(in); r[1].Unread || r[3].Unread {
		t.Error("looking at the shell left its rows unread")
	}
}

// A pin's tab has no project of its own: its rows show its session's.
func TestRowsShellShowsItsOwnersProject(t *testing.T) {
	rows := noteRows(noteInput{
		History:  []protocol.Notification{{At: rowAt(10, 0), Kind: protocol.NotifyDone, Tab: "f1"}},
		Tabs:     []protocol.TabInfo{{ID: "t1", ProjectID: "P"}, {ID: "f1", FloatOf: "t1", Pin: "p1", State: "needs_you", Since: 500}},
		Projects: []protocol.ProjectInfo{{ID: "P", Name: "Proj"}},
		Now:      noteNow,
	})
	if rows[1].Project != "Proj" || rows[3].Project != "Proj" {
		t.Errorf("rows %+v", rows)
	}
}
