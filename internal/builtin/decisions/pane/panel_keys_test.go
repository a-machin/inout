package pane

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// panelSnap is an overlay snapshot with d1 alone in tab 3's session, d1
// having two options with option 2 recommended, changed by over.
func panelSnap(over ...func(*Decision)) Snapshot {
	d := od("d1", "Push the branch?", func(d *Decision) {
		d.Options = []Option{{ID: 1, Label: "Push now"}, {ID: 2, Label: "Wait"}, {ID: 3, Label: "Push to a fork"}}
		d.Recommendation = &Recommendation{Option: 2, Reason: "the review is clean"}
	})
	for _, f := range over {
		f(&d)
	}
	return Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{
		{Tab: Tab{ID: "t3", Number: 3, Name: "Overlay"}, Session: "A", Name: "Overlay", Decisions: []Decision{d}},
	}}}
}

// noPick is a decision Claude recommended nothing on.
func noPick(d *Decision) { d.Recommendation = nil }

// inPanel is an overlay on s with enter pressed on its first row.
func inPanel(t *testing.T, s Snapshot) (tea.Model, *acts) {
	t.Helper()
	m, a := overlay(t, 100, s)
	m, _ = ovPress(t, m, "enter")
	if m.(OverlayModel).panel == nil {
		t.Fatalf("enter didn't open the panel:\n%s", view(m))
	}
	return m, a
}

// typeText presses each character of s.
func typeText(t *testing.T, m tea.Model, s string) tea.Model {
	t.Helper()
	for _, r := range s {
		m, _ = ovPress(t, m, string(r))
	}
	return m
}

func lastAct(t *testing.T, a *acts) Action {
	t.Helper()
	if len(a.got) == 0 {
		t.Fatal("no action sent")
	}
	return a.got[len(a.got)-1]
}

func TestEnterOpensThePanel(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	v := view(m)
	if !strings.Contains(v, "Push the branch?") {
		t.Errorf("no title:\n%s", v)
	}
	if len(a.got) != 0 {
		t.Errorf("enter sent %+v", a.got)
	}
}

func TestPanelEnterSendsThePick(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("easy-to-undo")))
	m, quit := ovPress(t, m, "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 2}); len(a.got) != 1 || !reflect.DeepEqual(a.got[0], want) {
		t.Errorf("sent %+v, want %+v", a.got, want)
	}
	if quit || m.(OverlayModel).panel != nil {
		t.Errorf("not back on the list (quit %v):\n%s", quit, view(m))
	}
}

func TestPanelEnterWithNothingPicked(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo"), func(d *Decision) { d.Recommendation = nil }))
	m, _ = ovPress(t, m, "enter")
	if len(a.got) != 0 {
		t.Errorf("sent %+v with nothing picked", a.got)
	}
	if v := view(m); !strings.Contains(v, "Pick an option with 1-9 first.") {
		t.Errorf("no status:\n%s", v)
	}
	m, _ = ovPress(t, m, "9") // beyond the options: ignored
	if p := m.(OverlayModel).panel.Picked; p != 0 {
		t.Errorf("9 picked %d", p)
	}
	_, _ = ovPress(t, m, "3", "enter", "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 3}); !reflect.DeepEqual(lastAct(t, a), want) {
		t.Errorf("sent %+v, want %+v", lastAct(t, a), want)
	}
}

func TestPanelConditionSends(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "1", "c")
	m = typeText(t, m, "only on Fridays")
	if v := view(m); !strings.Contains(v, "> only on Fridays█") {
		t.Errorf("box not drawn:\n%s", v)
	}
	m, _ = ovPress(t, m, "enter", "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 1, Condition: "only on Fridays"}); !reflect.DeepEqual(lastAct(t, a), want) {
		t.Errorf("sent %+v, want %+v", lastAct(t, a), want)
	}
	if m.(OverlayModel).panel != nil {
		t.Error("still in the panel after sending")
	}
}

func TestPanelOwnAnswerWhenNothingPicked(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo"), noPick))
	m, _ = ovPress(t, m, "c")
	if b := m.(OverlayModel).panel.Box; b != "answer" {
		t.Fatalf("box %q, want answer", b)
	}
	m = typeText(t, m, "neither, rebase first")
	_, _ = ovPress(t, m, "enter", "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Text: "neither, rebase first"}); !reflect.DeepEqual(lastAct(t, a), want) {
		t.Errorf("sent %+v, want %+v", lastAct(t, a), want)
	}
}

