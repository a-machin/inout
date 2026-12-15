package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// onRow is the row column 2's cursor is on.
func onRow(t *testing.T, h *harness) listRow {
	t.Helper()
	h.plain()
	r, ok := h.m.shell.list.row(colRows(h))
	if !ok {
		t.Fatalf("the cursor is on no row of %q", colLefts(colRows(h)))
	}
	return r
}

// cursorTo puts column 2's cursor on the first row whose text starts with
// prefix, without opening it.
func cursorTo(t *testing.T, h *harness, prefix string) {
	t.Helper()
	h.plain()
	rows := colRows(h)
	i := slices.IndexFunc(rows, func(r listRow) bool { return r.Selectable && strings.HasPrefix(r.Left, prefix) })
	if i < 0 {
		t.Fatalf("no row starts %q in %q", prefix, colLefts(rows))
	}
	h.m.shell.list.put(rows, i)
}

// rowY is where the first row whose text starts with prefix is drawn in
// the window.
func rowY(t *testing.T, h *harness, prefix string) int {
	t.Helper()
	h.plain()
	for i, r := range colRows(h) {
		if strings.HasPrefix(r.Left, prefix) {
			return i - h.m.shell.list.top + 1
		}
	}
	t.Fatalf("no row starts %q in %q", prefix, colLefts(colRows(h)))
	return 0
}

// keysWindow is planned's project with column 2 focused, on tab on.
func keysWindow(t *testing.T, on string) *harness {
	t.Helper()
	tabs, projects := planned()
	h := colWindow(t, tabs, projects, "p")
	h.m.SelectTab(on)
	h.m.Focus(BlockList)
	h.srv.take()
	return h
}

// Planned's rows: ✳ Harness, # Forum, ☐ Board, SESSIONS, 1 b, 2 c, 3 a.
func TestJKSwitchSessions(t *testing.T) {
	h := keysWindow(t, "b")
	h.press("j")
	if s := h.m.Selection(); s.Tab != "c" || onRow(t, h).Tab != "c" {
		t.Fatalf("j from b: the window is on %q, the cursor on %+v", s.Tab, onRow(t, h))
	}
	h.press("k", "k")
	if r := onRow(t, h); r.Kind != lrHeading || h.m.Selection().Tab != "b" {
		t.Fatalf("k onto SESSIONS: on %+v with %q open", r, h.m.Selection().Tab)
	}
	h.press("k")
	if r := onRow(t, h); r.Kind != lrBoard || h.m.Selection().Tab != "b" {
		t.Fatalf("k onto ☐ Board with no board: on %+v with %q open", r, h.m.Selection().Tab)
	}
	h.press("k")
	if r := onRow(t, h); r.Kind != lrForum || h.m.Selection().Tab != "f" {
		t.Fatalf("k onto # Forum: on %+v with %q open", r, h.m.Selection().Tab)
	}
	h.press("k")
	if r := onRow(t, h); r.Kind != lrHarness || h.m.Selection().Tab != "f" {
		t.Fatalf("k onto ✳ Harness: on %+v with %q open", r, h.m.Selection().Tab)
	}
	h.srv.none(t, protocol.TypeHarness)
	h.srv.none(t, protocol.TypeForum)
	wantFocus(t, h, BlockList, "j and k")
	// 2 is the second session, not a count: j then moves one row.
	h.press("2", "j")
	if s := h.m.Selection(); s.Tab != "a" {
		t.Fatalf("2 j: %q open, want a, the row after c", s.Tab)
	}
	h.press("k", "G")
	if s := h.m.Selection(); s.Tab != "a" {
		t.Fatalf("G: %q open, want a", s.Tab)
	}
}

// With no forum tab yet, landing on the row asks the server to open it.
func TestJOntoForumWithoutTab(t *testing.T) {
	tabs, projects := planned()
	for _, k := range []string{"k", "enter", "click"} {
		h := colWindow(t, tabs[1:], projects, "p")
		h.m.SelectTab("b")
		h.m.Focus(BlockList)
		cursorTo(t, h, "# Forum")
		h.srv.take()
		want := BlockTerminal
		switch k {
		case "k":
			cursorTo(t, h, "Board")
			h.press("k")
			want = BlockList
		case "enter":
			h.press("enter")
		case "click":
			h.clicked(40, rowY(t, h, "# Forum"))
		}
		if ask := h.srv.last(t, protocol.TypeForum); ask.Project != "p" {
			t.Errorf("%s on # Forum asked for %+v", k, ask)
		}
		wantFocus(t, h, want, k+" on # Forum")
	}
}

