package app

// This file is column 1's rows as data: what the Projects block lists, in
// order, with each row's counts, and the counts the Everything block heads
// itself with. The blocks draw from it, and so does the strip a narrow
// window has in their place.

import (
	"image/color"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// col1Kind is what a row of the Projects block is.
type col1Kind int

const (
	col1Harness         col1Kind = iota // ✳ Main harness
	col1Top                             // ⌂ Top level
	col1Repo                            // a repo's heading, which is its own project's row when it has one, or No repo's
	col1Project                         // a project that isn't archived
	col1Archived                        // the heading over the archived projects
	col1ArchivedProject                 // a project in it
	col1Edit                            // the new project being named
	col1Empty                           // a line of what shows with no projects
)

// col1Counts are the sessions a row stands for, by what they're doing. A
// flagged session counts in Flagged as well as in what it's doing, but for one
// that needs the user: what it asks is what stops it, so it's only in NeedsYou.
type col1Counts struct{ Working, NeedsYou, Flagged, Done int }

// col1Row is one row of the Projects block.
type col1Row struct {
	Kind    col1Kind
	ID      string      // project id, "repo:<path>" ("repo:" = No repo), "archived", "harness", "top"
	Project string      // project id, a repo's heading's its home; "" for Top level and headings with none
	Label   string      // project name, repo's name, "Main harness", "Top level"
	Num     int         // 1 Harness, 2-9 projects, 0 none
	Repo    string      // repo root path, "" = No repo
	Colour  color.Color // repo colour, nil when unknown
	Own     color.Color // the project's own colour, nil for none
	Indent  bool        // under a heading
	Folded  bool        // headings
	Alone   bool        // a repo's heading with no projects under it, so nothing to fold
	Unsure  bool        // trailing ?
	Counts  col1Counts  // a row's own; a folded heading's are everything's under it too
	Open    bool        // the project the window is in (Top level when ""; Harness instead while it's the open tab), and Harness when it's up
}

// Row ids of the rows that aren't projects or repos.
const (
	harnessRow  = "harness"
	topLevelRow = "top"
	archivedRow = "archived"
	newRow      = "new"
)

// repoRow is the id of the heading over repo's projects.
func repoRow(repo string) string { return "repo:" + repo }

// projectRow is the cursor key of project id's row, the top level's for "".
func projectRow(id string) string {
	if id == "" {
		return topLevelRow
	}
	return "p:" + id
}

// rowOf is the cursor key of the row project id has: its repo's heading for a
// repo's home.
func (m *Model) rowOf(id string) string {
	if p := m.projectInfo(id); isHome(p) && !p.Archived {
		return repoRow(p.Home)
	}
	return projectRow(id)
}

// onMainHarness reports whether the main area shows the main harness, with
// column 2 listing the top level.
func (m *Model) onMainHarness() bool {
	tab := m.Selection().Tab
	return m.shell.scope == ScopeProject && m.project == "" && tab != "" && tab == m.topHarnessID()
}

// key is what the cursor remembers the row by. A project's is marked as
// one, as a project can be called harness or top.
func (r col1Row) key() string {
	switch r.Kind {
	case col1Project:
		return projectRow(r.ID)
	case col1ArchivedProject:
		return "archived:" + r.ID
	}
	return r.ID
}

// heading reports whether the row folds what's under it.
func (r col1Row) heading() bool { return r.Kind == col1Repo || r.Kind == col1Archived }

// isProject reports whether the row is a project's that isn't archived: its
// own, or the heading of the repo it's the home of.
func (r col1Row) isProject() bool {
	return r.Kind == col1Project || r.Kind == col1Repo && r.Project != ""
}

// col1Rows is the Projects block's rows, the projects under a folded
// heading left out.
func (m *Model) col1Rows() []col1Row { return m.col1Build(false) }

// col1AllRows is the rows as if nothing were folded (a heading still says
// it is): what a number jumps in.
func (m *Model) col1AllRows() []col1Row { return m.col1Build(true) }

func (m *Model) col1Build(all bool) []col1Row {
	if m.answers == nil {
		return m.findCol1(all)
	}
	naming := m.shell.projects.edit != nil // drawing the block may end it
	return answered(&m.answers.col1, func(a *col1Answer) bool { return a.all == all && a.naming == naming }, func() col1Answer {
		return col1Answer{all: all, naming: naming, rows: m.findCol1(all)}
	}).rows
}

func (m *Model) findCol1(all bool) []col1Row {
	m.working(askColumn1Rows)
	onHarness := m.onMainHarness()
	here := func(id string) bool { return m.shell.scope == ScopeProject && m.viewed() == id && !onHarness }
	rows := []col1Row{
		{Kind: col1Harness, ID: harnessRow, Label: mainHarnessName, Num: 1, Counts: m.topHarnessCounts(), Open: onHarness || m.mainHarnessUp()},
		{Kind: col1Top, ID: topLevelRow, Label: "Top level", Counts: m.topLevelCounts(), Open: here("")},
	}
	byID := map[string]protocol.ProjectInfo{}
	var archived []protocol.ProjectInfo
	for _, p := range m.projects {
		byID[p.ID] = p
		if p.Archived {
			archived = append(archived, p)
		}
	}
	colours := m.repoColours()
	heading := -1 // the place of the heading being filled
	addHeading := func(repo string) {
		label := "No repo"
		if repo != "" {
			label = repoLabel(m.projects, repo)
		}
		heading = len(rows)
		rows = append(rows, col1Row{Kind: col1Repo, ID: repoRow(repo), Label: label, Repo: repo, Colour: colours[repo], Folded: m.col1Folded[repoRow(repo)], Alone: true})
	}
	for i, id := range barorder.ProjectRows(m.projects) {
		p := byID[id]
		if heading < 0 || rows[heading].Repo != repoOf(p) {
			addHeading(repoOf(p))
		}
		r := col1Row{
			Kind: col1Project, ID: id, Project: id, Label: cleanLine(p.Name), Repo: p.Repo, Colour: colours[p.Repo],
			Indent: true, Unsure: p.RepoUnsure, Open: here(id), Own: m.projectColour(id),
			Counts: col1Counts{Working: p.Working, NeedsYou: p.NeedsYou, Flagged: p.Flagged, Done: p.Done},
		}
		if i < 8 {
			r.Num = i + 2
		}
		m.countShells(&r.Counts, ProjectFloat, id)
		head := &rows[heading]
		switch {
		case isHome(p): // the heading itself, the first of its repo
			head.Project, head.Num, head.Open, head.Counts, head.Own = id, r.Num, r.Open, r.Counts, r.Own
			continue
		case head.Folded && !all:
			head.Counts = head.Counts.add(r.Counts)
		}
		head.Alone = false
		if all || !head.Folded {
			rows = append(rows, r)
		}
	}
	for i := range rows {
		rows[i].Folded = rows[i].Folded && !rows[i].Alone
	}
	// A project being named goes last under No repo, where it will land,
	// which shows for it whether or not it's there or folded.
	if e := m.shell.projects.edit; e != nil && e.kind == editNew {
		if heading < 0 || rows[heading].Repo != "" {
			addHeading("")
		}
		rows[heading].Alone = false
		rows = append(rows, col1Row{Kind: col1Edit, ID: newRow, Indent: true})
	} else if heading < 0 {
		for _, line := range emptyColumn(m.shellLayout().Col1.W-4, m.keyOr(keys.TopHarness)) {
			rows = append(rows, col1Row{Kind: col1Empty, ID: "empty", Label: line})
		}
	}
	if len(archived) > 0 {
		folded := !m.archivedOpen
		rows = append(rows, col1Row{Kind: col1Archived, ID: archivedRow, Label: "Archived (" + strconv.Itoa(len(archived)) + ")", Folded: folded})
		if all || !folded {
			for _, p := range archived {
				rows = append(rows, col1Row{Kind: col1ArchivedProject, ID: p.ID, Project: p.ID, Label: cleanLine(p.Name), Repo: p.Repo, Indent: true})
			}
		}
	}
	return m.focusRows(rows)
}

// emptyColumn is what stands where the projects would be when there are
// none, wrapped to w. main is the main harness's key.
func emptyColumn(w int, main string) []string {
	out := []string{"No projects yet.", ""}
	line := ""
	for _, word := range strings.Fields("A project keeps the sessions for one piece of work together. Say what you're working on to the main harness (" + main + ") and it makes one. Or name one yourself with n here.") {
		if line != "" && ansi.StringWidth(line+" "+word) > w {
			out = append(out, line)
			line = ""
		}
		line = strings.TrimSpace(line + " " + word)
	}
	return append(out, line)
}

// repoColours is each repo's colour, by its root, from the tabs in it.
// Repos with no tab have none.
func (m *Model) repoColours() map[string]color.Color {
	out := map[string]color.Color{}
	for _, t := range m.allTabs {
		if t.Repo != "" && t.Colour != "" && out[t.Repo] == nil {
			out[t.Repo] = m.repoColour(t)
		}
	}
	return out
}

// countTab adds tab t to c.
func (c *col1Counts) countTab(t protocol.TabInfo) {
	switch t.State {
	case "working":
		c.Working++
	case "needs_you", "error":
		c.NeedsYou++
	case "done":
		c.Done++
	}
	if flaggedOnly(t) {
		c.Flagged++
	}
}

// flaggedOnly reports whether t is flagged and doesn't need the user besides.
func flaggedOnly(t protocol.TabInfo) bool {
	return len(t.Attention) > 0 && t.State != "needs_you" && t.State != "error"
}

// topHarnessCounts is what the main harness is doing, as counts of one.
func (m *Model) topHarnessCounts() (c col1Counts) {
	for _, t := range m.allTabs {
		if t.Role == "harness" && t.ProjectID == "" {
			c.countTab(t)
		}
	}
	return c
}

// topLevelCounts counts the tabs in no project, the harness apart, and what
// waits on the user in the global float's shells. With the main harness's and the
// projects' it comes to what the top bar says is working.
func (m *Model) topLevelCounts() (c col1Counts) {
	for _, t := range m.allTabs {
		if t.ProjectID == "" && t.Role != "harness" {
			c.countTab(t)
		}
	}
	m.countShells(&c, GlobalFloat, "")
	return c
}

// countShells adds to c what waits on A in the shells in scope's float. One
// that's only running isn't counted, as a dev server left on isn't work under
// way.
func (m *Model) countShells(c *col1Counts, scope FloatScope, project string) {
	for _, t := range shellTabs(m, scope, project) {
		if t.State == "needs_you" || t.State == "error" {
			c.NeedsYou++
		}
		if flaggedOnly(t) {
			c.Flagged++
		}
	}
}

// decisionsCount finds how many decisions wait on A in the decisions
// plugin's topbar text ("◆3 ◇2").
var decisionsCount = regexp.MustCompile(`◆\s*(\d+)`)

// everythingCounts counts every session in every project and none: those
// working, needing A and flagged, and the decisions waiting on A.
func (m *Model) everythingCounts() (working, needsYou, flagged, decisions int) {
	c := col1Counts{Working: m.sessionsWorking()}
	waits := func(tabs []protocol.TabInfo) {
		for i := range tabs {
			if !m.tabInFocus(&tabs[i]) {
				continue
			}
			if tabs[i].State == "needs_you" || tabs[i].State == "error" {
				c.NeedsYou++
			}
			if flaggedOnly(tabs[i]) {
				c.Flagged++
			}
		}
	}
	waits(m.allTabs)
	waits(m.floats) // one that waits is listed, as its tab, so it counts
	if found := decisionsCount.FindStringSubmatch(m.PluginTopbar(decisionsPlugin)); found != nil {
		decisions, _ = strconv.Atoi(found[1])
	}
	return c.Working, c.NeedsYou, c.Flagged, decisions
}

// col1Fold folds or unfolds the heading whose row is id, and remembers it
// for the next run.
func (m *Model) col1Fold(id string) {
	if id == archivedRow {
		m.archivedOpen = !m.archivedOpen
		open := m.archivedOpen
		m.save(toSave{archived: &open})
		return
	}
	folded := !m.col1Folded[id]
	if folded {
		m.col1Folded[id] = true
	} else {
		delete(m.col1Folded, id)
	}
	m.save(toSave{folds: map[string]bool{id: folded}})
}

// ageText is how long ago, in a couple of cells: 2m, 1h, 3d, and now for
// under a minute.
func ageText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	}
	return strconv.Itoa(int(d/(24*time.Hour))) + "d"
}
