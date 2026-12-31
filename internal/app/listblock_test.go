package app

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// colNow is the clock the column 2 tests run on: 12:00 local.
var colNow = time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local)

// colWindow is a 200×50 window on project (as the server says) with tabs
// and projects, its clock stopped at colNow.
func colWindow(t *testing.T, tabs []protocol.TabInfo, projects []protocol.ProjectInfo, project string) *harness {
	t.Helper()
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	h := startWith(t, Options{Settings: testSettings(t), AppState: paths.AppState()}, 200, 50, nil)
	h.m.now = func() time.Time { return colNow }
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: project})
	h.srv.take()
	return h
}

func colRows(h *harness) []listRow { return h.m.shell.list.rows(h.m) }

// parts is column 2's rows, less the blank ones between its parts.
func parts(h *harness) []listRow { return slices.DeleteFunc(colRows(h), listRow.spacer) }

// colLefts is each row's text, for failure messages and order checks.
func colLefts(rows []listRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Left)
	}
	return out
}

// rowWith is the first row whose Left starts with prefix.
func rowWith(t *testing.T, rows []listRow, prefix string) listRow {
	t.Helper()
	for _, r := range rows {
		if strings.HasPrefix(r.Left, prefix) {
			return r
		}
	}
	t.Fatalf("no row starts %q in %q", prefix, colLefts(rows))
	return listRow{}
}

func sec(t time.Time) int64 { return t.Unix() }

// planned is a project with a harness (main agent), a forum and three
// sessions: A done, B working, C needing you.
func planned() ([]protocol.TabInfo, []protocol.ProjectInfo) {
	tabs := []protocol.TabInfo{
		{ID: "f", Kind: "forum", ProjectID: "p"},
		{ID: "m", Key: "main", ProjectID: "p", Kind: "claude", State: "working", Since: sec(colNow.Add(-4 * time.Minute)),
			Record: &protocol.SessionRecord{Now: "fixing x"}},
		{ID: "a", Key: "1A1", Name: "1A1 Sending", Title: "Sending", ProjectID: "p", Kind: "claude", State: "done", Since: sec(colNow.Add(-time.Hour))},
		{ID: "b", Key: "1B1", Name: "1B1 Working one", Title: "Working one", ProjectID: "p", Kind: "claude", State: "working", Since: sec(colNow.Add(-7 * time.Minute)), ContextUsed: 41, ContextWindow: 100},
		{ID: "c", Key: "1C1", Name: "1C1 Needs me", Title: "Needs me", ProjectID: "p", Kind: "claude", State: "needs_you", NeedsYou: "ok?"},
	}
	projects := []protocol.ProjectInfo{{ID: "p", Name: "Decisions revamp", Main: "m", Working: 1, NeedsYou: 1, Done: 1}}
	return tabs, projects
}

func TestProjectRowsOrder(t *testing.T) {
	tabs, projects := planned()
	projects[0].ForumLatest = &protocol.ForumPost{From: "5K1 Text box", Text: "text box contract"}
	h := colWindow(t, tabs, projects, "p")
	rows := parts(h)
	if len(rows) < 8 {
		t.Fatalf("rows: %q", colLefts(rows))
	}
	if r := rows[0]; r.Left != "Decisions revamp" || !r.Bold {
		t.Errorf("first row %+v, want the project's name in bold", r)
	}
	i := 1 + len(harnessTexts(rows)) + 1 // one says nobody has said what it's about
	if i < 3 {
		t.Fatalf("nothing on what the main agent is doing: %q", colLefts(rows))
	}
	if r := rows[i]; r.Left != "◌1 ●1" {
		t.Errorf("counts row %+v, want ◌1 ●1", r)
	}
	i++
	if r := rows[i]; r.Kind != lrHeading || r.Left != "PROJECT" || !r.Selectable {
		t.Errorf("project heading %+v", r)
	}
	if r := rows[i+1]; r.Kind != lrHarness || r.Symbol != "✳" || r.Left != "Project harness" || !strings.HasPrefix(r.Right, "^⇧s") || r.Tab != "m" || !r.Selectable {
		t.Errorf("harness row %+v", r)
	}
	if r := rows[i+3]; r.Kind != lrForum || r.Tab != "f" || !strings.HasPrefix(r.Left, "# Forum · 5K1") {
		t.Errorf("forum row %+v", r)
	}
	// With no board or notes open their rows are still there.
	if r := rows[i+4]; r.Kind != lrBoard || r.Left != "Board" {
		t.Errorf("board row %+v", r)
	}
	if r := rows[i+2]; r.Kind != lrNotes || r.Symbol != "✎" || r.Left != "Notes" || r.Right != "^⇧e" || r.Tab != "" || !r.Selectable {
		t.Errorf("notes row %+v", r)
	}
	if r := rows[i+5]; r.Kind != lrHeading || r.Left != "SESSIONS 3" || r.Right != "^t +new" || r.Group != "sessions" || !r.Selectable {
		t.Errorf("sessions heading %+v", r)
	}
	var sessions []listRow
	for _, r := range rows[i+6:] {
		sessions = append(sessions, r)
	}
	// barorder.Rows: needs-you and working first (tree order), then done.
	wantTabs := []string{"b", "c", "a"}
	if len(sessions) != 3 {
		t.Fatalf("session rows %q", colLefts(sessions))
	}
	for j, r := range sessions {
		if r.Kind != lrSession || r.Tab != wantTabs[j] || r.Num != j+1 || !r.Selectable {
			t.Errorf("session %d: %+v, want tab %s", j, r, wantTabs[j])
		}
	}
	for _, r := range rows {
		if r.Kind == lrSession && (r.Tab == "f" || r.Tab == "m") {
			t.Errorf("the forum or harness is a session row: %+v", r)
		}
	}
}

func TestCountsDoneOnlyWhenIdle(t *testing.T) {
	tabs, projects := planned()
	projects[0].Working, projects[0].NeedsYou = 0, 0
	h := colWindow(t, tabs, projects, "p")
	var counts string
	for _, r := range colRows(h) {
		if strings.HasPrefix(r.Left, "✓") {
			counts = r.Left
		}
	}
	if counts != "✓1" {
		t.Errorf("counts row %q, want ✓1", counts)
	}
}

