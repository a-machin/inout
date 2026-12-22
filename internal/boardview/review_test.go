package boardview

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/board"
)

// alone is a repo of one project, dec.
func alone() *board.Lanes {
	return &board.Lanes{From: "dec", Lanes: []board.Lane{repo().Lanes[1]}}
}

// A question about a card stays about that card when another project joins the
// repo and the board is opened from there. With one project its cards are
// still drawn without its name.
func TestACardIsTheSameOnceThereAreLanes(t *testing.T) {
	srv := &fakeServer{repo: alone()}
	m := view(t, srv, 120, 40)
	press(m, "j", "d")
	if out := plain(m); !strings.Contains(out, "delete b2? y/n") || strings.Contains(out, "Decisions inside") {
		t.Fatalf("with one project:\n%s", out)
	}
	srv.repo = repo()
	run(m, m.read())
	if ref(m) != "dec/b2" && m.confirm != "dec/b2" {
		t.Fatalf("on %q, asking about %q", ref(m), m.confirm)
	}
	press(m, "y")
	if last := srv.calls[len(srv.calls)-1]; last != "Delete(dec/b2)" {
		t.Fatal(last)
	}
}

func TestAnEditIsSavedOnceThereAreLanes(t *testing.T) {
	srv := &fakeServer{repo: alone()}
	m := view(t, srv, 120, 40)
	press(m, "e", "!")
	srv.repo = repo()
	run(m, m.read())
	press(m, "enter")
	if len(srv.calls) == 0 || !strings.HasPrefix(srv.calls[0], "Update(dec/b1 title=Answer with a number!") {
		t.Fatalf("%v, %q", srv.calls, m.status)
	}
}

// Keys pressed while the archived projects are being read don't act on what
// is about to change place.
func TestShowingArchivedIsWaitedFor(t *testing.T) {
	srv := &fakeServer{repo: repo()}
	m := view(t, srv, 120, 40)
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	press(m, "L")
	if len(srv.calls) != 0 {
		t.Fatalf("%v", srv.calls)
	}
	run(m, cmd)
	if m.busy {
		t.Fatal("still waiting")
	}
}

// Under the last lane a dropped card changes column only.
func TestDropBelowTheLanes(t *testing.T) {
	srv := &fakeServer{repo: repo()}
	m := view(t, srv, 120, 40)
	y := lineOf(t, m, "Record why")
	mouse(m, tea.MouseClickMsg{X: 5, Y: y, Button: tea.MouseLeft})
	mouse(m, tea.MouseReleaseMsg{X: 90, Y: 34, Button: tea.MouseLeft})
	if len(srv.calls) != 1 || srv.calls[0] != "Update(inout/b4 column=done)" {
		t.Fatalf("%v", srv.calls)
	}
}

// A click moves nothing, even if another lane has come under the pointer by
// the time it is let go.
func TestAClickNeverMovesACard(t *testing.T) {
	srv := &fakeServer{repo: repo()}
	m := view(t, srv, 120, 12)
	y := lineOf(t, m, "Record why")
	mouse(m, tea.MouseClickMsg{X: 5, Y: y, Button: tea.MouseLeft})
	mouse(m, tea.MouseWheelMsg{X: 5, Y: y, Button: tea.MouseWheelDown})
	mouse(m, tea.MouseWheelMsg{X: 5, Y: y, Button: tea.MouseWheelDown})
	m.View()
	mouse(m, tea.MouseReleaseMsg{X: 5, Y: y, Button: tea.MouseLeft})
	if len(srv.calls) != 0 {
		t.Fatalf("%v", srv.calls)
	}
}

// What a moved card was called is there in full, however narrow.
func TestWasIsNeverCut(t *testing.T) {
	r := repo()
	r.Lanes[1].Cards[1].Was = "a-project-with-a-long-name-of-its-own/b57"
	m := view(t, &fakeServer{repo: r}, 80, 40)
	if out := strings.Join(strings.Fields(plain(m)), ""); !strings.Contains(out, "b57") {
		t.Fatalf("cut:\n%s", plain(m))
	}
}

// The project picked shows in a very short window.
func TestPickerInAShortWindow(t *testing.T) {
	for h := 6; h < 12; h++ {
		m := view(t, &fakeServer{repo: repo()}, 80, h)
		press(m, "m", "j")
		if !strings.Contains(plain(m), "Weekly improvements") {
			t.Errorf("%d rows:\n%s", h, plain(m))
		}
	}
}
