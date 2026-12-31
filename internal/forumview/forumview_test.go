package forumview

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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

	newFrom string
	told    map[string]work.Told
	goTo    string // given once
	said    string // after the id of a post

	opened   [][3]string // plugin, space, arg of each OpenSpace
	openErr  error
	pathWait chan struct{} // ProjectPath blocks until this is closed

	escs   int // the times EscUnused was called
	escErr error
}

// EscUnused counts the escs the view had no use for. It's kept out of what
// else was called.
func (f *fakeServer) EscUnused() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.escs++
	return f.escErr
}

func (f *fakeServer) OpenSpace(plugin, space, arg string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, [3]string{plugin, space, arg})
	return f.openErr
}

func (f *fakeServer) ProjectPath() (string, error) {
	if f.pathWait != nil {
		<-f.pathWait
	}
	return "", errors.New("no project")
}

func (f *fakeServer) Read(since string) (work.ForumView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.posts
	if i := slices.IndexFunc(f.posts, func(p work.Post) bool { return p.ID == since }); i >= 0 {
		out = f.posts[i+1:]
	}
	goTo := f.goTo
	f.goTo = ""
	return work.ForumView{Posts: slices.Clone(out), NewFrom: f.newFrom, GoTo: goTo, Told: f.told}, nil
}

func (f *fakeServer) Post(kind, text string, affects []string, replyTo string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return "", f.fail
	}
	p := work.Post{ID: fmt.Sprint("p", len(f.posts)+1), At: clock.Unix(), From: work.From{Key: "A"}, Kind: kind, Text: text, Affects: affects, ReplyTo: replyTo}
	f.posts = append(f.posts, p)
	f.posted = append(f.posted, p)
	return p.ID + f.said, nil
}

// clock is the time every view is drawn at: 15 December, midday, UTC.
var clock = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

