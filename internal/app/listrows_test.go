package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// keyedWindow is planned's project at 200×50 with the keys in over, and a
// main harness.
func keyedWindow(t *testing.T, over map[string]string, change func(tabs []protocol.TabInfo, p *protocol.ProjectInfo)) *harness {
	t.Helper()
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	s := testSettings(t)
	s.Keys = over
	tabs, projects := planned()
	tabs = append(tabs, protocol.TabInfo{ID: "bd", Kind: "board", Name: "board", ProjectID: "p"},
		protocol.TabInfo{ID: "nt", Kind: "notes", Name: "Notes", ProjectID: "p"},
		protocol.TabInfo{ID: "th", Role: "harness", Name: "harness", Kind: "claude"})
	if change != nil {
		change(tabs, &projects[0])
	}
	h := startWith(t, Options{Settings: s, AppState: paths.AppState()}, 200, 50, nil)
	h.m.now = func() time.Time { return colNow }
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p"})
	h.m.SelectTab("b")
	h.srv.take()
	return h
}

// allStale marks every tab as on an older build.
func allStale(tabs []protocol.TabInfo, _ *protocol.ProjectInfo) {
	for i := range tabs {
		tabs[i].Stale = true
	}
}

// drawnRow is the first row of column 2 whose text starts with prefix, as
// it's drawn w cells wide.
func drawnRow(t *testing.T, h *harness, prefix string, w int) string {
	t.Helper()
	return ansi.Strip(h.m.drawListRow(rowWith(t, colRows(h), prefix), w, true, false, false))
}

// wantEnds fails unless row starts and ends with these, its spaces apart.
func wantEnds(t *testing.T, what, row, start, end string) {
	t.Helper()
	got := strings.TrimSpace(row)
	if !strings.HasPrefix(got, start) || !strings.HasSuffix(got, end) {
		t.Errorf("%s: %q, want %q ... %q", what, row, start, end)
	}
}

func lineWith(t *testing.T, lines []string, text string) string {
	t.Helper()
	i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, text) })
	if i < 0 {
		t.Fatalf("no row has %q:\n%s", text, strings.Join(lines, "\n"))
	}
	return lines[i]
}

func TestHarnessRowsSayWhichTheyAre(t *testing.T) {
	h := keyedWindow(t, nil, func(tabs []protocol.TabInfo, _ *protocol.ProjectInfo) { tabs[1].State = "" })
	wantEnds(t, "column 1", strings.Trim(lineWith(t, h.col1(), "✳"), "│"), "1 ✳ Main harness", "^⇧space")
	if row := drawnRow(t, h, "Project harness", 24); strings.TrimSpace(row) != "✳ Project harness   ^⇧s" {
		t.Errorf("column 2 at 24 cells: %q", row)
	}
	row := ansi.Strip(h.m.shell.projects.draw(h.m, h.m.col1Rows()[0], 25, false))
	wantEnds(t, "column 1 at 25 cells", row, "1 ✳ Main harness", "^⇧space")
}

// With a state too, the project's harness row gives up its mark before its
// name is cut, and the cut name still says which harness it is.
func TestProjectHarnessRowShortOfRoom(t *testing.T) {
	h := keyedWindow(t, nil, allStale)
	for w, want := range map[int]string{
		28: " ✳ ↻ Project harness ^⇧s ◌4m",
		27: " ✳ Project harness  ^⇧s ◌4m",
		26: " ✳ Project harness ^⇧s ◌4m",
		24: " ✳ Project harn… ^⇧s ◌4m",
	} {
		if row := drawnRow(t, h, "Project harness", w); row != want {
			t.Errorf("at %d cells: %q, want %q", w, row, want)
		}
	}
}

