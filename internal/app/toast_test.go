package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// waitTabs are four tabs: a and c wait on A (c the longer), b works and d is
// a shell.
func waitTabs() []protocol.TabInfo {
	return []protocol.TabInfo{
		{ID: "a", Name: "access logs PR", Kind: "claude", Order: 0, Emoji: "🐳", State: "needs_you",
			Since: claudeNow.Add(-2 * time.Minute).Unix(), NeedsYou: "push the fix?"},
		{ID: "b", Name: "ring buffer", Kind: "claude", Order: 1, Emoji: "🦊", State: "working", Since: claudeNow.Unix()},
		{ID: "c", Name: "README", Kind: "claude", Order: 2, Emoji: "🦉", State: "working",
			Since: claudeNow.Add(-30 * time.Second).Unix(), Look: "read the install steps", LookAt: claudeNow.Add(-5 * time.Minute).Unix()},
		{ID: "d", Name: "zsh", Kind: "shell", Order: 3},
	}
}

// toastHarness is a 120×30 window on tab d, with its clock at claudeNow.
func toastHarness(t *testing.T) (*harness, *time.Time) {
	t.Helper()
	h := start(t, testSettings(t), 120, 30, waitTabs())
	now := claudeNow
	h.m.now = func() time.Time { return now }
	h.press("ctrl+b", "4")
	if h.m.focused != "d" {
		t.Fatalf("on %q", h.m.focused)
	}
	return h, &now
}

