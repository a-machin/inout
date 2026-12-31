package pane

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The answering view as a view of a tab that stays: esc and half-typed
// answers kept.

// onInOut is m with a stand-in InOut to call, as tab "dec".
func onInOut(t *testing.T, m tea.Model) (tea.Model, chan map[string]any) {
	t.Helper()
	sock, got := fakeInOut(t)
	o := m.(OverlayModel)
	o.cfg.Socket, o.cfg.Tab = sock, "dec"
	return o, got
}

// calledInOut is the one call that reached InOut, and nothing after it.
func calledInOut(t *testing.T, got chan map[string]any) map[string]any {
	t.Helper()
	select {
	case c := <-got:
		notCalled(t, got)
		return c
	case <-time.After(time.Second):
		t.Fatal("nothing reached InOut")
		return nil
	}
}

func notCalled(t *testing.T, got chan map[string]any) {
	t.Helper()
	select {
	case c := <-got:
		t.Errorf("InOut was called: %v", c)
	case <-time.After(50 * time.Millisecond):
	}
}

// twoSnap is panelSnap's d1 in tab 3 and d2, with the same options, in tab 5.
func twoSnap() Snapshot {
	s := panelSnap(impact("hard-to-undo"))
	d := s.Overlay.Groups[0].Decisions[0]
	d.ID, d.Folder, d.Title = "d2", "/f/d2", "Keep the old route?"
	s.Overlay.Waiting = 2
	s.Overlay.Groups = append(s.Overlay.Groups, OverlayGroup{Tab: Tab{ID: "t5", Number: 5, Name: "Routes"}, Session: "B", Name: "Routes", Decisions: []Decision{d}})
	return s
}

func rowOf(t *testing.T, m tea.Model, id string) string {
	t.Helper()
	for _, l := range lines(m) {
		if strings.Contains(l, " "+id+" ") {
			return l
		}
	}
	t.Fatalf("no row for %s:\n%s", id, view(m))
	return ""
}

func TestEscIsHandedBackFromTheList(t *testing.T) {
	list, _ := overlay(t, 100, overlayFixture())
	big, _ := board(t, 120, 30, boardFixture())
	var waiting tea.Model = NewOverlay(Config{})
	for name, m := range map[string]tea.Model{"list": list, "big picture": big, "no snapshot yet": waiting} {
		m, got := onInOut(t, m)
		was := m.(OverlayModel).panel
		m, quit := ovPress(t, m, "esc")
		c := calledInOut(t, got)
		if c["op"] != "esc-unused" || c["caller"] != "dec" || c["args"] != nil || quit {
			t.Errorf("%s: called %v, quit %v", name, c, quit)
		}
		if p := m.(OverlayModel).panel; (p == nil) != (was == nil) {
			t.Errorf("%s: panel %+v, was %+v", name, p, was)
		}
	}
}

func TestEscInABoxOnlyClosesTheBox(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, got := onInOut(t, m)
	m, _ = ovPress(t, m, "2", "c")
	m = typeText(t, m, "only on Fridays")
	m, _ = ovPress(t, m, "esc")
	notCalled(t, got)
	if p := m.(OverlayModel).panel; p == nil || p.Box != "" || p.Picked != 2 || len(a.got) != 0 {
		t.Fatalf("panel %+v, sent %+v", p, a.got)
	}
	again, _ := ovPress(t, m, "c")
	if v := view(again); !strings.Contains(v, "> only on Fridays█") {
		t.Errorf("text gone from the box:\n%s", v)
	}
	m, _ = ovPress(t, m, "esc")
	notCalled(t, got)
	if m.(OverlayModel).panel != nil {
		t.Fatal("esc did not return to the list")
	}
	ovPress(t, m, "esc")
	if c := calledInOut(t, got); c["op"] != "esc-unused" {
		t.Errorf("third esc called %v", c)
	}
}

// With serve gone the box isn't drawn, so esc isn't about it.
func TestEscWithServeGoneIsHandedBack(t *testing.T) {
	m, _ := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, got := onInOut(t, m)
	m, _ = ovPress(t, m, "a", "w")
	m, _ = m.Update(Disconnected{})
	m, _ = ovPress(t, m, "esc")
	if c := calledInOut(t, got); c["op"] != "esc-unused" {
		t.Errorf("called %v", c)
	}
	if p := m.(OverlayModel).panel; p == nil || p.Box != "ask" || p.Draft != "w" {
		t.Errorf("panel %+v, want the box as it was", p)
	}
}

