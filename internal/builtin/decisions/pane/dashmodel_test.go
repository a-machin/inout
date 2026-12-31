package pane

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Fri 11 Dec 2026 12:00; this week began Mon 7 Dec.
func dashNow() time.Time { return time.Date(2026, 12, 11, 12, 0, 0, 0, time.Local) }

func at(m time.Month, d, h, min int) time.Time {
	return time.Date(2026, m, d, h, min, 0, 0, time.Local)
}

// dashFixture is two repos and four works over three weeks. The first work
// is alpha's "Dashboard": d1 yours (answered in 10m), d2 Claude's call.
func dashFixture() []DashDecision {
	mk := func(repo, group, id string, n int, created time.Time, title string) DashDecision {
		d := dd(repo, group, id, n, created)
		d.Title = title
		d.Problem = "Problem of " + id
		d.State = "sent"
		return d
	}
	opt := func(d DashDecision) DashDecision {
		d.Options = []Option{{ID: 1, Label: "Option one"}, {ID: 2, Label: "Option two"}}
		d.Answer = &Answer{Option: flowInt(1), AnsweredAt: time.Time{}.Format(time.RFC3339)}
		return d
	}
	d1 := opt(mk("alpha", "Dashboard", "d1", 1, at(12, 9, 9, 0), "What the dashboard lists"))
	d1.Answer.AnsweredAt = at(12, 9, 9, 10).Format(time.RFC3339)
	d2 := opt(mk("alpha", "Dashboard", "d2", 2, at(12, 9, 10, 0), "Where the loader lives"))
	d2.DecidedBy, d2.Section = "claude", "claudes-call"
	d2.Recommendation = &Recommendation{Option: 2}
	d3 := opt(mk("beta", "Popover", "d1", 1, at(12, 8, 9, 0), "Popover size"))
	d4 := opt(mk("alpha", "Records", "d5", 5, at(12, 1, 9, 0), "Record layout"))
	d5 := opt(mk("beta", "Old", "d9", 9, at(11, 25, 9, 0), "Old thing"))
	return []DashDecision{d1, d2, d3, d4, d5}
}

func dashAt(t *testing.T, w, h int, ds []DashDecision) tea.Model {
	t.Helper()
	var m tea.Model = NewDash(Theme{}, dashNow)
	m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m, _ = m.Update(DashLoaded{Decisions: ds})
	return m
}

func TestDashLoadingThenWorks(t *testing.T) {
	var m tea.Model = NewDash(Theme{}, dashNow)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if !strings.Contains(view(m), "Loading decisions…") {
		t.Fatal(view(m))
	}
	m, _ = m.Update(DashLoaded{Decisions: dashFixture()})
	s := view(m)
	for _, want := range []string{"alpha", "beta", "Earlier", "Dashboard", "Popover"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "Loading decisions…") {
		t.Fatal(s)
	}
}

func TestDashCountsLine(t *testing.T) {
	s := view(dashAt(t, 100, 30, dashFixture()))
	if !strings.Contains(s, "typical wait 10m") || !strings.Contains(s, "2 decisions") || !strings.Contains(s, "1 Claude's call") {
		t.Fatal(s)
	}
}

func TestDashEnterOpensWeek(t *testing.T) {
	m := dashAt(t, 100, 30, dashFixture())
	if s := view(m); !strings.Contains(s, "Week of 30 Nov") || strings.Contains(s, "Records") {
		t.Fatal(s)
	}
	m = press(t, m, "down", "down", "enter")
	if s := view(m); !strings.Contains(s, "Records") {
		t.Fatal(s)
	}
	m = press(t, m, "enter")
	if s := view(m); strings.Contains(s, "Records") {
		t.Fatal(s)
	}
}

func TestDashFiltersToggle(t *testing.T) {
	m := dashAt(t, 100, 30, dashFixture())
	if !strings.Contains(view(m), "┄") {
		t.Fatal(view(m))
	}
	m = press(t, m, "c")
	if s := view(m); strings.Contains(s, "┄") || strings.Contains(s, "Where the loader lives") {
		t.Fatal(s)
	}
	m = press(t, m, "c")
	if !strings.Contains(view(m), "┄") {
		t.Fatal(view(m))
	}
}

func TestDashFlowSelectionMoves(t *testing.T) {
	m := dashAt(t, 100, 30, dashFixture())
	m = press(t, m, "tab", "down")
	if got := m.(DashModel).selKey; got != "alpha/d2" {
		t.Fatalf("selected %q", got)
	}
}

func TestDashLiveUpdateKeepsSelection(t *testing.T) {
	m := dashAt(t, 100, 30, dashFixture())
	m = press(t, m, "tab", "down")
	ds := dashFixture()
	ds[1].Outcomes = []Outcome{{Did: "wrote loader notes"}}
	m, _ = m.Update(DashLoaded{Decisions: ds})
	if got := m.(DashModel).selKey; got != "alpha/d2" {
		t.Fatalf("selected %q", got)
	}
	if s := view(m); !strings.Contains(s, "wrote loader notes") {
		t.Fatal(s)
	}
}

