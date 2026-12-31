package pane

import (
	"strings"
	"testing"
	"time"
)

// Tabs are numbered within their own project's list, so two projects can
// each have a tab 3: every label names the project when there is one.

func TestTabLabelNamesTheProject(t *testing.T) {
	eq(t, "in a project", TabLabel(3, "decisions-revamp"), "tab 3 in decisions-revamp")
	eq(t, "top level", TabLabel(3, ""), "tab 3")
	eq(t, "no number", TabLabel(0, "decisions-revamp"), "")
}

func TestOverlayHeadingAndCountdownNameTheProject(t *testing.T) {
	s := overlayFixture()
	s.Overlay.Groups[0].Tab.ProjectName = "AB-700"
	m, _ := overlay(t, 100, s)
	if v := view(m); !strings.Contains(v, "decisions-revamp · AB-700 · tab 3") {
		t.Errorf("heading doesn't name the project:\n%s", v)
	}
	s.Overlay.Holds = []Hold{{ID: "h1", Owner: "t3", Tab: Tab{ID: "t3", Number: 3, ProjectName: "AB-700"}, Session: "A", Decisions: []string{"d112"}, Until: overlayNow.Add(3200 * time.Millisecond)}}
	m, _ = m.Update(s)
	if first := lines(m)[0]; first != "Sent d112 to tab 3 in AB-700 · u undo ▰▰▰▰▰▰▰▱▱▱" {
		t.Errorf("top line %q", first)
	}
}

func TestCallRowNamesTheProject(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.Local)
	c := callsSnapshot(now).Calls[0]
	c.TabProject = "AB-700"
	if row := callRow(c, now); !strings.Contains(row, " · tab 3 in AB-700 · ") {
		t.Errorf("row %q", row)
	}
}

func TestEveryTabNamesTheProject(t *testing.T) {
	ps := everyFixture()
	ps[0].Tabs[0].ProjectName = "AB-700"
	out := everyLines(ps, "", 60, true)
	if got := out.Lines[1].Text(); got != "  2 in AB-700 · 🗳 Decisions plugin · 2 waiting" {
		t.Errorf("line %q", got)
	}
}
