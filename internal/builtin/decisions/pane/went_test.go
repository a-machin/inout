package pane

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// openWith is the pane on the first decision of every session, d31, with typed in its
// Something else box, and its snapshot.
func openWith(t *testing.T, a *acts, typed string) (Model, Snapshot) {
	t.Helper()
	s := snapshot()
	s.Every[0].Tabs[0].Decisions[0].Folder = t.TempDir() // where its draft is saved
	m, _ := New(Config{Act: a.act}).Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	m, _ = m.Update(s)
	m = press(t, m, "tab", "enter")
	if typed != "" {
		at := m.(Model)
		n := somethingElseNumber(at.dv.dec)
		m, _ = at.pickOption(n).choose(n)
		for _, r := range typed {
			m = press(t, m, string(r))
		}
	}
	eq(t, "open", m.(Model).dv.dec.ID, "d31")
	return m.(Model), s
}

// wentAs is s once d31 has become state: out of every session, and told of in Went.
func wentAs(s Snapshot, state string, over ...func(*Decision)) Snapshot {
	next := snapshot()
	ds := s.Every[0].Tabs[0].Decisions
	d := ds[0]
	d.State = state
	for _, f := range over {
		f(&d)
	}
	next.Every[0].Tabs[0].Decisions = ds[1:]
	next.Went = []Decision{d}
	return next
}

// Withdrawn by its session with an answer half written, the page says so, the text
// stays to copy, and what the user was typing isn't taken as commands.
func TestAnOpenDecisionSaysItWasWithdrawn(t *testing.T) {
	pass := clockAt(t)
	a := &acts{}
	m, s := openWith(t, a, "two  p")
	next, _ := m.Update(wentAs(s, "withdrawn"))
	next = press(t, next, "p", "s", "1", "enter")
	eq(t, "sent in the pause", len(a.got), 0)
	now := next.(Model)
	eq(t, "screen", now.screen, screenDecision)
	if now.dv.box != nil {
		t.Errorf("the box is still open: %+v", now.dv.box)
	}
	v := view(next)
	for _, want := range []string{"d31 was withdrawn.", "What you'd written, to copy:", "\ntwo  p"} {
		if !strings.Contains(v, want) {
			t.Errorf("the page lacks %q:\n%s", want, v)
		}
	}
	// After the pause it takes no answer either, and says why.
	pass(2 * time.Second)
	for _, k := range []string{"1", "enter", "a", "c", "p"} {
		next = press(t, next, k)
		eq(t, "sent by "+k, len(a.got), 0)
		eq(t, "said to "+k, next.(Model).status, "d31 was withdrawn.")
	}
	// It stays once serve has stopped telling of it.
	late := wentAs(s, "withdrawn")
	late.Went = nil
	next, _ = next.Update(late)
	if v := view(next); !strings.Contains(v, "d31 was withdrawn.") || !strings.Contains(v, "\ntwo  p") {
		t.Errorf("a minute later:\n%s", v)
	}
	eq(t, "screen after b", press(t, next, "b").(Model).screen, screenList)
}

// One of this tab's own is still in its list as withdrawn.
func TestAWithdrawnDecisionOfThisTabSaysSo(t *testing.T) {
	clockAt(t)
	s := snapshot()
	m, _ := New(Config{Act: (&acts{}).act}).Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	m, _ = m.Update(s)
	m = press(t, m, "enter")
	id := m.(Model).dv.dec.ID
	next := snapshot()
	for i := range next.Decisions {
		if next.Decisions[i].ID == id {
			next.Decisions[i].State = "withdrawn"
		}
	}
	m, _ = m.Update(next)
	if v := view(m); !strings.Contains(v, id+" was withdrawn.") || strings.Contains(v, "What you'd written") {
		t.Errorf("the page:\n%s", v)
	}
}

// Answered elsewhere, the page shows the answer, and it takes a key of its own to
// change it.
func TestAnOpenDecisionSaysItWasAnswered(t *testing.T) {
	pass := clockAt(t)
	a := &acts{}
	m, s := openWith(t, a, "mine")
	next, _ := m.Update(wentAs(s, "ready", answered(2)))
	v := view(next)
	for _, want := range []string{"d31 was answered.", "\nmine", "✓ your answer"} {
		if !strings.Contains(v, want) {
			t.Errorf("the page lacks %q:\n%s", want, v)
		}
	}
	pass(2 * time.Second)
	next = press(t, next, "enter")
	eq(t, "sent by enter", len(a.got), 0)
	if at := press(t, next, "1").(Model); at.dv.ring != optKey(1) {
		t.Errorf("1 put the ring on %q", at.dv.ring)
	}
	// Waiting again, the page is as it was.
	next, _ = next.Update(s)
	eq(t, "status", next.(Model).status, "")
	if v := view(next); strings.Contains(v, "was answered") || strings.Contains(v, "What you'd written") {
		t.Errorf("waiting again:\n%s", v)
	}
}

