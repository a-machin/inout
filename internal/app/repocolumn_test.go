package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// repoProjects are InOut, the home of /src/inout, Beta in that repo, Solo in
// a repo with no home, Kept in one whose home is archived, and Loose in none.
var repoProjects = []protocol.ProjectInfo{
	{ID: "in", Name: "InOut", Main: "inm", Repo: "/src/inout", Home: "/src/inout", BoardTodo: 3, BoardDoing: 1},
	{ID: "pb", Name: "Beta", Main: "bm", Repo: "/src/inout", BoardTodo: 3, BoardDoing: 1},
	{ID: "ps", Name: "Solo", Repo: "/src/solo"},
	{ID: "pk", Name: "Kept", Repo: "/src/kept"},
	{ID: "po", Name: "Old", Repo: "/src/kept", Home: "/src/kept", Archived: true},
	{ID: "pl", Name: "Loose"},
}

var repoTabs = []protocol.TabInfo{
	{ID: "h", Name: "harness", Kind: "claude", Role: "harness", State: "done"},
	{ID: "inm", Name: "main InOut", Kind: "claude", ProjectID: "in", Key: "main", State: "working"},
	{ID: "in1", Name: "in one", Kind: "shell", ProjectID: "in"},
	{ID: "bm", Name: "main Beta", Kind: "claude", ProjectID: "pb", Key: "main"},
	{ID: "fb", Name: "forum", Kind: "forum", ProjectID: "pb"},
	{ID: "nb", Name: "notes", Kind: "notes", ProjectID: "pb"},
	{ID: "db", Name: "board", Kind: "board", ProjectID: "pb"},
	{ID: "b1", Name: "beta one", Kind: "shell", ProjectID: "pb"},
	{ID: "b2", Name: "beta two", Kind: "shell", ProjectID: "pb"},
	{ID: "s1", Name: "solo one", Kind: "shell", ProjectID: "ps"},
	{ID: "k1", Name: "kept one", Kind: "shell", ProjectID: "pk"},
	{ID: "o1", Name: "loose one", Kind: "shell", ProjectID: "pl"},
}

func repoTab(id string) protocol.TabInfo {
	return repoTabs[slices.IndexFunc(repoTabs, func(t protocol.TabInfo) bool { return t.ID == id })]
}

// repoWindow is a w×h window on tab on of repoTabs.
func repoWindow(t *testing.T, on string, w, h int) *harness {
	t.Helper()
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	win := start(t, s, w, h, nil)
	win.m.openOn = on
	win.repoServer(repoTab(on).ProjectID)
	win.srv.take()
	return win
}

// repoServer is the server's list with the window in project.
func (h *harness) repoServer(project string) {
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: repoProjects, Project: project})
}

// repoFollow answers the shows sent as the server does (see follow).
func (h *harness) repoFollow() []protocol.Message {
	sent := h.srv.take()
	for _, m := range sent {
		if m.Type == protocol.TypeShow && baseOf(m) != "" {
			h.repoServer(repoTab(baseOf(m)).ProjectID)
		}
	}
	return sent
}

// columnRows is column 2's rows from its first heading down, the blank ones
// left out, a heading as its text and any other row by its symbol and text.
func columnRows(m *Model) []string {
	var out []string
	from := false
	for _, r := range m.shell.list.rows(m) {
		from = from || r.Kind == lrHeading
		if from && !r.spacer() {
			out = append(out, strings.TrimSpace(r.Symbol+" "+r.Left))
		}
	}
	return out
}