// The project's name is cut before the word that says which harness it is.
func TestListedHarnessesSayWhichTheyAre(t *testing.T) {
	tabs, projects := harnessTabs()
	h := colWindow(t, tabs, projects, "p1")
	h.m.SelectEverything()
	if got := drawnRow(t, h, "Project harness · Three", 24); !strings.Contains(got, "Project harness ·") {
		t.Errorf("a project's harness at 24 cells: %q", got)
	}
	if got := rowWith(t, colRows(h), "Main harness").Left; got != "Main harness" {
		t.Errorf("the main harness is listed as %q", got)
	}

	// Column 1's waiting rows.
	stay := s01Tabs()
	for i, tab := range stay {
		if tab.ID == "dm" || i == 0 {
			stay[i].State, stay[i].Since = "needs_you", col1Now.Unix()-3600
		}
	}
	h = col1Window(t, s01Projects(), stay, "5j1")
	wantEnds(t, "waiting in a project", strings.Trim(lineWith(t, h.col1(), "● Project"), "│"), "● Project harness · Decisi", "1h")
	if row := lineWith(t, h.col1(), "● Main"); strings.Contains(row, "Top level") {
		t.Errorf("the main harness waiting: %q", row)
	}
}

func TestFixedRowsShowTheirKeys(t *testing.T) {
	post := func(n int) func([]protocol.TabInfo, *protocol.ProjectInfo) {
		return func(_ []protocol.TabInfo, p *protocol.ProjectInfo) {
			p.ForumLatest, p.ForumNew = &protocol.ForumPost{From: "5K1", Text: "hi"}, n
			p.BoardTodo = n
		}
	}
	for _, c := range []struct {
		what                         string
		over                         map[string]string
		change                       func([]protocol.TabInfo, *protocol.ProjectInfo)
		harness, forum, board, notes string
	}{
		{"nothing in them", nil, nil, "^⇧s ◌4m", "^b f", "^b B", "^⇧e"},
		{"a post that isn't new", nil, post(0), "^⇧s ◌4m", "^b f", "^b B", "^⇧e"},
		{"something new", nil, post(3), "^⇧s ◌4m", "3 new", "3 · 0", "^⇧e"},
		{"keys of A's own", map[string]string{"harness": "", "forum": "ctrl+alt+f", "board": "ctrl+alt+b", "notes": ""}, nil, "^b S ◌4m", "^⌥f", "^⌥b", "^b e"},
	} {
		rows := colRows(keyedWindow(t, c.over, c.change))
		for _, w := range []struct{ row, want string }{{"Project harness", c.harness}, {"# Forum", c.forum}, {"Board", c.board}, {"Notes", c.notes}} {
			if got := rowWith(t, rows, w.row).Right; got != w.want {
				t.Errorf("%s: %s has %q, want %q", c.what, w.row, got, w.want)
			}
		}
	}
	h := keyedWindow(t, map[string]string{"top-harness": ""}, nil)
	wantEnds(t, "the main harness with no direct key", strings.Trim(lineWith(t, h.col1(), "✳"), "│"), "1 ✳ Main harness", "^b space")
}

func TestNewHintFollowsTheKey(t *testing.T) {
	for _, c := range []struct {
		over map[string]string
		want string
	}{{nil, "^t +new"}, {map[string]string{"new-tab": "ctrl+n"}, "^n +new"}, {map[string]string{"new-tab": ""}, "^b t +new"}} {
		if got := rowWith(t, colRows(keyedWindow(t, c.over, nil)), "SESSIONS").Right; got != c.want {
			t.Errorf("with %v: %q, want %q", c.over, got, c.want)
		}
	}
}

func TestStaleTabsAreMarked(t *testing.T) {
	if h := keyedWindow(t, nil, nil); strings.Contains(h.plain(), staleMark) {
		t.Errorf("a mark with no tab on an older build:\n%s", h.plain())
	}
	h := keyedWindow(t, nil, allStale)
	col2 := columnText(h, 32, 37)
	for _, want := range []string{"✳ ↻ Project harness", "# ↻ Forum", "☐ ↻ Board", "✎ ↻ Notes", "1 ↻ 1B1 Working one", "2 ↻ 1C1 Needs me", "3 ↻ 1A1 Sending"} {
		lineWith(t, col2, want)
	}
	lineWith(t, h.col1(), "1 ✳ ↻ Main harness")

	buf := screenOfView(h)
	y := slices.IndexFunc(col2, func(l string) bool { return strings.Contains(l, "↻ 1B1") })
	x := 32 + len([]rune(col2[y][:strings.Index(col2[y], "↻")]))
	wantCell(t, buf, "the mark", x, y, theme.Default().Muted, nil)

	h.m.SelectEverything()
	lineWith(t, columnText(h, 32, 37), "◌ ↻ Project harness · Dec")

	// The strip is as it was.
	h.m.SelectProject("p")
	h.resize(130, 50)
	if strip := strings.Join(h.leftOf(10), "\n"); strings.Contains(strip, staleMark) || !strings.Contains(strip, "✳ Hns") {
		t.Errorf("the strip:\n%s", strip)
	}
}

