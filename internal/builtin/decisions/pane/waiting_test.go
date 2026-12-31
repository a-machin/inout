package pane

import (
	"strings"
	"testing"
)

func TestWaitingShowsActiveSessionFirst(t *testing.T) {
	s := twoSnap()
	s.Overlay.Here = "t5"
	g := &s.Overlay.Groups[1]
	g.Tab.Key = "5K1"
	g.Tab.ProjectName = "Decisions revamp"
	g.Decisions[0].Waiting = "blocked"
	m, a := overlay(t, 120, s)
	rows := lines(m)
	if rows[0] != "5K1 Routes · Decisions revamp · tab 5 · on screen" || !strings.HasPrefix(rows[1], "› ◆ d2") || !strings.Contains(rows[1], "waits · hard to undo") {
		t.Fatal(view(m))
	}
	if !strings.Contains(hintText(m), "1-3 pick · g next view") {
		t.Fatal(hintText(m))
	}
	n, _ := ovPress(t, m, "3")
	if p := n.(OverlayModel).panel; p == nil || p.ID != "d2" || p.Picked != 3 || len(a.got) > 0 {
		t.Fatalf("number should open the selected option without sending: %+v", p)
	}
	clicked, _ := m.(OverlayModel).click(53, 1)
	if clicked.panel == nil || clicked.panel.ID != "d2" {
		t.Fatal("click on impact missed the decision")
	}
	if s.Overlay.Groups[0].Tab.ID != "t3" {
		t.Fatal("reordered the other view's snapshot")
	}
}

func TestWaitingNarrowSession(t *testing.T) {
	s := twoSnap()
	s.Overlay.Here = "t3"
	g := &s.Overlay.Groups[0]
	g.Name = strings.Repeat("長", 30)
	g.Decisions[0].Title = strings.Repeat("長", 30)
	g.Decisions[0].Waiting = "blocked"
	m, _ := overlay(t, 40, s)
	if !strings.Contains(lines(m)[0], "on screen") || !strings.HasPrefix(lines(m)[1], "› ◆ d1 長") || strings.Contains(lines(m)[1], "waits") {
		t.Fatal(view(m))
	}
	for _, line := range lines(m) {
		if DisplayWidth(line) > 40 {
			t.Fatalf("row overflow %q", line)
		}
	}
}
