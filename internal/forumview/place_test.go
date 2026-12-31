package forumview

import (
	"encoding/json"
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/work"
)

// swapped is the view a new build has in place of m, from what m carries.
func swapped(t *testing.T, m *Model, srv *fakeServer) *Model {
	t.Helper()
	at, ok := m.carry()
	if !ok {
		t.Fatal("it isn't free to be swapped")
	}
	b, err := json.Marshal(at)
	if err != nil {
		t.Fatal(err)
	}
	var p place
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	next := New(srv, m.colours)
	next.now = m.now
	next.resume(p)
	next.Update(tea.WindowSizeMsg{Width: m.w, Height: m.h}) // before the posts are read
	run(next, next.Init())
	return next
}

// A new build shows just what the old one did.
func TestSwapKeepsThePlace(t *testing.T) {
	for name, do := range map[string]func(*Model){
		"at the top": func(m *Model) {},
		"down the list": func(m *Model) {
			for range 9 {
				press(m, "down")
			}
		},
		"scrolled away from the cursor": func(m *Model) {
			m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
			m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
		},
		"a conversation unfolded": func(m *Model) {
			for i, r := range m.laid().rows {
				if r.kind == rowMore {
					m.setCursor(i)
					press(m, "enter")
					return
				}
			}
			t.Fatal("nothing is folded")
		},
		"a post open":          func(m *Model) { m.show("p10") },
		"a post opened before": func(m *Model) { m.show("p12"); m.close(); press(m, "home") },
		"an empty box up":      func(m *Model) { press(m, "x"); m.box.Reset(); press(m, "tab") },
		"an empty reply":       func(m *Model) { m.show("p10"); press(m, "x"); m.box.Reset() },
	} {
		t.Run(name, func(t *testing.T) {
			m, srv := busyView(t, 100, 14)
			do(m)
			want := m.View().Content
			next := swapped(t, m, srv)
			if got := next.View().Content; got != want {
				t.Errorf("it was\n%s\nand is\n%s", plain(m), plain(next))
			}
			if next.writing != m.writing || next.kind != m.kind || next.replyTo != m.replyTo || next.cursor != m.cursor {
				t.Errorf("writing %v %v, kind %d %d, answering %q %q, on %q %q", m.writing, next.writing, m.kind, next.kind, m.replyTo, next.replyTo, m.cursor, next.cursor)
			}
			if _, ok := next.carry(); !ok {
				t.Error("the new one can't be swapped in its turn")
			}
		})
	}
}

func TestSwapKeepsThePlaceInALongPost(t *testing.T) {
	long := work.Post{ID: "p1", At: at(9, 0), Kind: "note", From: work.From{Key: "1A"}, Summary: "Long"}
	for range 60 {
		long.Text += "A paragraph of its own.\n\n"
	}
	srv := &fakeServer{posts: []work.Post{long}}
	m := view(t, srv, 80, 20)
	m.show("p1")
	m.View()
	press(m, "pgdown", "pgdown")
	want := m.View().Content
	if m.pager.Top() == 0 {
		t.Fatal("it isn't scrolled")
	}
	next := swapped(t, m, srv)
	if next.View().Content != want {
		t.Errorf("it was %d rows down, and is %d", m.pager.Top(), next.pager.Top())
	}
}

// Nothing the user has written is lost: it isn't free until that has gone.
func TestNoSwapWhileSomethingIsHalfWritten(t *testing.T) {
	free := func(m *Model) bool { _, ok := m.carry(); return ok }
	m, srv := busyView(t, 100, 24)
	press(m, "hello")
	if free(m) {
		t.Error("with a post being written")
	}
	press(m, "esc")
	if free(m) {
		t.Error("with a draft left in the box")
	}
	press(m, "y")
	_, send := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if free(m) {
		t.Error("with a post on its way")
	}
	srv.fail = errors.New("no server")
	run(m, send)
	if free(m) {
		t.Error("with a post that came back")
	}
	srv.fail = nil
	press(m, "enter")
	if !free(m) {
		t.Error("it isn't free once it's posted")
	}
	press(m, "again")
	m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if !free(m) {
		t.Error("it isn't free once the box is cleared")
	}
}

// What was there may have gone, and an empty forum has nothing.
func TestSwapToWhatIsNoLongerThere(t *testing.T) {
	m, _ := busyView(t, 100, 14)
	m.show("p10")
	next := swapped(t, m, &fakeServer{posts: busy[:3]})
	if next.open != "" || next.cursorRow() < 0 {
		t.Errorf("open %q, cursor %q", next.open, next.cursor)
	}
	next.View()
	empty := view(t, &fakeServer{}, 80, 20)
	if _, ok := swapped(t, empty, &fakeServer{}).carry(); !ok {
		t.Error("an empty forum can't be swapped twice")
	}
}
