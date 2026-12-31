package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// col1Now is the time in the S01 fixture's window.
var col1Now = time.Unix(1_800_000_000, 0)

// s01Projects are S01's projects, the repos mixed up as they'd be made.
func s01Projects() []protocol.ProjectInfo {
	const in, cp, fg = "/src/inout", "/src/kitchen-timer", "/src/foundry-game-cardboard"
	return []protocol.ProjectInfo{
		{ID: "inout", Name: "InOut", Repo: in, Working: 1},
		{ID: "ab616", Name: "AB-616 Session policy", Repo: cp, Working: 1, Done: 6},
		{ID: "dec", Name: "Decisions revamp", Repo: in, Working: 3, NeedsYou: 1, Main: "dm"},
		{ID: "gen", Name: "General", Done: 1},
		{ID: "adr", Name: "RFC-117 Shopping API", Repo: cp, Working: 1},
		{ID: "plug", Name: "InOut plugins", Repo: in, Working: 1},
		{ID: "redes", Name: "InOut redesign", Repo: in, Working: 1},
		{ID: "ab478", Name: "AB-478 PR 65 review", Repo: cp, Working: 1},
		{ID: "dev", Name: "Dev Env tooling", Repo: cp, Done: 2},
		{ID: "fac", Name: "Foundry game", Repo: fg, Working: 2},
		{ID: "book", Name: "book-clue-dev catch-up", Flagged: 1},
		{ID: "ab430", Name: "AB-430 runbook", Done: 2},
		{ID: "tick", Name: "AB-478/AB-887 tickets", Done: 1},
		{ID: "old1", Name: "Old one", Archived: true}, {ID: "old2", Name: "Old two", Archived: true}, {ID: "old3", Name: "Old three", Archived: true},
	}
}

// s01Tabs are the tabs S01 needs: enough for its waiting rows, its counts
// and each project to have somewhere to land.
func s01Tabs() []protocol.TabInfo {
	tabs := []protocol.TabInfo{
		{ID: "h", Name: "harness", Kind: "claude", Role: "harness", State: "done"},
		{ID: "l1", Name: "zsh", Kind: "claude", State: "working"},
		{ID: "dm", Name: "main", Key: "main", Kind: "claude", ProjectID: "dec", Repo: "/src/inout", Colour: "#4fc1c9"},
		{ID: "5j1", Name: "5J1 Esc back to Claude", Key: "5J1", Kind: "claude", ProjectID: "dec", State: "needs_you", NeedsYou: "Allow?", Since: col1Now.Unix() - 120},
		{ID: "1a1", Name: "1A1 Sending", Key: "1A1", Kind: "claude", ProjectID: "dec", State: "working"},
		{ID: "r1", Name: "R1 release.sh", Key: "R1", Kind: "claude", ProjectID: "book", State: "done", Look: "can't find the tag", LookAt: col1Now.Unix() - 540},
	}
	for _, p := range []string{"inout", "ab616", "gen", "adr", "plug", "redes", "ab478", "dev", "fac", "ab430", "tick"} {
		t := protocol.TabInfo{ID: p + "-1", Name: p, Kind: "claude", ProjectID: p}
		if slices.Contains([]string{"inout", "ab616", "adr", "plug", "redes", "ab478", "fac"}, p) {
			t.State = "working"
		}
		if p == "ab616" {
			t.Repo, t.Colour = "/src/kitchen-timer", "#e8955a"
		}
		tabs = append(tabs, t)
	}
	return tabs
}

// col1Window is a 200×50 window on tab on, with projects and tabs.
func col1Window(t *testing.T, projects []protocol.ProjectInfo, tabs []protocol.TabInfo, on string) *harness {
	t.Helper()
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	h := start(t, s, 200, 50, nil)
	h.m.now = func() time.Time { return col1Now }
	h.m.openOn = on
	h.tabs(projects, tabs, on)
	harnessAsTab(h, on)
	h.srv.take()
	return h
}

// tabs sends the window projects and tabs, in the project of tab on.
func (h *harness) tabs(projects []protocol.ProjectInfo, tabs []protocol.TabInfo, on string) {
	project := ""
	for _, t := range tabs {
		if t.ID == on {
			project = t.ProjectID
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: project})
}

// answer moves the window as the server would for what it last sent.
func (h *harness) answer() {
	h.t.Helper()
	for _, msg := range h.srv.take() {
		switch msg.Type {
		case protocol.TypeShow:
			if base := baseOf(msg); base != "" {
				h.tabs(h.m.projects, h.m.allTabs, base)
			}
		case protocol.TypeProject:
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: h.m.allTabs, Projects: h.m.projects, Project: msg.Project})
		}
	}
	h.srv.take()
}

func s01Window(t *testing.T, on string) *harness { return col1Window(t, s01Projects(), s01Tabs(), on) }

// col1 is column 1's rows on screen, 32 cells each, borders included.
func (h *harness) col1() []string {
	var out []string
	for _, r := range strings.Split(h.plain(), "\n") {
		out = append(out, ansi.Cut(r, 0, 32))
	}
	return out[:49]
}

// col1Golden compares column 1 and the bottom bar with the golden name.
func col1Golden(t *testing.T, h *harness, name string) {
	t.Helper()
	rows := strings.Split(h.plain(), "\n")
	got := strings.Join(append(h.col1(), strings.TrimRight(ansi.Cut(rows[49], 0, 69), " ")), "\n") + "\n"
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to write it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs:\n--- got\n%s--- want\n%s", name, got, want)
	}
}

func col1Labels(rows []col1Row) string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Label)
	}
	return strings.Join(out, "|")
}

// cursorLabel is the label of the Projects row the cursor is on.
func cursorLabel(h *harness) string {
	h.plain()
	r, _ := h.m.shell.projects.cursor(h.m.col1Rows())
	return r.Label
}