// at is a time on 15 December as the unix seconds a post carries.
func at(h, min int) int64 { return time.Date(2026, 12, 15, h, min, 0, 0, time.UTC).Unix() }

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
	m.now = func() time.Time { return clock }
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
	case tea.BatchMsg:
		for _, c := range msg {
			run(m, c)
		}
	case pathMsg:
		m.Update(msg)
	case readMsg, reloadMsg, postedMsg:
		_, next := m.Update(msg)
		if _, isPosted := msg.(postedMsg); isPosted {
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
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "shift+tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
		case "left":
			msg = tea.KeyPressMsg{Code: tea.KeyLeft}
		case "right":
			msg = tea.KeyPressMsg{Code: tea.KeyRight}
		case "home":
			msg = tea.KeyPressMsg{Code: tea.KeyHome}
		case "pgdown":
			msg = tea.KeyPressMsg{Code: tea.KeyPgDown}
		case "pgup":
			msg = tea.KeyPressMsg{Code: tea.KeyPgUp}
		case "wait": // long enough that a letter before is no part of a word
			was := m.now()
			m.now = func() time.Time { return was.Add(slipWait) }
			continue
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
	{ID: "p1", At: at(10, 12), From: work.From{Tab: "t1", Key: "main", Title: "AB-616"}, Kind: "decision", Text: "Sessions expire after 30 minutes idle.", Affects: []string{"all"}},
	{ID: "p2", At: at(10, 40), From: work.From{Tab: "t2", Key: "1C1", Title: "Session policy"}, Kind: "contract",
		Text: "The session policy endpoint now returns 409 for an expired policy.\n+ 409 {\"error\":\"policy_expired\"}", Affects: []string{"1B"}},
	{ID: "p3", At: at(11, 5), From: work.From{Key: "InOut"}, Kind: "note", Text: "woke 1B1"},
	{ID: "p4", At: at(11, 30), From: work.From{Key: "A"}, Kind: "question", Text: "Does the sign-in page show why?", Affects: []string{"1B", "1C"}},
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

func TestDecisionLink(t *testing.T) {
	for text, want := range map[string]string{
		"see d201 for it": "d201", "d12, then d13": "d12",
		"dd": "", "d2x": "", "odd201": "", "": "",
	} {
		if got := decisionLink(text); got != want {
			t.Errorf("decisionLink(%q) = %q, want %q", text, got, want)
		}
	}
}

// click presses and lets go of the left button at x, y.
func click(m *Model, x, y int) {
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// rowOf is the screen row of the first line of m's view that contains s.
func rowOf(t *testing.T, m *Model, s string) int {
	t.Helper()
	for y, l := range strings.Split(plain(m), "\n") {
		if strings.Contains(l, s) {
			return y
		}
	}
	t.Fatalf("no %q in:\n%s", s, plain(m))
	return 0
}

func TestNewDoesNotWaitForProjectPath(t *testing.T) {
	srv := &fakeServer{pathWait: make(chan struct{})}
	done := make(chan *Model)
	go func() { done <- New(srv, Colours{}) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("New waited for ProjectPath")
	}
	close(srv.pathWait)
}

// The poll loop runs once for the program's life: a read after A posts must
// not schedule another tick beside it.
func TestPostingDoesNotStartAnotherPoll(t *testing.T) {
	srv := &fakeServer{posts: slices.Clone(samplePosts[:1])}
	m := view(t, srv, 60, 16)

	// The read the tick drives keeps the loop going: it gives back a timer.
	_, next := m.Update(readMsg{})
	if next == nil {
		t.Fatal("a read from the poll loop should schedule the next tick")
	}

	// The read after a post doesn't.
	_, cmd := m.Update(postedMsg{draft: draft{kind: "note", text: "hi"}, said: "p2"})
	if cmd == nil {
		t.Fatal("a post should be followed by a read")
	}
	_, after := m.Update(cmd())
	if after != nil {
		t.Fatalf("the read after a post scheduled another tick: %T", after())
	}
}

// A post the user went to in the window, from the away page or search, is
// opened, so what's typed next answers it and not whatever was open before.
func TestThePostTheUserWentTo(t *testing.T) {
	forum := func() *fakeServer {
		return &fakeServer{posts: []work.Post{
			{ID: "p1", At: at(9, 0), From: work.From{Key: "1A1"}, Kind: "question", Text: "Which blue?"},
			{ID: "p2", At: at(10, 0), From: work.From{Key: "1B1"}, Kind: "note", Text: "The kiln is on."},
			{ID: "p3", At: at(11, 0), From: work.From{Key: "1C1"}, Kind: "note", Text: "Done."},
		}}
	}
	answers := func(m *Model, srv *fakeServer, want string) {
		t.Helper()
		press(m, "Navy", "enter")
		if len(srv.posted) != 1 || srv.posted[0].ReplyTo != want {
			t.Errorf("it answers %+v, want %q", srv.posted, want)
		}
	}
	srv := forum()
	srv.goTo = "p1" // as the forum's page starts
	m := view(t, srv, 100, 30)
	answers(m, srv, "p1")

	srv = forum()
	m = view(t, srv, 100, 30)
	m.show("p3")
	srv.goTo = "p1" // while it's running, with nothing new
	run(m, m.fetch(false))
	answers(m, srv, "p1")

	// Something half written stays an answer to what it was begun on.
	srv = forum()
	m = view(t, srv, 100, 30)
	m.show("p3")
	press(m, "Thanks")
	run(m, m.fetch(false))
	srv.goTo = "p1"
	run(m, m.fetch(false))
	if m.open != "p1" || m.writing || !strings.Contains(m.draft(), "Thanks") {
		t.Errorf("on %q, writing %v, draft %q", m.open, m.writing, m.draft())
	}
	press(m, "enter", "enter")
	if len(srv.posted) != 1 || srv.posted[0].ReplyTo != "p3" {
		t.Errorf("it answers %+v", srv.posted)
	}

	// Typing that began before the page heard where the user went is for there.
	srv = forum()
	m = view(t, srv, 100, 30)
	m.show("p3")
	run(m, m.fetch(false))
	press(m, "Na")
	srv.goTo = "p1"
	run(m, m.fetch(false))
	press(m, "vy", "enter")
	if len(srv.posted) != 1 || srv.posted[0].ReplyTo != "p1" || srv.posted[0].Text != "Navy" {
		t.Errorf("typed at once, it answers %+v", srv.posted)
	}

	// A reply that didn't go, put back since the last read, was begun before.
	for _, since := range []string{"", "Hm"} {
		srv = forum()
		m = view(t, srv, 100, 30)
		m.show("p3")
		press(m, "Thanks")
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}) // the answer comes below
		run(m, m.fetch(false))
		press(m, since)
		m.Update(postedMsg{draft: draft{kind: "note", text: "Thanks", replyTo: "p3"}, err: errors.New("timeout")})
		srv.goTo = "p1"
		run(m, m.fetch(false))
		if m.replyTo != "p3" || m.writing {
			t.Errorf("with %q typed since, a reply that didn't go is now to %q, writing %v", since, m.replyTo, m.writing)
		}
	}
}
