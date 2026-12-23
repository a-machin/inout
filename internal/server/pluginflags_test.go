package server

import (
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A session blocked on a decision is counted in its project once, as the
// window counts it over every project.
func TestCountPluginFlags(t *testing.T) {
	plugin := []protocol.Attention{{Source: "decisions", Mark: "◆"}}
	projects := []protocol.ProjectInfo{{ID: "p", Flagged: 1, Waiting: 2}, {ID: "q"}}
	countPluginFlags(projects, []protocol.TabInfo{
		{ID: "blocked", ProjectID: "p", State: "working", Attention: plugin},
		{ID: "asking too", ProjectID: "p", State: "needs_you", Attention: plugin},
		{ID: "flagged too", ProjectID: "p", Look: "see this", Attention: plugin},
		{ID: "a float", ProjectID: "p", FloatOf: "blocked", Attention: plugin},
		{ID: "loose", Attention: plugin},
		{ID: "quiet", ProjectID: "q", State: "done"},
	})
	if p := projects[0]; p.Flagged != 3 || p.Waiting != 3 {
		t.Errorf("flagged %d, waiting %d, want 3 and 3", p.Flagged, p.Waiting)
	}
	if q := projects[1]; q.Flagged != 0 || q.Waiting != 0 {
		t.Errorf("a project with none has %+v", q)
	}
}