func TestBoardRowOpensItsTab(t *testing.T) {
	tabs, projects := planned()
	h := colWindow(t, append(tabs, protocol.TabInfo{ID: "bd", Kind: "board", Name: "board", ProjectID: "p"}), projects, "p")
	h.m.SelectTab("b")
	h.m.Focus(BlockList)
	cursorTo(t, h, "SESSIONS")
	h.press("k")
	if s := h.m.Selection(); s.Tab != "bd" {
		t.Fatalf("k onto ☐ Board: %q open", s.Tab)
	}
	h.press("enter")
	wantFocus(t, h, BlockTerminal, "enter on ☐ Board")
	// No board yet: enter opens nothing and focus stays.
	h = keysWindow(t, "b")
	cursorTo(t, h, "Board")
	h.press("enter")
	wantFocus(t, h, BlockList, "enter on ☐ Board with no board")
	if s := h.m.Selection(); s.Tab != "b" {
		t.Fatalf("enter on ☐ Board with no board opened %q", s.Tab)
	}
}

func TestJPastLastRowGoesToSession(t *testing.T) {
	h := keysWindow(t, "a")
	if took, _ := h.m.shell.list.Do(h.m, keys.ListDown, 1); took {
		t.Fatal("the list took j on its last row")
	}
	h.press("j")
	wantFocus(t, h, BlockSession, "j past the last row")
	h.press("k")
	wantFocus(t, h, BlockList, "k back up")

	tabs, projects := everyTabs()
	h = colWindow(t, tabs, projects, "p1")
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	h.press("G")
	last := onRow(t, h)
	h.press("j")
	wantFocus(t, h, BlockList, "j past Everything's last row")
	if r := onRow(t, h); r.Tab != last.Tab || r.Tab != "d1" {
		t.Fatalf("j past Everything's last row went from %+v to %+v", last, r)
	}
}

func TestEnter(t *testing.T) {
	h := keysWindow(t, "b")
	cursorTo(t, h, "SESSIONS")
	h.press("enter")
	if text := col2Text(h); !strings.Contains(text, "▸ SESSIONS 3") || strings.Contains(text, "1B1") {
		t.Fatalf("enter on SESSIONS didn't fold it:\n%s", text)
	}
	if r := onRow(t, h); r.Kind != lrHeading {
		t.Fatalf("folding moved the cursor to %+v", r)
	}
	h.press("enter")
	if text := col2Text(h); strings.Contains(text, "▸") || !strings.Contains(text, "1B1") {
		t.Fatalf("enter again didn't unfold it:\n%s", text)
	}
	wantFocus(t, h, BlockList, "enter on a heading")

	cursorTo(t, h, "Harness")
	h.press("enter")
	if ask := h.srv.last(t, protocol.TypeHarness); ask.Project != "p" {
		t.Fatalf("enter on ✳ Harness asked for %+v", ask)
	}
	if !h.m.harnessUp {
		t.Fatal("enter on ✳ Harness didn't drop it down")
	}

	h = keysWindow(t, "b")
	cursorTo(t, h, "1A1")
	h.press("enter")
	wantFocus(t, h, BlockTerminal, "enter on a session")
	if s := h.m.Selection(); s.Tab != "a" {
		t.Fatalf("enter on 1A1 opened %q", s.Tab)
	}

	tabs, projects := everyTabs()
	h = colWindow(t, tabs, projects, "p1")
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	cursorTo(t, h, "5K1")
	h.press("enter")
	wantFocus(t, h, BlockTerminal, "enter on an Everything row")
	if s := h.m.Selection(); s.Tab != "g1" || s.Scope != ScopeEverything {
		t.Fatalf("enter on an Everything row: %+v", s)
	}
	h.clicked(40, rowY(t, h, "5J1"))
	wantFocus(t, h, BlockTerminal, "a click on an Everything row")
	if s := h.m.Selection(); s.Tab != "w1" || s.Scope != ScopeEverything {
		t.Fatalf("a click on an Everything row: %+v", s)
	}
}