func TestPanelQuestionKindEnterOpensTheAnswerBox(t *testing.T) {
	m, a := inPanel(t, panelSnap(func(d *Decision) { d.Kind, d.Options, d.Recommendation = "question", nil, nil }))
	m, _ = ovPress(t, m, "enter")
	if b := m.(OverlayModel).panel.Box; b != "answer" {
		t.Fatalf("box %q, want answer", b)
	}
	m = typeText(t, m, "the staging bucket")
	_, _ = ovPress(t, m, "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Text: "the staging bucket"}); !reflect.DeepEqual(lastAct(t, a), want) {
		t.Errorf("sent %+v, want %+v", lastAct(t, a), want)
	}
}

func TestPanelBlankBoxSendsNothing(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "c", " ", "enter", "a", "enter")
	if len(a.got) != 0 {
		t.Errorf("sent %+v from blank boxes", a.got)
	}
	if m.(OverlayModel).panel == nil {
		t.Error("left the panel")
	}
}

func TestPanelAskStaysOpen(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "a")
	m = typeText(t, m, "why?")
	m, _ = ovPress(t, m, "enter")
	if want := (Action{Do: "ask", Folder: "/f/d1", ID: "d1", Text: "why?"}); !reflect.DeepEqual(lastAct(t, a), want) {
		t.Errorf("sent %+v, want %+v", lastAct(t, a), want)
	}
	p := m.(OverlayModel).panel
	if p == nil || p.Box != "" || p.Draft != "" {
		t.Errorf("panel after ask: %+v", p)
	}
	if v := view(m); !strings.Contains(v, "Push the branch?") {
		t.Errorf("panel not shown:\n%s", v)
	}
}

func TestPanelXWithdraws(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "x")
	if len(a.got) != 0 || !strings.Contains(view(m), withdrawPrompt) {
		t.Fatalf("x sent %+v without asking why\n%s", a.got, view(m))
	}
	kept, _ := ovPress(t, m, "n", "esc")
	if p := kept.(OverlayModel).panel; p == nil || p.Box != "" || len(a.got) != 0 || kept.(OverlayModel).drafts["withdraw"] != "" {
		t.Errorf("esc: %+v, sent %+v", p, a.got)
	}
	m, _ = ovPress(t, m, "enter")
	if want := (Action{Do: "withdraw", Folder: "/f/d1", ID: "d1"}); !reflect.DeepEqual(lastAct(t, a), want) {
		t.Errorf("sent %+v, want %+v", lastAct(t, a), want)
	}
	if m.(OverlayModel).panel != nil {
		t.Error("still in the panel")
	}
}

func TestPanelPOpensThisDecisionInThePane(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "2", "p")
	eq(t, "sent", a.got, []Action{{Do: "open", Folder: "/f/d1", ID: "d1"}})
	if p := m.(OverlayModel).panel; p == nil || p.Picked != 2 {
		t.Errorf("panel %+v, want it still open with 2 picked", p)
	}
}

func TestPanelPKeepsThePanelWhenTheOpenFails(t *testing.T) {
	m, _ := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "2")
	o := m.(OverlayModel)
	o.cfg.Act = func(a Action) error { return fmt.Errorf("serve went away") }
	m, quit := ovPress(t, o, "p")
	p := m.(OverlayModel).panel
	if quit || p == nil || p.Picked != 2 {
		t.Errorf("p failing: quit %v, panel %+v", quit, p)
	}
	if v := view(m); !strings.Contains(v, "serve went away") {
		t.Errorf("no error shown:\n%s", v)
	}
}

func TestPanelPInABoxTypes(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "1", "c")
	n := len(a.got)
	m, _ = ovPress(t, m, "p")
	if p := m.(OverlayModel).panel; p == nil || !strings.HasSuffix(p.Draft, "p") || len(a.got) != n {
		t.Errorf("p in a box: panel %+v, sent %+v", p, a.got[n:])
	}
}

func TestPanelBGoesToTheList(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "1", "c", "b")
	if p := m.(OverlayModel).panel; p == nil || p.Draft != "b" {
		t.Errorf("b in a box: panel %+v, want b typed", p)
	}
	m, a = inPanel(t, panelSnap(impact("hard-to-undo")))
	m, quit := ovPress(t, m, "b")
	if quit || m.(OverlayModel).panel != nil || len(a.got) != 0 {
		t.Errorf("b: quit %v, panel %+v, sent %+v", quit, m.(OverlayModel).panel, a.got)
	}
	if v := view(m); !strings.Contains(v, "› ◇ d1") {
		t.Errorf("not the list:\n%s", v)
	}
}