func TestEscFromTheReasonBoxAnswersNothingAndKeepsTheReason(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("easy-to-undo")))
	m, _ = ovPress(t, m, "1", "enter")
	m = typeText(t, m, "too slow")
	m, _ = ovPress(t, m, "esc")
	if p := m.(OverlayModel).panel; p == nil || p.Box != "" || len(a.got) != 0 {
		t.Fatalf("panel %+v, sent %+v", p, a.got)
	}
	// Enter on the same option asks again, with the text.
	same, _ := ovPress(t, m, "enter")
	if v := view(same); !strings.Contains(v, "> too slow█") {
		t.Errorf("reason gone:\n%s", v)
	}
	ovPress(t, same, "enter")
	eq(t, "sent", a.got, []Action{{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 1, Reason: "too slow"}})
	// Another option is another reason.
	other, _ := ovPress(t, m, "3", "enter")
	if p := other.(OverlayModel).panel; p.Box != "reason" || p.Draft != "" {
		t.Errorf("option 3 asks with %q in %q", p.Draft, p.Box)
	}
}

func TestCtrlCDoesNotEndTheProgram(t *testing.T) {
	ctrlC := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	list, _ := overlay(t, 100, overlayFixture())
	open, _ := inPanel(t, panelSnap(impact("hard-to-undo")))
	box, _ := ovPress(t, open, "a", "w")
	for _, m := range []tea.Model{list, open, box} {
		m, cmd := m.Update(ctrlC)
		if _, quit := runCmds(m, cmd, false); quit {
			t.Error("ctrl+c quit")
		}
	}
	if d := box.(OverlayModel).panel.Draft; d != "w" {
		t.Errorf("draft %q", d)
	}
}

// Going to a tab and opening the panel ask InOut or serve, and no more: the
// float is InOut's to close.
func TestGoingSomewhereHidesNothingItself(t *testing.T) {
	m, a := overlay(t, 100, overlayFixture())
	m, got := onInOut(t, m)
	m, _ = ovPress(t, m, "o")
	c := calledInOut(t, got)
	if args, _ := c["args"].(map[string]any); c["op"] != "goto" || c["caller"] != "dec" || args["id"] != "t3" {
		t.Errorf("o called %v", c)
	}
	m, _ = ovPress(t, m, "p", "j", "j", "j", "j", "enter")
	eq(t, "sent", a.got, []Action{
		{Do: "open-strip", Tab: "t3", Folder: "/f/d112", ID: "d112"},
		{Do: "every"}, {Do: "open", Folder: "/f/d90", ID: "d90"},
	})
	notCalled(t, got)
	if v := view(m); !strings.Contains(v, "› ✦ d90") {
		t.Errorf("not still on the list:\n%s", v)
	}
}

// What went wrong stays until a key, though another action goes well.
func TestAnErrorOutlastsAnActionThatWorked(t *testing.T) {
	m, _ := overlay(t, 100, overlayFixture())
	m = ovSend(t, m, done{Err: errTest("InOut didn't answer")}, done{})
	if v := view(m); !strings.Contains(v, "InOut didn't answer") {
		t.Errorf("error gone:\n%s", v)
	}
}

type errTest string

func (e errTest) Error() string { return string(e) }

func TestAnOpenDecisionFillsTheFloat(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("word ", 60))
	s := panelSnap(impact("hard-to-undo"), func(d *Decision) { d.Scenario = long })
	for _, size := range []int{137, 84} {
		m, _ := overlay(t, size, s)
		m, _ = ovPress(t, m, "enter", "c")
		m = typeText(t, m, long)
		widest := 0
		for _, l := range lines(m) {
			widest = max(widest, DisplayWidth(l))
		}
		if widest > size || widest < size-8 {
			t.Errorf("at %d columns the decision is %d wide, want the float's width", size, widest)
		}
	}
}

// Parked decisions.

