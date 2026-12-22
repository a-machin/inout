package barorder

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// shape parses "id:depth" words into tabs; forum, board and main are the
// project's forum, board and main agent.
func shape(s string) []protocol.TabInfo {
	var tabs []protocol.TabInfo
	for _, w := range strings.Fields(s) {
		id, d, _ := strings.Cut(w, ":")
		var depth int
		fmt.Sscan(d, &depth)
		t := protocol.TabInfo{ID: id, Depth: depth}
		switch id {
		case "forum", "board":
			t.Kind = id
		case "main":
			t.Key = "main"
		}
		tabs = append(tabs, t)
	}
	return tabs
}

func shapeOf(tabs []protocol.TabInfo) string {
	var w []string
	for _, t := range tabs {
		w = append(w, fmt.Sprintf("%s:%d", t.ID, t.Depth))
	}
	return strings.Join(w, " ")
}

func TestSection(t *testing.T) {
	cases := []struct {
		name, in, out string
		own           int
	}{
		{"planned project", "forum:0 ask:0 main:0 1B1:1 1B1x:2 2A1:1 zsh:0", "forum:0 main:0 1B1:0 1B1x:1 2A1:0 ask:0 zsh:0", 2},
		{"no forum", "main:0 a:1 zsh:0", "main:0 a:0 zsh:0", 1},
		{"no main", "forum:0 zsh:0", "forum:0 zsh:0", 1},
		{"only main and forum", "forum:0 main:0", "forum:0 main:0", 0},
		{"neither", "zsh:0 c:1", "zsh:0 c:1", 0},
		{"only main", "main:0", "main:0", 0},
		{"forum and board", "board:0 forum:0 ask:0 main:0 a:1 zsh:0", "forum:0 board:0 main:0 a:0 ask:0 zsh:0", 3},
		{"board, no forum", "main:0 a:1 board:0 zsh:0", "board:0 main:0 a:0 zsh:0", 2},
		{"board alone", "board:0 zsh:0", "board:0 zsh:0", 1},
		{"board under main", "main:0 board:1 a:1", "board:0 main:0 a:0", 2},
		{"only forum, board and main", "forum:0 board:0 main:0", "forum:0 board:0 main:0", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := shape(c.in)
			before := slices.Clone(in)
			out, own := Section(in)
			if got := shapeOf(out); got != c.out || own != c.own {
				t.Errorf("Section(%q) = %q, %d; want %q, %d", c.in, got, own, c.out, c.own)
			}
			if shapeOf(in) != shapeOf(before) {
				t.Errorf("input changed: %q", shapeOf(in))
			}
		})
	}
}

// worked is the spec's worked example, in the server's tree order:
// the harness, InOut (forum, main, 1A1 under main), SD-616 (forum, main),
// then two loose tabs.
func worked() ([]protocol.TabInfo, []protocol.ProjectInfo) {
	tabs := []protocol.TabInfo{
		{ID: "h", Role: "harness"},
		{ID: "scratch"},
		{ID: "notes"},
		{ID: "inf", Kind: "forum", ProjectID: "in"},
		{ID: "inm", Key: "main", ProjectID: "in"},
		{ID: "1a1", ProjectID: "in", Parent: "inm", Depth: 1},
		{ID: "sdf", Kind: "forum", ProjectID: "sd"},
		{ID: "sdm", Key: "main", ProjectID: "sd"},
	}
	return tabs, []protocol.ProjectInfo{{ID: "in", Name: "InOut"}, {ID: "sd", Name: "SD-616"}}
}

func rowsOf(rows []Row) string {
	var w []string
	for _, r := range rows {
		if r.Project != "" {
			w = append(w, "p:"+r.Project)
		} else {
			w = append(w, r.Tab)
		}
	}
	return strings.Join(w, " ")
}

func TestRowsTopLevelLooseOnly(t *testing.T) {
	all, projects := worked()
	if got := rowsOf(Rows(all, projects, "")); got != "scratch notes" {
		t.Errorf("rows %q", got)
	}
	if n := Number(all, projects, "notes"); n != 2 {
		t.Errorf("notes is %d, want 2", n)
	}
	if n := Number(all, projects, "h"); n != 0 {
		t.Errorf("harness is %d, want 0 (column 1 numbers it)", n)
	}
}

func TestRowsSkipForumAndMain(t *testing.T) {
	all, projects := worked()
	if got := rowsOf(Rows(all, projects, "in")); got != "1a1" {
		t.Errorf("rows %q", got)
	}
	if got := rowsOf(Rows(all, projects, "sd")); got != "" {
		t.Errorf("rows %q, want none", got)
	}
	if n := Number(all, projects, "1a1"); n != 1 {
		t.Errorf("1a1 is %d, want 1", n)
	}
	if n := Number(all, projects, "inm"); n != 0 {
		t.Errorf("main agent is %d, want 0", n)
	}
	if n := Number(all, projects, "nope"); n != 0 {
		t.Errorf("unknown tab is %d, want 0", n)
	}
}