func TestPanelEmptyEnterClosesTheBox(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "1", "c", "enter")
	p := m.(OverlayModel).panel
	if p == nil || p.Box != "" || len(a.got) != 0 {
		t.Errorf("empty enter: panel %+v, sent %+v", p, a.got)
	}
}

func TestPanelIgnoresListKeys(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, quit := ovPress(t, m, "s", "o", "g", "j", "k")
	if quit || len(a.got) != 0 || m.(OverlayModel).panel == nil {
		t.Errorf("list keys in the panel: quit %v, sent %+v", quit, a.got)
	}
	if v := view(m); strings.Contains(v, "The dashboard isn't here yet.") {
		t.Errorf("g acted:\n%s", v)
	}
	_, _ = ovPress(t, m, "u")
	if lastAct(t, a).Do != "undo" {
		t.Errorf("u sent %+v", lastAct(t, a))
	}
}

// tall is a decision with nine options of four lines each, more than two
// pages at 20 rows.
func tall(d *Decision) {
	d.Options = nil
	for i := 1; i <= 9; i++ {
		d.Options = append(d.Options, Option{ID: i, Label: fmt.Sprintf("Option %d", i), Changes: fmt.Sprintf("What %d changes", i),
			Pros: []string{"quick"}, Cons: []string{"noisy"}})
	}
	d.Recommendation = nil
}

func TestPanelScrolls(t *testing.T) {
	s := panelSnap(impact("hard-to-undo"), tall)
	m, _ := overlay(t, 60, s)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	m, _ = ovPress(t, m, "enter", "tab")
	om := m.(OverlayModel)
	if om.panel == nil {
		t.Fatalf("enter didn't open the panel:\n%s", view(m))
	}
	d := s.Overlay.Groups[0].Decisions[0]
	body, room := om.panelBody(*om.panel)
	if len(body) < room+5 {
		t.Fatalf("fixture needs a longer answer, got %d lines in %d", len(body), room)
	}
	a := om.answerLayout(d, s.Overlay.Groups[0], *om.panel, om.height-len(om.top()))
	offset := len(a.head) + len(a.card) + a.gap + 1 + len(om.top())

	m, _ = ovPress(t, m, "down", "down", "down", "down", "down")
	if first := lines(m)[offset]; first != body[5].Text() {
		t.Errorf("first row %q, want body line 5 %q", first, body[5].Text())
	}
	m, _ = ovPress(t, m, "up")
	if first := lines(m)[offset]; first != body[4].Text() {
		t.Errorf("after up, first row %q, want %q", first, body[4].Text())
	}
	m, _ = ovPress(t, m, "end")
	if v := view(m); strings.Contains(v, "▼") {
		t.Errorf("end still shows more:\n%s", v)
	}
	// Going up from the end moves at once, not after the clamped extra.
	m, _ = ovPress(t, m, "up")
	if v := view(m); !strings.Contains(v, "▼ ") {
		t.Errorf("up from the end shows no more:\n%s", v)
	}
	m, _ = ovPress(t, m, "home")
	if first := lines(m)[offset]; first != body[0].Text() {
		t.Errorf("home: first row %q", first)
	}
	m, _ = ovPress(t, m, "pgdown")
	if first := lines(m)[offset]; first != body[room-1].Text() {
		t.Errorf("pgdown: first row %q, want one page down", first)
	}
	m, _ = ovPress(t, m, "pgup")
	if first := lines(m)[offset]; first != body[0].Text() {
		t.Errorf("pgup: first row %q, want body line 0", first)
	}
	m, _ = ovPress(t, m, " ")
	if first := lines(m)[offset]; first != body[room-1].Text() {
		t.Errorf("space: first row %q, want one page down", first)
	}
	m, _ = ovPress(t, m, "home", "9")
	if v := view(m); !strings.Contains(v, "› 9 Option 9") {
		t.Errorf("9 not scrolled into view:\n%s", v)
	}
}

func TestPanelSurvivesFocusIn(t *testing.T) {
	m, _ := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "3", "c")
	m = typeText(t, m, "half")
	m, _ = m.Update(tea.BlurMsg{})
	m, _ = m.Update(tea.FocusMsg{})
	p := m.(OverlayModel).panel
	if p == nil || p.Picked != 3 {
		t.Fatalf("after focus-in panel %+v", p)
	}
	if p.Box != "condition" || p.Draft != "half" {
		t.Errorf("box after focus-in %q, draft %q", p.Box, p.Draft)
	}
}