// Keys typed once the harness has dropped down go to it, not to the list
// behind it (where x would close the open session).
func TestKeysGoToTheHarnessOpened(t *testing.T) {
	h := keysWindow(t, "b")
	cursorTo(t, h, "Harness")
	h.press("enter")
	ask := h.srv.last(t, protocol.TypeHarness)
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "m"})
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "" && k.Tab != "m" {
		t.Fatalf("x went to %q, want the harness", k.Tab)
	}
	h.srv.none(t, protocol.TypeClose)
}

// With Everything picked a waiting harness's row drops that harness down,
// whichever project the window is in; landing on it doesn't.
func TestEnterOnWaitingHarness(t *testing.T) {
	for _, c := range []struct{ row, project string }{{"Harness · Three", "p3"}, {"Harness · Top level", ""}} {
		for _, how := range []string{"enter", "click"} {
			tabs, projects := harnessTabs()
			h := colWindow(t, tabs, projects, "p1")
			h.m.SelectTab("s1")
			h.m.SelectEverything()
			h.m.Focus(BlockList)
			h.srv.take()
			cursorTo(t, h, "WAITING")
			h.press("j")
			h.press("j")
			if r := onRow(t, h); r.Tab != "mn" {
				t.Fatalf("j j from WAITING is on %+v", r)
			}
			h.srv.none(t, protocol.TypeHarness)
			h.srv.none(t, protocol.TypeShow)
			if how == "enter" {
				cursorTo(t, h, c.row)
				h.press("enter")
			} else {
				h.clicked(40, rowY(t, h, c.row))
			}
			if ask := h.srv.last(t, protocol.TypeHarness); ask.Project != c.project {
				t.Errorf("%s on %s asked for %+v", how, c.row, ask)
			}
			if !h.m.harnessUp {
				t.Errorf("%s on %s dropped nothing down", how, c.row)
			}
			if s := h.m.Selection(); s.Scope != ScopeEverything || s.Project != "p1" || s.Tab != "s1" {
				t.Errorf("%s on %s moved the window: %+v", how, c.row, s)
			}
		}
	}
}

func TestSpaceZaFold(t *testing.T) {
	h := keysWindow(t, "b")
	cursorTo(t, h, "SESSIONS")
	folded := func() bool { return strings.Contains(col2Text(h), "▸ SESSIONS") }
	for _, ks := range [][]string{{"space"}, {"z", "a"}} {
		h.press(ks...)
		if !folded() {
			t.Fatalf("%v didn't fold", ks)
		}
		h.press(ks...)
		if folded() {
			t.Fatalf("%v didn't unfold", ks)
		}
	}
	cursorTo(t, h, "1B1")
	h.srv.take()
	h.press("space", "z", "a")
	if folded() || h.m.Selection().Tab != "b" || h.m.notice != "" || len(h.srv.take()) != 0 {
		t.Fatalf("folding on a session row did something: notice %q\n%s", h.m.notice, col2Text(h))
	}
	wantFocus(t, h, BlockList, "space on a session row")
}

// Folded rows are out of reach of the keys: a number opens nothing, and
// focus arriving goes to ✳ Harness as there's no session to be on.
func TestFoldedRowsOutOfReach(t *testing.T) {
	h := keysWindow(t, "b")
	cursorTo(t, h, "SESSIONS")
	h.press("enter", "3")
	if s := h.m.Selection(); s.Tab != "b" {
		t.Fatalf("3 opened %q from under a folded heading", s.Tab)
	}
	h.m.Focus(BlockTerminal)
	h.m.Focus(BlockList)
	if r := onRow(t, h); r.Kind != lrHarness {
		t.Fatalf("focus landed on %+v", r)
	}
}

