package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/stage"
)

// summaryOf is the rows of the window's project's summary, with their symbols.
func summaryOf(h *harness) []string {
	var out []string
	for _, r := range colRows(h) {
		if r.Kind == lrSummary {
			out = append(out, strings.TrimLeft(r.Symbol+" "+r.Left, " "))
		}
	}
	return out
}

func wantSummary(t *testing.T, h *harness, want ...string) {
	t.Helper()
	if got := summaryOf(h); !slices.Equal(got, want) {
		t.Errorf("the summary is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// mealPlan is a plan of four steps with two done.
func mealPlan(at int64) *protocol.SessionRecord {
	return &protocol.SessionRecord{PlanDone: 2, PlanTotal: 4, UpdatedAt: at, Plan: []protocol.PlanStep{
		{Text: "Pick the meals", Status: "done"}, {Text: "Add them up", Status: "done"},
		{Text: "Sort by aisle", Status: "active"}, {Text: "Print it", Status: "todo"}}}
}

func agoAt(d time.Duration) int64 { return sec(colNow.Add(-d)) }

// bigProject is a main agent and four sessions: one stuck on a decision, one with
// a flag up while it works, and two building.
func bigProject() ([]protocol.TabInfo, []protocol.ProjectInfo) {
	claude := func(key, title, state string) protocol.TabInfo {
		return protocol.TabInfo{ID: key, Key: key, Name: key + " " + title, Title: title, ProjectID: "p", Kind: "claude", State: state, Running: true, Since: agoAt(5 * time.Minute)}
	}
	tabs := []protocol.TabInfo{claude("main", "", "done"), claude("1A1", "Planner", "done"), claude("1B1", "Prices", "working"), claude("1C1", "List", "working"), claude("1D1", "Photos", "working")}
	tabs[0].Record = &protocol.SessionRecord{Now: "read the forum"}
	tabs[1].Decorations = []protocol.Decoration{{Plugin: decisionsPlugin, Slot: "tab.badge", Text: "◆ 1"}}
	tabs[1].HeldUp = &protocol.Stuck{ID: "d", At: agoAt(time.Hour), Decision: "Keep old plans?"}
	tabs[2].Look, tabs[2].LookAt = "sign in", agoAt(time.Minute)
	tabs[3].Decorations = []protocol.Decoration{{Plugin: decisionsPlugin, Slot: "tab.badge", Text: "◆ 1"}}
	return tabs, []protocol.ProjectInfo{{ID: "p", Name: "Recipes", Main: "main", CardsDone: 3, CardsDoing: 2, CardsTodo: 1, NextCard: "Swap a meal",
		Finished: []protocol.Finished{{Text: "Save a recipe", At: agoAt(time.Hour)}, {Text: "Sign in", At: agoAt(2 * time.Hour)}}}}
}

// A project of several sessions is summed up from its board, its decisions and
// its sessions' states, and never by what its main agent last did.
func TestSummaryOfSeveralSessions(t *testing.T) {
	tabs, projects := bigProject()
	wantSummary(t, colWindow(t, tabs, projects, "p"),
		"▰▰▰▱▱▱ 3 of 6 done, 2 going",
		"◆ 2 decisions wait. Holding up 1A1",
		"Keep old plans?",
		"● 1B1 needs you: sign in",
		"◌ 2 building",
		"✓ Save a recipe · 11:00",
		"Next: Swap a meal")
}

// With one agent open, the main one or a session, its plan is the project's, and
// the Session block doesn't say it again.
func TestSummaryOfOneAgent(t *testing.T) {
	for _, main := range []bool{true, false} {
		one := protocol.TabInfo{ID: "b", Name: "Builder", Title: "Builder", ProjectID: "p", Kind: "claude", State: "working", Running: true, Since: agoAt(3 * time.Minute), Record: mealPlan(agoAt(time.Minute))}
		p := protocol.ProjectInfo{ID: "p", Name: "Meals", CardsTodo: 2, CardsDoing: 1, NextCard: "A card"}
		if main {
			one.Key, p.Main = "main", "b"
		}
		h := colWindow(t, []protocol.TabInfo{one}, []protocol.ProjectInfo{p}, "p")
		wantSummary(t, h, "▰▰▱▱ 2 of 4 steps done", "◌ Sort by aisle", "✓ Add them up", "Next: Print it")
		if got := sessionText(h); strings.Contains(got, "Sort by aisle") || strings.Contains(got, "step 3") || !strings.Contains(got, "working 3m") {
			t.Errorf("main %v, the block says\n%s", main, got)
		}
		// A second session, and it's the project's own. The main agent isn't one of those building.
		building := "◌ 2 building"
		if main {
			building = "◌ 1 building"
		}
		two := protocol.TabInfo{ID: "c", Name: "Checker", Title: "Checker", ProjectID: "p", Kind: "claude", State: "working", Running: true, Since: agoAt(time.Minute)}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{one, two}, Projects: []protocol.ProjectInfo{p}, Project: "p"})
		if got := strings.Join(summaryOf(h), "\n"); strings.Contains(got, "steps done") || !strings.Contains(got, "0 of 3 done, 1 going") || !strings.Contains(got, building) {
			t.Errorf("main %v, with a second session:\n%s", main, got)
		}
	}
}

// A sentence an agent wrote says how old it is and how much has finished since.
func TestSummarySaysHowOldNowIs(t *testing.T) {
	one := protocol.TabInfo{ID: "b", Key: "main", Name: "Meals", ProjectID: "p", Kind: "claude", State: "done", Running: true, Since: agoAt(time.Hour),
		Record: &protocol.SessionRecord{Now: "testing", UpdatedAt: agoAt(2 * time.Hour)}}
	p := protocol.ProjectInfo{ID: "p", Name: "Meals", Main: "b", Finished: []protocol.Finished{{Text: "The list", At: agoAt(time.Hour)}, {Text: "The page", At: agoAt(3 * time.Hour)}}}
	h := colWindow(t, []protocol.TabInfo{one}, []protocol.ProjectInfo{p}, "p")
	if got := strings.Join(summaryOf(h), " "); !strings.Contains(got, "Now, "+workingFor(2*time.Hour)+" ago, 1 finished since: testing") {
		t.Errorf("%s", got)
	}
}

// A step under way isn't called work while the agent waits for the user, and what
// it asks is said once: by the Session block, or here while that doesn't show.
func TestSummaryOfOneAgentAsking(t *testing.T) {
	one := protocol.TabInfo{ID: "b", Name: "Builder", Title: "Builder", ProjectID: "p", Kind: "claude", State: "needs_you", NeedsYou: "Which shop?", Running: true, Record: mealPlan(agoAt(time.Minute))}
	h := colWindow(t, []protocol.TabInfo{one}, []protocol.ProjectInfo{{ID: "p", Name: "Meals"}}, "p")
	if got := strings.Join(summaryOf(h), "\n"); strings.Contains(got, "Which shop?") || !strings.Contains(got, "Step 3: Sort by aisle") {
		t.Errorf("beside the block:\n%s", got)
	}
	if got := sessionText(h); !strings.Contains(got, "Which shop?") {
		t.Errorf("the block hides the question:\n%s", got)
	}
	h.update(tea.WindowSizeMsg{Width: 130, Height: 40})
	if got := strings.Join(summaryOf(h), "\n"); !strings.Contains(got, "● Builder needs you: Which shop?") {
		t.Errorf("with no block:\n%s", got)
	}
}

// One from another day has its day alone, so that its name has the room, and a
// session that has finished is counted with those at work.
func TestSummaryFinished(t *testing.T) {
	tabs, projects := bigProject()
	projects[0].Finished = projects[0].Finished[:1]
	projects[0].Finished[0].At = agoAt(30 * time.Hour)
	tabs[4].State = "done"
	got := strings.Join(summaryOf(colWindow(t, tabs, projects, "p")), "\n")
	if !strings.Contains(got, "✓ Save a recipe · 14 Dec\n") || !strings.Contains(got, "◌ 1 building, 1 finished") {
		t.Errorf("%s", got)
	}
}

// With rows to spare there's a blank one between the parts, and never two.
func TestSummaryHasSpaceBetweenItsParts(t *testing.T) {
	tabs, projects := bigProject()
	h := colWindow(t, tabs, projects, "p")
	rows := colRows(h)
	for i, r := range rows {
		if r.spacer() && (i+1 == len(rows) || rows[i+1].spacer()) {
			t.Errorf("two blank rows together at %d", i)
		}
	}
	for _, first := range []string{"2 decisions wait", "2 building", projectHarnessName} {
		if i := slices.IndexFunc(rows, func(r listRow) bool { return strings.HasPrefix(r.Left, first) }); i < 1 || !rows[i-1].spacer() {
			t.Errorf("no blank row over %q in %q", first, colLefts(rows))
		}
	}
}

// Cards nobody has started are no measure of a project, and with nothing known
// it says so.
func TestSummaryWithNothingToSay(t *testing.T) {
	tabs, _ := bigProject()
	h := colWindow(t, tabs[:1], []protocol.ProjectInfo{{ID: "p", Name: "New", Main: "main", CardsTodo: 4}}, "p")
	if got := strings.Join(summaryOf(h), "\n"); strings.Contains(got, "of 4") {
		t.Errorf("%s", got)
	}
	tabs[0].Record = nil
	wantSummary(t, colWindow(t, tabs[:1], []protocol.ProjectInfo{{ID: "p", Name: "New", Main: "main"}}, "p"), "No plan yet")
}

// Short of room what has finished goes before what waits, the decisions go over
// the bar, and no row is wider than the list. With more sessions it stays that way.
func TestSummaryInAShortWindow(t *testing.T) {
	tabs, projects := bigProject()
	h := colWindow(t, tabs, projects, "p")
	var short bool
	for more := range 12 {
		if more > 0 {
			id := "2A" + strconv.Itoa(more)
			tabs = append(tabs, protocol.TabInfo{ID: id, Key: id, Name: id, Title: id, ProjectID: "p", Kind: "claude", State: "working", Running: true})
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p"})
		}
		h.update(tea.WindowSizeMsg{Width: 170, Height: 24})
		text := strings.Join(summaryOf(h), "\n")
		first := strings.Index(text, "decisions wait") < strings.Index(text, "▰")
		if first == strings.Contains(text, "✓") || short && !first {
			t.Errorf("with %d more sessions:\n%s", more, text)
		}
		short = first
	}
	if !short {
		t.Error("it never ran short of room")
	}
	for _, size := range [][2]int{{80, 24}, {80, 50}, {100, 24}, {100, 50}, {170, 24}, {170, 50}} {
		h.update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		h.m.Focus(BlockList)
		got := summaryOf(h)
		text := strings.Join(got, "\n")
		for _, want := range []string{"decisions wait", "Keep old plans?", "1B1 needs you"} {
			if !strings.Contains(text, want) {
				t.Errorf("%v: no %q in\n%s", size, want, text)
			}
		}
		for _, r := range got {
			if ansi.StringWidth(r) > h.m.listWidth() {
				t.Errorf("%v: %q is wider than %d", size, r, h.m.listWidth())
			}
		}
		bar, needs := strings.Index(text, "▰"), strings.Index(text, "1B1 needs")
		if short := size[1] == 24; short != (needs < bar) || short == strings.Contains(text, "✓") {
			t.Errorf("%v:\n%s", size, text)
		}
	}
}

// The project's summary is left for what will open it: the keys pass over it and
// a click does nothing.
func TestSummaryIsNoButtonYet(t *testing.T) {
	tabs, projects := bigProject()
	h := colWindow(t, tabs, projects, "p")
	was := h.m.Selection()
	x, y := cellOf(t, h, "2 building")
	h.clicked(x, y)
	if h.m.Selection() != was {
		t.Errorf("a click on it went to %+v", h.m.Selection())
	}
	if slices.ContainsFunc(colRows(h), func(r listRow) bool { return r.Summary && r.Selectable }) {
		t.Error("the keys stop on it")
	}
}

// One session's decisions are counted once: on its row, while that shows. The
// summary counts them when its row doesn't, when more than one session has some,
// and when it names what's held up.
func TestSummaryLeavesACountThatIsOnARow(t *testing.T) {
	badge := func(n int) []protocol.Decoration {
		return []protocol.Decoration{{Plugin: decisionsPlugin, Slot: "tab.badge", Text: "◆ " + strconv.Itoa(n)}}
	}
	for name, tc := range map[string]struct {
		set  func(tabs []protocol.TabInfo, projects []protocol.ProjectInfo)
		then func(h *harness)
		want string // "" for no line
	}{
		"one session's": {},
		"the main agent's": {set: func(tabs []protocol.TabInfo, _ []protocol.ProjectInfo) {
			tabs[0].Decorations, tabs[3].Decorations = badge(3), nil
		}},
		"a repo's main agent's, whose row has no count": {set: func(tabs []protocol.TabInfo, projects []protocol.ProjectInfo) {
			tabs[0].Decorations, tabs[3].Decorations = badge(3), nil
			projects[0].Home = "/src/app"
		}, want: "◆ 3 decisions wait for you"},
		"two sessions'": {set: func(tabs []protocol.TabInfo, _ []protocol.ProjectInfo) {
			tabs[2].Decorations = badge(1)
		}, want: "◆ 4 decisions wait for you"},
		"one that holds it up": {set: func(tabs []protocol.TabInfo, _ []protocol.ProjectInfo) {
			tabs[3].HeldUp = &protocol.Stuck{ID: "d", At: agoAt(time.Hour), Decision: "Keep old plans?"}
		}, want: "◆ 3 decisions wait. Holding up 1C1"},
		"its row folded away": {then: func(h *harness) { h.m.shell.list.fold(h.m, "sessions") }, want: "◆ 3 decisions wait for you"},
		"its stage folded away": {then: func(h *harness) {
			h.m.groupByStage()
			h.m.shell.list.fold(h.m, bayGroup+stage.Build)
		}, want: "◆ 3 decisions wait for you"},
		"another stage folded away": {then: func(h *harness) {
			h.m.groupByStage()
			h.m.shell.list.fold(h.m, bayGroup)
		}},
		"its row scrolled away": {then: func(h *harness) { h.update(tea.WindowSizeMsg{Width: 170, Height: 16}) }},
	} {
		t.Run(name, func(t *testing.T) {
			tabs, projects := bigProject()
			tabs[1].Decorations, tabs[1].HeldUp = nil, nil
			tabs[3].Decorations, tabs[3].Stage = badge(3), stage.Build
			if tc.set != nil {
				tc.set(tabs, projects)
			}
			h := colWindow(t, tabs, projects, "p")
			if tc.then != nil {
				tc.then(h)
			}
			got := ""
			for _, r := range summaryOf(h) {
				if strings.Contains(r, "wait") {
					got = r
				}
			}
			if got != tc.want {
				t.Errorf("it says %q, want %q", got, tc.want)
			}
		})
	}
}

// How far the one agent's plan has got says so when it's InOut's count and no
// longer kept up, in the summary and in the short block. The agent's own doesn't.
func TestAPlanInOutCountedIsMarkedOnLow(t *testing.T) {
	at := agoAt(time.Hour)
	for _, own := range []bool{false, true} {
		one := protocol.TabInfo{ID: "b", Name: "Builder", ProjectID: "p", Kind: "claude", State: "done", Running: true, Auto: &protocol.SessionRecord{PlanDone: 1, PlanTotal: 3, UpdatedAt: at}}
		if own {
			one.Record = mealPlan(at)
		}
		h := colWindow(t, []protocol.TabInfo{one}, []protocol.ProjectInfo{{ID: "p", Name: "Meals"}}, "p")
		said := func() string {
			out := summaryOf(h)
			for _, l := range shortLines(h.m.theme, h.m.factsOf(h.m.allTabs[0]), 60, false) {
				out = append(out, l.text())
			}
			return strings.Join(out, "\n")
		}
		if got := said(); strings.Contains(got, "not updated") || !strings.Contains(got, "steps done") {
			t.Errorf("own %v, on high:\n%s", own, got)
		}
		onLow(h)
		want := 2
		if own {
			want = 0
		}
		if got := said(); strings.Count(got, "not updated") != want {
			t.Errorf("own %v, on low, want %d marked:\n%s", own, want, got)
		}
	}
}