// withDecisions gives the window the decisions plugin's topbar text.
func withDecisions(h *harness, text string) {
	h.m.pluginsInfo(&protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: "decisions.overlay", Title: "Decisions", Plugin: "decisions"}},
		Keys:     []protocol.PluginKey{{Key: "ctrl+shift+d", Command: "decisions.overlay"}},
	})
	h.m.topbar = []protocol.Decoration{{Plugin: "decisions", Slot: "topbar", Text: text, Style: "needs-you", Command: "decisions.overlay"}}
}

func TestCol1RowsOrderAndNumbers(t *testing.T) {
	h := s01Window(t, "5j1")
	rows := h.m.col1Rows()
	want := "Main harness|Top level|inout|InOut|Decisions revamp|InOut plugins|InOut redesign|kitchen-timer|AB-616 Session policy|RFC-117 Shopping API|AB-478 PR 65 review|Dev Env tooling|foundry-game-cardboard|Foundry game|No repo|General|book-clue-dev catch-up|AB-430 runbook|AB-478/AB-887 tickets|Archived (3)"
	if got := col1Labels(rows); got != want {
		t.Fatalf("rows\n%s\nwant\n%s", got, want)
	}
	nums := map[string]int{"Main harness": 1, "InOut": 2, "Decisions revamp": 3, "AB-616 Session policy": 6, "Dev Env tooling": 9}
	for _, r := range rows {
		if r.Num != nums[r.Label] && nums[r.Label] != 0 || nums[r.Label] == 0 && r.Num > 0 && r.Label != "InOut plugins" && r.Label != "InOut redesign" && r.Label != "RFC-117 Shopping API" && r.Label != "AB-478 PR 65 review" {
			t.Errorf("%s is numbered %d", r.Label, r.Num)
		}
	}
	// Folding hides a repo's projects and changes nobody's number.
	h.m.col1Fold("repo:/src/inout")
	rows = h.m.col1Rows()
	if strings.Contains(col1Labels(rows), "Decisions revamp") || !strings.Contains(col1Labels(h.m.col1AllRows()), "Decisions revamp") {
		t.Fatalf("folded rows: %s", col1Labels(rows))
	}
	for _, r := range rows {
		if r.Label == "AB-616 Session policy" && r.Num != 6 {
			t.Errorf("AB-616 is %d with inout folded, want 6", r.Num)
		}
		// Folded, the heading adds up what's under it; unfolded, that shows itself.
		if r.Label == "inout" && (r.Counts != col1Counts{Working: 6, NeedsYou: 1} || !r.Folded) {
			t.Errorf("inout's heading: %+v", r)
		}
		if r.Label == "No repo" && r.Counts != (col1Counts{}) {
			t.Errorf("No repo's heading: %+v", r.Counts)
		}
		if r.Label == "foundry-game-cardboard" && r.Colour != nil {
			t.Error("a repo with no tab has a colour")
		}
	}
}

func TestCol1TopLevelCounts(t *testing.T) {
	h := s01Window(t, "5j1")
	if c := h.m.topLevelCounts(); c != (col1Counts{Working: 1}) {
		t.Errorf("top level %+v, want the one loose tab working and the harness left out", c)
	}
	h.tabs(s01Projects(), append(s01Tabs(),
		protocol.TabInfo{ID: "f1", Kind: "shell", FloatShell: true, Running: true},
		protocol.TabInfo{ID: "f2", Kind: "shell", FloatShell: true},
		protocol.TabInfo{ID: "f3", Kind: "shell", FloatOf: "5j1", Space: "notes/notes", Running: true}), "5j1")
	if c := h.m.topLevelCounts(); c.Working != 1 {
		t.Errorf("top level %+v, want a floating shell that's only running left out", c)
	}
}

// What the rows say is working comes to what the top bar says, a project's main
// agent and the main harness included, and a program left running isn't work.
func TestTheRowsAddUpToTheTopBar(t *testing.T) {
	h := colWindow(t, []protocol.TabInfo{
		{ID: "hn", Kind: "claude", Role: "harness", State: "working"},
		{ID: "loose", Kind: "claude", State: "working"},
		{ID: "main", Key: "main", Kind: "claude", ProjectID: "ra", State: "working"},
		{ID: "1A1", Key: "1A1", Kind: "claude", ProjectID: "ra", State: "working"},
		{ID: "srv", Kind: "shell", Running: true},
		{ID: "f1", Kind: "shell", FloatShell: true, Running: true, Command: "npm run dev"},
	}, []protocol.ProjectInfo{{ID: "ra", Name: "Recipe app", Repo: "/r/recipes", Main: "main", Working: 2}}, "ra")
	rows := 0
	for _, r := range h.m.col1AllRows() {
		if r.Kind == col1Harness || r.Kind == col1Top || r.Kind == col1Project {
			rows += r.Counts.Working
		}
	}
	if bar := h.m.sessionsWorking(); rows != 4 || bar != 4 {
		t.Errorf("the rows come to %d and the top bar says %d, want 4", rows, bar)
	}
}

func TestEverythingCounts(t *testing.T) {
	h := s01Window(t, "5j1")
	withDecisions(h, "◆3 ◇2")
	w, n, f, d := h.m.everythingCounts()
	if w != 9 || n != 1 || f != 1 || d != 3 {
		t.Errorf("counts %d %d %d %d, want 9 1 1 3", w, n, f, d)
	}
}