func TestBKeepsWhatIsTyped(t *testing.T) {
	m, a := overlay(t, 100, twoSnap())
	m, _ = ovPress(t, m, "enter", "1", "c")
	m = typeText(t, m, "on Fridays")
	m, _ = ovPress(t, m, "esc", "b")
	if r := strings.TrimRight(rowOf(t, m, "d1"), " "); !strings.HasSuffix(r, "draft · hard to undo") {
		t.Errorf("row %q", r)
	}
	if r := rowOf(t, m, "d2"); strings.Contains(r, "draft") {
		t.Errorf("row %q", r)
	}
	// Another one opens empty, and leaves nothing behind.
	m, _ = ovPress(t, m, "j", "enter", "c")
	if p := m.(OverlayModel).panel; p.ID != "d2" || p.Draft != "" {
		t.Fatalf("d2 opened as %+v", p)
	}
	m, _ = ovPress(t, m, "esc", "b")
	if r := rowOf(t, m, "d2"); strings.Contains(r, "draft") {
		t.Errorf("row %q with nothing typed", r)
	}
	m, _ = ovPress(t, m, "k", "enter")
	if p := m.(OverlayModel).panel; p.ID != "d1" || p.Picked != 1 {
		t.Fatalf("d1 came back as %+v", p)
	}
	m, _ = ovPress(t, m, "c")
	if v := view(m); !strings.Contains(v, "> on Fridays█") {
		t.Errorf("text gone:\n%s", v)
	}
	// Sent, it isn't a draft any more.
	m, _ = ovPress(t, m, "enter", "enter")
	eq(t, "sent", a.got, []Action{{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 1, Condition: "on Fridays"}})
	if r := rowOf(t, m, "d1"); strings.Contains(r, "draft") {
		t.Errorf("row %q after sending", r)
	}
}

func TestAParkedReasonKeepsItsTextAndStaysUnsent(t *testing.T) {
	m, a := overlay(t, 100, twoSnap())
	m, _ = ovPress(t, m, "enter", "1", "enter")
	m = typeText(t, m, "too slow")
	m, _ = ovPress(t, m, "esc", "b", "enter", "enter")
	if v := view(m); !strings.Contains(v, reasonPrompt) || !strings.Contains(v, "> too slow█") || len(a.got) != 0 {
		t.Errorf("sent %+v:\n%s", a.got, v)
	}
}

func TestAnImageAloneIsADraft(t *testing.T) {
	m, _ := overlay(t, 100, twoSnap())
	m, _ = ovPress(t, m, "enter", "a")
	m = ovSend(t, m, clipboardRead{Box: "ask", Image: "/x/a.png"})
	m, _ = ovPress(t, m, "esc", "b")
	if r := rowOf(t, m, "d1"); !strings.Contains(r, "draft") {
		t.Errorf("row %q", r)
	}
}

// The box c opens on the user's stored words isn't something typed.
func TestStoredWordsAreNotADraft(t *testing.T) {
	own := func(d *Decision) { d.State, d.Answer = "ready", &Answer{Text: "After lunch"} }
	m, _ := overlay(t, 100, panelSnap(own))
	m, _ = ovPress(t, m, "enter", "c", "esc", "b")
	if r := rowOf(t, m, "d1"); strings.Contains(r, "draft") {
		t.Errorf("row %q", r)
	}
	m, _ = ovPress(t, m, "enter", "c", "!", "esc", "b")
	if r := rowOf(t, m, "d1"); !strings.Contains(r, "draft · answered") {
		t.Errorf("row %q after a change", r)
	}
}

func TestAParkedDraftGoesWithItsDecision(t *testing.T) {
	ready := twoSnap()
	ready.Overlay.Groups[0].Decisions[0].State = "ready"
	gone := twoSnap()
	gone.Overlay.Groups = gone.Overlay.Groups[1:]
	for name, between := range map[string]Snapshot{"gone": gone, "answered elsewhere": ready} {
		m, _ := overlay(t, 100, twoSnap())
		m, _ = ovPress(t, m, "enter", "a", "w", "esc", "b")
		m = ovSend(t, m, twoSnap())
		if r := rowOf(t, m, "d1"); !strings.Contains(r, "draft") {
			t.Fatalf("%s: row %q before", name, r)
		}
		m = ovSend(t, m, between, twoSnap())
		if r := rowOf(t, m, "d1"); strings.Contains(r, "draft") {
			t.Errorf("%s: row %q", name, r)
		}
	}
}