// A row short of room gives up its mark first. Its right is then cut from
// the end, as on a row with no mark: the decisions at its start stay longest.
func TestStaleMarkGivesWayFirst(t *testing.T) {
	window := func(stale bool) *harness {
		return keyedWindow(t, nil, func(tabs []protocol.TabInfo, p *protocol.ProjectInfo) {
			tabs[3].Decorations = badge("◆1")
			if stale {
				allStale(tabs, p)
			}
		})
	}
	h, plain := window(true), window(false)
	// The right is "◆1 ◌7m 41%", 10 cells, the mark 2, and the left keeps 12.
	if row := drawnRow(t, h, "1B1", 24); !strings.Contains(row, staleMark) || !strings.HasSuffix(row, " ◆1 ◌7m 41%") {
		t.Errorf("at 24 cells: %q, want the mark and all of the right", row)
	}
	for w, right := range map[int]string{23: " ◆1 ◌7m 41%", 22: " ◆1 ◌7m 41%", 21: " ◆1 ◌7m 4…", 18: " ◆1 ◌7…", 15: " ◆1…"} {
		row := drawnRow(t, h, "1B1", w)
		if !strings.HasSuffix(row, right) || row != drawnRow(t, plain, "1B1", w) {
			t.Errorf("at %d cells: %q, want it to end %q, as with no mark", w, row, right)
		}
	}
}

// Column 1's main harness row gives up the mark, then its key, and its
// state stays with its whole name.
func TestMainHarnessRowShortOfRoom(t *testing.T) {
	h := keyedWindow(t, nil, func(tabs []protocol.TabInfo, p *protocol.ProjectInfo) {
		allStale(tabs, p)
		tabs[len(tabs)-1].State = "done"
	})
	for w, want := range map[int]string{
		29: " 1 ✳ ↻ Main harness ^⇧space ✓",
		28: " 1 ✳ Main harness  ^⇧space ✓",
		27: " 1 ✳ Main harness ^⇧space ✓",
		26: " 1 ✳ Main harness        ✓",
		19: " 1 ✳ Main harness ✓",
	} {
		if row := ansi.Strip(h.m.shell.projects.draw(h.m, h.m.col1Rows()[0], w, false)); row != want {
			t.Errorf("at %d cells: %q, want %q", w, row, want)
		}
	}
}

func TestReloadAllSaysHowManyAreOlder(t *testing.T) {
	label := func(tabs []protocol.TabInfo) string {
		h := start(t, testSettings(t), 120, 30, tabs)
		h.press("ctrl+alt+p")
		typeText(h, "Reload all tabs")
		for _, it := range h.m.paletteResults() {
			if it.action == keys.ReloadAllTabs {
				return it.label
			}
		}
		t.Fatal("no row reloads every tab")
		return ""
	}
	float := protocol.TabInfo{ID: "fa", Name: "zsh", Kind: "shell", FloatOf: "a", Stale: true}
	for _, c := range []struct {
		tabs []protocol.TabInfo
		want string
	}{
		{staleTabs[:1], "Update all tabs to the newest InOut"},
		{staleTabs, "Update all tabs to the newest InOut · 2 on an older build"},
		{append(slices.Clone(staleTabs), float), "Update all tabs to the newest InOut · 3 on an older build"}, // it reloads floats too
	} {
		if got := label(c.tabs); got != c.want {
			t.Errorf("%d tabs: %q, want %q", len(c.tabs), got, c.want)
		}
	}
}
