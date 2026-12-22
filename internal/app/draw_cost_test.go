package app

import (
	"strconv"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// The unread count is on screen all the time and the window is drawn after
// every message, so a day's notifications mustn't make each drawing slower
// by building the whole list for one number.
func TestDrawingDoesntBuildTheNotificationList(t *testing.T) {
	const notes = 500
	draw := func(notes int) float64 {
		m := busyWindow(t, notes)
		if notes > 0 && m.notesUnread() == 0 {
			t.Fatal("nothing is unread, so the count isn't drawn")
		}
		return testing.AllocsPerRun(10, func() { m.View() })
	}
	none, full := draw(0), draw(notes)
	if more := full - none; more > notes {
		t.Fatalf("drawing with %d notifications makes %.0f more allocations than with none", notes, more)
	}
}

// The count is what counting the list's own unread rows gives, whatever has
// been read and whether or not the list is up.
func TestUnreadCountIsTheListsOwn(t *testing.T) {
	m := busyWindow(t, 500)
	now := m.now().UnixMilli()
	check := func(when string) {
		t.Helper()
		if got, want := m.notesUnread(), noteUnread(m.notesRowsNow()); got != want {
			t.Errorf("%s: %d unread, the list has %d", when, got, want)
		}
	}
	check("as it starts")
	for hours := range 9 {
		m.reads = noteReads{Seen: now - int64(hours)*3_600_000}
		check("seen up to " + strconv.Itoa(hours) + "h ago")
	}
	for i := range 90 {
		m.reads.visit("t"+strconv.Itoa(i), now-int64(i)*600_000)
	}
	check("sessions visited at different times")
	m.reads.Shown = now - 1_800_000
	check("the list shown half an hour ago")
	m.notesAll = append([]protocol.Notification{{At: now, Kind: protocol.NotifyPlugin, Plugin: "Tally"}, {At: now, Kind: protocol.NotifyForum}}, m.notesAll...)
	check("entries with no session")
	m.allTabs[3].State, m.allTabs[4].State = "done", "needs_you"
	check("another session waiting")
	m.allTabs = nil
	check("before the tabs arrive")
}
