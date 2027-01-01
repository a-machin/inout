package pane

import (
	"strings"
	"testing"
	"time"
)

// Claude's calls: what Claude took as its own call since the user
// last looked, with agree and overrule.

func callsSnapshot(now time.Time) Snapshot {
	s := snapshot()
	at := func(m int) string { return now.Add(-time.Duration(m) * time.Minute).UTC().Format(time.RFC3339) }
	s.Calls = []Call{
		{Decision: Decision{ID: "d7", Folder: "/f/inout", Title: "Kept one docked panel at a time", Kind: "choice", State: "ready", Section: "claudes-call",
			DecidedBy: "claude", CreatedAt: at(2), Answer: &Answer{Option: intp(1)},
			Options: []Option{{ID: 1, Label: "One thing docked"}, {ID: 2, Label: "Side by side"}}}, TabNumber: 3},
		{Decision: Decision{ID: "d4", Folder: "/f/cp", Title: "Toasts last 4 s", Kind: "choice", State: "ready", Section: "claudes-call",
			DecidedBy: "claude", AgreedAt: at(1), CreatedAt: at(90), Answer: &Answer{Option: intp(2)},
			Options: []Option{{ID: 1, Label: "2 s"}, {ID: 2, Label: "4 s"}}}},
		{Decision: Decision{ID: "d2", Folder: "/f/inout", Title: "Top bar hides under 60 columns", Kind: "choice", State: "ready", Section: "needs-you",
			Overruled: true, CreatedAt: at(120), Answer: &Answer{Option: intp(2)},
			Options: []Option{{ID: 1, Label: "Hide it"}, {ID: 2, Label: "Keep it, cut the counts"}}}, TabNumber: 3},
	}
	s.CallsSince = now.Add(-2 * time.Hour).Format(time.RFC3339)
	return s
}

func TestCallsDrawsEachCallWithItsTabAndAge(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.Local)
	s := callsSnapshot(now)
	out := callsLines(s.Calls, "call:/f/inout/d7", 120, true, now)
	var rows []string
	for _, l := range out.Lines {
		if strings.HasPrefix(l.Key, "call:") {
			rows = append(rows, strings.TrimSpace(strings.TrimLeft(l.Text(), "›▌ ")))
		}
	}
	eq(t, "rows", rows, []string{
		"d7 Kept one docked panel at a time · option 1, One thing docked · tab 3 · 2m ago",
		"d4 Toasts last 4 s · option 2, 4 s · no tab open · 1h ago · ✓ you agreed",
		"d2 Top bar hides under 60 columns · ↩ overruled: option 2, Keep it, cut the counts · tab 3 · 2h ago",
	})
	if !hasText(out, "1 One thing docked · 2 Side by side") {
		t.Errorf("the ringed call's options:\n%s", out)
	}
	eq(t, "stops", out.Stops, []string{"call:/f/inout/d7", "call:/f/cp/d4", "call:/f/inout/d2"})
	empty := callsLines(nil, "", 60, true, now)
	if !hasText(empty, "No calls since you last looked.") {
		t.Errorf("empty:\n%s", empty)
	}
}

func TestCOpensClaudesCallsAndTellsServeALookWasHad(t *testing.T) {
	// Noon, as a look from the day before is written with its date.
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.Local)
	timeNow = func() time.Time { return now }
	t.Cleanup(func() { timeNow = time.Now })
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m, _ = m.Update(callsSnapshot(now))
	if first := strings.Split(view(m), "\n")[0]; !strings.Contains(first, " · C 3 calls · ") {
		t.Errorf("header %q", first)
	}
	m = press(t, m, "C")
	eq(t, "looked", a.got, []Action{{Do: "looked"}})
	v := view(m)
	if first := strings.Split(v, "\n")[0]; first != "Claude's calls · 3 since you looked at "+now.Add(-2*time.Hour).Format("15:04") {
		t.Errorf("header %q", first)
	}
	m = press(t, m, "b")
	eq(t, "back", m.(Model).screen, screenList)
	// From every session too, and back there.
	m = press(t, m, "tab", "C", "b")
	eq(t, "every", m.(Model).every, true)
}

func TestCallsKeysAgreeAndOverrule(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m, _ = m.Update(callsSnapshot(time.Now()))
	m = press(t, m, "C", "a", "2", "enter", "9")
	eq(t, "agree then overrule with 2", a.got[1:], []Action{
		{Do: "agree", Folder: "/f/inout", ID: "d7"},
		{Do: "overrule", Folder: "/f/inout", ID: "d7", Option: 2},
	})
	m = press(t, m, "e")
	m = typeKeys(t, m, "neither, keep both")
	m = press(t, m, "enter", "enter")
	eq(t, "typed", a.got[3], Action{Do: "overrule", Folder: "/f/inout", ID: "d7", Text: "neither, keep both"})
	// An overruled call can't be overruled or agreed with again.
	m = press(t, m, "j", "j", "1", "a")
	eq(t, "no more", len(a.got), 4)
	if !strings.Contains(view(m), "d2 is already overruled.") {
		t.Errorf("view:\n%s", view(m))
	}
}

