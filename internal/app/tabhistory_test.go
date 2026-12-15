package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// closedList is three closed tabs, newest first.
func closedList() []protocol.ClosedTab {
	return []protocol.ClosedTab{
		{ID: "x1", Name: "deploy", Emoji: "🔧", Kind: "shell", Cwd: "/home/me/inout", At: noteAt(3, 10, 4)},
		{ID: "x2", Name: "Plan review", Emoji: "🐙", Kind: "claude", Cwd: "/home/me/cp/docs", At: noteAt(2, 17, 0)},
		{ID: "x3", Name: "logs", Kind: "shell", Cwd: "/var/log", At: noteAt(1, 8, 30)},
	}
}

// historyHarness is the toast harness with the tab history open and the
// closed tabs delivered.
func historyHarness(t *testing.T) *harness {
	t.Helper()
	h, _ := toastHarness(t)
	h.m.home = "/home/me"
	h.press("ctrl+b", "H")
	if h.m.mode != modeTabHistory {
		t.Fatalf("prefix H left the window in mode %v", h.m.mode)
	}
	h.server(protocol.Message{Type: protocol.TypeClosedTabs, ID: closedAsk, Closed: closedList()})
	return h
}

// historyRows is the list's rows as drawn, edges and trailing space cut.
func historyRows(t *testing.T, h *harness) []string {
	t.Helper()
	box, x, y := h.m.tabHistoryBox()
	if box == "" {
		t.Fatalf("no list in\n%s", h.plain())
	}
	lines := strings.Split(h.plain(), "\n")
	w := ansi.StringWidth(strings.Split(ansi.Strip(box), "\n")[0])
	var rows []string
	for i := range strings.Split(box, "\n") {
		row := ansi.Cut(lines[y+i], x, x+w)
		rows = append(rows, strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(row, "│"), "│")))
	}
	return rows
}

func TestCtrlShiftTAsksToReopenTheNewest(t *testing.T) {
	h, _ := toastHarness(t)
	h.srv.take()
	h.press("ctrl+shift+t")
	got := h.srv.last(t, protocol.TypeReopen)
	if got.Tab != "" || got.Index != 0 {
		t.Fatalf("sent %+v, want the newest", got)
	}
}

func TestNoClosedTabsToast(t *testing.T) {
	h, _ := toastHarness(t)
	h.server(protocol.Message{Type: protocol.TypeToast, Name: "InOut", Text: "No closed tabs"})
	if !toastShows(h) || !strings.Contains(h.plain(), "No closed tabs") {
		t.Fatalf("no toast in\n%s", h.plain())
	}
}

func TestTabHistoryOpensWithPrefixHAndAsksTheServer(t *testing.T) {
	h, _ := toastHarness(t)
	h.srv.take()
	h.press("ctrl+b", "H")
	ask := h.srv.last(t, protocol.TypeClosedTabs)
	if ask.ID == "" {
		t.Fatalf("the request has no id: %+v", ask)
	}
	if h.m.focused != "d" {
		t.Fatalf("opening the list moved the window to %q", h.m.focused)
	}
}

func TestTabHistoryRowsAreFormatted(t *testing.T) {
	h := historyHarness(t)
	rows := historyRows(t, h)
	if !strings.Contains(rows[0], "Tab history") {
		t.Fatalf("header %q", rows[0])
	}
	want := []string{
		"10:04      🔧 deploy       ~/inout",
		"yesterday  🐙 Plan review  ~/cp/docs",
		"01 Dec     logs            /var/log",
	}
	for i, w := range want {
		if rows[1+i] != w {
			t.Errorf("row %d is %q, want %q", i, rows[1+i], w)
		}
	}
	if !strings.Contains(rows[len(rows)-1], "enter reopen   j/k move   esc close") {
		t.Errorf("footer %q", rows[len(rows)-1])
	}
}

func TestTabHistoryEnterReopensThatOne(t *testing.T) {
	h := historyHarness(t)
	h.srv.take()
	h.press("j", "enter")
	got := h.srv.last(t, protocol.TypeReopen)
	if got.Tab != "x2" {
		t.Fatalf("sent %+v, want x2", got)
	}
	if h.m.mode != modeTab || h.m.tabHist != nil {
		t.Fatalf("the list is still open: mode %v", h.m.mode)
	}
}

func TestTabHistoryCloses(t *testing.T) {
	for name, press := range map[string][]string{"esc": {"esc"}, "prefix H": {"ctrl+b", "H"}} {
		h := historyHarness(t)
		h.srv.take()
		h.press(press...)
		if h.m.mode != modeTab || h.m.tabHist != nil {
			t.Errorf("%s left mode %v", name, h.m.mode)
		}
		h.srv.none(t, protocol.TypeReopen)
	}
}