func TestNumberKeys(t *testing.T) {
	h := keysWindow(t, "b")
	h.press("3")
	if s := h.m.Selection(); s.Tab != "a" || onRow(t, h).Tab != "a" {
		t.Fatalf("3 opened %q with the cursor on %+v", s.Tab, onRow(t, h))
	}
	wantFocus(t, h, BlockList, "3")
	h.press("9")
	if s := h.m.Selection(); s.Tab != "a" {
		t.Fatalf("9 with three sessions opened %q", s.Tab)
	}
	// Everything's rows have no numbers.
	h.m.SelectEverything()
	h.press("1")
	if s := h.m.Selection(); s.Tab != "a" {
		t.Fatalf("1 with Everything picked opened %q", s.Tab)
	}
}

func TestFocusedLandsOnOpenSession(t *testing.T) {
	h := keysWindow(t, "c")
	if r := onRow(t, h); r.Tab != "c" {
		t.Errorf("with c open focus lands on %+v", r)
	}
	h = keysWindow(t, "f")
	if r := onRow(t, h); r.Kind != lrForum {
		t.Errorf("with the forum open focus lands on %+v", r)
	}
	// Nothing listed is open: the first session, else ✳ Harness.
	tabs, projects := planned()
	tabs = append(tabs, protocol.TabInfo{ID: "loose", Name: "zsh", Kind: "shell"})
	h = colWindow(t, tabs, projects, "p")
	h.m.focused = "loose"
	h.m.Focus(BlockList)
	if r := onRow(t, h); r.Tab != "b" {
		t.Errorf("with nothing of the project's open focus lands on %+v", r)
	}
	h = colWindow(t, []protocol.TabInfo{tabs[0], tabs[1], tabs[5]}, projects, "p")
	h.m.focused = "loose"
	h.m.Focus(BlockList)
	if r := onRow(t, h); r.Kind != lrHarness {
		t.Errorf("with no sessions focus lands on %+v", r)
	}
}

func TestCursorSurvivesTabsChange(t *testing.T) {
	tabs, projects := planned()
	without := func(id string) []protocol.TabInfo {
		return slices.DeleteFunc(slices.Clone(tabs), func(t protocol.TabInfo) bool { return t.ID == id })
	}
	h := keysWindow(t, "b")
	// 1 b, 2 c, 3 a: c goes, so the cursor is on what took its place.
	h.press("j")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: without("c"), Projects: projects, Project: "p"})
	if r := onRow(t, h); r.Tab != "a" {
		t.Fatalf("with its row gone the cursor is on %+v, want a, now in its place", r)
	}
	now := h.m.Selection()
	h.plain()
	if h.m.Selection() != now {
		t.Fatal("drawing moved the selection")
	}
	h.press("k")
	if s := h.m.Selection(); s.Tab != "b" {
		t.Fatalf("k then opened %q, want b", s.Tab)
	}
	// The last row goes: the new last row has it.
	h = keysWindow(t, "a")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: without("a"), Projects: projects, Project: "p"})
	if r := onRow(t, h); r.Tab != "c" {
		t.Fatalf("with the last row gone the cursor is on %+v, want c", r)
	}
	// Rows come above it: it stays on its own.
	h = keysWindow(t, "a")
	more := append(slices.Clone(tabs), protocol.TabInfo{ID: "n", Key: "1N1", Title: "New", Kind: "claude", ProjectID: "p", State: "working"})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: more, Projects: projects, Project: "p"})
	if r := onRow(t, h); r.Tab != "a" {
		t.Fatalf("a row above moved the cursor to %+v", r)
	}
}

