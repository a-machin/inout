package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// headingRow is repo's heading among the rows column 1 shows, and its place.
func headingRow(t *testing.T, h *harness, repo string) (col1Row, int) {
	t.Helper()
	rows := h.m.col1Shown()
	i := slices.IndexFunc(rows, func(r col1Row) bool { return r.Kind == col1Repo && r.Repo == repo })
	if i < 0 {
		t.Fatalf("no heading for %s in %s", repo, col1Labels(rows))
	}
	return rows[i], i
}

// pressRow is a click on cell x of the Projects row at place i.
func pressRow(h *harness, x, i int) {
	r, _ := h.m.blockRect(BlockProjects)
	h.clicked(r.X+1+x, r.Y+1+i-h.m.shell.projects.list.top)
}

// A repo's own project is its heading: it isn't listed under it, and the
// heading has its number, before the others whatever order they were made in.
func TestRepoHeadingIsItsProject(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	projects := slices.Clone(repoProjects)
	projects[0], projects[1] = projects[1], projects[0]
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: projects, Project: "pb"})
	var got []string
	for _, r := range h.m.col1Rows() {
		if r.Repo == "/src/inout" {
			got = append(got, r.Label+" "+string(rune('0'+r.Num)))
		}
	}
	if want := []string{"inout 2", "Beta 3"}; !slices.Equal(got, want) {
		t.Fatalf("inout's rows are %q, want %q", got, want)
	}
	if r, _ := headingRow(t, h, "/src/inout"); r.Project != "in" {
		t.Errorf("the heading is of %q", r.Project)
	}
	if r, _ := headingRow(t, h, "/src/kept"); r.Project != "" {
		t.Errorf("an archived project is still its repo's heading: %q", r.Project)
	}
}

// Moving onto the heading, its number, enter and a click all go to the repo's
// project, and none of them folds it.
func TestRepoHeadingOpens(t *testing.T) {
	for name, do := range map[string]func(h *harness){
		"k": func(h *harness) { h.press("k") },
		"2": func(h *harness) { h.press("2") },
		"a click": func(h *harness) {
			_, i := headingRow(t, h, "/src/inout")
			pressRow(h, 6, i)
		},
		"next": func(h *harness) { h.m.walkPlaces(-1) },
	} {
		h := repoWindow(t, "b1", 200, 60)
		h.m.Focus(BlockProjects)
		h.plain()
		do(h)
		h.repoFollow()
		if h.m.viewed() != "in" || h.m.col1Folded["repo:/src/inout"] {
			t.Errorf("%s: on %q, folded %v", name, h.m.viewed(), h.m.col1Folded)
		}
		if r, _ := headingRow(t, h, "/src/inout"); !r.Open {
			t.Errorf("%s: the heading isn't marked open", name)
		}
	}
	h := repoWindow(t, "in1", 200, 60)
	h.m.Focus(BlockProjects)
	if got := cursorLabel(h); got != "inout" {
		t.Fatalf("the cursor starts on %q", got)
	}
	h.press("enter")
	if h.m.FocusedBlock() != BlockList || h.m.col1Folded["repo:/src/inout"] {
		t.Errorf("enter: focus %v, folded %v", h.m.FocusedBlock(), h.m.col1Folded)
	}
}

// Only the arrow's cells and space fold it, and folding goes nowhere.
func TestRepoHeadingFolds(t *testing.T) {
	h := repoWindow(t, "s1", 200, 60)
	h.m.Focus(BlockProjects)
	h.plain()
	folded := func() bool { return h.m.col1Folded["repo:/src/inout"] }
	_, i := headingRow(t, h, "/src/inout")
	for x := range foldCells {
		was := folded()
		pressRow(h, x, i)
		h.repoFollow()
		if folded() == was || h.m.viewed() != "ps" {
			t.Fatalf("a click on cell %d: folded %v, on %q", x, folded(), h.m.viewed())
		}
	}
	h.plain()
	b := h.m.shell.projects
	y := i - b.list.top
	if s := b.HoverAt(h.m, 1, y); s.X != 0 || s.W != foldCells {
		t.Errorf("over the arrow %+v lights", s)
	}
	if s := b.HoverAt(h.m, 8, y); s.X != foldCells {
		t.Errorf("over the name %+v lights", s)
	}
	h.press("2")
	h.repoFollow()
	was := folded()
	h.press("space")
	if folded() == was {
		t.Error("space didn't fold it")
	}
}

