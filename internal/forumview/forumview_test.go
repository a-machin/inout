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

// Posts show oldest first, each as "time key kind → affects" then its
// text indented, above the box to write in.
func TestForumViewGolden(t *testing.T) {
	srv := &fakeServer{posts: slices.Clone(samplePosts)}
	m := view(t, srv, 60, 16)
	golden(t, m, "forum")

	press(m, "Go with 409 @1B")
	golden(t, m, "forum-writing")
	if !strings.Contains(m.View().Content, "▏") {
		t.Fatalf("no cursor drawn:\n%s", plain(m))
	}

	empty := view(t, &fakeServer{}, 60, 6)
	golden(t, empty, "forum-empty")
}

// Enter posts the line as a note from the forum, tab picks another kind
// first, and the post shows once the forum is read again.
func TestForumViewPostsAsA(t *testing.T) {
	srv := &fakeServer{posts: slices.Clone(samplePosts[:1])}
	m := view(t, srv, 60, 16)
	press(m, "Looks right", "enter")
	press(m, "tab", "tab", "tab", "Done here", "enter")
	if len(srv.posted) != 2 || srv.posted[0].Kind != "note" || srv.posted[0].Text != "Looks right" ||
		srv.posted[1].Kind != "status" || srv.posted[1].Text != "Done here" {
		t.Fatalf("posted %+v", srv.posted)
	}
	if m.box.Value() != "" || kinds[m.kind] != "note" {
		t.Fatalf("after posting the line holds %q as a %s", m.box.Value(), kinds[m.kind])
	}
	if !strings.Contains(plain(m), "you  status → all\n  Done here") {
		t.Fatalf("the post isn't shown:\n%s", plain(m))
	}

	// A post that doesn't go is kept, with why, to try again.
	srv.fail = errors.New("the server isn't running")
	press(m, "Lost?", "enter")
	if m.box.Value() != "Lost?" || !strings.Contains(plain(m), "Not posted: the server isn't running") {
		t.Fatalf("after a failed post the line holds %q:\n%s", m.box.Value(), plain(m))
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
	run(m, m.read(false))
	if !strings.Contains(plain(m), "woke 1B1") {
		t.Fatalf("a new post wasn't followed:\n%s", plain(m))
	}
	press(m, "up", "up")
	before := plain(m)
	srv.posts = append(srv.posts, samplePosts[3])
	run(m, m.read(false))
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

func TestForumViewS04(t *testing.T) {
	srv := &fakeServer{posts: []work.Post{
		{ID: "p1", At: at(10, 12), From: work.From{Key: "main", Title: "AB-616"}, Kind: "decision", Affects: []string{"all"},
			Text: "Text box uses the palette's line editor; no second vim implementation."},
		{ID: "p2", At: at(10, 40), From: work.From{Title: "Session policy work"}, Kind: "contract", Affects: []string{"5J1"},
			Text: "Esc in the text box first leaves insert mode, see d201."},
	}}
	m := view(t, srv, 72, 8)
	golden(t, m, "forum-link")
	for _, want := range []string{
		"10:12 main  decision → all\n  Text box uses the palette's line editor; no second vim implementation.\n",
		"10:40 Session  contract → 5J1 → d201\n",
	} {
		if !strings.Contains(plain(m), want) {
			t.Errorf("missing %q in:\n%s", want, plain(m))
		}
	}
	press(m, "shift+tab")
	if !strings.Contains(hintText(m), "tab kind (challenge)") {
		t.Errorf("the hints don't show the kind: %q", hintText(m))
	}
}

func TestPostTimeBeforeToday(t *testing.T) {
	yesterday := time.Date(2026, 12, 14, 10, 12, 0, 0, time.UTC).Unix()
	srv := &fakeServer{posts: []work.Post{{ID: "p1", At: yesterday, From: work.From{Key: "main"}, Kind: "note", Text: "x"}}}
	m := view(t, srv, 60, 6)
	if !strings.Contains(plain(m), "Mon 14 10:12 main  note → all") {
		t.Fatalf("got:\n%s", plain(m))
	}
}

func TestCursorOverPosts(t *testing.T) {
	srv := &fakeServer{posts: slices.Clone(samplePosts)}
	m := view(t, srv, 60, 16)
	if m.cursor != 3 {
		t.Fatalf("cursor starts at %d, want the last post", m.cursor)
	}
	press(m, "up", "up")
	if m.cursor != 1 || m.writing {
		t.Fatalf("after up up: cursor %d writing %v", m.cursor, m.writing)
	}
	press(m, "down")
	if m.cursor != 2 {
		t.Fatalf("after down: cursor %d", m.cursor)
	}
}

// Every letter starts a post and is its first one.
func TestLettersStartAPost(t *testing.T) {
	for _, k := range []string{"j", "k", "i", "x"} {
		srv := &fakeServer{posts: slices.Clone(samplePosts)}
		m := view(t, srv, 60, 16)
		press(m, k, "o")
		if !m.writing || m.box.Value() != k+"o" || m.cursor != 3 {
			t.Errorf("%s o: writing %v %q, cursor %d", k, m.writing, m.box.Value(), m.cursor)
		}
	}
}

// Up and down keep the post the cursor is on in sight.
func TestCursorScrollsPosts(t *testing.T) {
	var posts []work.Post
	for i := range 20 {
		posts = append(posts, work.Post{ID: fmt.Sprint("p", i), At: at(10, i), From: work.From{Key: fmt.Sprint("W", i)}, Kind: "note", Text: "words"})
	}
	m := view(t, &fakeServer{posts: posts}, 60, 10)
	inSight := func() bool { return strings.Contains(plain(m), fmt.Sprintf("W%d  note", m.cursor)) }
	for range 19 {
		if press(m, "up"); !inSight() {
			t.Fatalf("post %d is out of sight:\n%s", m.cursor, plain(m))
		}
	}
	if m.cursor != 0 {
		t.Fatalf("nineteen ups are on post %d", m.cursor)
	}
	for range 19 {
		if press(m, "down"); !inSight() {
			t.Fatalf("post %d is out of sight:\n%s", m.cursor, plain(m))
		}
	}
	if m.scroll != 0 {
		t.Errorf("on the last post the view is %d lines up, with its words out of sight", m.scroll)
	}
}

func TestEnterOnLinkedPostOpensDecision(t *testing.T) {
	srv := &fakeServer{posts: []work.Post{{ID: "p1", At: at(10, 0), From: work.From{Key: "main"}, Kind: "decision", Text: "see d201"}}}
	m := view(t, srv, 60, 8)
	press(m, "enter")
	if len(srv.opened) != 1 || srv.opened[0] != [3]string{"decisions", "decisions.overlay", "d201"} {
		t.Fatalf("opened %v", srv.opened)
	}
	if m.writing {
		t.Fatal("enter on a linked post started writing")
	}
	srv.openErr = errors.New("nope")
	press(m, "enter")
	if !strings.Contains(plain(m), "open it with ^⇧d") {
		t.Fatalf("no hint:\n%s", plain(m))
	}
}

func TestOddPostsDraw(t *testing.T) {
	srv := &fakeServer{posts: []work.Post{
		{ID: "p1", At: at(9, 0), From: work.From{Key: "main"}, Kind: "note", Text: ""},
		{ID: "p2", At: at(9, 1), From: work.From{Key: "1B"}, Kind: "note", Text: strings.Repeat("x", 80)},
	}}
	m := view(t, srv, 30, 8)
	if got := plain(m); !strings.Contains(got, "09:01 1B  note → all") {
		t.Fatalf("got:\n%s", got)
	}
}

func click(x, y int) tea.MouseClickMsg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }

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

func TestClickSelectsPost(t *testing.T) {
	srv := &fakeServer{posts: []work.Post{
		{ID: "p1", At: at(10, 0), From: work.From{Key: "main"}, Kind: "decision", Text: "first d201"},
		{ID: "p2", At: at(10, 5), From: work.From{Key: "1B"}, Kind: "note", Text: "second"},
	}}
	m := view(t, srv, 60, 10)
	m.Update(click(3, rowOf(t, m, "first d201")))
	if m.cursor != 0 || len(srv.opened) != 0 {
		t.Fatalf("a click on the text: cursor %d opened %v", m.cursor, srv.opened)
	}
	m.Update(click(3, rowOf(t, m, "10:05")))
	if m.cursor != 1 {
		t.Fatalf("a click on a header: cursor %d", m.cursor)
	}
	head := rowOf(t, m, "10:00")
	m.Update(click(3, head))
	if len(srv.opened) != 0 || m.cursor != 0 {
		t.Fatalf("a click off the link opened %v", srv.opened)
	}
	x := strings.Index(strings.Split(plain(m), "\n")[head], "→ d201")
	m.Update(click(x+1, head))
	if len(srv.opened) != 1 || srv.opened[0] != [3]string{"decisions", "decisions.overlay", "d201"} {
		t.Fatalf("opened %v", srv.opened)
	}
	// Writing with an empty box stops; with text it carries on.
	m.Update(click(5, 9))
	m.Update(click(3, rowOf(t, m, "second")))
	if m.writing || m.cursor != 1 {
		t.Fatalf("writing %v cursor %d", m.writing, m.cursor)
	}
	press(m, "hello")
	m.Update(click(3, rowOf(t, m, "10:00")))
	if !m.writing || m.cursor != 0 {
		t.Fatalf("with text: writing %v cursor %d", m.writing, m.cursor)
	}
}

// The last line is the rule until A writes, and then the box.
func TestClickComposerStartsWriting(t *testing.T) {
	m := view(t, &fakeServer{posts: slices.Clone(samplePosts)}, 60, 10)
	m.Update(click(5, 9))
	if !m.writing {
		t.Fatal("a click on the last line didn't start writing")
	}
}

func TestWheelScrolls(t *testing.T) {
	m := view(t, &fakeServer{posts: slices.Clone(samplePosts)}, 60, 6)
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if m.scroll != 3 {
		t.Fatalf("scroll %d after wheel up", m.scroll)
	}
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if m.scroll != 0 {
		t.Fatalf("scroll %d after wheel down", m.scroll)
	}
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
	_, cmd := m.Update(postedMsg{kind: "note", text: "hi"})
	if cmd == nil {
		t.Fatal("a post should be followed by a read")
	}
	_, after := m.Update(cmd())
	if after != nil {
		t.Fatalf("the read after a post scheduled another tick: %T", after())
	}
}

// The user's own posts are kept under the key "A" and shown as "you".
func TestOwnPostsShowAsYou(t *testing.T) {
	for _, c := range []struct {
		from work.From
		want string
	}{
		{work.From{Key: "A"}, "you"},
		{work.From{Tab: "t1", Key: "A", Title: "workstream A"}, "A"},
		{work.From{Tab: "t2", Key: "1B1"}, "1B1"},
	} {
		if got := posterKey(c.from); got != c.want {
			t.Errorf("%+v shows as %q, want %q", c.from, got, c.want)
		}
	}
}

// A forum tab nobody is using reads the forum every second, so a read with
// nothing new, and drawing the same view again, must cost next to nothing
// however many posts there are.
func TestAnIdleForumIsNotLaidOutAgain(t *testing.T) {
	srv := &fakeServer{}
	for i := range 300 {
		srv.posts = append(srv.posts, work.Post{ID: fmt.Sprintf("p%d", i+1), At: 1, Kind: "note", Text: strings.Repeat("some words ", 60)})
	}
	m := New(srv, nil)
	m.Update(readMsg{posts: srv.posts})
	first := m.View().Content
	n := testing.AllocsPerRun(5, func() {
		m.Update(readMsg{})
		m.View()
	})
	if n > 500 {
		t.Errorf("a read with nothing new and a draw make %.0f allocations", n)
	}
	if got := m.View().Content; got != first {
		t.Error("the view changed with nothing new")
	}

	// Everything the lines depend on still changes them.
	m.now = func() time.Time { return time.Unix(1, 0) }
	if m.View().Content == first {
		t.Error("the times stayed as they were when the day changed")
	}
	before := m.View().Content
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	if m.View().Content == before {
		t.Error("the lines stayed as they were at another width")
	}
	before = m.View().Content
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.View().Content == before {
		t.Error("the selected post stayed as it was")
	}
	m.Update(readMsg{posts: []work.Post{{ID: "new", At: 2, Kind: "note", Text: "brand new"}}})
	if !strings.Contains(strings.Join(m.lines(), "\n"), "brand new") {
		t.Error("a new post isn't shown")
	}
}
