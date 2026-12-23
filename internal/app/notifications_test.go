package app

import (
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// at is a time on the harness's day (3 December 2026), as a history entry's At.
func noteAt(day, hour, min int) int64 {
	return time.Date(2026, 12, day, hour, min, 0, 0, time.UTC).UnixMilli()
}

// noteTabs are waitTabs with ring buffer's key set, so the list has a key to say.
func noteTabs() []protocol.TabInfo {
	tabs := waitTabs()
	tabs[1].Key = "5J1"
	return tabs
}

// noteListHistory is today's history on the harness's clock (14:00): a
// asked and c was flagged (both waiting, so pinned), b finished and a plugin
// said something with no session (both unread), and the open tab d started
// this morning (read, as the open session counts as visited).
func noteListHistory() []protocol.Notification {
	return []protocol.Notification{
		{At: noteAt(3, 13, 58), Tab: "a", Name: "access logs PR", Kind: protocol.NotifyNeedsYou, Text: "push the fix?"},
		{At: noteAt(3, 13, 55), Tab: "c", Name: "README", Kind: protocol.NotifyLook, Text: "read the install steps"},
		{At: noteAt(3, 13, 50), Tab: "b", Name: "ring buffer", Kind: protocol.NotifyDone, Text: "Claude has finished"},
		{At: noteAt(3, 13, 30), Kind: protocol.NotifyPlugin, Plugin: "Tally", Text: "build passed"},
		{At: noteAt(3, 9, 0), Tab: "d", Name: "zsh", Kind: protocol.NotifyStarted, Text: "zsh"},
	}
}

// noteStart is a w×h window on tab d (the fourth, when there is one), with
// the tabs arriving at 08:00 so the visits they record come before the
// history, then its clock at claudeNow.
func noteStart(t *testing.T, o Options, w, h int, tabs []protocol.TabInfo) *harness {
	t.Helper()
	h0 := startWith(t, o, w, h, nil)
	h0.m.now = func() time.Time { return time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC) }
	h0.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	h0.press("ctrl+b", "4")
	h0.m.now = func() time.Time { return claudeNow }
	return h0
}

// noteListHarness is the toast harness with today's history delivered, the
// list not yet showing, and the floor at 10:00 (the open tab's entry is read).
func noteListHarness(t *testing.T) *harness {
	t.Helper()
	h := noteStart(t, Options{Settings: testSettings(t)}, 120, 30, noteTabs())
	h.m.reads.Seen = noteAt(3, 10, 0)
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: noteListHistory()})
	return h
}

// noteListAt is where the list is drawn, empty when it isn't.
func noteListAt(h *harness) Rect {
	if !h.m.notesShowing() {
		return Rect{}
	}
	return h.m.openScope().Inner(h.m)
}

// noteListLines are the list's lines as drawn, down to the last with anything.
func noteListLines(t *testing.T, h *harness) []string {
	t.Helper()
	r := noteListAt(h)
	if r.W == 0 {
		t.Fatalf("no list in\n%s", h.plain())
	}
	var out []string
	for _, l := range strings.Split(h.plain(), "\n")[r.Y : r.Y+r.H] {
		out = append(out, strings.TrimSpace(ansi.Cut(l, r.X, r.X+r.W)))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// noteListRowAt is the window's y of the row of the list that says text.
func noteListRowAt(t *testing.T, h *harness, text string) int {
	t.Helper()
	r := noteListAt(h)
	for i, l := range noteListLines(t, h) {
		if strings.Contains(l, text) {
			return r.Y + i
		}
	}
	t.Fatalf("no row says %q in\n%s", text, strings.Join(noteListLines(t, h), "\n"))
	return 0
}

func TestPrefixNTogglesTheList(t *testing.T) {
	h := noteListHarness(t)
	h.srv.take()
	h.press("ctrl+b", "N")
	if !h.m.notesShowing() || noteListAt(h).W == 0 {
		t.Fatalf("prefix N didn't show the list:\n%s", h.plain())
	}
	if ask := h.srv.last(t, protocol.TypeNotifications); ask.ID != notesAsk {
		t.Fatalf("asked for the history with %+v", ask)
	}
	if h.m.mode != modeTab {
		t.Fatalf("the list is a mode: %v", h.m.mode)
	}
	if got := scopeTitle(h); !strings.Contains(got, "Global › Notifications") {
		t.Errorf("the title: %s", got)
	}
	h.press("ctrl+b", "N")
	if h.m.notesShowing() || noteListAt(h).W != 0 || strings.Contains(h.plain(), "NEEDS YOU") {
		t.Fatalf("prefix N again left it up:\n%s", h.plain())
	}
}

// notesOn is what the selected row says, "" for none.
func notesOn(h *harness) string {
	lines := h.m.notesLines()
	if i := h.m.notesSelected(lines); i >= 0 {
		return noteRowText(lines[i])
	}
	return ""
}

// wantNotesOn checks which row is selected, and that it's drawn so.
func wantNotesOn(t *testing.T, h *harness, when, text string) {
	t.Helper()
	if got := notesOn(h); !strings.Contains(got, text) {
		t.Fatalf("%s: on %q, want %q", when, got, text)
	}
	r, y := noteListAt(h), noteListRowAt(t, h, text)
	if c := screenOfView(h).CellAt(r.X+3, y); c == nil || !sameColour(c.Style.Bg, h.m.theme.Selected) {
		t.Errorf("%s: the row isn't drawn as selected", when)
	}
}

// The list takes every key but InOut's own: j/k and the arrows go from entry
// to entry, past the headings, enter goes to the one selected and esc closes
// the float.
func TestListKeys(t *testing.T) {
	h := noteListHarness(t)
	h.m.Focus(BlockTerminal)
	h.press("ctrl+b", "N")
	h.srv.take()
	wantNotesOn(t, h, "opened", "README flagged you")
	for _, step := range []struct{ key, want string }{
		{"k", "README flagged you"}, {"j", "access logs PR"}, {"down", "ring buffer finished"}, {"j", "Tally build passed"},
		{"up", "ring buffer finished"}, {"k", "access logs PR"}, {"G", "zsh started"}, {"j", "zsh started"}, {"g", "README flagged you"},
		{"end", "zsh started"}, {"home", "README flagged you"}, {"pgdown", "zsh started"}, {"pgup", "README flagged you"}, {"x", "README flagged you"},
	} {
		h.press(step.key)
		wantNotesOn(t, h, step.key, step.want)
	}
	if to := keysTo(h.srv.take()); len(to) > 0 {
		t.Errorf("keys went to %q", to)
	}
	h.press("esc")
	wantNone(t, h, "esc")
	if h.m.Selection().Tab != "d" || h.m.FocusedBlock() != BlockTerminal {
		t.Errorf("esc left A on %+v, %v", h.m.Selection(), h.m.FocusedBlock())
	}
	h.press("ctrl+b", "N", "j", "j", "enter")
	wantNone(t, h, "enter")
	if h.m.Selection().Tab != "b" {
		t.Errorf("enter went to %q, want b", h.m.Selection().Tab)
	}
}

// The entry selected stays selected as others arrive above it, and when it
// goes the one in its place is.
func TestListSelectionFollowsItsEntry(t *testing.T) {
	h := noteListHarness(t)
	h.press("ctrl+b", "N", "j", "j")
	wantNotesOn(t, h, "two down", "ring buffer finished")
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: noteAt(3, 13, 59), Kind: protocol.NotifyInOut, Plugin: "InOut", Text: "plugins reloaded"}}})
	wantNotesOn(t, h, "another arrived", "ring buffer finished")
	h.press("k", "k")
	wantNotesOn(t, h, "up past the new one", "access logs PR")
	// Its session no longer waits, so its row goes.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{{ID: "d", Name: "zsh", Kind: "shell"}}})
	if got := notesOn(h); got == "" {
		t.Error("nothing is selected with entries left")
	}
	h.press("ctrl+b", "N", "ctrl+b", "N")
	if h.m.notes.at != 1 {
		t.Errorf("opened again it's on line %d, want the first entry", h.m.notes.at)
	}
}

