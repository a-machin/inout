package pane

import (
	"errors"
	"github.com/charmbracelet/x/ansi"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// stripModel is the pane run as the strip under a session's terminal, with the user
// in it.
func stripModel(t *testing.T, s Snapshot) (tea.Model, *acts) {
	t.Helper()
	a := &acts{}
	m := tea.Model(New(Config{Act: a.act, Theme: Theme{}, Strip: true}))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 12})
	m, cmd := m.Update(s)
	run(cmd)
	return stripStep(m, tea.FocusMsg{}), a
}

// run does what cmd asks, batches included.
func run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			run(c)
		}
	}
}

func lastOf(a *acts, do string) (Action, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := len(a.got) - 1; i >= 0; i-- {
		if a.got[i].Do == do {
			return a.got[i], true
		}
	}
	return Action{}, false
}

// The strip asks for as many rows as it has to show while a decision waits,
// none when nothing does, and gives the keys back on esc rather than
// unfocusing a float.
func TestStripAsksForRowsAndLeavesOnEsc(t *testing.T) {
	m, a := stripModel(t, snapshot())
	size, ok := lastOf(a, "dock-size")
	if !ok || size.Rows < 2 {
		t.Fatalf("size action %+v (sent %v), want rows for what waits", size, ok)
	}
	m, cmd := m.Update(Snapshot{Tab: Tab{ID: "t2"}})
	run(cmd)
	if size, _ = lastOf(a, "dock-size"); size.Rows != 0 {
		t.Errorf("with nothing waiting the strip asks for %d rows, want 0", size.Rows)
	}
	press(t, m, "esc")
	if _, ok := lastOf(a, "dock-leave"); !ok {
		t.Error("esc didn't hand the keys back with dock-leave")
	}
	if _, ok := lastOf(a, "unfocus"); ok {
		t.Error("esc unfocused a float from the strip")
	}
}

// A half-typed question is kept on disk beside the decision, so a pane that
// starts again (the plugin restarting) has it back, and sending removes it.
func TestDraftsSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	d := mk(func(d *Decision) { d.Folder = dir })
	snap := Snapshot{Tab: Tab{ID: "t2"}, Decisions: []Decision{d}}
	m := New(Config{Act: (&acts{}).act}).setDraft(askKey(d), "why the second one?", nil)
	if _, err := os.Stat(filepath.Join(dir, d.ID+".draft.json")); err != nil {
		t.Fatalf("no draft file beside the decision: %v", err)
	}
	m2 := New(Config{Act: (&acts{}).act})
	next, _ := m2.Update(snap)
	if got := next.(Model).drafts[askKey(d)]; got != "why the second one?" {
		t.Errorf("after a restart the draft is %q", got)
	}
	m = m.setDraft(askKey(d), "", nil)
	if _, err := os.Stat(filepath.Join(dir, d.ID+".draft.json")); err == nil {
		t.Error("the draft file stayed after the box was emptied")
	}
}

// The strip is one row of tabs, a blocked decision first and marked "waits",
// with the open one's screen under it. l and h move between them.
func TestStripTabRow(t *testing.T) {
	snap := snapshot()
	counter = 100
	snap.Decisions = []Decision{
		mk(func(d *Decision) { d.Title = "Which column"; d.Folder = "/f" }),
		mk(func(d *Decision) { d.Title = "Drop the table"; d.Waiting = "blocked"; d.Folder = "/f" }),
	}
	m, _ := stripModel(t, snap)
	v := view(m)
	first := strings.SplitN(v, "\n", 2)[0]
	if !strings.Contains(first, "Drop the table") || !strings.Contains(first, "waits") || strings.Index(first, "Drop the table") > strings.Index(first, "Which column") {
		t.Fatalf("tab row %q: want the blocked decision first, marked waits", first)
	}
	if !strings.Contains(v, "Drop the table") || strings.Count(v, "Which column") != 1 {
		t.Errorf("the screen under the tabs isn't the first decision's:\n%s", v)
	}
	m = press(t, m, "l")
	if v = view(m); strings.Count(v, "Which column") < 2 {
		t.Errorf("l didn't open the second decision:\n%s", v)
	}
	m = press(t, m, "h")
	if v = view(m); strings.Count(v, "Which column") != 1 {
		t.Errorf("h didn't go back:\n%s", v)
	}
}