func TestAgeText(t *testing.T) {
	for d, want := range map[time.Duration]string{20 * time.Second: "now", 2 * time.Minute: "2m", 61 * time.Minute: "1h", 80 * time.Hour: "3d"} {
		if got := ageText(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

func TestCol1Goldens(t *testing.T) {
	t.Run("col1-s01", func(t *testing.T) {
		h := s01Window(t, "5j1")
		withDecisions(h, "◆3 ◇2")
		h.m.reads.Seen = h.m.now().UnixMilli()
		for i := range 24 {
			h.m.notesAll = append(h.m.notesAll, protocol.Notification{At: h.m.reads.Seen + int64(i) + 1})
		}
		h.m.Focus(BlockProjects)
		col1Golden(t, h, "col1-s01")
	})
	t.Run("col1-folded", func(t *testing.T) {
		h := s01Window(t, "5j1")
		h.m.Focus(BlockProjects)
		h.m.col1Fold("repo:/src/inout")
		col1Golden(t, h, "col1-folded")
	})
	t.Run("col1-unsure", func(t *testing.T) {
		projects := s01Projects()
		projects[7].RepoUnsure, projects[7].RepoSeen = true, []string{"/src/inout", "/src/book-clue-dev"}
		h := col1Window(t, projects, s01Tabs(), "5j1")
		h.m.Focus(BlockProjects)
		h.press("8")
		h.answer()
		col1Golden(t, h, "col1-unsure")
		if h.m.notice != "? InOut isn't sure of this project's repo. Tell the harness: inout or book-clue-dev" {
			t.Errorf("notice %q", h.m.notice)
		}
	})
	t.Run("col1-archived-open", func(t *testing.T) {
		h := s01Window(t, "5j1")
		h.m.Focus(BlockProjects)
		h.press("G", "enter", "j")
		col1Golden(t, h, "col1-archived-open")
	})
	t.Run("col1-new-row", func(t *testing.T) {
		h := s01Window(t, "5j1")
		h.m.Focus(BlockProjects)
		h.press("n")
		h.typed("Billing exp")
		col1Golden(t, h, "col1-new-row")
	})
	t.Run("col1-archive-question", func(t *testing.T) {
		h := s01Window(t, "5j1")
		h.m.Focus(BlockProjects)
		h.press("a")
		col1Golden(t, h, "col1-archive-question")
	})
	t.Run("col1-s13", func(t *testing.T) {
		h := col1Window(t, nil, s01Tabs()[:1], "h")
		h.m.Focus(BlockProjects)
		col1Golden(t, h, "col1-s13")
	})
}

// typed types text a key at a time.
func (h *harness) typed(text string) {
	for _, r := range text {
		h.update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// Every row is exactly as wide as the column, wide glyphs and long names
// included, and a long name never costs a row its counts.
func TestCol1RowsExactWidth(t *testing.T) {
	projects := s01Projects()
	projects[2].Name = "A very long project name indeed, and then some"
	projects[2].RepoUnsure = true
	h := col1Window(t, projects, s01Tabs(), "5j1")
	withDecisions(h, "◆12 ◇2")
	h.m.notesAll = []protocol.Notification{{At: h.m.now().UnixMilli() + 1}}
	h.m.archivedOpen = true
	for _, r := range h.m.col1Rows() {
		for _, sel := range []bool{false, true} {
			if got := h.m.shell.projects.draw(h.m, r, 30, sel); ansi.StringWidth(got) != 30 {
				t.Errorf("%s is %d wide", r.Label, ansi.StringWidth(got))
			}
		}
		if r.ID == "dec" {
			if got := ansi.Strip(h.m.shell.projects.draw(h.m, r, 30, false)); !strings.HasPrefix(got, "▎  3 A very long") || !strings.HasSuffix(got, "… ? ◌3 ●1") {
				t.Errorf("the long name's row: %q", got)
			}
		}
	}
	for i, row := range strings.Split(h.m.shell.everything.View(h.m, 30, 8, true), "\n") {
		if ansi.StringWidth(row) != 30 {
			t.Errorf("Everything's row %d is %d wide: %q", i, ansi.StringWidth(row), ansi.Strip(row))
		}
	}
}

// Purple means you: the needs-you counts are drawn in it, the working ones
// aren't, and a repo's heading is in the repo's colour.
func TestCol1Colours(t *testing.T) {
	h := s01Window(t, "5j1")
	buf := screenOfView(h)
	for y, row := range h.col1() {
		switch {
		case strings.Contains(row, "▾ inout"):
			wantCell(t, buf, "inout's arrow", 2, y, h.m.repoColour(protocol.TabInfo{Colour: "#4fc1c9"}), nil)
		case strings.Contains(row, "Decisions revamp "):
			wantCell(t, buf, "Decisions' ◌", 26, y, h.m.theme.Working, nil)
			wantCell(t, buf, "Decisions' ●", 29, y, h.m.theme.NeedsYou, nil)
			wantCell(t, buf, "Decisions' open mark", 1, y, h.m.theme.Focus, h.m.theme.Open)
		}
	}
}

// The heading of the group scrolled into is drawn over the first row, and
// the cursor is never under it.
func TestCol1StickyHeading(t *testing.T) {
	var projects []protocol.ProjectInfo
	for i := range 60 {
		projects = append(projects, protocol.ProjectInfo{ID: "p" + string(rune('A'+i)), Name: "Project " + string(rune('A'+i)), Repo: "/src/inout"})
	}
	h := col1Window(t, projects, s01Tabs()[:2], "l1")
	h.m.Focus(BlockProjects)
	first := func() string { return h.col1()[5] }
	h.press("G")
	if !strings.Contains(first(), "▾ inout") {
		t.Fatalf("scrolled to the end the first row is %q, want inout's heading", first())
	}
	for range 50 {
		h.press("k")
		h.plain()
		if b := h.m.shell.projects.list; b.cur <= b.top && b.top > 0 {
			t.Fatalf("the cursor (%d) is under the heading at %d", b.cur, b.top)
		}
	}
	// A click on its arrow is a click on that heading's.
	h.press("G")
	h.plain()
	h.clicked(2, 5)
	if !h.m.col1Folded["repo:/src/inout"] {
		t.Error("a click on the heading drawn over the first row didn't fold it")
	}
}

func TestCol1FoldKeys(t *testing.T) {
	state := filepath.Join(t.TempDir(), "app.json")
	s := testSettings(t)
	h := startWith(t, Options{Settings: s, AppState: state}, 200, 50, nil)
	h.tabs(s01Projects(), s01Tabs(), "l1")
	h.m.Focus(BlockProjects)
	h.press("g", "g", "j", "j")
	if got := cursorLabel(h); got != "inout" {
		t.Fatalf("the cursor is on %q, want inout", got)
	}
	folded := func() bool { return h.m.col1Folded["repo:/src/inout"] }
	for _, k := range [][]string{{"space"}, {"z", "a"}, {"space"}} {
		was := folded()
		h.press(k...)
		if folded() == was {
			t.Errorf("%v didn't fold or unfold", k)
		}
	}
	if !folded() {
		t.Fatal("inout isn't folded after three")
	}
	if st := loadAppState(state); !slices.Equal(st.Col1Folded, []string{"repo:/src/inout"}) {
		t.Errorf("app.json folds %v", st.Col1Folded)
	}
	again := startWith(t, Options{Settings: s, AppState: state}, 200, 50, nil)
	if !again.m.col1Folded["repo:/src/inout"] {
		t.Error("a new window doesn't remember the fold")
	}
	// A number goes to a project whether or not its repo is folded.
	h.press("3")
	h.answer()
	if folded() || cursorLabel(h) != "Decisions revamp" || h.m.project != "dec" {
		t.Errorf("3: folded %v, on %q in %q", folded(), cursorLabel(h), h.m.project)
	}
}

// Focus arriving from column 2 finds the cursor on the screen's project, on
// its repo's heading while that's folded.
func TestCol1FocusedLandsOnOpenProject(t *testing.T) {
	h := s01Window(t, "ab616-1")
	h.press("ctrl+shift+h", "ctrl+shift+h")
	if got := cursorLabel(h); got != "AB-616 Session policy" {
		t.Fatalf("the cursor is on %q", got)
	}
	h.press("ctrl+shift+l")
	h.m.col1Fold("repo:/src/kitchen-timer")
	h.press("h")
	if got := cursorLabel(h); got != "kitchen-timer" {
		t.Fatalf("folded, the cursor is on %q", got)
	}
}

// With Everything picked, left from column 2 is the Everything block: the
// row of column 1 the screen is on.
func TestLeftOfEverythingsLists(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	h.press("h")
	wantFocus(t, h, BlockEverything, "h from Everything's lists")
}

// With vim off the arrows move and fold as the letters do.
func TestCol1ArrowsWithVimOff(t *testing.T) {
	s := testSettings(t)
	s.Vim = false
	h := start(t, s, 200, 50, nil)
	h.tabs(s01Projects(), s01Tabs(), "ab616-1")
	h.srv.take()
	h.m.Focus(BlockProjects)
	h.press("down")
	h.answer()
	if h.m.project != "adr" {
		t.Errorf("down went to %q, want RFC-117", h.m.project)
	}
	h.press("right")
	wantFocus(t, h, BlockList, "right")
}

// A project archived under the cursor: the cursor goes to the project the
// screen is on once the server has moved it.
func TestCol1CursorSurvivesRemoval(t *testing.T) {
	h := s01Window(t, "ab616-1")
	h.m.Focus(BlockProjects)
	h.plain()
	projects := s01Projects()
	projects[1].Archived = true
	// First the archived project with the window still in it, then moved.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: s01Tabs(), Projects: projects, Project: "ab616"})
	if got := cursorLabel(h); got != "RFC-117 Shopping API" {
		t.Fatalf("the cursor went to %q, want the row now in its place", got)
	}
	h.tabs(projects, s01Tabs(), "gen-1")
	if got := cursorLabel(h); got != "General" {
		t.Fatalf("the cursor is on %q with the screen on General", got)
	}
}

func TestCol1Search(t *testing.T) {
	h := s01Window(t, "5j1")
	if took, _ := h.m.shell.projects.Do(h.m, keys.Search, 1); took {
		t.Error("the block took /, which is the shell's")
	}
}

func TestEverythingRows(t *testing.T) {
	h := s01Window(t, "5j1")
	withDecisions(h, "◆1")
	view := strings.Join(h.col1(), "\n")
	if !strings.Contains(view, "◆ 1 decision ") {
		t.Errorf("one decision:\n%s", view)
	}
	withDecisions(h, "◆0 ◇2")
	if view := strings.Join(h.col1(), "\n"); strings.Contains(view, "◆") || strings.Contains(view, "🔔") {
		t.Errorf("no decisions and no notifications still show a row:\n%s", view)
	}
}

// manyWaiting is n sessions waiting, the last the longest.
func manyWaiting(n int) []protocol.TabInfo {
	tabs := s01Tabs()[:1]
	for i := range n {
		id := "W" + string(rune('a'+i))
		tabs = append(tabs, protocol.TabInfo{ID: id, Name: id, Kind: "claude", ProjectID: "gen", State: "needs_you", Since: col1Now.Unix() - int64(60*(i+1))})
	}
	return tabs
}

func TestEverythingCap(t *testing.T) {
	h := col1Window(t, s01Projects(), manyWaiting(8), "Wa")
	view := strings.Join(h.col1(), "\n")
	if !strings.Contains(view, "● Wh · General             8m") || !strings.Contains(view, "+ 4 more") || strings.Contains(view, "Wd ·") {
		t.Errorf("8 waiting:\n%s", view)
	}
	// A short window keeps Projects 8 rows inside.
	h.update(tea.WindowSizeMsg{Width: 200, Height: 20})
	r, _ := h.m.blockRect(BlockProjects)
	if r.H < projectsKeep {
		t.Errorf("Projects is %d high in a 20-row window, want at least %d", r.H, projectsKeep)
	}
	if view := h.plain(); !strings.Contains(view, "more") {
		t.Errorf("the rest aren't counted:\n%s", view)
	}
	// + n more opens everything's lists.
	h.m.Focus(BlockEverything)
	h.press("G", "enter")
	if h.m.Selection().Scope != ScopeEverything {
		t.Error("enter on + n more didn't pick Everything")
	}
	wantFocus(t, h, BlockList, "enter on + n more")
}

func TestEverythingMoves(t *testing.T) {
	h := s01Window(t, "ab616-1")
	withDecisions(h, "◆3")
	h.m.Focus(BlockProjects)
	h.press("g", "g", "k") // up from ✳ Harness
	wantFocus(t, h, BlockEverything, "k past the top")
	if got := h.m.shell.everything.list.key; got != "decisions" {
		t.Fatalf("the cursor is on %q, want the last row", got)
	}
	h.press("k", "k")
	if s := h.m.Selection(); s.Scope != ScopeProject {
		t.Fatal("a waiting row switched the screen")
	}
	h.press("k")
	if s := h.m.Selection(); s.Scope != ScopeEverything {
		t.Fatal("All projects didn't switch the screen")
	}
	h.press("j", "j", "j", "j")
	wantFocus(t, h, BlockProjects, "j past the last row")
}

// With nothing waiting the block has one row to land on: k onto it picks
// Everything, and ctrl+shift+k only moves focus.
func TestEverythingKOntoAllProjects(t *testing.T) {
	for k, want := range map[string]Scope{"k": ScopeEverything, "ctrl+shift+k": ScopeProject} {
		h := col1Window(t, s01Projects(), s01Tabs()[:2], "l1")
		h.m.Focus(BlockProjects)
		h.press("g", "g", k)
		wantFocus(t, h, BlockEverything, k)
		if s := h.m.Selection(); s.Scope != want {
			t.Errorf("%s: scope %v, want %v", k, s.Scope, want)
		}
	}
}

func TestEverythingEnterGoesToWaiting(t *testing.T) {
	h := s01Window(t, "ab616-1")
	h.m.SelectEverything()
	h.m.Focus(BlockEverything)
	h.press("g", "g", "j", "j", "enter") // R1 has waited longest, then 5J1
	h.answer()
	if s := h.m.Selection(); s != (Selection{Scope: ScopeProject, Project: "dec", Tab: "5j1"}) {
		t.Fatalf("enter on 5J1: %+v", s)
	}
	wantFocus(t, h, BlockTerminal, "enter on 5J1")
}

func TestEverythingEnterOnDecisionsAndNotes(t *testing.T) {
	h := s01Window(t, "5j1")
	withDecisions(h, "◆3")
	h.m.notesAll = []protocol.Notification{{At: h.m.now().UnixMilli() + 1}}
	h.m.Focus(BlockEverything)
	h.press("G", "k", "enter")
	if c := h.srv.last(t, protocol.TypeCommand); c.Name != "decisions.overlay" {
		t.Errorf("enter on ◆ ran %q", c.Name)
	}
	h.press("G", "enter")
	if !h.m.notesShowing() {
		t.Errorf("enter on 🔔: the list isn't showing")
	}
}

func TestEverythingClickWaiting(t *testing.T) {
	h := s01Window(t, "ab616-1")
	h.clicked(5, 3) // All projects y 1, R1 2, 5J1 3
	h.answer()
	if s := h.m.Selection(); s.Tab != "5j1" || s.Project != "dec" {
		t.Errorf("a click on 5J1: %+v", s)
	}
}

func TestCol1Wheel(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.Focus(BlockProjects)
	h.m.archivedOpen = true
	h.update(tea.WindowSizeMsg{Width: 200, Height: 24})
	h.plain()
	was := h.m.shell.projects.list
	h.update(tea.MouseWheelMsg{X: 5, Y: 12, Button: tea.MouseWheelDown})
	h.plain()
	if now := h.m.shell.projects.list; now.top <= was.top || now.key != was.key {
		t.Errorf("the wheel: from %+v to %+v, want it scrolled with the cursor where it was", was, now)
	}
}

func TestCol1Drop(t *testing.T) {
	h := s01Window(t, "5j1")
	h.plain()
	at := func(label string) int {
		for i, r := range h.m.col1Rows() {
			if r.Label == label {
				return i - h.m.shell.projects.list.top
			}
		}
		t.Fatalf("no row %q", label)
		return 0
	}
	d := Drag{From: BlockList, Tab: "1a1"}
	for _, no := range []string{"Decisions revamp", "inout", "Archived (3)", "Main harness"} {
		h.m.shell.projects.Drop(h.m, d, 3, at(no))
		h.srv.none(t, protocol.TypeMoveTab)
	}
	h.m.shell.projects.Drop(h.m, d, 3, at("AB-616 Session policy"))
	if m := h.srv.last(t, protocol.TypeMoveTab); m.Tab != "1a1" || m.Project != "ab616" {
		t.Errorf("dropped on AB-616: %+v", m)
	}
	h.m.shell.projects.Drop(h.m, d, 3, at("Top level"))
	if m := h.srv.last(t, protocol.TypeMoveTab); m.Project != "" {
		t.Errorf("dropped on Top level: %+v", m)
	}
}

func TestCol1NewProject(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.Focus(BlockEverything)
	h.press("n")
	wantFocus(t, h, BlockProjects, "n in Everything")
	h.press("enter")
	h.srv.none(t, protocol.TypeNewProject)
	if h.m.shell.projects.edit != nil {
		t.Fatal("enter with no name left the row up")
	}
	h.press("n")
	h.typed("Scrap")
	h.press("esc")
	h.srv.none(t, protocol.TypeNewProject)
	wantFocus(t, h, BlockProjects, "esc in the row")
	if got := cursorLabel(h); got != "Decisions revamp" {
		t.Errorf("after esc the cursor is on %q, want the screen's project", got)
	}
	h.press("n")
	h.typed("Billing ")
	h.tabs(s01Projects(), s01Tabs(), "5j1") // a broadcast while typing
	h.update(tea.PasteMsg{Content: "exports"})
	h.srv.none(t, protocol.TypePaste)
	if view := strings.Join(h.col1(), "\n"); !strings.Contains(view, "Billing exports") {
		t.Fatalf("the name isn't in the row:\n%s", view)
	}
	h.press("enter")
	if m := h.srv.last(t, protocol.TypeNewProject); m.Name != "Billing exports" {
		t.Fatalf("made %q", m.Name)
	}
	// The server makes it, then moves the window to its harness.
	projects := append(s01Projects(), protocol.ProjectInfo{ID: "bx", Name: "Billing exports", Main: "bm"})
	tabs := append(s01Tabs(), protocol.TabInfo{ID: "bm", Name: "main", Key: "main", Kind: "claude", ProjectID: "bx"})
	h.tabs(projects, tabs, "5j1")
	if h.m.shell.projects.made == nil {
		t.Fatal("given up before the window moved")
	}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "bm", Focused: "bm"})
	h.tabs(projects, tabs, "bm")
	if s := h.m.Selection(); s.Project != "bx" || s.Scope != ScopeProject {
		t.Errorf("after it's made: %+v", s)
	}
	if got := cursorLabel(h); got != "Billing exports" {
		t.Errorf("the cursor is on %q", got)
	}
	// Its harness has the keys, in the main area.
	wantHarness(t, h, "once it's made", "")
	wantFocus(t, h, BlockTerminal, "once it's made")
	h.srv.none(t, protocol.TypeHarness)
	h.typed("hi")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"bm", "bm"}) {
		t.Errorf("what's typed went to %q, want its harness", got)
	}
}

func TestCol1Archive(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.Focus(BlockProjects)
	h.press("a")
	if h.m.notice != "stops 5J1, 1A1" {
		t.Errorf("notice %q", h.m.notice)
	}
	for _, k := range []string{"n", "esc", "x"} {
		h.press(k)
		h.srv.none(t, protocol.TypeArchiveProject)
		if h.m.shell.projects.edit != nil {
			t.Fatalf("%s left the question up", k)
		}
		h.press("a")
	}
	h.press("y")
	if m := h.srv.last(t, protocol.TypeArchiveProject); m.Project != "dec" {
		t.Errorf("archived %q", m.Project)
	}
	h.press("g", "g", "a")
	if h.m.notice != "Only a project can be archived" || h.m.shell.projects.edit != nil {
		t.Errorf("a on ✳ Harness: %q", h.m.notice)
	}
}

// The question names the project's shells with something running in them
// after its sessions, and no other project's or global one.
func TestArchiveNamesRunningShells(t *testing.T) {
	h := s01Window(t, "5j1")
	shells := []protocol.TabInfo{ownShell("s1", "dec", "npm run dev", 90), ownShell("s2", "dec", "zsh", 91),
		ownShell("s3", "", "htop", 92), ownShell("s4", "other", "make", 93)}
	for i := range shells {
		shells[i].Running = shells[i].ID != "s2"
	}
	h.tabs(s01Projects(), append(s01Tabs(), shells...), "5j1")
	h.m.Focus(BlockProjects)
	h.press("a")
	if h.m.notice != "stops 5J1, 1A1, npm run dev" {
		t.Errorf("notice %q", h.m.notice)
	}
}

// a in column 2 asks about the project it shows, on its row in column 1,
// and focus comes back.
func TestArchiveFromColumn2(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.Focus(BlockList)
	h.press("a")
	if view := strings.Join(h.col1(), "\n"); !strings.Contains(view, "Archive Decisions re") {
		t.Fatalf("no question in column 1:\n%s", view)
	}
	h.press("n")
	wantFocus(t, h, BlockList, "n")
	h.srv.none(t, protocol.TypeArchiveProject)
}

// Clicking the question's hints answers it; focus leaving drops it.
func TestCol1EditMouseAndFocus(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.Focus(BlockProjects)
	h.press("a")
	h.plain()
	h.m.runHint(h.m.barHints()[0])
	if m := h.srv.last(t, protocol.TypeArchiveProject); m.Project != "dec" {
		t.Errorf("the y hint archived %q", m.Project)
	}
	h.press("a")
	h.m.Focus(BlockTerminal)
	h.plain()
	if h.m.shell.projects.edit != nil {
		t.Error("the question stays up with focus on the terminal")
	}
}

func TestCol1Rename(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.Focus(BlockProjects)
	h.press("r", "enter")
	h.srv.none(t, protocol.TypeRenameProject)
	h.press("r")
	h.typed(" 2")
	if view := strings.Join(h.col1(), "\n"); !strings.Contains(view, "Decisions revamp 2▏") {
		t.Fatalf("the name isn't being typed in the row:\n%s", view)
	}
	h.press("enter")
	if m := h.srv.last(t, protocol.TypeRenameProject); m.Project != "dec" || m.Name != "Decisions revamp 2" {
		t.Errorf("renamed %+v", m)
	}
}

func TestCol1Restore(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.Focus(BlockProjects)
	h.press("u")
	h.srv.none(t, protocol.TypeRestoreProject)
	if h.m.notice != "Only an archived project can be restored" {
		t.Errorf("notice %q", h.m.notice)
	}
	h.press("G", "enter", "j", "u")
	if m := h.srv.last(t, protocol.TypeRestoreProject); m.Project != "old1" {
		t.Errorf("restored %q", m.Project)
	}
}

// A project not opened in this window lands on the tab the server says A
// was last on there.
func TestSelectProjectUsesServersLastTab(t *testing.T) {
	projects := s01Projects()
	projects[2].LastTab = "1a1"
	h := col1Window(t, projects, s01Tabs(), "ab616-1")
	h.m.SelectProject("dec")
	if got := shown(h.srv.take()); got != "1a1" {
		t.Errorf("landed on %q, want 1a1", got)
	}
}

// A harness waiting on A is listed as Main harness, like its row, and enter on
// it opens it as one.
func TestEverythingHarnessWaiting(t *testing.T) {
	tabs := s01Tabs()
	tabs[0].State, tabs[0].Since = "needs_you", col1Now.Unix()-3600
	h := col1Window(t, s01Projects(), tabs, "5j1")
	if row := h.col1()[2]; !strings.Contains(row, "● Main harness             1h") {
		t.Errorf("the harness's row: %q", row)
	}
	h.m.Focus(BlockEverything)
	h.press("g", "g", "j", "enter")
	h.srv.last(t, protocol.TypeHarness)
}

// A project's main agent waiting on A is listed as Project harness with its project,
// as column 2 lists it, however its tab is named.
func TestEverythingMainAgentWaiting(t *testing.T) {
	tabs := s01Tabs()
	i := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == "dm" })
	tabs[i].Name, tabs[i].State, tabs[i].Since = "main Decisions revamp", "needs_you", col1Now.Unix()-3600
	h := col1Window(t, s01Projects(), tabs, "5j1")
	if row := h.col1()[2]; !strings.Contains(row, "● Project harness · Decisi 1h") {
		t.Errorf("the main agent's row: %q", row)
	}
}