// Unfolded, the heading counts its own project's sessions. Folded, it counts
// everything inside, in the strip too only its own, as that folds nothing.
func TestRepoHeadingCounts(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	projects := slices.Clone(repoProjects)
	projects[0].Working, projects[1].Working, projects[1].Flagged, projects[2].NeedsYou = 1, 2, 1, 1
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: projects, Project: "pb"})
	counts := func(repo string) col1Counts { r, _ := headingRow(t, h, repo); return r.Counts }
	if c := counts("/src/inout"); c != (col1Counts{Working: 1}) {
		t.Errorf("unfolded %+v", c)
	}
	if c := counts("/src/solo"); c != (col1Counts{}) {
		t.Errorf("unfolded with no project of its own %+v", c)
	}
	h.m.col1Fold("repo:/src/inout")
	h.m.col1Fold("repo:/src/solo")
	if c := counts("/src/inout"); c != (col1Counts{Working: 3, Flagged: 1}) {
		t.Errorf("folded %+v", c)
	}
	if c := counts("/src/solo"); c != (col1Counts{NeedsYou: 1}) {
		t.Errorf("folded with no project of its own %+v", c)
	}
	h.update(tea.WindowSizeMsg{Width: 130, Height: 40})
	if !h.m.col1Strip() {
		t.Fatal("130 wide isn't the strip")
	}
	if c := counts("/src/inout"); c != (col1Counts{Working: 1}) {
		t.Errorf("in the strip %+v", c)
	}
}

// Next and previous stop on the heading, and back from a project folded away
// goes to the heading over it.
func TestWalkStopsOnTheRepoHeading(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.m.col1Fold("repo:/src/inout")
	h.m.walkPlaces(-1)
	h.repoFollow()
	if h.m.viewed() != "in" {
		t.Fatalf("back from Beta folded away is %q", h.m.viewed())
	}
	h.m.walkPlaces(1)
	h.repoFollow()
	if h.m.viewed() != "ps" {
		t.Errorf("on from the folded heading is %q", h.m.viewed())
	}
}

// A repo with no project of its own: going on to its heading opens nothing,
// enter or a click offers a main agent, and y asks for one, once.
func TestRepoHeadingWithNoProject(t *testing.T) {
	h := repoWindow(t, "s1", 200, 60)
	h.m.Focus(BlockProjects)
	h.press("k")
	if got := cursorLabel(h); got != "solo" || h.m.viewed() != "ps" {
		t.Fatalf("k: on %q viewing %q", got, h.m.viewed())
	}
	h.srv.take()
	h.press("enter")
	if !strings.Contains(h.plain(), "Main agent for solo? y / n") {
		t.Fatal("enter doesn't ask")
	}
	h.press("n")
	h.srv.none(t, protocol.TypeRepoHome)
	_, i := headingRow(t, h, "/src/solo")
	pressRow(h, 6, i)
	h.press("y")
	if m := h.srv.last(t, protocol.TypeRepoHome); m.Project != "ps" {
		t.Fatalf("asked for %+v", m)
	}
	h.srv.take()
	h.press("enter")
	if h.m.shell.projects.edit != nil {
		t.Error("it asks again while one is on its way")
	}
	// Its main agent comes: the cursor is still on the heading.
	projects := append(slices.Clone(repoProjects), protocol.ProjectInfo{ID: "ns", Name: "solo", Main: "nsm", Repo: "/src/solo", Home: "/src/solo"})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: projects, Project: "ps"})
	h.plain()
	if h.m.shell.projects.list.key != "repo:/src/solo" {
		t.Errorf("the cursor went to %q", h.m.shell.projects.list.key)
	}
	// One whose project is archived says so, and offers nothing.
	_, i = headingRow(t, h, "/src/kept")
	pressRow(h, 6, i)
	if h.m.shell.projects.edit != nil || !strings.Contains(h.m.notice, "Old") {
		t.Errorf("archived: %q", h.m.notice)
	}
	if hs := h.m.shell.projects.Hints(h.m); hs[0].Label != "fold" {
		t.Errorf("archived, the bar starts with %+v", hs[0])
	}
}

// A repo with only its own project has nothing to fold.
func TestRepoHeadingAlone(t *testing.T) {
	h := repoWindow(t, "in1", 200, 60)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: slices.Delete(slices.Clone(repoProjects), 1, 2), Project: "in"})
	h.m.Focus(BlockProjects)
	h.press("space")
	r, i := headingRow(t, h, "/src/inout")
	if r.Folded || len(h.m.col1Folded) > 0 {
		t.Errorf("it folded: %+v", r)
	}
	if got := ansi.Strip(h.m.shell.projects.draw(h.m, r, 30, false)); strings.ContainsAny(got, "▾▸") {
		t.Errorf("it has an arrow: %q", got)
	}
	pressRow(h, 1, i)
	if h.m.viewed() != "in" || h.m.FocusedBlock() != BlockTerminal {
		t.Error("a click where the arrow would be doesn't open it")
	}
}