func TestRepoSectionRows(t *testing.T) {
	for on, want := range map[string][]string{
		"b1": {"REPO", "✳ inout main agent", "☐ Board", "PROJECT", "✳ Project harness", "✎ Notes", "# Forum",
			"SESSIONS 2", "beta one", "beta two"},
		"in1": {"REPO", "✳ inout main agent", "☐ Board", "PROJECT", "✎ Notes", "# Forum", "SESSIONS 1", "in one"},
		"s1": {"REPO", "+ No main agent · add one", "☐ Board", "PROJECT", "✳ Project harness", "✎ Notes", "# Forum",
			"SESSIONS 1", "solo one"},
		"k1": {"REPO", "Its home, Old, is archived", "☐ Board", "PROJECT", "✳ Project harness", "✎ Notes", "# Forum",
			"SESSIONS 1", "kept one"},
		"o1": {"PROJECT", "✳ Project harness", "✎ Notes", "# Forum", "☐ Board", "SESSIONS 1", "loose one"},
	} {
		h := repoWindow(t, on, 200, 60)
		if got := columnRows(h.m); !slices.Equal(got, want) {
			t.Errorf("on %s column 2 has\n%q\nwant\n%q", on, got, want)
		}
	}
}

// The REPO rows show no key: what the repo's agent is doing, and the board's
// cards.
func TestRepoRowsShowNoKeys(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	for _, r := range h.m.shell.list.rows(h.m) {
		if r.Kind == lrRepoAgent && r.Right != "◌" || r.Kind == lrBoard && r.Right != "3 · 1" {
			t.Errorf("%q has %q at its right", r.Left, r.Right)
		}
	}
	h = repoWindow(t, "s1", 200, 60)
	for _, r := range h.m.shell.list.rows(h.m) {
		if (r.Kind == lrRepoOffer || r.Kind == lrBoard) && r.Right != "" {
			t.Errorf("%q has %q at its right", r.Left, r.Right)
		}
	}
}

// onRepoAgent checks the window is on the repo's main agent with column 2
// still listing Beta.
func onRepoAgent(t *testing.T, h *harness, after string) {
	t.Helper()
	if h.m.focused != "inm" || h.m.viewed() != "pb" {
		t.Fatalf("%s: on %q listing %q, want inm listing Beta", after, h.m.focused, h.m.viewed())
	}
	rows := h.m.shell.list.rows(h.m)
	h.m.shell.list.sync(h.m, rows)
	if i := openRow(h.m, rows); i < 0 || rows[i].Kind != lrRepoAgent {
		t.Fatalf("%s: the open row is %d", after, i)
	}
}

// Going to the repo's main agent from Beta, by enter or a click, leaves
// column 2 on Beta, before and after the server moves the window, and the
// project's keys and numbers are still Beta's.
func TestRepoAgentStaysInTheProject(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.m.Focus(BlockList)
	rows := h.m.shell.list.rows(h.m)
	h.m.shell.list.put(rows, slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == lrRepoAgent }))
	h.press("enter")
	onRepoAgent(t, h, "enter")
	h.repoFollow()
	onRepoAgent(t, h, "the server's answer")
	if h.m.shell.focus != BlockTerminal {
		t.Fatalf("the keys are in %v, want the terminal", h.m.shell.focus)
	}
	if got := h.m.projectHere(); got != "pb" {
		t.Fatalf("the project float would be %q's", got)
	}
	if i := slices.IndexFunc(h.m.col1AllRows(), func(r col1Row) bool { return r.key() == projectRow("pb") }); i != h.m.placeRow(h.m.col1AllRows()) {
		t.Fatal("column 1 isn't on Beta")
	}

	// The harness key is Beta's, and again goes back to the repo's agent.
	h.m.fixedKey("harness")
	h.repoFollow()
	if h.m.focused != "bm" || h.m.viewed() != "pb" {
		t.Fatalf("the harness key went to %q listing %q", h.m.focused, h.m.viewed())
	}
	h.m.fixedKey("harness")
	h.repoFollow()
	onRepoAgent(t, h, "the harness key again")

	// A new shell opens from a tab of Beta's.
	h.m.askNewTab(protocol.Message{Kind: "shell"})
	if sent := h.srv.take(); !slices.ContainsFunc(sent, func(m protocol.Message) bool {
		return m.Type == protocol.TypeNew && repoTab(m.Tab).ProjectID == "pb"
	}) {
		t.Fatalf("a new shell sent %+v", sent)
	}
}