// The selected entry is in view however far A goes.
func TestListKeepsTheSelectionInView(t *testing.T) {
	h := noteListHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: manyNotes(60)})
	h.press("ctrl+b", "N")
	for range 40 {
		h.press("j")
		wantNotesOn(t, h, "going down", notesOn(h))
	}
	for range 40 {
		h.press("k")
		wantNotesOn(t, h, "going up", notesOn(h))
	}
	if h.m.notes.scroll != 0 {
		t.Errorf("at the top it's scrolled %d, so the heading is out of view", h.m.notes.scroll)
	}
}

// notesRowTitle is what the tab's row in the float says.
func notesRowTitle(h *harness) string {
	for _, r := range h.m.openScope().rows(h.m) {
		if r.Key == notesTab {
			return strings.TrimSpace(r.Title + strings.TrimSuffix(" "+strconv.Itoa(r.Count), " 0"))
		}
	}
	return ""
}

func TestListTitleCountsUnread(t *testing.T) {
	h := noteListHarness(t)
	h.press("ctrl+b", "N")
	if got := notesRowTitle(h); got != "Notifications 4" {
		t.Fatalf("its row says %q", got)
	}
	if n := h.m.notesUnread(); n != 4 {
		t.Fatalf("the bell counts %d while the list is up, want 4 as the title does", n)
	}
	h.press("ctrl+b", "N")
	if n := h.m.notesUnread(); n != 3 {
		t.Fatalf("the bell counts %d once the list has hidden, want 3 (the plugin row was shown)", n)
	}
}

func TestListRowsSayWhatHappened(t *testing.T) {
	h := noteListHarness(t)
	h.m.projects = []protocol.ProjectInfo{{ID: "p", Name: "Decisions revamp", ForumNew: 2}}
	h.m.allTabs[1].ProjectID = "p"
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: noteAt(3, 13, 45), Tab: "b", Name: "ring buffer", Kind: protocol.NotifyStarted, Text: "ring buffer"},
		{At: noteAt(3, 13, 40), Project: "p", Kind: protocol.NotifyForum, Text: "decision: one"},
		{At: noteAt(3, 13, 41), Project: "p", Kind: protocol.NotifyForum, Text: "decision: two"},
	}})
	h.press("ctrl+b", "N")
	got := strings.Join(noteListLines(t, h), "\n")
	for _, want := range []string{
		"NEEDS YOU",
		"✦ README flagged you: read the install steps",
		"● access logs PR push the fix?",
		"SINCE YOU LOOKED",
		"◌ 5J1 started · Decisions revamp",
		"✓ 5J1 ring buffer finished · Decisions revamp",
		"# 2 forum posts · Decisions revamp",
		"· Tally build passed",
		"◌ zsh started",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Index(got, "NEEDS YOU") > strings.Index(got, "SINCE YOU LOOKED") {
		t.Error("NEEDS YOU isn't pinned above SINCE YOU LOOKED")
	}
	// Times: how long ago for the waiting rows, the clock for the rest.
	for _, want := range []string{"5m", "2m", "13:50", "13:30"} {
		if !strings.Contains(got, want) {
			t.Errorf("no time %q in\n%s", want, got)
		}
	}
}

func TestListWordingByKind(t *testing.T) {
	rows := []struct {
		row  noteRow
		want string
	}{
		{noteRow{Glyph: "●", Kind: protocol.NotifyNeedsYou, Who: "5J1", What: "wants to run make test", Project: "Decisions revamp"}, "● 5J1 wants to run make test · Decisions revamp"},
		{noteRow{Glyph: "●", Kind: protocol.NotifyNeedsYou, Who: "5J1", What: "Claude is waiting"}, "● 5J1 needs you"},
		{noteRow{Glyph: "●", Kind: protocol.NotifyNeedsYou, Who: "5J1"}, "● 5J1 needs you"},
		{noteRow{Glyph: "✦", Kind: protocol.NotifyLook, Who: "R1", What: "see this"}, "✦ R1 flagged you: see this"},
		{noteRow{Glyph: "✦", Kind: protocol.NotifyLook, Who: "R1", What: "flagged you: see this"}, "✦ R1 flagged you: see this"},
		{noteRow{Glyph: "✓", Kind: protocol.NotifyDone, Who: "5J2", What: "Claude has finished"}, "✓ 5J2 finished"},
		{noteRow{Glyph: "✓", Kind: protocol.NotifyDone, Who: "5J2", What: "fix the toast"}, "✓ 5J2 finished"},
		{noteRow{Glyph: "◌", Kind: protocol.NotifyStarted, Who: "5J1", What: "5J1"}, "◌ 5J1 started"},
		{noteRow{Glyph: "#", Kind: protocol.NotifyForum, Count: 3, Project: "Decisions revamp"}, "# 3 forum posts · Decisions revamp"},
		{noteRow{Glyph: "#", Kind: protocol.NotifyForum, Count: 1}, "# 1 forum post"},
		{noteRow{Glyph: "·", Kind: protocol.NotifyStopped, Who: "5J1", What: "its program exited"}, "· 5J1 stopped: its program exited"},
		{noteRow{Glyph: "·", Kind: protocol.NotifyOffer, Who: "5J1", What: "docs/roadmap.md"}, "· 5J1 offered docs/roadmap.md"},
		{noteRow{Glyph: "◆", Kind: protocol.NotifyPlugin, Who: "Decisions", What: "2 to answer"}, "◆ Decisions 2 to answer"},
	}
	for _, c := range rows {
		if got := noteRowText(c.row); got != c.want {
			t.Errorf("%s: got %q, want %q", c.row.Kind, got, c.want)
		}
	}
}