func TestPanelLeavesWhenItsDecisionGoes(t *testing.T) {
	m, _ := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = m.Update(Snapshot{Overlay: &Overlay{}})
	if m.(OverlayModel).panel != nil {
		t.Error("still in the panel")
	}
	if v := view(m); !strings.Contains(v, "d1 isn't waiting any more.") {
		t.Errorf("no status:\n%s", v)
	}
	// Serve lists a decision only while it waits for the user, is being checked
	// or has an answer not yet sent, so the rest arrive as gone.
	for _, c := range []struct{ state, want string }{
		{"ready", "d1 was answered in another window."},
	} {
		m, _ := inPanel(t, panelSnap(impact("hard-to-undo")))
		m, _ = m.Update(panelSnap(impact("hard-to-undo"), state(c.state)))
		if m.(OverlayModel).panel != nil {
			t.Errorf("%s: still in the panel", c.state)
		}
		if v := view(m); !strings.Contains(v, c.want) {
			t.Errorf("%s: no %q:\n%s", c.state, c.want, v)
		}
	}
	// Ready when it opened: it stays, and a new copy draws.
	m, _ = inPanel(t, panelSnap(impact("hard-to-undo"), state("ready")))
	m, _ = ovPress(t, m, "2")
	m, _ = m.Update(panelSnap(impact("hard-to-undo"), state("ready"), func(d *Decision) { d.Title = "Push it now?" }))
	p := m.(OverlayModel).panel
	if p == nil || p.Picked != 2 {
		t.Fatalf("ready stays: %+v", p)
	}
	if v := view(m); !strings.Contains(v, "Push it now?") {
		t.Errorf("not refreshed:\n%s", v)
	}
}

// Asking moves an open decision to live: the panel stays on it.
func TestPanelStaysWhenItsDecisionGoesLive(t *testing.T) {
	m, _ := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = m.Update(panelSnap(impact("hard-to-undo"), state("live")))
	if m.(OverlayModel).panel == nil {
		t.Errorf("left the panel:\n%s", view(m))
	}
}

// The line saying why the panel closed while the popover was hidden is
// still there when it is shown again.
func TestPanelGoneLineSurvivesFocusIn(t *testing.T) {
	m, _ := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = m.Update(tea.BlurMsg{})
	m, _ = m.Update(Snapshot{Overlay: &Overlay{}})
	m, _ = m.Update(tea.FocusMsg{})
	if v := view(m); !strings.Contains(v, "d1 isn't waiting any more.") {
		t.Errorf("line gone after focus-in:\n%s", v)
	}
	// Only once: the next showing starts clean.
	m, _ = m.Update(tea.BlurMsg{})
	m, _ = m.Update(tea.FocusMsg{})
	if v := view(m); strings.Contains(v, "d1 isn't waiting any more.") {
		t.Errorf("line still there on the next showing:\n%s", v)
	}
	// Closed while shown: a later showing doesn't bring the line back.
	m, _ = inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = m.Update(Snapshot{Overlay: &Overlay{}})
	m, _ = m.Update(tea.BlurMsg{})
	m, _ = m.Update(tea.FocusMsg{})
	if v := view(m); strings.Contains(v, "d1 isn't waiting any more.") {
		t.Errorf("line came back after closing while shown:\n%s", v)
	}
}

// Picking an option stops the panel following the talk.
func TestPanelPickStopsFollowing(t *testing.T) {
	m, _ := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "a")
	m = typeText(t, m, "why?")
	m, _ = ovPress(t, m, "enter")
	if !m.(OverlayModel).panel.Follow {
		t.Fatal("not following after the ask")
	}
	m, _ = ovPress(t, m, "1")
	if p := m.(OverlayModel).panel; p.Follow || p.Picked != 1 {
		t.Errorf("after 1: %+v", p)
	}
}

// c on a ready decision answered in the user's own words opens the answer box
// on those words.
func TestPanelCOpensOwnAnswerOnItsWords(t *testing.T) {
	own := func(d *Decision) { d.State, d.Answer = "ready", &Answer{Text: "Push after lunch"} }
	m, _ := inPanel(t, panelSnap(impact("hard-to-undo"), own))
	m, _ = ovPress(t, m, "c")
	p := m.(OverlayModel).panel
	if p.Box != "answer" || p.Draft != "Push after lunch" {
		t.Fatalf("c: box %q draft %q", p.Box, p.Draft)
	}
	m, _ = ovPress(t, m, "backspace", "backspace", "backspace", "backspace", "backspace")
	m = typeText(t, m, "tea")
	if d := m.(OverlayModel).panel.Draft; d != "Push after tea" {
		t.Errorf("kept draft %q", d)
	}
}

