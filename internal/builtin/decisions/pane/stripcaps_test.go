package pane

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Claude's calls and the session's list are keys at the end of the row of
// tabs, not tabs.

// capsSnap is a session with waiting decisions waiting, calls of Claude's calls
// and two answered.
func capsSnap(t *testing.T, waiting, calls int) Snapshot {
	t.Helper()
	s := twoTabs()
	s.Total = 78
	s.Decisions = s.Decisions[:waiting]
	one := 1
	for i := range calls {
		d := od([]string{"d81", "d82"}[i], "A call", state("sent"), func(d *Decision) {
			d.Session, d.Section, d.DecidedBy, d.Folder = s.Session, "claudes-call", "claude", "/calls"
			d.Answer, d.Options = &Answer{Option: &one}, openOptions()
		})
		s.Decisions, s.Calls = append(s.Decisions, d), append(s.Calls, Call{Decision: d})
	}
	for _, id := range []string{"d91", "d92"} {
		s.Decisions = append(s.Decisions, od(id, "Answered "+id, state("sent"), answered(1), func(d *Decision) { d.Session, d.Folder = s.Session, "/old" }))
	}
	return s
}

func onDecision(t *testing.T, when string, m tea.Model, title string) {
	t.Helper()
	nm := m.(Model)
	if nm.screen != screenDecision || nm.dv.call || nm.dv.dec.Title != title {
		t.Errorf("%s: screen %d, call %v, on %q, want %q", when, nm.screen, nm.dv.call, nm.dv.dec.Title, title)
	}
}

func onScreen(t *testing.T, when string, m tea.Model, want screen) {
	t.Helper()
	if got := m.(Model).screen; got != want {
		t.Errorf("%s: screen %d, want %d:\n%s", when, got, want, view(m))
	}
}

func TestHAndLNeverLandOnTheCallsOrTheList(t *testing.T) {
	for _, keys := range [][2]string{{"h", "l"}, {"left", "right"}} {
		m, _ := stripModel(t, capsSnap(t, 2, 2))
		m = press(t, m, keys[1])
		onDecision(t, keys[1], m, "Second")
		m = press(t, m, keys[1], keys[1], keys[1])
		onDecision(t, keys[1]+" at the end", m, "Second")
		m = press(t, m, keys[0], keys[0], keys[0])
		onDecision(t, keys[0]+" at the start", m, "First")
	}
	m, a := stripModel(t, capsSnap(t, 2, 2))
	m = press(t, m, "C")
	m = press(t, m, "h", "l")
	onScreen(t, "h and l on the calls", m, screenCalls)
	if _, ok := lastOf(a, "hide"); ok {
		t.Error("h hid it")
	}
}

func TestCAndSOpenTheirListsAndGoBack(t *testing.T) {
	for _, c := range []struct {
		key string
		on  screen
	}{{"C", screenCalls}, {"S", screenSession}} {
		for _, back := range []string{"b", "esc", c.key} {
			m, a := stripModel(t, capsSnap(t, 2, 2))
			m = press(t, m, "l", "1", c.key)
			onScreen(t, c.key, m, c.on)
			if hs := hintsOf(m); !strings.Contains(hs, "b back") || strings.Contains(hs, "esc") {
				t.Errorf("%s: hints %s", c.key, hs)
			}
			m = press(t, m, back)
			onDecision(t, c.key+" then "+back, m, "Second")
			eq(t, "still picked", m.(Model).dv.highlight, 1)
			if _, left := lastOf(a, "dock-leave"); left {
				t.Errorf("%s then %s left the strip", c.key, back)
			}
		}
	}
	// From one to the other, back is still the decision.
	m, _ := stripModel(t, capsSnap(t, 2, 2))
	m = press(t, m, "l", "C", "S")
	onScreen(t, "C then S", m, screenSession)
	onDecision(t, "C, S, b", press(t, m, "b"), "Second")
}

// The tabs don't move as a list opens, so a second click is on the same one.
func TestTheTabsStayWhereTheyAreOnAList(t *testing.T) {
	m, _ := stripModel(t, capsSnap(t, 2, 2))
	at := func(m tea.Model) int { return strings.Index(row0(m), "First") }
	if was, now := at(m), at(press(t, m, "S")); was != now {
		t.Errorf("First went from %d to %d", was, now)
	}
}

// One opened from a list goes back to the list first.
func TestBackIsOneStepAtATime(t *testing.T) {
	for _, back := range []string{"b", "esc"} {
		m, _ := stripModel(t, capsSnap(t, 2, 2))
		m = press(t, m, "C", "enter")
		if !m.(Model).callOpen() {
			t.Fatalf("no call open:\n%s", view(m))
		}
		m = press(t, m, back)
		onScreen(t, "a call, "+back, m, screenCalls)
		onDecision(t, "and again", press(t, m, back), "First")
		m = press(t, m, "S", "j", "j", "j", "j", "enter")
		if _, reading := m.(Model).listOpen(); !reading {
			t.Fatalf("not reading:\n%s", view(m))
		}
		m = press(t, m, back)
		onScreen(t, "reading, "+back, m, screenSession)
		if _, reading := m.(Model).listOpen(); reading {
			t.Errorf("%s stayed on the one being read", back)
		}
	}
	m, _ := stripModel(t, capsSnap(t, 2, 2))
	onDecision(t, "C over an open call", press(t, m, "C", "enter", "C"), "First")
}

