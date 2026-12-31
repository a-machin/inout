package pane

import (
	"strings"
	"testing"
)

func TestPanelGlobalSummaries(t *testing.T) {
	s := panelSnap(func(d *Decision) {
		d.Context = &Context{Summary: "Saved summary", Now: "Preparing build"}
		d.Waiting = "blocked"
	})
	g := &s.Overlay.Groups[0]
	g.Project = &ProjectSummary{Name: "Release", Harness: "Run smoke tests", Sessions: 3, Waiting: 2}
	g.Summary, g.Now = "Prepare release notes", "Check the links"
	m, _ := inPanel(t, s)
	got := view(m)
	for _, want := range []string{"PROJECT", "Release", "Run smoke tests", "◆2", "SESSION", "tab 3", "Overlay", "Prepare release notes", "Now: Check the links", "Claude is waiting on this", "Push the branch?", "Push now"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Saved summary") {
		t.Fatal("old summary hid current context")
	}
	m, _ = ovPress(t, m, "b")
	if strings.Contains(view(m), "Run smoke tests") {
		t.Fatal("project context leaked into the list")
	}
}