func TestMouse(t *testing.T) {
	h := keysWindow(t, "b")
	h.m.Focus(BlockTerminal)
	h.clicked(40, rowY(t, h, "1C1"))
	if s := h.m.Selection(); s.Tab != "c" {
		t.Fatalf("a click on 1C1 opened %q", s.Tab)
	}
	wantFocus(t, h, BlockTerminal, "a click on a session")

	h.clicked(40, rowY(t, h, "SESSIONS"))
	if !strings.Contains(col2Text(h), "▸ SESSIONS") {
		t.Fatalf("a click on SESSIONS didn't fold it:\n%s", col2Text(h))
	}
	wantFocus(t, h, BlockList, "a click on a heading")
	h.clicked(40, rowY(t, h, "SESSIONS"))

	// Text isn't for clicking, and neither is the space under the rows.
	for _, y := range []int{1, len(colRows(h)) + 3} {
		h.clicked(40, y)
		if s := h.m.Selection(); s.Tab != "c" {
			t.Fatalf("a click on row %d opened %q", y, s.Tab)
		}
	}

	// Dragging a session: started once the mouse moves, with its tab.
	y := rowY(t, h, "1A1")
	h.update(click(40, y))
	if h.m.shell.dragged != nil {
		t.Fatal("a press alone started a drag")
	}
	h.update(drag(30, y))
	if d := h.m.shell.dragged; d == nil || *d != (Drag{From: BlockList, Tab: "a"}) {
		t.Fatalf("dragging 1A1 started %+v", d)
	}
	h.update(release(30, y))
	// Nothing else can be dragged, nor a session after its release.
	for _, row := range []string{"SESSIONS", "# Forum", "Harness"} {
		y := rowY(t, h, row)
		h.update(click(40, y))
		h.update(drag(30, y))
		if h.m.shell.dragged != nil {
			t.Fatalf("dragging %s started %+v", row, h.m.shell.dragged)
		}
		h.update(release(30, y))
	}
}

func TestListWheel(t *testing.T) {
	h := decisionsWindow(t, busySessions(), "1A1")
	h.m.Focus(BlockList)
	l := h.m.shell.list
	h.plain()
	was := l.cursor
	for range 2 {
		h.update(tea.MouseWheelMsg{X: 40, Y: 10, Button: tea.MouseWheelDown})
		h.plain()
	}
	if l.top != 2*wheelLines && l.top != len(colRows(h))-36 {
		t.Fatalf("two notches scrolled to %d", l.top)
	}
	if l.cursor != was || h.m.Selection().Tab != "1A1" {
		t.Fatalf("the wheel moved the cursor from %d to %d", was, l.cursor)
	}
	wantFocus(t, h, BlockList, "the wheel")
	// A click opens the row under the mouse, scrolled as it is.
	h.clicked(40, 20)
	want := colRows(h)[l.top+19].Tab
	if s := h.m.Selection(); s.Tab != want || want == "" {
		t.Fatalf("a click on a scrolled list opened %q, want %q", s.Tab, want)
	}
}

func TestHints(t *testing.T) {
	var got []string
	for _, hint := range newListBlock().Hints(keysWindow(t, "b").m) {
		got = append(got, hint.Key+" "+hint.Label)
	}
	want := "[j/k switch ⏎ open r rename m move x close esc back]"
	if fmt.Sprint(got) != want {
		t.Errorf("hints %v, want %s", got, want)
	}
}

// r, m and x are for sessions: on any other row they do nothing, rather
// than act on the open session from a row that isn't it. (x acts on any
// session row now: TestXOnSessionRow.)
func TestSessionKeysOnlyOnSessions(t *testing.T) {
	for _, row := range []string{"Harness", "# Forum", "Board", "SESSIONS"} {
		h := keysWindow(t, "b")
		cursorTo(t, h, row)
		for _, k := range []string{"r", "m", "x"} {
			h.press(k)
			if sent := h.srv.take(); h.m.mode != modeTab || len(sent) != 0 {
				t.Errorf("%s on %s: mode %v, sent %+v", k, row, h.m.mode, sent)
				h.m.mode = modeTab
			}
		}
	}
	h := colWindow(t, topTabs(), nil, "")
	h.m.SelectTab("l1")
	h.m.Focus(BlockList)
	cursorTo(t, h, `\ Floating space`)
	h.srv.take()
	h.press("x", "r", "m")
	if sent := h.srv.take(); h.m.mode != modeTab || len(sent) != 0 {
		t.Errorf("x r m on Floating space: mode %v, sent %+v", h.m.mode, sent)
	}
	// On the open session they do what they did.
	h = keysWindow(t, "b")
	h.press("x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "b" {
		t.Errorf("x on b closed %+v", c)
	}
	h = keysWindow(t, "b")
	h.press("r")
	if h.m.mode != modeRename {
		t.Errorf("r on b: mode %v", h.m.mode)
	}
}