func TestMainAgentLine(t *testing.T) {
	prompted := colNow.Add(-time.Minute).Unix()
	cases := []struct {
		name string
		tab  *protocol.TabInfo
		want string
	}{
		{"now alone", &protocol.TabInfo{Record: &protocol.SessionRecord{Now: "fixing x"}}, "Now: fixing x"},
		{"both", &protocol.TabInfo{Record: &protocol.SessionRecord{Now: "fixing x", Summary: "s"}}, "Now: fixing x"},
		{"an old now", &protocol.TabInfo{PromptAt: prompted, Record: &protocol.SessionRecord{Now: "fixing x", UpdatedAt: sec(time.Date(2026, 12, 15, 11, 42, 0, 0, time.Local))}}, "At 11:42: fixing x"},
		{"summary", &protocol.TabInfo{Record: &protocol.SessionRecord{Summary: "s"}}, "Main agent: s"},
		{"working", &protocol.TabInfo{State: "working", Since: sec(colNow.Add(-4 * time.Minute))}, "Main agent: working 4m"},
		{"empty record", &protocol.TabInfo{Record: &protocol.SessionRecord{}, State: "working", Since: sec(colNow.Add(-4 * time.Minute))}, "Main agent: working 4m"},
		{"needs you", &protocol.TabInfo{State: "needs_you"}, "Main agent: needs you"},
		{"done", &protocol.TabInfo{State: "done", Since: sec(time.Date(2026, 12, 15, 11, 42, 0, 0, time.Local))}, "Main agent: idle, last spoke 11:42"},
		{"none", nil, "No main agent running."},
	}
	for _, c := range cases {
		if got := mainAgentLine(c.tab, colNow); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// harnessTexts is the rows on what the main agent is doing (and the "No main
// agent"/"No plan" ones), between the one saying nobody has said what the
// project is about and the counts.
func harnessTexts(rows []listRow) []listRow {
	var out []listRow
	for _, r := range rows[1:] {
		if r.Kind != lrText || strings.HasPrefix(r.Left, "◌") || strings.HasPrefix(r.Left, "●") || strings.HasPrefix(r.Left, "✓") {
			break
		}
		if !strings.HasPrefix(r.Left, noAbout) {
			out = append(out, r)
		}
	}
	return out
}

func TestHarnessLineRows(t *testing.T) {
	tabs, projects := planned()
	// No record: the state in words.
	tabs[1].Record = nil
	h := colWindow(t, tabs, projects, "p")
	if got := harnessTexts(colRows(h)); len(got) != 1 || got[0].Left != "Main agent: working 4m" {
		t.Errorf("%+v", got)
	}
	// Main isn't in the tabs, and Main empty.
	for _, main := range []string{"gone", ""} {
		projects[0].Main = main
		h = colWindow(t, tabs, projects, "p")
		rows := colRows(h)
		if got := harnessTexts(rows); len(got) != 1 || got[0].Left != "No main agent running." {
			t.Errorf("Main %q: %+v", main, got)
		}
		for _, r := range rows {
			if r.Kind == lrHarness && r.Tab != "" {
				t.Errorf("Main %q: harness row has tab %q", main, r.Tab)
			}
		}
	}
}

func TestHarnessLineWrapsToTwo(t *testing.T) {
	tabs, projects := planned()
	tabs[1].Record = &protocol.SessionRecord{Now: strings.Repeat("word ", 40)}
	h := colWindow(t, tabs, projects, "p")
	got := harnessTexts(colRows(h))
	if len(got) != 2 || !strings.HasSuffix(got[1].Left, "…") {
		t.Fatalf("rows %+v, want two, the second ending …", got)
	}
}

func TestEmptyProjectNoPlan(t *testing.T) {
	tabs := []protocol.TabInfo{{ID: "m", Key: "main", ProjectID: "p"}, {ID: "f", Kind: "forum", ProjectID: "p"}}
	h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "New", Main: "m"}}, "p")
	got := harnessTexts(parts(h))
	if len(got) != 1 || got[0].Left != "No plan yet" || !got[0].Dim {
		t.Errorf("%+v", got)
	}
	tabs[0].State = "working"
	h = colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "New", Main: "m"}}, "p")
	if got = harnessTexts(parts(h)); len(got) != 1 || got[0].Left != "Main agent: working" {
		t.Errorf("at work: %+v", got)
	}
}

func TestForumRow(t *testing.T) {
	tabs, projects := planned()
	cases := []struct {
		latest      *protocol.ForumPost
		fresh       int
		left, right string
	}{
		{&protocol.ForumPost{From: "5K1 Text box", Text: "text box contract"}, 3, "# Forum · 5K1: text box contract", "3 new"},
		{nil, 0, "# Forum", "^b f"},
		{&protocol.ForumPost{From: "5K1 Text box", Text: "text box contract"}, 0, "# Forum · 5K1: text box contract", "^b f"},
		{&protocol.ForumPost{From: "5K1 Text box", Kind: "question"}, 0, "# Forum · 5K1: question", "^b f"},
	}
	for _, c := range cases {
		projects[0].ForumLatest, projects[0].ForumNew = c.latest, c.fresh
		h := colWindow(t, tabs, projects, "p")
		var forum listRow
		for _, r := range colRows(h) {
			if r.Kind == lrForum {
				forum = r
			}
		}
		if forum.Left != c.left || forum.Right != c.right {
			t.Errorf("%+v %d: %q / %q, want %q / %q", c.latest, c.fresh, forum.Left, forum.Right, c.left, c.right)
		}
	}
}

func TestForumRowWithoutTab(t *testing.T) {
	tabs := []protocol.TabInfo{{ID: "m", Key: "main", ProjectID: "p"}}
	h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "P", Main: "m"}}, "p")
	for _, r := range colRows(h) {
		if r.Kind == lrForum {
			if r.Tab != "" || !r.Selectable {
				t.Errorf("forum row %+v", r)
			}
			return
		}
	}
	t.Fatal("no forum row")
}