// change sends the tabs again with tab id changed by f.
func change(h *harness, tabs []protocol.TabInfo, id string, f func(*protocol.TabInfo)) []protocol.TabInfo {
	tabs = slices.Clone(tabs)
	for i := range tabs {
		if tabs[i].ID == id {
			f(&tabs[i])
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	return tabs
}

// toastShows reports whether a toast is drawn: "go there" above the strip.
func toastShows(h *harness) bool {
	lines := strings.Split(h.plain(), "\n")
	return strings.Contains(strings.Join(lines[:len(lines)-1], "\n"), "go there")
}

// cellAt is the text in column x of a plain row.
func cellAt(row string, x int) string { return ansi.Cut(row, x, x+1) }

// toastRows are the toast's rows, cut to its box, and where its top left is.
func toastRows(t *testing.T, h *harness) (x, y int, rows []string) {
	t.Helper()
	lines := strings.Split(h.plain(), "\n")
	for gy, l := range lines {
		i := strings.Index(l, "go there")
		if i < 0 || gy+1 >= len(lines) {
			continue
		}
		gx := ansi.StringWidth(l[:i])
		bottom := lines[gy+1]
		x = -1
		for c := gx; c >= 0; c-- {
			if cellAt(bottom, c) == "╰" {
				x = c
				break
			}
		}
		if x < 0 {
			continue // the strip
		}
		right := -1
		for c := gx; c < h.m.w; c++ {
			if cellAt(bottom, c) == "╯" {
				right = c
				break
			}
		}
		top := gy
		for top > 0 && cellAt(lines[top], x) != "╭" {
			top--
		}
		for _, r := range lines[top : gy+2] {
			rows = append(rows, ansi.Cut(r, x, right+1))
		}
		return x, top, rows
	}
	t.Fatalf("no toast in\n%s", h.plain())
	return 0, 0, nil
}

func TestFirstConnectionOpensOnWhatNeedsYou(t *testing.T) {
	h0 := &harness{t: t, srv: newFake()}
	h0.m = New(h0.srv, Options{Settings: testSettings(t), Home: "/home/me", NeedsYou: "c"})
	h0.update(tea.WindowSizeMsg{Width: 120, Height: 30})
	h0.server(protocol.Message{Type: protocol.TypeTabs, Tabs: waitTabs()})
	if h0.m.focused != "c" {
		t.Fatalf("the first connection opened on %q, want c", h0.m.focused)
	}
	if s := h0.srv.last(t, protocol.TypeShow); s.Focused != "c" {
		t.Fatalf("show %+v", s)
	}

	// After a reconnect the window stays where A put it.
	h0.press("ctrl+b", "4")
	srv2 := newFake()
	h0.srv = srv2
	h0.update(reconnectedMsg{srv: srv2})
	h0.server(protocol.Message{Type: protocol.TypeTabs, Tabs: waitTabs()})
	if h0.m.focused != "d" {
		t.Fatalf("a reconnect moved the window to %q", h0.m.focused)
	}
}

func TestGoToNeedsYouOldestFirst(t *testing.T) {
	h, _ := toastHarness(t)
	h.press("ctrl+shift+g")
	if h.m.focused != "c" {
		t.Fatalf("ctrl+shift+g went to %q, want c (waiting longest)", h.m.focused)
	}
	// On c, the next waiting is a.
	h.press("ctrl+b", "g")
	if h.m.focused != "a" {
		t.Fatalf("prefix g went to %q, want a", h.m.focused)
	}
	h.press("ctrl+shift+g")
	if h.m.focused != "c" {
		t.Fatalf("ctrl+shift+g from a went to %q, want c", h.m.focused)
	}

	// Nothing waiting: nothing happens.
	h2 := start(t, testSettings(t), 120, 30, threeTabs)
	h2.srv.take()
	h2.press("ctrl+shift+g")
	if h2.m.focused != "a" {
		t.Fatalf("with nothing waiting it went to %q", h2.m.focused)
	}
	h2.srv.none(t, protocol.TypeShow)
	if k := h2.srv.take(); len(k) != 0 {
		t.Fatalf("with nothing waiting it sent %+v", k)
	}
}

func TestDoneOnAnotherTabShowsAToastForFourSeconds(t *testing.T) {
	h, now := toastHarness(t)
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	x, y, rows := toastRows(t, h)
	if len(rows) != 5 {
		t.Fatalf("toast rows %q", rows)
	}
	text := func(r string) string { return strings.TrimSpace(strings.Trim(r, "│")) }
	if got := text(rows[1]); got != "✓ 🦊 ring buffer" {
		t.Errorf("first row %q", got)
	}
	if got := text(rows[2]); got != "finished" {
		t.Errorf("second row %q", got)
	}
	if got := text(rows[3]); got != "ctrl+shift+g go there" {
		t.Errorf("third row %q", got)
	}
	ox, oy := h.m.tabOrigin()
	tabW, _ := h.m.tabArea()
	width := ansi.StringWidth(rows[0])
	if y != oy+1 || x+width != ox+tabW-1 {
		t.Errorf("toast at %d,%d, %d wide: want its top right one cell in from the tab area's (%d,%d)", x, y, width, ox+tabW, oy)
	}
	if width > 36 {
		t.Errorf("toast %d wide, more than 36", width)
	}
	th := theme.Default()
	buf := screenOfView(h)
	wantCell(t, buf, "the toast's border", x, y, th.Done, nil)
	sx, sy := at(t, h, "✓ 🦊")
	wantCell(t, buf, "the toast's symbol", sx, sy, th.Done, nil)
	kx, ky := at(t, h, "ctrl+shift+g go")
	wantCell(t, buf, "the toast's key", kx, ky, th.Accent, nil)

	// Keys still go to the tab.
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "d" {
		t.Fatalf("a key with a toast up went to %+v", k)
	}

	*now = now.Add(3900 * time.Millisecond)
	h.update(toastGoneMsg{})
	if !toastShows(h) {
		t.Fatal("the toast went before 4 s")
	}
	*now = now.Add(100 * time.Millisecond)
	h.update(toastGoneMsg{})
	if toastShows(h) {
		t.Fatalf("the toast is still there after 4 s:\n%s", h.plain())
	}
}

func TestToastSaysWhatHappened(t *testing.T) {
	h, _ := toastHarness(t)
	tabs := change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State, tab.NeedsYou = "needs_you", "which region?" })
	_, _, rows := toastRows(t, h)
	if !strings.Contains(rows[1], "● 🦊 ring buffer") || !strings.Contains(rows[2], "needs you") {
		t.Fatalf("needs you toast %q", rows)
	}
	change(h, tabs, "b", func(tab *protocol.TabInfo) { tab.Look = "check\nthe diff" })
	_, _, rows = toastRows(t, h)
	if !strings.Contains(rows[1], "✦ 🦊 ring buffer") || !strings.Contains(rows[2], "check the diff") {
		t.Fatalf("flagged toast %q", rows)
	}
	buf := screenOfView(h)
	x, y := at(t, h, "✦ 🦊")
	wantCell(t, buf, "the flagged symbol", x, y, theme.Default().Look, nil)
}

