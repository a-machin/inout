// Package barorder is the order and the numbers of the tab list: what the
// window's bar shows, what Home and the tools number, and the walk next and
// previous take through every tab and project. The window and the server
// both use it, so a number means the same everywhere.
package barorder

import (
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

// Row is one numbered row of a list: a tab (Tab its id) or, at the top
// level, a project (Project its id). A row's number is its place, from 1.
type Row struct {
	Tab     string
	Project string
}

// Rows is the rows the list for project ("" the top level) numbers, in
// order. At the top level every project that isn't archived has a row,
// after the harness and its tabs and before the first other tab at the top
// of the tree (at the end when there is none). Tabs under a fold count.
func Rows(all []protocol.TabInfo, projects []protocol.ProjectInfo, project string) []Row {
	tabs, _ := Tabs(all, project)
	var rows, pending []Row
	if project == "" {
		for _, p := range projects {
			if !p.Archived {
				pending = append(pending, Row{Project: p.ID})
			}
		}
	}
	for _, t := range tabs {
		if pending != nil && t.Depth == 0 && t.Role != "harness" {
			rows, pending = append(rows, pending...), nil
		}
		rows = append(rows, Row{Tab: t.ID})
	}
	return append(rows, pending...)
}

// Number is tab's number in its own project's list (the top level's for a
// tab in none), 0 when no list has it.
func Number(all []protocol.TabInfo, projects []protocol.ProjectInfo, tab string) int {
	i := slices.IndexFunc(all, func(t protocol.TabInfo) bool { return t.ID == tab })
	if i < 0 {
		return 0
	}
	return slices.Index(Rows(all, projects, all[i].ProjectID), Row{Tab: tab}) + 1
}

// Stop is one place next and previous land on. A tab stop has only Tab. A
// project stop has Project and Tab, the project's first tab, which it
// lands on ("" for a project with no tabs). A Back stop (Back set) leaves
// Project for the top level.
type Stop struct {
	Tab     string
	Project string
	Back    bool
}

// Walk is the loop next takes (previous takes it backwards): the top
// level's rows in order, each project's row followed by the rest of its
// tabs and then a Back stop.
func Walk(all []protocol.TabInfo, projects []protocol.ProjectInfo) []Stop {
	var stops []Stop
	for _, r := range Rows(all, projects, "") {
		if r.Project == "" {
			stops = append(stops, Stop{Tab: r.Tab})
			continue
		}
		tabs, _ := Tabs(all, r.Project)
		first := ""
		if len(tabs) > 0 {
			first = tabs[0].ID
		}
		stops = append(stops, Stop{Project: r.Project, Tab: first})
		for _, t := range tabs[min(1, len(tabs)):] {
			stops = append(stops, Stop{Tab: t.ID})
		}
		stops = append(stops, Stop{Project: r.Project, Back: true})
	}
	return stops
}

// Section reorders one project's tabs (in server tree order) for the
// bar: the forum and then the main agent lead, the sessions the main agent
// started follow one level shallower, then everything else in the server's
// order. own is how many tabs lead out as the Project section; 0 means no
// sections, when there is no forum and no main agent, or nothing for the
// Tabs section. tabs is not changed.
func Section(tabs []protocol.TabInfo) (out []protocol.TabInfo, own int) {
	forum := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.Kind == "forum" })
	main := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.Key == "main" })
	if forum < 0 && main < 0 {
		return tabs, 0
	}
	taken := make([]bool, len(tabs))
	var lead, sessions []protocol.TabInfo
	if forum >= 0 {
		lead = append(lead, tabs[forum])
		taken[forum] = true
	}
	if main >= 0 {
		lead = append(lead, tabs[main])
		taken[main] = true
		for i := main + 1; i < len(tabs) && tabs[i].Depth > tabs[main].Depth; i++ {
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
