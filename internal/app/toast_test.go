package app

import (
	"fmt"
	"image/color"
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

// toastAt is where the toast overlay is drawn now, empty when it isn't.
func toastAt(h *harness) Rect { return h.m.overlayRect(toastOverlay{}) }

// toastShows reports whether a toast is drawn: it has room and its glyph is
// in the view at the overlay's first row.
func toastShows(h *harness) bool {
	r := toastAt(h)
	if h.m.shownToast() == nil || r.W == 0 {
		return false
	}
	row := strings.Split(h.plain(), "\n")[r.Y]
	return strings.Contains(ansi.Cut(row, r.X, r.X+r.W), edgeGlyph)
}

// goneMsg is the timer of the toast showing now going off.
func goneMsg(h *harness) toastGoneMsg { return toastGoneMsg{seq: h.m.toastSeq} }

// cellAt is the text in column x of a plain row.
func cellAt(row string, x int) string { return ansi.Cut(row, x, x+1) }

// toastRows are the toast's two lines as drawn, with its bar, border and
// padding cut, and where its top left is.
func toastRows(t *testing.T, h *harness) (x, y int, rows []string) {
	t.Helper()
	if !toastShows(h) {
		t.Fatalf("no toast in\n%s", h.plain())
	}
	r := toastAt(h)
	lines := strings.Split(h.plain(), "\n")
	for i := 1; i <= 2; i++ {
		row := ansi.Cut(lines[r.Y+i], r.X, r.X+r.W)
		rows = append(rows, strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(row, edgeGlyph), "│")))
	}
	return r.X, r.Y, rows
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
	if want := "✓ ring buffer · finished"; rows[0] != want {
		t.Errorf("first row %q, want %q", rows[0], want)
	}
	if want := "Claude has finished"; !strings.HasPrefix(rows[1], want) || !strings.HasSuffix(rows[1], "^⇧g go") {
		t.Errorf("second row %q, want %q then %q", rows[1], want, "^⇧g go")
	}
	r := toastAt(h)
	ox, oy := h.m.tabOrigin()
	tabW, _ := h.m.tabArea()
	if y != oy || x+r.W != ox+tabW-1 || r.W != min(toastBoxWidth, tabW-4) || r.H != toastHeight {
		t.Errorf("toast at %d,%d, %dx%d: want the top right of the terminal (%d,%d wide %d)", x, y, r.W, r.H, ox, oy, tabW)
	}
	th := theme.Default()
	buf := screenOfView(h)
	wantCell(t, buf, "the toast's bar", x, y, th.Done, th.Raised)
	wantCell(t, buf, "the toast's bar, second row", x, y+1, th.Done, th.Raised)
	wantCell(t, buf, "the toast's glyph", x+2, y+1, th.Done, th.Raised)
	wantCell(t, buf, "the toast's title", x+4, y+1, th.Text, th.Raised)
	wantCell(t, buf, "the toast's message", x+2, y+2, th.Muted, th.Raised)

	// Keys still go to the tab.
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "d" {
		t.Fatalf("a key with a toast up went to %+v", k)
	}

	*now = now.Add(3900 * time.Millisecond)
	h.update(goneMsg(h))
	if !toastShows(h) {
		t.Fatal("the toast went before 4 s")
	}
	*now = now.Add(100 * time.Millisecond)
	h.update(goneMsg(h))
	if toastShows(h) {
		t.Fatalf("the toast is still there after 4 s:\n%s", h.plain())
	}
}

func TestToastSaysWhatHappened(t *testing.T) {
	h, _ := toastHarness(t)
	tabs := change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State, tab.NeedsYou = "needs_you", "which region?" })
	_, _, rows := toastRows(t, h)
	if rows[0] != "● ring buffer · needs you" || !strings.HasPrefix(rows[1], "which region?") {
		t.Fatalf("needs you toast %q", rows)
	}
	// A flagged tab's toast is titled with the tab's name, not "Claude found".
	change(h, tabs, "b", func(tab *protocol.TabInfo) { tab.Look = "check\nthe diff" })
	_, _, rows = toastRows(t, h)
	if rows[0] != "✦ ring buffer · flagged" || !strings.HasPrefix(rows[1], "check the diff") {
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
	h.server(protocol.Message{Type: protocol.TypeInfo, Tab: "a", Text: "Ctrl+Z can't pause this tab, so it was carried on"})
	lines := strings.Split(h.plain(), "\n")
	if !strings.Contains(lines[len(lines)-1], "carried on") {
		t.Fatalf("strip %q", lines[len(lines)-1])
	}
}

