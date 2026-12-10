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

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// homeTabs is treeTabs with their Claudes running, as they are once started.
var homeTabs = func() []protocol.TabInfo {
	out := slices.Clone(treeTabs)
	for i := range out {
		out[i].Running = out[i].Kind == "claude"
	}
	return out
}()

// homeProjects is treeProjects with an archived project after them.
var homeProjects = append(slices.Clone(treeProjects), protocol.ProjectInfo{ID: "old", Name: "SD-500 Old work", Archived: true})

// fakeWorktrees makes each tab folder's worktree its own name, without
// looking on disk: the test tabs' folders don't exist, and looking for
// .git under /home can be slow on macOS.
func fakeWorktrees(t *testing.T) {
	t.Helper()
	old := worktreeOf
	worktreeOf = filepath.Base
	t.Cleanup(func() { worktreeOf = old })
}

// homeWindow is a 120×30 window on tab on with homeTabs and homeProjects,
// with the home page open from prefix then h, and the folders of the
// tabs worked out.
func homeWindow(t *testing.T, on string) *harness {
	t.Helper()
	return homeWindowWith(t, on, homeTabs)
}

// homeWindowWith is homeWindow with tabs in place of homeTabs.
func homeWindowWith(t *testing.T, on string, homeTabs []protocol.TabInfo) *harness {
	t.Helper()
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	fakeWorktrees(t)
	h := startWith(t, Options{Settings: s}, 120, 30, nil)
	h.m.openOn = on // as the window opening on a tab that needs A does
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: homeTabs, Projects: homeProjects, Project: projectOf(on)})
	h.m.now = func() time.Time { return time.Unix(1_796_000_600, 0) }
	h.srv.take()
	h.runAll(h.press("ctrl+b", "h"))
	if h.m.mode != modeHome {
		t.Fatalf("prefix then h: mode %v, want home", h.m.mode)
	}
	return h
}

// projectOf is the project of treeTabs' tab id.
func projectOf(id string) string {
	for _, t := range treeTabs {
		if t.ID == id {
			return t.ProjectID
		}
	}
	return ""
}

// runAll runs cmd and what it gives back, feeding the home page's own
// messages to the window, as Bubble Tea would. Commands run side by side,
// and one still waiting after two seconds (listening to the server, a
// timer) is left.
func (h *harness) runAll(cmd tea.Cmd) {
	h.t.Helper()
	got := make(chan tea.Msg, 64)
	running := 0
	var start func(tea.Cmd)
	start = func(c tea.Cmd) {
		if c != nil {
			running++
			go func() { got <- c() }()
		}
	}
	start(cmd)
	deadline := time.After(2 * time.Second)
	for running > 0 {
		select {
		case msg := <-got:
			running--
			switch msg := msg.(type) {
			case tea.BatchMsg:
				for _, c := range msg {
					start(c)
				}
			case homeFoldersMsg:
				start(h.update(msg))
			}
		case <-deadline:
			return
		}
	}
}

// sizedWindow is a 120×30 window that has had no tabs message yet.
func sizedWindow(t *testing.T, o Options) *harness {
	t.Helper()
	fakeWorktrees(t)
	h := &harness{t: t, srv: newFake()}
	o.Home = "/home/me"
	h.m = New(h.srv, o)
	h.update(tea.WindowSizeMsg{Width: 120, Height: 30})
	return h
}

// homeRowsText is the home page's tree as plain rows, the highlighted
// one marked with >.
func homeRowsText(h *harness) []string {
	var out []string
	for _, i := range h.m.homeShownRows() {
		mark := "  "
		if i == h.m.homePage.sel {
			mark = "> "
		}
		out = append(out, mark+strings.Repeat("  ", h.m.homePage.rows[i].depth)+h.m.homePage.rows[i].label())
	}
	return out
}

