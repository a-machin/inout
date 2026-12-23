package boardview

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The first esc leaves what there is to leave, and InOut isn't told of it.
// The next has nothing to leave, and is sent.
func TestEscThatLeavesSomethingIsntSent(t *testing.T) {
	for name, keys := range map[string][]string{
		"a new card":                  {"a"},
		"a new card with text":        {"a", "Try it"},
		"an open card":                {"enter"},
		"an edit of an open card":     {"enter", "e"},
		"a question on an open card":  {"enter", "d"},
		"an edit":                     {"e"},
		"an empty search box":         {"/"},
		"typing a search":             {"/", "sock"},
		"a search":                    {"/", "sock", "enter"},
		"a search with no card":       {"/", "nowhere", "enter"},
		"the delete question":         {"d"},
		"a new card over a search":    {"/", "sock", "enter", "a"},
		"the question over a search":  {"/", "sock", "enter", "d"},
		"a box saying what's missing": {"a", "enter"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := &fakeServer{cards: sample()}
			m := view(t, srv, 120, 30)
			press(m, keys...)
			for m.typing() || m.reading != "" || m.confirm != "" || m.filter != "" {
				was := plain(m)
				if press(m, "esc"); srv.escs != 0 {
					t.Fatalf("an esc that left something was sent")
				}
				if plain(m) == was {
					t.Fatal("esc left nothing")
				}
			}
			if press(m, "esc"); srv.escs != 1 {
				t.Errorf("an esc with nothing to leave was sent %d times", srv.escs)
			}
		})
	}
}

func TestEscWithNothingToLeaveIsSent(t *testing.T) {
	for name, keys := range map[string][]string{
		"the list": nil, "another card": {"j"}, "a column with no cards": {"l", "l", "l"},
		"half of gg": {"g"}, "a status": {"t"}, "a question answered": {"d", "n"},
	} {
		srv := &fakeServer{cards: sample()}
		m := view(t, srv, 120, 30)
		press(m, keys...)
		for n := 1; n <= 2; n++ {
			if press(m, "esc"); srv.escs != n {
				t.Errorf("%s: after %d escs %d were sent", name, n, srv.escs)
			}
		}
	}
	srv := &fakeServer{}
	if press(view(t, srv, 120, 30), "esc"); srv.escs != 1 {
		t.Errorf("an empty board sent %d", srv.escs)
	}
}

// An InOut without the call refuses it: nothing shows, it isn't tried again
// and no message comes back, so the hints aren't sent again either.
func TestEscRefusedShowsNothing(t *testing.T) {
	srv := &fakeServer{cards: sample(), escErr: errors.New("unknown call esc-unused")}
	m := view(t, srv, 120, 30)
	was := plain(m)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd == nil {
		t.Fatal("esc wasn't sent")
	}
	if msg := cmd(); msg != nil {
		t.Errorf("the view is told %v", msg)
	}
	if plain(m) != was || srv.escs != 1 {
		t.Errorf("sent %d times, and the board is now:\n%s", srv.escs, plain(m))
	}
}

// An esc while a call is out is sent at once. One that will leave a box, up
// or being typed for, isn't.
func TestEscDuringACall(t *testing.T) {
	esc := tea.KeyPressMsg{Code: tea.KeyEscape}
	for _, tt := range []struct {
		name string
		keys []string // before the call
		call tea.KeyPressMsg
		then []string // typed during it
		want int
	}{
		{"a card being sent", nil, tea.KeyPressMsg{Code: 's', Text: "s"}, nil, 1},
		{"a new card begun", nil, tea.KeyPressMsg{Code: 's', Text: "s"}, []string{"a"}, 0},
		{"a new card begun, with no more keys kept", nil, tea.KeyPressMsg{Code: 's', Text: "s"}, append([]string{"a"}, strings.Split(strings.Repeat("x", queueMost), "")...), 0},
		{"a search on", []string{"/", "sock", "enter"}, tea.KeyPressMsg{Code: 's', Text: "s"}, nil, 0},
		{"a new card being added", []string{"a", "Try it"}, tea.KeyPressMsg{Code: tea.KeyEnter}, nil, 0},
	} {
		srv := &fakeServer{cards: sample()}
		m := view(t, srv, 120, 30)
		press(m, tt.keys...)
		_, call := m.Update(tt.call)
		if !m.busy {
			t.Fatalf("%s: no call is out", tt.name)
		}
		press(m, tt.then...)
		_, cmd := m.Update(esc)
		if run(m, cmd); srv.escs != tt.want {
			t.Errorf("%s: sent %d times before the call was answered, want %d", tt.name, srv.escs, tt.want)
		}
		if run(m, call); srv.escs != tt.want {
			t.Errorf("%s: sent %d times once it was, want %d", tt.name, srv.escs, tt.want)
		}
	}
}
