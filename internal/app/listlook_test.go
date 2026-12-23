package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// ago is n minutes before the tests' clock, in unix seconds.
func colAgo(n int) int64 { return sec(colNow.Add(-time.Duration(n) * time.Minute)) }

// clockAt is h:m on the tests' day, in unix seconds.
func clockAt(h, m int) int64 { return sec(time.Date(2026, 12, 15, h, m, 0, 0, time.Local)) }

// badge is the decisions plugin's badge with text.
func badge(text string) []protocol.Decoration {
	return []protocol.Decoration{{Plugin: "decisions", Slot: "tab.badge", Text: text, Style: "accent"}}
}

// boardSessions are the ten sessions of boards S05 and S11.
func boardSessions() []protocol.TabInfo {
	tabs := []protocol.TabInfo{
		{ID: "1A1", Title: "Sending you can see", State: "working", Since: colAgo(7), ContextUsed: 41, ContextWindow: 100},
		{ID: "1C1", Title: "Popover float", State: "working"},
		{ID: "5J1", Title: "Esc back to Claude", State: "needs_you", Decorations: badge("◆1")},
		{ID: "5K1", Title: "Text box", State: "working", Since: colAgo(2), ContextUsed: 38, ContextWindow: 100, Decorations: badge("◆1")},
		{ID: "1B1", Title: "Session records", State: "done"},
		{ID: "2D1", Title: "Overlay", State: "done"},
		{ID: "2E1", Title: "Clarity check", State: "done"},
		{ID: "2F1", Title: "Dashboard", State: "done"},
		{ID: "3G1", Title: "Floating panel", State: "done"},
		{ID: "4H1", Title: "Integration", State: "done"},
	}
	for i := range tabs {
		tabs[i].Key, tabs[i].Name, tabs[i].Kind = tabs[i].ID, tabs[i].Title, "claude"
		tabs[i].ProjectID, tabs[i].Repo, tabs[i].Colour = "dr", "/r/inout", "#7dcfff"
	}
	return tabs
}

// decisionsWindow is boards S05 and S11: Decisions revamp with sessions,
// open on tab on.
func decisionsWindow(t *testing.T, sessions []protocol.TabInfo, on string) *harness {
	t.Helper()
	tabs := append([]protocol.TabInfo{
		{ID: "f", Kind: "forum", Name: "forum", ProjectID: "dr"},
		{ID: "m", Key: "main", Name: "main", Kind: "claude", ProjectID: "dr", State: "working", Since: colAgo(4),
			Record: &protocol.SessionRecord{Summary: "9 of 12 workstreams done.", Now: "esc back to Claude (5J1) and the text box (5K1)."}},
	}, sessions...)
	h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "dr", Name: "Decisions revamp", Repo: "/r/inout", Main: "m",
		Working: 3, NeedsYou: 1, Done: 6, ForumNew: 3,
		ForumLatest: &protocol.ForumPost{From: "5K1 Text box", Text: "text box contract"}}}, "dr")
	h.m.SelectTab(on)
	h.srv.take()
	return h
}

// busySessions is boardSessions and twenty-six more done ones: with 36
// sessions the list is longer than column 2, whatever height the Session
// block is.
func busySessions() []protocol.TabInfo {
	tabs := boardSessions()
	for i := range 26 {
		id := fmt.Sprintf("6L%d", i+1)
		tabs = append(tabs, protocol.TabInfo{ID: id, Key: id, Name: id + " Follow-up " + fmt.Sprint(i+1), Title: "Follow-up " + fmt.Sprint(i+1), Kind: "claude",
			ProjectID: "dr", Repo: "/r/inout", Colour: "#7dcfff", State: "done"})
	}
	return tabs
}