func TestSessionRowRight(t *testing.T) {
	tabs, projects := planned()
	tabs[3].Decorations = []protocol.Decoration{{Plugin: "decisions", Slot: "tab.badge", Text: "◆1"}}
	tabs[4].Look = "look"
	tabs = append(tabs, protocol.TabInfo{ID: "d", Key: "1D1", Title: "Flagged", ProjectID: "p", Kind: "claude", State: "done", Look: "see"})
	h := colWindow(t, tabs, projects, "p")
	rows := colRows(h)
	w := rowWith(t, rows, "1B1")
	if w.Right != "◆1 ◌7m 41%" || w.Symbol != "◌" || w.Purple || w.Dim {
		t.Errorf("working row %+v", w)
	}
	if n := rowWith(t, rows, "1C1"); n.Right != "●" || n.Symbol != "●" || !n.Purple {
		t.Errorf("needs-you row %+v", n)
	}
	if d := rowWith(t, rows, "1A1"); d.Right != "✓" || d.Symbol != "✓" || !d.Dim || d.Purple {
		t.Errorf("done row %+v", d)
	}
	if f := rowWith(t, rows, "1D1"); f.Symbol != "✦" || !f.Purple {
		t.Errorf("flagged row %+v", f)
	}
}

func TestStateRight(t *testing.T) {
	for _, c := range []struct {
		t        protocol.TabInfo
		sym, out string
	}{
		{protocol.TabInfo{State: "working", Since: sec(colNow.Add(-90 * time.Minute))}, "◌", "◌1h 30m"},
		{protocol.TabInfo{State: "working"}, "◌", "◌"},
		{protocol.TabInfo{}, "", ""},
	} {
		if s, r := stateRight(c.t, colNow); s != c.sym || r != c.out {
			t.Errorf("%+v: %q %q, want %q %q", c.t, s, r, c.sym, c.out)
		}
	}
}

func TestDecisionCount(t *testing.T) {
	tabs, projects := planned()
	badge := func(text string) []protocol.Decoration {
		return []protocol.Decoration{{Plugin: "decisions", Slot: "tab.badge", Text: text}}
	}
	tabs[2].Decorations = badge("◆ 2")
	tabs[3].Decorations = badge("↗")
	tabs[4].Decorations = badge("◆ 3")
	h := colWindow(t, tabs, projects, "p")
	var counts string
	for _, r := range colRows(h) {
		if strings.HasPrefix(r.Left, "◌") {
			counts = r.Left
		}
	}
	if counts != "◌1 ●1 ◆5" {
		t.Errorf("counts %q, want ◌1 ●1 ◆5", counts)
	}
	if w := rowWith(t, colRows(h), "1B1"); !strings.HasPrefix(w.Right, "↗ ") {
		t.Errorf("badge missing from its row: %+v", w)
	}
	tabs[2].Decorations, tabs[4].Decorations = badge("◆ 0"), nil
	h = colWindow(t, tabs, projects, "p")
	for _, r := range colRows(h) {
		if strings.Contains(r.Left, "◆") {
			t.Errorf("◆ shown for a sum of 0: %q", r.Left)
		}
	}
}

func TestNumbersStopAtNine(t *testing.T) {
	tabs := []protocol.TabInfo{{ID: "m", Key: "main", ProjectID: "p"}}
	for i := 0; i < 11; i++ {
		tabs = append(tabs, protocol.TabInfo{ID: fmt.Sprint("s", i), Key: fmt.Sprint("1A", i), ProjectID: "p"})
	}
	h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "P", Main: "m"}}, "p")
	var nums []int
	for _, r := range colRows(h) {
		if r.Kind == lrSession {
			nums = append(nums, r.Num)
		}
	}
	if fmt.Sprint(nums) != "[1 2 3 4 5 6 7 8 9 0 0]" {
		t.Errorf("numbers %v", nums)
	}
}

func TestNestingIndent(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "m", Key: "main", ProjectID: "p"},
		{ID: "top", Key: "1A1", ProjectID: "p", Parent: "m", Depth: 1},
		{ID: "kid", Key: "1A2", ProjectID: "p", Parent: "top", Depth: 2},
		{ID: "grand", Key: "1A3", ProjectID: "p", Parent: "kid", Depth: 3},
		{ID: "dad", Key: "1B1", ProjectID: "p", Parent: "m", Depth: 1, State: "done"},
		{ID: "busy", Key: "1B2", ProjectID: "p", Parent: "dad", Depth: 2, State: "working"},
	}
	h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "P", Main: "m"}}, "p")
	got := map[string]int{}
	var order []string
	for _, r := range colRows(h) {
		if r.Kind == lrSession {
			got[r.Tab] = r.Depth
			order = append(order, r.Tab)
		}
	}
	// busy is working so it comes first, away from its done parent.
	want := map[string]int{"busy": 0, "top": 0, "kid": 1, "grand": 2, "dad": 0}
	for id, d := range want {
		if got[id] != d {
			t.Errorf("%s depth %d, want %d (order %v)", id, got[id], d, order)
		}
	}
}

func TestBoardRow(t *testing.T) {
	tabs, projects := planned()
	tabs = append(tabs, protocol.TabInfo{ID: "bd", Kind: "board", ProjectID: "p", Name: "board"})
	h := colWindow(t, tabs, projects, "p")
	rows := colRows(h)
	var board listRow
	for i, r := range rows {
		if r.Kind == lrBoard {
			board = r
			if rows[i-1].Kind != lrForum {
				t.Errorf("the Board row isn't right under the forum: %q", colLefts(rows))
			}
		}
		if r.Kind == lrSession && r.Tab == "bd" {
			t.Errorf("the board tab is a session row")
		}
	}
	if board.Symbol != "☐" || board.Left != "Board" || board.Right != "^b B" || board.Purple || board.Tab != "bd" || !board.Selectable {
		t.Errorf("board row %+v", board)
	}
	// The counts are todo · doing, and the key when both are 0.
	for _, c := range []struct {
		todo, doing int
		want        string
	}{{3, 1, "3 · 1"}, {0, 2, "0 · 2"}, {4, 0, "4 · 0"}, {0, 0, "^b B"}} {
		projects[0].BoardTodo, projects[0].BoardDoing = c.todo, c.doing
		for _, r := range colRows(colWindow(t, tabs, projects, "p")) {
			if r.Kind == lrBoard && (r.Right != c.want || r.Purple) {
				t.Errorf("todo %d doing %d: board row %+v, want %q", c.todo, c.doing, r, c.want)
			}
		}
	}
	projects[0].BoardTodo, projects[0].BoardDoing = 0, 0
	tabs = tabs[:len(tabs)-1]
	h = colWindow(t, tabs, projects, "p")
	for _, r := range colRows(h) {
		if r.Kind == lrBoard && r.Tab != "" {
			t.Errorf("board row has tab %q with no board tab", r.Tab)
		}
	}
	h = colWindow(t, tabs, projects, "")
	for _, r := range colRows(h) {
		if r.Kind == lrBoard {
			t.Errorf("a Board row at the top level")
		}
	}
}

