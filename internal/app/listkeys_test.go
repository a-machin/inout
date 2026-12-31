package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/wheelstep"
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

// Planned's rows: ✳ Harness, ✎ Notes, # Forum, ☐ Board, SESSIONS, 1 b, 2 c, 3 a.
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
	h.srv.take()
	h.press("k")
	if r := onRow(t, h); r.Kind != lrBoard || h.m.Selection().Tab != "b" {
		t.Fatalf("k onto ☐ Board with none open: on %+v with %q open", r, h.m.Selection().Tab)
	}
	if ask := h.srv.last(t, protocol.TypeBoard); ask.Project != "p" {
		t.Fatalf("k onto ☐ Board asked for %+v", ask)
	}
	h.press("k")
	if r := onRow(t, h); r.Kind != lrForum || h.m.Selection().Tab != "f" {
		t.Fatalf("k onto # Forum: on %+v with %q open", r, h.m.Selection().Tab)
	}
	h.press("k")
	if r := onRow(t, h); r.Kind != lrNotes || h.m.Selection().Tab != "f" {
		t.Fatalf("k onto ✎ Notes with none open: on %+v with %q open", r, h.m.Selection().Tab)
	}
	if ask := h.srv.last(t, protocol.TypeNotes); ask.Project != "p" {
		t.Fatalf("k onto ✎ Notes asked for %+v", ask)
	}
	h.press("k")
	if r := onRow(t, h); r.Kind != lrHarness || h.m.Selection().Tab != "m" {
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
	cursorTo(t, h, "# Forum")
	h.press("j")
	if s := h.m.Selection(); s.Tab != "bd" {
		t.Fatalf("j onto ☐ Board: %q open", s.Tab)
	}
	h.press("enter")
	wantFocus(t, h, BlockTerminal, "enter on ☐ Board")
}

// With no board tab yet, landing on the row asks the server to open it, and
// enter and a click then focus the terminal.
func TestJOntoBoardWithoutTab(t *testing.T) {
	tabs, projects := planned()
	for _, k := range []string{"j", "enter", "click"} {
		h := colWindow(t, tabs[1:], projects, "p")
		h.m.SelectTab("b")
		h.m.Focus(BlockList)
		cursorTo(t, h, "Board")
		h.srv.take()
		want := BlockTerminal
		switch k {
		case "j":
			cursorTo(t, h, "# Forum")
			h.srv.take()
			h.press("j")
			want = BlockList
		case "enter":
			h.press("enter")
		case "click":
			h.clicked(40, rowY(t, h, "Board"))
		}
		if ask := h.srv.last(t, protocol.TypeBoard); ask.Project != "p" {
			t.Errorf("%s on Board asked for %+v", k, ask)
		}
		wantFocus(t, h, want, k+" on Board")
	}
}