// Long text is all there, and the keys that move reach its end.
func TestWhatWasHalfWrittenCanAllBeReached(t *testing.T) {
	pass := clockAt(t)
	m, s := openWith(t, &acts{}, strings.Repeat("many words ", 60)+"last")
	next, _ := m.Update(wentAs(s, "withdrawn"))
	pass(2 * time.Second)
	for range 40 {
		next = press(t, next, "down")
	}
	if v := view(next); !strings.Contains(v, "last") {
		t.Errorf("the end isn't in view:\n%s", v)
	}
	long := "a  b " + strings.Repeat("x", 50) + " c"
	rows := asTyped(long, 20)
	eq(t, "as typed", strings.Join(rows, ""), long)
	for _, r := range rows {
		if DisplayWidth(strings.TrimRight(r, " ")) > 20 {
			t.Errorf("%q is too wide", r)
		}
	}
}

// One that went while InOut was starting again says so as the pane comes back.
func TestANewPaneSaysTheOpenDecisionWasWithdrawn(t *testing.T) {
	clockAt(t)
	data, folder := t.TempDir(), t.TempDir()
	snap := func(state string) Snapshot {
		s := snapshot()
		s.Decisions[0].Folder, s.Decisions[0].State = folder, state
		return s
	}
	m := placedPane(t, &acts{}, data, oldTab, "")
	m, _ = m.Update(snap("open"))
	at := m.(Model).openDecision(snap("open").Decisions[0])
	n := somethingElseNumber(at.dv.dec)
	m, _ = at.choose(n)
	m = press(t, m, "x")
	// A letter more as it goes, which the pause drops, and then InOut starts again.
	m, _ = m.Update(snap("withdrawn"))
	m = press(t, m, "y")

	a := &acts{}
	m = placedPane(t, a, data, newTab, oldTab)
	m, _ = m.Update(snap("withdrawn"))
	m = press(t, m, "p")
	eq(t, "sent", len(a.got), 0)
	if m.(Model).dv.box != nil {
		t.Error("its box is open")
	}
	if v := view(m); !strings.Contains(v, "was withdrawn.") || !strings.Contains(v, "\nx") {
		t.Errorf("the page:\n%s", v)
	}
}

// What was left in another box of the page shows too, as none can be opened now.
func TestAllThatWasHalfWrittenShows(t *testing.T) {
	clockAt(t)
	s := snapshot()
	s.Decisions[0].Folder = t.TempDir()
	m, _ := New(Config{Act: (&acts{}).act}).Update(tea.WindowSizeMsg{Width: 90, Height: 40})
	m, _ = m.Update(s)
	at := m.(Model).openDecision(s.Decisions[0])
	d := at.dv.dec
	at = at.setDraft(answerKey(d), "one\ntwo", nil).setDraft(askKey(d), "why not?", nil).
		setDraft(decisionBoxKey(d, answerBox{kind: "condition", option: 2}), "only on Mondays", nil)
	next := snapshot()
	next.Decisions[0].Folder, next.Decisions[0].State = d.Folder, "withdrawn"
	m, _ = at.Update(next)
	for _, want := range []string{"What you'd written, to copy:\none\ntwo", "Your question, not sent, to copy:\nwhy not?", "Your condition on option 2, to copy:\nonly on Mondays"} {
		if v := view(m); !strings.Contains(v, want) {
			t.Errorf("the page lacks %q:\n%s", want, v)
		}
	}
}

// One open from every session that went meanwhile is found in what serve says went.
func TestANewPaneFindsTheDecisionInWhatWent(t *testing.T) {
	clockAt(t)
	data := t.TempDir()
	m := placedPane(t, &acts{}, data, oldTab, "")
	s := snapshot()
	m, _ = m.Update(s)
	press(t, m, "tab", "enter")
	m = placedPane(t, &acts{}, data, newTab, oldTab)
	m, _ = m.Update(wentAs(s, "withdrawn"))
	eq(t, "screen", m.(Model).screen, screenDecision)
	if v := view(m); !strings.Contains(v, "d31 was withdrawn.") {
		t.Errorf("the page:\n%s", v)
	}
}

// An answer taken back elsewhere at once takes the notice away with it.
func TestTheNoticeGoesWhenItWaitsAgain(t *testing.T) {
	clockAt(t)
	m, s := openWith(t, &acts{}, "mine")
	next, _ := m.Update(wentAs(s, "ready", answered(2)))
	if got := next.(Model).status; !strings.Contains(got, "d31 was answered.") {
		t.Fatalf("the notice: %q", got)
	}
	next, _ = next.Update(s)
	eq(t, "the notice once it waits", next.(Model).status, "")
}

// A key pressed after it was answered doesn't lose the page's line as InOut starts
// again.
func TestANewPaneSaysTheOpenDecisionWasAnswered(t *testing.T) {
	clockAt(t)
	data, folder := t.TempDir(), t.TempDir()
	snap := func(over ...func(*Decision)) Snapshot {
		s := snapshot()
		s.Decisions[0].Folder = folder
		for _, f := range over {
			f(&s.Decisions[0])
		}
		return s
	}
	m := placedPane(t, &acts{}, data, oldTab, "")
	m, _ = m.Update(snap())
	m = m.(Model).openDecision(snap().Decisions[0])
	m, _ = m.Update(snap(state("ready"), answered(2)))
	press(t, m, "y")
	m = placedPane(t, &acts{}, data, newTab, oldTab)
	m, _ = m.Update(snap(state("ready"), answered(2)))
	if v := view(m); !strings.Contains(v, "› "+m.(Model).dv.dec.ID+" was answered.") {
		t.Errorf("the page:\n%s", v)
	}
}