// Picking the home itself, in column 1, lists the home though its last tab
// is its main agent, and so does going there another way from elsewhere.
func TestRepoAgentFromTheHomeListsTheHome(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.m.goToRepoAgent("in")
	h.repoFollow()
	onRepoAgent(t, h, "going there")
	h.m.SelectProject("in")
	h.repoFollow()
	if h.m.viewed() != "in" || h.m.focused != "inm" {
		t.Fatalf("picking InOut lists %q on %q", h.m.viewed(), h.m.focused)
	}
	h.m.SelectTab("b1")
	h.repoFollow()
	h.m.goToRepoAgent("in")
	h.repoFollow()
	h.m.SelectTab("s1")
	h.repoFollow()
	h.m.SelectTab("inm")
	h.repoFollow()
	if h.m.viewed() != "in" {
		t.Fatalf("from Solo it lists %q, want InOut", h.m.viewed())
	}
}

// Next and previous go through column 2 as it's drawn, the REPO rows
// included and the headings and the offer not, and never leave Beta.
func TestWalkGoesThroughTheRepoRows(t *testing.T) {
	h := repoWindow(t, "b2", 200, 60)
	want := []string{"inm", "db", "bm", "nb", "fb", "b1", "b2"}
	for _, key := range []string{"ctrl+shift+n", "ctrl+shift+p"} {
		var got []string
		for range want {
			h.press(key)
			h.repoFollow()
			got = append(got, h.m.focused)
			if h.m.viewed() != "pb" {
				t.Fatalf("%s to %s lists %q", key, h.m.focused, h.m.viewed())
			}
		}
		w := slices.Clone(want)
		if key == "ctrl+shift+p" {
			slices.Reverse(w)
			w = append(w[1:], w[0])
		}
		if !slices.Equal(got, w) {
			t.Fatalf("%s goes %v, want %v", key, got, w)
		}
	}
	// Quicker than the server: each press goes on from the last.
	h.press("ctrl+shift+n", "ctrl+shift+n", "ctrl+shift+n")
	if h.m.focused != "bm" {
		t.Fatalf("three quick steps end on %q, want Beta's harness", h.m.focused)
	}

	h = repoWindow(t, "s1", 200, 60)
	if slices.ContainsFunc(h.m.shell.list.stops(h.m), func(r listRow) bool { return r.Kind == lrRepoOffer }) {
		t.Fatal("next and previous stop on the offer")
	}
}

// Folding REPO hides its rows, and next then skips them. Numbers stay the
// sessions'.
func TestRepoSectionFoldsAndNumbers(t *testing.T) {
	h := repoWindow(t, "b2", 200, 60)
	h.m.shell.list.fold(h.m, "repo")
	if got := columnRows(h.m); !slices.Equal(got[:3], []string{"▸ REPO", "PROJECT", "✳ Project harness"}) {
		t.Fatalf("folded %q", got)
	}
	h.press("ctrl+shift+n")
	if h.m.focused != "bm" {
		t.Fatalf("next goes to %q, want Beta's harness", h.m.focused)
	}
	for _, r := range h.m.shell.list.rows(h.m) {
		if (r.Num > 0) != (r.Kind == lrSession) {
			t.Errorf("%q has the number %d", r.Left, r.Num)
		}
	}
}

