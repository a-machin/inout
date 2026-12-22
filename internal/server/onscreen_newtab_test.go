package server

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// newTabBy has A open a tab with ask, and gives its project.
func (j *joined) newTabBy(ask func()) (project, parent, id string) {
	j.t.Helper()
	before := map[string]bool{}
	for _, tab := range j.ts.List() {
		before[tab.Record.ID] = true
	}
	ask()
	eventually(j.t, 5*time.Second, "the new tab", func() bool {
		for _, tab := range j.ts.List() {
			if !before[tab.Record.ID] && tab.Record.InBar() && tab.Record.ID != j.ts.harnessID() {
				id = tab.Record.ID
			}
		}
		return id != ""
	})
	r := j.ts.Get(id).Record
	return r.ProjectID, r.Parent, id
}

var newTabWays = map[string]func(j *joined){
	"ctrl+t":   func(j *joined) { j.ctrl('t') },
	"prefix t": func(j *joined) { j.ctrl('b'); j.typed("t") },
	"prefix c": func(j *joined) { j.ctrl('b'); j.typed("c") }, // the fake claude
	"palette": func(j *joined) {
		j.give(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl | tea.ModAlt})
		j.typed("new tab\r")
	},
}

// Empty project picked, then Everything: a new tab joins the session on
// screen, as it does with any project picked before Everything.
func TestNewTabFromEverything(t *testing.T) {
	for way, ask := range newTabWays {
		t.Run(way, func(t *testing.T) {
			fakeClaude(t, t.TempDir())
			j := join(t, false)
			for _, empty := range []bool{true, false} {
				for _, d := range []time.Duration{0, 20 * time.Millisecond, 500 * time.Millisecond} {
					j.put(false) // on a2
					if empty {
						j.do(func() tea.Cmd { return j.m.SelectProject("pc") })
						time.Sleep(d)
					}
					j.do(func() tea.Cmd { return j.m.SelectEverything() })
					time.Sleep(d)
					project, parent, id := j.newTabBy(func() { ask(j) })
					if project != "pa" || parent != j.ids["a2"] {
						t.Errorf("empty first %v, %v apart: the new tab is in %q under %q, want pa under a2", empty, d, project, parent)
					}
					if w, s := j.agree(); w != s || w.tab != id {
						t.Errorf("empty first %v, %v apart: window %+v, server %+v, want on %s", empty, d, w, s, id)
					}
					j.tidy()
				}
			}
		})
	}
}
