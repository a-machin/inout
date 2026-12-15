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
	// A count moves that many rows.
	h.press("4", "j")
	h.press("G")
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
// than act on the open session from a row that isn't it.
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
	// The open session went and the highlight is on another row: x closes
	// neither the one highlighted nor the one open.
	h = keysWindow(t, "c")
	tabs, projects := planned()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs[:4], Projects: projects, Project: "p"})
	if r := onRow(t, h); r.Tab == h.m.Selection().Tab {
		t.Fatalf("the highlight is on the open session, %q: nothing to tell apart", r.Tab)
	}
	h.srv.take()
	h.press("x")
	h.srv.none(t, protocol.TypeClose)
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
