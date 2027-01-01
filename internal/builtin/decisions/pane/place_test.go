package pane

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	oldTab = "00000000000000aa"
	newTab = "00000000000000bb"
)

// placedPane is a pane in tab that keeps its place under data, and goes on from
// the one before, as Run makes it.
func placedPane(t *testing.T, a *acts, data, tab, before string) tea.Model {
	t.Helper()
	file := placeFile(data, tab)
	m := New(Config{Act: a.act, Data: data, Place: file})
	if p := takePlace(data, before, file, time.Now()); p != nil || before != "" {
		m = m.startedAgain(p)
	}
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	return sized
}

// clockAt is the pane's clock, moved on by calling it.
func clockAt(t *testing.T) (pass func(time.Duration)) {
	now := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	timeNow = func() time.Time { return now }
	t.Cleanup(func() { timeNow = time.Now })
	return func(d time.Duration) { now = now.Add(d) }
}

// InOut starting again gives the window a new pane: it stays on every session, and
// on the row the ring was on, though serve's first snapshot has nothing yet.
func TestANewPaneStaysOnEverySession(t *testing.T) {
	data := t.TempDir()
	m := placedPane(t, &acts{}, data, oldTab, "")
	m, _ = m.Update(snapshot())
	m = press(t, m, "tab", "down")
	ring := m.(Model).everyRing
	if ring == "row:/d31" {
		t.Fatalf("the ring didn't move from %q", ring)
	}

	m = placedPane(t, &acts{}, data, newTab, oldTab)
	m, _ = m.Update(Snapshot{})
	m, _ = m.Update(snapshot())
	if v := view(m); !strings.HasPrefix(v, "Decisions · every session") {
		t.Errorf("view:\n%s", v)
	}
	eq(t, "ring", m.(Model).everyRing, ring)

	// It's there for the next one too, whether the window heard of this pane or not,
	// and for this one's own program started again.
	for _, c := range [][2]string{{"00000000000000cc", newTab}, {"00000000000000dd", oldTab}, {newTab, oldTab}} {
		m = placedPane(t, &acts{}, data, c[0], c[1])
		m, _ = m.Update(snapshot())
		eq(t, "ring in "+c[0]+" after "+c[1], m.(Model).everyRing, ring)
	}
}

// A decision that was open is open again with its option highlighted, and what was
// being typed as the last pane went can't answer it.
func TestANewPaneOpensTheDecisionAndHoldsKeysBack(t *testing.T) {
	pass := clockAt(t)
	data := t.TempDir()
	m := placedPane(t, &acts{}, data, oldTab, "")
	m, _ = m.Update(snapshot())
	m = press(t, m, "tab", "enter")
	was := m.(Model)
	if was.screen != screenDecision {
		t.Fatalf("no decision open:\n%s", view(m))
	}
	m = press(t, m, "down")
	at := m.(Model).dv.highlight

	a := &acts{}
	m = placedPane(t, a, data, newTab, oldTab)
	// Serve has the decisions before it knows which tab the window is on.
	m, _ = m.Update(Snapshot{Every: snapshot().Every})
	m, _ = m.Update(snapshot())
	now := m.(Model)
	eq(t, "screen", now.screen, screenDecision)
	eq(t, "decision", now.dv.dec.ID, was.dv.dec.ID)
	eq(t, "highlight", now.dv.highlight, at)
	m = press(t, m, "1", "enter")
	eq(t, "sent before a pause", len(a.got), 0)
	if v := view(m); !strings.Contains(v, "InOut has just started again") {
		t.Errorf("nothing says why the keys did nothing:\n%s", v)
	}
	pass(2 * time.Second)
	m = press(t, m, "b")
	eq(t, "screen after b", m.(Model).screen, screenList)
}

// One that has gone meanwhile leaves the pane on its list.
func TestANewPaneWithTheDecisionGone(t *testing.T) {
	data := t.TempDir()
	m := placedPane(t, &acts{}, data, oldTab, "")
	m, _ = m.Update(snapshot())
	press(t, m, "tab", "enter")
	s := snapshot()
	s.Every, s.Decisions = s.Every[1:], nil
	m = placedPane(t, &acts{}, data, newTab, oldTab)
	m, _ = m.Update(s)
	eq(t, "screen", m.(Model).screen, screenList)
	eq(t, "every", m.(Model).every, true)
	eq(t, "nothing left to go back to", m.(Model).resuming == nil, true)
}

// What the user asked for wins over where the last pane was.
func TestANewPaneSentToEverySessionGoesThere(t *testing.T) {
	data := t.TempDir()
	m := placedPane(t, &acts{}, data, oldTab, "")
	m, _ = m.Update(snapshot())
	press(t, m, "tab", "enter")
	s := snapshot()
	s.View = "every"
	m = placedPane(t, &acts{}, data, newTab, oldTab)
	m, _ = m.Update(s)
	eq(t, "screen", m.(Model).screen, screenList)
	eq(t, "every", m.(Model).every, true)
}