// The home page is the top level and every project as one tree, archived
// projects folded at the bottom, the highlighted row's details on the
// right. It opens on the row of the tab A came from.
func TestHomeTreeGolden(t *testing.T) {
	h := homeWindow(t, "1b1")
	want := []string{
		"  Top level",
		"    harness",
		"    zsh",
		"  SD-616",
		"    main SD-616",
		">     1B1 Expired sign-in",
		"        zsh",
		"      1C1 Session policy",
		"  SD-700",
		"    SD-700 main",
		"  Archived",
	}
	if got := homeRowsText(h); !slices.Equal(got, want) {
		t.Fatalf("rows\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// The session's own posts are asked for, and show when they come.
	ask := h.srv.last(t, protocol.TypeProjectDetails)
	if ask.Project != "sd-616" || ask.Tab != "1b1" || ask.ID == "" {
		t.Fatalf("session posts asked %+v", ask)
	}
	h.server(protocol.Message{Type: protocol.TypeProjectDetails, ID: ask.ID, Project: "sd-616", Tab: "1b1",
		Posts: []protocol.ForumPost{{ID: "p3", At: 1_796_000_000, From: "1B1 Expired sign-in", Kind: "status", Text: "Sign-in tests pass"}}})
	golden(t, h, "home-session")

	// Up to SD-616's main agent, then to the project: its details are
	// asked for, and show when they come.
	h.press("k", "k")
	ask = h.srv.last(t, protocol.TypeProjectDetails)
	if ask.Project != "sd-616" || ask.ID == "" {
		t.Fatalf("details asked %+v", ask)
	}
	h.server(protocol.Message{Type: protocol.TypeProjectDetails, ID: ask.ID, Project: "sd-616", Text: "Planning workstream 1C",
		Posts: []protocol.ForumPost{
			{ID: "p3", At: 1_796_000_000, From: "1B1 Expired sign-in", Kind: "status", Text: "Sign-in tests pass"},
			{ID: "p4", At: 1_796_000_300, From: "1C1 Session policy", Kind: "contract", Text: "The session policy endpoint now returns 409"},
			{ID: "p5", At: 1_796_000_500, From: "A", Kind: "question", Text: "Which way round?"},
		}})
	golden(t, h, "home-project")

	// l unfolds Archived; h folds it again.
	h.press("G", "l")
	if got := homeRowsText(h); got[len(got)-2] != "> Archived" || got[len(got)-1] != "    SD-500 Old work" {
		t.Fatalf("archived unfolded: %q", got)
	}
	h.press("h")
	if got := homeRowsText(h); got[len(got)-1] != "> Archived" {
		t.Fatalf("archived folded: %q", got)
	}
	// h on a project folds it; l unfolds it.
	h.press("g", "g", "j", "j", "j", "h")
	if got := homeRowsText(h); !slices.Contains(got, "> SD-616") || slices.Contains(got, "    main SD-616") {
		t.Fatalf("SD-616 folded: %q", got)
	}
	h.press("right")
	if got := homeRowsText(h); !slices.Contains(got, "    main SD-616") {
		t.Fatalf("SD-616 unfolded: %q", got)
	}

	// esc goes back to the tab A came from.
	h.press("esc")
	if h.m.mode != modeTab || h.m.focused != "1b1" {
		t.Fatalf("esc: mode %v on %q", h.m.mode, h.m.focused)
	}
}

// / searches: the highlight goes to the first row that matches, enter
// keeps it there, esc puts it back.
func TestHomeSearch(t *testing.T) {
	h := homeWindow(t, "1b1")
	h.press("/", "p", "o", "l")
	if r := h.m.homePage.rows[h.m.homePage.sel]; r.tab.ID != "1c1" {
		t.Fatalf("/pol highlights %+v", r)
	}
	h.press("enter")
	if h.m.homePage.search != nil || h.m.homePage.rows[h.m.homePage.sel].tab.ID != "1c1" {
		t.Fatal("enter keeps the search's row")
	}
	h.press("/", "S", "D", "-", "7", "esc", "esc")
	if h.m.homePage.rows[h.m.homePage.sel].tab.ID != "1c1" {
		t.Fatal("esc puts the highlight back")
	}
	// A match inside a fold unfolds it.
	h.press("G", "/", "o", "l", "d", "enter")
	if r := h.m.homePage.rows[h.m.homePage.sel]; r.project != "old" || r.kind != homeProjectRow {
		t.Fatalf("/old highlights %+v", r)
	}
}

// enter on a project switches the window to it, on the top level to the
// top level, and on a session goes to its tab, whichever project it is in.
func TestHomeEnterSwitchesProject(t *testing.T) {
	h := homeWindow(t, "1b1")
	h.press("j", "j", "j", "enter") // SD-700
	if p := h.srv.last(t, protocol.TypeProject); p.Project != "sd-700" {
		t.Fatalf("enter on SD-700 sent %+v", p)
	}
	if h.m.mode != modeTab {
		t.Fatalf("mode %v after enter", h.m.mode)
	}

	h.runAll(h.press("ctrl+b", "h"))
	h.press("g", "g", "enter")
	if p := h.srv.last(t, protocol.TypeProject); p.Project != "" {
		t.Fatalf("enter on the top level sent %+v", p)
	}

	h.runAll(h.press("ctrl+b", "h"))
	h.press("g", "g", "j", "j", "j", "j", "j", "j", "j", "j", "j", "enter") // SD-700 main
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "other" || !s.Input {
		t.Fatalf("enter on SD-700 main showed %+v", s)
	}
}

// n asks a name and sends new-project with it; esc or an empty name sends
// nothing.
func TestHomeNewProjectSendsMessage(t *testing.T) {
	h := homeWindow(t, "1b1")
	h.press("n", "esc", "esc")
	h.srv.none(t, protocol.TypeNewProject)
	if h.m.mode != modeHome {
		t.Fatalf("esc out of the name: mode %v", h.m.mode)
	}
	h.press("n", "enter")
	h.srv.none(t, protocol.TypeNewProject)
	h.press("n")
	if !strings.Contains(h.plain(), "New project") {
		t.Fatal("the strip doesn't ask for the name")
	}
	h.update(tea.PasteMsg{Content: "Tidy up"})
	h.press("enter")
	if n := h.srv.last(t, protocol.TypeNewProject); n.Name != "Tidy up" {
		t.Fatalf("new-project %+v", n)
	}
	if h.m.mode != modeTab {
		t.Fatalf("mode %v after making a project", h.m.mode)
	}
}

// a on a project asks first, saying its running programs stop, and only
// y sends archive-project; a on anything else does nothing.
func TestHomeArchiveAsksFirst(t *testing.T) {
	h := homeWindow(t, "1b1")
	h.press("a")
	if h.m.mode != modeHome || h.m.confirm != nil {
		t.Fatal("a on a session asks nothing")
	}
	h.press("k", "k", "a") // SD-616
	if h.m.mode != modeConfirm || h.m.confirm == nil {
		t.Fatalf("a on SD-616: mode %v", h.m.mode)
	}
	if c := h.m.confirm; c.title != "Archive SD-616?" || !strings.Contains(c.body, "3 programs running") {
		t.Fatalf("question %q %q", c.title, c.body)
	}
	golden(t, h, "home-archive")
	h.arm()
	h.press("n")
	h.srv.none(t, protocol.TypeArchiveProject)
	if h.m.mode != modeHome {
		t.Fatalf("no: mode %v, want home", h.m.mode)
	}
	h.press("a")
	h.arm()
	h.press("y")
	if a := h.srv.last(t, protocol.TypeArchiveProject); a.Project != "sd-616" {
		t.Fatalf("archive-project %+v", a)
	}
	if h.m.mode != modeHome {
		t.Fatalf("yes: mode %v, want home", h.m.mode)
	}
	h.press("g", "g", "a")
	if h.m.confirm != nil {
		t.Fatal("the top level can't be archived")
	}
}

// ctrl+o on a session asks the server to open its pull request; on a
// project it does nothing. m does nothing until the project picker comes.
func TestHomeOpenPR(t *testing.T) {
	h := homeWindow(t, "1b1")
	h.press("ctrl+o")
	if o := h.srv.last(t, protocol.TypeOpenPR); o.Tab != "1b1" {
		t.Fatalf("open-pr %+v", o)
	}
	h.server(protocol.Message{Type: protocol.TypeError, ID: "pr-1", Text: "No pull request found for 1B1 Expired sign-in."})
	if !strings.Contains(h.plain(), "No pull request found") {
		t.Fatal("the failure isn't in the strip")
	}
	h.press("k", "k", "ctrl+o", "m")
	h.srv.none(t, protocol.TypeOpenPR)
	if h.m.mode != modeHome {
		t.Fatalf("m: mode %v", h.m.mode)
	}
}

// A new window opens on home, unless a tab needs A: then on that tab, as
// before. A window with no projects or roles opens on its tab.
func TestNewWindowOpensHomeUnlessNeeded(t *testing.T) {
	s := testSettings(t)
	h := sizedWindow(t, Options{Settings: s})
	h.runAll(h.update(serverMsg{gen: h.m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: homeProjects}}))
	if h.m.mode != modeHome || h.m.focused == "" {
		t.Fatalf("mode %v on %q, want home over a tab", h.m.mode, h.m.focused)
	}
	if !strings.Contains(h.plain(), "· zsh  inout-1b") {
		t.Fatalf("the first screen has no worktree folders:\n%s", h.plain())
	}
	if s := h.srv.last(t, protocol.TypeShow); !s.Covered {
		t.Fatalf("the show under home isn't covered: %+v", s)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: homeProjects})
	h.press("esc")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: homeProjects})
	if h.m.mode != modeTab {
		t.Fatal("only the first tabs open home")
	}

	needs := sizedWindow(t, Options{Settings: s, NeedsYou: "1c1"})
	needs.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: homeProjects, Project: "sd-616"})
	if needs.m.mode != modeTab || needs.m.focused != "1c1" {
		t.Fatalf("needs A: mode %v on %q", needs.m.mode, needs.m.focused)
	}

	plain := start(t, s, 120, 30, threeTabs)
	if plain.m.mode != modeTab {
		t.Fatalf("no projects: mode %v", plain.m.mode)
	}
}