// The strip's waiting count says which key goes there.
func TestStripShowsTheGoToKeyWithTheCount(t *testing.T) {
	h, _ := toastHarness(t)
	lines := strings.Split(h.plain(), "\n")
	if last := lines[len(lines)-1]; !strings.Contains(last, "● 2 need you ^⇧g go to next") {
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
	if _, _, rows := toastRows(t, h); rows[0] != "· access logs PR" || !strings.HasPrefix(rows[1], "Added a line to the notes") {
		t.Fatalf("rows %q", rows)
	}
}

// motionToastHarness is toastHarness with motion on.
func motionToastHarness(t *testing.T) (*harness, *time.Time) {
	t.Helper()
	h, now := toastHarness(t)
	h.m.set.Motion = "on"
	return h, now
}

// s07Tabs is waitTabs with tab a a workstream session, as S07 shows one.
func s07Tabs() []protocol.TabInfo {
	tabs := waitTabs()
	// The server names a keyed session by its key and title.
	tabs[1].Key, tabs[1].Title, tabs[1].Name = "5J1", "Esc back to Claude", "5J1 Esc back to Claude"
	return tabs
}

func TestToastTopRightOfTerminal(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, waitTabs())
	h.press("ctrl+b", "4")
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	r := toastAt(h)
	ox, oy := h.m.tabOrigin()
	tabW, _ := h.m.tabArea()
	if r.W != toastBoxWidth || r.H != 4 || r.Y != oy || r.X+r.W != ox+tabW-1 {
		t.Fatalf("toast %+v, want 48x4 on the first row, one column in from the border at column %d", r, ox+tabW)
	}
	lines := strings.Split(h.plain(), "\n")
	if cellAt(lines[r.Y], ox+tabW) != "│" || !strings.Contains(lines[oy-1], "╮") {
		t.Fatalf("the terminal's border isn't where the toast sits against: %q / %q", lines[oy-1], lines[r.Y])
	}
	if cellAt(lines[r.Y], r.X+r.W) != " " {
		t.Fatal("the toast touches the border")
	}
}

func TestToastSaysWhatS07Says(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, s07Tabs())
	h.press("ctrl+b", "4")
	tabs := s07Tabs()
	tabs[1].NeedsYou = "Allow Bash(make test)?"
	tabs[1].State = "needs_you"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	_, _, rows := toastRows(t, h)
	if !strings.Contains(rows[0], "● 5J1 Esc back to Claude · needs you") {
		t.Errorf("line 1 %q", rows[0])
	}
	if !strings.Contains(rows[1], "Allow Bash(make test)?") || !strings.Contains(rows[1], "^⇧g go") {
		t.Errorf("line 2 %q", rows[1])
	}
	r := toastAt(h)
	buf := screenOfView(h)
	th := theme.Default()
	wantCell(t, buf, "the glyph", r.X+2, r.Y+1, th.Look, th.Raised)
	wantCell(t, buf, "the bar", r.X, r.Y+2, th.Look, th.Raised)
}

func TestToastFadesInThreeSteps(t *testing.T) {
	h, now := motionToastHarness(t)
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	*now = now.Add(toastFor)
	if cmd := h.update(goneMsg(h)); cmd == nil || h.m.toast == nil || h.m.toast.phase != 1 {
		t.Fatalf("after 4 s: %+v", h.m.toast)
	}
	th := theme.Default()
	r := toastAt(h)
	// Phase 1: the title goes muted, the bar keeps its colour.
	buf := screenOfView(h)
	wantCell(t, buf, "title at phase 1", r.X+4, r.Y+1, th.Muted, th.Raised)
	wantCell(t, buf, "bar at phase 1", r.X, r.Y+1, th.Done, th.Raised)
	*now = now.Add(toastFadeStep)
	if cmd := h.update(toastFadeMsg{seq: h.m.toastSeq}); cmd == nil || h.m.toast.phase != 2 {
		t.Fatalf("after 4.15 s: %+v", h.m.toast)
	}
	if !toastShows(h) {
		t.Fatal("the toast is gone at phase 2")
	}
	buf = screenOfView(h)
	wantCell(t, buf, "bar at phase 2", r.X, r.Y+1, th.Border, th.Raised)
	wantCell(t, buf, "message at phase 2", r.X+2, r.Y+2, th.Border, th.Raised)
	*now = now.Add(toastFadeStep)
	if cmd := h.update(toastFadeMsg{seq: h.m.toastSeq}); cmd != nil || h.m.toast != nil || toastShows(h) {
		t.Fatalf("after 4.3 s the toast is still there: %+v", h.m.toast)
	}
	if slices.ContainsFunc(h.m.shell.overlays, func(o Overlay) bool { return o.Name() == "toast" }) {
		t.Fatal("the overlay stayed up")
	}
}