// With nothing but archived projects the message's lines come between the
// top level and Archived, and the keys still act on the row highlighted.
func TestCol1OnlyArchived(t *testing.T) {
	var projects []protocol.ProjectInfo
	for _, n := range []string{"a", "b", "c"} {
		projects = append(projects, protocol.ProjectInfo{ID: n, Name: "Old " + n, Archived: true})
	}
	h := col1Window(t, projects, s01Tabs()[:2], "l1")
	h.m.Focus(BlockProjects)
	h.press("G", "enter")
	if !h.m.archivedOpen {
		t.Fatal("enter on Archived didn't open it")
	}
	h.press("j", "j", "u")
	if m := h.srv.last(t, protocol.TypeRestoreProject); m.Project != "b" {
		t.Fatalf("restored %q with Old b highlighted", m.Project)
	}
	// The next u is for the next one, b having gone.
	projects[1].Archived = false
	h.tabs(projects, s01Tabs()[:2], "l1")
	if got := cursorLabel(h); got != "Old c" {
		t.Errorf("after u the cursor is on %q, want Old c", got)
	}
	h.press("u")
	if got := cursorLabel(h); got != "Old a" {
		t.Errorf("after restoring the last the cursor is on %q, want the one before", got)
	}
}

// x and J/K are the open session's: from a row that isn't its project's
// they do nothing.
func TestCol1CloseOnlyFromItsProject(t *testing.T) {
	h := s01Window(t, "ab616-1")
	h.m.Focus(BlockEverything)
	h.press("g", "g", "j", "x", "J", "K")
	h.m.Focus(BlockProjects)
	h.press("G", "x", "J", "K", "g", "g", "x")
	h.srv.none(t, protocol.TypeClose)
	h.srv.none(t, protocol.TypeMove)
	if h.m.mode != modeTab {
		t.Fatalf("x asked something (mode %v)", h.m.mode)
	}
	h.press("6", "x")
	h.srv.last(t, protocol.TypeClose)
}

