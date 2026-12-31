package pane

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A decision has one draft on disk, and every view shows it.
func TestEveryViewShowsTheOneDraft(t *testing.T) {
	folder := t.TempDir()
	d := od("d1", "Where the config lives", func(d *Decision) {
		d.Folder, d.Session, d.Kind = folder, "A", "choice"
		d.Options = []Option{{ID: 1, Label: "Root"}, {ID: 2, Label: "Home"}}
	})
	float := func() tea.Model {
		m, _ := overlay(t, 100, Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{
			{Tab: Tab{ID: "t3", Number: 3}, Session: "A", Name: "x", Decisions: []Decision{d}}}}})
		return press(t, m, "enter")
	}

	// Half typed in the float, then esc: the decision still shows it.
	m := press(t, float(), "3", "h", "a", "l", "f", "esc")
	if v := view(m); !strings.Contains(v, "Your draft: half") {
		t.Errorf("after esc:\n%s", v)
	}
	// A float started again shows it, and typing carries on at its end.
	m = float()
	if v := view(m); !strings.Contains(v, "Your draft: half") {
		t.Errorf("after a restart:\n%s", v)
	}
	m = press(t, m, "3", "!", "esc")
	if v := view(m); !strings.Contains(v, "Your draft: half!") {
		t.Errorf("reopened:\n%s", v)
	}

	// The panel, on a decision of another session, loads it on opening.
	p := New(Config{Theme: Theme{}})
	p.width, p.height, p.have = 100, 30, true
	p = p.openDecision(d)
	if v := view(p); !strings.Contains(v, "Your draft: half!") {
		t.Errorf("the panel:\n%s", v)
	}

	// And the strip of its session.
	s := Snapshot{Tab: Tab{ID: "t3"}, Session: "A", Decisions: []Decision{d}}
	st := tea.Model(New(Config{Theme: Theme{}, Strip: true}))
	st, _ = st.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	st = stripStep(stripStep(st, s), tea.FocusMsg{})
	if v := view(st); !strings.Contains(v, "Your draft: half!") {
		t.Errorf("the strip:\n%s", v)
	}
}

// A forum post's "open d3" opens that decision, the asking session's first.
func TestOpenAtADecision(t *testing.T) {
	ov := &Overlay{Groups: []OverlayGroup{
		{Tab: Tab{ID: "t3"}, Session: "A", Name: "a", Decisions: []Decision{od("d1", "First"), od("d3", "Theirs", func(d *Decision) { d.Folder = "/other" })}},
		{Tab: Tab{ID: "t5"}, Session: "B", Name: "b", Decisions: []Decision{od("d3", "Mine", func(d *Decision) { d.Folder = "/mine" })}},
	}}
	m := NewOverlay(Config{})
	m.width, m.height, m.have = 100, 30, true
	m.snap = Snapshot{Overlay: ov}
	got := m.openFound("t5", "d3", "/mine", "inout")
	if got.panel == nil || got.panel.ID != "d3" || got.panel.Folder == "/other" {
		t.Errorf("opened %+v", got.panel)
	}
}

// An id is only its own within a repository: a link from one repository
// never opens another's decision, the session's own included.
func TestOpenAtADecisionStaysInItsRepo(t *testing.T) {
	ov := &Overlay{Groups: []OverlayGroup{
		{Tab: Tab{ID: "t3"}, Session: "A", Name: "a", Decisions: []Decision{od("d1", "Theirs", func(d *Decision) { d.Folder = "/s/theirs" })}},
	}}
	m := NewOverlay(Config{})
	m.width, m.height, m.have = 100, 30, true
	m.snap = Snapshot{Overlay: ov}
	got := m.openFound("t3", "d1", "/s/mine", "inout")
	if got.panel != nil || got.status != "d1 not found in inout" {
		t.Errorf("opened %+v, status %q", got.panel, got.status)
	}
}

// The panel draws no key hints where InOut's bar lists them, and two
// decisions of one id are told apart by their repository.
func TestPanelHintsAndClashingIDs(t *testing.T) {
	m := New(Config{Theme: Theme{}, Socket: "/none", Tab: "p"})
	m.width, m.height = 100, 30
	s := Snapshot{Tab: Tab{ID: "t1"}, Decisions: []Decision{od("d1", "Mine", func(d *Decision) { d.Folder = "/s/inout-5e6f7a8b" })},
		Every: []Project{{Name: "Other", Tabs: []EveryTab{{Decisions: []Decision{od("d1", "Theirs", func(d *Decision) { d.Folder = "/s/invoice-tools-4e5f6a7b" })}}}}}}
	next, _ := m.Update(s)
	m = next.(Model)
	if v := view(m); strings.Contains(v, "h hide") {
		t.Errorf("its own hints:\n%s", v)
	}
	m.every = true
	m = m.settle()
	if v := view(m); !strings.Contains(v, "invoice-tools d1") {
		t.Errorf("clashing ids:\n%s", v)
	}
	if line := hintLine(m.paneHints(), 200).Text(); !strings.Contains(line, "h hide") {
		t.Errorf("hints: %s", line)
	}
}