func TestToastMotionOffGoesAtOnce(t *testing.T) {
	h, now := toastHarness(t)
	h.m.set.Motion = "off"
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	*now = now.Add(toastFor)
	h.update(goneMsg(h))
	if h.m.toast != nil || toastShows(h) {
		t.Fatal("with motion off the toast faded instead of going")
	}
}

// A toast that arrives while another fades starts at phase 0, and the
// older one's timers do nothing to it.
func TestNewerToastRestartsAndStaleTicksDoNothing(t *testing.T) {
	h, now := motionToastHarness(t)
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	old := goneMsg(h)
	*now = now.Add(toastFor)
	h.update(old)
	if h.m.toast.phase != 1 {
		t.Fatal("the first toast didn't start to fade")
	}
	oldFade := toastFadeMsg{seq: h.m.toastSeq}
	toastWith(h, protocol.Message{Name: "Tally", Text: "newer"})
	if h.m.toast.phase != 0 || h.m.toast.line != "newer" {
		t.Fatalf("the newer toast %+v", h.m.toast)
	}
	*now = now.Add(toastFor)
	h.update(old)
	h.update(oldFade)
	if h.m.toast == nil || h.m.toast.phase != 0 {
		t.Fatalf("a stale tick changed the newer toast: %+v", h.m.toast)
	}
	// Its own timer still works.
	h.update(goneMsg(h))
	if h.m.toast.phase != 1 {
		t.Fatal("the newer toast's own timer did nothing")
	}
}

func TestClickToastGoesThere(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, waitTabs())
	h.press("ctrl+b", "4")
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	h.m.Focus(BlockList)
	if h.m.FocusedBlock() != BlockList {
		t.Fatal("the list can't take focus here")
	}
	r := toastAt(h)
	h.clicked(r.X+3, r.Y+1)
	if got := h.m.Selection().Tab; got != "b" {
		t.Fatalf("the click went to %q, want b", got)
	}
	if h.m.FocusedBlock() != BlockTerminal {
		t.Fatalf("focus is on %v, want the terminal", h.m.FocusedBlock())
	}
	if h.m.toast != nil || toastShows(h) {
		t.Fatal("the toast stayed after going there")
	}
}

func TestToastNeverMovesFocus(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, waitTabs())
	h.press("ctrl+b", "4")
	h.m.Focus(BlockList)
	if h.m.FocusedBlock() != BlockList {
		t.Fatal("the list can't take focus here")
	}
	was := h.m.Selection()
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	if h.m.FocusedBlock() != BlockList || h.m.Selection() != was {
		t.Fatalf("the toast moved focus to %v or the selection to %+v", h.m.FocusedBlock(), h.m.Selection())
	}
	h.m.Focus(BlockTerminal)
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "d" || k.Key == nil || k.Key.Code != 'x' {
		t.Fatalf("x with a toast up sent %+v", k)
	}
}

func TestToastOverAFloatLeavesItOpen(t *testing.T) {
	h, _ := toastHarness(t)
	f := &testFloat{name: "f", at: func(window, term Rect) Rect { return inset(term) }}
	h.m.OpenFloat(f)
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	if h.m.OpenFloatNow() != f || h.m.FocusedBlock() != h.m.shell.focus {
		t.Fatal("the toast closed the float")
	}
	if !toastShows(h) {
		t.Fatalf("the toast isn't drawn over the float:\n%s", h.plain())
	}
	h.press("x")
	if len(f.keys) != 1 || f.keys[0] != "x" {
		t.Fatalf("the float got %q, want the key", f.keys)
	}
}

func TestForumAndStartedDontToast(t *testing.T) {
	h, _ := toastHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: claudeNow.UnixMilli(), Kind: protocol.NotifyForum, Tab: "b", Text: "a post"},
		{At: claudeNow.UnixMilli(), Kind: protocol.NotifyStarted, Tab: "b"},
	}})
	if h.m.toast != nil || toastShows(h) {
		t.Fatal("a forum post or a started session toasted")
	}
}