// Two repos in folders of one name are told apart, and what a repo's project
// is called is the same everywhere.
func TestRepoNames(t *testing.T) {
	projects := []protocol.ProjectInfo{
		{ID: "a", Name: "Work app", Repo: "/src/work/app", Home: "/src/work/app"},
		{ID: "b", Name: "Side", Repo: "/src/play/app"},
		{ID: "c", Name: "InOut", Repo: "/src/inout", Home: "/src/inout"},
		{ID: "d", Name: "Old", Repo: "/src/old/inout", Home: "/src/old/inout", Archived: true},
	}
	h := repoWindow(t, "b1", 200, 60)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: projects})
	for repo, want := range map[string]string{"/src/work/app": "work/app", "/src/play/app": "play/app", "/src/inout": "inout"} {
		if r, _ := headingRow(t, h, repo); r.Label != want {
			t.Errorf("%s is headed %q, want %q", repo, r.Label, want)
		}
	}
	for id, want := range map[string]string{"a": "work/app", "b": "Side", "c": "inout", "d": "Old"} {
		if got := h.m.projectName(id); got != want {
			t.Errorf("%s is called %q, want %q", id, got, want)
		}
	}
	var labels []string
	for _, it := range h.m.paletteProjects("work") {
		labels = append(labels, it.label)
	}
	if !slices.Contains(labels, "work/app") {
		t.Errorf("the palette finds %q", labels)
	}
	var picks []string
	for _, r := range h.m.pickerRows() {
		picks = append(picks, r.name)
	}
	if want := []string{"Top level", "work/app", "Side", "inout"}; !slices.Equal(picks, want) {
		t.Errorf("the project picker has %q, want %q", picks, want)
	}
}

// Renaming the repo's project is refused, as it's named after the repo.
// Archiving it leaves the repo's other projects under a plain heading.
func TestRepoHeadingRenameAndArchive(t *testing.T) {
	h := repoWindow(t, "in1", 200, 60)
	h.m.Focus(BlockProjects)
	h.press("r")
	if h.m.shell.projects.edit != nil || !strings.Contains(h.m.notice, "named after") {
		t.Errorf("r: %q", h.m.notice)
	}
	h.press("a")
	if !strings.Contains(h.plain(), "Archive inout? y / n") || !strings.Contains(h.m.notice, "projects under it stay") {
		t.Fatalf("a: %q", h.m.notice)
	}
	h.press("y")
	if m := h.srv.last(t, protocol.TypeArchiveProject); m.Project != "in" {
		t.Fatalf("archived %q", m.Project)
	}
}

// A session can be dragged onto the heading, which is its project's row.
func TestDropOnTheRepoHeading(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.plain()
	_, i := headingRow(t, h, "/src/inout")
	h.m.shell.projects.Drop(h.m, Drag{Tab: "b1"}, 6, i-h.m.shell.projects.list.top)
	if m := h.srv.last(t, protocol.TypeMoveTab); m.Project != "in" || m.Tab != "b1" {
		t.Errorf("sent %+v", m)
	}
}

// In the move picker the heading is the project too.
func TestMovePickerRepoHeading(t *testing.T) {
	h := repoWindow(t, "s1", 200, 60)
	h.m.OpenMovePicker("s1", 5)
	p := h.m.shell.float.(*movePicker)
	var got []string
	for _, r := range p.rows(h.m) {
		mark := ""
		if r.picks() {
			mark = "*"
		}
		got = append(got, mark+r.text)
	}
	want := []string{"*⌂ Top level", "*inout", "*Beta", "kept", "*Kept", "No repo", "*Loose", "*+ New project…"}
	if !slices.Equal(got, want) {
		t.Errorf("rows %q\nwant %q", got, want)
	}
}

// The narrow strip and the rail have the repo's project once, first in its
// repo.
func TestRepoHeadingNarrow(t *testing.T) {
	h := repoWindow(t, "in1", 200, 40)
	h.resize(130, 40)
	rows := h.m.col1Shown()
	i := slices.IndexFunc(rows, func(r col1Row) bool { return r.Project == "in" })
	if i < 1 || rows[i-1].Kind != col1Empty || rows[i+1].Label != "Beta" || !rows[i].Open || stripName(rows[i]) != "inou" {
		t.Fatalf("the strip has %+v", rows)
	}
	h = repoWindow(t, "b1", 200, 40)
	h.resize(100, 40)
	rail := h.m.railRows()
	at := slices.IndexFunc(rail, func(r col1Row) bool { return r.Project == "in" })
	if cell, _ := h.m.railCell(rail[at]); cell != "━" {
		t.Errorf("the rail has %q", cell)
	}
	sh := h.m.shellLayout()
	h.clicked(sh.Rail.X+1, sh.Rail.Y+1+at)
	h.repoFollow()
	if h.m.viewed() != "in" {
		t.Errorf("a click on the rail's bar goes to %q", h.m.viewed())
	}
}