// everythingWindow is board S01: thirteen projects in four repos, two
// sessions waiting, four working and two finished, with Everything picked.
func everythingWindow(t *testing.T) *harness {
	t.Helper()
	var projects []protocol.ProjectInfo
	for i, p := range []struct{ name, repo string }{
		{"InOut", "inout"}, {"Decisions", "inout"}, {"InOut plugins", "inout"}, {"InOut redesign", "inout"},
		{"AB-616", "kitchen-timer"}, {"RFC-117", "kitchen-timer"}, {"AB-478", "kitchen-timer"}, {"Dev Env", "kitchen-timer"},
		{"Factory", "factory-game"}, {"General", ""}, {"book-clue", ""}, {"AB-430", ""}, {"AB-887", ""},
	} {
		info := protocol.ProjectInfo{ID: fmt.Sprint("p", i), Name: p.name}
		if p.repo != "" {
			info.Repo = "/r/" + p.repo
		}
		projects = append(projects, info)
	}
	tabs := []protocol.TabInfo{
		{ID: "th", Role: "harness", Name: "harness", Kind: "claude", State: "done", Since: clockAt(11, 42)},
		{ID: "5J1", Key: "5J1", Title: "Esc back", ProjectID: "p1", State: "needs_you", Since: colAgo(2), Created: 1},
		{ID: "R1", Key: "R1", Title: "release.sh", ProjectID: "p10", State: "done", Look: "no tag", Since: colAgo(9), Created: 2, Decorations: badge("◆3")},
		{ID: "5K1", Key: "5K1", Title: "Text box", ProjectID: "p1", State: "working", Since: colAgo(2), Created: 3},
		{ID: "1A1", Key: "1A1", Title: "Sending", ProjectID: "p1", State: "working", Since: colAgo(7), Created: 4},
		{ID: "1C1", Key: "1C1", Title: "Popover", ProjectID: "p1", State: "working", Created: 5},
		{ID: "6.1", Key: "6.1", Title: "Panels", ProjectID: "p8", State: "working", Since: colAgo(60), Created: 6},
		{ID: "2F1", Key: "2F1", Title: "Dashboard", ProjectID: "p1", State: "done", Since: clockAt(10, 58), Created: 7},
		{ID: "hb", Title: "Home by repo", ProjectID: "p0", State: "done", Since: clockAt(10, 31), Created: 8},
		{ID: "ma", Key: "main", Name: "main", ProjectID: "p5", State: "working", Since: colAgo(30), Created: 9},
		{ID: "mg", Key: "main", Name: "main", ProjectID: "p9", State: "done", Since: clockAt(10, 12), Created: 10},
	}
	for i := range tabs {
		tabs[i].Kind = "claude"
		if tabs[i].Name == "" {
			tabs[i].Name = tabs[i].Title
		}
	}
	h := colWindow(t, tabs, projects, "")
	h.m.SelectEverything()
	return h
}