// A project arriving while the next one is being named doesn't take the keys.
func TestCol1SecondNewProjectKeepsKeys(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.Focus(BlockProjects)
	h.press("n")
	h.typed("One")
	h.press("enter", "n")
	h.typed("Tw")
	projects := append(s01Projects(), protocol.ProjectInfo{ID: "one", Name: "One", Main: "om"})
	tabs := append(s01Tabs(), protocol.TabInfo{ID: "om", Name: "main", Key: "main", Kind: "claude", ProjectID: "one"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "om", Focused: "om"})
	h.tabs(projects, tabs, "om")
	h.typed("o")
	h.srv.none(t, protocol.TypeKey)
	wantFocus(t, h, BlockProjects, "One arriving")
	if e := h.m.shell.projects.edit; e == nil || e.box.Value() != "Two" {
		t.Error("the second name was lost")
	}
}

// A question is always in sight, however far the wheel had gone.
func TestCol1QuestionInSight(t *testing.T) {
	h := s01Window(t, "inout-1")
	h.update(tea.WindowSizeMsg{Width: 200, Height: 24})
	h.m.Focus(BlockProjects)
	h.plain()
	h.m.shell.projects.Wheel(h.m, 50)
	h.plain()
	h.press("a")
	if !strings.Contains(h.plain(), "Archive InOut? y / n") {
		t.Fatalf("the question isn't on screen:\n%s", h.plain())
	}
	h.m.shell.projects.Wheel(h.m, 50)
	if !strings.Contains(h.plain(), "Archive InOut? y / n") {
		t.Error("the wheel took the question out of sight")
	}
}