func TestHoldLineNotNeeded(t *testing.T) {
	s := panelSnap()
	s.Overlay.Holds = []Hold{{ID: "h1", Tab: Tab{ID: "t3", Number: 3}, Session: "A", Decisions: []string{"d1"}, Kind: "withdraw", Until: overlayNow.Add(4500 * time.Millisecond)}}
	m, _ := overlay(t, 100, s)
	if first := lines(m)[0]; first != "Not needed: d1 · u undo ▰▰▰▰▰▰▰▰▰▱" {
		t.Errorf("top line %q", first)
	}
	// The panel shows it too.
	m, _ = ovPress(t, m, "enter")
	if first := lines(m)[0]; first != "Not needed: d1 · u undo ▰▰▰▰▰▰▰▰▰▱" {
		t.Errorf("in the panel, top line %q", first)
	}
}

func TestRowSaysReplied(t *testing.T) {
	m, _ := overlay(t, 100, panelSnap(impact("hard-to-undo"), func(d *Decision) {
		d.Thread = []ThreadEntry{{Who: "person", Text: "why?"}, {Who: "claude", Text: "because"}}
	}))
	if row := strings.TrimRight(lines(m)[1], " "); !strings.HasSuffix(row, "replied") {
		t.Errorf("row %q", row)
	}
	// An ask moves an open decision to live, and the reply leaves it there.
	m, _ = overlay(t, 100, panelSnap(impact("hard-to-undo"), state("live"), func(d *Decision) {
		d.Thread = []ThreadEntry{{Who: "person", Text: "why?"}, {Who: "claude", Text: "because"}}
	}))
	if row := strings.TrimRight(lines(m)[1], " "); !strings.HasSuffix(row, "replied") {
		t.Errorf("live: row %q", row)
	}
	m, _ = overlay(t, 100, panelSnap(impact("hard-to-undo"), func(d *Decision) {
		d.Thread = []ThreadEntry{{Who: "claude", Text: "note"}, {Who: "person", Text: "why?"}}
	}))
	if row := strings.TrimRight(lines(m)[1], " "); !strings.HasSuffix(row, "hard to undo") {
		t.Errorf("unanswered question: row %q", row)
	}
}

func TestPanelDrawsAtSizes(t *testing.T) {
	d, g := panelFixture()
	g.Decisions = []Decision{d}
	s := Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{g}}}
	for _, sz := range [][2]int{{100, 30}, {60, 20}, {40, 12}} {
		m, _ := overlay(t, sz[0], s)
		m, _ = m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		m, _ = ovPress(t, m, "enter")
		ls := lines(m)
		if len(ls) > sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(ls))
		}
		for _, l := range ls {
			if DisplayWidth(l) > sz[0] {
				t.Errorf("%dx%d: %q is %d wide", sz[0], sz[1], l, DisplayWidth(l))
			}
		}
	}
}

// Asking on a decision that fits keeps the end in view as the talk grows
// past the bottom, until the user scrolls.
func TestPanelFollowsTheTalkAfterAsking(t *testing.T) {
	m, _ := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "a")
	m = typeText(t, m, "why?")
	m, _ = ovPress(t, m, "enter")
	if v := view(m); strings.Contains(v, "▼") {
		t.Fatalf("short decision already overflows:\n%s", v)
	}
	reply := strings.TrimSpace(strings.Repeat("because the review is clean and CI is green ", 60)) + " THE END"
	grown := panelSnap(impact("hard-to-undo"), func(d *Decision) {
		d.Thread = []ThreadEntry{{Who: "person", Text: "why?"}, {Who: "claude", Text: reply}}
	})
	m, _ = m.Update(grown)
	v := view(m)
	if strings.Contains(v, "▼") || !strings.Contains(v, "THE END") {
		t.Errorf("reply's end not in view:\n%s", v)
	}
	// Scrolling stops the following.
	m, _ = ovPress(t, m, "home")
	m, _ = m.Update(grown)
	if v := view(m); !strings.Contains(v, "▼") {
		t.Errorf("still following after home:\n%s", v)
	}
}

// ovSend sends each message to m in turn, dropping the commands.
func ovSend(t *testing.T, m tea.Model, msgs ...tea.Msg) tea.Model {
	t.Helper()
	for _, msg := range msgs {
		m, _ = m.Update(msg)
	}
	return m
}

// The panel's box has a cursor: ctrl+a (cmd+left as it arrives here) goes
// to the start, so a missed letter can be put in.
func TestPanelBoxCursorEdit(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "1", "c")
	m = typeText(t, m, "hllo")
	m = ovSend(t, m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: tea.KeyRight})
	m = typeText(t, m, "e")
	_, _ = ovPress(t, m, "enter", "enter")
	if got := lastAct(t, a); got.Do != "answer-send" || got.Condition != "hello" {
		t.Errorf("sent %+v, want answer-send with condition hello", got)
	}
}