func TestEmptyProject(t *testing.T) {
	tabs := []protocol.TabInfo{{ID: "m", Key: "main", ProjectID: "p"}, {ID: "f", Kind: "forum", ProjectID: "p"}}
	h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "New", Main: "m"}}, "p")
	rows := colRows(h)
	i := 0
	for ; i < len(rows) && rows[i].Left != "SESSIONS 0"; i++ {
	}
	if i == len(rows) {
		t.Fatalf("no SESSIONS 0: %q", colLefts(rows))
	}
	var note []string
	for _, r := range rows[i+1:] {
		if r.Kind != lrNote || !r.Dim || r.Selectable {
			t.Errorf("after SESSIONS 0: %+v", r)
		}
		note = append(note, r.Left)
	}
	if got := strings.Join(note, " "); got != "No sessions yet. The harness starts the first ones, or ^t opens a shell." {
		t.Errorf("note %q", got)
	}
}

func TestNoHarnessNoPanic(t *testing.T) {
	tabs, projects := planned()
	for _, main := range []string{"", "nowhere"} {
		projects[0].Main = main
		h := colWindow(t, tabs, projects, "p")
		_ = colRows(h)
	}
	// A project the window knows nothing of, and no projects at all.
	h := colWindow(t, tabs, nil, "p")
	_ = colRows(h)
}

// everyTabs is three projects in two repos (one with none), an archived
// one, and each kind of tab Everything shows or leaves out.
func everyTabs() ([]protocol.TabInfo, []protocol.ProjectInfo) {
	at := func(m int) int64 { return sec(colNow.Add(time.Duration(m) * time.Minute)) }
	tabs := []protocol.TabInfo{
		{ID: "th", Role: "harness", Kind: "claude", State: "done", Since: sec(time.Date(2026, 12, 15, 11, 42, 0, 0, time.Local))},
		{ID: "f", Kind: "forum", ProjectID: "p1"},
		{ID: "h1", Key: "main", ProjectID: "p1", State: "working", Since: at(-3)},
		{ID: "w2", Key: "5J2", Title: "Second wait", ProjectID: "p2", State: "needs_you", Created: 20, Since: at(-9)},
		{ID: "w1", Key: "5J1", Title: "Esc back", ProjectID: "p1", State: "needs_you", Created: 10, Since: at(-5)},
		{ID: "wk", Key: "5J3", Title: "Look", ProjectID: "p3", Look: "see", State: "done", Created: 30, Since: at(-60)},
		{ID: "g1", Key: "5K1", Title: "Busy", ProjectID: "p2", State: "working", Created: 5, Since: at(-12)},
		{ID: "d1", Key: "5K2", Title: "Finished", ProjectID: "p3", State: "done", Created: 40, Since: sec(time.Date(2026, 12, 15, 10, 5, 0, 0, time.Local))},
		{ID: "loose", Name: "loose shell", State: "working", Since: at(-1)},
	}
	projects := []protocol.ProjectInfo{
		{ID: "p1", Name: "Decisions", Repo: "/r/one"}, {ID: "p2", Name: "Other", Repo: "/r/one"},
		{ID: "p3", Name: "NoRepo"}, {ID: "pa", Name: "Gone", Repo: "/r/two", Archived: true},
	}
	return tabs, projects
}

func TestEverythingListRows(t *testing.T) {
	tabs, projects := everyTabs()
	h := colWindow(t, tabs, projects, "p1")
	h.m.SelectEverything()
	rows := colRows(h)
	if rows[0].Left != "All projects" || !rows[0].Bold {
		t.Errorf("first %+v", rows[0])
	}
	if rows[1].Left != "3 projects in 2 repos." {
		t.Errorf("second %q", rows[1].Left)
	}
	if rows[2].Left != "Harness: idle, last spoke 11:42." {
		t.Errorf("third %q", rows[2].Left)
	}
	var heads []string
	var seq []string
	for _, r := range rows {
		switch r.Kind {
		case lrHeading:
			heads = append(heads, r.Left)
			seq = append(seq, "#"+r.Group)
		case lrSession, lrHarness:
			seq = append(seq, r.Tab)
			if r.Num != 0 {
				t.Errorf("numbered row %+v", r)
			}
		}
	}
	if fmt.Sprint(heads) != "[NEEDS YOU WORKING FINISHED SINCE YOU LOOKED]" {
		t.Errorf("headings %q", heads)
	}
	if h1 := rowWith(t, rows, "Project harness · Decisions"); h1.Kind != lrHarness || h1.Tab != "h1" || h1.Group != "working" || h1.Symbol != "◌" || h1.Right != "3m" || !h1.Selectable {
		t.Errorf("main agent row %+v", h1)
	}
	w1 := rowWith(t, rows, "5J1 Esc back · Decisions")
	if w1.Symbol != "●" || !w1.Purple || w1.Right != "5m" || w1.Tab != "w1" || w1.Group != "waiting" || !w1.Selectable {
		t.Errorf("w1 %+v", w1)
	}
	if d := rowWith(t, rows, "5K2 Finished · NoRepo"); d.Right != "10:05" || !d.Dim || d.Symbol != "✓" {
		t.Errorf("finished %+v", d)
	}
	// Created order inside a group (h1 and loose have none, so lead, in tab order); the forum and both harnesses are left out, and the
	// flagged tab waits on you although it's done.
	if fmt.Sprint(seq) != "[#waiting w1 w2 wk #working h1 loose g1 #finished d1]" {
		t.Errorf("order %v", seq)
	}
}