func TestLeavingClaudesCallsTellsServe(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m, _ = m.Update(callsSnapshot(time.Now()))
	press(t, m, "C", "b")
	eq(t, "actions", a.got, []Action{{Do: "looked"}, {Do: "leftCalls"}})
}

// An answer handed to Claude counts as sent, though it stays ready until
// Claude reads it.
func TestAnAnswerClaudeWasHandedIsNotReadyToSendAgain(t *testing.T) {
	ds := []Decision{mk(state("ready"), answered(1)), mk(state("ready"), answered(1), func(d *Decision) { d.ToldAt = "t" }),
		mk(state("ready"), answered(1), func(d *Decision) { d.HeldFor = &HeldFor{Tab: "t1"} })}
	eq(t, "ready", len(readyOf(ds)), 1)
}

func TestReadyToSend(t *testing.T) {
	for _, c := range []struct {
		state string
		held  bool
		told  bool
		want  bool
	}{{"ready", false, false, true}, {"ready", true, false, false}, {"ready", false, true, false}, {"open", false, false, false}, {"sent", false, false, false}} {
		if got := ReadyToSend(c.state, c.held, c.told); got != c.want {
			t.Errorf("ReadyToSend(%q, %v, %v) = %v, want %v", c.state, c.held, c.told, got, c.want)
		}
	}
}

func TestPaneOverruleWithImage(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m, _ = m.Update(callsSnapshot(time.Now()))
	m = press(t, m, "C", "e")
	m, cmd := m.Update(kCtrlV)
	if cmd == nil {
		t.Fatal("ctrl+v returned no command")
	}
	m, _ = m.Update(clipboardRead{Box: overruleKey(*m.(Model).overruling), Image: "/x/a.png"})
	if !strings.Contains(view(m), "[Image #1]") {
		t.Errorf("no label:\n%s", view(m))
	}
	press(t, m, "enter", "enter")
	eq(t, "overruled", a.got[len(a.got)-1], Action{Do: "overrule", Folder: "/f/inout", ID: "d7", Text: "[Image #1: /x/a.png]"})
}

// An empty enter in the overrule box forgets an image whose label was deleted.
func TestPaneOverruleBlankEnterForgetsImages(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m, _ = m.Update(callsSnapshot(time.Now()))
	m = press(t, m, "C", "e")
	key := overruleKey(*m.(Model).overruling)
	m, _ = m.Update(clipboardRead{Box: key, Image: "/x/a.png"})
	m = press(t, m, "ctrl+u", "enter", "e")
	m, _ = m.Update(clipboardRead{Box: key, Image: "/x/b.png"})
	press(t, m, "enter", "enter")
	eq(t, "overruled", a.got[len(a.got)-1], Action{Do: "overrule", Folder: "/f/inout", ID: "d7", Text: "[Image #1: /x/b.png]"})
}

func TestOverturningACallAsksWhy(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m, _ = m.Update(callsSnapshot(time.Now()))
	// A digit.
	m = press(t, m, "C", "2")
	eq(t, "nothing sent yet", len(a.got), 1)
	if v := view(m); !strings.Contains(v, reasonPrompt) {
		t.Fatalf("no %q:\n%s", reasonPrompt, v)
	}
	m = typeKeys(t, m, "too slow")
	m = press(t, m, "enter")
	eq(t, "digit", a.got[1:], []Action{{Do: "overrule", Folder: "/f/inout", ID: "d7", Option: 2, Reason: "too slow"}})
	// Typed words, the reason skipped.
	m = press(t, m, "e")
	m = typeKeys(t, m, "keep both")
	m = press(t, m, "enter")
	eq(t, "still nothing more", len(a.got), 2)
	m = press(t, m, "enter")
	eq(t, "typed", a.got[2], Action{Do: "overrule", Folder: "/f/inout", ID: "d7", Text: "keep both"})
	// Esc answers nothing and stays on the calls.
	m = press(t, m, "j", "1")
	m = press(t, m, "esc")
	eq(t, "esc", len(a.got), 3)
	eq(t, "on the calls", m.(Model).screen, screenCalls)
	if strings.Contains(view(m), reasonPrompt) {
		t.Errorf("box still open:\n%s", view(m))
	}
	// Claude's own option isn't an overrule worth asking about.
	m = press(t, m, "2")
	eq(t, "same option", a.got[3], Action{Do: "overrule", Folder: "/f/cp", ID: "d4", Option: 2})
}

func TestBackspaceOnTheCallsEmptyReasonBoxGoesBack(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m, _ = m.Update(callsSnapshot(time.Now()))
	m = press(t, m, "C", "2")
	if v := view(m); !strings.Contains(v, "backspace on empty") {
		t.Errorf("hint:\n%s", v)
	}
	n := len(a.got)
	m = press(t, m, "backspace")
	eq(t, "closed", m.(Model).overruleWhy == nil, true)
	eq(t, "on the calls", m.(Model).screen, screenCalls)
	eq(t, "nothing sent", len(a.got), n)
}
