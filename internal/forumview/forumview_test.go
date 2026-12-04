package forumview

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/work"
)

// update rewrites the golden views: go test ./internal/forumview -update
var update = flag.Bool("update", false, "rewrite the golden views in testdata")

// fakeServer is a forum held in memory.
type fakeServer struct {
	mu     sync.Mutex
	posts  []work.Post
	posted []work.Post
	fail   error
}

func (f *fakeServer) Read(since string) ([]work.Post, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.posts
	if i := slices.IndexFunc(f.posts, func(p work.Post) bool { return p.ID == since }); i >= 0 {
		out = f.posts[i+1:]
	}
	return slices.Clone(out), nil
}

func (f *fakeServer) Post(kind, text string, affects []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	p := work.Post{ID: "p" + string(rune('1'+len(f.posts))), From: work.From{Key: "A"}, Kind: kind, Text: text, Affects: affects}
	f.posts = append(f.posts, p)
	f.posted = append(f.posted, p)
	return nil
}

// view is a forum view of srv, w by h, with the theme's colours as InOut
// gives them, that has read the forum.
func view(t *testing.T, srv *fakeServer, w, h int) *Model {
	t.Helper()
	env := map[string]string{}
	for _, kv := range theme.Env(theme.Default()) {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	m := New(srv, ColoursFrom(func(k string) string { return env[k] }))
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	run(m, m.Init())
	return m
}

// run runs cmd and feeds what it gives back to m, leaving timers alone.
func run(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tickMsg, nil:
	case readMsg, postedMsg:
		_, next := m.Update(msg)
		if _, isRead := msg.(readMsg); !isRead {
			run(m, next)
		}
	}
}

// press sends keys to m, running what they give back.
func press(m *Model, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "up":
			msg = tea.KeyPressMsg{Code: tea.KeyUp}
		case "end":
			msg = tea.KeyPressMsg{Code: tea.KeyEnd}
		default:
			for _, r := range k {
				_, cmd := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
				run(m, cmd)
			}
			continue
		}
		_, cmd := m.Update(msg)
		run(m, cmd)
	}
}

// plain is m's view with its colours taken out.
func plain(m *Model) string { return ansi.Strip(m.View().Content) }

func golden(t *testing.T, m *Model, name string) {
	t.Helper()
	got := plain(m)
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("view differs from %s:\n%s\nwant:\n%s", path, got, want)
	}
}

var samplePosts = []work.Post{
	{ID: "p1", From: work.From{Tab: "t1", Key: "main", Title: "SD-616"}, Kind: "decision", Text: "Sessions expire after 30 minutes idle.", Affects: []string{"all"}},
	{ID: "p2", From: work.From{Tab: "t2", Key: "1C1", Title: "Session policy"}, Kind: "contract",
		Text: "The session policy endpoint now returns 409 for an expired policy.\n+ 409 {\"error\":\"policy_expired\"}", Affects: []string{"1B"}},
	{ID: "p3", From: work.From{Key: "InOut"}, Kind: "note", Text: "woke 1B1"},
	{ID: "p4", From: work.From{Key: "A"}, Kind: "question", Text: "Does the sign-in page show why?", Affects: []string{"1B", "1C"}},
}

// Posts show newest last, each with its kind, who wrote it and who it
// affects, then its text, above the line to write in.
func TestForumViewGolden(t *testing.T) {
	srv := &fakeServer{posts: slices.Clone(samplePosts)}
	m := view(t, srv, 60, 16)
	golden(t, m, "forum")

	press(m, "Go with 409 @1B")
	golden(t, m, "forum-writing")
	if c := m.View().Cursor; c == nil || c.Y != 15 || c.X != ansi.StringWidth("note › Go with 409 @1B") {
		t.Fatalf("cursor %+v", c)
	}

	empty := view(t, &fakeServer{}, 60, 6)
	golden(t, empty, "forum-empty")
}

// Enter posts the line as a note from the forum, tab picks another kind
// first, and the post shows once the forum is read again.
func TestForumViewPostsAsA(t *testing.T) {
	srv := &fakeServer{posts: slices.Clone(samplePosts[:1])}
	m := view(t, srv, 60, 16)
	press(m, "i", "Looks right", "enter")
	press(m, "tab", "tab", "tab", "Done here", "enter")
	if len(srv.posted) != 2 || srv.posted[0].Kind != "note" || srv.posted[0].Text != "Looks right" ||
		srv.posted[1].Kind != "status" || srv.posted[1].Text != "Done here" {
		t.Fatalf("posted %+v", srv.posted)
	}
	if len(m.text) != 0 || kinds[m.kind] != "note" {
		t.Fatalf("after posting the line holds %q as a %s", string(m.text), kinds[m.kind])
	}
	if !strings.Contains(plain(m), "status · A\nDone here") {
		t.Fatalf("the post isn't shown:\n%s", plain(m))
	}

	// A post that doesn't go is kept, with why, to try again.
	srv.fail = errors.New("the server isn't running")
	press(m, "Lost?", "enter")
	if string(m.text) != "Lost?" || !strings.Contains(plain(m), "Not posted: the server isn't running") {
		t.Fatalf("after a failed post the line holds %q:\n%s", string(m.text), plain(m))
	}
}

// @ and a key in the text adds it to who the post affects, once each; an
// email address isn't a mention.
func TestForumMentionAddsAffects(t *testing.T) {
	for text, want := range map[string][]string{
		"@1B can you check, and @main":      {"1B", "main"},
		"(@1C1) and @1B, then @1B again":    {"1C1", "1B"},
		"tell a@b.com nothing":              nil,
		"@all: the build is green":          {"all"},
		"no mention here, just an @ alone.": nil,
	} {
		if got := Mentions(text); !slices.Equal(got, want) {
			t.Errorf("Mentions(%q) = %v, want %v", text, got, want)
		}
	}
	srv := &fakeServer{}
	m := view(t, srv, 60, 10)
	press(m, "@1B and @1C: ship it", "enter")
	if len(srv.posted) != 1 || !slices.Equal(srv.posted[0].Affects, []string{"1B", "1C"}) {
		t.Fatalf("posted %+v", srv.posted)
	}
}

// At the bottom, new posts are followed; scrolled up, what A reads stays
// put until end takes them back down.
func TestForumViewFollowsAtTheBottom(t *testing.T) {
	srv := &fakeServer{posts: slices.Clone(samplePosts[:2])}
	m := view(t, srv, 60, 8)
	srv.posts = append(srv.posts, samplePosts[2])
	run(m, m.read())
	if !strings.Contains(plain(m), "woke 1B1") {
		t.Fatalf("a new post wasn't followed:\n%s", plain(m))
	}
	press(m, "up", "up")
	before := plain(m)
	srv.posts = append(srv.posts, samplePosts[3])
	run(m, m.read())
	after := plain(m)
	if strings.Contains(after, "Does the sign-in page") || !strings.Contains(after, "newer posts below") {
		t.Fatalf("scrolled up, a new post moved the view:\n%s", after)
	}
	if strings.Split(before, "\n")[0] != strings.Split(after, "\n")[0] {
		t.Fatalf("the top line moved from %q to %q", strings.Split(before, "\n")[0], strings.Split(after, "\n")[0])
	}
	press(m, "end")
	if !strings.Contains(plain(m), "Does the sign-in page") {
		t.Fatalf("end didn't go to the newest:\n%s", plain(m))
	}
}