func TestListCleansAndCutsRowText(t *testing.T) {
	h := noteListHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: noteAt(3, 13, 59), Tab: "b", Name: "ring buffer", Kind: protocol.NotifyPlugin, Plugin: "Tally",
			Text: "\x1b[31mred\x1b[0m " + strings.Repeat("long ", 40) + "END"},
	}})
	h.press("ctrl+b", "N")
	row := noteListRowAt(t, h, "red long")
	line := strings.Split(h.plain(), "\n")[row]
	if strings.Contains(line, "\x1b") || strings.Contains(line, "END") || !strings.Contains(line, "…") {
		t.Fatalf("the row isn't cleaned and cut: %q", line)
	}
	if !strings.Contains(line, "13:59") {
		t.Fatalf("the time was cut off: %q", line)
	}
}

func TestListClickGoesAndHides(t *testing.T) {
	h := noteListHarness(t)
	h.press("ctrl+b", "N")
	if n := noteUnread(noteRows(h.m.noteInput())); n != 3 {
		t.Fatalf("%d unread before going", n)
	}
	r := noteListAt(h)
	h.srv.take()
	h.clicked(r.X+8, noteListRowAt(t, h, "ring buffer finished"))
	if got := h.m.Selection().Tab; got != "b" {
		t.Fatalf("the click went to %q, want b", got)
	}
	if h.m.FocusedBlock() != BlockTerminal {
		t.Fatalf("focus is on %v, want the terminal", h.m.FocusedBlock())
	}
	if h.m.notesShowing() || strings.Contains(h.plain(), "NEEDS YOU") {
		t.Fatal("the list stayed after going")
	}
	for _, row := range noteRows(h.m.noteInput()) {
		if row.Tab == "b" && row.Unread {
			t.Errorf("b's row is still unread: %+v", row)
		}
	}
	if n := h.m.notesUnread(); n != 2 {
		t.Fatalf("the count is %d after going to b, want 2", n)
	}
}

func TestGoingToAClosedSessionSaysSo(t *testing.T) {
	h := noteListHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: noteAt(3, 13, 59), Tab: "gone", Name: "old one", Kind: protocol.NotifyDone, Text: "Claude has finished"}}})
	h.press("ctrl+b", "N")
	r := noteListAt(h)
	h.clicked(r.X+8, noteListRowAt(t, h, "old one finished"))
	if h.m.notice != "That session has closed" || !h.m.notesShowing() || h.m.Selection().Tab != "d" {
		t.Fatalf("notice %q, showing %v, on %q", h.m.notice, h.m.notesShowing(), h.m.Selection().Tab)
	}
	// A row with no session does nothing.
	h.m.notice = ""
	h.clicked(r.X+8, noteListRowAt(t, h, "Tally build passed"))
	if h.m.notice != "" || !h.m.notesShowing() || h.m.Selection().Tab != "d" {
		t.Fatalf("a tabless row did something: notice %q, showing %v", h.m.notice, h.m.notesShowing())
	}
	// A click on a heading does nothing either.
	h.clicked(r.X+8, noteListRowAt(t, h, "SINCE YOU LOOKED"))
	if !h.m.notesShowing() {
		t.Fatal("a click on a heading hid the list")
	}
}

func TestGoingToTheOpenSessionHidesTheList(t *testing.T) {
	h := noteListHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: noteAt(3, 13, 59), Tab: "d", Name: "zsh", Kind: protocol.NotifyDone, Text: "Claude has finished"}}})
	h.press("ctrl+b", "N")
	r := noteListAt(h)
	h.clicked(r.X+8, noteListRowAt(t, h, "zsh finished"))
	if h.m.notesShowing() || h.m.Selection().Tab != "d" {
		t.Fatalf("going to the open session: showing %v, on %q", h.m.notesShowing(), h.m.Selection().Tab)
	}
}

// manyNotes are n entries from tab b today, newest first.
func manyNotes(n int) []protocol.Notification {
	var out []protocol.Notification
	for i := range n {
		out = append(out, protocol.Notification{At: noteAt(3, 13, 0) - int64(i)*1000, Tab: "b", Name: "ring buffer",
			Kind: protocol.NotifyPlugin, Plugin: "Tally", Text: fmt.Sprintf("line %02d", i)})
	}
	return out
}

func TestListWheelScrolls(t *testing.T) {
	h := noteListHarness(t)
	scr := screenOf("d", testTabH, map[int]string{0: "zsh"})
	scr.History = 50
	h.server(scr)
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: manyNotes(60)})
	h.press("ctrl+b", "N")
	r := noteListAt(h)
	if strings.Contains(h.plain(), "line 59") {
		t.Fatal("the last row shows before scrolling")
	}
	h.srv.take()
	for range 3 {
		h.update(tea.MouseWheelMsg{X: r.X + 5, Y: r.Y + 3, Button: tea.MouseWheelDown})
	}
	if h.m.notes.scroll != 3*wheelstep.Lines() {
		t.Fatalf("scrolled %d, want %d", h.m.notes.scroll, 3*wheelstep.Lines())
	}
	if h.m.scroll.on {
		t.Fatal("the wheel over the list scrolled the terminal under it")
	}
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeWheel {
			t.Fatalf("the wheel reached the program: %+v", m)
		}
	}
	for range 200 {
		h.update(tea.MouseWheelMsg{X: r.X + 5, Y: r.Y + 3, Button: tea.MouseWheelDown})
	}
	if !strings.Contains(h.plain(), "line 59") {
		t.Fatalf("the end of the list can't be reached:\n%s", h.plain())
	}
	end := h.m.notes.scroll
	h.update(tea.MouseWheelMsg{X: r.X + 5, Y: r.Y + 3, Button: tea.MouseWheelDown})
	if h.m.notes.scroll != end {
		t.Fatalf("scrolled past the end: %d then %d", end, h.m.notes.scroll)
	}
	for range 400 {
		h.update(tea.MouseWheelMsg{X: r.X + 5, Y: r.Y + 3, Button: tea.MouseWheelUp})
	}
	if h.m.notes.scroll != 0 {
		t.Fatalf("scrolled %d past the top", h.m.notes.scroll)
	}
}

