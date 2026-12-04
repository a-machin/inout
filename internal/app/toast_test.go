package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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

// toastShows reports whether a toast is drawn: its title is in the view,
// in the first rows of the tab area.
func toastShows(h *harness) bool {
	t := h.m.shownToast()
	if t == nil {
		return false
	}
	box, x, y := h.m.toastBox(t)
	if box == "" {
		return false
	}
	first := ansi.Strip(strings.Split(box, "\n")[0])
	row := strings.Split(h.plain(), "\n")[y]
	return strings.Contains(ansi.Cut(row, x, x+ansi.StringWidth(first)), strings.TrimSpace(first))
}

// cellAt is the text in column x of a plain row.
func cellAt(row string, x int) string { return ansi.Cut(row, x, x+1) }

// toastRows are the toast's rows as drawn, trailing space cut, and where its
// top left is.
func toastRows(t *testing.T, h *harness) (x, y int, rows []string) {
	t.Helper()
	if !toastShows(h) {
		t.Fatalf("no toast in\n%s", h.plain())
	}
	box, x, y := h.m.toastBox(h.m.shownToast())
	lines := strings.Split(h.plain(), "\n")
	for i := range strings.Split(box, "\n") {
		rows = append(rows, strings.TrimRight(ansi.Cut(lines[y+i], x, x+lipgloss.Width(box)), " "))
	}
	return x, y, rows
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
	if len(rows) != 2 {
		t.Fatalf("toast rows %q", rows)
	}
	if want := edgeGlyph + "🦊 ring buffer  done"; rows[0] != want {
		t.Errorf("first row %q, want %q", rows[0], want)
	}
	if want := edgeGlyph + "Claude has finished"; rows[1] != want {
		t.Errorf("second row %q, want %q", rows[1], want)
	}
	if strings.Contains(strings.Join(rows, ""), "go there") {
		t.Errorf("the toast still has a key hint: %q", rows)
	}
	ox, oy := h.m.tabOrigin()
	tabW, _ := h.m.tabArea()
	box, _, _ := h.m.toastBox(h.m.shownToast())
	width := lipgloss.Width(box)
	if y != oy || x != ox+(tabW-width)/2 {
		t.Errorf("toast at %d,%d, %d wide: want the top centre of the tab area (%d,%d wide %d)", x, y, width, ox, oy, tabW)
	}
	if width > toastWidth || width > tabW-toastMargin {
		t.Errorf("toast %d wide", width)
	}
	th := theme.Default()
	buf := screenOfView(h)
	wantCell(t, buf, "the toast's edge", x, y, th.Accent, th.Raised)
	wantCell(t, buf, "the toast's edge, second row", x, y+1, th.Accent, th.Raised)
	wantCell(t, buf, "the toast's title", x+1, y, th.Accent, th.Raised)
	wantCell(t, buf, "the toast's message", x+1, y+1, th.Text, th.Raised)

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
	if rows[0] != edgeGlyph+"🦊 ring buffer  needs you" || rows[1] != edgeGlyph+"which region?" {
		t.Fatalf("needs you toast %q", rows)
	}
	// A flagged tab's toast is titled with the tab's name, not "Claude found".
	change(h, tabs, "b", func(tab *protocol.TabInfo) { tab.Look = "check\nthe diff" })
	_, _, rows = toastRows(t, h)
	if rows[0] != edgeGlyph+"🦊 ring buffer  needs you" || rows[1] != edgeGlyph+"check the diff" {
		t.Fatalf("flagged toast %q", rows)
	}
	if strings.Contains(h.plain(), "Claude found") {
		t.Fatal("the old title is still there")
	}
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
	h.update(tea.WindowSizeMsg{Width: 120, Height: 2})
	if toastShows(h) {
		t.Fatal("the toast shows in a window too short for it")
	}
	h.press("ctrl+shift+g")
	if h.m.focused != "c" {
		t.Fatalf("went to %q, want c, waiting longest, not the hidden toast's tab", h.m.focused)
	}
}

// A built-in's toast about a tab comes with no name: its title is the tab's
// emoji and name, as InOut's own toasts about a tab are, and nothing else.
func TestBuiltinToastTitledLikeInOut(t *testing.T) {
	h, _ := toastHarness(t) // on tab d, 120×30
	toastWith(h, protocol.Message{Tab: "a", Text: "Added a line to the notes"})
	if _, _, rows := toastRows(t, h); rows[0] != edgeGlyph+"🐳 access logs PR" || rows[1] != edgeGlyph+"Added a line to the notes" {
		t.Fatalf("rows %q", rows)
	}
}
