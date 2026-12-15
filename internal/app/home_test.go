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
	offScreen(t, "Home")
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
	offScreen(t, "Home")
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
	offScreen(t, "Home")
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
	offScreen(t, "Home")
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
	offScreen(t, "Home")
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
	offScreen(t, "Home")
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
	offScreen(t, "Home")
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
	offScreen(t, "Home")
	h := homeWindow(t, "1b1")
	if s := h.srv.last(t, protocol.TypeShow); !s.Covered || s.Focused != "1b1" || s.Shown[0].Tab != "1b1" {
		t.Fatalf("under home: %+v", s)
	}
	h.press("esc")
	if s := h.srv.last(t, protocol.TypeShow); s.Covered || s.Focused != "1b1" {
		t.Fatalf("back on the tab: %+v", s)
	}
}

// The settings page covers the tab: the show says so while it's open, and
// stops saying so when it closes.
func TestShowSaysCoveredUnderSettings(t *testing.T) {
	h := pickerWindow(t, "1b1")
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
	offScreen(t, "Home")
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
	offScreen(t, "Home")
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

// TestHomeNumbers: the numbers follow column 2 (see barorder.Rows), so at
// the top level only the loose tabs have one: the harness and the projects
// do not.
func TestHomeNumbers(t *testing.T) {
	offScreen(t, "Home")
	h := homeWindow(t, "loose")
	for id, want := range map[string]string{"loose": "1"} {
		if f := strings.Fields(strings.TrimPrefix(homeLine(t, h, id), "▶")); len(f) == 0 || f[0] != want {
			t.Errorf("row %s is %q, want it numbered %s", id, homeLine(t, h, id), want)
		}
	}
	for _, id := range []string{"h", "project:sd-616", "project:sd-700", "main", "1b1", "top"} {
		if f := strings.Fields(homeLine(t, h, id)); len(f) > 0 && strings.Trim(f[0], "0123456789") == "" {
			t.Errorf("row %s is %q, want no number", id, homeLine(t, h, id))
		}
	}
}

func TestHomeDigitGoes(t *testing.T) {
	offScreen(t, "Home")
	h := homeWindow(t, "main")
	h.press("1")
	if h.m.homeShown() {
		t.Fatal("home still open after 1")
	}
	wantWindowSide(t, h, "loose")
	h.runAll(h.press("ctrl+b", "h"))
	h.press("2") // no second loose tab, so no row 2
	if !h.m.homeShown() {
		t.Fatal("home closed after 2, which numbers no row")
	}
}

func TestHomeClickTabGoes(t *testing.T) {
	offScreen(t, "Home")
	h := homeWindow(t, "loose")
	h.clicked(homeCell(t, h, "1b1", 12))
	if h.m.homeShown() {
		t.Fatal("home still open after a click on 1B1")
	}
	wantWindowSide(t, h, "1b1")
}

func TestHomeClickProjectGoesIn(t *testing.T) {
	offScreen(t, "Home")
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
	offScreen(t, "Home")
	h := homeWindow(t, "loose")
	i := slices.IndexFunc(h.m.homePage.rows, func(r homeRow) bool { return r.id() == "project:sd-616" })
	h.clicked(homeCell(t, h, "project:sd-616", h.m.homeArrowCol(h.m.homePage.rows[i])))
	if !h.m.homeShown() || !h.m.homePage.folded["project:sd-616"] {
		t.Fatalf("home %v, folded %v; want SD-616 folded and home open", h.m.homeShown(), h.m.homePage.folded)
	}
}

func TestHomeDragStillMoves(t *testing.T) {
	offScreen(t, "Home")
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
	offScreen(t, "Home")
	h := homeWindow(t, "loose")
	before := h.m.homePage.sel
	x, y := homeCell(t, h, "top", 4)
	h.update(wheel(false, x, y))
	if h.m.homePage.sel == before {
		t.Fatal("the wheel didn't move the highlight")
	}
}

func TestHomeSelectedNotPurple(t *testing.T) {
	offScreen(t, "Home")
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

// fakeGitRepos makes any folder under /r/ a git repo, without looking on
// disk.
func fakeGitRepos(t *testing.T) {
	t.Helper()
	old := repoIsGit
	repoIsGit = func(dir string) bool { return strings.HasPrefix(dir, "/r/") }
	t.Cleanup(func() { repoIsGit = old })
}

// byRepoWindow is homeWindowWith tabs, with the tree by repo.
func byRepoWindow(t *testing.T, tabs []protocol.TabInfo) *harness {
	t.Helper()
	fakeGitRepos(t)
	h := homeWindowWith(t, tabs[0].ID, tabs)
	h.m.homePage.byRepo = true
	h.m.homeRebuild()
	return h
}

// homeTreeText is the home page's tree as plain rows, without the
// highlight's mark.
func homeTreeText(h *harness) []string {
	var out []string
	for _, l := range homeRowsText(h) {
		out = append(out, l[2:])
	}
	return out
}

// homeRowByID is the home page's row with id, failing the test without
// one.
func homeRowByID(t *testing.T, h *harness, id string) homeRow {
	t.Helper()
	at := slices.IndexFunc(h.m.homePage.rows, func(r homeRow) bool { return r.id() == id })
	if at < 0 {
		var ids []string
		for _, r := range h.m.homePage.rows {
			ids = append(ids, r.id())
		}
		t.Fatalf("no row %q in %q", id, ids)
	}
	return h.m.homePage.rows[at]
}

func wantTree(t *testing.T, h *harness, want []string) {
	t.Helper()
	if got := homeTreeText(h); !slices.Equal(got, want) {
		t.Fatalf("rows\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// By repo, the tree is each repo, then the projects with tabs in it, then
// the loose tabs under Top level; tabs outside a git repo are under Not in
// a repo, last.
func TestHomeByRepoTree(t *testing.T) {
	offScreen(t, "Home")
	h := byRepoWindow(t, []protocol.TabInfo{
		{ID: "a1", Name: "Session policy", Kind: "claude", Cwd: "/r/control-plane", Repo: "/r/control-plane", ProjectID: "sd-616"},
		{ID: "b1", Name: "Sending", Kind: "claude", Cwd: "/r/inout", Repo: "/r/inout", ProjectID: "sd-700", State: "needs_you"},
		{ID: "c1", Name: "cp zsh", Kind: "shell", Cwd: "/r/control-plane", Repo: "/r/control-plane"},
		{ID: "h1", Name: "home zsh", Kind: "shell", Cwd: "/home/me", Repo: "/home/me"},
	})
	wantTree(t, h, []string{
		"control-plane",
		"  SD-616",
		"    Session policy",
		"  Top level",
		"    cp zsh",
		"inout",
		"  SD-700",
		"    Sending",
		"Not in a repo",
		"  Top level",
		"    home zsh",
	})
	cp := homeRowByID(t, h, "repo:/r/control-plane")
	if cp.kind != homeRepoRow || cp.repo != "/r/control-plane" || cp.waiting != 0 {
		t.Fatalf("control-plane row %+v", cp)
	}
	if r := homeRowByID(t, h, "repo:/r/inout"); r.waiting != 1 {
		t.Fatalf("inout waiting %d, want 1", r.waiting)
	}
	// SD-616's server count says 1 waiting, but none of its tabs here are.
	if r := homeRowByID(t, h, "/r/control-plane|project:sd-616"); r.kind != homeProjectRow || r.waiting != 0 || r.repo != "/r/control-plane" {
		t.Fatalf("SD-616 row %+v", r)
	}
	if r := homeRowByID(t, h, "/r/inout|project:sd-700"); r.waiting != 1 {
		t.Fatalf("SD-700 waiting %d, want 1", r.waiting)
	}
	if r := homeRowByID(t, h, "/r/control-plane|c1"); r.kind != homeTabRow || r.project != "" {
		t.Fatalf("loose tab row %+v", r)
	}
	if r := homeRowByID(t, h, "repo:"); r.label() != "Not in a repo" || r.repo != "" {
		t.Fatalf("not in a repo row %+v", r)
	}
	homeRowByID(t, h, "|top")
	homeRowByID(t, h, "|h1")

	// Back by project, the ids are the project view's again.
	h.m.homePage.byRepo = false
	h.m.homeRebuild()
	if r := homeRowByID(t, h, "a1"); r.repo != "" {
		t.Fatalf("project view row %+v", r)
	}
}

// A project with tabs in two repos shows under both, each with that
// repo's tabs, and folding it under one leaves the other.
func TestHomeByRepoProjectInTwoRepos(t *testing.T) {
	offScreen(t, "Home")
	h := byRepoWindow(t, []protocol.TabInfo{
		{ID: "a1", Name: "cp work", Kind: "claude", Cwd: "/r/control-plane", Repo: "/r/control-plane", ProjectID: "sd-616"},
		{ID: "a2", Name: "inout work", Kind: "claude", Cwd: "/r/inout", Repo: "/r/inout", ProjectID: "sd-616"},
	})
	wantTree(t, h, []string{
		"control-plane",
		"  SD-616",
		"    cp work",
		"inout",
		"  SD-616",
		"    inout work",
	})
	h.m.homePage.folded["/r/control-plane|project:sd-616"] = true
	wantTree(t, h, []string{
		"control-plane",
		"  SD-616",
		"inout",
		"  SD-616",
		"    inout work",
	})
}

// A tab whose repo the server hasn't worked out yet is under Not in a
// repo, and an archived project's tabs show under their repo, muted, with
// no Archived heading.
func TestHomeByRepoUnknownRepo(t *testing.T) {
	offScreen(t, "Home")
	h := byRepoWindow(t, []protocol.TabInfo{
		{ID: "u1", Name: "starting", Kind: "shell", Cwd: "/r/inout"},
		{ID: "o1", Name: "old work", Kind: "claude", Cwd: "/r/inout", Repo: "/r/inout", ProjectID: "old"},
		{ID: "b1", Name: "Sending", Kind: "claude", Cwd: "/r/inout", Repo: "/r/inout", ProjectID: "sd-700"},
	})
	wantTree(t, h, []string{
		"inout",
		"  SD-700",
		"    Sending",
		"  SD-500 Old work",
		"    old work",
		"Not in a repo",
		"  Top level",
		"    starting",
	})
	if r := homeRowByID(t, h, "/r/inout|project:old"); !r.archived {
		t.Fatalf("archived project row %+v", r)
	}

	// The server works the repo out: the tab moves to its repo once it's
	// known to be git.
	tabs := slices.Clone(h.m.allTabs)
	tabs[0].Repo = "/r/new"
	h.runAll(h.update(serverMsg{gen: h.m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: homeProjects}}))
	wantTree(t, h, []string{
		"inout",
		"  SD-700",
		"    Sending",
		"  SD-500 Old work",
		"    old work",
		"new",
		"  Top level",
		"    starting",
	})
}

// A sub-session keeps its nesting under a parent in the same repo and
// project, and sits directly under its project otherwise.
func TestHomeByRepoSubSession(t *testing.T) {
	offScreen(t, "Home")
	h := byRepoWindow(t, []protocol.TabInfo{
		{ID: "p", Name: "parent", Kind: "claude", Cwd: "/r/inout", Repo: "/r/inout", ProjectID: "sd-616"},
		{ID: "c", Name: "child", Kind: "claude", Cwd: "/r/inout", Repo: "/r/inout", ProjectID: "sd-616", Parent: "p", Depth: 1},
		{ID: "g", Name: "grandchild", Kind: "shell", Cwd: "/r/inout", Repo: "/r/inout", ProjectID: "sd-616", Parent: "c", Depth: 2},
		{ID: "x", Name: "elsewhere", Kind: "claude", Cwd: "/r/control-plane", Repo: "/r/control-plane", ProjectID: "sd-616", Parent: "p", Depth: 1},
		{ID: "y", Name: "other project", Kind: "claude", Cwd: "/r/inout", Repo: "/r/inout", ProjectID: "sd-700", Parent: "p", Depth: 1},
	})
	wantTree(t, h, []string{
		"control-plane",
		"  SD-616",
		"    elsewhere",
		"inout",
		"  SD-616",
		"    parent",
		"      child",
		"        grandchild",
		"  SD-700",
		"    other project",
	})
}

// Two repos whose folders share a name stay two, in path order.
func TestHomeByRepoSameBaseName(t *testing.T) {
	offScreen(t, "Home")
	h := byRepoWindow(t, []protocol.TabInfo{
		{ID: "b", Name: "in b", Kind: "shell", Cwd: "/r/b/inout", Repo: "/r/b/inout"},
		{ID: "a", Name: "in a", Kind: "shell", Cwd: "/r/a/inout", Repo: "/r/a/inout"},
	})
	wantTree(t, h, []string{
		"inout",
		"  Top level",
		"    in a",
		"inout",
		"  Top level",
		"    in b",
	})
	if r := h.m.homePage.rows[0]; r.repo != "/r/a/inout" {
		t.Fatalf("first repo %q, want /r/a/inout", r.repo)
	}
	for _, repo := range []string{"/r/a/inout", "/r/b/inout"} {
		h.m.homeSelect("repo:" + repo)
		if s := h.plain(); !strings.Contains(s, repo) {
			t.Fatalf("details of %s lack its full path:\n%s", repo, s)
		}
	}
}

// A highlighted tab stays highlighted when the git check moves it from Not
// in a repo under its repo, and its details are asked for.
func TestHomeByRepoHighlightFollowsTab(t *testing.T) {
	offScreen(t, "Home")
	h := byRepoWindow(t, []protocol.TabInfo{
		{ID: "x", Name: "late", Kind: "claude", Cwd: "/r/inout", Repo: "/r/inout", ProjectID: "sd-700"},
		{ID: "y", Name: "other", Kind: "shell", Cwd: "/r/zed", Repo: "/r/zed"},
	})
	p := h.m.homePage
	delete(p.gitRepos, "/r/inout")
	h.m.homeRebuild()
	if !h.m.homeSelectTab("x") || p.rows[p.sel].repo != "" {
		t.Fatalf("setup: highlight %+v", p.rows[p.sel])
	}
	p.asked = ""
	h.update(homeFoldersMsg{repos: map[string]bool{"/r/inout": true}})
	if r := p.rows[p.sel]; r.kind != homeTabRow || r.tab.ID != "x" || r.repo != "/r/inout" {
		t.Fatalf("highlight is %+v, want tab x under /r/inout", r)
	}
	if p.asked != "tab:x" {
		t.Fatalf("details asked %q, want tab:x", p.asked)
	}
}

// Top level under a repo counts only that repo's top-level tabs.
func TestHomeByRepoTopLevelDetails(t *testing.T) {
	offScreen(t, "Home")
	h := byRepoWindow(t, []protocol.TabInfo{
		{ID: "a", Name: "in a", Kind: "shell", Cwd: "/r/a", Repo: "/r/a"},
		{ID: "b", Name: "in b", Kind: "claude", Cwd: "/r/b", Repo: "/r/b", State: "needs_you"},
		{ID: "c", Name: "in b too", Kind: "shell", Cwd: "/r/b", Repo: "/r/b"},
	})
	h.m.homeSelect("/r/a|top")
	if s := h.plain(); !strings.Contains(s, "1 tab outside any project") || strings.Contains(s, "waiting on you") {
		t.Fatalf("Top level under a:\n%s", s)
	}
	h.m.homeSelect("/r/b|top")
	if s := h.plain(); !strings.Contains(s, "2 tabs outside any project") || !strings.Contains(s, "1 waiting on you") {
		t.Fatalf("Top level under b:\n%s", s)
	}
}

// byRepoTabs is the TestHomeByRepoTree fixture.
var byRepoTabs = []protocol.TabInfo{
	{ID: "a1", Name: "Session policy", Kind: "claude", Cwd: "/r/control-plane", Repo: "/r/control-plane", ProjectID: "sd-616"},
	{ID: "b1", Name: "Sending", Kind: "claude", Cwd: "/r/inout", Repo: "/r/inout", ProjectID: "sd-700", State: "needs_you"},
	{ID: "c1", Name: "cp zsh", Kind: "shell", Cwd: "/r/control-plane", Repo: "/r/control-plane"},
	{ID: "h1", Name: "home zsh", Kind: "shell", Cwd: "/home/me", Repo: "/home/me"},
}

// byProjectWindow is homeWindowWith tabs, by project, with folders under
// /r/ taken as git repos.
func byProjectWindow(t *testing.T, tabs []protocol.TabInfo) *harness {
	t.Helper()
	fakeGitRepos(t)
	return homeWindowWith(t, tabs[0].ID, tabs)
}

func TestHomeRToggles(t *testing.T) {
	offScreen(t, "Home")
	h := byProjectWindow(t, byRepoTabs)
	before := homeTreeText(h)
	h.press("r")
	if got := homeTreeText(h); len(got) == 0 || got[0] != "control-plane" {
		t.Fatalf("after r: %q", got)
	}
	h.press("r")
	if got := homeTreeText(h); !slices.Equal(got, before) {
		t.Fatalf("after r r\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(before, "\n"))
	}
}

func TestHomeRKeepsTab(t *testing.T) {
	offScreen(t, "Home")
	h := byProjectWindow(t, byRepoTabs)
	h.m.homeSelect("b1")
	h.press("r")
	if r := h.m.homePage.rows[h.m.homePage.sel]; r.tab.ID != "b1" {
		t.Fatalf("after r highlighted %q, want b1", r.id())
	}
	h.press("r")
	if r := h.m.homePage.rows[h.m.homePage.sel]; r.id() != "b1" {
		t.Fatalf("after r r highlighted %q, want b1", r.id())
	}

	// Folded under its project in the project view, it still lands on the
	// tab after r then r.
	h.m.homeSelect("project:sd-700")
	h.press("h")
	if !h.m.homePage.folded["project:sd-700"] {
		t.Fatal("SD-700 didn't fold")
	}
	h.m.homePage.byRepo = true
	h.m.homeRebuild()
	h.m.homeSelectTab("b1")
	h.press("r")
	if r := h.m.homePage.rows[h.m.homePage.sel]; r.id() != "b1" {
		t.Fatalf("back by project highlighted %q, want b1", r.id())
	}
	if h.m.homePage.folded["project:sd-700"] {
		t.Fatal("SD-700 still folded over the highlighted tab")
	}

	// A project highlighted stays highlighted, at its first row.
	h.m.homeSelect("project:sd-616")
	h.press("r")
	if r := h.m.homePage.rows[h.m.homePage.sel]; r.id() != "/r/control-plane|project:sd-616" {
		t.Fatalf("by repo highlighted %q, want SD-616", r.id())
	}
	// A repo row has no row by project: the first row is highlighted.
	h.m.homeSelect("repo:/r/inout")
	h.press("r")
	if h.m.homePage.sel != 0 {
		t.Fatalf("by project highlighted %q, want the first row", h.m.homePage.rows[h.m.homePage.sel].id())
	}
}

func TestHomeOpenSelectsFocusedByRepo(t *testing.T) {
	offScreen(t, "Home")
	h := byProjectWindow(t, byRepoTabs)
	h.press("r", "esc")
	h.m.focused = "c1"
	h.m.openHome()
	if r := h.m.homePage.rows[h.m.homePage.sel]; r.id() != "/r/control-plane|c1" {
		t.Fatalf("open by repo highlighted %q, want c1", r.id())
	}
}

// Back (clicked, or Enter on it in the tab bar) opens Home with the
// project's row highlighted, which by repo is its first row under a repo.
func TestHomeGoBackByRepo(t *testing.T) {
	offScreen(t, "Home")
	h := byProjectWindow(t, byRepoTabs)
	h.press("r", "esc")
	h.m.goBack("sd-700")
	if r := h.m.homePage.rows[h.m.homePage.sel]; r.id() != "/r/inout|project:sd-700" {
		t.Fatalf("back highlighted %q, want SD-700", r.id())
	}
}

func TestHomeByRepoNumbers(t *testing.T) {
	offScreen(t, "Home")
	tabs := append(slices.Clone(byRepoTabs),
		protocol.TabInfo{ID: "a2", Name: "inout work", Kind: "claude", Cwd: "/r/inout", Repo: "/r/inout", ProjectID: "sd-616"})
	h := byProjectWindow(t, tabs)
	num := func(id string) string {
		f := strings.Fields(strings.TrimPrefix(homeLine(t, h, id), "▶"))
		if len(f) == 0 {
			return ""
		}
		return f[0]
	}
	want := map[string]string{"project:sd-616": num("project:sd-616"), "project:sd-700": num("project:sd-700"), "c1": num("c1")}
	h.press("r")
	for id, n := range map[string]string{
		"/r/control-plane|project:sd-616": want["project:sd-616"],
		"/r/inout|project:sd-616":         want["project:sd-616"],
		"/r/inout|project:sd-700":         want["project:sd-700"],
		"/r/control-plane|c1":             want["c1"],
	} {
		if got := num(id); n == "" || got != n {
			t.Errorf("row %s is %q, want it numbered %q", id, homeLine(t, h, id), n)
		}
	}
	if got := num("repo:/r/inout"); strings.Trim(got, "0123456789") == "" {
		t.Errorf("repo row is %q, want no number", homeLine(t, h, "repo:/r/inout"))
	}
}

func TestHomeByRepoEnterRepoFolds(t *testing.T) {
	offScreen(t, "Home")
	h := byRepoWindow(t, byRepoTabs)
	h.m.homeSelect("repo:/r/inout")
	h.press("enter")
	if !h.m.homeShown() || !h.m.homePage.folded["repo:/r/inout"] {
		t.Fatalf("home %v, folded %v; want inout folded and home open", h.m.homeShown(), h.m.homePage.folded)
	}
	h.press("enter")
	if h.m.homePage.folded["repo:/r/inout"] {
		t.Fatal("enter again didn't unfold inout")
	}
	// A click on it does the same.
	h.clicked(homeCell(t, h, "repo:/r/inout", 12))
	if !h.m.homeShown() || !h.m.homePage.folded["repo:/r/inout"] {
		t.Fatalf("click: home %v, folded %v", h.m.homeShown(), h.m.homePage.folded)
	}
}

func TestHomeByRepoDragOntoProject(t *testing.T) {
	offScreen(t, "Home")
	h := byRepoWindow(t, byRepoTabs)
	h.update(click(homeCell(t, h, "/r/control-plane|a1", 12)))
	h.update(drag(homeCell(t, h, "/r/inout|project:sd-700", 12)))
	h.update(release(homeCell(t, h, "/r/inout|project:sd-700", 12)))
	if mv := h.srv.last(t, protocol.TypeMoveTab); mv.Tab != "a1" || mv.Project != "sd-700" {
		t.Fatalf("moved %+v, want a1 to sd-700", mv)
	}
}

func TestHomeByRepoFolderLabel(t *testing.T) {
	offScreen(t, "Home")
	h := byRepoWindow(t, []protocol.TabInfo{
		{ID: "m", Name: "main checkout", Kind: "shell", Cwd: "/r/inout", Repo: "/r/inout"},
		{ID: "w", Name: "worktree", Kind: "shell", Cwd: "/r/inout-x", Repo: "/r/inout"},
	})
	if line := homeLine(t, h, "/r/inout|m"); strings.Contains(line, "  inout") {
		t.Errorf("main checkout row %q repeats the repo's name", line)
	}
	if line := homeLine(t, h, "/r/inout|w"); !strings.Contains(line, "inout-x") {
		t.Errorf("worktree row %q doesn't show inout-x", line)
	}
	// By project, the folder still shows.
	h.press("r")
	if line := homeLine(t, h, "m"); !strings.Contains(line, "  inout") {
		t.Errorf("by project, row %q doesn't show inout", line)
	}
}

func TestHomeByRepoStrip(t *testing.T) {
	offScreen(t, "Home")
	h := byProjectWindow(t, byRepoTabs)
	if !strings.Contains(h.plain(), "r by repo") {
		t.Fatalf("strip doesn't offer by repo:\n%s", h.plain())
	}
	h.press("r")
	if !strings.Contains(h.plain(), "r by project") {
		t.Fatalf("strip doesn't offer by project:\n%s", h.plain())
	}
}

// By repo with no tabs, there are no rows, and nothing breaks.
func TestHomeByRepoNoTabs(t *testing.T) {
	offScreen(t, "Home")
	h := byProjectWindow(t, byRepoTabs)
	h.press("r")
	h.update(serverMsg{gen: h.m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Projects: homeProjects}})
	if len(h.m.homePage.rows) != 0 {
		t.Fatalf("rows %q, want none", homeTreeText(h))
	}
	h.press("j", "k", "G", "enter", "l", "h", "m", "a", "ctrl+o")
	_ = h.plain()
	h.press("r")
	if got := homeTreeText(h); len(got) == 0 || got[0] != topLevelHeading {
		t.Fatalf("back by project: %q", got)
	}
}

// A repo row's details are its full path, its tabs and projects, and
// what's waiting on A.
func TestHomeByRepoGolden(t *testing.T) {
	offScreen(t, "Home")
	h := byRepoWindow(t, byRepoTabs)
	h.m.homeSelect("repo:/r/inout")
	h.m.homeSync()
	golden(t, h, "home-by-repo")
	h.m.homeSelect("repo:/r/control-plane")
	if s := h.plain(); !strings.Contains(s, "2 tabs in 1 project") {
		t.Fatalf("control-plane details:\n%s", s)
	}
	h.m.homeSelect("repo:")
	if s := h.plain(); !strings.Contains(s, "1 tab in 0 projects") || strings.Contains(s, "/home/me") {
		t.Fatalf("Not in a repo details:\n%s", s)
	}
}

// On a tab row at 120 columns, the strip still says how to leave: what's
// cut at narrow widths is the tab-only keys at its end.
func TestHomeStripKeepsEsc(t *testing.T) {
	offScreen(t, "Home")
	h := homeWindow(t, "1b1")
	if r := h.m.homePage.rows[h.m.homePage.sel]; r.kind != homeTabRow {
		t.Fatalf("highlighted %q, want a tab row", r.id())
	}
	lines := strings.Split(h.plain(), "\n")
	if strip := lines[len(lines)-1]; !strings.Contains(strip, "esc back") {
		t.Fatalf("strip %q, want esc back in it", strip)
	}
}