func TestListShowsFromTheTopEachTime(t *testing.T) {
	h := noteListHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: manyNotes(60)})
	h.press("ctrl+b", "N")
	r := noteListAt(h)
	h.update(tea.MouseWheelMsg{X: r.X + 5, Y: r.Y + 3, Button: tea.MouseWheelDown})
	h.press("ctrl+b", "N", "ctrl+b", "N")
	if h.m.notes.scroll != 0 {
		t.Fatalf("showing again starts at %d", h.m.notes.scroll)
	}
}

func TestListShowingMarksTablessShown(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{Settings: testSettings(t), AppState: paths.AppState()}
	saveAppState(paths.AppState(), appState{NotesSeen: noteAt(3, 0, 0)}) // a window that started that day
	h := noteStart(t, o, 120, 30, noteTabs())
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: noteListHistory()})
	if n := h.m.notesUnread(); n != 4 {
		t.Fatalf("%d unread before showing, want 4", n)
	}
	h.press("ctrl+b", "N")
	if h.m.reads.Shown != noteAt(3, 13, 30) {
		t.Fatalf("shown is %d, want the plugin entry's time", h.m.reads.Shown)
	}
	if st := loadAppState(paths.AppState()); st.NotesShown != noteAt(3, 13, 30) {
		t.Fatalf("saved %+v", st)
	}
	if n := h.m.notesUnread(); n != 4 {
		t.Fatalf("%d unread while shown, want 4 (bold for this showing)", n)
	}
	// It stays bold for this showing, and the title still counts it.
	buf := screenOfView(h)
	r := noteListAt(h)
	y := noteListRowAt(t, h, "Tally build passed")
	if c := buf.CellAt(r.X+5, y); c == nil || c.Style.Attrs&uv.AttrBold == 0 {
		t.Fatalf("the plugin row isn't bold while the list is up: %+v", c)
	}
	if !strings.Contains(notesRowTitle(h), " 4") {
		t.Fatalf("title %q", notesRowTitle(h))
	}
	// One that arrives while it's up is bold too, and counts as shown.
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: noteAt(3, 13, 59), Kind: protocol.NotifyInOut, Plugin: "InOut", Text: "plugins reloaded"}}})
	if h.m.reads.Shown != noteAt(3, 13, 59) || !strings.Contains(notesRowTitle(h), " 5") {
		t.Fatalf("shown %d, title %q", h.m.reads.Shown, notesRowTitle(h))
	}
	// Showing it again, the first batch is read.
	h.press("ctrl+b", "N", "ctrl+b", "N")
	if !strings.Contains(notesRowTitle(h), " 3") {
		t.Fatalf("title %q after showing again", notesRowTitle(h))
	}
}

func TestListShowingMergesWhatAnotherWindowSaved(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{Settings: testSettings(t), AppState: paths.AppState()}
	saveAppState(paths.AppState(), appState{NotesSeen: noteAt(3, 0, 0)}) // a window that started that day
	h := noteStart(t, o, 120, 30, noteTabs())
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: noteListHistory()})
	// Another window visited b after its entry.
	saveAppState(paths.AppState(), appState{NotesVisited: map[string]int64{"b": noteAt(3, 13, 55)}})
	h.press("ctrl+b", "N")
	if h.m.reads.Visited["b"] != noteAt(3, 13, 55) {
		t.Fatalf("visited %v", h.m.reads.Visited)
	}
	if !strings.Contains(notesRowTitle(h), " 3") {
		t.Fatalf("title %q: b's entry should be read", notesRowTitle(h))
	}
}

// Another float gives way to it, and the global float's other tabs are a key
// away.
func TestListTakesAFloatsPlace(t *testing.T) {
	h := noteListHarness(t)
	f := &testFloat{name: "f", pass: map[string]bool{"ctrl+b": true}, at: func(window, term Rect) Rect { return inset(term) }}
	h.m.OpenFloat(f)
	h.press("ctrl+b", "N")
	wantScope(t, h, "prefix N", GlobalFloat, notesTab)
	if f.closed != 1 {
		t.Errorf("the other float closed %d times, want 1", f.closed)
	}
	h.press("ctrl+b", "1")
	wantScope(t, h, "prefix 1", GlobalFloat, "harness")
	h.press("ctrl+b", "2")
	wantScope(t, h, "prefix 2", GlobalFloat, notesTab)
}

func TestCtrlShiftGFromListGoesToTopUnreadNeedsYou(t *testing.T) {
	h := noteListHarness(t)
	h.press("ctrl+b", "N")
	// c has waited longest (flagged 5 minutes ago) and its row is unread.
	h.press("ctrl+shift+g")
	if got := h.m.Selection().Tab; got != "c" {
		t.Fatalf("went to %q, want c", got)
	}
	if h.m.notesShowing() {
		t.Fatal("the list stayed after going")
	}
}

func TestCtrlShiftGFromListSkipsReadRowsThenGoesToTheOldest(t *testing.T) {
	h := noteListHarness(t)
	h.m.reads.visit("c", noteAt(3, 13, 56)) // c's row is read: a is the top unread
	h.press("ctrl+b", "N")
	h.press("ctrl+shift+g")
	if got := h.m.Selection().Tab; got != "a" {
		t.Fatalf("went to %q, want a (the top unread)", got)
	}
	// With every waiting row read, the one waiting longest.
	h = noteListHarness(t)
	h.m.reads.visit("a", noteAt(3, 13, 59))
	h.m.reads.visit("c", noteAt(3, 13, 59))
	h.press("ctrl+b", "N")
	h.press("ctrl+shift+g")
	if got := h.m.Selection().Tab; got != "c" {
		t.Fatalf("went to %q, want c (waiting longest)", got)
	}
}