// Making a main agent is only ever enter or a click on the offer: j and k onto
// it ask for nothing, and it's asked for once.
func TestRepoOffer(t *testing.T) {
	h := repoWindow(t, "s1", 200, 60)
	h.m.Focus(BlockList)
	reached := false
	asks := func() (n int) {
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeRepoHome && m.Project == "ps" && m.ID != "" {
				n++
			}
		}
		return n
	}
	offer := func() (listRow, bool) {
		rows := h.m.shell.list.rows(h.m)
		i := slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == lrRepoOffer })
		h.m.shell.list.put(rows, i)
		return rows[i], i >= 0
	}
	for range 8 {
		h.press("k")
		on := h.m.shell.list.rows(h.m)[h.m.shell.list.cursor].Kind
		reached = reached || on == lrRepoOffer
	}
	h.press("j", "j")
	if !reached {
		t.Fatal("k never reached the offer")
	}
	if n := asks(); n != 0 {
		t.Fatalf("moving through the rows asked %d times", n)
	}
	offer()
	if hints := h.m.shell.list.Hints(h.m); hints[0].Label != "add one" {
		t.Fatalf("the bar says %+v", hints[0])
	}
	h.press("enter")
	h.press("enter")
	if n := asks(); n != 1 {
		t.Fatalf("enter twice asked %d times, want once", n)
	}
	if r, _ := offer(); r.Left != "Adding a main agent…" {
		t.Fatalf("while it's made the row says %q", r.Left)
	}
	h.server(protocol.Message{Type: protocol.TypeError, ID: h.m.shell.repoAsk.id, Text: "no room"})
	if r, _ := offer(); h.m.notice != "no room" || r.Left != "No main agent · add one" {
		t.Fatalf("refused, the row says %q and the bar %q", r.Left, h.m.notice)
	}
}

// A click on the repo's agent goes there as enter does.
func TestRepoAgentClick(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	rows := h.m.shell.list.rows(h.m)
	y := slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == lrRepoAgent })
	h.m.shell.list.Mouse(h.m, BlockMouse{Kind: MousePress, Button: tea.MouseLeft, X: 5, Y: y - h.m.shell.list.top})
	h.repoFollow()
	onRepoAgent(t, h, "a click")
}

// A window too narrow for the columns lists the same rows.
func TestRepoSectionNarrow(t *testing.T) {
	h := repoWindow(t, "b1", 90, 30)
	if got := columnRows(h.m); len(got) < 3 || got[0] != "REPO" || got[1] != "✳ inout main agent" {
		t.Fatalf("narrow column 2 has %q", got)
	}
}

// The project float has the fixed rows of column 2 in the same order, in each
// kind of project.
func TestFloatFollowsTheRepoRows(t *testing.T) {
	for _, on := range []string{"b1", "in1", "s1", "k1", "o1"} {
		h := repoWindow(t, on, 200, 60)
		var rows, float []string
		for _, r := range h.m.shell.list.rows(h.m) {
			if fixedRow(r.Kind) != "" {
				rows = append(rows, strings.TrimPrefix(r.Left, "# "))
			}
		}
		f := &scopeFloat{scope: ProjectFloat, project: repoTab(on).ProjectID}
		for _, p := range f.tabs(h.m) {
			float = append(float, p.Title)
		}
		if !slices.Equal(rows, float) {
			t.Errorf("on %s column 2 has %v, the project float %v", on, rows, float)
		}
	}
}

// In the float, the repo's agent shows over Beta, and in the home its own
// key opens it.
func TestFloatShowsTheRepoAgent(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.m.OpenScope(ProjectFloat, repoAgentTab)
	if f := h.m.openScope(); f == nil || f.tab != "inm" || f.project != "pb" || h.m.focused != "b1" {
		t.Fatalf("the float is %+v over %q", f, h.m.focused)
	}
	h = repoWindow(t, "in1", 200, 60)
	h.m.OpenScope(ProjectFloat, "harness")
	if f := h.m.openScope(); f == nil || f.tab != "inm" {
		t.Fatalf("InOut's harness in its float is %+v", f)
	}
}

// Viewing a project with no tabs from the repo's agent, a new tab is asked for
// in that project by name.
func TestNewTabFromTheRepoAgentOfAnEmptyProject(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	projects := append(slices.Clone(repoProjects), protocol.ProjectInfo{ID: "pe", Name: "Empty", Repo: "/src/inout"})
	serve := func(project string) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: projects, Project: project})
	}
	serve("pb")
	h.m.SelectProject("pe")
	serve("pe")
	h.m.goToRepoAgent("in")
	serve("in")
	if h.m.viewed() != "pe" || h.m.focused != "inm" {
		t.Fatalf("on %q listing %q, want inm listing Empty", h.m.focused, h.m.viewed())
	}
	h.srv.take()
	h.m.askNewTab(protocol.Message{Kind: "shell"})
	if m := h.srv.last(t, protocol.TypeNew); m.Project != "pe" || m.Tab != "" {
		t.Fatalf("a new shell sent %+v", m)
	}
}