// Enter opens the row highlighted, though the screen has moved elsewhere.
func TestCol1EnterAfterScreenMoved(t *testing.T) {
	h := s01Window(t, "ab616-1")
	h.m.Focus(BlockProjects)
	h.plain()
	h.tabs(h.m.projects, h.m.allTabs, "r1")
	h.plain()
	h.press("enter")
	h.answer()
	if h.m.project != "ab616" {
		t.Errorf("enter on AB-616 opened %q", h.m.project)
	}
}

// A click while a project is being named goes to the row drawn there.
func TestCol1ClickWhileNaming(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.archivedOpen = true
	h.m.Focus(BlockProjects)
	h.press("n")
	for y, row := range h.col1() {
		if strings.Contains(row, "Old one") {
			h.clicked(6, y)
			break
		}
	}
	if got := cursorLabel(h); got != "Old one" || h.m.shell.projects.edit != nil {
		t.Errorf("the click went to %q", got)
	}
}

func TestEverythingNumbers(t *testing.T) {
	h := col1Window(t, s01Projects()[:2], s01Tabs(), "5j1")
	h.m.Focus(BlockEverything)
	h.press("9")
	wantFocus(t, h, BlockEverything, "9 with two projects")
	h.press("2")
	h.answer()
	if h.m.project != "inout" {
		t.Errorf("2 went to %q", h.m.project)
	}
}

