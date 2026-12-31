package pane

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func over(m tea.Model, x, y int) tea.Model {
	return stripStep(m, tea.MouseMotionMsg{X: x, Y: y})
}

// The highlight changes only when what is under the pointer does.
func TestHoverLightsWhatIsUnderThePointer(t *testing.T) {
	m, _ := stripModel(t, designStrip(t))
	nm := m.(Model)
	nm.cfg.Theme = lookTheme
	m = press(t, resize(nm, 100, 20), "l")
	still := m.View().Content
	x, y := cellOf(t, m, "1 In memory")
	m = over(m, x, y)
	on := m.View().Content
	if on == still {
		t.Fatal("nothing lit")
	}
	if m = over(m, x+20, y); m.View().Content != on {
		t.Error("moving along the option changed it")
	}
	x, y = cellOf(t, m, "Talk it through")
	m = over(m, x, y)
	talk := m.View().Content
	if talk == on || talk == still {
		t.Error("the button didn't light in its place")
	}
	if m = over(m, 100, 20); m.View().Content != still {
		t.Error("it stayed lit when the pointer left")
	}
	m = press(t, over(m, x, y), "k")
	if m.(Model).pointer.on {
		t.Error("a key left it lit")
	}
}

// On the Dashboard, what lights up is what a click there would act on.
func TestDashboardHoverLightsOneThing(t *testing.T) {
	m := dashAt(t, 100, 30, dashFixture()).(DashModel)
	hovered := func(x, y int) string {
		var out []string
		for _, l := range (pointer{x: x, y: y, on: true}).lit(m.lines()) {
			for _, s := range l.Segs {
				if s.Style.Hover && strings.TrimSpace(s.Text) != "" {
					out = append(out, strings.TrimSpace(s.Text))
				}
			}
		}
		return strings.Join(out, "|")
	}
	r := &tabRig{t: t, m: m}
	x, y := r.find("answers ✓")
	eq(t, "filter", hovered(x, y), "a|answers ✓")
	items := m.items()
	var at Line
	for i, l := range m.lines() {
		if zoneAt(m.lines(), 60, i) == "decision:"+items[0].D.Key() {
			at, y = l, i
			break
		}
	}
	if at.Text() == "" {
		t.Fatalf("no box can light:\n%s", view(m))
	}
	if got := hovered(60, y); !strings.Contains(got, items[0].D.Title) || len(items) > 1 && strings.Contains(got, items[1].D.Title) || strings.Contains(got, "answers") {
		t.Errorf("box: %q", got)
	}
}

// In the strip every row of an option lights with it, and a folded group or a
// list's row lights as one.
func TestHoverTakesInTheWholeOption(t *testing.T) {
	m, _ := stripModel(t, designStrip(t))
	m = press(t, resize(m, 100, 30), "l")
	ls := m.(Model).screenLines()
	x, y := cellOf(t, m, "survives restarts")
	lit := 0
	for _, l := range (pointer{x: x, y: y, on: true}).lit(ls) {
		for _, s := range l.Segs {
			if s.Style.Hover {
				lit++
				break
			}
		}
	}
	if lit < 3 {
		t.Errorf("%d rows lit:\n%s", lit, view(m))
	}
}

// The selected decision is the clearest box, whichever side has the keys.
func TestTheSelectedBoxIsTheClearest(t *testing.T) {
	var m tea.Model = dashAt(t, 100, 30, dashFixture())
	for _, side := range []string{"right", "left"} {
		m = press(t, m, side)
		d := m.(DashModel)
		d.theme = lookTheme
		items := d.items()
		if len(items) < 2 {
			t.Skip("one decision")
		}
		on := "decision:" + items[d.selIndex(items)].D.Key()
		filled := 0
		for _, l := range d.lines() {
			for _, s := range l.Segs {
				if !strings.ContainsAny(s.Text, "╭╰") || !strings.HasPrefix(s.Zone, "decision:") {
					continue
				}
				_, fill := d.theme.background(s.Style)
				if quiet := s.Style.Colour == "subtle" || s.Style.Dim; quiet == (s.Zone == on) || fill != (s.Zone == on) {
					t.Errorf("%s: %s border %+v", side, s.Zone, s.Style)
				}
				if s.Zone == on {
					filled++
				}
			}
		}
		if filled == 0 {
			t.Errorf("%s: no selected box in\n%s", side, view(d))
		}
	}
}
