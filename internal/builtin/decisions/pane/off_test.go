package pane

import (
	"strings"
	"testing"
)

func offSnap() Snapshot {
	s := overlayFixture()
	gone := od("d50", "Old question", impact("hard-to-undo"))
	gone.Session = "E"
	s.Overlay.Groups = append(s.Overlay.Groups,
		OverlayGroup{Session: "E", Closed: true, Off: OffEnded, Name: "Old session", Decisions: []Decision{gone, od("d51", "Older question")}},
		OverlayGroup{Session: "F", Closed: true, Off: OffArchived, Name: "Shelved", Decisions: []Decision{od("d60", "Shelved question")}})
	s.Overlay.Off = map[string]string{"E": OffEnded, "F": OffArchived}
	return s
}

func offBoard(t *testing.T, s Snapshot) (tm OverlayModel, a *acts) {
	t.Helper()
	m, a := overlay(t, 140, s)
	o := m.(OverlayModel)
	o.board = true
	return o.settle(), a
}

func TestOffDecisionsAreFoldedAtTheBottom(t *testing.T) {
	for _, board := range []bool{false, true} {
		m, a := overlay(t, 140, offSnap())
		if board {
			m, a = offBoard(t, offSnap())
		}
		v := view(m)
		for _, want := range []string{"▸ Session ended (2)", "▸ Archived project (1)"} {
			if !strings.Contains(v, want) {
				t.Errorf("board %v: no %q:\n%s", board, want, v)
			}
		}
		if strings.Contains(v, "Old question") || strings.Contains(v, "Shelved question") {
			t.Errorf("board %v: not folded:\n%s", board, v)
		}
		if strings.Index(v, "Session ended") < strings.Index(v, "Cache the store") {
			t.Errorf("board %v: not at the bottom:\n%s", board, v)
		}
		for m.(OverlayModel).ring != foldStop(OffEnded) {
			before := m.(OverlayModel).ring
			if m, _ = ovPress(t, m, "down"); m.(OverlayModel).ring == before {
				t.Fatalf("board %v: down never gets to it", board)
			}
		}
		m, _ = ovPress(t, m, "s", "x", "1")
		if len(a.got) != 0 || m.(OverlayModel).panel != nil {
			t.Errorf("board %v: a key about a decision did something on the fold: %+v", board, a.got)
		}
		m, _ = ovPress(t, m, "enter")
		if v = view(m); !strings.Contains(v, "▾ Session ended (2)") || !strings.Contains(v, "Old question") || strings.Contains(v, "Shelved question") {
			t.Errorf("board %v: enter didn't open it alone:\n%s", board, v)
		}
		m, _ = ovPress(t, m, "down", "x")
		want := Action{Do: "withdraw", Folder: "/f/d50", ID: "d50", Reason: "out of date: session ended"}
		if got := lastAct(t, a); got.Do != want.Do || got.ID != want.ID || got.Folder != want.Folder || got.Reason != want.Reason {
			t.Errorf("board %v: x sent %+v", board, got)
		}
		m, _ = ovPress(t, m, "up", "enter")
		if v = view(m); strings.Contains(v, "Old question") {
			t.Errorf("board %v: enter didn't fold it:\n%s", board, v)
		}
	}
}

func TestOnlyOffDecisionsLeft(t *testing.T) {
	s := offSnap()
	s.Overlay.Groups, s.Overlay.Calls = s.Overlay.Groups[3:], nil
	m, _ := overlay(t, 140, s)
	if v := view(m); !strings.Contains(v, "Nothing waiting for you.") || !strings.Contains(v, "Session ended (2)") {
		t.Errorf("waiting:\n%s", v)
	}
	b, _ := offBoard(t, s)
	if v := view(b); !strings.Contains(v, boardNothing) || strings.Contains(v, "◆3") {
		t.Errorf("board:\n%s", v)
	}
}

// A forum link to one opens it, and b goes back to its row.
func TestAFoundOffDecisionOpensItsGroup(t *testing.T) {
	m, _ := overlay(t, 140, offSnap())
	o := m.(OverlayModel).openFound("", "d60", "", "")
	if o.panel == nil {
		t.Fatal("not opened")
	}
	back, _ := ovPress(t, o, "b")
	if v := view(back); !strings.Contains(v, "› ◇ d60") {
		t.Errorf("back on:\n%s", v)
	}
}

func TestTheDashboardTagsWhatIsOff(t *testing.T) {
	mk := func(id, group, session string) DashDecision {
		return DashDecision{Repo: "inout", Decision: Decision{ID: id, Title: "T " + id, Group: group, Session: session, State: "open", Section: "needs-you",
			Folder: "/f/inout-1", CreatedAt: overlayNow.Format("2006-01-02T15:04:05Z07:00")}}
	}
	m := NewDash(Theme{}, nil)
	m.width, m.height, m.sized = 120, 30, true
	next, _ := m.Update(DashLoaded{Decisions: []DashDecision{mk("d1", "Gone work", "E"), mk("d2", "Shelved work", "F"), mk("d3", "Mixed work", "E"), mk("d4", "Mixed work", "A")}})
	m = next.(DashModel).withOff(map[string]string{"E": OffEnded, "F": OffArchived})
	tags := map[string]string{}
	for _, w := range m.works {
		tags[w.Group] = w.Off()
	}
	eq(t, "tags", tags, map[string]string{"Gone work": OffEnded, "Shelved work": OffArchived, "Mixed work": ""})
	for _, r := range m.leftRows() {
		if strings.Contains(r.text, "Shelved") && r.count != "archived 1" {
			t.Errorf("count %q", r.count)
		}
	}
	for _, w := range m.works {
		m.workKey = w.Key()
		v := view(m)
		if has := strings.Contains(v, "Not answered · "); !has {
			t.Errorf("%s has no tag on its decision:\n%s", w.Group, v)
		}
	}
	m = m.withOff(nil)
	if v := view(m); strings.Contains(v, "Not answered") || strings.Contains(v, "session ended") {
		t.Errorf("still tagged:\n%s", v)
	}
}
