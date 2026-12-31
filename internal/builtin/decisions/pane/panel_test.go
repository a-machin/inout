package pane

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

var panelNow = time.Date(2026, 12, 9, 15, 0, 0, 0, time.Local)

// panelFixture is a hard-to-undo decision with everything the panel draws,
// in tab 3's session.
func panelFixture() (Decision, OverlayGroup) {
	d := od("d112", "Push wide-panel to origin?", impact("hard-to-undo"), func(d *Decision) {
		d.ImpactRaisedFrom = "changes-outcome"
		d.Problem = "Whether others can see the branch yet"
		d.Scenario = "You said yes to merging locally. Pushing makes the branch visible on GitHub and starts CI."
		d.Waiting, d.Blocks = "blocked", "merging the overlay"
		d.Context = &Context{Summary: "Building the 5-second hold for the overlay's s key.", Now: "writing the hold tests"}
		d.Options = []Option{
			{ID: 1, Label: "Push now", Changes: "The branch goes up", Run: "git push origin wide-panel", Pros: []string{"others can review"}, Cons: []string{"CI emails go out if it fails"}},
			{ID: 2, Label: "Wait a day", Changes: "Nothing leaves the machine", NotChosen: "the review is already clean"},
		}
		d.Recommendation = &Recommendation{Option: 1, Reason: "the review is clean"}
		d.Thread = []ThreadEntry{{Who: "person", Text: "Does CI run on push?", At: "2026-12-09T14:05:00"}}
	})
	g := OverlayGroup{Tab: Tab{ID: "t3", Number: 3, Name: "Overlay"}, Session: "A", Name: "Overlay", Summary: "Building the overlay", Now: "hand check in a throwaway InOut", Decisions: []Decision{d}}
	return d, g
}

func indexOf(lines []string, match func(string) bool) int {
	for i, l := range lines {
		if match(l) {
			return i
		}
	}
	return -1
}

func hasLine(lines []string, want string) bool {
	return indexOf(lines, func(l string) bool { return strings.TrimRight(l, " ") == want }) >= 0
}

func containsLine(lines []string, part string) bool {
	return indexOf(lines, func(l string) bool { return strings.Contains(l, part) }) >= 0
}

func TestOpenPanelPicksByImpact(t *testing.T) {
	for _, c := range []struct {
		impact string
		want   int
	}{{"easy-to-undo", 2}, {"changes-outcome", 2}, {"hard-to-undo", 2}, {"leaves-machine", 2}, {"", 2}} {
		d := od("d1", "t", impact(c.impact), func(d *Decision) {
			d.Options = []Option{{ID: 1, Label: "a"}, {ID: 2, Label: "b"}}
			d.Recommendation = &Recommendation{Option: 2, Reason: "r"}
		})
		v := openPanel(d)
		if v.Picked != c.want || v.Folder != d.Folder || v.ID != "d1" {
			t.Errorf("impact %q: openPanel = %+v, want Picked %d", c.impact, v, c.want)
		}
	}
	d := od("d1", "t", impact("easy-to-undo"), state("ready"), func(d *Decision) {
		d.Options = []Option{{ID: 1, Label: "a"}, {ID: 2, Label: "b"}}
		d.Recommendation = &Recommendation{Option: 2, Reason: "r"}
		d.Answer = &Answer{Option: intp(1)}
	})
	if v := openPanel(d); v.Picked != 1 {
		t.Errorf("ready answered 1: Picked = %d, want 1", v.Picked)
	}
}

func filter(lines []string, keep func(string) bool) []string {
	var out []string
	for _, l := range lines {
		if keep(l) {
			out = append(out, l)
		}
	}
	return out
}

func numbered(n int) []Line {
	out := make([]Line, n)
	for i := range out {
		out[i] = plain(fmt.Sprintf("line %d", i), Style{})
	}
	return out
}

func TestPanelFrameScrolls(t *testing.T) {
	body := numbered(60)
	got := panelFrame(body, panelView{}, 100, 20)
	if len(got) != 20 {
		t.Fatalf("%d rows, want 20", len(got))
	}
	if got[19].Text() != "▼ 41 more lines" {
		t.Errorf("row 19 = %q", got[19].Text())
	}
	got = panelFrame(body, panelView{Scroll: 100}, 100, 20)
	if len(got) != 20 || got[19].Text() != body[59].Text() || got[0].Text() != body[40].Text() {
		t.Errorf("scroll 100 didn't clamp to the last page: first %q, row 19 %q", got[0].Text(), got[19].Text())
	}
	for _, l := range got {
		if strings.HasPrefix(l.Text(), "▼") {
			t.Errorf("more line on the last page")
		}
	}
	if short := panelFrame(numbered(3), panelView{}, 100, 20); len(short) != 20 {
		t.Errorf("a short body should still fill the height: %d rows", len(short))
	}
}

const (
	shapeChecked   = "Read pane/text.go and the palette's box; neither grows today, and the answer box is drawn as one fixed row under the question."
	shapeExample   = "The box sits under the question. Long answers are rare but happen, and today they scroll out of sight sideways, so nobody can check what was typed before sending it on to Claude, and nobody notices until Claude has already acted on the wrong thing."
	shapeIfNothing = "Long answers keep scrolling sideways out of view, so people send what cannot be read back before it goes."
)

func shapeDecision() (Decision, OverlayGroup) {
	d, g := panelFixture()
	d.Impact, d.ImpactRaisedFrom = "changes-outcome", ""
	d.Checked, d.Scenario, d.IfNothing = shapeChecked, shapeExample, shapeIfNothing
	d.Options = []Option{
		{ID: 1, Label: "One line, scrolls sideways", Changes: "I leave the box as it is."},
		{ID: 2, Label: "Grows to 5 lines", Changes: "I change the box to grow, capped at 5 lines."},
	}
	d.Recommendation = &Recommendation{Option: 2, Reason: "short change"}
	g.Decisions = []Decision{d}
	return d, g
}

func TestPanelOpeningAnotherDecisionIsCollapsed(t *testing.T) {
	d1, g := shapeDecision()
	d2 := d1
	d2.ID, d2.Folder = "d2", "/f/d2"
	g.Decisions = []Decision{d1, d2}
	m, _ := inPanel(t, Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{g}}})
	m, _ = ovPress(t, m, "tab")
	if !m.(OverlayModel).panel.Expanded {
		t.Fatal("tab didn't expand d1")
	}
	m, _ = ovPress(t, m, "b")
	m, _ = ovPress(t, m, "down")
	m, _ = ovPress(t, m, "enter")
	p := m.(OverlayModel).panel
	if p == nil || p.ID != "d2" || p.Expanded {
		t.Errorf("d2 panel %+v, want open and collapsed", p)
	}
}