// shift+enter is a new line in the box; enter sends.
func TestPanelBoxShiftEnter(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo"), noPick))
	m, _ = ovPress(t, m, "c")
	m = typeText(t, m, "a")
	m = ovSend(t, m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	m = typeText(t, m, "b")
	_, _ = ovPress(t, m, "enter", "enter")
	if got := lastAct(t, a); got.Do != "answer-send" || got.Text != "a\nb" {
		t.Errorf("sent %+v, want answer-send with text a\\nb", got)
	}
}

// A paste goes in at the cursor and an image from ctrl+v shows as its
// label, sent with its path.
func TestPanelPasteAndImage(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo"), noPick))
	m, _ = ovPress(t, m, "c")
	m = ovSend(t, m, tea.PasteMsg{Content: "x "}, clipboardRead{Box: "answer", Image: "/x/a.png"})
	if d := m.(OverlayModel).panel.Draft; d != "x [Image #1]" {
		t.Errorf("draft %q", d)
	}
	_, _ = ovPress(t, m, "enter", "enter")
	if got := lastAct(t, a); got.Do != "answer-send" || got.Text != "x [Image #1: /x/a.png]" {
		t.Errorf("sent %+v", got)
	}
}

// A box of two lines draws two rows after its label, the last keyed "box".
func TestPanelBoxDrawsMultiline(t *testing.T) {
	d, _ := panelFixture()
	v := openPanel(d)
	v.Box, v.Draft = "ask", "first\nsecond"
	ls := panelBox(v, 0, 60)
	if len(ls) != 3 {
		t.Fatalf("%d rows, want label and two:\n%v", len(ls), ls)
	}
	if !strings.Contains(ls[1].Text(), "> first") || !strings.Contains(ls[2].Text(), "second█") {
		t.Errorf("rows %q, %q", ls[1].Text(), ls[2].Text())
	}
	if ls[2].Key != "box" || ls[1].Key != "" {
		t.Errorf("keys %q, %q; want the last keyed box", ls[1].Key, ls[2].Key)
	}
}

// An empty enter in a panel box forgets an image whose label was deleted.
func TestPanelBlankEnterForgetsImages(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo"), noPick))
	m, _ = ovPress(t, m, "c")
	m = ovSend(t, m, clipboardRead{Box: "answer", Image: "/x/a.png"}, key("ctrl+u"))
	m, _ = ovPress(t, m, "enter")
	if m.(OverlayModel).panel.Box != "" {
		t.Fatal("empty enter left the box open")
	}
	m, _ = ovPress(t, m, "c")
	m = ovSend(t, m, clipboardRead{Box: "answer", Image: "/x/b.png"})
	_, _ = ovPress(t, m, "enter", "enter")
	if got := lastAct(t, a); got.Do != "answer-send" || got.Text != "[Image #1: /x/b.png]" {
		t.Errorf("sent %+v", got)
	}
}

// Going against Claude's pick asks why, in a one-line box.

func TestPickingAnotherOptionAsksWhy(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("easy-to-undo")))
	m, _ = ovPress(t, m, "1", "enter")
	if len(a.got) != 0 {
		t.Fatalf("sent %+v before the reason", a.got)
	}
	if b := m.(OverlayModel).panel.Box; b != "reason" {
		t.Fatalf("box %q, want reason", b)
	}
	if v := view(m); !strings.Contains(v, reasonPrompt) {
		t.Errorf("no %q:\n%s", reasonPrompt, v)
	}
	m = typeText(t, m, "too slow")
	m, _ = ovPress(t, m, "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 1, Reason: "too slow"}); !reflect.DeepEqual(lastAct(t, a), want) {
		t.Errorf("sent %+v, want %+v", lastAct(t, a), want)
	}
	if m.(OverlayModel).panel != nil {
		t.Error("still in the panel after sending")
	}
}

func TestEnterSkipsTheReason(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("easy-to-undo")))
	_, _ = ovPress(t, m, "1", "enter", "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 1}); len(a.got) != 1 || !reflect.DeepEqual(a.got[0], want) {
		t.Errorf("sent %+v, want %+v", a.got, want)
	}
}

// A one-line reason takes no image: ctrl+v there reads no clipboard.
func TestTheReasonBoxIgnoresCtrlV(t *testing.T) {
	m, _ := inPanel(t, panelSnap(impact("easy-to-undo")))
	m, _ = ovPress(t, m, "1", "enter")
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if cmd != nil {
		t.Error("ctrl+v in the reason box asked for the clipboard")
	}
}

