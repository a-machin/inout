package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// busyWindow is a window as full as the user's gets: 80 sessions over 10
// projects, with notes notifications from today.
func busyWindow(tb testing.TB, notes int) *Model {
	tb.Helper()
	s, err := settings.Load(filepath.Join(tb.TempDir(), "none.json"))
	if err != nil {
		tb.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 21, 50, 0, 0, time.Local)
	m := New(newFake(), Options{Settings: s, Home: "/home/me", Clipboard: func(string) error { return nil }}) // never the real one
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
	for i := range 6 {
		tabs = append(tabs, protocol.TabInfo{ID: "s" + strconv.Itoa(i), Name: "Decisions", Kind: "space", FloatOf: "t" + strconv.Itoa(i), Space: "decisions/list", State: ""})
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
	if len(m.notesAll) != notes || len(m.allTabs)+len(m.floats) != len(tabs) {
		tb.Fatalf("%d notifications and %d tabs in the window", len(m.notesAll), len(m.allTabs))
	}
	return m
}

// fullWindow is busyWindow with as many sessions wanting A as a long day
// leaves: a third of them, half of those on a decision.
func fullWindow(tb testing.TB) *Model {
	tb.Helper()
	m := busyWindow(tb, 500)
	tabs := append([]protocol.TabInfo(nil), m.allTabs...)
	for i := range tabs {
		if i%3 != 0 {
			continue
		}
		tabs[i].Look, tabs[i].LookAt = "", m.now().Unix()-int64(i*60)
		source := "agent"
		if i%2 == 0 {
			source = decisionsPlugin
		}
		tabs[i].Attention = []protocol.Attention{{Source: source, Text: "Which one?", Mark: "◆"}}
	}
	m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: append(tabs, m.floats...), Projects: m.projects, Project: "p3"}}) // the open session's
	if n := len(m.waitingOrder()); n < 25 {
		tb.Fatalf("%d sessions waiting", n)
	}
	return m
}

// BenchmarkScreen is a row of the open session changing and the drawing after
// it, in a window with a long day's sessions waiting.
func BenchmarkScreen(b *testing.B) {
	m := fullWindow(b)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		m.Update(serverMsg{gen: m.gen, msg: rowOf(m.focused, 0, "line "+strconv.Itoa(i))})
		m.View()
	}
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

// BenchmarkOutput is a line of the open tab's screen changing and the drawing
// after it, up to 60 times a second while a program prints.
func BenchmarkOutput(b *testing.B) {
	m := busyWindow(b, 500)
	tab := m.focused
	line := func(i int) string {
		return "\x1b[38;2;120;200;90m⏺\x1b[m Some \x1b[1mbold\x1b[m output with \x1b[48;2;40;40;60m a background \x1b[m and a counter " + strconv.Itoa(i) + strings.Repeat(" text", 10)
	}
	lines := map[int]string{}
	for y := range 55 {
		lines[y] = line(y)
	}
	send := func(full bool, lines map[int]string) {
		m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeScreen, Tab: tab, Rows: 55, Full: full, Lines: lines, Cursor: &protocol.Cursor{}}})
	}
	send(true, lines)
	if m.screens[tab] == nil {
		b.Fatal("the open tab has no screen")
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		send(false, map[int]string{50: line(i)})
		m.View()
	}
}

// BenchmarkOutputInPanes is a line changing in the open tab, as in
// BenchmarkOutput, with every pane of a split full of text: panes=2 less
// panes=1 is what a second pane adds to a drawing. BenchmarkOutput's window
// has nothing open, so it leaves out the program's own lines, and panes=1 here
// is slower than it. kept is with what stays the same kept, as in the real
// program when a session prints. A key works the columns out again.
func BenchmarkOutputInPanes(b *testing.B) {
	for _, open := range []int{10, 80} {
		for _, panes := range []int{1, 2, 3, 4} {
			name := fmt.Sprintf("tabs=%d/panes=%d", open, panes)
			b.Run(name, func(b *testing.B) { benchPanes(b, open, panes, false) })
			b.Run(name+"/kept", func(b *testing.B) { benchPanes(b, open, panes, true) })
		}
	}
}

func benchPanes(b *testing.B, open, panes int, kept bool) {
	m := busyWindow(b, 500)
	m.kept.on = kept
	m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Project: "p0", Tabs: slices.Clone(m.allTabs[:open]), Projects: m.projects}})
	m.goToTab("t0")
	tabs := []string{"t0", "t1", "t2", "t3"}[:panes]
	// Two columns, then a second pane under each.
	for i, tab := range tabs[1:] {
		at, side := tabs[0], layout.SideRight
		switch i {
		case 1:
			at, side = tabs[1], layout.SideDown
		case 2:
			side = layout.SideDown
		}
		if why := m.SplitBeside(tab, at, side); why != "" {
			b.Fatal(why)
		}
	}
	// send sets lines of tab's screen, each as wide as its pane, to text i.
	send := func(tab string, full bool, i int, ys ...int) {
		w, h := m.inFrame(m.paneRect(tab))
		lines := map[int]string{}
		for _, y := range ys {
			if y < h {
				lines[y] = ansi.Truncate("\x1b[38;2;120;200;90m⏺\x1b[m in"+tab+"x \x1b[1mbold\x1b[m output with \x1b[48;2;40;40;60m a background \x1b[m "+
					strconv.Itoa(i+y)+strings.Repeat(" text", 40), w, "")
			}
		}
		m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeScreen, Tab: tab, Rows: h, Full: full, Lines: lines, Cursor: &protocol.Cursor{}}})
	}
	every := make([]int, 60)
	for y := range every {
		every[y] = y
	}
	for _, tab := range tabs {
		send(tab, true, 0, every...)
	}
	shown := m.View().Content
	for _, tab := range tabs {
		if !strings.Contains(shown, "in"+tab+"x") {
			b.Fatalf("%s is not on screen", tab)
		}
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		send(tabs[0], false, i, 5)
		m.View()
	}
}

func BenchmarkUnreadCount(b *testing.B) {
	m := busyWindow(b, 500)
	b.ReportAllocs()
	for b.Loop() {
		m.notesUnread()
	}
}

// BenchmarkKept is a drawing in the real program, which keeps what stays the
// same: after a session prints a line, a turn of the working mark, and a
// message that may change the columns.
func BenchmarkKept(b *testing.B) {
	for _, c := range []struct {
		name string
		msg  func(m *Model, i int) tea.Msg
	}{
		{"printing", func(m *Model, i int) tea.Msg { return line(m, i) }},
		{"spinner", func(*Model, int) tea.Msg { return spinTickMsg{} }},
		{"columns", func(*Model, int) tea.Msg { return workingTickMsg{} }},
	} {
		for _, tabs := range []int{10, 100} {
			b.Run(c.name+"/tabs="+strconv.Itoa(tabs), func(b *testing.B) {
				m := keepingWindow(b, tabs)
				b.ReportAllocs()
				for i := 0; b.Loop(); i++ {
					m.Update(c.msg(m, i))
					m.View()
				}
			})
		}
	}
}