func TestToastHiddenWhileTheListShows(t *testing.T) {
	h, _ := toastHarness(t)
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	h.press("ctrl+b", "N")
	if toastAt(h).W != 0 || toastShows(h) {
		t.Fatal("the toast is drawn while the list shows")
	}
	h.press("ctrl+b", "N")
	if !toastShows(h) {
		t.Fatal("the toast didn't come back")
	}
}

func TestToastTakesNoWheel(t *testing.T) {
	h, _ := toastHarness(t)
	scr := screenOf("d", testTabH, map[int]string{0: "zsh"})
	scr.History = 50
	h.server(scr)
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	r := toastAt(h)
	h.srv.take()
	h.update(tea.MouseWheelMsg{X: r.X + 3, Y: r.Y + 1, Button: tea.MouseWheelUp})
	if h.m.scroll.on {
		t.Fatal("a wheel over the toast scrolled the terminal")
	}
	// Away from it the same wheel scrolls.
	h.update(tea.MouseWheelMsg{X: r.X - 10, Y: r.Y + 1, Button: tea.MouseWheelUp})
	if !h.m.scroll.on {
		t.Fatal("the wheel didn't scroll the terminal beside the toast")
	}
}

// A plugin's toast has the list's glyph: a purple ◆ for the decisions
// plugin, a neutral · with the accent bar for the rest.
func TestPluginToastGlyphMatchesTheList(t *testing.T) {
	th := theme.Default()
	for _, c := range []struct {
		name, glyph  string
		bar, glyphFg color.Color
	}{
		{"Decisions", "◆", th.Look, th.Look},
		{"Tally", "·", th.Accent, th.Muted},
	} {
		h, _ := toastHarness(t)
		toastWith(h, protocol.Message{Tab: "a", Name: c.name, Text: "hi"})
		x, y, rows := toastRows(t, h)
		if !strings.HasPrefix(rows[0], c.glyph+" ") {
			t.Errorf("%s: first row %q, want it to start with %q", c.name, rows[0], c.glyph)
		}
		buf := screenOfView(h)
		wantCell(t, buf, c.name+" bar", x, y+1, c.bar, th.Raised)
		wantCell(t, buf, c.name+" glyph", x+2, y+1, c.glyphFg, th.Raised)
	}
}

func TestClickToastWithAFloatOpenGoesAndClosesTheFloat(t *testing.T) {
	h, _ := toastHarness(t)
	f := &testFloat{name: "f", at: func(window, term Rect) Rect { return inset(term) }}
	h.m.OpenFloat(f)
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	r := toastAt(h)
	if r.W == 0 {
		t.Fatal("no toast over the float")
	}
	h.clicked(r.X+3, r.Y+1)
	if got := h.m.Selection().Tab; got != "b" {
		t.Fatalf("the click went to %q, want b", got)
	}
	if h.m.OpenFloatNow() != nil || f.closed != 1 {
		t.Fatalf("the float is still open (closed %d times)", f.closed)
	}
	if h.m.FocusedBlock() != BlockTerminal || h.m.toast != nil {
		t.Fatalf("focus %v, toast %v", h.m.FocusedBlock(), h.m.toast)
	}
}

func TestATerminalTooNarrowForTheToastDrawsNone(t *testing.T) {
	h := start(t, testSettings(t), 17, 20, waitTabs())
	h.m.now = func() time.Time { return claudeNow }
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	if h.m.toast == nil {
		t.Fatal("the toast was never started")
	}
	if h.m.shownToast() != nil || toastAt(h).W != 0 {
		t.Fatalf("a toast is drawn in a terminal %d wide", h.m.shellLayout().Term.W)
	}
	if strings.Contains(h.plain(), edgeGlyph) {
		t.Fatalf("the toast's bar is in\n%s", h.plain())
	}
}

func TestToastWhoseSessionClosesMidFadeIsNotDrawnAndIsClearedAtTheEnd(t *testing.T) {
	h, now := motionToastHarness(t)
	change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	*now = now.Add(toastFor)
	h.update(goneMsg(h))
	if h.m.toast == nil || h.m.toast.phase != 1 || !toastShows(h) {
		t.Fatalf("the toast isn't fading: %+v", h.m.toast)
	}
	// b closes while it fades.
	var rest []protocol.TabInfo
	for _, tab := range waitTabs() {
		if tab.ID != "b" {
			rest = append(rest, tab)
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: rest})
	if h.m.shownToast() != nil || toastAt(h).W != 0 || toastShows(h) {
		t.Fatal("a toast about a closed session is still drawn")
	}
	seq := h.m.toastSeq
	h.update(toastFadeMsg{seq: seq})
	h.update(toastFadeMsg{seq: seq})
	if h.m.toast != nil {
		t.Fatalf("the toast is still held at the end of the fade: %+v", h.m.toast)
	}
	for _, o := range h.m.shell.overlays {
		if o.Name() == "toast" {
			t.Fatal("the toast's overlay is still up")
		}
	}
}