func TestEverythingEmptyGroupsHaveNoHeading(t *testing.T) {
	tabs := []protocol.TabInfo{{ID: "g", Key: "1A1", Title: "Busy", ProjectID: "p", State: "working"}}
	h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "P"}}, "p")
	h.m.SelectEverything()
	var heads []string
	for _, r := range colRows(h) {
		if r.Kind == lrHeading {
			heads = append(heads, r.Left)
		}
	}
	if fmt.Sprint(heads) != "[WORKING]" {
		t.Errorf("headings %q", heads)
	}
}

func finishedTabs(h *harness) []string {
	var ids []string
	for _, r := range colRows(h) {
		if r.Group == "finished" && r.Kind == lrSession {
			ids = append(ids, r.Tab)
		}
	}
	return ids
}

func TestFinishedSinceYouLooked(t *testing.T) {
	T := colNow.Add(-30 * time.Minute)
	tabs := []protocol.TabInfo{
		{ID: "old", Key: "1A1", ProjectID: "p", State: "done", Since: sec(T) - 1},
		{ID: "new", Key: "1A2", ProjectID: "p", State: "done", Since: sec(T) + 1},
	}
	projects := []protocol.ProjectInfo{{ID: "p", Name: "P"}, {ID: "q", Name: "Q"}}
	h := colWindow(t, tabs, projects, "p")
	h.m.SelectEverything()
	// First launch: never looked, every done tab shows.
	if got := finishedTabs(h); fmt.Sprint(got) != "[old new]" {
		t.Errorf("first launch: %v", got)
	}
	h.m.everythingSeen = T.UnixMilli()
	if got := finishedTabs(h); fmt.Sprint(got) != "[new]" {
		t.Errorf("after looking at T: %v", got)
	}
	// Leaving for a project sets it to now and writes app.json.
	h.m.SelectProject("q")
	if h.m.everythingSeen != colNow.UnixMilli() {
		t.Errorf("everythingSeen %d, want %d", h.m.everythingSeen, colNow.UnixMilli())
	}
	data, err := os.ReadFile(paths.AppState())
	if err != nil || !strings.Contains(string(data), fmt.Sprintf(`"everythingSeen":%d`, colNow.UnixMilli())) {
		t.Errorf("app.json %q, %v", data, err)
	}
	// A new window reads it back.
	again := startWith(t, Options{Settings: testSettings(t), AppState: paths.AppState()}, 200, 50, nil)
	if again.m.everythingSeen != colNow.UnixMilli() {
		t.Errorf("a new window has everythingSeen %d", again.m.everythingSeen)
	}
}

func TestEverythingSeenOnlyWhenLeaving(t *testing.T) {
	h := colWindow(t, []protocol.TabInfo{{ID: "a", ProjectID: "p"}}, []protocol.ProjectInfo{{ID: "p", Name: "P"}}, "p")
	h.m.SelectProject("p")
	if h.m.everythingSeen != 0 {
		t.Errorf("set to %d without Everything having shown", h.m.everythingSeen)
	}
	h.m.SelectEverything()
	if h.m.everythingSeen != 0 {
		t.Errorf("set to %d on entering", h.m.everythingSeen)
	}
}

func TestEverythingSeenOnQuit(t *testing.T) {
	h := colWindow(t, []protocol.TabInfo{{ID: "a", ProjectID: "p"}}, []protocol.ProjectInfo{{ID: "p", Name: "P"}}, "p")
	h.m.SelectEverything()
	h.m.shell.list.quit(h.m)
	if h.m.everythingSeen != colNow.UnixMilli() {
		t.Errorf("everythingSeen %d after quitting on Everything", h.m.everythingSeen)
	}
	h.m.everythingSeen = 0
	h.m.SelectProject("p")
	h.m.everythingSeen = 0
	h.m.shell.list.quit(h.m)
	if h.m.everythingSeen != 0 {
		t.Errorf("set on quitting from a project")
	}
}

func TestNoProjects(t *testing.T) {
	h := colWindow(t, nil, nil, "")
	h.m.SelectEverything()
	rows := colRows(h)
	if len(rows) < 3 || rows[0].Left != "All projects" || rows[1].Left != "No projects yet." {
		t.Fatalf("rows %q", colLefts(rows))
	}
	var note []string
	for _, r := range rows[2:] {
		if r.Kind != lrNote || !r.Dim {
			t.Errorf("%+v", r)
		}
		note = append(note, r.Left)
	}
	want := "Once there is work, this lists what needs you, what is working and what finished since you last looked."
	if got := strings.Join(note, " "); got != want {
		t.Errorf("note %q", got)
	}
}

// With no projects, top-level sessions are still listed; the sentence is
// for when there's nothing to list.
func TestNoProjectsListsTopLevel(t *testing.T) {
	gone := []protocol.ProjectInfo{{ID: "old", Name: "Old", Archived: true}}
	for _, projects := range [][]protocol.ProjectInfo{nil, gone} {
		h := colWindow(t, []protocol.TabInfo{
			{ID: "th", Role: "harness", Name: "harness", Kind: "claude", State: "done", Since: ago(1)},
			{ID: "n", Name: "ask", Kind: "claude", State: "needs_you", Since: ago(2)},
			{ID: "w", Name: "busy", Kind: "claude", State: "working", Since: ago(3)},
			{ID: "d", Name: "ready", Kind: "claude", State: "done", Since: ago(4)},
		}, projects, "")
		h.m.SelectEverything()
		want := []string{"All projects", "No projects yet.", "◌1 ●1", "Overview", "Catch me up", "NEEDS YOU", "ask", "WORKING", "busy", "FINISHED SINCE YOU LOOKED", "ready"}
		if got := colLefts(colRows(h)); !slices.Equal(got, want) {
			t.Errorf("with %d archived: rows %q, want %q", len(projects), got, want)
		}
	}
	h := colWindow(t, []protocol.TabInfo{{ID: "z", Name: "zsh", Kind: "shell"}}, gone, "")
	h.m.SelectEverything()
	if rows := colRows(h); len(rows) < 3 || rows[1].Left != "No projects yet." || rows[2].Kind != lrNote {
		t.Errorf("with nothing to list: rows %q", colLefts(rows))
	}
}

