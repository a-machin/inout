package forumview

import (
	"errors"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The esc that goes from the box back to the posts isn't sent to InOut. The
// next has nothing to leave, and is, though what was typed is still there.
func TestEscThatLeavesTheBoxIsntSent(t *testing.T) {
	for name, keys := range map[string][]string{
		"an empty box": {"enter"}, "a post begun": {"hello"}, "another kind": {"enter", "tab"},
		"just posted, the box still up": {"hello", "enter"},
	} {
		srv := &fakeServer{posts: slices.Clone(samplePosts)}
		m := view(t, srv, 60, 8)
		press(m, keys...)
		if !m.writing {
			t.Fatalf("%s: not writing", name)
		}
		if press(m, "esc"); m.writing || srv.escs != 0 {
			t.Errorf("%s: writing %v, sent %d times", name, m.writing, srv.escs)
		}
		if press(m, "esc"); srv.escs != 1 {
			t.Errorf("%s: an esc with nothing to leave was sent %d times", name, srv.escs)
		}
	}
}

func TestEscWithNothingToLeaveIsSent(t *testing.T) {
	for name, keys := range map[string][]string{
		"the posts": nil, "a post further up": {"up", "up"}, "another kind picked": {"tab"},
	} {
		srv := &fakeServer{posts: slices.Clone(samplePosts)}
		m := view(t, srv, 60, 8)
		press(m, keys...)
		for n := 1; n <= 2; n++ {
			if press(m, "esc"); srv.escs != n {
				t.Errorf("%s: after %d escs %d were sent", name, n, srv.escs)
			}
		}
	}
	srv := &fakeServer{}
	if press(view(t, srv, 60, 8), "esc"); srv.escs != 1 {
		t.Errorf("an empty forum sent %d", srv.escs)
	}
}

// An InOut without the call refuses it: nothing shows, it isn't tried again
// and no message comes back, so the hints aren't sent again either.
func TestEscRefusedShowsNothing(t *testing.T) {
	srv := &fakeServer{posts: slices.Clone(samplePosts), escErr: errors.New("unknown call esc-unused")}
	m := view(t, srv, 60, 8)
	was := m.View().Content
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd == nil {
		t.Fatal("esc wasn't sent")
	}
	if msg := cmd(); msg != nil {
		t.Errorf("the view is told %v", msg)
	}
	if m.View().Content != was || srv.escs != 1 {
		t.Errorf("sent %d times, and the forum is now:\n%s", srv.escs, m.View().Content)
	}
}