// The palette's numbers and keys are for the project column 2 lists.
func TestPaletteFromTheRepoAgent(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.m.goToRepoAgent("in")
	h.repoFollow()
	for _, it := range h.m.paletteProjectActions("harness", h.m.paletteProjects("")) {
		if it.kind == palHarness && (it.right != "") != (it.project == "pb") {
			t.Errorf("%q has the key %q", it.label, it.right)
		}
	}
}

// The repo's agent is called one thing: on its row, the terminal's title and
// the Session block.
func TestRepoAgentHasOneName(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.m.goToRepoAgent("in")
	h.repoFollow()
	p := h.plain()
	if !strings.Contains(p, "╭ inout › inout main agent") || strings.Count(p, "inout main agent") != 3 || strings.Count(p, "Project harness") != 1 {
		t.Fatalf("the names differ:\n%s", p)
	}
}

// The changes and the numbers are those of the project column 2 lists.
func TestKeysFromTheRepoAgent(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.m.goToRepoAgent("in")
	h.repoFollow()
	h.m.openActivity(keys.Changes)
	if p := h.plain(); !strings.Contains(p, "Changes · Beta") {
		t.Fatalf("the changes aren't Beta's:\n%s", p)
	}
	h.m.CloseFloat()
	h.press("ctrl+b", "2")
	h.repoFollow()
	if h.m.focused != "b2" {
		t.Fatalf("2 went to %q, want Beta's second session", h.m.focused)
	}
}

// A project's float opens the first time on the project's own harness, not on
// the repo's agent before it.
func TestFloatOpensOnTheProjectsHarness(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.m.OpenScope(ProjectFloat, "")
	if _, tab, _ := h.m.ScopeOpen(); tab != "harness" {
		t.Fatalf("it opened on %q", tab)
	}
}

// viewingBeta is a window on the repo's agent, gone to from Beta's first
// session.
func viewingBeta(t *testing.T) *harness {
	t.Helper()
	h := repoWindow(t, "b1", 200, 60)
	h.m.goToRepoAgent("in")
	h.repoFollow()
	onRepoAgent(t, h, "going there")
	return h
}

// Two steps quicker than the server: its list for the first, with the window
// already on the way to the second, still leaves column 2 on Beta.
func TestQuickStepsStayInTheProject(t *testing.T) {
	h := repoWindow(t, "b2", 200, 60)
	h.press("ctrl+shift+n", "ctrl+shift+n") // the agent, then Beta's board
	h.srv.take()
	h.repoServer("in")
	if h.m.focused != "db" || h.m.viewed() != "pb" {
		t.Fatalf("on %q listing %q, want Beta's board", h.m.focused, h.m.viewed())
	}
	h.press("ctrl+shift+n")
	if h.m.focused != "bm" {
		t.Fatalf("a third step went to %q, want Beta's harness", h.m.focused)
	}
	h.repoServer("pb")
	h.m.SelectTab("inm") // another way than from its row, once back
	h.repoFollow()
	if h.m.viewed() != "in" {
		t.Fatalf("it lists %q, want InOut", h.m.viewed())
	}
}