func TestTopLevelRows(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "th", Role: "harness", Kind: "claude"},
		{ID: "l1", Name: "notes", Kind: "shell"},
		{ID: "l2", Name: "logs", Kind: "shell"},
		{ID: "pf", Kind: "forum", ProjectID: "p"},
	}
	h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "P"}}, "")
	rows := parts(h)
	if len(rows) != 3 || rows[0].Kind != lrNotes || rows[1].Num != 1 || rows[2].Num != 2 || rows[1].Tab != "l1" {
		t.Fatalf("rows %q %+v", colLefts(rows), rows)
	}
	// A floating space over the top harness; a working one lights ◌ on its own
	// row. Top level doesn't count it, as the top bar doesn't.
	floats := []protocol.TabInfo{
		{ID: "fs", FloatOf: "th", State: "working", Running: true},
		{ID: "ps", FloatShell: true, ProjectID: "p", State: "needs_you", Running: true},
		{ID: "pin", FloatOf: "th", Space: "plug/space"},
		{ID: "other", FloatOf: "l1"},
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(tabs, floats...), Projects: []protocol.ProjectInfo{{ID: "p", Name: "P"}}})
	rows = parts(h)
	last := rows[len(rows)-1]
	if len(rows) != 4 || last.Left != globalFloatRow || last.Num != 0 || last.Symbol != "◌" || !last.Selectable {
		t.Fatalf("rows %q, last %+v", colLefts(rows), last)
	}
	if c := h.m.topLevelCounts(); c != (col1Counts{}) {
		t.Errorf("Top level counts %+v, want none", c)
	}
	for _, r := range h.m.col1Rows() {
		if r.ID == "p" && r.Counts != (col1Counts{NeedsYou: 1}) {
			t.Errorf("the project counts %+v, want its waiting shell", r.Counts)
		}
	}
	for _, r := range rows {
		if strings.Contains(r.Left, "arness") || r.Kind == lrForum || r.Kind == lrHarness {
			t.Errorf("summary row at the top level: %+v", r)
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(tabs, protocol.TabInfo{ID: "fs", FloatOf: "th"}), Projects: []protocol.ProjectInfo{{ID: "p", Name: "P"}}})
	rows = parts(h)
	if last := rows[len(rows)-1]; last.Left != globalFloatRow || last.Symbol != "" {
		t.Errorf("idle global float row %+v", last)
	}
	// A project's shells are in its own float, so they're no reason for the row.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(tabs, floats[1]), Projects: []protocol.ProjectInfo{{ID: "p", Name: "P"}}})
	if rows := parts(h); len(rows) != 3 {
		t.Errorf("with only a project's shell: %q", colLefts(rows))
	}
}

// harnessTabs are main agents working, finished and waiting in three
// projects, and the top harness waiting.
func harnessTabs() ([]protocol.TabInfo, []protocol.ProjectInfo) {
	at := func(m int) int64 { return sec(colNow.Add(time.Duration(m) * time.Minute)) }
	tabs := []protocol.TabInfo{
		{ID: "th", Role: "harness", Kind: "claude", State: "needs_you", Since: at(-2), Created: 1},
		{ID: "mw", Key: "main", ProjectID: "p1", State: "working", Since: at(-3)},
		{ID: "md", Key: "main", ProjectID: "p2", State: "done", Since: at(-4)},
		{ID: "mn", Key: "main", ProjectID: "p3", State: "needs_you", Since: at(-5), Created: 2, Look: "see"},
		{ID: "s1", Key: "1A1", Title: "Session", ProjectID: "p1", State: "working", Since: at(-6)},
		{ID: "f", Kind: "forum", ProjectID: "p1", State: "working"},
	}
	// p1's main agent is named by ProjectInfo.Main only, not by Key.
	tabs[1].Key = ""
	projects := []protocol.ProjectInfo{
		{ID: "p1", Name: "One", Main: "mw"}, {ID: "p2", Name: "Two", Main: "md"}, {ID: "p3", Name: "Three", Main: "mn"},
	}
	return tabs, projects
}

func TestEverythingHarnesses(t *testing.T) {
	tabs, projects := harnessTabs()
	h := colWindow(t, tabs, projects, "p1")
	h.m.SelectEverything()
	rows := colRows(h)
	var seq []string
	for _, r := range rows {
		switch r.Kind {
		case lrHeading:
			seq = append(seq, "#"+r.Group)
		case lrSession, lrHarness:
			seq = append(seq, r.Tab)
		}
	}
	// Main agents are listed like sessions; the top harness only when
	// waiting or at work. Sorted by Created with the rest.
	if fmt.Sprint(seq) != "[#waiting th mn #working mw s1 #finished md]" {
		t.Fatalf("rows %v (%q)", seq, colLefts(rows))
	}
	top := rowWith(t, rows, "Main harness")
	if top.Kind != lrHarness || top.Tab != "th" || top.Group != "waiting" || top.Symbol != "●" || !top.Purple || !top.Selectable || top.Right != "2m" {
		t.Errorf("top harness row %+v", top)
	}
	if mn := rowWith(t, rows, "Project harness · Three"); mn.Kind != lrHarness || mn.Tab != "mn" || mn.Group != "waiting" {
		t.Errorf("main agent row %+v", mn)
	}
	if mw := rowWith(t, rows, "Project harness · One"); mw.Kind != lrHarness || mw.Tab != "mw" || mw.Group != "working" || mw.Right != "3m" {
		t.Errorf("working main agent row %+v", mw)
	}
	if md := rowWith(t, rows, "Project harness · Two"); md.Kind != lrHarness || md.Tab != "md" || md.Group != "finished" || !md.Dim || md.Right != "11:56" {
		t.Errorf("finished main agent row %+v", md)
	}
	// Counts cover every tab but the forum, as column 1 does: working mw
	// and s1, waiting th and mn, done md. mn is flagged too, and counts once.
	if got := rows[3].Left; got != "◌2 ●2" {
		t.Errorf("counts %q (%q)", got, colLefts(rows))
	}
}