// A tab's worktree folder is the folder of the nearest .git above it, a
// folder (the repo) or a file (a worktree), else the tab's own folder.
func TestWorktreeFolder(t *testing.T) {
	root := t.TempDir()
	repo, tree, loose := filepath.Join(root, "inout"), filepath.Join(root, "inout-1b"), filepath.Join(root, "notes")
	for _, d := range []string{filepath.Join(repo, ".git"), filepath.Join(repo, "internal", "app"), filepath.Join(tree, "docs"), loose} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tree, ".git"), []byte("gitdir: "+repo+"/.git/worktrees/inout-1b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]string{
		filepath.Join(repo, "internal", "app"): "inout",
		filepath.Join(tree, "docs"):            "inout-1b",
		loose:                                  "notes",
	} {
		if got := worktreeFolder(dir); got != want {
			t.Errorf("worktreeFolder(%s) = %q, want %q", dir, got, want)
		}
	}
}

// The show says the tab is covered while the home page or the settings
// page is over it, and not once they've gone, at the same size and focus.
func TestShowSaysCovered(t *testing.T) {
	h := homeWindow(t, "1b1")
	if s := h.srv.last(t, protocol.TypeShow); !s.Covered || s.Focused != "1b1" || s.Shown[0].Tab != "1b1" {
		t.Fatalf("under home: %+v", s)
	}
	h.press("esc")
	if s := h.srv.last(t, protocol.TypeShow); s.Covered || s.Focused != "1b1" {
		t.Fatalf("back on the tab: %+v", s)
	}
	h.press("ctrl+b", ",")
	if s := h.srv.last(t, protocol.TypeShow); !s.Covered {
		t.Fatalf("under settings: %+v", s)
	}
	h.press("esc")
	if s := h.srv.last(t, protocol.TypeShow); s.Covered {
		t.Fatalf("settings closed: %+v", s)
	}
}