// emptyProjectWindow is a window with Gamma, which has no sessions, picked:
// the terminal has nothing open, and the server left focus on b1.
func emptyProjectWindow(t *testing.T) *harness {
	t.Helper()
	h := listWindow(t, "b1")
	h.m.SelectProject("pc")
	h.follow(listTabs)
	if h.m.focused != "b1" || h.m.Selection().Tab != "" {
		t.Fatalf("focused %q, open %q: want b1 left under nothing open", h.m.focused, h.m.Selection().Tab)
	}
	return h
}

// asking is listTabs with b1 asking for permission, and nothing else
// waiting.
func asking() []protocol.TabInfo {
	tabs := slices.Clone(listTabs)
	for i := range tabs {
		switch tabs[i].ID {
		case "b1":
			tabs[i].State, tabs[i].NeedsYou, tabs[i].Since = "needs_you", "Allow Bash(make test)?", claudeNow.Unix()
		case "b3":
			tabs[i].State = "working"
		}
	}
	return tabs
}

// wantWentToB1 checks that the last press went to b1: the server is told,
// and once it answers b1 is what the terminal shows, with focus.
func wantWentToB1(t *testing.T, h *harness, tabs []protocol.TabInfo) {
	t.Helper()
	if got := shown(h.follow(tabs)); got != "b1" {
		t.Fatalf("the window asked for %q, want b1", got)
	}
	wantOn(t, h, "pb", "b1", "ctrl+shift+g")
	wantFocus(t, h, BlockTerminal, "ctrl+shift+g")
	if p := h.plain(); strings.Contains(p, "Nothing open") || !strings.Contains(p, "╭ Beta › beta one") {
		t.Fatalf("the terminal doesn't show b1:\n%s", p)
	}
}

// With an empty project picked the session the window was on isn't on
// screen, so A is told about it like any other.
func TestNothingOpenStillToastsTheSessionLeft(t *testing.T) {
	h := emptyProjectWindow(t)
	tabs := asking()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pc"})
	if _, _, rows := toastRows(t, h); !strings.Contains(rows[0], "beta one · needs you") {
		t.Fatalf("toast %q", rows)
	}
	h.srv.take()
	h.press("ctrl+shift+g")
	wantWentToB1(t, h, tabs)
	if toastShows(h) {
		t.Fatal("the toast is still up")
	}
}

func TestNothingOpenGoesToTheSessionLeft(t *testing.T) {
	for _, list := range []bool{false, true} {
		t.Run(fmt.Sprintf("list showing %v", list), func(t *testing.T) {
			h := emptyProjectWindow(t)
			tabs := asking()
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pc"})
			h.m.clearToast() // its time is up
			if list {
				h.press("ctrl+b", "N")
			}
			h.srv.take()
			h.press("ctrl+shift+g")
			wantWentToB1(t, h, tabs)
			if h.m.notesShowing() {
				t.Fatal("the list is still up")
			}
		})
	}
}

// The server still counts the window as on b1, so it sends b1's line as a
// note rather than leaving the tab flagged: A has to be told here.
func TestNothingOpenShowsTheSessionLeftsNote(t *testing.T) {
	h := emptyProjectWindow(t)
	h.server(protocol.Message{Type: protocol.TypeNote, Tab: "b1", Text: "Which region?"})
	_, _, rows := toastRows(t, h)
	if !strings.Contains(rows[0], "beta one · flagged") || !strings.Contains(rows[1], "Which region?") || !strings.HasSuffix(rows[1], "^⇧g go") {
		t.Fatalf("toast %q", rows)
	}
	h.srv.take()
	h.press("ctrl+shift+g")
	wantWentToB1(t, h, listTabs)
}