func TestFinishedErrsTowardsShowing(t *testing.T) {
	S := colNow.Add(-30 * time.Minute).Unix()
	tabs := []protocol.TabInfo{
		{ID: "same", Key: "1A1", ProjectID: "p", State: "done", Since: S},
		{ID: "before", Key: "1A2", ProjectID: "p", State: "done", Since: S - 1},
		{ID: "none", Key: "1A3", ProjectID: "p", State: "done"},
	}
	h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "P"}}, "p")
	h.m.SelectEverything()
	h.m.everythingSeen = S*1000 + 500
	if got := finishedTabs(h); fmt.Sprint(got) != "[same]" {
		t.Errorf("seen mid-second: %v", got)
	}
	// Never looked: every done tab, even one with no Since.
	h.m.everythingSeen = 0
	if got := finishedTabs(h); fmt.Sprint(got) != "[same before none]" {
		t.Errorf("never looked: %v", got)
	}
}

// forumSeens is the TypeForumSeen messages sent since the last take.
func forumSeens(h *harness) []protocol.Message {
	var out []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeForumSeen {
			out = append(out, m)
		}
	}
	return out
}

// withForumNew is planned's project p with n new forum posts.
func withForumNew(h *harness, n int) {
	tabs, projects := planned()
	projects[0].ForumNew = n
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p"})
}

func TestForumSeenSent(t *testing.T) {
	tabs, projects := planned()
	projects[0].ForumNew = 3
	h := colWindow(t, tabs, projects, "p")
	h.m.SelectTab("b")
	if got := forumSeens(h); len(got) != 0 {
		t.Fatalf("showing a session sent %+v", got)
	}
	h.m.SelectTab("f")
	if got := forumSeens(h); len(got) != 1 || got[0].Project != "p" {
		t.Fatalf("showing the forum sent %+v, want one for p", got)
	}
	// The same news, while the server hasn't answered, isn't sent again.
	withForumNew(h, 3)
	if got := forumSeens(h); len(got) != 0 {
		t.Fatalf("the same 3 new sent %+v again", got)
	}
	// The server's answer.
	withForumNew(h, 0)
	if got := forumSeens(h); len(got) != 0 {
		t.Fatalf("ForumNew 0 sent %+v", got)
	}
	// Posts arriving while it's shown.
	withForumNew(h, 2)
	if got := forumSeens(h); len(got) != 1 || got[0].Project != "p" {
		t.Fatalf("2 new while shown sent %+v, want one", got)
	}
	withForumNew(h, 2)
	if got := forumSeens(h); len(got) != 0 {
		t.Fatalf("the same 2 new sent %+v again", got)
	}
	// Away from the forum, news waits for it to be shown.
	h.m.SelectTab("b")
	withForumNew(h, 4)
	if got := forumSeens(h); len(got) != 0 {
		t.Fatalf("news while a session shows sent %+v", got)
	}
	h.m.SelectTab("f")
	if got := forumSeens(h); len(got) != 1 {
		t.Fatalf("showing the forum again sent %+v, want one", got)
	}
}

// withLatest is withForumNew with post the forum's newest.
func withLatest(h *harness, n int, post string) {
	tabs, projects := planned()
	projects[0].ForumNew, projects[0].ForumLatest = n, &protocol.ForumPost{ID: post, From: "1B1", Text: post}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p"})
}

// The server drops a tabs message the window hasn't read for a newer one,
// so its answer (0 new) can be missed: a new post with the same count is
// still news, and the same post isn't.
func TestForumSeenMergedTabs(t *testing.T) {
	tabs, projects := planned()
	h := colWindow(t, tabs, projects, "p")
	h.m.SelectTab("f")
	h.srv.take()
	for _, c := range []struct {
		n    int
		post string
		want int
	}{{1, "p1", 1}, {1, "p1", 0}, {1, "p2", 1}, {2, "p2", 0}, {0, "p2", 0}, {1, "p3", 1}} {
		withLatest(h, c.n, c.post)
		if got := forumSeens(h); len(got) != c.want {
			t.Errorf("%d new, the latest %s, sent %+v, want %d", c.n, c.post, got, c.want)
		}
	}
}

// What was asked of a server that has gone, or while there was none, is
// asked again once the window is back.
func TestForumSeenAfterReconnect(t *testing.T) {
	for _, c := range []string{"asked before the link dropped", "shown while it was down"} {
		tabs, projects := planned()
		h := colWindow(t, tabs, projects, "p")
		h.m.SelectTab("b")
		withLatest(h, 1, "p1")
		if c == "asked before the link dropped" {
			h.m.SelectTab("f")
		}
		h.srv.take()
		h.m.link = linkReconnecting
		h.m.SelectTab("f")
		if got := forumSeens(h); len(got) != 0 {
			t.Fatalf("%s: sent %+v with no link", c, got)
		}
		h.update(reconnectedMsg{srv: h.srv})
		h.srv.take()
		withLatest(h, 1, "p1")
		if got := forumSeens(h); len(got) != 1 || got[0].Project != "p" {
			t.Errorf("%s: back, sent %+v, want one for p", c, got)
		}
		withLatest(h, 1, "p1")
		if got := forumSeens(h); len(got) != 0 {
			t.Errorf("%s: sent %+v again", c, got)
		}
	}
}

// Not sent isn't remembered, even when the link comes back with no
// reconnect seen here.
func TestForumSeenNotRememberedUnsent(t *testing.T) {
	tabs, projects := planned()
	h := colWindow(t, tabs, projects, "p")
	h.m.SelectTab("b")
	withLatest(h, 1, "p1")
	h.m.link = linkReconnecting
	h.m.SelectTab("f")
	if got := h.m.shell.list.forumAsked; len(got) != 0 {
		t.Errorf("remembers %+v, which was never sent", got)
	}
}

