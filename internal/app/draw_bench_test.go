package app

import (
	"fmt"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// busyWindow is a window as full as Ash's gets: 80 sessions over 10
// projects, with notes notifications from today.
func busyWindow(tb testing.TB, notes int) *Model {
	tb.Helper()
	s, err := settings.Load(filepath.Join(tb.TempDir(), "none.json"))
	if err != nil {
		tb.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 21, 50, 0, 0, time.Local)
	m := New(newFake(), Options{Settings: s, Home: "/home/me"})
	m.now = func() time.Time { return now }
	m.Update(tea.WindowSizeMsg{Width: 220, Height: 60})
	var projects []protocol.ProjectInfo
	for i := range 10 {
		projects = append(projects, protocol.ProjectInfo{ID: "p" + strconv.Itoa(i), Name: "Project number " + strconv.Itoa(i), ForumNew: i})
	}
	var tabs []protocol.TabInfo
	for i := range 80 {
		t := protocol.TabInfo{
			ID: "t" + strconv.Itoa(i), Name: fmt.Sprintf("Session %d with a name", i), Kind: "claude", Order: i,
			ProjectID: "p" + strconv.Itoa(i%10), Key: fmt.Sprintf("%dA1", i), Title: "A title", Emoji: "🦢", State: "done",
		}
		switch {
		case i%8 == 0:
			t.State = "working"
		case i%20 == 3:
			t.State, t.NeedsYou, t.Since = "needs_you", "which one?", now.Unix()-600
		}
		tabs = append(tabs, t)
	}
	m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects}})
	kinds := []string{protocol.NotifyForum, protocol.NotifyDone, protocol.NotifyForum, protocol.NotifyDone, protocol.NotifyLook}
	var list []protocol.Notification
	for i := range notes {
		list = append(list, protocol.Notification{
			At: now.UnixMilli() - int64(i)*60_000, Tab: "t" + strconv.Itoa(i%90), Name: "Session", Kind: kinds[i%len(kinds)],
			Text: "Claude has finished what it was doing", Project: "p" + strconv.Itoa(i%10),
		})
	}
	m.reads.Seen = now.Add(-3 * time.Hour).UnixMilli()
	m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeNotifications, Notifications: list}})
	if len(m.notesAll) != notes || len(m.allTabs) != len(tabs) {
		tb.Fatalf("%d notifications and %d tabs in the window", len(m.notesAll), len(m.allTabs))
	}
	return m
}

// BenchmarkDraw is one drawing of a busy window, which Bubble Tea does after
// every message: each key, and each change to what a program shows.
func BenchmarkDraw(b *testing.B) {
	for _, notes := range []int{0, 500} {
		b.Run("notes="+strconv.Itoa(notes), func(b *testing.B) {
			m := busyWindow(b, notes)
			b.ReportAllocs()
			for b.Loop() {
				m.View()
			}
		})
	}
}

func BenchmarkUnreadCount(b *testing.B) {
	m := busyWindow(b, 500)
	b.ReportAllocs()
	for b.Loop() {
		m.notesUnread()
	}
}