func TestCAndSAreTypedInABox(t *testing.T) {
	m, _ := stripModel(t, capsSnap(t, 2, 2))
	m = resize(m, 160, 30)
	m = press(t, m, "3")
	if _, typing := m.(Model).activeField(); !typing {
		t.Fatalf("no box:\n%s", view(m))
	}
	m = press(t, m, "C", "S")
	onDecision(t, "typing", m, "First")
	rowWith(t, m, "CS")
	m = clickText(t, m, "this session's list")
	onDecision(t, "a click while typing", m, "First")
	if strings.Contains(view(m), "CSS") {
		t.Errorf("the click was typed:\n%s", view(m))
	}
}

func TestTheCapsCanBeClickedAndCount(t *testing.T) {
	m, _ := stripModel(t, capsSnap(t, 2, 1))
	m = resize(m, 160, 30)
	row := row0(m)
	if !strings.Contains(row, " C  Claude's calls 1") || !strings.Contains(row, " S  this session's list 5") || !strings.HasSuffix(row, " D  all decisions") {
		t.Fatalf("row %q", row)
	}
	onScreen(t, "calls", clickText(t, m, "Claude's calls"), screenCalls)
	onScreen(t, "list", clickText(t, m, "this session's list"), screenSession)
	eq(t, "D", pressAt(m.(Model).screenLines(), DisplayWidth(row)-2, 0), "D")
	if row := row0(onlyModel(stripModel(t, capsSnap(t, 2, 0)))); strings.Contains(row, "calls") || !strings.Contains(row, " S ") {
		t.Errorf("with no calls: %q", row)
	}
	none, _ := stripModel(t, capsSnap(t, 2, 0))
	onDecision(t, "C with no calls", press(t, none, "C"), "First")
}

func onlyModel(m tea.Model, _ *acts) tea.Model { return m }

// At 80 columns the caps are there with the open decision's whole tab, and the
// row fits at any width.
func TestTheCapsFit(t *testing.T) {
	s := capsSnap(t, 2, 2)
	s.Decisions[0].Title = strings.Repeat("a long name ", 9)
	m, _ := stripModel(t, s)
	for w := 12; w < 230; w++ {
		m = resize(m, w, 20)
		row := row0(m)
		if DisplayWidth(row) > w {
			t.Errorf("at %d the row is %d", w, DisplayWidth(row))
		}
		if w < 78 {
			continue
		}
		for _, want := range []string{"a long name", " C  ", " S  ", " D ", "1 of 2"} {
			if !strings.Contains(row, want) {
				t.Errorf("at %d no %q: %q", w, want, row)
			}
		}
	}
}

// With nothing waiting the line says so, with the same keys.
func TestNothingWaitingKeepsTheKeys(t *testing.T) {
	m, a := stripModel(t, Snapshot{Tab: Tab{ID: "t9"}})
	s := capsSnap(t, 0, 1)
	s.View = "open"
	m = stripStep(m, s)
	m = resize(m, 100, 1)
	if v := view(m); !strings.HasPrefix(v, "Nothing waiting from this session") || !strings.Contains(v, " C  ") || !strings.Contains(v, " S  ") || !strings.Contains(v, " D  ") {
		t.Fatalf("line %q", v)
	}
	m = resize(press(t, m, "S"), 100, 20)
	onScreen(t, "S", m, screenSession)
	m = press(t, m, "S")
	if v := view(m); !strings.HasPrefix(v, "Nothing waiting") {
		t.Errorf("S again: %q", v)
	}
	onScreen(t, "C", press(t, m, "C"), screenCalls)
	_, cmd := press(t, m, "S").Update(key("esc"))
	run(cmd)
	if _, left := lastOf(a, "dock-leave"); !left {
		t.Error("esc with no decision to go back to stayed")
	}
}

// With vim keys off h moves nothing in the strip, and doesn't hide the pane.
func TestHWithoutVimHidesNothing(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"vim":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, on := range []string{"", "C", "S"} {
		m, a := stripModel(t, capsSnap(t, 2, 1))
		nm := m.(Model)
		nm.cfg.Settings = file
		m = tea.Model(nm)
		if on != "" {
			m = press(t, m, on)
		}
		_, cmd := m.Update(key("h"))
		run(cmd)
		if _, hid := lastOf(a, "hide"); hid {
			t.Errorf("on %q h hid it", on)
		}
	}
}