// Enter on the Floating space row goes to the top harness with its
// floating space up, whatever was open.
func TestEnterOnFloatingSpace(t *testing.T) {
	h := colWindow(t, topTabs(), nil, "")
	h.m.SelectTab("l1")
	h.m.Focus(BlockList)
	h.srv.take()
	h.press("G")
	if r := onRow(t, h); r.Left != `\ Floating space` || h.m.Selection().Tab != "l1" || h.m.floatShown {
		t.Fatalf("G is on %+v with %q open", r, h.m.Selection().Tab)
	}
	h.press("enter")
	if !h.m.floatShown || h.m.shownFloat() != "fs" {
		t.Fatalf("enter on Floating space shows %q", h.m.shownFloat())
	}
	wantFocus(t, h, BlockTerminal, "enter on Floating space")
	h.srv.none(t, protocol.TypeNew)
}

// wheelDown is n notches down over column 2, drawn after each as a window
// does.
func wheelDown(h *harness, n int) {
	for range n {
		h.update(tea.MouseWheelMsg{X: 40, Y: 10, Button: tea.MouseWheelDown})
		h.plain()
	}
}

// longWindow is Decisions revamp with 48 sessions: room to scroll by more
// than four notches of the wheel.
func longWindow(t *testing.T, on string) *harness {
	t.Helper()
	tabs := busySessions()
	for i := range 16 {
		extra := tabs[len(tabs)-1]
		extra.ID = fmt.Sprint("7M", i)
		extra.Key = extra.ID
		tabs = append(tabs, extra)
	}
	return decisionsWindow(t, tabs, on)
}

// The wheel scrolls from the top of the list too, where the cursor is on
// the first row it can be on and the summary is kept in sight.
func TestWheelFromTheTop(t *testing.T) {
	h := longWindow(t, "1A1")
	l := h.m.shell.list
	h.m.Focus(BlockList)
	h.press("g", "g")
	h.plain()
	was := l.cursor
	wheelDown(h, 1)
	if l.top != wheelLines {
		t.Fatalf("one notch from gg scrolled to %d, want %d", l.top, wheelLines)
	}
	wheelDown(h, 3)
	if l.top != 4*wheelLines || l.cursor != was {
		t.Fatalf("four notches from gg: top %d, cursor %d (was %d), want top %d", l.top, l.cursor, was, 4*wheelLines)
	}
	// The cursor moving brings the list back to it.
	h.press("j")
	h.plain()
	if l.cursor < l.top || l.cursor >= l.top+36 {
		t.Fatalf("j left the cursor on row %d with the list at %d", l.cursor, l.top)
	}

	// Without focus, the main agent open: its row is the first too.
	h = longWindow(t, "m")
	h.plain()
	wheelDown(h, 4)
	if l := h.m.shell.list; l.top != 4*wheelLines {
		t.Fatalf("four notches without focus scrolled to %d, want %d", l.top, 4*wheelLines)
	}
	wantFocus(t, h, BlockTerminal, "the wheel")
}

// harnessDown answers the harness message the window waits on with tab, as the
// server does once it's ready, and forgets what was sent.
func harnessDown(t *testing.T, h *harness, tab string) {
	t.Helper()
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: h.m.harnessAsk, Tab: tab})
	if h.m.shownHarness() != tab {
		t.Fatalf("%q is down, want %q", h.m.shownHarness(), tab)
	}
	h.srv.take()
}

// Enter on another project's waiting harness with one down swaps to it,
// whether or not the first one's answer has come.
func TestEnterOnSecondWaitingHarness(t *testing.T) {
	for _, answered := range []bool{true, false} {
		tabs, projects := harnessTabs()
		tabs[2].State = "needs_you" // p2's main agent waits too
		h := colWindow(t, tabs, projects, "p1")
		h.m.SelectTab("s1")
		h.m.SelectEverything()
		h.m.Focus(BlockList)
		h.srv.take()
		cursorTo(t, h, "Harness · Three")
		h.press("enter")
		if answered {
			harnessDown(t, h, "mn")
		} else {
			h.srv.take()
		}
		h.press("ctrl+shift+b")
		wantFocus(t, h, BlockList, "ctrl+shift+b")
		cursorTo(t, h, "Harness · Two")
		h.press("enter")
		if ask := h.srv.last(t, protocol.TypeHarness); ask.Project != "p2" {
			t.Fatalf("enter on Two's harness asked for %+v", ask)
		}
		wantFocus(t, h, BlockTerminal, "enter on Two's harness")
		harnessDown(t, h, "md")
		if s := h.m.Selection(); s.Scope != ScopeEverything || s.Project != "p1" || s.Tab != "s1" {
			t.Errorf("swapping harnesses moved the window: %+v", s)
		}
	}
}