// Column 2 against its boards, at 200×50.
func TestLookColumn2(t *testing.T) {
	t.Run("S01", func(t *testing.T) {
		golden(t, everythingWindow(t), "col2-S01-everything")
	})
	t.Run("S02", func(t *testing.T) {
		tabs := []protocol.TabInfo{
			{ID: "f", Kind: "forum", Name: "forum", ProjectID: "sd"},
			{ID: "m", Key: "main", Name: "main", Kind: "claude", ProjectID: "sd", State: "done", Since: clockAt(11, 30),
				Record: &protocol.SessionRecord{Now: "PR 65 review answered; waiting on the 1C prompt to finish."}},
		}
		for i, name := range []string{"Session policy prompt 1C", "Expired sign-in prompt 1B", "PR 65 approach review",
			"1D-runbook.md", "AB-887 forced reauth", "AB-494 integration prompt", "ADR notes"} {
			tab := protocol.TabInfo{ID: fmt.Sprint("s", i), Name: name, Kind: "claude", ProjectID: "sd", State: "done",
				Repo: "/r/kitchen-timer", Colour: "#ff7eb6"}
			if i == 0 {
				tab.State, tab.Since = "working", colAgo(180)
			}
			tabs = append(tabs, tab)
		}
		h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "sd", Name: "AB-616 Session policy", Repo: "/r/kitchen-timer", Main: "m",
			Working: 1, Done: 6, ForumLatest: &protocol.ForumPost{From: "decision", Text: "idle timeout 30m"}}}, "sd")
		h.m.SelectTab("s0")
		h.m.Focus(BlockProjects)
		golden(t, h, "col2-S02-project-unfocused")
	})
	t.Run("S05", func(t *testing.T) {
		golden(t, decisionsWindow(t, boardSessions(), "5K1"), "col2-S05-project")
	})
	t.Run("S11", func(t *testing.T) {
		// Row 20 of the list is the seventh session.
		h := decisionsWindow(t, busySessions(), "2E1")
		h.m.Focus(BlockSession)
		h.plain()
		if l := h.m.shell.list; l.cursor != 19 {
			t.Fatalf("the cursor is on row %d, want the 20th", l.cursor+1)
		}
		h.m.shell.list.Wheel(h.m, wheelstep.Lines())
		golden(t, h, "col2-S11-scrolled")
	})
	t.Run("W1", func(t *testing.T) {
		h := colWindow(t, []protocol.TabInfo{{ID: "m", Key: "main", Name: "main", Kind: "claude", ProjectID: "be", State: "working"}},
			[]protocol.ProjectInfo{{ID: "be", Name: "Billing exports", Main: "m", Working: 1}}, "be")
		golden(t, h, "col2-W1-empty-project")
	})
	t.Run("S13", func(t *testing.T) {
		h := colWindow(t, []protocol.TabInfo{{ID: "th", Role: "harness", Name: "harness", Kind: "claude", State: "done"}}, nil, "")
		h.m.SelectEverything()
		golden(t, h, "col2-S13-no-projects")
	})
	t.Run("W3 rename", func(t *testing.T) {
		h := decisionsWindow(t, boardSessions(), "5K1")
		h.m.Focus(BlockList)
		cursorTo(t, h, "5J1")
		h.press("r")
		golden(t, h, "col2-W3-rename")
	})
	t.Run("W3 move", func(t *testing.T) {
		h := moveWindow(t, "5K1")
		cursorTo(t, h, "5J1")
		h.press("m")
		golden(t, h, "col2-W3-move")
		// As the board has it, with the filter typed.
		h.press("a", "b", "-")
		golden(t, h, "col2-W3-move-filtered")
	})
	t.Run("top level", func(t *testing.T) {
		h := colWindow(t, topTabs(), []protocol.ProjectInfo{{ID: "p", Name: "InOut"}}, "")
		h.m.SelectTab("l1")
		golden(t, h, "col2-top-level")
	})
}

// topTabs is the top level with two loose tabs and a floating space over
// the harness, a Claude working in it.
func topTabs() []protocol.TabInfo {
	return []protocol.TabInfo{
		{ID: "th", Role: "harness", Name: "harness", Kind: "claude", State: "done"},
		{ID: "l1", Name: "zsh", Kind: "shell"},
		{ID: "l2", Name: "look at the logs", Kind: "claude", State: "working", Since: colAgo(3)},
		{ID: "fs", Name: "claude", Kind: "claude", FloatOf: "th", State: "working"},
	}
}

// listCell is column 2's inside, row y, as it's drawn.
func listCell(h *harness, y int) string { return strings.Split(col2Text(h), "\n")[y+1] }