func TestHighlighted(t *testing.T) {
	h := keysWindow(t, "b")
	l := h.m.shell.list
	at := func(want string, harness bool, why string) {
		t.Helper()
		before, was := l.cursor, l.on
		if tab, hn := l.Highlighted(h.m); tab != want || hn != harness {
			t.Errorf("%s: Highlighted is %q, %v, want %q, %v", why, tab, hn, want, harness)
		}
		if l.cursor != before || l.on != was {
			t.Errorf("%s: Highlighted moved the cursor", why)
		}
	}
	h.plain()
	at("b", false, "on a session")
	cursorTo(t, h, "Project harness")
	at("m", true, "on the Harness row")
	cursorTo(t, h, "# Forum")
	at("f", false, "on the Forum row")
	cursorTo(t, h, "SESSIONS")
	at("", false, "on a heading")
	// The cursor's row has gone: it would be put on the nearest, c, and the
	// stored cursor stays where it was.
	cursorTo(t, h, "1C1")
	tabs, projects := planned()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: slices.DeleteFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == "c" }), Projects: projects, Project: "p"})
	if tab, _ := l.Highlighted(h.m); tab == "c" || tab == "" {
		t.Errorf("after the row went: Highlighted is %q", tab)
	}
	// Without focus it follows the open session.
	h.m.Focus(BlockTerminal)
	at("b", false, "without focus")

	// With the Session block focused it stays where it was, as the block is
	// about that row.
	h.m.Focus(BlockList)
	cursorTo(t, h, "Project harness")
	h.m.Focus(BlockSession)
	h.plain()
	at("m", true, "the Session block focused from the Harness row")
	h.m.Focus(BlockTerminal)
	h.plain()
	at("b", false, "the terminal focused after it")

	// A waiting harness row, with Everything picked.
	htabs, hprojects := harnessTabs()
	h = colWindow(t, htabs, hprojects, "p1")
	h.m.SelectEverything()
	h.m.Focus(BlockList) // else the cursor follows the harness the window opens on
	cursorTo(t, h, "Project harness · Three")
	if tab, hn := h.m.shell.list.Highlighted(h.m); tab != "mn" || !hn {
		t.Errorf("a waiting harness row: Highlighted is %q, %v, want mn, true", tab, hn)
	}
}

// How long a session has been working goes up as the tick comes, with
// nothing from the server.
func TestWorkingTimeGoesUpWithTheTick(t *testing.T) {
	tabs, projects := planned()
	h := colWindow(t, tabs, projects, "p")
	if !strings.Contains(col2Text(h), "◌7m") {
		t.Fatalf("no 7m on the working session:\n%s", col2Text(h))
	}
	h.m.now = func() time.Time { return colNow.Add(5 * time.Minute) }
	h.update(workingTickMsg{})
	if !strings.Contains(col2Text(h), "◌12m") {
		t.Errorf("the working time isn't 12m five minutes later:\n%s", col2Text(h))
	}
}

// Each source of attention has its own mark on a row: the agent's flag ✦, the
// decisions plugin ◆, and both when both are set.
func TestRowMarksEachAttentionSource(t *testing.T) {
	agent := protocol.Attention{Source: "agent", Text: "stuck", Mark: "✦"}
	plug := protocol.Attention{Source: "decisions", Text: "blocked", Mark: "◆"}
	for _, c := range []struct {
		name string
		t    protocol.TabInfo
		want string
	}{
		{"blocked on a decision", protocol.TabInfo{State: "done", Attention: []protocol.Attention{plug}}, "◆"},
		{"flagged by the agent", protocol.TabInfo{State: "done", Look: "stuck", Attention: []protocol.Attention{agent}}, "✦"},
		{"both", protocol.TabInfo{State: "done", Look: "stuck", Attention: []protocol.Attention{agent, plug}}, "✦◆"},
		{"working and blocked", protocol.TabInfo{State: "working", Attention: []protocol.Attention{plug}}, "◌◆"},
	} {
		_, right := stateRight(c.t, colNow)
		if right != c.want {
			t.Errorf("%s: the row says %q, want %q", c.name, right, c.want)
		}
	}
}

// What the main agent is doing now is there, and its summary isn't, as that
// was read as what the project is about. The strip gives it one row.
func TestProjectSaysWhatItsMainAgentIsDoing(t *testing.T) {
	tabs, projects := planned()
	tabs[1].Record = &protocol.SessionRecord{Summary: "9 of 12 workstreams done.", Now: "esc back to Claude (5J1) and the text box (5K1)."}
	h := colWindow(t, tabs, projects, "p")
	var got []string
	for _, r := range harnessTexts(colRows(h)) {
		got = append(got, r.Left)
	}
	want := []string{"Now: esc back to Claude (5J1) and", "the text box (5K1)."}
	if !slices.Equal(got, want) {
		t.Errorf("wide: %q, want %q", got, want)
	}
	h.update(tea.WindowSizeMsg{Width: 130, Height: 40})
	if !h.m.narrow() {
		t.Fatal("130 wide isn't the strip")
	}
	if rows := harnessTexts(colRows(h)); len(rows) != 1 || !strings.HasPrefix(rows[0].Left, "Now: esc back") {
		t.Errorf("strip: %+v", rows)
	}
}

// The Forum row calls the user's own post "you", not by its stored key.
func TestForumRowCallsTheUserYou(t *testing.T) {
	tabs, projects := planned()
	projects[0].ForumLatest = &protocol.ForumPost{From: "A", Text: "go with 409"}
	rowWith(t, colRows(colWindow(t, tabs, projects, "p")), "# Forum · you: go with 409")
}

// The harness's row has the plugins' badges a session's row does.
func TestHarnessRowShowsPluginBadges(t *testing.T) {
	tabs, projects := planned()
	i := tabIndex(tabs, projects[0].Main)
	tabs[i].Decorations = []protocol.Decoration{{Plugin: decisionsPlugin, Slot: "tab.badge", Text: "◆ 2", Style: "needs-you"}}
	tabs[i].Attention = []protocol.Attention{{Source: decisionsPlugin, Mark: "◆", Text: "blocked on a decision"}}
	h := colWindow(t, tabs, projects, "p")
	r := rowWith(t, colRows(h), projectHarnessName)
	if !strings.Contains(r.Right, "◆ 2") || strings.Count(r.Right, "◆") != 1 {
		t.Errorf("the harness row has %q at its right, want one ◆ 2", r.Right)
	}
}