// A toast is cleared when its session comes on screen, not when the window
// only focuses it under nothing open.
func TestToastClearsWhenItsSessionIsOnScreen(t *testing.T) {
	h := emptyProjectWindow(t)
	tabs := asking()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pc"})
	if h.m.toast == nil {
		t.Fatal("no toast for b1")
	}
	h.m.SelectTab("b1") // as a click in column 2 does
	h.follow(tabs)
	if h.m.toast != nil {
		t.Fatalf("on b1 its toast is still held: %+v", h.m.toast)
	}

	// b1 closes while nothing is open: nothing opens in its place, so the
	// toast for h stays.
	h = emptyProjectWindow(t)
	tabs = slices.Clone(listTabs)
	tabs[0].State, tabs[0].NeedsYou = "needs_you", "Allow?"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pc"})
	tabs = slices.DeleteFunc(slices.Clone(tabs), func(x protocol.TabInfo) bool { return x.ID == "b1" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pc"})
	if h.m.Selection().Tab != "" {
		t.Fatalf("focused %q, open %q", h.m.focused, h.m.Selection().Tab)
	}
	if !toastShows(h) {
		t.Fatal("h's toast went though h isn't on screen")
	}
}

// A toast's hint is the key that goes to it as it's bound: the one after the
// prefix when it has no direct key. With no key at all there's no hint.
func TestToastHintFollowsTheKey(t *testing.T) {
	for _, c := range []struct {
		keys map[string]string
		want string
	}{
		{nil, "^⇧g go"},
		{map[string]string{"go-to-needs-you": "ctrl+y"}, "^y go"},
		{map[string]string{"go-to-needs-you": ""}, "^b g go"},
	} {
		s := testSettings(t)
		s.Keys = c.keys
		h := start(t, s, 120, 30, waitTabs())
		change(h, waitTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
		if _, _, rows := toastRows(t, h); !strings.HasSuffix(rows[1], " "+c.want) {
			t.Errorf("with %v the second row is %q, want it to end %q", c.keys, rows[1], c.want)
		}
	}
	if got := toastHint(""); got != "" {
		t.Errorf("with no key the hint is %q", got)
	}
}

// A permission prompt that comes and goes over a question asked in chat doesn't
// make the question new.
func TestAQuestionInChatIsToastedOnce(t *testing.T) {
	h, _ := toastHarness(t)
	asks := func(line string, inChat bool, at int64) func(*protocol.TabInfo) {
		return func(tab *protocol.TabInfo) {
			tab.State, tab.NeedsYou, tab.InChat, tab.AskedAt = "needs_you", line, inChat, at
		}
	}
	tabs := change(h, waitTabs(), "b", asks("Which port?", true, 1))
	tabs = change(h, tabs, "b", asks("Allow it?", false, 1))
	if _, _, rows := toastRows(t, h); !strings.HasPrefix(rows[1], "Allow it?") {
		t.Fatalf("the dialog's toast says %q", rows)
	}
	tabs = change(h, tabs, "b", asks("Which port?", true, 1))
	if _, _, rows := toastRows(t, h); !strings.HasPrefix(rows[1], "Allow it?") {
		t.Fatalf("the question is told again: %q", rows)
	}
	change(h, tabs, "b", asks("Which port?", true, 2))
	if _, _, rows := toastRows(t, h); !strings.HasPrefix(rows[1], "Which port?") {
		t.Fatalf("asked again it isn't told: %q", rows)
	}
}

// A toast keeps off the top of a page, where its search box and first rows
// are, and is clicked where it's drawn.
func TestToastKeepsOffTheTopOfAPage(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {200, 50}} {
		h, _ := settingsPageHarness(t, `{}`)
		h.update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		h.m.startToast(&toast{tab: threeTabs[1].ID, kind: toastDone, until: h.m.now().Add(time.Hour)})
		r, page := toastAt(h), h.m.slotRect(h.m.shell.float)
		if !toastShows(h) || r.Y+r.H > h.m.shellLayout().Bar.Y {
			t.Fatalf("%v: the toast is at %+v:\n%s", size, r, h.plain())
		}
		if over := clip(r, Rect{X: page.X, Y: page.Y, W: page.W, H: 6}); over.W > 0 && over.H > 0 {
			t.Errorf("%v: it's over the top of the page: %+v and %+v", size, r, page)
		}
		h.press("esc", "esc")
		if h.m.shell.float != nil {
			t.Fatalf("%v: Settings is still up", size)
		}
		if _, y := h.m.tabOrigin(); toastAt(h).Y != y {
			t.Errorf("%v: with Settings closed it's at %+v", size, toastAt(h))
		}
	}
}