func TestTheBigPictureSaysDraft(t *testing.T) {
	m, _ := board(t, 120, 30, boardFixture())
	m, _ = ovPress(t, m, "enter", "a", "w", "esc", "b")
	if l := leftOf(rowOf(t, m, "d201")); !strings.HasSuffix(l, "draft · Decisions revamp · 5K1") {
		t.Errorf("row %q", l)
	}
}

// A ctrl+v whose read lands after esc still goes in the box it was for, and
// never in another decision's.
func TestALatePasteLandsInItsOwnBox(t *testing.T) {
	m, _ := overlay(t, 100, twoSnap())
	m, _ = ovPress(t, m, "enter", "a", "w", "esc")
	late := clipboardRead{Box: "ask", Image: "/x/a.png", Decision: "/f/d1/d1"}
	in := ovSend(t, m, late)
	in, _ = ovPress(t, in, "a")
	if d := in.(OverlayModel).panel.Draft; d != "w[Image #1]" {
		t.Errorf("draft %q", d)
	}
	m, _ = ovPress(t, m, "b", "j", "enter", "a")
	m = ovSend(t, m, late)
	if p := m.(OverlayModel).panel; p.ID != "d2" || p.Draft != "" {
		t.Errorf("d1's image went in %+v", p)
	}
}

func TestEscThatClosedNothingStillMarksOnTheWayOut(t *testing.T) {
	m, a := overlay(t, 100, overlayFixture())
	m, _ = ovPress(t, m, "esc", "j")
	m, cmd := m.Update(tea.BlurMsg{})
	runCmds(m, cmd, false)
	if got := lookedSessions(a); len(got) != 2 {
		t.Errorf("looked %v, want at esc and again on leaving", got)
	}
}

// Conditions.

func conditionOn(t *testing.T, over ...func(*Decision)) (tea.Model, *acts) {
	t.Helper()
	m, a := inPanel(t, panelSnap(append([]func(*Decision){impact("hard-to-undo")}, over...)...))
	m, _ = ovPress(t, m, "2", "c")
	m = typeText(t, m, "on Fridays")
	m, _ = ovPress(t, m, "esc")
	return m, a
}

const onFridays = "⤷ only if on Fridays"

func TestAConditionKeptAfterEscShowsAndIsSent(t *testing.T) {
	m, a := conditionOn(t)
	if v := view(m); strings.Count(v, onFridays) != 1 || strings.Contains(v, "Only if:") {
		t.Errorf("not under its option:\n%s", v)
	}
	ovPress(t, m, "enter")
	eq(t, "sent", a.got, []Action{{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 2, Condition: "on Fridays"}})
}

func TestAConditionGoesThroughTheReasonBox(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "3", "c")
	m = typeText(t, m, "on Fridays")
	m, _ = ovPress(t, m, "enter")
	if p := m.(OverlayModel).panel; p.Box != "reason" || !strings.Contains(view(m), onFridays) {
		t.Fatalf("box %q:\n%s", p.Box, view(m))
	}
	m, _ = ovPress(t, m, "esc", "enter", "w", "enter")
	eq(t, "sent", a.got, []Action{{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 3, Condition: "on Fridays", Reason: "w"}})
}

func TestAConditionIsItsOptionsOnly(t *testing.T) {
	m, a := conditionOn(t)
	other, _ := ovPress(t, m, "1")
	if v := view(other); strings.Contains(v, "on Fridays") {
		t.Errorf("shown with another option picked:\n%s", v)
	}
	other, _ = ovPress(t, other, "c")
	if p := other.(OverlayModel).panel; p.Draft != "" {
		t.Errorf("option 1's box opened on %q", p.Draft)
	}
	other, _ = ovPress(t, other, "esc", "enter", "enter")
	eq(t, "sent", a.got, []Action{{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 1}})
	// Back on its own option it's there again.
	m, _ = ovPress(t, m, "1", "2")
	if v := view(m); !strings.Contains(v, onFridays) {
		t.Errorf("gone on coming back:\n%s", v)
	}
	m, _ = ovPress(t, m, "c")
	if v := view(m); !strings.Contains(v, "> on Fridays█") {
		t.Errorf("c didn't open it:\n%s", v)
	}
}

