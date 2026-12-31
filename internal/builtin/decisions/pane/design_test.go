package pane

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The screens as designed: the session strip and the answer in
// the decisions tab are one layout.

func designStrip(t *testing.T) Snapshot {
	t.Helper()
	push := mk(func(d *Decision) {
		d.ID, d.Number, d.Folder, d.Kind, d.Impact, d.Waiting = "d16", 16, "/f", "go-ahead", "leaves-machine", "blocked"
		d.Title, d.Short = "Push the text box work to main", "Push to main"
		d.Scenario = "6 commits on taller-box pass make test."
		d.Options = []Option{{ID: 1, Label: "Yes, push", Run: "git push origin taller-box:main"}, {ID: 2, Label: "No, keep it on the branch"}}
		d.Recommendation = &Recommendation{Option: 1, Reason: "tests pass"}
		d.Thread = nil
	})
	draft := mk(func(d *Decision) {
		d.ID, d.Number, d.Folder, d.Kind, d.Impact, d.Waiting = "d17", 17, "/f", "choice", "changes-outcome", "carrying-on"
		d.Title, d.Short, d.Group = "Where a half-typed answer is kept", "Half-typed answer", "Text box"
		d.Scenario = "You type half an answer and the program restarts."
		d.Problem = "A half-typed answer is lost."
		d.Options = []Option{
			{ID: 1, Label: "In memory, as today", Changes: "nothing to build"},
			{ID: 2, Label: "On disk", Changes: "Drafts are written beside it.", Pros: []string{"survives restarts"}, Cons: []string{"one more file"}},
		}
		d.Recommendation = &Recommendation{Option: 2, Reason: "the draft outlives the program."}
		d.CreatedAt = timeNow().Add(-6 * time.Minute).Format(time.RFC3339)
		d.Sources = []Source{{Label: "pane/overlay.go:63"}}
		d.Thread = []ThreadEntry{{Who: "person", Text: "why not memory?"}}
	})
	return Snapshot{Tab: Tab{ID: "t2"}, Session: push.Session, Decisions: []Decision{draft, push}}
}

func wantInOrder(t *testing.T, v string, parts ...string) {
	t.Helper()
	at := 0
	for _, p := range parts {
		i := strings.Index(v[at:], p)
		if i < 0 {
			t.Fatalf("missing %q (in this order) in:\n%s", p, v)
		}
		at += i + len(p)
	}
}

func TestStripMatchesTheGoAheadDesign(t *testing.T) {
	m, _ := stripModel(t, designStrip(t))
	m = resize(m, 120, 20)
	v := view(m)
	wantInOrder(t, v,
		"◆ d16 Push to main waits │ ◇ d17 Half-typed answer",
		"Push the text box work to main   leaves machine · Claude is waiting on this",
		"  6 commits on taller-box",
		"› 1 Yes, push  Suggested",
		"     runs: git push origin taller-box:main",
		"     Why: tests pass",
		"  2 No, keep it on the branch",
		" Your own answer  c    Talk it through with Claude  t ")
	for _, no := range []string{"Something else", "Scenario:", "Group:", "[d16"} {
		if strings.Contains(v, no) {
			t.Errorf("go-ahead shows %q:\n%s", no, v)
		}
	}
}

func TestStripMatchesTheChoiceDesign(t *testing.T) {
	m, _ := stripModel(t, designStrip(t))
	m = resize(m, 120, 30)
	m = press(t, m, "l") // the card shows on its own: there is room
	v := view(m)
	wantInOrder(t, v,
		"CHOICE", "Where a half-typed answer is kept",
		"A half-typed answer is lost.", "changes outcome", "◇ Claude carries on with 2",
		"You type half an answer", "Text box · asked", "Sources", "pane/overlay.go:63",
		"problem and details",
		"◇ d17 Half-typed answer",
		"Where a half-typed answer is kept   pick one · enter sends",
		"  1 In memory, as today",
		"     nothing to build",
		"› 2 On disk  Suggested",
		"     Drafts are written beside it.",
		"     + survives restarts",
		"     - one more file",
		"     Why: the draft outlives the program.",
		"  3 Something else   type your own answer",
		" Send 2  ⏎    Talk it through with Claude  t  · 1 message")
	m = press(t, m, "m")
	if v = view(m); strings.Contains(v, "problem and details") {
		t.Errorf("m left the card:\n%s", v)
	}
}

// The idle strip is one row, and it is the tabs.
func TestIdleStripIsTheTabRow(t *testing.T) {
	m, _ := stripModel(t, designStrip(t))
	m = resize(m, 120, 1)
	if v := view(m); !strings.HasPrefix(v, "◆ d16 Push to main waits") || strings.Contains(v, "\n") {
		t.Errorf("idle strip:\n%s", v)
	}
}

func TestStripSaysItsKeys(t *testing.T) {
	m, _ := stripModel(t, designStrip(t))
	want := "1-2 pick · t talk · h/l other decisions · x not needed · D all decisions · esc back to Claude"
	if got := hintLine(m.(Model).stripHints(), 200).Text(); got != want {
		t.Errorf("hints %q, want %q", got, want)
	}
	m = press(t, m, "l")
	want = "j/k options · ⏎ send · t talk · tab less · m show details · h/l other decisions · D all decisions · esc back to Claude"
	if got := hintLine(m.(Model).stripHints(), 200).Text(); got != want {
		t.Errorf("hints %q, want %q", got, want)
	}
}