// The board is left out of column 2's sessions and has no number, as the
// forum is, whatever its state.
func TestRowsSkipBoard(t *testing.T) {
	all, projects := worked()
	all = slices.Insert(all, 4, protocol.TabInfo{ID: "inb", Kind: "board", ProjectID: "in", State: "working"})
	if got := rowsOf(Rows(all, projects, "in")); got != "1a1" {
		t.Errorf("rows %q", got)
	}
	if n := Number(all, projects, "inb"); n != 0 {
		t.Errorf("board is %d, want 0", n)
	}
	if n := Number(all, projects, "1a1"); n != 1 {
		t.Errorf("1a1 is %d, want 1", n)
	}
}

func TestRowsWaitingAndWorkingFirst(t *testing.T) {
	all := []protocol.TabInfo{
		{ID: "done", ProjectID: "p", State: "done"},
		{ID: "work1", ProjectID: "p", State: "working"},
		{ID: "idle", ProjectID: "p"},
		{ID: "need1", ProjectID: "p", State: "needs_you"},
		{ID: "ask", ProjectID: "p", NeedsYou: "which one?"},
		{ID: "work2", ProjectID: "p", State: "working", Depth: 1},
	}
	projects := []protocol.ProjectInfo{{ID: "p"}}
	if got := rowsOf(Rows(all, projects, "p")); got != "work1 need1 ask work2 done idle" {
		t.Errorf("rows %q", got)
	}
}

func TestNumberMatchesRows(t *testing.T) {
	all, projects := worked()
	all = append(all, protocol.TabInfo{ID: "late", ProjectID: "in", State: "needs_you"})
	for _, project := range []string{"", "in", "sd"} {
		for i, r := range Rows(all, projects, project) {
			if n := Number(all, projects, r.Tab); n != i+1 {
				t.Errorf("%q: %s is %d, want %d", project, r.Tab, n, i+1)
			}
		}
	}
	if got := rowsOf(Rows(all, projects, "in")); got != "late 1a1" {
		t.Errorf("rows %q", got)
	}
}

func TestProjectRows(t *testing.T) {
	projects := []protocol.ProjectInfo{{ID: "a"}, {ID: "b", Archived: true}, {ID: "c"}}
	if got := ProjectRows(projects); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("ProjectRows = %v", got)
	}
	if got := ProjectRows(nil); len(got) != 0 {
		t.Errorf("ProjectRows(nil) = %v", got)
	}
}

// Projects are numbered as column 1 draws them: by repo, in the order each
// repo's first project came, with No repo last.
func TestProjectRowsGroupedByRepo(t *testing.T) {
	projects := []protocol.ProjectInfo{
		{ID: "a", Repo: "/inout"}, {ID: "b", Repo: "/cp"}, {ID: "f", Repo: "/old", Archived: true}, {ID: "c", Repo: "/inout"},
		{ID: "d"}, {ID: "e", Repo: "/factory"},
	}
	if got := ProjectRows(projects); !slices.Equal(got, []string{"a", "c", "b", "e", "d"}) {
		t.Errorf("ProjectRows = %v", got)
	}
}

// The notes have no number, at the top level as in a project, and lead the
// bar after the forum and the board, so next and previous stop there.
func TestNotesHaveNoNumber(t *testing.T) {
	all := []protocol.TabInfo{
		{ID: "harness", Role: "harness"},
		{ID: "top-notes", Kind: "notes"},
		{ID: "top"},
		{ID: "main", ProjectID: "p", Key: "main"},
		{ID: "1a", ProjectID: "p", Depth: 1},
		{ID: "notes", ProjectID: "p", Kind: "notes", State: "working"},
		{ID: "board", ProjectID: "p", Kind: "board"},
		{ID: "forum", ProjectID: "p", Kind: "forum"},
	}
	projects := []protocol.ProjectInfo{{ID: "p"}}
	if got := rowsOf(Rows(all, projects, "")); got != "top" {
		t.Errorf("the top level's rows %q", got)
	}
	if got := rowsOf(Rows(all, projects, "p")); got != "1a" {
		t.Errorf("the project's rows %q", got)
	}
	for _, id := range []string{"notes", "top-notes"} {
		if n := Number(all, projects, id); n != 0 {
			t.Errorf("%s is %d, want 0", id, n)
		}
	}
	ids := func(tabs []protocol.TabInfo) (out []string) {
		for _, t := range tabs {
			out = append(out, t.ID)
		}
		return out
	}
	tabs, own := Tabs(all, "p")
	if got, want := ids(tabs), []string{"forum", "board", "notes", "main", "1a"}; !slices.Equal(got, want) || own != 4 {
		t.Errorf("the bar is %v with %d leading, want %v with 4", got, own, want)
	}
	if top, _ := Tabs(all, ""); !slices.Equal(ids(top), []string{"harness", "top-notes", "top"}) {
		t.Errorf("the top level's bar is %v", ids(top))
	}
}
