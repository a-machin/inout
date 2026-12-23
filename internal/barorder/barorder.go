// Package barorder is the order and the numbers of column 2, the list of a
// project's sessions (or, at the top level, of the loose tabs), and of the
// projects in column 1. They are what the window's number keys, next and
// previous, and the tools number. The window and the server both use it, so
// a number means the same everywhere.
package barorder

import (
	"cmp"
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// Tabs is the tabs of project ("" the top level) out of all, in the order
// they came (the server's tree order), and inside a project sectioned (see
// Section). own is how many lead it as the Project section, 0 for none.
func Tabs(all []protocol.TabInfo, project string) (tabs []protocol.TabInfo, own int) {
	for _, t := range all {
		if t.ProjectID == project {
			tabs = append(tabs, t)
		}
	}
	if project == "" {
		return tabs, 0
	}
	return Section(tabs)
}

// Row is one numbered row of column 2: a tab (Tab its id). A row's number
// is its place, from 1. Project is for a row that stands for a project; no
// list has one now (column 1 numbers its projects by ProjectRows).
type Row struct {
	Tab     string
	Project string
}

// Rows is the rows column 2 numbers for project ("" the top level), in
// order. In a project they are its tabs except the forum, the board, the
// notes and the main agent (column 2 shows sessions), those waiting on A or
// working first and the rest after, each group in the server's tree order. At the top level
// they are the tabs in no project, except the notes and the harness (column 1
// numbers that as 1), in tree order. Tabs under a fold count.
func Rows(all []protocol.TabInfo, projects []protocol.ProjectInfo, project string) []Row {
	var first, rest []Row
	for _, t := range all {
		if t.ProjectID != project || t.Role == "harness" || t.Kind == "notes" {
			continue
		}
		if project != "" && (t.Kind == "forum" || t.Kind == "board" || t.Key == "main") {
			continue
		}
		if t.State == "needs_you" || t.State == "error" || t.NeedsYou != "" || t.State == "working" {
			first = append(first, Row{Tab: t.ID})
		} else {
			rest = append(rest, Row{Tab: t.ID})
		}
	}
	return append(first, rest...)
}

// ProjectRows is the ids of the projects that aren't archived, as column 1
// lists them: grouped by repo, the repos in the order their first project
// comes in projects, those in no repo last, and the projects of a repo in
// the order they came, but its home first, as the repo's heading is that.
// Column 1 numbers them from 2, after the harness as 1.
func ProjectRows(projects []protocol.ProjectInfo) []string {
	byRepo := map[string][]string{}
	var repos []string
	for _, p := range projects {
		if p.Archived {
			continue
		}
		repo := cmp.Or(p.Home, p.Repo)
		if _, ok := byRepo[repo]; !ok && repo != "" {
			repos = append(repos, repo)
		}
		if p.Home != "" {
			byRepo[repo] = slices.Insert(byRepo[repo], 0, p.ID)
		} else {
			byRepo[repo] = append(byRepo[repo], p.ID)
		}
	}
	var ids []string
	for _, r := range append(repos, "") {
		ids = append(ids, byRepo[r]...)
	}
	return ids
}

// Number is tab's number in column 2 for its own project (the top level's
// for a tab in none), 0 when no list has it (the forum, the board, the notes,
// the main agent and the harness have none).
func Number(all []protocol.TabInfo, projects []protocol.ProjectInfo, tab string) int {
	i := slices.IndexFunc(all, func(t protocol.TabInfo) bool { return t.ID == tab })
	if i < 0 {
		return 0
	}
	return slices.Index(Rows(all, projects, all[i].ProjectID), Row{Tab: tab}) + 1
}

// Section reorders one project's tabs (in server tree order) for the
// bar: the forum, the board, the notes and then the main agent lead, the
// sessions the main agent started follow from the root too, then everything else in the
// server's order. own is how many tabs lead out as the Project section; 0
// means no sections, when there is none of those four, or nothing for the
// Tabs section. tabs is not changed.
func Section(tabs []protocol.TabInfo) (out []protocol.TabInfo, own int) {
	forum := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.Kind == "forum" })
	board := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.Kind == "board" })
	notes := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.Kind == "notes" })
	main := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.Key == "main" })
	if forum < 0 && board < 0 && notes < 0 && main < 0 {
		return tabs, 0
	}
	taken := make([]bool, len(tabs))
	var lead, sessions []protocol.TabInfo
	for _, i := range []int{forum, board, notes, main} {
		if i >= 0 {
			t := tabs[i]
			t.Depth = 0 // wherever it was in the tree, it leads
			lead = append(lead, t)
			taken[i] = true
		}
	}
	if main >= 0 {
		for i := main + 1; i < len(tabs) && tabs[i].Depth > tabs[main].Depth; i++ {
			if taken[i] {
				continue // the forum, the board or the notes: it leads
			}
			t := tabs[i]
			t.Depth -= tabs[main].Depth + 1
			sessions = append(sessions, t)
			taken[i] = true
		}
	}
	out = append(lead, sessions...)
	rest := 0
	for i, t := range tabs {
		if !taken[i] {
			out = append(out, t)
			rest++
		}
	}
	if rest+len(sessions) == 0 {
		return tabs, 0
	}
	return out, len(lead)
}