func TestScrollKeepsCursorInView(t *testing.T) {
	h := decisionsWindow(t, busySessions(), "1A1")
	h.m.Focus(BlockList)
	l := h.m.shell.list
	inView := func(after string) {
		t.Helper()
		h.plain()
		height, _ := l.height(h.m)
		if l.cursor < l.top || l.cursor >= l.top+height {
			t.Fatalf("after %s the cursor is on row %d with rows %d to %d shown", after, l.cursor, l.top, l.top+height-1)
		}
	}
	inView("opening")
	if l.top != 0 {
		t.Fatalf("the list starts scrolled to %d", l.top)
	}
	h.press("G")
	inView("G")
	if l.top == 0 {
		t.Fatal("G didn't scroll a list longer than the column")
	}
	if !strings.Contains(col2Text(h), "6L26") {
		t.Fatalf("the last session isn't drawn:\n%s", col2Text(h))
	}
	for range 25 {
		h.press("k")
		inView("k")
	}
	// The top row to land on is under the summary, which shows again too.
	h.press("g", "g")
	inView("gg")
	if l.top != 0 {
		t.Fatalf("gg left the list scrolled to %d, its summary out of sight", l.top)
	}
	// Wrapped text above the cursor changes how many rows there are: the
	// cursor stays on its row, in sight.
	h.press("G")
	inView("G again")
	on := l.rows(h.m)[l.cursor].Tab
	h.m.allTabs[1].Record = &protocol.SessionRecord{Now: "short"}
	inView("a shorter harness line")
	if got := l.rows(h.m)[l.cursor].Tab; got != on {
		t.Fatalf("the cursor moved from %s to %s when a row above it went", on, got)
	}
}

func TestScrollBarDrawn(t *testing.T) {
	h := decisionsWindow(t, busySessions(), "1A1")
	height, _ := h.m.shell.list.height(h.m)
	bar := func() string {
		out := ""
		for y := range height {
			out += string([]rune(listCell(h, y))[35])
		}
		return out
	}
	if got := bar(); !strings.HasPrefix(got, "┃") || !strings.HasSuffix(got, "│") {
		t.Errorf("at the top the bar is %q", got)
	}
	h.m.Focus(BlockList)
	h.press("G")
	if got := bar(); !strings.HasPrefix(got, "│") || !strings.HasSuffix(got, "┃") {
		t.Errorf("at the bottom the bar is %q", got)
	}
	// The harness's words are wrapped clear of the bar, not cut by it.
	h.press("g", "g")
	if text := col2Text(h); !strings.Contains(text, "Now: esc back to Claude") || !strings.Contains(text, "the text box (5K1)") || strings.Contains(text, "and…") {
		t.Errorf("the summary under the bar:\n%s", text)
	}
	h = decisionsWindow(t, boardSessions(), "1A1")
	if strings.Contains(col2Text(h), "┃") {
		t.Errorf("a bar on a list that fits:\n%s", col2Text(h))
	}
}

// The colours: the open row's mark and the project's name in its repo's
// colour, states in theirs, done rows dim, and the cursor's row with the
// selected background only while column 2 has focus.
func TestLookColumn2Colours(t *testing.T) {
	h := decisionsWindow(t, boardSessions(), "5K1")
	th := theme.Default()
	repo := lipgloss.Color("#7dcfff")
	buf := screenOfView(h)
	// at finds text anywhere, so each is looked for in column 2's list.
	cell := func(text string) (int, int) {
		t.Helper()
		for y, row := range columnText(h, 33, 35) {
			if i := strings.Index(row, text); i >= 0 {
				return 33 + len([]rune(row[:i])), y
			}
		}
		t.Fatalf("%q isn't in column 2:\n%s", text, col2Text(h))
		return 0, 0
	}
	x, y := cell("Decisions revamp")
	wantCell(t, buf, "the project's name", x, y, quieter(repo, th.Muted), nil)
	x, y = cell("5K1 Text box")
	if got := buf.CellAt(33, y); got.Content != "▎" {
		t.Errorf("the open row starts %q, want ▎", got.Content)
	}
	wantCell(t, buf, "the open row's mark", 33, y, th.Focus, th.Open)
	wantCell(t, buf, "its number", 34, y, th.Muted, nil)
	wantCell(t, buf, "its title", x, y, th.Text, nil)
	if c := buf.CellAt(x, y); sameColour(c.Style.Bg, th.Selected) {
		t.Error("the open row is highlighted without focus")
	}
	x, y = cell("◌2m")
	wantCell(t, buf, "◌", x, y, th.Working, nil)
	x, y = cell("38%")
	wantCell(t, buf, "the context", x, y, th.Muted, nil)
	_, y = cell("5J1 Esc")
	x = 33 + 34
	wantCell(t, buf, "●", x, y, th.NeedsYou, nil)
	x, y = cell("1B1 Session")
	wantCell(t, buf, "a done row", x, y, th.Muted, nil)
	wantCell(t, buf, "its ✓", 33+34, y, th.Done, nil)

	h.m.Focus(BlockList)
	buf = screenOfView(h)
	x, y = cell("5K1 Text box")
	wantCell(t, buf, "the cursor's title", x, y, th.Text, th.Selected)
	wantCell(t, buf, "the gap in the cursor's row", x+14, y, nil, th.Selected)
	wantCell(t, buf, "the cursor row's end", 33+34, y, th.Muted, th.Selected)
}

