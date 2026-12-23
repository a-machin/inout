package forumview

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The esc that goes from the box back to the posts isn't sent to InOut. The
// next has nothing to leave, and is, though what was typed is still there.
func TestEscThatLeavesTheBoxIsntSent(t *testing.T) {
	for name, keys := range map[string][]string{
		"an empty box": nil, "a post begun": {"hello"}, "another kind": {"tab"},
		"just posted, the box still up": {"hello", "enter"},
	} {
		srv := &fakeServer{posts: slices.Clone(samplePosts)}
		m := view(t, srv, 60, 8)
		click(m, 5, 7) // on the last line, which starts a post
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
		"the posts": nil, "a post further down": {"down", "down"}, "another kind picked": {"tab"},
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

// A post left half written is still there to see after esc, dimmed on the row
// under the rule, and typing or a click goes on with it.
func TestDraftShowsAfterEsc(t *testing.T) {
	last := func(m *Model) string {
		lines := strings.Split(plain(m), "\n")
		return strings.TrimSpace(lines[len(lines)-1])
	}
	for _, on := range []string{"typing", "a click"} {
		m := view(t, &fakeServer{}, 60, 12)
		press(m, "half a post", "esc")
		if got := last(m); got != "draft › half a post" {
			t.Fatalf("after esc the last row is %q", got)
		}
		if n := len(strings.Split(plain(m), "\n")); n != 12 {
			t.Errorf("%d rows drawn, want 12", n)
		}
		if on == "typing" {
			press(m, "s")
		} else {
			click(m, 3, 11)
			press(m, "s")
		}
		if got := last(m); !strings.Contains(got, "half a posts") || strings.Contains(got, "draft") {
			t.Errorf("%s: the last row is %q", on, got)
		}
	}
	m := view(t, &fakeServer{}, 30, 12)
	m.Update(tea.PasteMsg{Content: "one line that is longer than the view\nand a second"})
	press(m, "esc")
	if got := last(m); !strings.HasPrefix(got, "draft › one line") || !strings.HasSuffix(got, "…") {
		t.Errorf("a long draft's row is %q", got)
	}
	m = view(t, &fakeServer{}, 60, 12)
	press(m, "esc")
	if strings.Contains(plain(m), "draft") {
		t.Error("a draft shows with nothing written")
	}
}

// ctrl+c clears a post left half written, seen or not, and only then quits.
func TestCtrlCClearsADraftLeftWithEsc(t *testing.T) {
	m := view(t, &fakeServer{}, 60, 12)
	press(m, "half a post", "esc")
	interrupt := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	if _, cmd := m.Update(interrupt); cmd != nil || m.box.Value() != "" {
		t.Fatalf("cmd %v, box %q", cmd != nil, m.box.Value())
	}
	if _, cmd := m.Update(interrupt); cmd == nil {
		t.Fatal("the next ctrl+c didn't quit")
	}
}

// A post that fails after A has begun another is kept along with it.
func TestFailedPostIsKeptWithWhatCameAfter(t *testing.T) {
	m := view(t, &fakeServer{}, 60, 12)
	press(m, "first post")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}) // the answer comes below
	press(m, "next")
	m.Update(postedMsg{draft: draft{kind: "note", text: "first post"}, err: errors.New("timeout")})
	if got := m.box.Value(); got != "first post\nnext" {
		t.Fatalf("the box has %q", got)
	}
}