// ctrl+b 1-9 count the session rows, not the board, with a board tab open.
func TestBoardTabLeavesCtrlBNumbers(t *testing.T) {
	tabs, projects := planned()
	h := colWindow(t, append(tabs, protocol.TabInfo{ID: "bd", Kind: "board", Name: "board", ProjectID: "p"}), projects, "p")
	h.m.SelectTab("b")
	rows := colRows(h)
	for _, r := range rows {
		if r.Kind != lrSession || r.Num == 0 {
			continue
		}
		h.press("ctrl+b", strconv.Itoa(r.Num))
		if got := h.m.Selection().Tab; got != r.Tab {
			t.Errorf("ctrl+b %d opened %q, the row numbered %d is %q", r.Num, got, r.Num, r.Tab)
		}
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
	if text := col2Text(h); !strings.Contains(text, "▸ SESSIONS 3") || strings.Contains(text, "1 1B1") {
		t.Fatalf("enter on SESSIONS didn't fold it:\n%s", text)
	}
	if r := onRow(t, h); r.Kind != lrHeading {
		t.Fatalf("folding moved the cursor to %+v", r)
	}
	h.press("enter")
	if text := col2Text(h); strings.Contains(text, "▸") || !strings.Contains(text, "1 1B1") {
		t.Fatalf("enter again didn't unfold it:\n%s", text)
	}
	wantFocus(t, h, BlockList, "enter on a heading")

	cursorTo(t, h, "Project harness")
	h.press("enter")
	if s := h.m.Selection(); s.Tab != "m" || h.m.OpenFloatNow() != nil {
		t.Fatalf("enter on ✳ Harness is on %q with %v up, want m alone", s.Tab, h.m.OpenFloatNow())
	}
	wantFocus(t, h, BlockTerminal, "enter on ✳ Harness")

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

// Keys typed once the harness has opened go to it, not to the list
// behind it (where x would close the open session).
func TestKeysGoToTheHarnessOpened(t *testing.T) {
	h := keysWindow(t, "b")
	cursorTo(t, h, "Project harness")
	h.press("enter")
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "" && k.Tab != "m" {
		t.Fatalf("x went to %q, want the harness", k.Tab)
	}
	h.srv.none(t, protocol.TypeClose)
}

// With Everything picked a waiting harness's row goes to that harness in the
// main area and has column 2 list its project, whichever the window is in.
func TestEnterOnWaitingHarness(t *testing.T) {
	for _, c := range []struct{ row, project, tab string }{{"Project harness · Three", "p3", "mn"}, {"Main harness", "", "h"}} {
		for _, how := range []string{"enter", "click"} {
			tabs, projects := harnessTabs()
			h := colWindow(t, tabs, projects, "p1")
			h.m.SelectTab("s1")
			h.m.SelectEverything()
			h.m.Focus(BlockList)
			h.srv.take()
			if how == "enter" {
				cursorTo(t, h, c.row)
				h.press("enter")
			} else {
				h.clicked(40, rowY(t, h, c.row))
			}
			asks := 0
			for _, m := range h.srv.take() {
				if m.Type == protocol.TypeHarness {
					answerHarness(h, m, "h")
					asks++
				}
			}
			if main := c.project == ""; main != (asks > 0) {
				t.Errorf("%s on %s asked for %d harnesses", how, c.row, asks)
			}
			if s := h.m.Selection(); s.Scope != ScopeProject || s.Tab != c.tab || h.m.OpenFloatNow() != nil {
				t.Errorf("%s on %s: %+v with %v up, want %s alone", how, c.row, s, h.m.OpenFloatNow(), c.tab)
			}
			wantKeysTo(t, h, c.tab, how+" on "+c.row)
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
	for _, ks := range [][]string{{"space"}, {"z", "a"}} {
		h.press(ks...)
		if _, peeking := h.m.shell.float.(*peekFloat); !peeking || folded() || h.m.Selection().Tab != "b" {
			t.Fatalf("%v on a session row should peek it: notice %q\n%s", ks, h.m.notice, col2Text(h))
		}
		h.press("esc")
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
		h.m.CloseFloat() // the project's name opens its settings
		if s := h.m.Selection(); s.Tab != "c" {
			t.Fatalf("a click on row %d opened %q", y, s.Tab)
		}
	}

	// Dragging a session: started once the mouse leaves its row, with its tab.
	y := rowY(t, h, "1A1")
	h.update(click(40, y))
	if h.m.shell.dragged != nil {
		t.Fatal("a press alone started a drag")
	}
	h.update(drag(30, y+1))
	if d := h.m.shell.dragged; d == nil || *d != (Drag{From: BlockList, Tab: "a"}) {
		t.Fatalf("dragging 1A1 started %+v", d)
	}
	h.update(release(30, y+1))
	// Nothing else can be dragged to a project, nor a session after its release.
	for _, row := range []string{"SESSIONS", "# Forum", "Project harness"} {
		y := rowY(t, h, row)
		h.update(click(40, y))
		h.update(drag(30, y+1))
		if h.m.shell.dragged != nil {
			t.Fatalf("dragging %s started %+v", row, h.m.shell.dragged)
		}
		h.update(release(30, y+1))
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
	if l.top != 2*wheelstep.Lines() && l.top != len(colRows(h))-listHeight(h) {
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
	want := "[⏎ open o record space peek x close r rename m to project j/k move esc back]"
	if fmt.Sprint(got) != want {
		t.Errorf("hints %v, want %s", got, want)
	}
}

// With vim off only the arrows move, so that's what the hints say.
func TestHintsVimOff(t *testing.T) {
	h := moveWindow(t, "5K1")
	h.m.set.Vim = false
	if got := hintLine(h.m.barHints()); !strings.Contains(got, "↑/↓ move") || strings.Contains(got, "j/k") {
		t.Errorf("column 2's hints are %q", got)
	}
	h.press("m")
	for _, hint := range h.m.barHints() {
		if strings.Contains(hint.Key, "j") {
			t.Errorf("the picker's hint %+v, where j types", hint)
		}
	}
}

// r, m and x are for sessions: on any other row they do nothing, rather
// than act on the open session from a row that isn't it. (x acts on any
// session row now: TestXOnSessionRow.)
func TestSessionKeysOnlyOnSessions(t *testing.T) {
	for _, row := range []string{"Project harness", "# Forum", "Board", "SESSIONS"} {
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
	cursorTo(t, h, globalFloatRow)
	h.srv.take()
	h.press("x", "r", "m")
	if sent := h.srv.take(); h.m.mode != modeTab || len(sent) != 0 {
		t.Errorf("x r m on Global float: mode %v, sent %+v", h.m.mode, sent)
	}
	// On a session x asks or closes; r and m are TestListRename and TestMovePicker.
	h = keysWindow(t, "b")
	h.press("x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "b" {
		t.Errorf("x on b closed %+v", c)
	}
}

// Enter on the Global float row opens the global float over whatever is open,
// with the keys.
func TestEnterOnFloatingSpace(t *testing.T) {
	h := colWindow(t, topTabs(), nil, "")
	h.m.SelectTab("l1")
	h.m.Focus(BlockList)
	h.srv.take()
	h.press("G")
	if r := onRow(t, h); r.Left != globalFloatRow || h.m.Selection().Tab != "l1" || shellUp(h) {
		t.Fatalf("G is on %+v with %q open", r, h.m.Selection().Tab)
	}
	h.press("enter")
	wantScope(t, h, "enter on Global float", GlobalFloat, "harness")
	if h.m.Selection().Tab != "l1" {
		t.Fatalf("enter on Global float went to %q", h.m.Selection().Tab)
	}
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

// longWindow is Decisions revamp with 52 sessions: room to scroll by more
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
	if l.top != wheelstep.Lines() {
		t.Fatalf("one notch from gg scrolled to %d, want %d", l.top, wheelstep.Lines())
	}
	wheelDown(h, 3)
	if l.top != 4*wheelstep.Lines() || l.cursor != was {
		t.Fatalf("four notches from gg: top %d, cursor %d (was %d), want top %d", l.top, l.cursor, was, 4*wheelstep.Lines())
	}
	// The cursor moving brings the list back to it.
	h.press("j")
	h.plain()
	if l.cursor < l.top || l.cursor >= l.top+listHeight(h) {
		t.Fatalf("j left the cursor on row %d with the list at %d", l.cursor, l.top)
	}

	// Without focus, the main agent open: its row is the first too.
	h = longWindow(t, "m")
	h.plain()
	wheelDown(h, 4)
	if l := h.m.shell.list; l.top != 4*wheelstep.Lines() {
		t.Fatalf("four notches without focus scrolled to %d, want %d", l.top, 4*wheelstep.Lines())
	}
	wantFocus(t, h, BlockTerminal, "the wheel")
}

// wantKeysTo fails unless the keys go to tab's program, in a float or not,
// and x and r to it rather than to the list.
func wantKeysTo(t *testing.T, h *harness, tab, after string) {
	t.Helper()
	h.srv.take()
	h.press("x", "r")
	sent := h.srv.take()
	if got := keysTo(sent); len(sent) != 2 || len(got) != 2 || got[0] != tab || got[1] != tab {
		t.Fatalf("after %s x r sent %+v, want both to %s", after, sent, tab)
	}
	if h.m.mode != modeTab {
		t.Fatalf("after %s x r went to mode %v", after, h.m.mode)
	}
	wantNotTyped(t, h, after)
}

// Enter on the row of the harness that's open gives it the keys, and asks for
// nothing.
func TestEnterOnHarnessAlreadyOpen(t *testing.T) {
	h := keysWindow(t, "b")
	cursorTo(t, h, "Project harness")
	h.press("enter", "ctrl+shift+b")
	wantFocus(t, h, BlockList, "ctrl+shift+b")
	if r := onRow(t, h); r.Kind != lrHarness {
		t.Fatalf("column 2's cursor is on %+v, want the harness that's open", r)
	}
	h.srv.take()
	h.press("enter")
	h.srv.none(t, protocol.TypeHarness)
	wantKeysTo(t, h, "m", "enter on ✳ Harness again")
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
	height := listHeight(h)
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	h.plain()
	if rows := len(colRows(h)); rows <= height {
		t.Fatalf("%d rows fit: nothing to see scrolled", rows)
	}
	if l.top != 0 {
		t.Fatalf("Everything opened scrolled to %d", l.top)
	}
}

// Rows arriving in a list with none to select put the cursor on the first.
func TestFirstRowsAfterNone(t *testing.T) {
	tabs := topTabs()[:2]
	h := colWindow(t, tabs, nil, "")
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	h.plain()
	if rows := colRows(h); slices.ContainsFunc(rows, func(r listRow) bool { return r.Selectable }) {
		t.Fatalf("rows before any: %q", colLefts(rows))
	}
	tabs[1].Look = "look"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	if r := onRow(t, h); r.Left != "NEEDS YOU" {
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
	// A running session that's open asks in the Session block, by name.
	h := win("b")
	cursorTo(t, h, "1B1")
	h.press("x")
	if h.m.FocusedBlock() != BlockSession || h.m.mode != modeTab || !strings.Contains(h.plain(), "Close 1B1 Working one?") {
		t.Fatalf("x on the open session: focus %v, mode %v", h.m.FocusedBlock(), h.m.mode)
	}
	h.srv.none(t, protocol.TypeClose)
	h.press("y")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "b" {
		t.Errorf("y closed %q, want b", c.Tab)
	}
	// Another running session asks in the pop-up, naming it.
	h = win("b")
	cursorTo(t, h, "1C1")
	h.press("x")
	if h.m.mode != modeConfirm || h.m.confirm == nil || h.m.confirm.title != "Close 1C1 Needs me?" {
		t.Fatalf("x on c: mode %v, confirm %+v", h.m.mode, h.m.confirm)
	}
	h.srv.none(t, protocol.TypeClose)
	h.arm()
	h.press("y")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "c" {
		t.Errorf("y closed %q, want c", c.Tab)
	}
	// A done one closes at once, with another tab open.
	h = win("b")
	cursorTo(t, h, "1A1")
	h.press("x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "a" || h.m.mode != modeTab {
		t.Errorf("x on a done session closed %q in mode %v", c.Tab, h.m.mode)
	}
	// Nothing on the Harness, Forum, Board or a heading.
	for _, row := range []string{"Project harness", "# Forum", "Board", "SESSIONS"} {
		h := win("b")
		cursorTo(t, h, row)
		h.press("x")
		if sent := h.srv.take(); h.m.mode != modeTab || len(sent) != 0 {
			t.Errorf("x on %s: mode %v, sent %+v", row, h.m.mode, sent)
		}
	}
	// With Everything picked, a session of another project asks too, and
	// the question names it, not the open one.
	every, everyProjects := everyTabs()
	for i := range every {
		every[i].Running = true
		if every[i].Key != "" && every[i].Title != "" {
			every[i].Name = every[i].Key + " " + every[i].Title
		}
	}
	h = colWindow(t, every, everyProjects, "p1")
	h.m.SelectTab("w1")
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	cursorTo(t, h, "5K1")
	h.srv.take()
	h.press("x")
	if h.m.mode != modeConfirm || h.m.confirm == nil || h.m.confirm.title != "Close 5K1 Busy?" {
		t.Fatalf("x on another project's session: mode %v, confirm %+v", h.m.mode, h.m.confirm)
	}
	h.srv.none(t, protocol.TypeClose)
	h.arm()
	h.press("y")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "g1" {
		t.Errorf("y closed %q, want g1", c.Tab)
	}
}

// With its row gone the cursor is on the neighbour, so that's the one x
// closes.
func TestXAfterRowGoes(t *testing.T) {
	h := keysWindow(t, "b")
	cursorTo(t, h, "1C1")
	msg := tabsWithout("c")
	for i := range msg.Tabs {
		msg.Tabs[i].Running = true
	}
	h.server(msg)
	h.press("x") // a is done, so it closes at once
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "a" {
		t.Fatalf("x after its row went closed %q, want a", c.Tab)
	}
	// A tab that has gone is asked about no more.
	h.m.now = func() time.Time { return colNow.Add(time.Minute) }
	h.m.shell.session.AskClose(h.m, "c")
	h.srv.none(t, protocol.TypeClose)
}

// o on a session opens that session's record float, whichever tab is open.
// On any other row it opens nothing.
func TestOOnRows(t *testing.T) {
	tabs, projects := planned()
	for i := range tabs {
		if tabs[i].ID == "c" {
			tabs[i].Record = &protocol.SessionRecord{Now: "waiting on A"}
		}
	}
	win := func() *harness {
		h := colWindow(t, tabs, projects, "p")
		h.m.SelectTab("b")
		h.m.Focus(BlockList)
		h.srv.take()
		return h
	}
	h := win()
	cursorTo(t, h, "1C1")
	h.press("o")
	rf, ok := h.m.shell.float.(*recordFloat)
	if !ok || rf.tab != "c" || h.m.Selection().Tab != "b" {
		t.Fatalf("o on c: float %T %+v, %q open", h.m.shell.float, h.m.shell.float, h.m.Selection().Tab)
	}
	for _, row := range []string{"Project harness", "# Forum", "Board", "SESSIONS"} {
		h := win()
		cursorTo(t, h, row)
		h.press("o")
		if h.m.shell.float != nil || h.m.mode != modeTab || len(h.srv.take()) != 0 {
			t.Errorf("o on %s opened %T", row, h.m.shell.float)
		}
	}
	h = colWindow(t, topTabs(), nil, "")
	h.m.SelectTab("l1")
	h.m.Focus(BlockList)
	cursorTo(t, h, globalFloatRow)
	h.press("o")
	if h.m.shell.float != nil {
		t.Errorf("o on Global float opened %T", h.m.shell.float)
	}
	// With Everything picked, a waiting harness row opens nothing either.
	htabs, hprojects := harnessTabs()
	h = colWindow(t, htabs, hprojects, "p1")
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	cursorTo(t, h, "Project harness · Three")
	h.press("o")
	if h.m.shell.float != nil {
		t.Errorf("o on a harness row opened %T", h.m.shell.float)
	}
}

// Archive and search are the window's own, so column 2 leaves them.
func TestListLeavesSearchAndArchive(t *testing.T) {
	h := keysWindow(t, "b")
	for _, a := range []keys.Action{keys.Archive, keys.Search} {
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
	if row >= l.top && row < l.top+listHeight(h) {
		t.Fatalf("the wheel left the cursor's row %d in view (top %d)", row, l.top)
	}
	h.press("x")
	h.plain()
	if row < l.top || row >= l.top+listHeight(h) {
		t.Errorf("after x the cursor's row %d is off screen (top %d)", row, l.top)
	}
}

// typedRow is the row of column 2 with a text box's cursor in it, "" when
// none has one.
func typedRow(h *harness) string {
	for _, l := range strings.Split(col2Text(h), "\n") {
		if strings.Contains(l, "▏") {
			return l
		}
	}
	return ""
}

// wantTyped fails unless a row is being typed in, and reads want.
func wantTyped(t *testing.T, h *harness, after, want string) {
	t.Helper()
	if got := typedRow(h); !strings.Contains(got, want) {
		t.Fatalf("after %s the row typed in is %q, want %q in it:\n%s", after, got, want, col2Text(h))
	}
}

// wantNotTyped fails if a row is still being typed in.
func wantNotTyped(t *testing.T, h *harness, after string) {
	t.Helper()
	if got := typedRow(h); got != "" {
		t.Fatalf("after %s a row is still typed in: %q", after, got)
	}
}

func TestListRename(t *testing.T) {
	// On the row the cursor is on, with another session open.
	h := keysWindow(t, "b")
	cursorTo(t, h, "1C1")
	h.press("r")
	wantTyped(t, h, "r", "1C1 Needs me▏")
	if h.m.mode != modeTab {
		t.Fatalf("r went to mode %v", h.m.mode)
	}
	if got := fmt.Sprint(h.m.barHints()); got != fmt.Sprint([]Hint{{Key: "⏎", Label: "save", Action: keys.ListOpen}, {Key: "esc", Label: "cancel", Action: keys.ListBack}}) {
		t.Errorf("hints %s", got)
	}
	// Every key types, the list's own ones too.
	h.press(" ", "j", "x", "m", "q", "/", "3", "z", "a", "G", "backspace")
	wantTyped(t, h, "typing", "1C1 Needs me jxmq/3za▏")
	h.press("up", "down", "tab", "ctrl+j", "ctrl+k")
	wantTyped(t, h, "keys a box has no use for", "1C1 Needs me jxmq/3za▏")
	if sent := h.srv.take(); len(sent) != 0 || h.m.Selection().Tab != "b" || h.m.OpenFloatNow() != nil {
		t.Fatalf("typing sent %+v with %q open", sent, h.m.Selection().Tab)
	}
	h.press("enter")
	if got := h.srv.take(); len(got) != 1 || got[0].Type != protocol.TypeRename || got[0].Tab != "c" || got[0].Name != "1C1 Needs me jxmq/3za" {
		t.Fatalf("enter sent %+v", got)
	}
	wantNotTyped(t, h, "enter")
	wantFocus(t, h, BlockList, "enter in a rename")

	// Esc puts the title back; so does enter on an empty or unchanged one.
	for _, ks := range [][]string{{"z", "esc"}, {"enter"}, {" ", "enter"}, {"ctrl+u", "enter"}} {
		h := keysWindow(t, "b")
		h.press("r")
		h.press(ks...)
		h.srv.none(t, protocol.TypeRename)
		wantNotTyped(t, h, fmt.Sprint(ks))
		if !strings.Contains(col2Text(h), "1B1 Working one") {
			t.Errorf("%v: the title isn't back:\n%s", ks, col2Text(h))
		}
		wantFocus(t, h, BlockList, fmt.Sprint(ks))
	}

	// The key typed as well isn't doubled, nor is it a name by itself.
	h = keysWindow(t, "b")
	h.press("r", "ctrl+u")
	h.update(tea.PasteMsg{Content: "1B1 Other"})
	h.press("enter")
	if r := h.srv.last(t, protocol.TypeRename); r.Name != "1B1 Other" {
		t.Errorf("the key typed too sent %+v", r)
	}
	for _, typed := range []string{"1B1", "1B1 Working one"} {
		h.press("r", "ctrl+u")
		h.update(tea.PasteMsg{Content: typed})
		h.press("enter")
		h.srv.none(t, protocol.TypeRename)
	}
	// A title that itself starts with the key, left alone, is no rename.
	tabs := []protocol.TabInfo{{ID: "kt", Key: "1B1", Title: "1B1 follow up", Name: "1B1 1B1 follow up", Kind: "claude", ProjectID: "p"}}
	h = colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "P"}}, "p")
	h.m.SelectTab("kt")
	h.m.Focus(BlockList)
	h.press("r")
	wantTyped(t, h, "r", "1B1 follow up▏")
	h.press("enter")
	h.srv.none(t, protocol.TypeRename)
	// A tab with no key is named what was typed.
	h = colWindow(t, topTabs(), nil, "")
	h.m.SelectTab("l1")
	h.m.Focus(BlockList)
	h.press("r", "!", "enter")
	if r := h.srv.last(t, protocol.TypeRename); r.Tab != "l1" || r.Name != "zsh!" {
		t.Errorf("renaming a tab with no key sent %+v", r)
	}

	for _, row := range []string{"Project harness", "# Forum", "Board", "SESSIONS"} {
		h := keysWindow(t, "b")
		cursorTo(t, h, row)
		h.press("r")
		wantNotTyped(t, h, "r on "+row)
	}
}

// With Everything picked r renames a session of any project, and the
// project's name isn't in the field.
func TestRenameInEverything(t *testing.T) {
	tabs, projects := everyTabs()
	h := colWindow(t, tabs, projects, "p1")
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	cursorTo(t, h, "5K1")
	was := onRow(t, h)
	info, _ := h.m.tabInfo(was.Tab)
	h.srv.take()
	h.press("r", "!")
	wantTyped(t, h, "r", "5K1 "+info.Title+"!▏")
	h.press("enter")
	if r := h.srv.last(t, protocol.TypeRename); r.Tab != was.Tab || r.Name != "5K1 "+info.Title+"!" {
		t.Fatalf("enter sent %+v", r)
	}
	// A waiting harness's row isn't a session's.
	htabs, hprojects := harnessTabs()
	h = colWindow(t, htabs, hprojects, "p1")
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	cursorTo(t, h, "Main harness")
	h.press("r")
	wantNotTyped(t, h, "r on a waiting harness")
}

// tabsWithout is planned's tabs message, less the tab id.
func tabsWithout(id string) protocol.Message {
	tabs, projects := planned()
	tabs = slices.DeleteFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == id })
	return protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p"}
}

func TestRenameSurvivesTabs(t *testing.T) {
	h := keysWindow(t, "b")
	cursorTo(t, h, "1C1")
	h.press("r", "!", "?")
	msg := tabsWithout("a")
	// c finishes, so it's listed elsewhere, and a session comes above it.
	msg.Tabs[3].State, msg.Tabs[3].NeedsYou = "done", ""
	msg.Tabs = append(msg.Tabs, protocol.TabInfo{ID: "n", Key: "1N1", Title: "New", Kind: "claude", ProjectID: "p", State: "working"})
	h.server(msg)
	wantTyped(t, h, "a tabs message", "1C1 Needs me!?▏")
	h.press("enter")
	if r := h.srv.last(t, protocol.TypeRename); r.Tab != "c" || r.Name != "1C1 Needs me!?" {
		t.Fatalf("enter sent %+v", r)
	}
}

// The session closing, or focus going elsewhere, ends a rename with
// nothing sent, and the keys are the list's again: once A has paused, when
// the session went by itself.
func TestRenameEnds(t *testing.T) {
	h := keysWindow(t, "b")
	cursorTo(t, h, "1C1")
	h.press("r", "!")
	h.server(tabsWithout("c"))
	if got := fmt.Sprint(h.m.barHints()); !strings.Contains(got, "rename") {
		t.Errorf("with the session closed the hints are %s", got)
	}
	wantNotTyped(t, h, "its session closed")
	if want := "1C1 Needs me ended. " + typeAgain; h.m.notice != want {
		t.Errorf("notice %q, want %q", h.m.notice, want)
	}
	h.stillTyping() // none of the rest is a command for the next row
	h.srv.none(t, protocol.TypeRename)

	for _, away := range []string{"ctrl+shift+h", "ctrl+shift+l", "ctrl+shift+j"} {
		h := keysWindow(t, "b")
		h.press("r", "!", away)
		if h.m.FocusedBlock() == BlockList {
			t.Fatalf("%s left focus in column 2", away)
		}
		// Nothing is drawn before focus is back.
		h.m.Focus(BlockList)
		wantNotTyped(t, h, away)
		h.srv.none(t, protocol.TypeRename)
	}

	// The window moving to another project too.
	h = keysWindow(t, "b")
	h.press("r", "!")
	h.m.SelectEverything()
	wantNotTyped(t, h, "Everything picked")
}

func TestRenameWindowKeysWork(t *testing.T) {
	h := keysWindow(t, "b")
	h.press("r", "ctrl+t")
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "shell" {
		t.Fatalf("ctrl+t sent %+v", n)
	}
	h.press("ctrl+b")
	if h.m.mode != modePrefix {
		t.Fatalf("the prefix went to mode %v", h.m.mode)
	}
}

func TestRenamePaste(t *testing.T) {
	h := keysWindow(t, "b")
	h.press("r")
	h.update(tea.PasteMsg{Content: " and\nmore"})
	wantTyped(t, h, "a paste", "1B1 Working one and more▏")
	h.srv.none(t, protocol.TypePaste)
	h.press("esc")
	if p, ok := Block(h.m.shell.list).(Paster); !ok || p.Paste(h.m, "x") {
		t.Fatal("a paste was taken with no box up")
	}
}

// A name longer than the row scrolls in it: its end shows while typing
// there, and its start after home.
func TestRenameLongName(t *testing.T) {
	h := keysWindow(t, "b")
	h.press("r")
	h.update(tea.PasteMsg{Content: " that goes on for much longer than the row is wide END"})
	wantTyped(t, h, "a long paste", "END▏")
	h.press("home")
	wantTyped(t, h, "home", "▏Working one")
	h.press("enter")
	if r := h.srv.last(t, protocol.TypeRename); r.Name != "1B1 Working one that goes on for much longer than the row is wide END" {
		t.Fatalf("enter sent %+v", r)
	}
}

func TestRenameMouse(t *testing.T) {
	h := keysWindow(t, "b")
	h.press("r", "!")
	h.clicked(50, rowY(t, h, "1B1"))
	wantTyped(t, h, "a click in the row", "Working one!▏")
	wantFocus(t, h, BlockList, "a click in the row")
	h.clicked(barX(t, h, "save"), h.m.shellLayout().Bar.Y)
	if r := h.srv.last(t, protocol.TypeRename); r.Name != "1B1 Working one!" {
		t.Fatalf("clicking save sent %+v", r)
	}
	h.press("r", "!")
	h.clicked(barX(t, h, "cancel"), h.m.shellLayout().Bar.Y)
	wantNotTyped(t, h, "clicking cancel")
	h.press("r", "!")
	h.clicked(50, rowY(t, h, "1C1"))
	wantNotTyped(t, h, "a click on another row")
	if s := h.m.Selection(); s.Tab != "c" {
		t.Fatalf("a click on 1C1 opened %q", s.Tab)
	}
	h.srv.none(t, protocol.TypeRename)
}

// After the wheel scrolls the cursor's row off screen, r shows it again,
// and the wheel leaves it there.
func TestRenameScrollsRowIntoView(t *testing.T) {
	h := decisionsWindow(t, busySessions(), "1A1")
	h.m.Focus(BlockList)
	h.press("G")
	h.plain()
	for range 6 {
		h.update(tea.MouseWheelMsg{X: 40, Y: 10, Button: tea.MouseWheelUp})
		h.plain()
	}
	h.press("r")
	wantTyped(t, h, "r", "6L26 Follow-up 26▏")
	for range 6 {
		h.update(tea.MouseWheelMsg{X: 40, Y: 10, Button: tea.MouseWheelUp})
		h.plain()
	}
	wantTyped(t, h, "the wheel", "6L26 Follow-up 26▏")
}

// The server keeps the title a session started with and changes only its
// name, so a row shows the name once it isn't the one it was given.
func TestRenamedSessionShowsItsName(t *testing.T) {
	for _, c := range []struct {
		tab  protocol.TabInfo
		want string
	}{
		{protocol.TabInfo{Key: "1A1", Title: "Sending", Name: "1A1 Sending"}, "1A1 Sending"},
		{protocol.TabInfo{Key: "1A1", Title: "Sending", Name: "Sent"}, "1A1 Sent"},
		{protocol.TabInfo{Key: "1A1", Title: "Sending", Name: "1A1 Sent"}, "1A1 Sent"},
		{protocol.TabInfo{Key: "1A1", Title: "Sending"}, "1A1 Sending"},
		{protocol.TabInfo{Title: "Notes", Name: "Writer", Role: "writer", RoleLabel: "Writer"}, "Notes"},
		{protocol.TabInfo{Title: "Notes", Name: "Docs", Role: "writer", RoleLabel: "Writer"}, "Docs"},
		{protocol.TabInfo{Name: "zsh"}, "zsh"},
	} {
		if got := tabLabel(c.tab); got != c.want {
			t.Errorf("%+v is %q, want %q", c.tab, got, c.want)
		}
	}
}

// onHarness is planned's project with its finished session open and the
// cursor on ✳ Harness, which the Session block is then about.
func onHarness(t *testing.T) *harness {
	t.Helper()
	h := keysWindow(t, "a")
	cursorTo(t, h, "Project harness")
	if r := onRow(t, h); r.Kind != lrHarness {
		t.Fatalf("on %+v", r)
	}
	h.srv.take()
	return h
}

// A click into the Session block takes focus from column 2, and the block
// stays about the highlighted harness: the click never closes the open
// session.
func TestClicksUnderHighlightedHarness(t *testing.T) {
	h := onHarness(t)
	h.plain()
	r, _ := h.m.blockRect(BlockSession)
	h.update(tea.MouseClickMsg{X: r.X + 2, Y: r.Y + 1, Button: tea.MouseLeft})
	h.srv.none(t, protocol.TypeClose)
	wantFocus(t, h, BlockSession, "a click on the block")
	if got := shellBarText(h); !strings.HasPrefix(got, "⏎ open · o record · d what it decides · k back to list") {
		t.Errorf("the block isn't about the harness, the bar is %q", got)
	}
}

func TestSessionBlockKeepsToTheHarness(t *testing.T) {
	h := onHarness(t)
	h.press("ctrl+shift+j")
	wantFocus(t, h, BlockSession, "ctrl+shift+j")
	if got := shellBarText(h); !strings.HasPrefix(got, "⏎ open · o record · d what it decides · k back to list") {
		t.Fatalf("the block isn't about the harness, the bar is %q:\n%s", got, sessionText(h))
	}
	h.press("x")
	h.srv.none(t, protocol.TypeClose)
	h.press("k")
	wantFocus(t, h, BlockList, "k")
	if r := onRow(t, h); r.Kind != lrHarness {
		t.Errorf("k back is on %+v", r)
	}

	// Whatever row it's from and whatever is open, no key gets to a program.
	for _, open := range []string{"a", "f"} {
		for _, row := range []string{"Project harness", "# Forum", "Board", "SESSIONS"} {
			h := keysWindow(t, open)
			cursorTo(t, h, row)
			h.press("ctrl+shift+j")
			h.plain()
			h.press("k")
			h.srv.none(t, protocol.TypeKey)
			wantFocus(t, h, BlockList, "ctrl+shift+j k from "+row+" with "+open+" open")
		}
	}
}

// A harness coming up in its float takes the keys, whichever
// block had them: x typed then isn't the list's. The block has them again
// once it closes.
func TestBoxesOverTheTabTakeFocus(t *testing.T) {
	for _, key := range []string{"ctrl+space", "ctrl+|"} {
		for _, from := range []BlockID{BlockProjects, BlockList, BlockSession} {
			h := keysWindow(t, "a")
			h.m.Focus(from)
			h.plain()
			h.press(key)
			if harnessUp(h) == nil {
				t.Fatalf("%s from %v brought nothing up (%q)", key, from, h.m.notice)
			}
			h.srv.take()
			h.press("x")
			if sent := h.srv.take(); len(sent) != 0 || h.m.mode != modeTab {
				t.Fatalf("x after %s from %v sent %+v in mode %v, want it held for the float", key, from, sent, h.m.mode)
			}
			if len(h.m.floatHeld) != 1 {
				t.Fatalf("x after %s from %v wasn't held for the float", key, from)
			}
			h.press(key)
			wantFocus(t, h, from, fmt.Sprint(key, " again from ", from))
			if h.m.notice != "1 character not sent" {
				t.Errorf("%s again from %v says %q", key, from, h.m.notice)
			}
		}
		h := keysWindow(t, "a")
		h.press("r", "!", key)
		wantNotTyped(t, h, key)
		h.srv.none(t, protocol.TypeRename)
		h.press("x", "enter")
		wantNotTyped(t, h, key+" x enter")
		h.srv.none(t, protocol.TypeRename)
	}
}

// A plugin's space, a pin and a shell opened while column 2
// has focus take the keys: x there is the program's, and the finished session
// the cursor is on, which closes without asking, stays open.
func TestFloatsFromColumn2TakeTheKeys(t *testing.T) {
	pin := pinOf("p1", "c", "pin1", "panic: oops", 31)
	shell := ownShell("s1", "", "zsh", 30)
	for name, c := range map[string]struct {
		tab   string
		there []protocol.TabInfo
		open  func(h *harness)
	}{
		"plugin space": {"ov", []protocol.TabInfo{overlayOf("ov", "c")}, func(h *harness) { h.m.toggleSpace("decisions.overlay") }},
		"plugin's own": {"ov", []protocol.TabInfo{overlayOf("ov", "c")}, func(h *harness) { h.server(protocol.Message{Type: protocol.TypeSpace, Tab: "ov"}) }},
		"pin":          {"p1", []protocol.TabInfo{pin}, func(h *harness) { h.m.openPin("c", "pin1") }},
		"floating":     {"s1", []protocol.TabInfo{shell}, func(h *harness) { h.shells() }},
	} {
		t.Run(name, func(t *testing.T) {
			h := keysWindow(t, "c")
			tabs, projects := planned()
			for i := range tabs {
				if tabs[i].ID == "c" {
					tabs[i].State, tabs[i].NeedsYou, tabs[i].Look = "done", "", ""
				}
			}
			h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: overlayInfo})
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(tabs, c.there...), Projects: projects, Project: "p"})
			h.srv.take()
			c.open(h)
			wantKeysTo(t, h, c.tab, name)
			h.srv.none(t, protocol.TypeClose)
			h.m.CloseFloat()
			wantFocus(t, h, BlockList, name+" closed")
			h.srv.take()
			h.press("x")
			if m := h.srv.last(t, protocol.TypeClose); m.Tab != "c" {
				t.Fatalf("x back in column 2 closed %q, want c", m.Tab)
			}
		})
	}
}

// listHeight is how many rows column 2's list has room for, which follows
// the Session block's height.
func listHeight(h *harness) int {
	n, _ := h.m.shell.list.height(h.m)
	return n
}

// o opens the record from a session's row in column 2, so the bar says so.
func TestColumnTwoSaysTheRecordKey(t *testing.T) {
	h := keysWindow(t, "b")
	if got := shellBarText(h); !strings.HasPrefix(got, "⏎ open · o record · space peek · x close") {
		t.Fatalf("bar %q", got)
	}
}