// The card over the tabs has the open decision's problem and details; m
// hides it and shows it again, and a long scenario is cut.
func TestStripDetailsCard(t *testing.T) {
	snap := snapshot()
	counter = 200
	snap.Decisions = []Decision{mk(func(d *Decision) {
		d.Folder = "/f"
		d.Title = "Which column"
		d.Problem = "two columns hold the date"
		d.Scenario = strings.Repeat("a long walk through ", 40) + "and the end"
		d.Impact = "changes-outcome"
		d.Waiting = "blocked"
		d.Sources = []Source{{Label: "schema", Path: "db/schema.sql"}}
	})}
	m, _ := stripModel(t, snap)
	m = resize(m, 100, 30)
	if v := view(m); strings.Count(v, "and the end") != 1 || strings.Contains(v, "expand") {
		t.Errorf("not in full, once:\n%s", v)
	}
	m = press(t, m, "tab")
	v := view(m)
	for _, want := range []string{"CHOICE", "two columns hold the date", "a long walk", "to expand", "changes outcome", "Claude is waiting", "schema"} {
		if !strings.Contains(v, want) {
			t.Errorf("the card lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "and the end") {
		t.Errorf("the scenario wasn't cut:\n%s", v)
	}
	m = press(t, m, "m")
	if v = view(m); strings.Contains(v, "two columns") || strings.Contains(v, "problem and details") {
		t.Errorf("m left the card:\n%s", v)
	}
	m = press(t, m, "m")
	if v = view(m); !strings.Contains(v, "two columns") {
		t.Error("m again didn't bring the card back")
	}
}

func TestStripSelectsRequestedDecisionInTabOrder(t *testing.T) {
	s := snapshot()
	d := od("d1", "Which column")
	other := d
	other.Folder, other.Title, other.Waiting = "/other", "Drop table", "blocked"
	s.Decisions = []Decision{d, other}
	m, a := stripModel(t, s)
	if initial, _ := lastOf(a, "dock-size"); initial.Focus {
		t.Fatal("ordinary refresh took the keys")
	}
	s.View = "decision:" + d.Folder + "/" + d.ID
	m, cmd := m.Update(s)
	run(cmd)
	got := m.(Model)
	if size, _ := lastOf(a, "dock-size"); !size.Focus || size.Tab != s.Tab.ID || size.Rows < 2 {
		t.Fatalf("selected decision did not ask for focus: %+v", size)
	}
	a.got = nil
	m = stripStep(m, s)
	if size, _ := lastOf(a, "dock-size"); !size.Focus {
		t.Fatal("an equal-height jump did not ask for focus")
	}
	a.got = nil
	s.View = ""
	m = stripStep(m, s)
	if size, _ := lastOf(a, "dock-size"); size.Focus {
		t.Fatal("later refresh took the keys back")
	}
	if got.stripAt != 1 || !sameDecision(got.dv.dec, d) {
		t.Fatalf("tab %d shows %s/%s, want the second tab %s/%s", got.stripAt, got.dv.dec.Folder, got.dv.dec.ID, d.Folder, d.ID)
	}
	m = press(t, m, "h")
	if !sameDecision(m.(Model).dv.dec, other) {
		t.Fatal("h did not return to the blocked decision")
	}
}

func stripStep(m tea.Model, msg tea.Msg) tea.Model {
	next, cmd := m.Update(msg)
	run(cmd)
	return next
}

func TestStripNavigationTalkAndMouse(t *testing.T) {
	s := snapshot()
	s.Decisions = s.Decisions[:1]
	d := &s.Decisions[0]
	d.Session, d.Folder, d.Impact = s.Session, t.TempDir(), "hard-to-undo"
	d.Options[0].Changes = "Changes the root"
	d.Options[1].Pros = []string{"Quicker runs"}
	m, a := stripModel(t, s)
	if m.(Model).dv.highlight != openingOption(*d) || openingOption(*d) == 0 {
		t.Fatal("Claude's recommendation isn't selected")
	}
	m = stripStep(m, tea.WindowSizeMsg{Width: 80, Height: 40})
	m = press(t, m, "1", "j")
	if v := view(m); !strings.Contains(v, "+ Quicker runs") {
		t.Fatal(v)
	}
	m = press(t, m, "k")
	if v := view(m); !strings.Contains(v, "Quicker runs") || !strings.Contains(v, "› 1 Project root") {
		t.Fatal(v)
	}
	m = press(t, m, "t", "h", "m", "esc")
	if _, ok := lastOf(a, "dock-leave"); ok {
		t.Fatal("esc in talk left the strip")
	}
	m = press(t, m, "t")
	if !strings.Contains(view(m), "hm") {
		t.Fatal("lost question on esc")
	}
	m = stripStep(m, key("enter"))
	if act, ok := lastOf(a, "ask"); !ok || act.Text != "hm" || act.Session != s.Session {
		t.Fatalf("ask %+v", act)
	}
	m = stripStep(m, tea.WindowSizeMsg{Width: 55, Height: 7})
	if m.View().MouseMode != tea.MouseModeAllMotion {
		t.Fatal("mouse disabled")
	}
	y := indexOf(strings.Split(view(m), "\n"), func(l string) bool { return strings.Contains(l, "Vitest") })
	if y < 0 {
		t.Fatal(view(m))
	}
	m = stripStep(m, tea.MouseClickMsg{X: 6, Y: y, Button: tea.MouseLeft})
	if m.(Model).dv.highlight != 2 {
		t.Fatal("click didn't select")
	}
	m = stripStep(m, key("2"))
	if _, ok := lastOf(a, "strip-answer"); ok {
		t.Fatal("number or click sent the answer")
	}
	m = stripStep(m, tea.WindowSizeMsg{Width: 40, Height: 1})
	if got := view(m); strings.Contains(got, "\n") || !strings.Contains(got, d.Title) {
		t.Fatalf("collapsed header %q", got)
	}
}

func TestStripCallsStayInThisSession(t *testing.T) {
	s := snapshot()
	s.Decisions = nil
	s.Calls = []Call{{Decision: Decision{Session: s.Session, ID: "d4", Title: "Local call"}}, {Decision: Decision{Session: "other", ID: "d5", Title: "Another session"}}}
	m, a := stripModel(t, s)
	m = press(t, m, "C")
	if v := view(m); !strings.Contains(v, "Claude's calls 1") || !strings.Contains(v, "Local call") || strings.Contains(v, "Another session") {
		t.Fatal(v)
	}
	if size, _ := lastOf(a, "dock-size"); size.Rows < 2 {
		t.Fatalf("calls-only rows %d", size.Rows)
	}
	s.Calls = s.Calls[1:]
	stripStep(m, s)
	if size, _ := lastOf(a, "dock-size"); size.Rows != 1 {
		t.Fatalf("unrelated calls left %d rows, want the one line", size.Rows)
	}
}

func TestStripReturnsToUnfinishedSession(t *testing.T) {
	s := snapshot()
	s.Decisions = s.Decisions[:2]
	for i := range s.Decisions {
		s.Decisions[i].Session = s.Session
		s.Decisions[i].Folder = t.TempDir()
	}
	m, a := stripModel(t, s)
	m = stripStep(m, key("m"))
	m = stripStep(m, key("enter"))
	s.Decisions[0].State = "ready"
	m = stripStep(m, s)
	other := Snapshot{Tab: Tab{ID: "t9"}, Session: "s9", Decisions: []Decision{mk()}}
	m = stripStep(m, other)
	if m.(Model).stripCardLines() != nil {
		t.Fatal("settings or choices crossed sessions")
	}
	m = stripStep(m, s)
	if m.(Model).stripCardLines() == nil {
		t.Fatal("card folded again")
	}
	stripStep(m, key("enter"))
	if act, ok := lastOf(a, "strip-answer"); !ok || act.ID != s.Decisions[1].ID {
		t.Fatalf("answered %+v, want the one still waiting", act)
	}
}

// Until serve has said what waits, the strip has nothing to ask for: asking
// then only fails, and the failure was still there when the user first opened it.
func TestStripAsksForNothingBeforeServeAnswers(t *testing.T) {
	a := &acts{}
	down := true
	m := tea.Model(New(Config{Theme: Theme{}, Strip: true, Act: func(x Action) error {
		if down {
			return errors.New("decisions serve isn't running")
		}
		return a.act(x)
	}}))
	step := func(msg tea.Msg) {
		next, cmd := m.Update(msg)
		m = next
		if cmd == nil {
			return
		}
		var told func(tea.Msg)
		told = func(msg tea.Msg) {
			switch msg := msg.(type) {
			case tea.BatchMsg:
				for _, c := range msg {
					if c != nil {
						told(c())
					}
				}
			case done:
				m, _ = m.Update(msg)
			}
		}
		told(cmd())
	}
	step(Disconnected{})
	step(tea.WindowSizeMsg{Width: 100, Height: 12})
	down = false
	step(snapshot())
	if v := ansi.Strip(m.View().Content); strings.Contains(v, "isn't running") {
		t.Errorf("serve answers, and the strip still says it doesn't:\n%s", v)
	}
	// serve going and coming back is the same, and the rows are asked for
	// again: InOut may have started again too.
	down = true
	step(Disconnected{})
	down = false
	a.mu.Lock()
	a.got = nil
	a.mu.Unlock()
	step(snapshot())
	if v := ansi.Strip(m.View().Content); strings.Contains(v, "isn't running") {
		t.Errorf("after serve came back:\n%s", v)
	}
	if size, ok := lastOf(a, "dock-size"); !ok || size.Rows < 2 {
		t.Errorf("after serve came back it asked for %+v (sent %v)", size, ok)
	}
}
