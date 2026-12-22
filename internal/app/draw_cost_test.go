package app

import (
	"runtime"
	"strconv"
	"testing"
	"unsafe"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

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

// Tabs are big, and copying all of them several times at every drawing was
// most of the memory a drawing used, which then had to be collected.
func TestDrawingDoesntCopyTheTabs(t *testing.T) {
	m := busyWindow(t, 0)
	m.View() // what is kept from one drawing to the next
	tabs := uint64(len(m.allTabs)) * uint64(unsafe.Sizeof(protocol.TabInfo{}))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	waiting := m.waitingOrder()
	m.noteInput()
	runtime.ReadMemStats(&after)
	if len(waiting) == 0 {
		t.Fatal("no session is waiting, so there is nothing to list")
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > tabs {
		t.Fatalf("finding who is waiting and what the notifications are built from uses %dKB, and the whole tab list is %dKB", used>>10, tabs>>10)
	}
}

// The canvas is kept from one drawing to the next, and nothing of an earlier
// drawing shows in a later one. A window this narrow has cells nothing draws
// on, where it would.
func TestDrawingLeavesNothingBehind(t *testing.T) {
	m := busyWindow(t, 0)
	m.Update(tea.WindowSizeMsg{Width: 1, Height: 5})
	fresh := m.View().Content
	used := m.canvas
	for y := range 5 {
		used.SetCell(0, y, &uv.Cell{Content: "X", Width: 1})
	}
	if got := m.View().Content; got != fresh {
		t.Fatalf("drawn over a used canvas %q, on a new one %q", got, fresh)
	}
	if m.canvas != used {
		t.Fatal("the second drawing made a new canvas")
	}
	m.Update(tea.WindowSizeMsg{Width: 220, Height: 60})
	m.View()
	if m.canvas.Width() != 220 || m.canvas.Height() != 60 {
		t.Fatalf("the canvas is %dx%d after the window became 220x60", m.canvas.Width(), m.canvas.Height())
	}
}

// The count is what counting the list's own unread rows gives, whatever has
// been read.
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
