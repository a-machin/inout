package app

import (
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// topWindow is a w×h window with the top bar, session s0 open with others
// working, done and waiting.
func topWindow(t *testing.T, w, h int) *harness {
	t.Helper()
	hs := col1Window(t, overviewProjects, overviewTabs(6), "s0")
	hs.m.set.TopBar, hs.m.zoomed = true, false
	hs.update(windowSize(w, h))
	return hs
}

// clickTop clicks the top bar where it says text.
func (h *harness) clickTop(text string) {
	h.t.Helper()
	x := columnOf(ansi.Strip(h.view()[0]), text)
	if x < 0 {
		h.t.Fatalf("the top bar doesn't say %q:\n%s", text, h.view()[0])
	}
	h.clicked(x, 0)
}

// columnOf is the column text starts at in row, -1 for not there.
func columnOf(row, text string) int {
	i := strings.Index(row, text)
	if i < 0 {
		return -1
	}
	return ansi.StringWidth(row[:i])
}

func TestTopBarSaysWhatOpensFromAnywhere(t *testing.T) {
	h := topWindow(t, 160, 44)
	row := ansi.Strip(h.view()[0])
	for _, want := range []string{"⇄  InOut", "▦ Overview  ^b w", "◎ Catch me up  ^b y", "⌕ Search or run a command", "^⌥p", "1 working", "🔔", "^b N", "Help  ^⇧?"} {
		if !strings.Contains(row, want) {
			t.Errorf("no %q in %q", want, row)
		}
	}
	if strings.Contains(row, "waiting") {
		t.Errorf("it repeats the bottom bar: %q", row)
	}
	if ansi.StringWidth(row) > 160 {
		t.Errorf("%d wide", ansi.StringWidth(row))
	}
	bottom := ansi.Strip(h.view()[43])
	if strings.Contains(bottom, "palette") || strings.Contains(bottom, "help") || !strings.Contains(bottom, "waiting") {
		t.Errorf("bottom bar %q", bottom)
	}
	if strings.Contains(h.plain(), "InOut Term") || strings.Contains(h.plain(), "new notification") {
		t.Error("the name or the notifications show twice")
	}
}

func TestTopBarButtons(t *testing.T) {
	h := topWindow(t, 160, 44)
	h.clickTop("Overview")
	overview(h)
	if y := h.m.slotRect(h.m.shell.float).Y; y != 1 {
		t.Errorf("the overview starts at row %d", y)
	}
	h.clickTop("Catch me up")
	if _, ok := h.m.shell.float.(*catchupPage); !ok {
		t.Fatalf("float %T", h.m.shell.float)
	}
	h.clickTop("Catch me up")
	if h.m.shell.float != nil {
		t.Fatal("a second click left it open")
	}
	h.clickTop("Search")
	if !h.m.paletteUp() {
		t.Fatal("no palette")
	}
	h.clickTop("Search")
	if h.m.shell.float != nil {
		t.Fatal("a second click left the palette open")
	}
	h.clickTop("working")
	if p := overview(h); overviewFilters[h.m.overviewFilter] != "Working" || len(p.cards(h.m)) != 1 {
		t.Fatalf("filter %d, cards %v", h.m.overviewFilter, p.cards(h.m))
	}
	h.clickTop("working")
	if h.m.shell.float != nil {
		t.Fatal("a second click left it open")
	}
	h.clickTop("🔔")
	if !h.m.notesShowing() {
		t.Fatal("no notifications")
	}
	h.clickTop("🔔")
	h.clickTop("Help")
	if !h.m.helpUp() {
		t.Fatal("no help")
	}
}

// A click between buttons does nothing, and keeps what's open.
func TestTopBarBetweenButtons(t *testing.T) {
	h := topWindow(t, 160, 44)
	h.press("ctrl+b", "w")
	h.clicked(3, 0)
	overview(h)
	if h.m.mode != modeTab {
		t.Fatalf("mode %v", h.m.mode)
	}
}

func TestTopBarFits(t *testing.T) {
	for _, w := range []int{60, 80, 86, 100, 120, 140, 200, 300} {
		h := topWindow(t, w, 40)
		row := h.m.topRow(w)
		if got := ansi.StringWidth(row); got != w {
			t.Errorf("%d columns: %d wide", w, got)
		}
		plain := ansi.Strip(row)
		if strings.Contains(plain, "…") || !strings.Contains(plain, "Overview") || !strings.Contains(plain, "Search") || !strings.Contains(plain, "🔔") {
			t.Errorf("%d columns: %q", w, plain)
		}
		at := 0
		for _, b := range h.m.topButtons(w) {
			if b.x < at || b.x+b.w > w {
				t.Errorf("%d columns: %s is over another at %d", w, b.name, b.x)
			}
			at = b.x + b.w
		}
		if tw, _ := h.m.tabArea(); w >= layout.RailFrom && tw < 80 {
			t.Errorf("%d columns: the terminal has %d", w, tw)
		}
	}
}

func TestTopBarHides(t *testing.T) {
	for name, change := range map[string]func(*harness){
		"setting": func(h *harness) { h.m.set.TopBar = false },
		"short":   func(h *harness) { h.update(windowSize(160, layout.TopFrom-1)) },
		"zoomed":  func(h *harness) { h.m.zoomed = true },
	} {
		h := topWindow(t, 160, 44)
		change(h)
		if strings.Contains(h.view()[0], "Overview") {
			t.Errorf("%s: %q", name, h.view()[0])
		}
	}
}

// The terminal, its cursor and the mouse all move down with it.
func TestTopBarMovesTheTerminal(t *testing.T) {
	h := topWindow(t, 160, 44)
	x, y := h.m.tabOrigin()
	if y != 2 {
		t.Fatalf("the terminal starts at row %d", y)
	}
	if id, _, iy := h.m.BlockAt(x, y); id != BlockTerminal || iy != 0 {
		t.Fatalf("block %v row %d", id, iy)
	}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "s0", Focused: "s0", Rows: 1, Lines: map[int]string{0: "$ "}, Cursor: &protocol.Cursor{X: 2}})
	if c := h.m.cursor(); c == nil || c.Y != 2 {
		t.Fatalf("cursor %+v", c)
	}
	_, rows := h.m.tabArea()
	if y+rows+1 != h.m.shellLayout().Bar.Y {
		t.Fatalf("%d rows from %d don't end at the bar", rows, y)
	}
}

