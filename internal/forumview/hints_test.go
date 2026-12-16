package forumview

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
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

// linked is a forum whose last post names a decision.
var linked = append(slices.Clone(samplePosts), work.Post{ID: "p5", At: at(11, 40), From: work.From{Key: "main"}, Kind: "decision", Text: "see d201"})

// Each state of the forum sends the keys that work in it, which aren't drawn
// in the forum itself, with no line left empty for them.
func TestHints(t *testing.T) {
	const writing = "⏎ post · tab kind (note) · @1B who it affects · esc back to posts"
	for _, tt := range []struct {
		name  string
		posts []work.Post
		keys  []string
		want  string
		rule  bool // the last line is the rule
	}{
		{"the posts", samplePosts, nil, "type to post · tab kind (note) · ↑/↓ move", true},
		{"a post with a decision", linked, nil, "⏎ open d201 · type to post · tab kind (note) · ↑/↓ move", true},
		{"scrolled up", samplePosts, []string{"up", "up", "up"}, "type to post · tab kind (note) · ↑/↓ move · end newest", true},
		{"another kind", samplePosts, []string{"tab"}, "type to post · tab kind (decision) · ↑/↓ move", true},
		{"no posts", nil, nil, "type to post · tab kind (note)", true},
		{"writing", samplePosts, []string{"Go with 409"}, writing, false},
		{"writing with a decision's post behind", linked, []string{"Go with 409"}, writing, false},
		{"back to the posts", samplePosts, []string{"Go", "esc"}, "type to post · tab kind (note) · ↑/↓ move", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := view(t, &fakeServer{posts: slices.Clone(tt.posts)}, 60, 8)
			press(m, tt.keys...)
			if got := hintText(m); got != tt.want {
				t.Errorf("hints %q, want %q", got, tt.want)
			}
			lines := strings.Split(plain(m), "\n")
			if last := lines[len(lines)-1]; len(lines) != 8 || strings.HasPrefix(last, "──") != tt.rule {
				t.Errorf("%d lines, the last %q; want 8, the last the rule %v", len(lines), last, tt.rule)
			}
			text := strings.Join(strings.Fields(plain(m)), " ")
			for _, h := range m.Hints() {
				verb, _, _ := strings.Cut(h.Label, " ")
				if found := regexp.MustCompile(`(^|\W)` + regexp.QuoteMeta(h.Key) + ` (to )?` + verb).FindString(text); found != "" {
					t.Errorf("it draws %q, which is the bar's", found)
				}
			}
			if found := regexp.MustCompile(`⏎|\besc\b|\benter\b|\btab\b|\bend to\b`).FindString(text); found != "" {
				t.Errorf("it draws %q, which is the bar's", found)
			}
		})
	}
}

// A click on a hint presses a key that does what the hint says, and the
// hints fit what the server takes.
func TestHintsPress(t *testing.T) {
	press1 := func(m *Model, name string) {
		for _, h := range m.Hints() {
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
	open := func(posts []work.Post, keys ...string) (*Model, *fakeServer) {
		srv := &fakeServer{posts: slices.Clone(posts)}
		m := view(t, srv, 60, 8)
		press(m, keys...)
		for _, h := range m.Hints() {
			if len([]rune(h.Key)) > 20 || len([]rune(h.Label)) > 20 {
				t.Errorf("%q is too long for the server", h)
			}
		}
		return m, srv
	}

	m, _ := open(samplePosts)
	if press1(m, "type"); !m.writing || m.box.Value() != "" {
		t.Errorf("type: writing %v with %q", m.writing, m.box.Value())
	}
	press1(m, "tab")
	if kinds[m.kind] != "decision" {
		t.Errorf("tab: the kind is %s", kinds[m.kind])
	}
	if press1(m, "esc"); m.writing {
		t.Error("esc: still writing")
	}
	m, srv := open(samplePosts, "Looks right")
	if press1(m, "⏎"); len(srv.posted) != 1 {
		t.Error("⏎ didn't post")
	}
	m, srv = open(linked)
	if press1(m, "⏎"); len(srv.opened) != 1 {
		t.Error("⏎ didn't open the decision")
	}
	// Enter opens the decision there, so nothing a click can press writes.
	if i := slices.IndexFunc(m.Hints(), func(h protocol.TabHint) bool { return h.Key == "type" }); m.Hints()[i].Press != "" {
		t.Errorf("type presses %q on a post with a decision", m.Hints()[i].Press)
	}
	m, _ = open(samplePosts, "up", "up", "up")
	if press1(m, "end"); m.scroll != 0 {
		t.Error("end didn't go to the newest")
	}
}

// deaf is a forum whose reads fail with err.
type deaf struct {
	*fakeServer
	err error
}

func (d deaf) Read(string) ([]work.Post, error) { return nil, d.err }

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
		for name, cmd := range map[string]tea.Cmd{"a read": m.read(false), "a read after a post": m.read(true), "a post": post()} {
			if a, ok := cmd().(tabprog.Answer); !ok || a.Failed() != (fail != nil) {
				t.Errorf("%s with the error %v: an answer %v", name, fail, ok)
			}
		}
	}
}