// Going on to another repo's project keeps Beta listed until the server has
// moved the window, as from any project, and never lists InOut on the way.
func TestLeavingTheRepoAgent(t *testing.T) {
	for name, leave := range map[string]func(h *harness){
		"its tab": func(h *harness) { h.m.SelectTab("s1") },
		"picked":  func(h *harness) { h.m.SelectProject("ps") },
	} {
		h := viewingBeta(t)
		leave(h)
		if got := h.m.viewed(); got != "pb" {
			t.Errorf("%s: on the way it lists %q, want Beta", name, got)
		}
		if got := h.m.projectHere(); got != "ps" {
			t.Errorf("%s: the project float would be %q's, want Solo's", name, got)
		}
		h.repoFollow()
		if h.m.viewed() != "ps" || h.m.focused != "s1" {
			t.Errorf("%s: it lists %q on %q", name, h.m.viewed(), h.m.focused)
		}
	}
}

// Picking a project with nothing open lists that, though the agent is still the
// last tab.
func TestPickingAnEmptyProjectFromTheRepoAgent(t *testing.T) {
	h := viewingBeta(t)
	projects := append(slices.Clone(repoProjects), protocol.ProjectInfo{ID: "pe", Name: "Empty"})
	serve := func(project string) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: projects, Project: project})
	}
	serve("in")
	h.m.SelectProject("pe")
	serve("pe")
	if h.m.viewed() != "pe" || h.m.projectHere() != "pe" {
		t.Fatalf("it lists %q, and the float would be %q's", h.m.viewed(), h.m.projectHere())
	}
}

// Everything picked, or Beta archived, ends viewing it.
func TestViewingEnds(t *testing.T) {
	h := viewingBeta(t)
	h.m.SelectEverything()
	h.update(nil)
	h.m.goToWaiting("inm")
	h.repoFollow()
	if h.m.viewed() != "in" {
		t.Errorf("from Everything it lists %q, want InOut", h.m.viewed())
	}

	h = viewingBeta(t)
	archived := slices.Clone(repoProjects)
	archived[1].Archived = true
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: archived, Project: "in"})
	h.repoServer("in")
	if h.m.viewed() != "in" {
		t.Errorf("Beta archived and restored, it lists %q, want InOut", h.m.viewed())
	}
}

// Picking InOut lists it, and picking Beta stays put, from the agent.
func TestPickingFromTheRepoAgent(t *testing.T) {
	for id, want := range map[string]string{"in": "in", "pb": "pb"} {
		h := viewingBeta(t)
		h.m.openProjectPicker()
		h.m.pickProject(slices.IndexFunc(h.m.picker.rows, func(r pickRow) bool { return r.project == id }))
		h.repoFollow()
		if h.m.viewed() != want || h.m.focused != "inm" {
			t.Errorf("the picker, for %s: it lists %q on %q", id, h.m.viewed(), h.m.focused)
		}
	}
	h := viewingBeta(t)
	b := &findBlock{}
	if b.open(h.m, findHit{Group: findProjects, Project: "in"}) || !b.open(h.m, findHit{Group: findProjects, Project: "pb"}) {
		t.Error("search has InOut as open and not Beta")
	}
}

// Going back to the agent, however, lists Beta again: esc in search, the key
// back from what needs the user, and the previous session.
func TestBackToTheRepoAgent(t *testing.T) {
	for name, back := range map[string]func(h *harness){
		"search": func(h *harness) {
			b := &findBlock{was: h.m.Selection()}
			h.m.SelectTab("s1")
			h.repoFollow()
			b.restore(h.m)
		},
		"return": func(h *harness) {
			h.m.reviewFrom = "inm"
			h.m.SelectTab("s1")
			h.repoFollow()
			h.m.goBackFromReview()
		},
		"previous": func(h *harness) {
			h.m.recent = []string{"inm"}
			h.m.SelectTab("s1")
			h.repoFollow()
			h.m.previousSession()
		},
	} {
		h := viewingBeta(t)
		back(h)
		h.repoFollow()
		onRepoAgent(t, h, name)
	}
}