// The strip has no arrow, so a click anywhere on the repo's name opens it and
// space folds nothing.
func TestRepoHeadingInTheStripNeverFolds(t *testing.T) {
	for x := range 6 {
		h := repoWindow(t, "b1", 200, 40)
		h.resize(130, 40)
		h.plain()
		i := slices.IndexFunc(h.m.col1Shown(), func(r col1Row) bool { return r.Project == "in" })
		pressRow(h, x, i)
		h.repoFollow()
		if h.m.viewed() != "in" || len(h.m.col1Folded) > 0 {
			t.Fatalf("cell %d: on %q, folded %v", x, h.m.viewed(), h.m.col1Folded)
		}
		h.m.Focus(BlockProjects)
		h.press("space")
		if len(h.m.col1Folded) > 0 {
			t.Fatal("space folded it")
		}
	}
}

// Folding by mouse and back leaves the cursor on the project it was on.
func TestRepoHeadingFoldAndBack(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.m.Focus(BlockProjects)
	h.plain()
	_, i := headingRow(t, h, "/src/inout")
	for range 2 {
		pressRow(h, 1, i)
		h.plain()
	}
	if got := cursorLabel(h); got != "Beta" {
		t.Errorf("the cursor is on %q", got)
	}
}

// The question about a main agent goes once the repo has one.
func TestAddAgentQuestionGoes(t *testing.T) {
	h := repoWindow(t, "s1", 200, 60)
	h.m.Focus(BlockProjects)
	h.press("k", "enter")
	projects := append(slices.Clone(repoProjects), protocol.ProjectInfo{ID: "ns", Name: "solo", Repo: "/src/solo", Home: "/src/solo"})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: projects, Project: "ps"})
	h.plain()
	if h.m.shell.projects.edit != nil {
		t.Error("it's still asking")
	}
}

// The move picker finds a repo's project by its stored name too.
func TestMovePickerFindsTheStoredName(t *testing.T) {
	h := repoWindow(t, "s1", 200, 60)
	projects := slices.Clone(repoProjects)
	projects[0].Name = "Platform"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: projects, Project: "ps"})
	h.m.OpenMovePicker("s1", 5)
	p := h.m.shell.float.(*movePicker)
	p.Paste(h.m, "platf")
	if rows := p.rows(h.m); rows[0].text != "inout" {
		t.Errorf("rows %+v", rows)
	}
}

// Archiving asked from the sessions list, then a shell that can't be opened: the
// keys go back to the sessions list, not to where the question was.
func TestAShellThatFailsGoesBackToWhereTheQuestionWasAsked(t *testing.T) {
	h := repoWindow(t, "s1", 200, 60)
	h.m.Focus(BlockProjects)
	h.press("a")
	h.m.shell.projects.edit.back = BlockList // as asked from there
	h.srv.take()
	h.press("ctrl+t")
	refuse(h, "no room")
	if got := h.m.FocusedBlock(); got != BlockList {
		t.Errorf("the keys went to %v", got)
	}
}

// Opening a shell leaves a question in column 1 unanswered: what's typed next
// is the shell's, so the y of "yarn" can't start a main agent.
func TestANewTabLeavesARowsQuestion(t *testing.T) {
	for name, asks := range map[string]func(h *harness){
		"main agent": func(h *harness) { h.press("k", "enter") },
		"archive":    func(h *harness) { h.press("a") },
	} {
		t.Run(name, func(t *testing.T) {
			h := repoWindow(t, "s1", 200, 60)
			h.m.Focus(BlockProjects)
			asks(h)
			if h.m.shell.projects.edit == nil {
				t.Fatal("it doesn't ask")
			}
			h.srv.take()
			h.press("ctrl+t")
			h.srv.last(t, protocol.TypeNew)
			h.srv.take()
			h.press("y")
			if h.m.shell.projects.edit != nil || h.m.FocusedBlock() != BlockTerminal {
				t.Errorf("the keys are on %v, the question %+v", h.m.FocusedBlock(), h.m.shell.projects.edit)
			}
			h.srv.none(t, protocol.TypeRepoHome)
			h.srv.none(t, protocol.TypeArchiveProject)
		})
	}
}