// Enter on the row of the harness that is down keeps it down and gives it
// the keys; nothing is asked for again.
func TestEnterOnHarnessAlreadyDown(t *testing.T) {
	h := keysWindow(t, "b")
	cursorTo(t, h, "Harness")
	h.press("enter")
	harnessDown(t, h, "m")
	h.press("ctrl+shift+b")
	cursorTo(t, h, "Harness")
	h.press("enter")
	if h.m.shownHarness() != "m" {
		t.Fatalf("enter on ✳ Harness with it down put it away (%q is down)", h.m.shownHarness())
	}
	wantFocus(t, h, BlockTerminal, "enter on ✳ Harness with it down")
	h.srv.none(t, protocol.TypeHarness)
}

// Everything picked and focused before anything is drawn starts at its
// top, however far the project's list was scrolled.
func TestFocusOnAnotherListStartsAtTheTop(t *testing.T) {
	h := decisionsWindow(t, busySessions(), "1A1")
	h.plain()
	wheelDown(h, 1)
	l := h.m.shell.list
	if l.top == 0 {
		t.Fatal("the project's list didn't scroll")
	}
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	h.plain()
	if rows, height := len(colRows(h)), 36; rows <= height {
		t.Fatalf("%d rows fit: nothing to see scrolled", rows)
	}
	if l.top != 0 {
		t.Fatalf("Everything opened scrolled to %d", l.top)
	}
}

