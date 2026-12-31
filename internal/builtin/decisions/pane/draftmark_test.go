package pane

import (
	"strings"
	"testing"
)

// A row says "draft" for one saved by any view, not only one parked here, and
// an answer in its undo window says "sending".
func TestRowsMarkDraftsAndSending(t *testing.T) {
	m := NewOverlay(Config{})
	d := od("d1", "Mine", func(d *Decision) { d.Drafted = true })
	if got := m.draftMark(d, ""); got != "draft" {
		t.Errorf("overlay mark %q", got)
	}
	if got := rowMeta(d, 100); !strings.HasPrefix(got, "draft") {
		t.Errorf("pane row %q", got)
	}
	ready := od("d2", "Sent", func(d *Decision) { d.State, d.Holding = "ready", true })
	for _, w := range []int{40, 100} {
		if got := rowMeta(ready, w); !strings.HasSuffix(got, "sending") {
			t.Errorf("width %d: %q", w, got)
		}
	}
}

// Nothing inside the panel names a key: InOut's bar has them all.
func TestNoKeysInsideTheStrip(t *testing.T) {
	m := New(Config{Theme: Theme{}, Socket: "/none", Tab: "p", Strip: true})
	m.width, m.height = 100, 30
	m.snap, m.have, m.screen = Snapshot{Tab: Tab{ID: "t1"}, Calls: []Call{{Decision: od("d4", "Called")}}}, true, screenCalls
	m = m.settle()
	if v := view(m); strings.Contains(v, "b back") || strings.Contains(v, "h hide") {
		t.Errorf("keys inside the strip:\n%s", v)
	}
	var hints []string
	for _, h := range m.stripHints() {
		hints = append(hints, h.Key+" "+h.Label)
	}
	if got := strings.Join(hints, " · "); !strings.Contains(got, "a agree") || !strings.Contains(got, "⏎ open") {
		t.Errorf("bar hints %q", got)
	}
}

// The details card starts folded, so a short terminal has the question whole,
// and m unfolds it. Cut short, its boxes are still closed.
func TestTheCardStartsFoldedAndStaysClosed(t *testing.T) {
	d := od("d1", "Where the config file lives", func(d *Decision) {
		d.Problem, d.Scenario = "Two installs read one file.", strings.Repeat("Jo installs twice. ", 20)
		d.Group, d.Sources = "Install", []Source{{Label: "a.go:1"}, {Label: "b.go:2"}, {Label: "c.go:3"}}
		d.Impact, d.Waiting = "changes-outcome", "blocked"
		d.Options = []Option{{ID: 1, Label: "Per install"}, {ID: 2, Label: "Keep one"}}
	})
	m := New(Config{Theme: Theme{}, Socket: "/none", Tab: "p", Strip: true})
	m.width, m.height, m.blurred = 100, 40, false
	next, _ := m.Update(Snapshot{Tab: Tab{ID: "t1"}, Session: "s", Decisions: []Decision{d}})
	m = next.(Model).settle().stripShow()
	if v := view(m); strings.Contains(v, "problem and details") || !strings.Contains(v, "Per install") {
		t.Fatalf("not folded:\n%s", v)
	}
	for limit := 5; limit < 12; limit++ {
		var text []string
		for _, l := range cardBox(d, 100, limit, false, true) {
			text = append(text, l.Text())
		}
		v := strings.Join(text, "\n")
		if strings.Count(v, "╭") != strings.Count(v, "╯") || len(text) > limit {
			t.Errorf("limit %d:\n%s", limit, v)
		}
	}
}