func TestCtrlShiftGPrefersADrawnToastButNotWhileTheListShows(t *testing.T) {
	h := noteListHarness(t)
	change(h, noteTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	if !toastShows(h) {
		t.Fatal("no toast")
	}
	h.press("ctrl+shift+g")
	if got := h.m.Selection().Tab; got != "b" {
		t.Fatalf("with a toast it went to %q, want b", got)
	}
	// Back on d with a fresh toast, the list hides it: the list's row wins.
	h.press("ctrl+b", "4")
	change(h, noteTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "working" })
	change(h, noteTabs(), "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	h.press("ctrl+b", "N")
	if toastShows(h) {
		t.Fatal("the toast is drawn under the list")
	}
	h.press("ctrl+shift+g")
	if got := h.m.Selection().Tab; got != "c" {
		t.Fatalf("with the list up it went to %q, want c (the top unread NEEDS YOU row)", got)
	}
}

func TestListEmptySaysNothingToday(t *testing.T) {
	h := noteStart(t, Options{Settings: testSettings(t)}, 120, 30, []protocol.TabInfo{{ID: "d", Name: "zsh", Kind: "shell"}})
	h.press("ctrl+b", "N")
	lines := noteListLines(t, h)
	got := strings.Join(lines, "\n")
	if !strings.Contains(got, "Nothing today") || strings.Contains(got, "SINCE YOU LOOKED") || strings.Contains(got, "NEEDS YOU") {
		t.Fatalf("the empty list:\n%s", got)
	}
}

func TestListDrawsNoHeadingWithNothingUnderIt(t *testing.T) {
	// Waiting sessions and no history: NEEDS YOU, but no SINCE YOU LOOKED.
	h := noteStart(t, Options{Settings: testSettings(t)}, 120, 30, waitTabs())
	h.press("ctrl+b", "N")
	got := strings.Join(noteListLines(t, h), "\n")
	if !strings.Contains(got, "NEEDS YOU") || strings.Contains(got, "SINCE YOU LOOKED") {
		t.Fatalf("headings:\n%s", got)
	}
	// History and nothing waiting: SINCE YOU LOOKED alone.
	h = noteListHarness(t)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{{ID: "d", Name: "zsh", Kind: "shell"}}})
	h.press("ctrl+b", "N")
	got = strings.Join(noteListLines(t, h), "\n")
	if strings.Contains(got, "NEEDS YOU") || !strings.Contains(got, "SINCE YOU LOOKED") {
		t.Fatalf("headings:\n%s", got)
	}
}

func TestListFitsAnyScreen(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {24, 10}, {16, 8}} {
		h := noteStart(t, Options{Settings: testSettings(t)}, size[0], size[1], waitTabs())
		h.m.reads.Seen = 0
		h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: noteListHistory()})
		h.press("ctrl+b", "N")
		for i, l := range strings.Split(h.plain(), "\n") {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%dx%d: row %d is %d wide", size[0], size[1], i, w)
			}
		}
		h.press("down", "enter", "esc") // never panics
	}
}

func TestForumRowOpensThatForum(t *testing.T) {
	projects := []protocol.ProjectInfo{{ID: "ab-616", Name: "AB-616", Main: "main", ForumNew: 1}, {ID: "ab-700", Name: "AB-700", Main: "other"}}
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, nil)
	h.m.now = func() time.Time { return claudeNow }
	h.m.openOn = "other"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: projects, Project: "ab-700"})
	h.m.reads.Seen = noteAt(3, 0, 0)
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: []protocol.Notification{
		{At: noteAt(3, 13, 0), Project: "ab-616", Kind: protocol.NotifyForum, Text: "decision: use the overlay"}}})
	h.press("ctrl+b", "N")
	if h.m.project != "ab-700" {
		t.Fatalf("on project %q", h.m.project)
	}
	r := noteListAt(h)
	h.srv.take()
	h.clicked(r.X+8, noteListRowAt(t, h, "# 1 forum post"))
	asks := 0
	sent := h.srv.take()
	for _, m := range sent {
		if m.Type == protocol.TypeForum {
			asks++
			if m.Project != "ab-616" {
				t.Fatalf("asked for the forum of %q, want ab-616", m.Project)
			}
		}
	}
	if asks != 1 {
		t.Fatalf("%d forum requests, want 1", asks)
	}
	if h.m.notesShowing() {
		t.Fatal("the list stayed after going to the forum")
	}
	if h.m.Selection().Scope != ScopeProject {
		t.Fatalf("scope %v", h.m.Selection().Scope)
	}
	// It goes to the forum, not through one of the project's sessions: none
	// is opened on the way, so none counts as visited.
	if h.m.focused != "other" {
		t.Fatalf("the window landed on %q on the way to the forum", h.m.focused)
	}
	for _, m := range sent {
		if m.Type == protocol.TypeShow && m.Focused != "other" {
			t.Fatalf("a session was opened on the way: %+v", m)
		}
	}
	for _, id := range []string{"main", "1b1", "sh", "1c1"} {
		if h.m.reads.Visited[id] != 0 {
			t.Fatalf("%s counts as visited: %v", id, h.m.reads.Visited)
		}
	}
}

func TestNotifiedEntryIsNotAddedTwiceAndSitsFirst(t *testing.T) {
	h := noteListHarness(t)
	h.press("ctrl+b", "N")
	n := protocol.Notification{At: noteAt(3, 13, 59), Tab: "c", Name: "README", Kind: protocol.NotifyLook, Text: "just now"}
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{n}})
	if h.m.notesAll[0] != n {
		t.Fatalf("the new entry isn't first: %+v", h.m.notesAll[0])
	}
	// The same entry coming again (reply and push crossing) isn't doubled.
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{n}})
	if len(h.m.notesAll) != len(noteListHistory())+1 {
		t.Fatalf("%d entries", len(h.m.notesAll))
	}
}

func TestNotificationHistoryReplyKeepsNewerEntries(t *testing.T) {
	h := noteListHarness(t)
	n := protocol.Notification{At: noteAt(3, 13, 59), Tab: "c", Name: "README", Kind: protocol.NotifyLook, Text: "heard after the reply was made"}
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{n}})
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: noteListHistory()})
	if len(h.m.notesAll) != len(noteListHistory())+1 || h.m.notesAll[0] != n {
		t.Fatalf("entries %+v", h.m.notesAll)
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
	if !h.m.notesShowing() {
		t.Fatalf("the palette entry left the list hidden")
	}
}

func TestNotificationsFloorIsSharedBetweenWindows(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{Settings: testSettings(t), AppState: paths.AppState()}
	h := startWith(t, o, 120, 30, waitTabs())
	now := time.Now().Add(time.Hour).UnixMilli() // the floor only moves forward
	h.m.reads.Seen = now
	h.m.rememberState()
	// A second window starting later counts from that floor.
	h2 := startWith(t, o, 120, 30, waitTabs())
	if h2.m.reads.Seen != now {
		t.Fatalf("a new window counts from %d, want %d", h2.m.reads.Seen, now)
	}
	// Closing the list saves when.
	if st := loadAppState(paths.AppState()); st.NotesSeen != now {
		t.Fatalf("saved %+v", st)
	}
}