func TestTabHistoryClicks(t *testing.T) {
	h := historyHarness(t)
	h.srv.take()
	box, x, y := h.m.tabHistoryBox()
	h.clicked(x+3, y+3) // the third row
	if got := h.srv.last(t, protocol.TypeReopen); got.Tab != "x3" {
		t.Fatalf("sent %+v, want x3", got)
	}
	h.press("ctrl+b", "H")
	box, x, y = h.m.tabHistoryBox()
	h.clicked(x+ansi.StringWidth(strings.Split(ansi.Strip(box), "\n")[0])+2, y+1)
	if h.m.mode != modeTab {
		t.Fatalf("a click outside left mode %v", h.m.mode)
	}
	h.srv.none(t, protocol.TypeReopen)
}

func TestTabHistoryEmpty(t *testing.T) {
	h, _ := toastHarness(t)
	h.press("ctrl+b", "H")
	h.server(protocol.Message{Type: protocol.TypeClosedTabs, ID: closedAsk})
	if rows := historyRows(t, h); rows[1] != "No closed tabs" {
		t.Fatalf("rows %q", rows)
	}
	h.srv.take()
	h.press("enter")
	h.srv.none(t, protocol.TypeReopen)
}

// The server sends the list whenever it changes: an open list shows it.
func TestTabHistoryFollowsTheServer(t *testing.T) {
	h := historyHarness(t)
	h.server(protocol.Message{Type: protocol.TypeClosedTabs, Closed: closedList()[1:]})
	if rows := historyRows(t, h); !strings.Contains(rows[1], "Plan review") {
		t.Fatalf("rows %q", rows)
	}
}

func TestTabHistoryIsInThePalette(t *testing.T) {
	h, _ := toastHarness(t)
	h.press("ctrl+alt+p")
	h.m.palette.input.Insert("tab hist")
	found := false
	for _, it := range h.m.paletteResults() {
		found = found || it.action == keys.TabHistory && it.label == "Tab history"
	}
	if !found {
		t.Fatal("the palette has no Tab history")
	}
	h.press("enter")
	if h.m.mode != modeTabHistory {
		t.Fatalf("mode %v", h.m.mode)
	}
}

func TestTabHistoryGolden(t *testing.T) {
	h := historyHarness(t)
	h.press("j")
	golden(t, h, "tab-history-120x30")
}

// Reopen closed tab has only a direct key: help lists it with that, and the
// key popup (which is keys after the prefix) leaves it out.
func TestReopenIsInHelpNotThePopup(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	if l := helpLine(t, h, "Reopen closed tab"); !strings.Contains(l, "ctrl+shift+t") || strings.Contains(l, "ctrl+b") {
		t.Errorf("help: %q", l)
	}
	if l := helpLine(t, h, "Tab history"); !strings.Contains(l, "ctrl+b H") {
		t.Errorf("help: %q", l)
	}
	h.press("esc", "ctrl+b")
	if p := ansi.Strip(h.m.popup()); strings.Contains(p, "Reopen") || !strings.Contains(p, "Tab history") {
		t.Errorf("popup:\n%s", p)
	}
}

// While the tab history shows, the top bar still works: the bell closes it
// and opens the notification list, and needs you closes it and goes.
func TestTabHistoryAndTheTopBar(t *testing.T) {
	offScreen(t, "the top bar")
	h := topBarHarness(t, 120, 30)
	h.press("ctrl+b", "H")
	x, _ := at(t, h, "🔔 3")
	h.clicked(x, 0)
	if !h.m.notesShowing() || h.m.tabHist != nil {
		t.Fatalf("the bell left the notifications %v, tab history %v", h.m.notesShowing(), h.m.tabHist)
	}
	h.press("esc", "ctrl+b", "H")
	x, _ = at(t, h, "● 2")
	h.clicked(x+1, 0)
	if h.m.mode != modeTab || h.m.tabHist != nil || h.m.focused != "c" {
		t.Fatalf("needs you left mode %v on %q", h.m.mode, h.m.focused)
	}
}

// A list that changes underneath keeps the highlight on the same closed
// tab, so Enter never reopens one A didn't pick.
func TestTabHistoryKeepsTheHighlightOnItsTab(t *testing.T) {
	h := historyHarness(t)
	h.press("j") // Plan review, x2
	newer := append([]protocol.ClosedTab{{ID: "x0", Name: "just closed", Kind: "shell", Cwd: "/tmp", At: noteAt(3, 11, 0)}}, closedList()...)
	h.server(protocol.Message{Type: protocol.TypeClosedTabs, Closed: newer})
	h.srv.take()
	h.press("enter")
	if got := h.srv.last(t, protocol.TypeReopen); got.Tab != "x2" {
		t.Fatalf("reopened %q, want x2", got.Tab)
	}
	// Its tab gone from the list (reopened elsewhere): the highlight stays
	// at the same place.
	h.press("ctrl+b", "H")
	h.server(protocol.Message{Type: protocol.TypeClosedTabs, Closed: newer})
	h.press("j", "j") // x2
	h.server(protocol.Message{Type: protocol.TypeClosedTabs, Closed: []protocol.ClosedTab{newer[0], newer[1], newer[3]}})
	if h.m.tabHist.sel != 2 {
		t.Fatalf("selected %d", h.m.tabHist.sel)
	}
}