// A forum tab's row shows the project's latest posts, whoever wrote them,
// rather than looking for posts from the forum tab itself.
func TestHomeForumRowShowsLatestPosts(t *testing.T) {
	h := homeWindow(t, "1b1")
	forum := protocol.TabInfo{ID: "f", Name: "Forum", Kind: "forum", ProjectID: "sd-616"}
	row := homeRow{kind: homeTabRow, project: "sd-616", tab: forum}
	h.m.homePage.details["tab:f"] = protocol.Message{Type: protocol.TypeProjectDetails, Project: "sd-616", Tab: "f"}
	if got := ansi.Strip(strings.Join(h.m.homeDetails(row, 60), "\n")); !strings.Contains(got, "No forum posts yet") || strings.Contains(got, "from it") {
		t.Fatalf("an empty forum's row:\n%s", got)
	}
	h.m.homePage.details["tab:f"] = protocol.Message{Type: protocol.TypeProjectDetails, Project: "sd-616", Tab: "f",
		Posts: []protocol.ForumPost{{ID: "p5", At: 1_796_000_500, From: "A", Kind: "question", Text: "Which way round?"}}}
	got := ansi.Strip(strings.Join(h.m.homeDetails(row, 60), "\n"))
	if !strings.Contains(got, "Latest posts") || strings.Contains(got, "Its latest") || !strings.Contains(got, "Which way round?") {
		t.Fatalf("the forum's row:\n%s", got)
	}
}

// The top level's details count a tab that flagged A as waiting, as the
// strip does, not only one whose Claude needs A.
func TestHomeTopLevelCountsPurple(t *testing.T) {
	tabs := slices.Clone(homeTabs)
	tabs[1].Look = "question" // loose, at the top level
	h := homeWindowWith(t, "loose", tabs)
	h.press("k", "k")
	if !strings.Contains(h.plain(), "1 waiting on you") {
		t.Fatalf("the top level's details don't count the purple tab:\n%s", h.plain())
	}
}

// homeCell is a cell on the home page's row id, col cells into its tree
// row, in window cells.
func homeCell(t *testing.T, h *harness, id string, col int) (int, int) {
	t.Helper()
	ox, oy := h.m.tabOrigin()
	list := h.m.homeShownRows()
	j := slices.IndexFunc(list, func(i int) bool { return h.m.homePage.rows[i].id() == id })
	if j < 0 {
		t.Fatalf("no home row %q", id)
	}
	return ox + col, oy + j - h.m.homePage.top
}