// A shell of InOut's own opens in InOut.
func TestHomesShellFromTheRepoAgent(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	tabs := append(slices.Clone(repoTabs), protocol.TabInfo{ID: "sh", Name: "zsh", Kind: "shell", ProjectID: "in", FloatShell: true})
	serve := func(project string) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: repoProjects, Project: project})
	}
	serve("pb")
	h.m.goToRepoAgent("in")
	serve("in")
	h.m.goToShell("sh")
	serve("in")
	if f := h.m.openScope(); f == nil || f.on != "sh" || f.project != "in" {
		t.Fatalf("the shell's float is %+v", f)
	}
}

// A new server knows nothing of what the last was asked, so the offer is back.
// Until then another repo's can still be taken up.
func TestRepoOfferAfterAReconnect(t *testing.T) {
	h := repoWindow(t, "s1", 200, 60)
	h.m.makeRepoAgent()
	h.srv.take()
	h.m.SelectTab("o1")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: append(slices.Clone(repoProjects[:5]),
		protocol.ProjectInfo{ID: "pl", Name: "Loose", Repo: "/src/loose"}), Project: "pl"})
	h.srv.take()
	h.m.makeRepoAgent()
	if m := h.srv.last(t, protocol.TypeRepoHome); m.Project != "pl" {
		t.Fatalf("asked for %+v", m)
	}
	h.update(reconnectedMsg{srv: h.srv})
	if h.m.shell.repoAsk.id != "" {
		t.Fatal("still waiting on the server that went")
	}
}

// A repo not worked out yet, just after a reconnect, leaves column 2 on Beta.
func TestViewingWithTheRepoUnknown(t *testing.T) {
	h := viewingBeta(t)
	unknown := slices.Clone(repoProjects)
	unknown[1].Repo = ""
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: unknown, Project: "in"})
	h.repoServer("in")
	onRepoAgent(t, h, "the repo known again")
}

// A home whose agent isn't running has it started by enter, never by moving
// onto the row.
func TestRepoAgentNotRunning(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.server(protocol.Message{Type: protocol.TypeTabs, Project: "pb", Projects: repoProjects,
		Tabs: slices.DeleteFunc(slices.Clone(repoTabs), func(t protocol.TabInfo) bool { return t.ID == "inm" })})
	h.srv.take()
	h.m.Focus(BlockList)
	rows := h.m.shell.list.rows(h.m)
	at := slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == lrRepoAgent })
	h.m.shell.list.put(rows, at)
	h.m.shell.list.land(h.m, rows)
	h.srv.none(t, protocol.TypeRepoHome)
	if h.m.notice != "" {
		t.Errorf("moving onto it says %q", h.m.notice)
	}
	if hints := h.m.shell.list.Hints(h.m); hints[0].Label != "start" {
		t.Errorf("the bar says %+v", hints[0])
	}
	h.press("enter")
	ask := h.srv.last(t, protocol.TypeHarness)
	if ask.Project != "in" {
		t.Fatalf("enter asked for %+v", ask)
	}
	if r := rowWith(t, h.m.shell.list.rows(h.m), "inout main agent"); r.Right != "starting" {
		t.Errorf("its row says %q", r.Right)
	}
	h.m.OpenScope(ProjectFloat, repoAgentTab)
	if p := h.plain(); !strings.Contains(p, "inout main agent isn't running") {
		t.Errorf("its float says\n%s", p)
	}
}

// A shell opened from the agent that ends unused goes back to the tab of
// Beta's it opened from, as the server has it.
func TestNewTabFromTheRepoAgentGoesBack(t *testing.T) {
	h := viewingBeta(t)
	h.m.askNewTab(protocol.Message{Kind: "shell"})
	if a := h.m.newAsks[0]; a.from != "b1" {
		t.Fatalf("it goes back to %q", a.from)
	}
}