func TestEverythingCountsWaitingFloat(t *testing.T) {
	h := s01Window(t, "5j1")
	h.tabs(s01Projects(), append(s01Tabs(), protocol.TabInfo{ID: "f", Kind: "claude", FloatOf: "1a1", State: "needs_you"}), "5j1")
	if _, n, _, _ := h.m.everythingCounts(); n != 2 {
		t.Errorf("%d need A, want the float counted", n)
	}
}

// With vim off j and k do nothing, so column 1's buttons name the arrows.
func TestCol1HintsNameTheKeysThatWork(t *testing.T) {
	for vim, want := range map[bool]string{true: "j/k", false: "↑/↓"} {
		h := s01Window(t, "5j1")
		h.m.set.Vim, h.m.archivedOpen = vim, true
		p := h.m.shell.projects
		for _, r := range cursorRows(h.m.col1Rows()) {
			p.list.find(cursorRows(h.m.col1Rows()), r.key)
			if got := hintLine(p.Hints(h.m)); !strings.Contains(got, want+" move") {
				t.Errorf("vim %v on %q: the bar says %q, want %q", vim, r.key, got, want)
			}
		}
		if got := hintLine(h.m.shell.everything.Hints(h.m)); !strings.Contains(got, want+" move") {
			t.Errorf("vim %v in Everything: the bar says %q, want %q", vim, got, want)
		}
	}
}

