package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// at is a time on the harness's day (3 December 2026), as a history entry's At.
func noteAt(day, hour, min int) int64 {
	return time.Date(2026, 12, day, hour, min, 0, 0, time.UTC).UnixMilli()
}

// noteList is the mock-up's history, newest first. Tab a, c and d are in the
// window; "gone" isn't.
func noteList() []protocol.Notification {
	return []protocol.Notification{
		{At: noteAt(3, 10, 4), Tab: "a", Name: "Setup, updates", Emoji: "🔧", Kind: protocol.NotifyNeedsYou, Text: "which distro is home?"},
		{At: noteAt(3, 9, 58), Tab: "d", Name: "plugins build", Emoji: "🐙", Kind: protocol.NotifyPlugin, Plugin: "Tally", Text: "Test notification from the plugin host with a long line"},
		{At: noteAt(3, 9, 41), Tab: "c", Name: "cyberpunk game", Emoji: "🧪", Kind: protocol.NotifyDone, Text: "sell screen and playtest fixes"},
		{At: noteAt(2, 17, 0), Tab: "d", Name: "plugins build", Emoji: "🐙", Kind: protocol.NotifyLook, Text: "Stage 2 merged locally"},
		{At: noteAt(2, 11, 0), Tab: "gone", Name: "zsh ~/inout", Kind: protocol.NotifyOffer, Text: "docs/roadmap.md"},
		{At: noteAt(1, 8, 30), Name: "Tally", Kind: protocol.NotifyPlugin, Plugin: "Tally", Text: "no tab at all"},
	}
}

// notesHarness is the toast harness with the history delivered and A's last
// look at the list before the three newest entries.
func notesHarness(t *testing.T) *harness {
	t.Helper()
	h, _ := toastHarness(t)
	h.m.reads.Seen = noteAt(2, 20, 0)
	h.press("ctrl+b", "N")
	if h.m.mode != modeNotifications {
		t.Fatalf("prefix N left the window in mode %v", h.m.mode)
	}
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: noteList()})
	return h
}

// noteBox is the list's rows as drawn, trailing space cut, with the list's top left.
func noteBox(t *testing.T, h *harness) (x, y int, rows []string) {
	t.Helper()
	box, x, y := h.m.notesBox()
	if box == "" {
		t.Fatalf("no list in\n%s", h.plain())
	}
	lines := strings.Split(h.plain(), "\n")
	for i := range strings.Split(box, "\n") {
		rows = append(rows, strings.TrimRight(ansi.Cut(lines[y+i], x, x+ansi.StringWidth(strings.Split(ansi.Strip(box), "\n")[0])), " "))
	}
	return x, y, rows
}

func TestNotificationsOpenWithPrefixNAskTheServerAndCountNewOnes(t *testing.T) {
	h, _ := toastHarness(t)
	h.srv.take()
	h.m.reads.Seen = noteAt(2, 20, 0)
	h.press("ctrl+b", "N")
	ask := h.srv.last(t, protocol.TypeNotifications)
	if ask.ID == "" {
		t.Fatalf("the request has no id: %+v", ask)
	}
	h.server(protocol.Message{Type: protocol.TypeNotifications, ID: ask.ID, Notifications: noteList()})
	_, _, rows := noteBox(t, h)
	if !strings.Contains(rows[0], "Notifications · 3 new") {
		t.Fatalf("header %q", rows[0])
	}
	if h.m.focused != "d" {
		t.Fatalf("opening the list moved the window to %q", h.m.focused)
	}
}

func TestNotificationRowsAreFormatted(t *testing.T) {
	h := notesHarness(t)
	_, _, rows := noteBox(t, h)
	want := []string{
		"10:04      🔧 Setup, updates  needs you: which distro i…",
		"09:58      🐙 plugins build   Test notification from th…",
		"09:41      🧪 cyberpunk game  done: sell screen and pla…",
		"yesterday  🐙 plugins build   Stage 2 merged locally",
		"yesterday  zsh ~/inout        offered: docs/roadmap.md",
		"01 Dec     Tally              no tab at all",
	}
	for i, w := range want {
		got := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(rows[1+i], "│"), "│"))
		if got != w {
			t.Errorf("row %d is %q, want %q", i, got, w)
		}
	}
	if !strings.Contains(rows[len(rows)-1], "enter go to tab   j/k move   esc close") {
		t.Errorf("footer %q", rows[len(rows)-1])
	}
}

func TestNotificationsMoveAndEnterGoesToTheTab(t *testing.T) {
	h := notesHarness(t)
	h.srv.take()
	h.press("j", "j") // the plugin row, then the done row on c
	if h.m.notes.sel != 2 {
		t.Fatalf("selected %d", h.m.notes.sel)
	}
	h.press("k")
	h.press("enter")
	if h.m.mode != modeTab || h.m.notes != nil {
		t.Fatalf("the list is still open: mode %v", h.m.mode)
	}
	wantFocusShow(t, h, "d") // row 1 is on tab d
	// Back to the list, down to the done row, Enter goes to c.
	h.press("ctrl+b", "N")
	h.press("down", "down", "enter")
	wantFocusShow(t, h, "c")
}

