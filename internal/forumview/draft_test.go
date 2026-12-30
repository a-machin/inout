package forumview

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/work"
)

// A box emptied while writing is for the post that's open now, not the one the
// text before it answered.
func TestEmptiedBoxIsForWhatIsOpen(t *testing.T) {
	for _, empty := range []tea.KeyPressMsg{{Code: 'c', Mod: tea.ModCtrl}, {Code: tea.KeyBackspace}} {
		for _, open := range []string{"p12", ""} {
			m, srv := busyView(t, 100, 24)
			m.show("p10")
			press(m, "x", "esc")
			if m.close(); open != "" {
				m.show(open)
			}
			press(m, "y")
			if m.replyTo != "p10" {
				t.Fatalf("the draft carried on answers %q", m.replyTo)
			}
			m.Update(empty)
			m.Update(empty)
			if !m.writing { // ctrl+c on an empty box is for leaving
				t.Fatal("not writing")
			}
			press(m, "fresh", "enter")
			if len(srv.posted) != 1 || srv.posted[0].ReplyTo != open || srv.posted[0].Text != "fresh" {
				t.Errorf("%v with %q open: posted %+v", empty, open, srv.posted)
			}
		}
	}
}

// A reply that fails while another is being written waits for that one to go,
// and then comes back, still answering its own post.
func TestFailedReplyKeepsItsPost(t *testing.T) {
	m, srv := busyView(t, 100, 24)
	m.show("p10")
	press(m, "to ten")
	_, send := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	press(m, "esc")
	m.show("p12")
	press(m, "to twelve")
	srv.fail = errors.New("timeout")
	run(m, send)
	if m.box.Value() != "to twelve" || !strings.Contains(plain(m), "it comes back after this one") {
		t.Fatalf("the box has %q:\n%s", m.box.Value(), plain(m))
	}
	srv.fail = nil
	press(m, "enter")
	if m.box.Value() != "to ten" || m.replyTo != "p10" {
		t.Fatalf("then it has %q for %q", m.box.Value(), m.replyTo)
	}
	press(m, "enter")
	if got := srv.posted; len(got) != 2 || got[0].ReplyTo != "p12" || got[1].ReplyTo != "p10" || got[1].Text != "to ten" {
		t.Errorf("posted %+v", got)
	}
}

// The poll can bring A's post before the server's answer to it does.
func TestOwnPostComesBeforeItsAnswer(t *testing.T) {
	m, srv := busyView(t, 100, 40)
	press(m, "hello")
	_, send := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	posted := send()
	run(m, m.fetch(false))
	_, next := m.Update(posted)
	run(m, next)
	if m.cursor != srv.posted[0].ID || m.goTo != "" {
		t.Errorf("on %s, still to go to %q", m.cursor, m.goTo)
	}
}

// Another session's word on it doesn't settle what needs the user. Their own does, a
// later one from the session that asked, or a main agent's that it's settled.
func TestWhoSettlesNeedsYou(t *testing.T) {
	asked := busy[12].From
	for name, c := range map[string]struct {
		from work.From
		text string
		want bool
	}{
		"another session":                 {work.From{Tab: "t9", Key: "main"}, "Noted.", true},
		"a main agent, saying so":         {work.From{Tab: "t9", Key: "main"}, "Settled: it's Save.", false},
		"another session, saying so":      {work.From{Tab: "t9", Key: "1C"}, "Settled: it's Save.", true},
		"a main agent that isn't certain": {work.From{Tab: "t9", Key: "main"}, "Not settled yet.", true},
		"the user":                        {work.From{Key: "A"}, "Noted.", false},
		"who asked":                       {asked, "Noted.", false},
	} {
		posts := append(slices.Clone(busy), work.Post{ID: "p15", At: at(11, 0), From: c.from, Kind: "note", Text: c.text, ReplyTo: "p13"})
		m := view(t, &fakeServer{posts: posts, newFrom: "p10"}, 100, 30)
		if got := strings.Contains(plain(m), "NEEDS YOU"); got != c.want {
			t.Errorf("after a word from %s, needs you is %v", name, got)
		}
	}
}

// A huge post, and one with escapes in every field, open like any other.
func TestOddPostsOpen(t *testing.T) {
	esc := "\x1b]0;x\x07\x1b[31m"
	m := view(t, &fakeServer{posts: []work.Post{
		{ID: "p1", Text: strings.Repeat("0123456789abc\n", 17500), Kind: "note"},
		{ID: esc + "p2", Kind: esc + "note", Text: esc + "text", Summary: esc + "sum", Affects: []string{esc}, From: work.From{Key: esc, Title: esc, Home: esc}},
	}}, 80, 20)
	for range 2 {
		press(m, "enter")
		if got := m.View().Content; strings.Contains(got, "\x1b]") || strings.Contains(got, "\x07") || strings.Contains(got, "[31m") {
			t.Errorf("an escape got through: %q", got)
		}
		press(m, "esc", "down")
	}
}