// The number on the bar is how many the overview shows after a click on it:
// no main agent or harness, as they have no card, and none that waits.
func TestTopBarCountsWhatItsClickShows(t *testing.T) {
	tabs := overviewTabs(6)
	for i := range tabs {
		tabs[i].State = "working"
	}
	tabs[1].State, tabs[1].Attention = "working", blockedTabs()[1].Attention
	tabs = append(tabs, protocol.TabInfo{ID: "har", Name: "harness", Kind: "claude", Running: true, Role: "harness", State: "working", ProjectID: "p"},
		protocol.TabInfo{ID: "sh", Name: "zsh", Kind: "shell", Running: true, State: "working", ProjectID: "p"})
	h := col1Window(t, overviewProjects, tabs, "s0")
	h.m.set.TopBar, h.m.zoomed = true, false
	h.update(windowSize(160, 50))
	n := h.m.overviewCounts()[overviewWorking]
	if all, _, _, _ := h.m.everythingCounts(); n == 0 || n >= all {
		t.Fatalf("%d with a card of %d working: the harness should be the difference", n, all)
	}
	h.clickTop(strconv.Itoa(n) + " working")
	if got := len(overview(h).cards(h.m)); got != n {
		t.Errorf("the bar says %d and the page has %d", n, got)
	}
}

// The button borrows the overview's filter: the next opening has the one
// chosen on the page again.
func TestTopBarWorkingIsForOneLook(t *testing.T) {
	h := topWindow(t, 160, 44)
	filter := func() string { return overviewFilters[h.m.overviewFilter] }
	h.clickTop("1 working")
	h.press("esc", "ctrl+b", "w")
	overview(h)
	if filter() != "All" {
		t.Errorf("opened again on %s", filter())
	}
	// Clicked with the page up, and closed by going to a session.
	h.press("f")
	chosen := filter()
	h.clickTop("1 working")
	if filter() != "Working" {
		t.Fatalf("the click shows %s", filter())
	}
	h.press("enter", "ctrl+b", "w")
	if filter() != chosen {
		t.Errorf("it was on %s, now %s", chosen, filter())
	}
	// One picked after the click stays.
	h.press("esc")
	h.clickTop("1 working")
	h.press("f")
	picked := filter()
	h.press("esc", "ctrl+b", "w")
	if filter() != picked {
		t.Errorf("picked %s, now %s", picked, filter())
	}
}

// With notifications to count and little room, keys go before a button is cut.
func TestTopBarFitsACount(t *testing.T) {
	m := busyWindow(t, 500)
	if m.notesUnread() < 100 {
		t.Fatalf("only %d unread", m.notesUnread())
	}
	for w := 50; w <= 130; w++ {
		for _, b := range m.topButtons(w) {
			if b.x+b.w > w || b.x < 0 {
				t.Errorf("%d columns: %s ends at %d", w, b.name, b.x+b.w)
			}
		}
		if row := ansi.Strip(m.topRow(w)); strings.Contains(row, "…") || !strings.Contains(row, " new") {
			t.Errorf("%d columns: %q", w, row)
		}
	}
}