func TestNotificationsEnterOnAClosedTabSaysSoAndStays(t *testing.T) {
	h := notesHarness(t)
	h.press("j", "j", "j", "j") // the offer on a tab that has gone
	h.press("enter")
	if h.m.mode != modeNotifications {
		t.Fatalf("the list closed (mode %v)", h.m.mode)
	}
	if !strings.Contains(h.m.notice, "closed") {
		t.Fatalf("notice %q", h.m.notice)
	}
	if h.m.focused != "d" {
		t.Fatalf("went to %q", h.m.focused)
	}
	// A row with no tab at all says there is nowhere to go.
	h.press("j", "enter")
	if h.m.mode != modeNotifications || h.m.notice == "" {
		t.Fatalf("mode %v notice %q", h.m.mode, h.m.notice)
	}
}

func TestNotificationsCloseWithEscAndPrefixNAndSeenOnesMute(t *testing.T) {
	h := notesHarness(t)
	h.press("esc")
	if h.m.mode != modeTab || h.m.notes != nil {
		t.Fatalf("esc left mode %v", h.m.mode)
	}
	// Closing no longer marks entries seen (visiting their session will),
	// so move the floor by hand.
	h.m.reads.Seen = h.m.now().UnixMilli()
	h.press("ctrl+b", "N")
	_, _, rows := noteBox(t, h)
	if strings.Contains(rows[0], "new") {
		t.Fatalf("everything was seen, but the header says %q", rows[0])
	}
	h.press("ctrl+b", "N")
	if h.m.mode != modeTab {
		t.Fatalf("prefix N again left mode %v", h.m.mode)
	}
	// The prefix then another key does what it does, and the list stays.
	h.press("ctrl+b", "N")
	h.press("ctrl+b", "x")
	if h.m.mode != modeNotifications {
		t.Fatalf("prefix x left mode %v", h.m.mode)
	}
}

func TestNotificationsUnseenAreNormalAndSeenAreMuted(t *testing.T) {
	h := notesHarness(t)
	x, y, _ := noteBox(t, h)
	buf := screenOfView(h)
	th := h.m.theme
	// The unseen first row's time is in the text colour, a seen row's muted.
	wantCell(t, buf, "unseen time", x+2, y+2, th.Text, nil)
	wantCell(t, buf, "seen time", x+2, y+5, th.Muted, nil)
}

func TestNotificationArrivingWhileOpenIsAtTheTop(t *testing.T) {
	h := notesHarness(t)
	h.press("j")
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: noteAt(3, 10, 30), Tab: "c", Name: "cyberpunk game", Emoji: "🧪", Kind: protocol.NotifyLook, Text: "just now"}}})
	_, _, rows := noteBox(t, h)
	if !strings.Contains(rows[0], "4 new") || !strings.Contains(rows[1], "just now") {
		t.Fatalf("rows %q", rows[:2])
	}
	if h.m.notes.sel != 2 {
		t.Fatalf("the selection is %d: it should stay on the same entry", h.m.notes.sel)
	}
	// The same entry coming again (reply and push crossing) isn't doubled.
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{h.m.notesAll[0]}})
	if len(h.m.notesAll) != len(noteList())+1 {
		t.Fatalf("%d entries", len(h.m.notesAll))
	}
}

func TestNotificationsHeardWhileClosedCountAsNew(t *testing.T) {
	h, _ := toastHarness(t)
	h.m.reads.Seen = noteAt(3, 9, 0)
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: noteList()[2:3]})
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: noteList()[1:2]})
	h.press("ctrl+b", "N")
	_, _, rows := noteBox(t, h)
	if !strings.Contains(rows[0], "2 new") || !strings.Contains(rows[1], "plugins build") {
		t.Fatalf("rows %q", rows[:2])
	}
}

func TestOpeningNotificationsLeavesTheToastShowing(t *testing.T) {
	h, _ := toastHarness(t)
	h.server(protocol.Message{Type: protocol.TypeToast, Name: "Tally", Text: "built"})
	if !toastShows(h) {
		t.Fatal("no toast")
	}
	before := h.m.toast
	h.press("ctrl+b", "N")
	if h.m.toast != before || h.m.shownToast() == nil {
		t.Fatal("opening the list changed the toast")
	}
}

func TestNotificationsClicks(t *testing.T) {
	h := notesHarness(t)
	h.srv.take()
	x, y, _ := noteBox(t, h)
	h.clicked(x+5, y+3) // the done row on c
	wantFocusShow(t, h, "c")
	if h.m.mode != modeTab {
		t.Fatalf("mode %v", h.m.mode)
	}
	h = notesHarness(t)
	h.clicked(2, 28) // outside the list
	if h.m.mode != modeTab || h.m.notes != nil {
		t.Fatalf("a click outside left mode %v", h.m.mode)
	}
	if h.m.focused != "d" {
		t.Fatalf("went to %q", h.m.focused)
	}
	// A click on a closed tab's row says so and keeps the list.
	h = notesHarness(t)
	x, y, _ = noteBox(t, h)
	h.clicked(x+5, y+5)
	if h.m.mode != modeNotifications || !strings.Contains(h.m.notice, "closed") {
		t.Fatalf("mode %v notice %q", h.m.mode, h.m.notice)
	}
}

