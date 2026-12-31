package decisions

import (
	"path/filepath"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// A project can span repositories, and two projects can share one. Only
// count live sessions with this InOut project ID, once per Claude session.
func (m overlayMemo) project(w world, tab tabRecord, open map[string]tabRecord, held map[string]bool) *pane.ProjectSummary {
	id := tab.ProjectID
	if id == "" {
		return nil
	}
	if p := m.projects[id]; p != nil {
		return p
	}
	p := &pane.ProjectSummary{Name: tab.ProjectName}
	for _, t := range open {
		if t.ProjectID == id {
			p.Sessions++
			switch t.State {
			case "working":
				p.Working++
			case "needs_you":
				p.NeedsYou++
			}
			if t.Key == "main" {
				p.Harness = harnessSummary(w.root, t.Session)
			}
		}
	}
	for _, l := range w.every {
		d := l.Decision
		if open[d.Session].ProjectID == id && countsForUser(d, true, "", w.now) && !held[holdKey(w.root, l)] {
			p.Waiting++
		}
	}
	m.projects[id] = p
	return p
}

// The harness needn't have a decision or work in the same repository as
// the tab. Look up its record under the decisions root as InOut does.
func harnessSummary(root, session string) string {
	if root == "" || session == "" {
		return ""
	}
	folders, _ := store.ReadDir(root)
	for _, f := range folders {
		r, err := store.ReadSession(filepath.Join(root, f.Name()), session)
		if err != nil || r == nil {
			continue
		}
		if now := sessionNow(r); now != "" {
			return now
		}
		return strings.TrimSpace(r.Summary)
	}
	return ""
}
