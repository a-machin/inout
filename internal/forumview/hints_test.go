package forumview

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/work"
)

// hintText is the hints m sends, as the bottom bar writes them.
func hintText(m *Model) string {
	var out []string
	for _, h := range m.Hints() {
		out = append(out, h.Key+" "+h.Label)
	}
	return strings.Join(out, " · ")
}

// Each state of the forum sends the keys that work in it, which aren't drawn
// in the forum itself. The open post's "esc ×" is the way back to click.
func TestHints(t *testing.T) {
	for _, tt := range []struct {
		name string
		keys []string
		want string
	}{
		{"the list", nil, "⏎ open · type to post · tab post as: note · ↑/↓ move"},
		{"further down", []string{"end"}, "⏎ open · type to post · tab post as: note · ↑/↓ move · home newest"},
		{"another kind", []string{"tab"}, "⏎ open · type to post · tab post as: decision · ↑/↓ move"},
		{"writing", []string{"Go with 409"}, "⏎ post · tab post as: note · @1B tell a session · esc back to posts"},
		{"back to the list", []string{"Go", "esc"}, "⏎ open · type to post · tab post as: note · ↑/↓ move"},
		{"a post", []string{"down", "enter"}, "type to reply · ←/→ previous/next · esc back"},
		{"a post with a decision", []string{"enter"}, "⏎ open d202 · type to reply · ←/→ previous/next · esc back"},
		{"replying", []string{"enter", "ok"}, "⏎ post · tab post as: note · @1B tell a session · esc back to the post"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := busyView(t, 80, 10)
			press(m, tt.keys...)
			if got := hintText(m); got != tt.want {
				t.Errorf("hints %q, want %q", got, tt.want)
			}
			if found := regexp.MustCompile(`⏎|\benter\b|\btab\b|\bend to\b`).FindString(plain(m)); found != "" {
				t.Errorf("it draws %q, which is the bar's", found)
			}
		})
	}
	if got := hintText(view(t, &fakeServer{}, 60, 8)); got != "type to post · tab post as: note" {
		t.Errorf("an empty forum's hints are %q", got)
	}
}

// A click on a hint presses a key that does what the hint says, and the
// hints fit what the server takes.
func TestHintsPress(t *testing.T) {
	press1 := func(m *Model, name string) {
		t.Helper()
		for _, h := range m.Hints() {
			if len([]rune(h.Key)) > 20 || len([]rune(h.Label)) > 20 {
				t.Errorf("%q is too long for the server", h)
			}
			if h.Key == name {
				if h.Press == "" || !keys.ValidName(h.Press) {
					t.Errorf("%q presses %q", name, h.Press)
				}
				press(m, h.Press)
				return
			}
		}
		t.Errorf("no hint %q in %q", name, hintText(m))
	}
	m, srv := busyView(t, 80, 10)
	if press1(m, "tab"); kinds[m.kind] != "decision" {
		t.Errorf("tab: the kind is %s", kinds[m.kind])
	}
	if press1(m, "⏎"); m.open != "p13" {
		t.Errorf("⏎ opened %q", m.open)
	}
	if press1(m, "⏎"); len(srv.opened) != 1 {
		t.Error("⏎ didn't open the decision")
	}
	press(m, "right")
	if press1(m, "type"); !m.writing || m.replyTo != "p12" {
		t.Errorf("type: writing %v, answering %q", m.writing, m.replyTo)
	}
	press(m, "ok")
	if press1(m, "⏎"); len(srv.posted) != 1 {
		t.Error("⏎ didn't post")
	}
	if press1(m, "esc"); m.writing || m.open == "" {
		t.Error("esc didn't go back to the post")
	}
	if press1(m, "esc"); m.open != "" {
		t.Error("esc didn't go back to the list")
	}
	press(m, "end")
	if press1(m, "home"); m.top != 0 {
		t.Error("home didn't go to the newest")
	}
	m = view(t, &fakeServer{}, 60, 8)
	if press1(m, "type"); !m.writing {
		t.Error("type didn't start a post in an empty forum")
	}
}

// deaf is a forum whose reads fail with err.
type deaf struct {
	*fakeServer
	err error
}

func (d deaf) Read(string) (work.ForumView, error) { return work.ForumView{}, d.err }

// A read or a post the server didn't answer says so to WithHints, which then
// sends the hints again.
func TestFailedCallsAreAnswers(t *testing.T) {
	for _, fail := range []error{nil, errors.New("no server")} {
		m := view(t, &fakeServer{posts: slices.Clone(samplePosts), fail: fail}, 60, 8)
		m.srv = deaf{m.srv.(*fakeServer), fail}
		post := func() tea.Cmd {
			m.writing = true
			m.box.SetValue("hello")
			_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			return cmd
		}
		for name, cmd := range map[string]tea.Cmd{"a read": m.fetch(false), "a read after a post": m.fetch(true), "a post": post()} {
			if a, ok := cmd().(tabprog.Answer); !ok || a.Failed() != (fail != nil) {
				t.Errorf("%s with the error %v: an answer %v", name, fail, ok)
			}
		}
	}
}