func TestEmptyingAConditionRemovesIt(t *testing.T) {
	stored := func(d *Decision) {
		two := 2
		d.State, d.Answer = "ready", &Answer{Option: &two, Condition: "on Fridays"}
	}
	typed, a := conditionOn(t)
	kept, b := inPanel(t, panelSnap(impact("hard-to-undo"), stored))
	for name, x := range map[string]struct {
		m tea.Model
		a *acts
	}{"typed": {typed, a}, "stored": {kept, b}} {
		m, _ := ovPress(t, x.m, "c")
		if v := view(m); !strings.Contains(v, "> on Fridays█") {
			t.Errorf("%s: c didn't open it:\n%s", name, v)
		}
		for range "on Fridays" {
			m, _ = ovPress(t, m, "backspace")
		}
		for _, k := range []string{"esc", "enter"} {
			m, _ := ovPress(t, m, k)
			if v := view(m); strings.Contains(v, "only if") {
				t.Errorf("%s: still there after %s:\n%s", name, k, v)
			}
		}
		m, _ = ovPress(t, m, "esc", "enter")
		eq(t, name+" sent", x.a.got, []Action{{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 2}})
	}
}

// What the panel shows is what enter sends, for a stored condition too.
func TestAStoredConditionIsSentAgain(t *testing.T) {
	two := 2
	m, a := inPanel(t, panelSnap(func(d *Decision) { d.State, d.Answer = "ready", &Answer{Option: &two, Condition: "on Fridays"} }))
	ovPress(t, m, "enter")
	eq(t, "sent", a.got, []Action{{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 2, Condition: "on Fridays"}})
}

// Opening the stored condition and leaving it is nothing typed.
func TestAStoredConditionIsNotADraft(t *testing.T) {
	two := 2
	m, _ := overlay(t, 100, panelSnap(func(d *Decision) { d.State, d.Answer = "ready", &Answer{Option: &two, Condition: "on Fridays"} }))
	m, _ = ovPress(t, m, "enter", "c", "esc", "b")
	if r := rowOf(t, m, "d1"); strings.Contains(r, "draft") {
		t.Errorf("row %q", r)
	}
}

// A ctrl+v that lands after another option was picked goes in the condition
// it was pressed in.
func TestALatePasteLandsInItsOwnCondition(t *testing.T) {
	m, _ := conditionOn(t)
	m, _ = ovPress(t, m, "1")
	m = ovSend(t, m, clipboardRead{Box: "condition:2", Text: " only", Decision: "/f/d1/d1"})
	if v := view(m); strings.Contains(v, "only") {
		t.Errorf("shown on option 1:\n%s", v)
	}
	m, _ = ovPress(t, m, "2")
	if v := view(m); !strings.Contains(v, onFridays+" only") {
		t.Errorf("not on option 2:\n%s", v)
	}
}

// Answers serve would refuse.

func TestAQuestionForAClosedSessionKeepsItsText(t *testing.T) {
	closed := panelSnap(impact("hard-to-undo"))
	closed.Overlay.Groups[0].Closed, closed.Overlay.Groups[0].Tab = true, Tab{}
	none := panelSnap(impact("hard-to-undo"))
	none.Overlay.Groups[0].Session, none.Overlay.Groups[0].Tab = "", Tab{}
	for name, x := range map[string]struct {
		s    Snapshot
		want string
	}{"closed": {closed, "there's no Claude to ask"}, "no session": {none, "there's no Claude to ask"}} {
		m, a := inPanel(t, x.s)
		m, _ = ovPress(t, m, "a")
		m = typeText(t, m, "why")
		m, _ = ovPress(t, m, "enter")
		if p := m.(OverlayModel).panel; p == nil || p.Box != "ask" || p.Draft != "why" || len(a.got) != 0 || !strings.Contains(view(m), x.want) {
			t.Errorf("%s: panel %+v, sent %+v\n%s", name, p, a.got, view(m))
		}
	}
}

// Serve only marks one that is still open not needed.
func TestNotNeededOnAnAnsweredDecisionSaysWhyNot(t *testing.T) {
	two := 2
	m, a := inPanel(t, panelSnap(func(d *Decision) { d.State, d.Answer = "ready", &Answer{Option: &two} }))
	if h := hintText(m); strings.Contains(h, "not needed") {
		t.Errorf("hints %q", h)
	}
	m, _ = ovPress(t, m, "x")
	if m.(OverlayModel).panel == nil || len(a.got) != 0 || !strings.Contains(view(m), "d1 is answered already") {
		t.Errorf("sent %+v\n%s", a.got, view(m))
	}
}