// homeLine is the home page's tree row id as plain text.
func homeLine(t *testing.T, h *harness, id string) string {
	t.Helper()
	i := slices.IndexFunc(h.m.homePage.rows, func(r homeRow) bool { return r.id() == id })
	if i < 0 {
		t.Fatalf("no home row %q", id)
	}
	return ansi.Strip(h.m.homeTreeRow(h.m.homePage.rows[i], i, 60))
}

func TestHomeNumbers(t *testing.T) {
	h := homeWindow(t, "loose")
	for id, want := range map[string]string{"h": "1", "project:sd-616": "2", "project:sd-700": "3", "loose": "4"} {
		if f := strings.Fields(strings.TrimPrefix(homeLine(t, h, id), "▶")); len(f) == 0 || f[0] != want {
			t.Errorf("row %s is %q, want it numbered %s", id, homeLine(t, h, id), want)
		}
	}
	for _, id := range []string{"main", "1b1", "top"} {
		if f := strings.Fields(homeLine(t, h, id)); len(f) > 0 && strings.Trim(f[0], "0123456789") == "" {
			t.Errorf("row %s is %q, want no number", id, homeLine(t, h, id))
		}
	}
}

func TestHomeDigitGoes(t *testing.T) {
	h := homeWindow(t, "loose")
	h.press("2")
	if h.m.homeShown() {
		t.Fatal("home still open after 2")
	}
	wantWindowSide(t, h, "main")
	h.runAll(h.press("ctrl+b", "h"))
	h.press("4")
	wantWindowSide(t, h, "loose")
}

func TestHomeClickTabGoes(t *testing.T) {
	h := homeWindow(t, "loose")
	h.clicked(homeCell(t, h, "1b1", 12))
	if h.m.homeShown() {
		t.Fatal("home still open after a click on 1B1")
	}
	wantWindowSide(t, h, "1b1")
}

func TestHomeClickProjectGoesIn(t *testing.T) {
	h := homeWindow(t, "loose")
	h.clicked(homeCell(t, h, "project:sd-700", 12))
	if h.m.homeShown() {
		t.Fatal("home still open after a click on SD-700")
	}
	if last := h.srv.last(t, protocol.TypeProject); last.Project != "sd-700" {
		t.Fatalf("switched to %q, want sd-700", last.Project)
	}
}

func TestHomeClickFoldArrow(t *testing.T) {
	h := homeWindow(t, "loose")
	i := slices.IndexFunc(h.m.homePage.rows, func(r homeRow) bool { return r.id() == "project:sd-616" })
	h.clicked(homeCell(t, h, "project:sd-616", h.m.homeArrowCol(h.m.homePage.rows[i])))
	if !h.m.homeShown() || !h.m.homePage.folded["project:sd-616"] {
		t.Fatalf("home %v, folded %v; want SD-616 folded and home open", h.m.homeShown(), h.m.homePage.folded)
	}
}

func TestHomeDragStillMoves(t *testing.T) {
	h := homeWindow(t, "loose")
	h.update(click(homeCell(t, h, "1b1", 12)))
	h.update(drag(homeCell(t, h, "project:sd-700", 12)))
	h.update(release(homeCell(t, h, "project:sd-700", 12)))
	if mv := h.srv.last(t, protocol.TypeMoveTab); mv.Tab != "1b1" || mv.Project != "sd-700" {
		t.Fatalf("moved %+v, want 1b1 to sd-700", mv)
	}
	if !h.m.homeShown() {
		t.Fatal("a drag closed home")
	}
}

func TestHomeWheel(t *testing.T) {
	h := homeWindow(t, "loose")
	before := h.m.homePage.sel
	x, y := homeCell(t, h, "top", 4)
	h.update(wheel(false, x, y))
	if h.m.homePage.sel == before {
		t.Fatal("the wheel didn't move the highlight")
	}
}

func TestHomeSelectedNotPurple(t *testing.T) {
	h := homeWindow(t, "loose")
	i := h.m.homePage.sel
	line := ansi.Strip(h.m.homeTreeRow(h.m.homePage.rows[i], i, 60))
	if !strings.HasPrefix(line, "▶") {
		t.Errorf("the selected row is %q, want it marked ▶", line)
	}
	th := theme.Default()
	x, y := homeCell(t, h, h.m.homePage.rows[i].id(), 8)
	wantCell(t, screenOfView(h), "Home's selected row", x, y, nil, th.Selected)
}