func TestForumRowKeepsItsProject(t *testing.T) {
	h := noteListHarness(t)
	row := noteRow{Glyph: "#", Kind: protocol.NotifyForum, Count: 3, Project: "Kitchen Timer access control", At: noteAt(3, 13, 50), ForumProject: "p"}
	line := ansi.Strip(h.m.noteLine(row, 52, false))
	if !strings.Contains(line, "# 3 forum posts · Kitchen Timer access control") || !strings.HasSuffix(strings.TrimSpace(line), "13:50") {
		t.Fatalf("full width: %q", line)
	}
	row.Project = strings.Repeat("long project ", 8)
	line = ansi.Strip(h.m.noteLine(row, 52, false))
	if !strings.Contains(line, "# 3 forum posts · long project") || !strings.Contains(line, "…") || !strings.HasSuffix(strings.TrimSpace(line), "13:50") || ansi.StringWidth(line) != 52 {
		t.Fatalf("cut: %q", line)
	}
}

func TestRowKeepsItsProjectWhenTheWholeRowFits(t *testing.T) {
	h := noteListHarness(t)
	row := noteRow{Glyph: "✓", Kind: protocol.NotifyDone, Who: "5J1", What: "Claude has finished", Project: "Kitchen Timer access control", At: noteAt(3, 13, 50)}
	line := ansi.Strip(h.m.noteLine(row, 60, false))
	if !strings.Contains(line, "✓ 5J1 finished · Kitchen Timer access control") || strings.Contains(line, "…") {
		t.Fatalf("fits: %q", line)
	}
	// Not quite: the project is cut first, the text and time stay.
	row.What = "wants to run make test"
	row.Kind = protocol.NotifyNeedsYou
	line = ansi.Strip(h.m.noteLine(row, 52, false))
	if !strings.Contains(line, "5J1 wants to run make test · Kitch") || !strings.Contains(line, "…") || !strings.HasSuffix(strings.TrimSpace(line), "13:50") {
		t.Fatalf("project cut first: %q", line)
	}
	// With under 6 columns of it left it goes, and the text is cut instead.
	line = ansi.Strip(h.m.noteLine(row, 32, false))
	if strings.Contains(line, " · ") || !strings.Contains(line, "…") || !strings.HasSuffix(strings.TrimSpace(line), "13:50") {
		t.Fatalf("project dropped: %q", line)
	}
}

func TestSelectingASessionKeepsWhatAnotherWindowSaved(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{Settings: testSettings(t), AppState: paths.AppState()}
	h := noteStart(t, o, 120, 30, noteTabs())
	// Another window saves its folds after this one started.
	saveAppState(paths.AppState(), appState{Col1Folded: []string{"repo:x"}, ArchivedOpen: true})
	h.m.SelectTab("b")
	st := loadAppState(paths.AppState())
	if len(st.Col1Folded) != 1 || st.Col1Folded[0] != "repo:x" || !st.ArchivedOpen {
		t.Fatalf("this window undid the other's state: %+v", st)
	}
	if st.NotesVisited["b"] == 0 {
		t.Fatalf("the visit wasn't saved: %+v", st)
	}
	// Showing entries with no session saves only the read state too.
	h.m.reads.Seen = noteAt(3, 10, 0)
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: noteListHistory()})
	saveAppState(paths.AppState(), appState{Col1Folded: []string{"repo:y"}, ArchivedOpen: true, NotesVisited: st.NotesVisited, NotesSeen: st.NotesSeen})
	h.press("ctrl+b", "N")
	st = loadAppState(paths.AppState())
	if len(st.Col1Folded) != 1 || st.Col1Folded[0] != "repo:y" || st.NotesShown == 0 {
		t.Fatalf("showing the list undid the other's state: %+v", st)
	}
}

func TestEntriesOfAClosedSessionReadOnceShown(t *testing.T) {
	h := noteListHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: noteAt(3, 13, 59), Tab: "gone", Name: "old one", Kind: protocol.NotifyDone, Text: "Claude has finished"}}})
	before := h.m.notesUnread()
	h.press("ctrl+b", "N")
	if h.m.reads.Shown != noteAt(3, 13, 59) {
		t.Fatalf("shown %d: the closed session's entry wasn't counted as shown", h.m.reads.Shown)
	}
	// Bold for this showing, and in the title.
	buf := screenOfView(h)
	r := noteListAt(h)
	y := noteListRowAt(t, h, "old one finished")
	if c := buf.CellAt(r.X+5, y); c == nil || c.Style.Attrs&uv.AttrBold == 0 {
		t.Fatalf("the closed session's row isn't bold while the list is up: %+v", c)
	}
	h.press("ctrl+b", "N")
	// Both the plugin row and the closed session's were shown.
	if after := h.m.notesUnread(); after != before-2 {
		t.Fatalf("the count is %d after showing, want %d", after, before-2)
	}
	h.press("ctrl+b", "N")
	y = noteListRowAt(t, h, "old one finished")
	buf = screenOfView(h)
	if c := buf.CellAt(r.X+5, y); c == nil || c.Style.Attrs&uv.AttrBold != 0 {
		t.Fatalf("the closed session's row is still bold the second time: %+v", c)
	}
}

// Closing a session A has been to since doesn't make its entries new again.
func TestClosingAVisitedSessionKeepsItsEntriesRead(t *testing.T) {
	in := noteInput{
		History: []protocol.Notification{{At: rowAt(10, 0), Kind: protocol.NotifyDone, Tab: "t1"}},
		Tabs:    []protocol.TabInfo{{ID: "t2"}},
		Reads:   noteReads{Visited: map[string]int64{"t1": rowAt(10, 5)}},
		Now:     noteNow,
	}
	if rows := noteRows(in); len(rows) != 2 || !rows[1].Closed || rows[1].Unread {
		t.Fatalf("rows %+v", rows)
	}
}