// A Claude waiting in a scratch shell has its own row, named as the shell,
// counts on the Top level row, and enter opens its float on it.
func TestEverythingWaitingShell(t *testing.T) {
	h := listWindow(t, "a1")
	s1, s2 := ownShell("s1", "", "zsh", 20), needsYou(ownShell("s2", "", "claude", 21), 7)
	s2.Running = true
	bringQuiet(h, s1, s2)
	if c := h.m.topLevelCounts(); c != (col1Counts{NeedsYou: 1}) {
		t.Errorf("the top level counts %+v, want one that needs A", c)
	}
	if row := h.col1()[2]; !strings.Contains(row, "● claude · Top level") {
		t.Fatalf("the row is %q", row)
	}
	h.m.Focus(BlockEverything)
	h.press("down", "enter")
	if got := shellShows(h); got != "s2" || h.m.focused != "a1" {
		t.Fatalf("enter: the space shows %q over %q, want s2 over a1", got, h.m.focused)
	}
	h.shells()

	// The harness waiting too is a row of its own, since when it asked.
	tabs := append(waiting("h"), s1, s2)
	tabs[0].Since = 9
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pa"})
	got := h.m.waitingSessions()
	if len(got) != 2 || got[0].tab.ID != "s2" || got[0].since != 7 || got[1].tab.ID != "h" || got[1].since != 9 {
		t.Fatalf("waiting %+v, want s2 since 7 then h since 9", got)
	}

	// One that only flagged itself is flagged, as a tab would be.
	s2.State, s2.Look, s2.LookAt = "done", "look at this", 8
	bringQuiet(h, s2)
	if c := h.m.topLevelCounts(); c.Flagged != 1 || c.NeedsYou != 0 {
		t.Errorf("a flagged shell counts %+v", c)
	}
	if row := h.col1()[2]; !strings.Contains(row, "✦ claude · Top level") {
		t.Errorf("the flagged row is %q", row)
	}
}

// W1: a project that project_set_repo moves to another repo has its row
// highlighted for a moment, motion on or off, as nothing moves.
func TestMovedProjectIsHighlightedForAMoment(t *testing.T) {
	tabs := []protocol.TabInfo{{ID: "a", Name: "Build", Kind: "claude", ProjectID: "p"}}
	p := protocol.ProjectInfo{ID: "p", Name: "Billing exports"}
	h := colWindow(t, tabs, []protocol.ProjectInfo{p}, "p")
	h.m.set.Motion = "off"
	// highlighted is whether the project's row is drawn as a selected one.
	highlighted := func() bool {
		b := h.m.shell.projects
		for _, r := range h.m.col1Rows() {
			if r.Kind == col1Project && r.Project == "p" {
				return b.draw(h.m, r, 30, false) == b.draw(h.m, r, 30, true)
			}
		}
		t.Fatal("no row")
		return false
	}
	if highlighted() {
		t.Fatal("highlighted before anything moved")
	}
	p.Repo, p.RepoStored = "/src/kitchen-timer", true
	msg := protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: []protocol.ProjectInfo{p}, Project: "p"}
	h.server(msg)
	if !highlighted() {
		t.Fatal("not highlighted after its repo changed")
	}
	h.m.now = func() time.Time { return colNow.Add(movedFor) }
	if highlighted() {
		t.Error("still highlighted after its moment")
	}
	// The same list again is no move.
	h.server(msg)
	if highlighted() {
		t.Error("highlighted again with nothing changed")
	}
}

// j walking from Everything into Projects switches the screen, as k going
// up does; ctrl+shift+j only moves focus.
func TestJFromEverythingSwitchesTheScreen(t *testing.T) {
	for _, c := range []struct {
		key      string
		switches bool
	}{{"j", true}, {"down", true}, {"ctrl+shift+j", false}} {
		h := s01Window(t, "5j1")
		h.m.SelectEverything()
		h.m.Focus(BlockEverything)
		for range 20 {
			if h.m.FocusedBlock() != BlockEverything {
				break
			}
			h.press(c.key)
		}
		if got := cursorLabel(h); h.m.FocusedBlock() != BlockProjects || got != mainHarnessName {
			t.Fatalf("%s: focus %v on %q", c.key, h.m.FocusedBlock(), got)
		}
		if got := h.m.shell.scope != ScopeEverything; got != c.switches {
			t.Errorf("%s: switched %v, want %v", c.key, got, c.switches)
		}
	}
}

// Archiving a project says first who else loses its dev server.
func TestCol1ArchiveSaysWhoUsesItsServer(t *testing.T) {
	h := s01Window(t, "inout-1")
	for i := range h.m.projects {
		h.m.projects[i].ServersUsedBy = []string{"Photo upload"}
	}
	h.m.Focus(BlockProjects)
	h.press("a")
	if !strings.HasPrefix(h.m.notice, "stops a dev server used by Photo upload") {
		t.Errorf("it says %q", h.m.notice)
	}
}

// With no projects the list says what one is and how to get one.
func TestNoProjectsSaysWhatOneIs(t *testing.T) {
	got := strings.Join(emptyColumn(200, "^⇧space"), "\n")
	for _, want := range []string{"No projects yet.", "keeps the sessions for one piece of work together", "the main harness (^⇧space)", "name one yourself with n here"} {
		if !strings.Contains(got, want) {
			t.Errorf("it doesn't say %q:\n%s", want, got)
		}
	}
}
