package boardview

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/board"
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
	next := New(srv, m.colours, m.now)
	next.Drafts = m.Drafts
	next.resume(p)
	next.Update(tea.WindowSizeMsg{Width: m.w, Height: m.h}) // before the board is read
	run(next, next.Init())
	return next
}

// A new build shows just what the old one did.
func TestSwapKeepsThePlace(t *testing.T) {
	for name, do := range map[string]func(*Model){
		"as it opens":       func(m *Model) {},
		"another card":      func(m *Model) { press(m, "right", "down", "down") },
		"the last card":     func(m *Model) { press(m, "G") },
		"scrolled by wheel": func(m *Model) { m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 2, Y: 5}) },
		"a card open":       func(m *Model) { press(m, "down", "enter") },
		"a search":          func(m *Model) { press(m, "/", "a", "enter") },
		"the archived":      func(m *Model) { press(m, "v") },
		"all that's done":   func(m *Model) { press(m, "right", "right", "D") },
	} {
		t.Run(name, func(t *testing.T) {
			srv := &fakeServer{repo: repo()}
			m := view(t, srv, 100, 14)
			do(m)
			want := m.View().Content
			next := swapped(t, m, srv)
			if got := next.View().Content; got != want {
				t.Errorf("it was\n%s\nand is\n%s", plain(m), plain(next))
			}
			if next.col != m.col || next.row != m.row || next.reading != m.reading || next.top != m.top {
				t.Errorf("at %d,%d %q %v, was at %d,%d %q %v", next.col, next.row, next.reading, next.top, m.col, m.row, m.reading, m.top)
			}
			if _, ok := next.carry(); !ok {
				t.Error("the new one can't be swapped in its turn")
			}
		})
	}
}

func TestSwapKeepsThePlaceInLongNotes(t *testing.T) {
	c := card("b1", "Long", board.Todo, "A", 0)
	c.Notes = strings.Repeat("A paragraph of its own.\n\n", 60)
	srv := &fakeServer{cards: []board.Card{c}}
	m := view(t, srv, 80, 20)
	press(m, "enter")
	m.View()
	for range 5 {
		m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	}
	want := m.View().Content
	if m.page.Top() == 0 {
		t.Fatal("it isn't scrolled")
	}
	if next := swapped(t, m, srv); next.View().Content != want {
		t.Errorf("it was %d rows down, and is %d", m.page.Top(), next.page.Top())
	}
}

// failing is Drafts that can't be written.
type failing struct{ noDrafts }

func (failing) Save(Draft) error { return errors.New("disk full") }

// Nothing the user has typed or begun is lost: it isn't free until that is done.
func TestNoSwapWhileSomethingIsUp(t *testing.T) {
	free := func(m *Model) bool { _, ok := m.carry(); return ok }
	for name, keys := range map[string][]string{
		"a new card":          {"a", "x"},
		"an edit":             {"e"},
		"the search":          {"/", "x"},
		"the delete question": {"enter", "d"},
		"the first g of gg":   {"g"},
	} {
		m := view(t, &fakeServer{cards: sample()}, 100, 24)
		if !free(m) {
			t.Fatal("it isn't free as it opens")
		}
		press(m, keys...)
		if free(m) {
			t.Errorf("free with %s", name)
		}
	}
	m := view(t, &fakeServer{cards: sample()}, 100, 24)
	m.Update(tea.KeyPressMsg{Code: 'L', Text: "L"}) // its call is out
	if free(m) {
		t.Error("free with a call out")
	}
	// Lanes that keep their places a while would be in others in the new one.
	m = view(t, &fakeServer{cards: sample()}, 100, 24)
	if m.got.Lanes = append(slices.Clone(m.got.Lanes), board.Lane{Project: "another"}); free(m) {
		t.Error("free with the lanes in places they had before")
	}
	// A draft in its file stays there, and is there for the new build. One that
	// couldn't be written is only here.
	for _, c := range []struct {
		drafts Drafts
		want   bool
	}{{draftDir(t.TempDir()), true}, {failing{}, false}} {
		srv := &fakeServer{cards: sample()}
		m := view(t, srv, 100, 24)
		m.Drafts = c.drafts
		press(m, "a", "half a card", "esc")
		if free(m) != c.want {
			t.Errorf("with a draft in %T it's free: %v", c.drafts, !c.want)
		}
		if c.want {
			if next := swapped(t, m, srv); !strings.Contains(plain(next), "half a card") {
				t.Errorf("the draft has gone:\n%s", plain(next))
			}
		}
	}
}

func TestSwapToACardThatHasGone(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 100, 24)
	press(m, "enter")
	next := swapped(t, m, &fakeServer{cards: sample()[2:]})
	if next.reading != "" || !strings.Contains(plain(next), "no longer on the board") {
		t.Errorf("reading %q:\n%s", next.reading, plain(next))
	}
}
