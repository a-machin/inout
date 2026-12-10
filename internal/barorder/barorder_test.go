package barorder

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// shape parses "id:depth" words into tabs; forum and main are the project's
// forum and main agent.
func shape(s string) []protocol.TabInfo {
	var tabs []protocol.TabInfo
	for _, w := range strings.Fields(s) {
		id, d, _ := strings.Cut(w, ":")
		var depth int
		fmt.Sscan(d, &depth)
		t := protocol.TabInfo{ID: id, Depth: depth}
		switch id {
		case "forum":
			t.Kind = "forum"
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

func TestRowsTopLevel(t *testing.T) {
	all, projects := worked()
	if got := rowsOf(Rows(all, projects, "")); got != "h p:in p:sd scratch notes" {
		t.Errorf("rows %q", got)
	}
	if n := Number(all, projects, "scratch"); n != 4 {
		t.Errorf("scratch is %d, want 4", n)
	}
	if n := Number(all, projects, "h"); n != 1 {
		t.Errorf("harness is %d, want 1", n)
	}
}

func TestRowsInProject(t *testing.T) {
	all, projects := worked()
	if got := rowsOf(Rows(all, projects, "in")); got != "inf inm 1a1" {
		t.Errorf("rows %q", got)
	}
	if n := Number(all, projects, "1a1"); n != 3 {
		t.Errorf("1a1 is %d, want 3", n)
	}
	if n := Number(all, projects, "nope"); n != 0 {
		t.Errorf("unknown tab is %d, want 0", n)
	}
}

func TestRowsSkipArchived(t *testing.T) {
	all, projects := worked()
	projects[1].Archived = true
	if got := rowsOf(Rows(all, projects, "")); got != "h p:in scratch notes" {
		t.Errorf("rows %q", got)
	}
}

func TestRowsHarnessChildrenBeforeProjects(t *testing.T) {
	all, projects := worked()
	all = slices.Insert(all, 1, protocol.TabInfo{ID: "hc", Parent: "h", Depth: 1})
	if got := rowsOf(Rows(all, projects, "")); got != "h hc p:in p:sd scratch notes" {
		t.Errorf("rows %q", got)
	}
}

func TestRowsProjectsLastWithNoLooseTabs(t *testing.T) {
	all, projects := worked()
	all = slices.DeleteFunc(all, func(t protocol.TabInfo) bool { return t.ID == "scratch" || t.ID == "notes" })
	if got := rowsOf(Rows(all, projects, "")); got != "h p:in p:sd" {
		t.Errorf("rows %q", got)
	}
}

func TestRowsNoProjects(t *testing.T) {
	all := shape("a:0 b:1 c:0")
	if got := rowsOf(Rows(all, nil, "")); got != "a b c" {
		t.Errorf("rows %q", got)
	}
}

func stopsOf(stops []Stop) string {
	var w []string
	for _, s := range stops {
		switch {
		case s.Back:
			w = append(w, "back:"+s.Project)
		case s.Project != "":
			w = append(w, "p:"+s.Project+"="+s.Tab)
		default:
			w = append(w, s.Tab)
		}
	}
	return strings.Join(w, " ")
}

func TestWalkWorkedExample(t *testing.T) {
	all, projects := worked()
	want := "h p:in=inf inm 1a1 back:in p:sd=sdf sdm back:sd scratch notes"
	if got := stopsOf(Walk(all, projects)); got != want {
		t.Errorf("walk\n got %q\nwant %q", got, want)
	}
}

func TestWalkEmptyProject(t *testing.T) {
	all, projects := worked()
	projects = append(projects, protocol.ProjectInfo{ID: "e", Name: "Empty"})
	want := "h p:in=inf inm 1a1 back:in p:sd=sdf sdm back:sd p:e= back:e scratch notes"
	if got := stopsOf(Walk(all, projects)); got != want {
		t.Errorf("walk\n got %q\nwant %q", got, want)
	}
}

func TestWalkSkipsArchived(t *testing.T) {
	all, projects := worked()
	projects[0].Archived = true
	want := "h p:sd=sdf sdm back:sd scratch notes"
	if got := stopsOf(Walk(all, projects)); got != want {
		t.Errorf("walk\n got %q\nwant %q", got, want)
	}
}