func TestDashSizes(t *testing.T) {
	for _, sz := range [][2]int{{160, 45}, {100, 30}, {60, 20}, {40, 12}} {
		w, h := sz[0], sz[1]
		m := dashAt(t, w, h, dashFixture())
		check := func(what string) {
			t.Helper()
			lines := strings.Split(view(m), "\n")
			if len(lines) > h {
				t.Fatalf("%dx%d %s: %d lines", w, h, what, len(lines))
			}
			for _, l := range lines {
				if DisplayWidth(l) > w {
					t.Fatalf("%dx%d %s: %q is %d wide", w, h, what, l, DisplayWidth(l))
				}
			}
		}
		check("flow")
		if w < 80 {
			if strings.Contains(view(m), "Earlier") {
				t.Fatalf("%dx%d: left side should be hidden", w, h)
			}
			m = press(t, m, "tab")
			if !strings.Contains(view(m), "Earlier") {
				t.Fatalf("%dx%d: tab should show the left side:\n%s", w, h, view(m))
			}
			check("left")
			m = press(t, m, "tab")
			if strings.Contains(view(m), "Earlier") {
				t.Fatalf("%dx%d: tab again should return", w, h)
			}
		}
		m = press(t, m, "down")
		check("moved")
		if w >= 80 {
			m = press(t, m, "tab")
		}
		m = press(t, m, "pgdown", "pgdown", "up", "down")
		check("scrolled")
	}
}

func TestDashOnlyDecisionWithNothingSet(t *testing.T) {
	d := DashDecision{Repo: "r"}
	d.ID, d.Group = "d1", "G"
	m := dashAt(t, 100, 30, []DashDecision{d})
	s := view(m)
	if !strings.Contains(s, "Undated") || !strings.Contains(s, "Earlier") || strings.Contains(s, "0001") {
		t.Fatal(s)
	}
	m = press(t, m, "enter")
	if s := view(m); !strings.Contains(s, "G") {
		t.Fatal(s)
	}
	m = press(t, m, "tab", "enter")
	_ = view(m)
}

func TestDashUndatedLast(t *testing.T) {
	ds := dashFixture()
	u := DashDecision{Repo: "zeta"}
	u.ID, u.Group, u.Title = "d1", "NoDate", "Undated one"
	ds = append(ds, u)
	m := dashAt(t, 100, 30, ds)
	s := view(m)
	if strings.Index(s, "Undated") < strings.Index(s, "Week of 23 Nov") || strings.Contains(s, "0001") {
		t.Fatal(s)
	}
	m = press(t, m, "down", "down", "down", "down", "enter")
	if s := view(m); !strings.Contains(s, "NoDate") {
		t.Fatal(s)
	}
}

func TestDashSelectsNewestWorkWhenNothingThisWeek(t *testing.T) {
	ds := dashFixture()[3:] // Records (30 Nov week) and Old (23 Nov week)
	m := dashAt(t, 100, 30, ds)
	s := view(m)
	if !strings.Contains(s, "alpha › Records") || !strings.Contains(s, "Record layout") {
		t.Fatal(s)
	}
	dm := m.(DashModel)
	if dm.workKey != "alpha/Records" || dm.cursor != "w:alpha/Records" || !dm.opened["wk:2026-11-30"] {
		t.Fatalf("%+v", dm)
	}
	// The selected work is removed and nothing this week is left.
	m, _ = m.Update(DashLoaded{Decisions: ds[1:]})
	if s := view(m); !strings.Contains(s, "beta › Old") {
		t.Fatal(s)
	}
}

func TestDashWeekRowsCountDecisionsNotWorks(t *testing.T) {
	var ds []DashDecision
	for i, id := range []string{"d1", "d2", "d3"} {
		ds = append(ds, dd("r", "Old", id, i+1, at(11, 25, 9, i)))
	}
	u1, u2 := DashDecision{Repo: "z"}, DashDecision{Repo: "z"}
	u1.ID, u1.Group, u2.ID, u2.Group = "d1", "G", "d2", "G"
	ds = append(ds, u1, u2)
	m := dashAt(t, 100, 30, ds)
	counts := map[string]string{}
	for _, r := range m.(DashModel).leftRows() {
		if r.id == undatedID || strings.HasPrefix(r.id, "wk:") {
			counts[r.id] = r.count
		}
	}
	if counts["wk:2026-11-23"] != "3" || counts[undatedID] != "2" {
		t.Fatalf("got %v", counts)
	}
}

func TestDashCountsLineSingular(t *testing.T) {
	d := dashFixture()[1] // alpha Dashboard d2, Claude's call
	d.Group, d.Repo = "Solo", "solo"
	s := view(dashAt(t, 100, 30, []DashDecision{d}))
	if !strings.Contains(s, "1 decision") || strings.Contains(s, "1 decisions") || strings.Contains(s, "1 Claude's calls") || !strings.Contains(s, "1 Claude's call") {
		t.Fatal(s)
	}
}

// InOut draws the keys and the frame, whose title is Decisions.
func TestDashDrawsNoKeysAndIsCalledWork(t *testing.T) {
	for _, w := range []int{100, 60} {
		s := view(dashAt(t, w, 30, dashFixture()))
		if strings.Contains(s, "esc close") || strings.Contains(s, "Decisions") || !strings.HasPrefix(s, " Work") {
			t.Errorf("%d wide:\n%s", w, s)
		}
	}
}
