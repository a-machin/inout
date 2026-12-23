package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// aboutSays has the server say what project id is about.
func aboutSays(h *harness, id, about string) {
	h.server(protocol.Message{Type: protocol.TypeProjectSettings, ProjectSettings: []protocol.ProjectSettings{
		{ID: "other", Settings: []settings.Value{{Name: "about", Project: "Something else."}}},
		{ID: id, Settings: []settings.Value{{Name: "colour"}, {Name: "about", Value: about, Project: about}}},
	}})
}

const panesAbout = "See two or more sessions side by side\nin one window."

func leftsOf(rows []listRow) string { return strings.Join(colLefts(rows), "\n") }

// A project's block says what it's about, then, quieter, what its main agent
// is doing now, and never passes that off as what it's about.
func TestProjectSaysWhatItsAbout(t *testing.T) {
	tabs, projects := planned()
	tabs[1].Record = &protocol.SessionRecord{Summary: "Everything is in local main.", Now: "prefix s being fixed after review"}
	h := colWindow(t, tabs, projects, "p")
	rows := colRows(h)
	if got := leftsOf(rows[1:2]); got != "No description yet. ^b . adds one" || !rows[1].Dim {
		t.Errorf("with none: %q", got)
	}
	if got := leftsOf(rows); strings.Contains(got, "local main") || strings.Contains(got, "Harness:") {
		t.Errorf("a status stands in for it:\n%s", got)
	}
	aboutSays(h, "p", panesAbout)
	rows = colRows(h)
	want := "See two or more sessions side by\nside in one window.\nNow: prefix s being fixed after\nreview"
	if got := leftsOf(rows[1:5]); got != want {
		t.Fatalf("%q, want %q", got, want)
	}
	if rows[1].Dim || rows[2].Dim || !rows[3].Dim || !rows[4].Dim {
		t.Error("what it's about should be plain and what's going on dim")
	}
}

// Without a main agent there's still the settings page.
func TestNoAboutAndNoMainAgent(t *testing.T) {
	h := colWindow(t, nil, []protocol.ProjectInfo{{ID: "p", Name: "New"}}, "p")
	if got := leftsOf(colRows(h)[1:3]); got != "No description yet. ^b . adds one\nNo main agent running." {
		t.Errorf("%q", got)
	}
}

// One set to nothing is meant to be empty: nothing offers to add one.
func TestAnAboutSetToNothing(t *testing.T) {
	tabs, projects := planned()
	h := colWindow(t, tabs, projects, "p")
	aboutSays(h, "p", "")
	if got := leftsOf(colRows(h)); strings.Contains(got, noAbout) {
		t.Errorf("it asks for one:\n%s", got)
	}
}

// A new project's main agent with only InOut's own summary has a now line.
func TestAnAutomaticNowLineShows(t *testing.T) {
	tabs := []protocol.TabInfo{{ID: "m", Key: "main", ProjectID: "p", State: "done", Auto: &protocol.SessionRecord{Now: "reading the brief"}}}
	h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "New", Main: "m"}}, "p")
	if got := leftsOf(colRows(h)); !strings.Contains(got, "Now: reading the brief") || strings.Contains(got, "No plan yet") {
		t.Errorf("%s", got)
	}
}

// The palette, the project picker and a main agent's card say it too.
func TestAboutElsewhere(t *testing.T) {
	h := countWindow(t)
	h.m.openPalette(false)
	h.typed("Plugins")
	none := h.m.paletteResults()
	for i, it := range none {
		if it.kind == palProject && it.project == "p" {
			h.m.palette.sel = i
			if got := h.m.palettePreview(none).text(); !strings.HasPrefix(got, "No description yet · ◌ working") {
				t.Errorf("the palette's line with none: %q", got)
			}
		}
	}
	h.press("esc", "esc")
	aboutSays(h, "p", panesAbout)
	const said = "See two or more sessions side by side in one window."
	if got, _ := h.m.projectAbout("p"); got != said {
		t.Fatalf("%q", got)
	}
	h.press("ctrl+b", "o")
	if out := h.plain(); !strings.Contains(out, "See two or more") || strings.Contains(out, "Something else") {
		t.Errorf("the picker:\n%s", out)
	}
	h.press("esc")
	h.press("ctrl+b", "w")
	if out := h.plain(); strings.Count(out, "See two or more") != 1 {
		t.Errorf("the overview should say it once, on the main agent's card:\n%s", out)
	}
	h.press("ctrl+b", "w")
	h.m.openPalette(false)
	h.typed("Plugins")
	res := h.m.paletteResults()
	for i, it := range res {
		if it.kind == palProject && it.project == "p" {
			h.m.palette.sel = i
			if got := h.m.palettePreview(res).text(); got != said {
				t.Errorf("the palette's line: %q", got)
			}
			return
		}
	}
	t.Fatalf("no row for the project: %+v", res)
}

// A repo's own project goes by its folder, with what it's about under that, and
// its main agent at work is in the counts like any other.
func TestARepoHomesAbout(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	tabs := slices.Clone(repoTabs)
	home := h.m.projectInfo("in")
	for i := range tabs {
		tabs[i].State = "done"
		if tabs[i].ID == home.Main {
			tabs[i].State = "working"
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: repoProjects, Project: "in"})
	aboutSays(h, "in", panesAbout)
	h.m.SelectProject("in")
	got := leftsOf(colRows(h))
	name, about := strings.Index(got, "inout"), strings.Index(got, panesAbout[:20])
	if name < 0 || about < name {
		t.Errorf("column 2 says\n%s", got)
	}
	if n := h.m.sessionsWorking(); n != 1 || h.m.overviewCounts()[overviewWorking] != 1 {
		t.Errorf("%d working, the overview %v", n, h.m.overviewCounts())
	}
}