func TestTheTabsAnswerViewMatchesTheDesign(t *testing.T) {
	st := designStrip(t)
	g := OverlayGroup{
		Tab: Tab{ID: "t2", Number: 4, Name: "Text box", Key: "5K1"}, Session: "s", Name: "Text box",
		Project: &ProjectSummary{Name: "Decisions revamp", Harness: "Harness: esc back.", Working: 3, NeedsYou: 1, Waiting: 2},
		Summary: "Building the answer box.", Now: "getting it on main", State: "working", PlanDone: 4, PlanTotal: 5,
		Decisions: []Decision{st.Decisions[1], st.Decisions[0]},
	}
	m, _ := overlay(t, 150, Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{g}, Here: "t2"}})
	m = resize(m, 150, 45)
	m, _ = ovPress(t, m, "down", "enter")
	v := view(m)
	wantInOrder(t, v,
		"PROJECT", "SESSION", "tab 4",
		"Decisions revamp", "5K1 Text box",
		"Harness: esc back.", "◌ working",
		"◌3 ●1 ◆2", "Building the answer box.",
		"Now: getting it on main   Plan ▰▰▰▰▱ 4 of 5",
		"CHOICE", "problem and details",
		"◆ d16 Push to main waits │ ◇ d17 Half-typed answer",
		"Where a half-typed answer is kept   pick one · enter sends",
		"› 2 On disk  Suggested",
		"  3 Something else   type your own answer",
		" Send 2  ⏎    Talk it through with Claude  t  · 1 message")
	om := m.(OverlayModel)
	if got := om.crumb(); got != "Global › Decisions › 5K1 Text box › d17" {
		t.Errorf("crumb %q", got)
	}
	want := "j/k options · 1-3 pick · ⏎ send · t talk · m hide details · h/l other decisions in 5K1 · o go to the session · esc back to the list"
	if got := hintLine(om.Hints(), 200).Text(); got != want {
		t.Errorf("hints %q, want %q", got, want)
	}
}

func resize(m tea.Model, w, h int) tea.Model {
	m, cmd := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	run(cmd)
	return m
}

// Every row fits, whatever the width.
func TestAQuestionNeverDrawsWiderThanItsWidth(t *testing.T) {
	for _, d := range designStrip(t).Decisions {
		d.Thread = []ThreadEntry{{Who: "person", Text: strings.Repeat("why ", 40)}}
		d.Title = strings.Repeat("部署 ", 30)
		for _, w := range []int{12, 30, 60, 100, 200} {
			v := openPanel(d)
			v.Expanded = true
			for _, l := range append(questionLines(d, v, w), cardBox(d, w, 30, false, true)...) {
				if DisplayWidth(l.Text()) > w {
					t.Errorf("%s at %d: %q", d.ID, w, l.Text())
				}
			}
		}
	}
}

// What the user has already said on a decision, and a question still waiting.
func TestAQuestionShowsWhatIsAlreadySaid(t *testing.T) {
	d := designStrip(t).Decisions[0]
	two := 2
	d.State, d.Answer = "ready", &Answer{Option: &two, Condition: "on Fridays"}
	d.Thread = []ThreadEntry{{Who: "person", Text: "why?", At: "2026-12-22T10:00:00Z"}}
	text := func(d Decision) string {
		var out []string
		for _, l := range questionLines(d, openPanel(d), 100) {
			out = append(out, l.Text())
		}
		return strings.Join(out, "\n")
	}
	wantInOrder(t, text(d), "› 2 On disk", "✓ your answer", "⤷ only if on Fridays", "You: why?")
	d.Answer = &Answer{Text: "neither"}
	wantInOrder(t, text(d), "3 Something else", "✓ your answer", "neither")
}

// The list pads ids to one width, leaves titles whole when there's room and
// lines the state up after the longest of them.
func TestTheListLinesUpAfterTheLongestTitle(t *testing.T) {
	a := od("d9", "Which error shape the API returns", impact("changes-outcome"), func(d *Decision) { d.Waiting = "blocked" })
	b := od("d10", "Whether the old endpoint stays for one more release, or goes", impact("easy-to-undo"))
	m, _ := overlay(t, 120, Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{
		{Tab: Tab{ID: "t6", Number: 6, Key: "ADR-7"}, Session: "A", Name: "Orders pages", Decisions: []Decision{a, b}},
	}}})
	v := view(m)
	wantInOrder(t, v, "ADR-7 Orders pages", "◆ d9  Which error shape the API returns", "◇ d10 Whether the old endpoint stays for one more release, or goes  easy to undo")
	at := func(line, mark string) int {
		for _, l := range strings.Split(v, "\n") {
			if i := strings.Index(l, mark); i >= 0 && strings.Contains(l, line) {
				return DisplayWidth(l[:i])
			}
		}
		t.Fatalf("no %q on %q:\n%s", mark, line, v)
		return 0
	}
	if x, y := at("d9 ", "waits"), at("d10", "easy to undo"); x != y {
		t.Errorf("states at %d and %d:\n%s", x, y, v)
	}
}

// InOut gives a tab the float's title and bottom bar to itself only when it
// sends a title, so the lists send one too.
func TestTheListsTitleTheFloat(t *testing.T) {
	r := waitingOn(t, 137, 40, twoSnap())
	crumb, aside := r.tab().title()
	eq(t, "crumb", crumb, "Global › Decisions")
	eq(t, "aside", aside, "grouped by session")
}

// A project's harness tab is named "main …": the list says which, not that.
func TestTheHarnessHeadingDropsItsKey(t *testing.T) {
	g := OverlayGroup{Tab: Tab{ID: "t6", Key: "main"}, Name: "main ADR-7 Orders pages"}
	eq(t, "label", groupLabel(g), "ADR-7 Orders pages")
}