func TestPickingClaudesPickAsksNothing(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	_, _ = ovPress(t, m, "2", "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 2}); len(a.got) != 1 || !reflect.DeepEqual(a.got[0], want) {
		t.Errorf("sent %+v, want %+v", a.got, want)
	}
	// Nor does a decision with no pick.
	m, a = inPanel(t, panelSnap(impact("hard-to-undo"), func(d *Decision) { d.Recommendation = nil }))
	_, _ = ovPress(t, m, "1", "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 1}); len(a.got) != 1 || !reflect.DeepEqual(a.got[0], want) {
		t.Errorf("no pick: sent %+v, want %+v", a.got, want)
	}
}

func TestOwnAnswerOnAPickedDecisionAsksWhy(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "4")
	m = typeText(t, m, "rebase first")
	m, _ = ovPress(t, m, "enter")
	if b := m.(OverlayModel).panel.Box; b != "reason" || len(a.got) != 0 {
		t.Fatalf("box %q, sent %+v", b, a.got)
	}
	m = typeText(t, m, "both are risky")
	_, _ = ovPress(t, m, "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Text: "rebase first", Reason: "both are risky"}); !reflect.DeepEqual(lastAct(t, a), want) {
		t.Errorf("sent %+v, want %+v", lastAct(t, a), want)
	}
}

func TestAConditionOnAnotherOptionKeepsBothItAndTheReason(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("hard-to-undo")))
	m, _ = ovPress(t, m, "1", "c")
	m = typeText(t, m, "on Fridays")
	m, _ = ovPress(t, m, "enter")
	m = typeText(t, m, "quicker")
	_, _ = ovPress(t, m, "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 1, Condition: "on Fridays", Reason: "quicker"}); !reflect.DeepEqual(lastAct(t, a), want) {
		t.Errorf("sent %+v, want %+v", lastAct(t, a), want)
	}
}

func TestTheReasonBoxIsOneLine(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("easy-to-undo")))
	m, _ = ovPress(t, m, "1", "enter")
	m = typeText(t, m, "a")
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	m = typeText(t, m, "b")
	_, _ = ovPress(t, m, "enter")
	if r := lastAct(t, a).Reason; r != "ab" {
		t.Errorf("reason %q, want one line", r)
	}
}

// A reason goes as it was typed: two spaces, a full-width one and a joined emoji.
func TestTheReasonIsSentAsTyped(t *testing.T) {
	const why = "two  spaces,\u3000a wide one and \U0001f469\u200d\U0001f373"
	m, a := inPanel(t, panelSnap(impact("easy-to-undo")))
	m, _ = ovPress(t, m, "1", "enter")
	m = typeText(t, m, why)
	_, _ = ovPress(t, m, "enter")
	if r := lastAct(t, a).Reason; r != why {
		t.Errorf("reason %q, want %q", r, why)
	}
}

// Not sure asks Claude to explain, which isn't going against its pick.
func TestNotSureNeverAsksWhy(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("easy-to-undo"), func(d *Decision) { d.Options[2].Label = "Not sure, explain more" }))
	_, _ = ovPress(t, m, "3", "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 3}); len(a.got) != 1 || !reflect.DeepEqual(a.got[0], want) {
		t.Errorf("sent %+v, want %+v", a.got, want)
	}
	one := 1
	call := Decision{Options: []Option{{ID: 1, Label: "Fix it"}, {ID: 2, Label: "Not sure, explain more"}}, Answer: &Answer{Option: &one}}
	if overruleAsksWhy(call, 2) {
		t.Error("overruling a call with Not sure asks why")
	}
}

// Backspace with nothing typed goes back to the decision, nothing answered.
func TestBackspaceOnTheEmptyReasonBoxGoesBack(t *testing.T) {
	m, a := inPanel(t, panelSnap(impact("easy-to-undo")))
	m, _ = ovPress(t, m, "1", "c")
	m = typeText(t, m, "on Fridays")
	m, _ = ovPress(t, m, "enter")
	m = typeText(t, m, "x")
	m, _ = ovPress(t, m, "backspace")
	if p := m.(OverlayModel).panel; p == nil || p.Box != "reason" || p.Draft != "" {
		t.Fatalf("backspace with text: panel %+v, want the box open and empty", p)
	}
	m, _ = ovPress(t, m, "backspace")
	p := m.(OverlayModel).panel
	if p == nil || p.Box != "" || p.Pending != nil || p.Picked != 1 || len(a.got) != 0 {
		t.Fatalf("panel %+v, sent %+v, want the decision with nothing sent", p, a.got)
	}
	again, _ := ovPress(t, m, "c")
	if d := again.(OverlayModel).panel.Draft; d != "on Fridays" {
		t.Errorf("condition draft %q, want it kept", d)
	}
	_, _ = ovPress(t, m, "2", "enter")
	if want := (Action{Do: "answer-send", Folder: "/f/d1", ID: "d1", Option: 2}); !reflect.DeepEqual(lastAct(t, a), want) {
		t.Errorf("sent %+v, want %+v", lastAct(t, a), want)
	}
}