// The box of a half-written answer is open again, so going on with it after a pause
// types there, where the same letters would be commands.
func TestANewPaneOpensTheBoxAgain(t *testing.T) {
	pass := clockAt(t)
	data := t.TempDir()
	snap := snapshot()
	snap.Every[0].Tabs[0].Decisions[0].Folder = t.TempDir() // where its draft is saved
	m := placedPane(t, &acts{}, data, oldTab, "")
	m, _ = m.Update(snap)
	m = press(t, m, "tab", "enter")
	was := m.(Model)
	n := somethingElseNumber(was.dv.dec)
	was = was.pickOption(n)
	m, _ = was.choose(n)
	m = press(t, m, "x")
	if b := m.(Model).dv.box; b == nil || b.kind != "text" {
		t.Fatalf("no box is open: %+v", b)
	}

	a := &acts{}
	m = placedPane(t, a, data, newTab, oldTab)
	m, _ = m.Update(snap)
	m = press(t, m, "p") // dropped
	pass(2 * time.Second)
	m = press(t, m, "p", "s")
	eq(t, "nothing sent", len(a.got), 0)
	now := m.(Model)
	if b := now.dv.box; b == nil || b.kind != "text" || b.option != n {
		t.Fatalf("the box isn't open: %+v", b)
	}
	if text := now.openField(answerKey(now.dv.dec)).text(); text != "xps" {
		t.Errorf("the box holds %q", text)
	}
}

// A pane that took another's place holds keys back though the last one left no place.
func TestANewPaneWithNoPlaceHoldsKeysBack(t *testing.T) {
	pass := clockAt(t)
	a := &acts{}
	m := placedPane(t, a, t.TempDir(), newTab, oldTab)
	m, _ = m.Update(Snapshot{})
	m, _ = m.Update(snapshot())
	m = press(t, m, "p")
	eq(t, "put aside", len(a.got), 0)
	pass(2 * time.Second)
	press(t, m, "tab")
	// One the user opened takes them at once.
	m = placedPane(t, a, t.TempDir(), newTab, "")
	m, _ = m.Update(snapshot())
	m = press(t, m, "tab")
	eq(t, "every", m.(Model).every, true)
}

// Serve can know the window's tab before the session in it. The pause holds over that.
func TestThePauseHoldsAsTheSessionIsFound(t *testing.T) {
	pass := clockAt(t)
	data := t.TempDir()
	m := placedPane(t, &acts{}, data, oldTab, "")
	m, _ = m.Update(snapshot())
	press(t, m, "tab", "enter")
	a := &acts{}
	m = placedPane(t, a, data, newTab, oldTab)
	s := snapshot()
	s.Session = ""
	m, _ = m.Update(s)
	m, _ = m.Update(snapshot())
	m = press(t, m, "1", "enter")
	eq(t, "sent", len(a.got), 0)
	eq(t, "screen", m.(Model).screen, screenDecision)
	pass(2 * time.Second)
	m = press(t, m, "b")
	eq(t, "screen after the pause", m.(Model).screen, screenList)
}

// A key dropped before serve knows the tab leaves the place as it was.
func TestADroppedKeyKeepsThePlace(t *testing.T) {
	clockAt(t)
	data := t.TempDir()
	m := placedPane(t, &acts{}, data, oldTab, "")
	m, _ = m.Update(snapshot())
	press(t, m, "tab", "enter")
	m = placedPane(t, &acts{}, data, newTab, oldTab)
	m, _ = m.Update(Snapshot{})
	press(t, m, "b")
	m = placedPane(t, &acts{}, data, "00000000000000cc", newTab)
	m, _ = m.Update(snapshot())
	eq(t, "screen", m.(Model).screen, screenDecision)
}

// A pane's own place comes before the one it took over, as its program may have been
// started again since.
func TestAPanesOwnPlaceComesFirst(t *testing.T) {
	data := t.TempDir()
	for tab, ring := range map[string]string{oldTab: "row:/d31", newTab: "row:/d32"} {
		if !writePlace(placeFile(data, tab), []byte(`{"every":true,"everyRing":"`+ring+`"}`)) {
			t.Fatal("it wasn't written")
		}
	}
	if p := takePlace(data, oldTab, placeFile(data, newTab), time.Now()); p == nil || p.EveryRing != "row:/d32" {
		t.Errorf("it took %+v", p)
	}
}

func TestPlacesNobodyCameBackForGo(t *testing.T) {
	data := t.TempDir()
	old := placeFile(data, oldTab)
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	takePlace(data, "", placeFile(data, newTab), now)
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("one from today went: %v", err)
	}
	takePlace(data, "", placeFile(data, newTab), now.Add(placesFor+time.Hour))
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("one from long ago is still there: %v", err)
	}
	if f := placeFile(data, "../x"); f != "" {
		t.Errorf("a name that's no tab's has the file %q", f)
	}
}