// A decision can go back to being checked while it's open here.
func TestAnswersWaitWhileItIsBeingChecked(t *testing.T) {
	for _, keys := range [][]string{{"2", "enter"}, {"2", "c", "w", "enter"}, {"1", "enter", "w", "enter"}, {"x", "enter"}} {
		m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
		m, _ = ovPress(t, m, keys[:len(keys)-1]...)
		m = ovSend(t, m, panelSnap(impact("hard-to-undo"), state("clarity-check")))
		m, _ = ovPress(t, m, keys[len(keys)-1])
		if p := m.(OverlayModel).panel; p == nil || len(a.got) != 0 || !strings.Contains(view(m), "is being checked") {
			t.Errorf("%v: panel %+v, sent %+v", keys, p, a.got)
		}
	}
}

func TestOpenSessionFromDecision(t *testing.T) {
	m, a := overlay(t, 100, overlayFixture())
	m, _ = ovPress(t, m, "j", "j", "enter", "o")
	if m.(OverlayModel).status == "" || len(a.got) != 0 {
		t.Fatalf("failed jump should report an error and leave no strip selection: %+v", a.got)
	}
	m, got := onInOut(t, m)
	ovPress(t, m, "o")
	calledInOut(t, got)
	eq(t, "o inside the decision", lastAct(t, a), Action{Do: "open-strip", Tab: "t5", Folder: "/f/d7", ID: "d7"})
}

func TestGlobalDecisionKeysStayInSession(t *testing.T) {
	s := twoSnap()
	group := &s.Overlay.Groups[0]
	d := group.Decisions[0]
	d.ID = "d3"
	group.Decisions = append(group.Decisions, d)
	m, _ := inPanel(t, s)
	if !strings.Contains(view(m), "◇ d1 Push the branch? │ ◇ d3") {
		t.Fatalf("tabs missing: %s", view(m))
	}
	m, _ = ovPress(t, m, "k", "j", "j", "k")
	if m.(OverlayModel).panel.Picked != 2 {
		t.Fatal("j/k did not move the pick")
	}
	m, _ = ovPress(t, m, "l", "l")
	if v := m.(OverlayModel).panel; v.ID != "d3" || v.Picked != 2 {
		t.Fatalf("wrong decision, or not on its recommendation: %+v", v)
	}
	m, _ = ovPress(t, m, "h", "t")
	if v := m.(OverlayModel).panel; v.ID != "d1" || v.Box != "ask" {
		t.Fatalf("wrong talk box: %+v", v)
	}
}

func TestGlobalDecisionCardAndStripLayout(t *testing.T) {
	s := twoSnap()
	g := &s.Overlay.Groups[0]
	g.Project = &ProjectSummary{Name: "Release"}
	g.Decisions[0].Problem = "Choose the release path"
	second := g.Decisions[0]
	second.ID, second.Title = "d3", "Where should it go?"
	g.Decisions = append(g.Decisions, second)
	m, _ := inPanel(t, s)
	om := m.(OverlayModel)
	rows := lines(m)
	summary := indexOf(rows, func(line string) bool { return strings.Contains(line, "PROJECT") })
	card := indexOf(rows, func(line string) bool { return strings.Contains(line, "Choose the release path") })
	tabs := indexOf(rows, func(line string) bool { return strings.Contains(line, "◇ d3") })
	if summary < 0 || card <= summary || tabs <= card || tabs < om.height/2 {
		t.Fatalf("expected summaries at the top and card above the bottom strip: %v", rows)
	}
	m, _ = ovPress(t, m, "m")
	om = m.(OverlayModel)
	if strings.Contains(view(m), "Choose the release path") {
		t.Fatal("m didn't hide the card")
	}
	d, g2, _ := om.panelDecision()
	a := om.answerLayout(d, g2, *om.panel, om.height-len(om.top()))
	clicked, _ := om.click(a.spans[1].from, len(om.top())+len(a.head)+a.gap+len(a.card))
	if clicked.panel == nil || clicked.panel.ID != "d3" {
		t.Fatal("click didn't select the second decision tab")
	}
}