// A session that closes while the list is up has been shown: its entry
// isn't new the next time.
func TestSessionClosingWhileTheListIsUpCountsAsShown(t *testing.T) {
	h := noteListHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: noteAt(3, 13, 59), Tab: "b", Name: "ring buffer", Kind: protocol.NotifyDone, Text: "Claude has finished"}}})
	h.press("ctrl+b", "N")
	if h.m.reads.Shown >= noteAt(3, 13, 59) {
		t.Fatal("an open session's entry counted as shown")
	}
	tabs := slices.DeleteFunc(noteTabs(), func(x protocol.TabInfo) bool { return x.ID == "b" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	if h.m.reads.Shown != noteAt(3, 13, 59) {
		t.Fatalf("shown %d after the session closed under the list", h.m.reads.Shown)
	}
}

// The prefix pressed before a click on a forum row doesn't stay pending.
func TestForumRowLeavesThePrefix(t *testing.T) {
	h := noteListHarness(t)
	h.press("ctrl+b", "N", "ctrl+b")
	if h.m.mode != modePrefix {
		t.Fatalf("mode %v, want the prefix", h.m.mode)
	}
	h.m.goToNote(noteRow{ForumProject: "p"})
	if h.m.mode != modeTab || h.m.popupShown {
		t.Fatalf("mode %v, popup %v", h.m.mode, h.m.popupShown)
	}
}

func TestNoTabListYetDoesntMakeEverySessionLookClosed(t *testing.T) {
	rows := noteRows(noteInput{
		History: []protocol.Notification{{At: rowAt(10, 0), Kind: protocol.NotifyDone, Tab: "t1"}},
		Now:     noteNow,
	})
	if len(rows) != 2 || rows[1].Closed || !rows[1].Unread {
		t.Fatalf("rows %+v", rows)
	}
	rows = noteRows(noteInput{
		History: []protocol.Notification{{At: rowAt(10, 0), Kind: protocol.NotifyDone, Tab: "t1"}, {At: rowAt(10, 1), Kind: protocol.NotifyDone, Tab: "t2"}},
		Tabs:    []protocol.TabInfo{{ID: "t2"}},
		Now:     noteNow,
	})
	var closed []string
	for _, r := range rows {
		if r.Closed {
			closed = append(closed, r.Tab)
		}
	}
	if len(closed) != 1 || closed[0] != "t1" {
		t.Fatalf("closed %v, want just t1", closed)
	}
	// A plugin's space stands for its tab: its entries aren't closed while it's open.
	rows = noteRows(noteInput{
		History: []protocol.Notification{{At: rowAt(10, 0), Kind: protocol.NotifyDone, Tab: "f1"}},
		Tabs:    []protocol.TabInfo{{ID: "t1"}, {ID: "f1", FloatOf: "t1", Space: "tally.main"}},
		Now:     noteNow,
	})
	if rows[1].Closed || rows[1].Tab != "t1" {
		t.Fatalf("float row %+v", rows[1])
	}
}

func TestNothingIsShownInATerminalTooSmallForTheList(t *testing.T) {
	h := noteStart(t, Options{Settings: testSettings(t)}, 16, 8, noteTabs())
	h.m.reads.Seen = noteAt(3, 10, 0)
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: noteListHistory()})
	h.press("ctrl+b", "N")
	if noteListAt(h).W != 0 {
		t.Fatal("the list has room in a 16 column window")
	}
	if h.m.reads.Shown != 0 {
		t.Fatalf("shown is %d: nothing was drawn, so nothing was seen", h.m.reads.Shown)
	}
}

func TestListCoversTheTerminalCursor(t *testing.T) {
	h := noteListHarness(t)
	r := h.m.shellLayout().Term
	ox, oy := h.m.termOrigin()
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "d", Rows: 26, Full: true,
		Lines: map[int]string{0: "x"}, Cursor: &protocol.Cursor{X: 100 - ox - h.m.gutter, Y: 2}})
	if c := h.m.View().Cursor; c == nil || c.X != 100 || c.Y != oy+2 {
		t.Fatalf("cursor %+v without the list (term %+v)", c, r)
	}
	h.press("ctrl+b", "N")
	if c := h.m.View().Cursor; c != nil {
		t.Fatalf("a cursor shows under the list at %d,%d", c.X, c.Y)
	}
}

func TestListClickAfterScrollingGoesToTheRowClicked(t *testing.T) {
	h := noteListHarness(t)
	var many []protocol.Notification
	for i := range 60 {
		tab := "b"
		if i%2 == 1 {
			tab = "c"
		}
		many = append(many, protocol.Notification{At: noteAt(3, 13, 0) - int64(i)*1000, Tab: tab, Name: "x",
			Kind: protocol.NotifyPlugin, Plugin: "Tally", Text: fmt.Sprintf("line %02d", i)})
	}
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: many})
	h.press("ctrl+b", "N")
	r := noteListAt(h)
	for range 4 {
		h.update(tea.MouseWheelMsg{X: r.X + 5, Y: r.Y + 3, Button: tea.MouseWheelDown})
	}
	y := noteListRowAt(t, h, "line 21") // odd: c's
	h.clicked(r.X+8, y)
	if got := h.m.Selection().Tab; got != "c" {
		t.Fatalf("the click on line 21 went to %q, want c", got)
	}
}

// asks is how many times the window has asked srv for the history since
// the last look.
func asks(srv *fakeServer) int {
	n := 0
	for _, m := range srv.take() {
		if m.Type == protocol.TypeNotifications && m.ID == notesAsk {
			n++
		}
	}
	return n
}

// The window asks for the history as it connects, so the 🔔 row counts what
// came before it without the list being opened.
func TestHistoryIsAskedForOnEveryConnect(t *testing.T) {
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, noteTabs())
	if n := asks(h.srv); n != 1 {
		t.Fatalf("the first tabs message asked %d times, want once", n)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: noteTabs()})
	if n := asks(h.srv); n != 0 {
		t.Fatalf("a later tabs message asked %d times more", n)
	}
	h.m.now = func() time.Time { return claudeNow }
	h.m.reads = noteReads{Seen: noteAt(3, 10, 0)}
	h.server(protocol.Message{Type: protocol.TypeNotifications, ID: notesAsk, Notifications: noteListHistory()})
	if h.m.notesShowing() || h.m.reads.Seen != noteAt(3, 10, 0) {
		t.Fatal("the reply opened the list or moved the floor")
	}
	if n := h.m.notesUnread(); n == 0 {
		t.Fatal("nothing unread with the list closed")
	}
	h.srv = newFake()
	h.update(reconnectedMsg{srv: h.srv})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: noteTabs()})
	if n := asks(h.srv); n != 1 {
		t.Fatalf("a reconnect asked %d times, want once", n)
	}
}

