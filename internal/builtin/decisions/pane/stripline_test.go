package pane

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// atRest is the strip on s at w columns with the keys in Claude, in the one row
// InOut gives it then.
func atRest(t *testing.T, s Snapshot, w int) (tea.Model, *acts) {
	t.Helper()
	a := &acts{}
	m := tea.Model(New(Config{Act: a.act, Theme: Theme{}, Strip: true}))
	m = resize(m, w, 1)
	return stripStep(m, s), a
}

// stepIn is InOut giving it the keys, and the rows it asked for.
func stepIn(t *testing.T, m tea.Model, a *acts) tea.Model {
	t.Helper()
	size, ok := lastOf(a, "dock-size")
	if !ok {
		t.Fatal("it asked for no rows")
	}
	m = resize(m, m.(Model).width, size.Rows)
	return stripStep(m, tea.FocusMsg{})
}

func rowsAsked(a *acts) int { s, _ := lastOf(a, "dock-size"); return s.Rows }

func TestTheLineWithNothingWaiting(t *testing.T) {
	// Never had one, and has only answered ones.
	never := Snapshot{Tab: Tab{ID: "t2"}, Session: "s2"}
	m, a := atRest(t, never, 100)
	if v := view(m); !strings.HasPrefix(v, "None pending  ") || !strings.HasSuffix(v, "  ^⇧d  view decisions") {
		t.Errorf("%q", v)
	}
	if rowsAsked(a) != 1 {
		t.Errorf("%d rows", rowsAsked(a))
	}
	if v := view(stepIn(t, m, a)); !strings.HasPrefix(v, nothingWaiting) {
		t.Errorf("stepped into with no decision ever:\n%s", v)
	}

	s := sessionSnap()
	s.Decisions, s.StripHolds = s.Decisions[3:], nil
	m, a = atRest(t, s, 100)
	if v := view(m); !strings.HasPrefix(v, "None pending  ") || strings.Contains(v, "\n") {
		t.Errorf("%q", v)
	}
	want := rowsAsked(a)
	n := len(a.got)
	m = stepIn(t, m, a)
	if v := view(m); m.(Model).stripSel != listSel || !strings.Contains(v, "ANSWERED") || strings.Count(v, "\n")+1 != want {
		t.Errorf("stepping in shows, in %d rows:\n%s", want, v)
	}
	for _, x := range a.got[n:] {
		if x.Do == "dock-size" {
			t.Error("stepping in sized it twice")
		}
	}
}

func TestTheLineWithSomethingWaiting(t *testing.T) {
	s := capsSnap(t, 2, 1)
	m, a := atRest(t, s, 100)
	first := stripTabs(s.Decisions)[0]
	more := len(stripTabs(s.Decisions)) - 1
	v := view(m)
	if !strings.HasPrefix(v, "◆ "+first.Title) || !strings.HasSuffix(v, "  ^⇧d  answer") || strings.Contains(v, "\n") {
		t.Errorf("%q", v)
	}
	if want := "  +" + string(rune('0'+more)) + " more"; !strings.Contains(v, first.Title+want) {
		t.Errorf("no %q in %q", want, v)
	}
	m = stepIn(t, m, a)
	shown(t, m, first.Title)

	// Left on another one, or on a list, it opens on the first again.
	for _, keys := range [][]string{{"l"}, {"S"}, {"C"}, {"C", "enter"}, {"l", "t"}} {
		n := stripStep(press(t, m, keys...), tea.BlurMsg{})
		if got := view(n); got != v {
			t.Errorf("after %v: %q, want %q", keys, got, v)
		}
		shown(t, stepIn(t, n, a), first.Title)
	}
}

// Words the user was in the middle of keep their decision open, and the line names it.
func TestTheLineIsTheOneAWasTypingOn(t *testing.T) {
	s := capsSnap(t, 2, 0)
	m, a := atRest(t, s, 100)
	m = stepIn(t, m, a)
	m = typeKeys(t, press(t, m, "l", "t"), "why not")
	on := m.(Model).dv.dec.Title
	m = stripStep(m, tea.BlurMsg{})
	if v := view(m); !strings.HasPrefix(v, "◆ "+on) {
		t.Errorf("%q, want %q", v, on)
	}
	if v := view(stepIn(t, m, a)); !strings.Contains(v, "why not") {
		t.Errorf("the words went:\n%s", v)
	}
}

// Going to one from the decisions tab opens that one, whatever else arrives
// before the keys do.
func TestTheLineFollowsAJump(t *testing.T) {
	s := capsSnap(t, 2, 0)
	m, a := atRest(t, s, 100)
	d := stripTabs(s.Decisions)[1]
	go1 := s
	go1.View = "decision:" + d.Folder + "/" + d.ID
	m = stripStep(m, go1)
	m = stripStep(m, s)
	shown(t, stepIn(t, m, a), d.Title)
}