func TestGoToNeedsYouGoesToTheToastsTab(t *testing.T) {
	h, _ := toastHarness(t)
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	h.press("ctrl+shift+g")
	if h.m.focused != "b" {
		t.Fatalf("with a toast up ctrl+shift+g went to %q, want the toast's tab b", h.m.focused)
	}
	if toastShows(h) {
		t.Fatal("the toast stayed up after going there")
	}
	h.press("ctrl+shift+g")
	if h.m.focused != "c" {
		t.Fatalf("with the toast gone ctrl+shift+g went to %q, want c", h.m.focused)
	}
}

func TestNoToastForTheTabYoureOn(t *testing.T) {
	h, _ := toastHarness(t)
	h.press("ctrl+b", "2")
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	if toastShows(h) {
		t.Fatalf("a toast for the tab the window is on:\n%s", h.plain())
	}
	if h.m.toast != nil {
		t.Fatal("a toast was kept for the tab the window is on")
	}
}

func TestToastUsesTheUsersKey(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"go-to-needs-you": "ctrl+g"}
	h := start(t, s, 120, 30, waitTabs())
	h.m.now = func() time.Time { return claudeNow }
	h.press("ctrl+b", "4")
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	_, _, rows := toastRows(t, h)
	if !strings.Contains(rows[3], "ctrl+g go there") {
		t.Fatalf("toast %q", rows)
	}
}

// With the note up as well, the toast sits right under it.
func TestToastSitsUnderTheNote(t *testing.T) {
	h, _ := toastHarness(t)
	h.m.now = func() time.Time { return claudeNow }
	h.server(protocol.Message{Type: protocol.TypeNote, Tab: "d", Text: "Which region?"})
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	nx, ny, nrows := noteRows(t, h)
	x, y, trows := toastRows(t, h)
	if y != ny+len(nrows) {
		t.Fatalf("toast at row %d, note rows %d-%d", y, ny, ny+len(nrows)-1)
	}
	noteRight := nx + ansi.StringWidth(nrows[0][:strings.Index(nrows[0], "╮")])
	if right := x + ansi.StringWidth(trows[0]) - 1; right != noteRight {
		t.Fatalf("the toast's right edge is column %d, the note's %d", right, noteRight)
	}
	if !strings.Contains(h.plain(), "Which region?") {
		t.Fatal("the note was covered")
	}
}

// An info message from the server shows in the strip until the next key.
func TestInfoShowsInTheStrip(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.server(protocol.Message{Type: protocol.TypeInfo, Tab: "a", Text: "Ctrl+Z suspends with no shell to resume it - carried on"})
	lines := strings.Split(h.plain(), "\n")
	if !strings.Contains(lines[len(lines)-1], "carried on") {
		t.Fatalf("strip %q", lines[len(lines)-1])
	}
}

// The strip's waiting count says which key goes there.
func TestStripShowsTheGoToKeyWithTheCount(t *testing.T) {
	h, _ := toastHarness(t)
	lines := strings.Split(h.plain(), "\n")
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "● 2 waiting ^⇧g next") {
		t.Fatalf("strip %q", last)
	}
}

// A tab Claude flagged waits from when it was flagged, not from its turn.
func TestFlaggedTabWaitsFromTheFlag(t *testing.T) {
	tabs := waitTabs()
	tabs[2].LookAt = claudeNow.Add(-time.Minute).Unix() // flagged after a asked
	tabs[2].Since = claudeNow.Add(-time.Hour).Unix()    // in a turn that started long before
	h := start(t, testSettings(t), 120, 30, tabs)
	h.press("ctrl+b", "4")
	h.press("ctrl+shift+g")
	if h.m.focused != "a" {
		t.Fatalf("went to %q, want a, which asked before c was flagged", h.m.focused)
	}
}

// A toast with no room to show isn't gone to.
func TestGoToSkipsAToastThatDoesntShow(t *testing.T) {
	h, _ := toastHarness(t)
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	h.update(tea.WindowSizeMsg{Width: 120, Height: 6})
	if toastShows(h) {
		t.Fatal("the toast shows in a window too short for it")
	}
	h.press("ctrl+shift+g")
	if h.m.focused != "c" {
		t.Fatalf("went to %q, want c, waiting longest, not the hidden toast's tab", h.m.focused)
	}
}