// The user is told what Claude did on one that still waits for them.
func TestAnOpenDecisionSaysWhatClaudeDidOnIt(t *testing.T) {
	did := func(d *Decision) { d.Outcomes = []Outcome{{Did: "Pushed\nthe branch"}, {Did: "Fixed a typo"}} }
	const want = "Claude has done this already: Pushed the branch; Fixed a typo"
	m, _ := inPanel(t, panelSnap(did))
	if v := view(m); !strings.Contains(v, want) {
		t.Errorf("it doesn't say so:\n%s", v)
	}
	d := od("d1", "Push it?", func(d *Decision) { d.Outcomes = []Outcome{{Did: strings.Repeat("x", 300)}} })
	rows := 0
	for _, l := range questionLines(d, panelView{}, 60) {
		for _, s := range l.Segs {
			if s.Style.Colour == "warning" {
				rows++
				if strings.Contains(s.Text, "……") || rows == 2 && !strings.HasSuffix(s.Text, "…") {
					t.Errorf("row %d ends wrong: %q", rows, s.Text)
				}
			}
			if DisplayWidth(s.Text) > 60 {
				t.Errorf("too wide: %q", s.Text)
			}
		}
	}
	if rows != 2 {
		t.Errorf("a long one takes %d rows, want 2", rows)
	}
	for name, over := range map[string]func(*Decision){
		"nothing done": func(*Decision) {},
		"reopened":     func(d *Decision) { did(d); d.ReopenedBy = &ReopenedBy{ID: "d9"} },
	} {
		m, _ := inPanel(t, panelSnap(over))
		if v := view(m); strings.Contains(v, "has done this already") {
			t.Errorf("%s:\n%s", name, v)
		}
	}
}

// v has a model check one that none did, and does nothing on any other.
func TestPanelVChecksOneNoModelDid(t *testing.T) {
	m, a := inPanel(t, panelSnap(func(d *Decision) { d.Clarity = "no-model" }))
	if v := view(m); !strings.Contains(v, "Not checked by a model, as InOut's token use was low.") {
		t.Errorf("it doesn't say so:\n%s", v)
	}
	if v := view(m); !strings.Contains(v, "check it once") {
		t.Errorf("the other keys don't list it:\n%s", v)
	}
	m, _ = ovPress(t, m, "v")
	eq(t, "sent", a.got, []Action{{Do: "check", Folder: "/f/d1", ID: "d1"}})
	if m.(OverlayModel).panel == nil {
		t.Error("it closed")
	}
	for _, clarity := range []string{"", "not-checked", "flagged"} {
		m, a := inPanel(t, panelSnap(func(d *Decision) { d.Clarity = clarity }))
		if v := view(m); strings.Contains(v, "check it once") {
			t.Errorf("%q offers it:\n%s", clarity, v)
		}
		if ovPress(t, m, "v"); len(a.got) != 0 {
			t.Errorf("%q sent %+v", clarity, a.got)
		}
	}
}

// With neither checked one line says so, not two.
func TestNeitherCheckedSaysSoOnce(t *testing.T) {
	m, _ := inPanel(t, panelSnap(func(d *Decision) { d.Clarity, d.ImpactNoModel = "no-model", true }))
	if v := view(m); !strings.Contains(v, "Not checked by a model, as") || strings.Contains(v, "Its impact wasn't") || !strings.Contains(v, "check it once") {
		t.Errorf("%s", v)
	}
}

// Its clarity check passed, but low ended the one of its impact: it says so, and
// v isn't offered, as that would only check its clarity again.
func TestAnImpactNoModelCheckedSaysSo(t *testing.T) {
	m, a := inPanel(t, panelSnap(func(d *Decision) { d.ImpactNoModel = true }))
	if v := view(m); !strings.Contains(v, "Its impact wasn't checked by a model, as InOut's token use was low.") || strings.Contains(v, "check it once") {
		t.Errorf("%s", v)
	}
	if ovPress(t, m, "v"); len(a.got) != 0 {
		t.Errorf("sent %+v", a.got)
	}
}