func TestNotificationsScrollWhenThereAreMoreRowsThanFit(t *testing.T) {
	h, _ := toastHarness(t)
	h.m.reads.Seen = 0
	var many []protocol.Notification
	for i := range 40 {
		many = append(many, protocol.Notification{At: noteAt(3, 9, 0) - int64(i)*60000, Tab: "a", Name: "n", Kind: protocol.NotifyLook,
			Text: fmt.Sprintf("line %02d", i)})
	}
	h.press("ctrl+b", "N")
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: many})
	box, _, _ := h.m.notesBox()
	if got := len(strings.Split(box, "\n")); got > h.m.h/2 {
		t.Fatalf("the list is %d rows tall in a %d row window", got, h.m.h)
	}
	if strings.Contains(h.plain(), "line 39") {
		t.Fatal("the last row shows before scrolling")
	}
	h.press("G")
	if !strings.Contains(h.plain(), "line 39") || strings.Contains(h.plain(), "line 00") {
		t.Fatalf("after G:\n%s", h.plain())
	}
	h.press("g", "g")
	if !strings.Contains(h.plain(), "line 00") || h.m.notes.sel != 0 {
		t.Fatalf("after gg sel %d", h.m.notes.sel)
	}
	h.press("ctrl+d")
	if h.m.notes.sel == 0 {
		t.Fatal("ctrl+d didn't move")
	}
	for range 25 {
		h.press("down")
	}
	if !strings.Contains(h.plain(), fmt.Sprintf("line %02d", h.m.notes.sel)) {
		t.Fatalf("the selected row %d isn't on screen:\n%s", h.m.notes.sel, h.plain())
	}
}

func TestNotificationsFitAnyScreen(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {24, 10}, {16, 8}} {
		h := start(t, testSettings(t), size[0], size[1], waitTabs())
		h.m.reads.Seen = 0
		h.press("ctrl+b", "N")
		h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: noteList()})
		for i, l := range strings.Split(h.plain(), "\n") {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%dx%d: row %d is %d wide", size[0], size[1], i, w)
			}
		}
		h.press("down", "enter", "esc") // never panics
	}
}

func TestNotificationsHaveAKeyAndAPaletteEntry(t *testing.T) {
	if !slices.Contains(keys.All(), keys.Notifications) {
		t.Fatal("the action isn't in the list")
	}
	km := keys.Resolve(testSettings(t))
	if a, ok := km.AfterPrefix("N"); !ok || a != keys.Notifications {
		t.Fatalf("prefix N is %q", a)
	}
	h, _ := toastHarness(t)
	h.press("ctrl+alt+p")
	h.m.palette.input.Insert("notif")
	found := false
	for _, it := range h.m.paletteResults() {
		found = found || it.action == keys.Notifications && it.label == "Notifications"
	}
	if !found {
		t.Fatal("the palette has no Notifications")
	}
	h.press("enter")
	if h.m.mode != modeNotifications {
		t.Fatalf("mode %v", h.m.mode)
	}
}

func TestNotificationsGolden(t *testing.T) {
	h := notesHarness(t)
	h.press("j")
	golden(t, h, "notifications-120x30")
}

func TestNotificationsIgnoreIconsWhenOff(t *testing.T) {
	s := testSettings(t)
	s.TabIcons = "off"
	h := start(t, s, 120, 30, waitTabs())
	h.m.reads.Seen = 0
	h.press("ctrl+b", "N")
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: noteList()})
	if strings.Contains(h.plain(), "🔧") {
		t.Fatal("an emoji shows with tab icons off")
	}
}

func TestNotificationsFooterShowsTheKeysThatWork(t *testing.T) {
	for vim, want := range map[bool]string{true: "j/k move", false: "↑/↓ move"} {
		s := testSettings(t)
		s.Vim = vim
		h := start(t, s, 120, 30, waitTabs())
		h.press("ctrl+b", "N")
		h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: noteList()})
		_, _, rows := noteBox(t, h)
		if !strings.Contains(rows[len(rows)-1], want) {
			t.Errorf("vim %v: footer %q, want %q", vim, rows[len(rows)-1], want)
		}
	}
}

func TestNotificationsFloorIsSharedBetweenWindows(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{Settings: testSettings(t), AppState: paths.AppState()}
	h := startWith(t, o, 120, 30, waitTabs())
	now := time.Now().Add(time.Hour).UnixMilli() // the floor only moves forward
	h.m.reads.Seen = now
	h.m.rememberDock()
	// A second window starting later counts from that floor.
	h2 := startWith(t, o, 120, 30, waitTabs())
	if h2.m.reads.Seen != now {
		t.Fatalf("a new window counts from %d, want %d", h2.m.reads.Seen, now)
	}
	// Closing the list doesn't lose the dock.
	if st := loadAppState(paths.AppState()); st.NotesSeen != now {
		t.Fatalf("saved %+v", st)
	}
}