// Rows arriving in an empty list put the cursor on the first of them.
func TestFirstRowsAfterNone(t *testing.T) {
	tabs := topTabs()
	h := colWindow(t, tabs[:1], nil, "")
	h.m.Focus(BlockList)
	h.plain()
	if rows := colRows(h); len(rows) != 0 {
		t.Fatalf("rows before any: %q", colLefts(rows))
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	if r := onRow(t, h); r.Tab != "l2" {
		t.Fatalf("the cursor is on %+v, want the first row", r)
	}
}

// x acts on the row the cursor is on, whichever tab is open.
func TestXOnSessionRow(t *testing.T) {
	tabs, projects := planned()
	for i := range tabs {
		tabs[i].Running = tabs[i].ID != "a" // a is done and its program has ended
	}
	win := func(on string) *harness {
		h := colWindow(t, tabs, projects, "p")
		h.m.SelectTab(on)
		h.m.Focus(BlockList)
		h.srv.take()
		return h
	}
	// A running session asks first, the open one and another alike.
	for _, row := range []struct{ prefix, tab string }{{"1B1", "b"}, {"1C1", "c"}} {
		h := win("b")
		cursorTo(t, h, row.prefix)
		h.press("x")
		if h.m.mode != modeConfirm || h.m.confirm == nil || !strings.Contains(h.m.confirm.title, row.tab) {
			t.Fatalf("x on %q: mode %v, confirm %+v", row.prefix, h.m.mode, h.m.confirm)
		}
		h.srv.none(t, protocol.TypeClose)
		h.arm()
		h.press("y")
		if c := h.srv.last(t, protocol.TypeClose); c.Tab != row.tab {
			t.Errorf("y closed %q, want %q", c.Tab, row.tab)
		}
	}
	// A done one closes at once, with another tab open.
	h := win("b")
	cursorTo(t, h, "1A1")
	h.press("x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "a" || h.m.mode != modeTab {
		t.Errorf("x on a done session closed %q in mode %v", c.Tab, h.m.mode)
	}
	// Nothing on the Harness, Forum, Board or a heading.
	for _, row := range []string{"Harness", "# Forum", "Board", "SESSIONS"} {
		h := win("b")
		cursorTo(t, h, row)
		h.press("x")
		if sent := h.srv.take(); h.m.mode != modeTab || len(sent) != 0 {
			t.Errorf("x on %s: mode %v, sent %+v", row, h.m.mode, sent)
		}
	}
	// With Everything picked, a session of another project asks too.
	every, everyProjects := everyTabs()
	h = colWindow(t, every, everyProjects, "")
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	var other string
	for _, r := range colRows(h) {
		if t0, ok := h.m.tabInfo(r.Tab); ok && r.Kind == lrSession && t0.ProjectID != h.m.project {
			other = r.Tab
			break
		}
	}
	if other == "" {
		t.Fatal("no session of another project in Everything")
	}
	h.m.shell.list.put(colRows(h), slices.IndexFunc(colRows(h), func(r listRow) bool { return r.Tab == other }))
	h.srv.take()
	h.press("x")
	closed := h.srv.take()
	if h.m.mode != modeConfirm && (len(closed) != 1 || closed[0].Tab != other) {
		t.Errorf("x on %q in Everything: mode %v, sent %+v", other, h.m.mode, closed)
	}
}

// With 1E's Session block, x goes to its AskClose. The block's field is its
// own type here, so the lookup is tested on stand-ins.
type askCloseFake struct{ asked []string }

func (f *askCloseFake) AskClose(m *Model, tab string) tea.Cmd {
	f.asked = append(f.asked, tab)
	return nil
}

type openRecordFake struct{ opened []string }

func (f *openRecordFake) OpenRecord(tab string) tea.Cmd { f.opened = append(f.opened, tab); return nil }

type openRecordBareFake struct{ opened []string }

func (f *openRecordBareFake) OpenRecord(tab string) { f.opened = append(f.opened, tab) }

func TestAskCloseLookup(t *testing.T) {
	f := &askCloseFake{}
	ask, ok := askCloseOf(f)
	if !ok {
		t.Fatal("a value with AskClose wasn't found")
	}
	ask(nil, "b")
	if len(f.asked) != 1 || f.asked[0] != "b" {
		t.Errorf("AskClose got %v", f.asked)
	}
	if _, ok := askCloseOf(newSessionBlock()); ok {
		t.Error("the Session block has no AskClose yet, but one was found")
	}
	if _, ok := askCloseOf(nil); ok {
		t.Error("nil has an AskClose")
	}
}

func TestOpenRecordLookup(t *testing.T) {
	f := &openRecordFake{}
	open, ok := openRecordOf(f)
	if !ok {
		t.Fatal("OpenRecord with a Cmd wasn't found")
	}
	open("b")
	b := &openRecordBareFake{}
	open2, ok := openRecordOf(b)
	if !ok {
		t.Fatal("OpenRecord without a Cmd wasn't found")
	}
	open2("c")
	if fmt.Sprint(f.opened, b.opened) != "[b] [c]" {
		t.Errorf("OpenRecord got %v and %v", f.opened, b.opened)
	}
	if _, ok := openRecordOf(struct{}{}); ok {
		t.Error("a value with no OpenRecord was found")
	}
}

// o and the keys the window handles itself aren't taken by column 2; o is
// taken only once *Model has OpenRecord.
func TestListLeavesOAndSearchAndArchive(t *testing.T) {
	h := keysWindow(t, "b")
	for _, a := range []keys.Action{keys.Archive, keys.Search, keys.Record} {
		if _, ok := openRecordOf(h.m); ok && a == keys.Record {
			continue
		}
		if took, cmd := h.m.shell.list.Do(h.m, a, 0); took || cmd != nil {
			t.Errorf("%s on a session row: took %v, cmd %v", a, took, cmd != nil)
		}
	}
}

// After the wheel scrolls the cursor's row off screen, x shows it again.
func TestXScrollsRowIntoView(t *testing.T) {
	h := decisionsWindow(t, busySessions(), "1A1")
	h.m.Focus(BlockList)
	l := h.m.shell.list
	h.press("G")
	h.plain()
	for range 6 {
		h.update(tea.MouseWheelMsg{X: 40, Y: 10, Button: tea.MouseWheelUp})
		h.plain()
	}
	row := l.cursor
	if row >= l.top && row < l.top+36 {
		t.Fatalf("the wheel left the cursor's row %d in view (top %d)", row, l.top)
	}
	h.press("x")
	h.plain()
	if row < l.top || row >= l.top+36 {
		t.Errorf("after x the cursor's row %d is off screen (top %d)", row, l.top)
	}
}