// Asked for by name, in the palette or among what's waiting, the agent lists
// its home, even when it's open already with Beta listed.
func TestAskingForTheRepoAgentByName(t *testing.T) {
	accept := func(h *harness, it palItem) {
		h.m.openPalette(false)
		h.m.palette.sel = 0
		h.m.paletteAccept([]palItem{it})
	}
	for name, ask := range map[string]func(h *harness){
		"palette":        func(h *harness) { accept(h, palItem{kind: palHarness, project: "in"}) },
		"palette recent": func(h *harness) { accept(h, palItem{kind: palSession, project: "in", tabID: "inm"}) },
		"waiting":        func(h *harness) { h.m.goToWaiting("inm") },
	} {
		h := viewingBeta(t)
		ask(h)
		h.update(nil)
		h.repoFollow()
		if h.m.viewed() != "in" || h.m.focused != "inm" {
			t.Errorf("%s: it lists %q on %q", name, h.m.viewed(), h.m.focused)
		}
	}
}

// The project picker used in search keeps Beta for esc to go back to.
func TestSearchBackAfterThePicker(t *testing.T) {
	h := viewingBeta(t)
	h.m.openSearch()
	b := h.m.searching()
	h.m.searchBackTo("pb", "inm")
	h.m.SelectTab("s1")
	h.repoFollow()
	b.restore(h.m)
	h.repoFollow()
	onRepoAgent(t, h, "esc")
}

// A project with nothing open, picked from the agent, isn't what going back
// to the agent goes by.
func TestBackPastAnEmptyProject(t *testing.T) {
	h := viewingBeta(t)
	projects := append(slices.Clone(repoProjects), protocol.ProjectInfo{ID: "pe", Name: "Empty"})
	serve := func(project string) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: projects, Project: project})
	}
	serve("in")
	h.m.SelectProject("pe")
	serve("pe")
	h.m.SelectTab("s1")
	serve("ps")
	h.m.recent = []string{"inm"}
	h.m.previousSession()
	serve("in")
	onRepoAgent(t, h, "the previous session")
}

// The server is told which project is viewed from the repo's main agent, so
// that doesn't archive itself, and told again when it no longer is.
func TestServerIsToldWhatIsViewed(t *testing.T) {
	h := viewingBeta(t)
	if h.m.sentViewing != "pb" {
		t.Fatalf("on the agent from Beta the server was told %q", h.m.sentViewing)
	}
	h.srv.take()
	h.m.SelectEverything()
	h.update(nil)
	sent := h.srv.take()
	i := slices.IndexFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeShow })
	if i < 0 || sent[i].Viewing != "" {
		t.Fatalf("with Everything picked it was sent %+v", sent)
	}
	h.m.SelectTab("b1")
	h.repoFollow()
	if h.m.sentViewing != "" {
		t.Errorf("on Beta's own tab it was told %q", h.m.sentViewing)
	}
}

// Enter on the row of one that isn't running goes to it once it's there, with
// column 2 still on the project A was viewing. Gone elsewhere meanwhile, A
// stays there.
func TestStartingTheRepoAgentGoesToIt(t *testing.T) {
	stopped := slices.DeleteFunc(slices.Clone(repoTabs), func(t protocol.TabInfo) bool { return t.ID == "inm" })
	for _, left := range []bool{false, true} {
		h := repoWindow(t, "b1", 200, 60)
		h.server(protocol.Message{Type: protocol.TypeTabs, Project: "pb", Projects: repoProjects, Tabs: stopped})
		h.m.Focus(BlockList)
		rows := h.m.shell.list.rows(h.m)
		h.m.shell.list.put(rows, slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == lrRepoAgent }))
		h.srv.take()
		h.press("enter")
		ask := h.srv.last(t, protocol.TypeHarness)
		if left {
			h.m.SelectTab("b1")
		}
		h.repoServer("pb")
		h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "inm"})
		if left {
			if h.m.focused != "b1" || h.m.viewed() != "pb" {
				t.Errorf("gone back to b1, it's on %q viewing %q", h.m.focused, h.m.viewed())
			}
			continue
		}
		h.repoServer("in")
		if h.m.focused != "inm" || h.m.viewed() != "pb" || h.m.shell.focus != BlockTerminal {
			t.Errorf("it's on %q viewing %q with the keys in %v", h.m.focused, h.m.viewed(), h.m.shell.focus)
		}
	}
}