// Nested sessions are indented two cells a level, their numbers in line.
func TestNestedRowsIndented(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "m", Key: "main", ProjectID: "p"},
		{ID: "top", Key: "1A1", Title: "Top", ProjectID: "p", Parent: "m"},
		{ID: "kid", Key: "1A2", Title: "Kid", ProjectID: "p", Parent: "top"},
		{ID: "grand", Key: "1A3", Title: "Grand", ProjectID: "p", Parent: "kid"},
	}
	h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "P", Main: "m"}}, "p")
	for _, want := range []string{"1 1A1 Top", "2   1A2 Kid", "3     1A3 Grand"} {
		if !strings.Contains(col2Text(h), want) {
			t.Errorf("no %q in:\n%s", want, col2Text(h))
		}
	}
}

// A folded heading is drawn ▸ and what's under it goes, from every reader
// of the rows; the same heading in another project stays open.
func TestFoldedRows(t *testing.T) {
	h := decisionsWindow(t, boardSessions(), "5K1")
	l := h.m.shell.list
	l.folded = map[string]bool{foldKey(h.m, "sessions"): true}
	for _, r := range colRows(h) {
		if r.Kind == lrSession {
			t.Fatalf("a session under a folded heading: %+v", r)
		}
	}
	text := col2Text(h)
	if !strings.Contains(text, "▸ SESSIONS 10") || strings.Contains(text, "1A1 Sending") {
		t.Fatalf("folded:\n%s", text)
	}
	h.m.project = "other"
	if l.folded[foldKey(h.m, "sessions")] {
		t.Error("folding in one project folded another")
	}
}

// A long title is cut with … and leaves the state whole at the right.
func TestLongTitleCut(t *testing.T) {
	tabs, projects := planned()
	tabs[3].Title = strings.Repeat("long ", 20)
	tabs[3].Name = "1B1 " + tabs[3].Title
	h := colWindow(t, tabs, projects, "p")
	row := ""
	for _, r := range columnText(h, 33, 35) {
		if strings.Contains(r, "1B1") {
			row = r
		}
	}
	if !strings.Contains(row, "…") || !strings.HasSuffix(row, " ◌7m 41%") || len([]rune(row)) != 35 {
		t.Errorf("row %q, want the title cut and ◌7m 41%% at the right edge", row)
	}
}

// Only the counts row is drawn as counts: the harness's own words that
// look like them are plain text.
func TestCountsRowIsItsOwnKind(t *testing.T) {
	h := decisionsWindow(t, boardSessions(), "5K1")
	m, base := h.m, lipgloss.NewStyle()
	if r := rowWith(t, colRows(h), "◌3"); r.Kind != lrCounts || m.listText(r, base) != m.stateText(r.Left, base) {
		t.Errorf("the counts row: %+v", r)
	}
	words := listRow{Kind: lrText, Left: "◌3 ●1"}
	if got, want := m.listText(words, base), base.Foreground(m.theme.Text).Render(words.Left); got != want {
		t.Errorf("text like counts is drawn %q, want %q", got, want)
	}
	every := everythingWindow(t)
	if r := rowWith(t, colRows(every), "◌5"); r.Kind != lrCounts {
		t.Errorf("Everything's counts row: %+v", r)
	}
}