// A long question on a waiting session's row is cut before its project goes:
// the key alone can be the same in two projects.
func TestPinnedRowKeepsItsProject(t *testing.T) {
	h := noteListHarness(t)
	row := noteRow{Glyph: "●", Kind: protocol.NotifyNeedsYou, Who: "R1", Project: "Kitchen Timer access control",
		What: "Can I push the release branch to origin and open the pull request now?", At: noteAt(3, 13, 58), Relative: true}
	line := ansi.Strip(h.m.noteLine(row, 52, false))
	if !strings.Contains(line, "● R1 Can I push") || !strings.Contains(line, "… · Kitchen T…") ||
		!strings.HasSuffix(line, " 2m") || ansi.StringWidth(line) != 52 {
		t.Fatalf("a long project: %q", line)
	}
	// A project shorter than that is whole.
	row.Project = "Beta"
	if line = ansi.Strip(h.m.noteLine(row, 52, false)); !strings.Contains(line, "… · Beta ") || !strings.HasSuffix(line, " 2m") {
		t.Fatalf("a short project: %q", line)
	}
	// With room for more of the project than that, it has it.
	row.What, row.Project = "push it?", "Kitchen Timer access control"
	if line = ansi.Strip(h.m.noteLine(row, 52, false)); !strings.Contains(line, "R1 push it? · Kitchen Timer access control") {
		t.Fatalf("a short question: %q", line)
	}
	// In the narrowest list the session and the time are what's left.
	if line = ansi.Strip(h.m.noteLine(row, toastMinWidth-4, false)); !strings.Contains(line, "R1") || !strings.HasSuffix(line, "2m") {
		t.Fatalf("the narrowest list: %q", line)
	}
	// Other rows are as they were: the project goes first.
	row.Relative, row.What = false, "Can I push the release branch to origin and open the pull request now?"
	if line = ansi.Strip(h.m.noteLine(row, 52, false)); strings.Contains(line, " · ") {
		t.Fatalf("a row that isn't pinned: %q", line)
	}
}

// The goldens are plain text, so this is the list's colours and weight.
func TestListColoursAndWeight(t *testing.T) {
	h := noteListHarness(t)
	h.m.reads.visit("c", noteAt(3, 13, 56)) // c's flag has been seen
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: noteAt(3, 13, 59), Tab: "b", Name: "ring buffer", Kind: protocol.NotifyPlugin, Plugin: "Decisions", Text: "added a decision"}}})
	h.press("ctrl+b", "N")
	th, buf, x := theme.Default(), screenOfView(h), noteListAt(h).X+1
	for _, c := range []struct {
		row, glyph string
		fg         color.Color // of the glyph
		unread     bool
		bg         color.Color
	}{
		{"push the fix?", "●", th.NeedsYou, true, nil},
		{"read the install steps", "✦", th.NeedsYou, false, th.Selected},
		{"added a decision", "◆", th.NeedsYou, true, nil},
		{"zsh started", "◌", th.Muted, false, nil},
	} {
		y := noteListRowAt(t, h, c.row)
		if g := buf.CellAt(x, y); g == nil || g.Content != c.glyph {
			t.Fatalf("%q starts with %+v, want %s", c.row, g, c.glyph)
		}
		wantCell(t, buf, c.glyph, x, y, c.fg, c.bg)
		text := th.Muted
		if c.unread {
			text = th.Text
		}
		wantCell(t, buf, c.row, x+2, y, text, c.bg)
		if bold := buf.CellAt(x+2, y).Style.Attrs&uv.AttrBold != 0; bold != c.unread {
			t.Errorf("%q bold: %v, want %v", c.row, bold, c.unread)
		}
	}
}

// An empty reply can cross an entry the window has just heard: it stays.
func TestEmptyHistoryReplyKeepsWhatTheWindowHas(t *testing.T) {
	h := noteListHarness(t)
	had := len(h.m.notesAll)
	h.server(protocol.Message{Type: protocol.TypeNotifications})
	if len(h.m.notesAll) != had || had == 0 {
		t.Fatalf("%d entries after an empty reply, had %d", len(h.m.notesAll), had)
	}
}

// A row says who it's from with the tab's emoji, its symbol with tabIcons
// "symbols", or neither with "off". A session that has closed keeps the
// symbol its emoji prefers.
func TestListTabIcons(t *testing.T) {
	for icons, want := range map[string]string{
		"emoji": "🔧 gone", "symbols": symbolShapes[symbolSlot("🔧")%8] + " gone", "off": "gone",
	} {
		h := noteListHarness(t)
		h.m.set.TabIcons = icons
		if got := h.m.noteWho(protocol.Notification{Tab: "closed", Name: "gone", Emoji: "🔧"}); got != want {
			t.Errorf("tabIcons %s: %q, want %q", icons, got, want)
		}
	}
}

// The selected entry is always in view, as enter acts on it: with more
// arriving above it, and after the wheel.
func TestListSelectionStaysInView(t *testing.T) {
	h := noteListHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: manyNotes(60)})
	h.press("ctrl+b", "N")
	r := noteListAt(h)
	seen := func(when string) int {
		t.Helper()
		on := h.m.notesSelected(h.m.notesLines())
		if top := h.m.notes.scroll; on < top || on >= top+r.H || h.m.notes.at != on {
			t.Fatalf("%s: line %d (held as %d) is selected, and %d to %d show", when, on, h.m.notes.at, top, top+r.H-1)
		}
		return on
	}
	for h.m.notes.at < r.H-1 {
		h.press("j")
	}
	was := h.m.notes.sel
	for i := range 3 {
		h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
			{At: noteAt(3, 13, 50+i), Kind: protocol.NotifyInOut, Plugin: "InOut", Text: "more"}}})
		seen("another came")
	}
	if h.m.notes.sel != was {
		t.Fatal("another entry is selected")
	}
	for range 20 {
		h.update(tea.MouseWheelMsg{X: r.X + 5, Y: r.Y + 3, Button: tea.MouseWheelDown})
		seen("the wheel down")
	}
	for range 60 {
		h.update(tea.MouseWheelMsg{X: r.X + 5, Y: r.Y + 3, Button: tea.MouseWheelUp})
		seen("the wheel up")
	}
}

// The float's border is not the list: a press on it opens nothing.
func TestClickOnTheFloatsBorderOpensNothing(t *testing.T) {
	h := noteListHarness(t)
	h.press("ctrl+b", "N")
	in := h.m.openScope().Inner(h.m)
	row := noteListRowAt(t, h, "ring buffer finished")
	for name, at := range map[string][2]int{
		"right":  {in.X + in.W, row},
		"bottom": {in.X + 8, in.Y + in.H},
	} {
		h.clicked(at[0], at[1])
		if !h.m.notesShowing() || h.m.Selection().Tab != "d" {
			t.Fatalf("%s border: showing %v, on %q", name, h.m.notesShowing(), h.m.Selection().Tab)
		}
	}
}

// With vim keys off the list moves with the arrows and their like alone.
func TestListLettersDoNothingWithVimOff(t *testing.T) {
	h := noteListHarness(t)
	h.m.set.Vim = false
	h.press("ctrl+b", "N")
	at := func() int { return h.m.notesSelected(h.m.notesLines()) }
	h.press("down")
	start := at()
	for _, k := range []string{"j", "k", "g", "G", "ctrl+d", "ctrl+u"} {
		h.press(k)
		if at() != start {
			t.Errorf("%s moved the selection", k)
			h.press("home", "down")
		}
	}
	h.press("end")
	if at() == start {
		t.Error("end doesn't move with vim off")
	}
}