// A click on the line is InOut's to act on: it gives the strip the keys. The
// wheel over it changes nothing.
func TestAClickOnTheLineIsInOuts(t *testing.T) {
	s := capsSnap(t, 2, 1)
	m, a := atRest(t, s, 100)
	n := len(a.got)
	for x := range 100 {
		m = stripStep(m, tea.MouseClickMsg{X: x, Button: tea.MouseLeft})
	}
	m = stripStep(m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if len(a.got) != n {
		t.Errorf("it sent %+v", a.got[n:])
	}
	shown(t, stepIn(t, m, a), stripTabs(s.Decisions)[0].Title)
}

func TestTheLineWhileAnswersGo(t *testing.T) {
	m, _ := atRest(t, sessionSnap(), 100)
	if v := view(m); !strings.Contains(v, "sending 1 answer") || !strings.HasSuffix(v, "^⇧d then u to undo") {
		t.Errorf("%q", v)
	}
}

// A shell has no Claude to ask anything, so no box until the user asks for it. A Claude
// that hasn't said its session yet has one, or it would come and go.
func TestWhichTabsHaveALine(t *testing.T) {
	_, a := atRest(t, Snapshot{Tab: Tab{ID: "t1"}}, 100)
	if rowsAsked(a) != 0 {
		t.Errorf("%d rows in a shell", rowsAsked(a))
	}
	_, a = atRest(t, Snapshot{Tab: Tab{ID: "t1", Claude: true}}, 100)
	if rowsAsked(a) != 1 {
		t.Errorf("%d rows in a new Claude", rowsAsked(a))
	}
}

func TestTheLineFits(t *testing.T) {
	s := capsSnap(t, 2, 1)
	long := capsSnap(t, 2, 1)
	for i := range long.Decisions {
		long.Decisions[i].Title = strings.Repeat("a long title ", 12)
	}
	for w := 1; w < 200; w++ {
		for name, sn := range map[string]Snapshot{"waiting": s, "long": long, "none": {Tab: Tab{ID: "t2"}, Session: "s2"}} {
			m, _ := atRest(t, sn, w)
			v := view(m)
			if DisplayWidth(v) > w || strings.Contains(v, "\n") {
				t.Fatalf("%s at %d: %q", name, w, v)
			}
			if w >= 40 && (!strings.Contains(v, "^⇧d") || !strings.Contains(v, "answer") && !strings.Contains(v, "view decisions")) {
				t.Errorf("%s at %d names no key: %q", name, w, v)
			}
		}
	}
}

// While serve is away it says so on any session, and names no decision.
func TestTheLineWhileServeIsAway(t *testing.T) {
	m, _ := atRest(t, capsSnap(t, 2, 1), 100)
	m = stripStep(m, Disconnected{})
	if v := view(m); v != "Waiting for Decisions…" {
		t.Errorf("%q", v)
	}
	if strings.Contains(m.View().Content, "inout://strip/") {
		t.Error("it's marked as one session's, so InOut hides it on the others")
	}
}

// The key is the one InOut has for the strip, as its settings say.
func TestTheLineNamesTheRealKey(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	for settings, want := range map[string]string{
		`{}`:       "^⇧d",
		`not json`: "^⇧d",
		`{"keys":{"decisions.session":"ctrl+alt+j"}}`:                       "^⌥j",
		`{"keys":{"decisions.session":"shift+super+x"}}`:                    "⇧⌘x",
		`{"keys":{"decisions.session":""}}`:                                 "^⇧j",
		`{"keys":{"decisions.session":"","focus-down":"alt+n"}}`:            "⌥n",
		`{"keys":{"decisions.session":"","focus-down":""}}`:                 "",
		`{"keys":{"zoom":"ctrl+shift+d"}}`:                                  "^⇧j",
		`{"keys":{"decisions.session":"ctrl+alt+j","zoom":"ctrl+shift+d"}}`: "^⌥j",
	} {
		if err := os.WriteFile(file, []byte(settings), 0o644); err != nil {
			t.Fatal(err)
		}
		key := StripKey(file)
		eq(t, settings, key, want)
		s := capsSnap(t, 2, 0)
		s.StripKey = &key
		m, _ := atRest(t, s, 100)
		if v := view(m); want != "" && !strings.HasSuffix(v, "  "+want+"  answer") || want == "" && !strings.HasSuffix(v, "more") {
			t.Errorf("%s: %q", settings, v)
		}
	}
	eq(t, "no file", StripKey(file+"x"), "^⇧d")
}

// A jump that came to nothing doesn't hold the line: one to a decision that no
// longer waits, one InOut gave no keys for, or one left for another session.
func TestAJumpThatCameToNothingIsForgotten(t *testing.T) {
	t.Cleanup(func() { timeNow = time.Now })
	s := capsSnap(t, 2, 0)
	second := stripTabs(s.Decisions)[1]
	jump := func(id string) Snapshot {
		to := s
		to.View = "decision:" + second.Folder + "/" + id
		return to
	}
	other := sessionSnap()
	other.Tab.ID, other.Session = "t9", "s9"
	other.Decisions, other.StripHolds = other.Decisions[3:], nil

	m, a := atRest(t, s, 100)
	m = stripStep(stripStep(m, jump("d999")), other)
	if m = stepIn(t, m, a); m.(Model).stripSel != listSel {
		t.Errorf("after one that has gone, stepping in elsewhere shows:\n%s", view(m))
	}

	m, _ = atRest(t, s, 100)
	m = stripStep(stripStep(stripStep(m, jump(second.ID)), other), s)
	if v := view(m); !strings.HasPrefix(v, "◆ First") {
		t.Errorf("there and back: %q", v)
	}

	m, _ = atRest(t, s, 100)
	m = stripStep(m, jump(second.ID))
	now := time.Now().Add(time.Minute)
	timeNow = func() time.Time { return now }
	if v := view(stripStep(m, s)); !strings.HasPrefix(v, "◆ First") {
		t.Errorf("a minute later: %q", v)
	}
}

// Words on a decision that stops waiting stay in its draft, and its box goes:
// the line and what opens never differ, and no key goes to a box not drawn.
func TestABoxGoesWithItsDecision(t *testing.T) {
	s := capsSnap(t, 2, 0)
	m, a := atRest(t, s, 100)
	m = typeKeys(t, press(t, stepIn(t, m, a), "l", "t"), "why")
	m = stripStep(m, tea.BlurMsg{})
	gone := s
	gone.Decisions = append([]Decision(nil), s.Decisions...)
	gone.Decisions[1].State = "sent"
	m = stripStep(m, gone)
	line := view(m)
	m = stepIn(t, m, a)
	if _, typing := m.(Model).activeField(); typing || !strings.HasPrefix(line, "◆ First") {
		t.Errorf("the line %q opens:\n%s", line, view(m))
	}
	shown(t, m, "First")

	one := capsSnap(t, 1, 0)
	m, _ = stripModel(t, one)
	m = typeKeys(t, press(t, m, "t"), "why")
	one.Decisions = append([]Decision(nil), one.Decisions...)
	one.Decisions[0].State = "sent"
	m = stripStep(m, one)
	if _, typing := m.(Model).activeField(); typing {
		t.Errorf("typing into nothing:\n%s", view(m))
	}
}

// The box asking why holds an answer the user has given, so it's there to come back to.
func TestTheReasonBoxIsKeptWhileAIsAway(t *testing.T) {
	s := capsSnap(t, 2, 0)
	for i := range 2 {
		s.Decisions[i].Recommendation = &Recommendation{Option: 1, Reason: "it's simpler"}
	}
	for _, keys := range [][]string{{"2", "enter"}, {"x"}} {
		m, a := stripModel(t, s)
		m = press(t, m, keys...)
		if m.(Model).dv.box == nil {
			t.Fatalf("%v opened no box:\n%s", keys, view(m))
		}
		m = stepIn(t, stripStep(m, tea.BlurMsg{}), a)
		if m.(Model).dv.box == nil {
			t.Errorf("%v: the box went:\n%s", keys, view(m))
		}
	}
}

// Once the last one is dealt with the keys go back to Claude, or what the user types
// next would go to the strip. Not from a list the user is reading.
func TestTheKeysGoBackAfterTheLastOne(t *testing.T) {
	for _, on := range []string{"", "S"} {
		s := capsSnap(t, 1, 1)
		m, a := stripModel(t, s)
		if on != "" {
			m = press(t, m, on)
		}
		s.Decisions = append([]Decision(nil), s.Decisions...)
		s.Decisions[0].State = "sent"
		stripStep(m, s)
		if _, left := lastOf(a, "dock-leave"); left != (on == "") {
			t.Errorf("on %q: handed back %v", on, left)
		}
	}
}

func TestTheKeyAsInOutReadsIt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	for k, want := range map[string]string{"cmd+shift+x": "⇧⌘x", "bar x": "^⇧d"} {
		if err := os.WriteFile(file, []byte(`{"keys":{"decisions.session":"`+k+`"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		eq(t, k, StripKey(file), want)
	}
}
