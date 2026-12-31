package forumview

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/work"
)

// busy is a forum with something of everything: earlier days, a long
// conversation, and from p10 on what's new.
var busy = func() []work.Post {
	from := func(key, title string) work.From { return work.From{Tab: "t" + key + title, Key: key, Title: title} }
	main, emails, look := from("main", "Launch"), from("1B1", "Emails"), from("", "Look at the help pages")
	day := func(d, h, min int) int64 { return time.Date(2026, 12, d, h, min, 0, 0, time.UTC).Unix() }
	return []work.Post{
		{ID: "p1", At: day(11, 9, 0), From: main, Kind: "contract", Text: "main: `send(to, body)` is the shape for mail.", Affects: []string{"all"}},
		{ID: "p2", At: day(14, 9, 0), From: main, Kind: "status", Text: "Three pieces are under way."},
		{ID: "p3", At: day(14, 9, 5), From: emails, Kind: "note", Text: "One.", ReplyTo: "p2"},
		{ID: "p4", At: day(14, 9, 6), From: main, Kind: "note", Text: "Two is on its way to you now.", ReplyTo: "p3"},
		{ID: "p5", At: day(14, 9, 7), From: emails, Kind: "note", Text: "Three is back with you again.", ReplyTo: "p4"},
		{ID: "p6", At: day(14, 9, 8), From: main, Kind: "note", Text: "Four has the last of the changes.", ReplyTo: "p5"},
		{ID: "p7", At: day(15, 8, 0), From: look, Kind: "question", Text: "Which pages come first?", Affects: []string{"main"}},
		{ID: "p8", At: day(15, 8, 1), From: work.From{Key: "InOut"}, Kind: "note", Text: "woke main"},
		{ID: "p9", At: day(15, 8, 5), From: work.From{Key: "A"}, Kind: "note", Text: "The sign-in ones", ReplyTo: "p7", Affects: []string{"main"}},
		{ID: "p10", At: day(15, 10, 0), From: emails, Kind: "status", Summary: "Emails now go out in batches, so a big send no longer holds up sign-in.",
			Text: "1B: merged at 1a2b3c.\n\n## What changed\n- `send` queues\n- see d201", Affects: []string{"main"}},
		{ID: "p11", At: day(15, 10, 2), From: main, Kind: "note", Text: "Thanks, that's in the build.", ReplyTo: "p10", Affects: []string{"1B1"}},
		{ID: "p12", At: day(15, 10, 10), From: main, Kind: "decision", Summary: "Finished work is merged without asking first.", Text: "main: merge when done.", Affects: []string{"all"}},
		{ID: "p13", At: day(15, 10, 12), From: look, Kind: "status", Summary: "The help pages need a name for the new button.", Text: "Asked in d202.", NeedsUser: true},
		{ID: "p14", At: day(15, 10, 20), From: work.From{Key: "InOut"}, Kind: "note", Text: "woke main"},
	}
}()

func busyView(t *testing.T, w, h int) (*Model, *fakeServer) {
	t.Helper()
	srv := &fakeServer{posts: slices.Clone(busy), newFrom: "p10"}
	return view(t, srv, w, h), srv
}

// What's new comes first: what needs the user, then what was decided or asked, then
// the rest, and after that the earlier posts by day. Replies are under what
// they answer, a long conversation is folded, and who was woken isn't there.
func TestListGolden(t *testing.T) {
	for _, w := range []int{120, 90, 72, 46} {
		m, _ := busyView(t, w, 34)
		golden(t, m, fmt.Sprint("list-", w))
		for y, l := range strings.Split(plain(m), "\n") {
			if n := ansi.StringWidth(l); n > w {
				t.Errorf("at %d wide row %d is %d", w, y, n)
			}
		}
	}
	m := view(t, &fakeServer{}, 60, 6)
	golden(t, m, "list-empty")
}

func TestWritingGolden(t *testing.T) {
	m, _ := busyView(t, 90, 12)
	press(m, "go with 409 @1B")
	golden(t, m, "writing")
	if !strings.Contains(m.View().Content, "▏") {
		t.Error("no cursor drawn")
	}
}

// Enter opens the post under the cursor, left and right go through the rest in
// the list's order, and esc goes back to the row of the one open last.
func TestOpenStepAndBack(t *testing.T) {
	m, srv := busyView(t, 100, 20)
	if m.cursor != "p13" {
		t.Fatalf("the cursor starts on %s", m.cursor)
	}
	press(m, "enter")
	if m.open != "p13" || !strings.Contains(plain(m), "Asked in d202.") {
		t.Fatalf("open %q:\n%s", m.open, plain(m))
	}
	var seen []string
	for range 13 {
		seen = append(seen, m.open)
		press(m, "right")
	}
	if got := strings.Join(seen, " "); got != "p13 p12 p10 p11 p7 p9 p2 p3 p4 p5 p6 p1 p1" {
		t.Errorf("right goes through %s", got)
	}
	press(m, "left", "left", "wait", "h", "wait", "l", "esc")
	if m.open != "" || m.cursor != "p5" || srv.escs != 0 {
		t.Errorf("back on %s, with %q open and %d escs sent", m.cursor, m.open, srv.escs)
	}
	if !strings.Contains(plain(m), "Three is back with you") {
		t.Errorf("the row isn't on screen:\n%s", plain(m))
	}
}

func TestOpenGolden(t *testing.T) {
	m, _ := busyView(t, 90, 24)
	press(m, "enter", "right", "right")
	golden(t, m, "open")
	press(m, "looks right")
	golden(t, m, "open-replying")
	press(m, "esc", "right")
	golden(t, m, "open-reply") // what it answers is a line of its heading
}

// A post of one short line has nothing under its title said twice.
func TestOpenOneLiner(t *testing.T) {
	m := view(t, &fakeServer{posts: []work.Post{{ID: "p1", At: at(9, 0), From: work.From{Key: "1B"}, Kind: "note", Text: "All good here."}}}, 60, 10)
	press(m, "enter")
	if got := plain(m); strings.Count(got, "All good here.") != 1 {
		t.Errorf("got:\n%s", got)
	}
}

// A question that is all title has its replies under it, so the page doesn't
// say that nothing more was said. With no replies it does.
func TestOpenOneLinerWithReplies(t *testing.T) {
	ask := work.Post{ID: "p1", At: at(9, 0), From: work.From{Key: "1B"}, Kind: "question", Text: "Which pages come first?"}
	answer := work.Post{ID: "p2", At: at(9, 5), From: work.From{Key: "main"}, Kind: "note", Text: "The sign-in ones.", ReplyTo: "p1"}
	const nothing = "Nothing more was said"
	m := view(t, &fakeServer{posts: []work.Post{ask}}, 60, 12)
	press(m, "enter")
	if got := plain(m); !strings.Contains(got, nothing) {
		t.Errorf("with no replies:\n%s", got)
	}
	m = view(t, &fakeServer{posts: []work.Post{ask, answer}}, 60, 12)
	press(m, "enter")
	if got := plain(m); strings.Contains(got, nothing) || !strings.Contains(got, "The sign-in ones.") {
		t.Errorf("with a reply:\n%s", got)
	}
}

func TestFoldedReplies(t *testing.T) {
	m, _ := busyView(t, 100, 40)
	if got := plain(m); !strings.Contains(got, "↳ 2 earlier replies") || strings.Contains(got, "Two is on") || !strings.Contains(got, "Four has") {
		t.Fatalf("not folded:\n%s", got)
	}
	m.cursor = "+p2"
	if got := hintText(m); !strings.HasPrefix(got, "⏎ unfold") {
		t.Errorf("hints %q", got)
	}
	press(m, "enter")
	if got := plain(m); !strings.Contains(got, "↳ fold 2 earlier replies") || !strings.Contains(got, "Two is on") || m.cursor != "+p2" {
		t.Fatalf("not unfolded, on %s:\n%s", m.cursor, got)
	}
	press(m, "enter")
	// One that's folded away can still be come to, and gone back from.
	m.show("p4")
	press(m, "esc")
	if i := m.cursorRow(); m.laid().rows[i].id != "+p2" {
		t.Errorf("back on %s", m.laid().rows[i].id)
	}
}

// What needs the user stops saying so once someone has answered it.
func TestNeedsYouUntilAnswered(t *testing.T) {
	m, srv := busyView(t, 100, 30)
	if !strings.Contains(plain(m), "NEEDS YOU\n") && !strings.Contains(plain(m), "NEEDS YOU ") {
		t.Fatalf("got:\n%s", plain(m))
	}
	press(m, "enter", "Call it Save", "enter")
	if p := srv.posted[0]; p.ReplyTo != "p13" || !slices.Equal(p.Affects, []string{"main"}) {
		t.Errorf("posted %+v", p)
	}
	press(m, "esc", "esc")
	if got := plain(m); strings.Contains(got, "NEEDS YOU") || strings.Contains(got, "needs you") || !strings.Contains(got, "↳ you") {
		t.Errorf("got:\n%s", got)
	}
}

// A reply is for whoever wrote the post, and says so in the box. A post begun
// in the list answers nothing.
func TestReplyGoesToWhoeverWroteIt(t *testing.T) {
	for id, want := range map[string]struct{ to, prompt string }{
		"p10": {"1B1", "reply → 1B1 › "},   // its key
		"p13": {"main", "reply → main › "}, // no key
		"p9":  {"main", "reply → main › "}, // the user's own, which was for main
	} {
		m, srv := busyView(t, 100, 20)
		m.show(id)
		press(m, "ok")
		if !strings.Contains(plain(m), want.prompt+"ok") {
			t.Errorf("%s: no %q in\n%s", id, want.prompt, plain(m))
		}
		// Left and come back to from another post, it still answers this one.
		press(m, "esc", "right", "!", "enter")
		if len(srv.posted) != 1 || srv.posted[0].ReplyTo != id || srv.posted[0].Text != "ok!" || !slices.Contains(srv.posted[0].Affects, want.to) {
			t.Errorf("%s: posted %+v", id, srv.posted)
		}
	}
	m, srv := busyView(t, 100, 20)
	press(m, "enter", "esc", "new one", "enter")
	if len(srv.posted) != 1 || srv.posted[0].ReplyTo != "" || srv.posted[0].Affects != nil {
		t.Errorf("posted %+v", srv.posted)
	}
	if m.cursor != srv.posted[0].ID {
		t.Errorf("the cursor is on %s, not the new post", m.cursor)
	}
	srv.said = ", but no open session in this project is named 9Z, so nobody was woken for it"
	press(m, "@9Z hello", "enter")
	if !strings.Contains(plain(m), "Posted, but no open session") {
		t.Errorf("it doesn't say nobody has that name:\n%s", plain(m))
	}
}

func TestForumViewPostsAsA(t *testing.T) {
	srv := &fakeServer{posts: slices.Clone(samplePosts[:1])}
	m := view(t, srv, 60, 16)
	press(m, "Looks right", "enter")
	press(m, "tab", "tab", "tab", "Done here", "enter")
	if len(srv.posted) != 2 || srv.posted[0].Kind != "note" || srv.posted[0].Text != "Looks right" ||
		srv.posted[1].Kind != "status" || srv.posted[1].Text != "Done here" {
		t.Fatalf("posted %+v", srv.posted)
	}
	if m.box.Value() != "" || kinds[m.kind] != "note" || !strings.Contains(plain(m), "Done here") {
		t.Fatalf("after posting the line holds %q as a %s:\n%s", m.box.Value(), kinds[m.kind], plain(m))
	}
	// A reply that doesn't go is kept, with why and what it answers.
	press(m, "esc")
	m.show("p1")
	srv.fail = errors.New("the server isn't running")
	press(m, "Lost?", "enter")
	if m.box.Value() != "Lost?" || m.replyTo != "p1" || !strings.Contains(plain(m), "Not posted: the server isn't running") {
		t.Fatalf("after a failed post the line holds %q:\n%s", m.box.Value(), plain(m))
	}
}

// With vim's keys on j, k, g and G move, and any other letter starts a post. A
// word that begins with one of them is typed whole all the same.
func TestLettersWriteOrMove(t *testing.T) {
	for _, vim := range []bool{true, false} {
		for _, word := range []string{"just", "keep", "good", "Go", "looks", "hello", "is", "x"} {
			for _, open := range []string{"", "p10"} {
				m, _ := busyView(t, 100, 20)
				m.Vim = func() bool { return vim }
				if m.moveCursor(2); open != "" {
					m.show(open)
				}
				was := m.cursor
				press(m, word)
				if !m.writing || m.box.Value() != word || m.cursor != was || m.open != open || m.replyTo != open {
					t.Errorf("vim %v, %q open, %q: writing %v %q on %s with %q open", vim, open, word, m.writing, m.box.Value(), m.cursor, m.open)
				}
			}
		}
	}
	m, _ := busyView(t, 100, 20)
	press(m, "j", "j", "j", "k", "wait")
	if m.writing || m.cursor != "p10" {
		t.Errorf("jjjk is on %s, writing %v", m.cursor, m.writing)
	}
	if press(m, "x"); m.box.Value() != "x" {
		t.Errorf("a letter after moving typed %q", m.box.Value())
	}
	m, _ = busyView(t, 100, 20)
	if press(m, "G"); m.cursor != "p1" {
		t.Errorf("G is on %s", m.cursor)
	}
	if press(m, "wait", "g"); m.cursor != "p13" || m.top != 0 {
		t.Errorf("g is on %s, %d lines down", m.cursor, m.top)
	}
}

// many is n posts on the same day, none answering another.
func many(n int) []work.Post {
	var out []work.Post
	for i := range n {
		out = append(out, work.Post{ID: fmt.Sprint("p", i+1), At: at(8, 0) + int64(i), From: work.From{Key: fmt.Sprint("W", i+1)}, Kind: "note", Text: fmt.Sprintf("words of number %d are here", i+1)})
	}
	return out
}

// The row the cursor is on always shows, whichever key moved it.
func TestCursorStaysInSight(t *testing.T) {
	m := view(t, &fakeServer{posts: many(60)}, 80, 12)
	check := func(k string) {
		t.Helper()
		if want := "words of number " + strings.TrimPrefix(m.cursor, "p") + " "; !strings.Contains(plain(m), want) {
			t.Fatalf("after %s post %s is out of sight:\n%s", k, m.cursor, plain(m))
		}
	}
	for _, k := range []string{"down", "pgdown", "up", "end", "pgup", "down", "home", "pgdown"} {
		for range 9 {
			press(m, k)
			check(k)
		}
	}
	press(m, "home")
	if m.cursor != "p60" || m.top != 0 {
		t.Errorf("home is on %s, %d down", m.cursor, m.top)
	}
	press(m, "end")
	if m.cursor != "p1" {
		t.Errorf("end is on %s", m.cursor)
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 6})
	check("a smaller window")
}

// While the user reads, a new post moves nothing on the screen. When some have
// waited for them they come back to the top of the list, where they are.
func TestNewPostsAndComingBack(t *testing.T) {
	srv := &fakeServer{posts: many(60), newFrom: "p50"}
	m := view(t, srv, 80, 12)
	press(m, "pgdown", "pgdown", "pgdown", "pgdown")
	before := plain(m)
	add := func() {
		n := len(srv.posts) + 1
		srv.posts = append(srv.posts, work.Post{ID: fmt.Sprint("p", n), At: at(11, 0), From: work.From{Key: "W"}, Kind: "note", Text: "brand new"})
		run(m, m.fetch(false))
	}
	add()
	if got := plain(m); got != before {
		t.Errorf("a new post moved the list from\n%s\nto\n%s", before, got)
	}
	press(m, "enter")
	was := m.open
	add()
	if m.open != was {
		t.Errorf("a new post took %s away", was)
	}
	srv.newFrom = "p62"
	add()
	if m.open != "" || m.top != 0 || !strings.Contains(plain(m), "brand new") {
		t.Errorf("back after a while, %q is open, %d down:\n%s", m.open, m.top, plain(m))
	}
	// Not when they are in the middle of writing.
	press(m, "down", "enter", "wait", "hey")
	was, srv.newFrom = m.open, "p64"
	add()
	if m.open != was || m.box.Value() != "hey" {
		t.Errorf("writing on %s, it went to %q", was, m.open)
	}
}

// Everything can be done with the pointer, and what it is on is lit.
func TestMouse(t *testing.T) {
	m, srv := busyView(t, 100, 30)
	y := rowOf(t, m, "Finished work is merged")
	dark := m.View().Content
	m.Update(tea.MouseMotionMsg{X: 30, Y: y})
	if m.View().Content == dark {
		t.Error("the row under the pointer isn't lit")
	}
	m.Update(tea.MouseMotionMsg{X: 100, Y: 30}) // InOut's way of saying it left
	if m.View().Content != dark {
		t.Error("a row is lit with the pointer away")
	}
	// Pressed on one row and let go on another opens neither.
	m.Update(tea.MouseClickMsg{X: 30, Y: y, Button: tea.MouseLeft})
	m.Update(tea.MouseReleaseMsg{X: 30, Y: y + 3, Button: tea.MouseLeft})
	if m.open != "" {
		t.Errorf("a drag opened %s", m.open)
	}
	if click(m, 30, y); m.open != "p12" {
		t.Fatalf("a click opened %q", m.open)
	}
	plain(m) // it is drawn before anything on it can be clicked
	if click(m, 97, 0); m.open != "" || m.cursor != "p12" {
		t.Errorf("esc × left %q open, on %s", m.open, m.cursor)
	}
	click(m, 30, rowOf(t, m, "Emails now go out"))
	click(m, 5, rowOf(t, m, "names d201"))
	if len(srv.opened) != 1 || srv.opened[0][2] != "d201" {
		t.Errorf("opened %v", srv.opened)
	}
	if click(m, 5, rowOf(t, m, "↳ main Launch")); m.open != "p11" {
		t.Errorf("a click on the reply opened %s", m.open)
	}
	if click(m, 5, rowOf(t, m, "answers 1B1 Emails")); m.open != "p10" {
		t.Errorf("a click on what it answers opened %s", m.open)
	}
	press(m, "esc")
	if click(m, 5, 29); !m.writing || m.replyTo != "" {
		t.Error("a click on the last line didn't start a post")
	}
	click(m, 5, rowOf(t, m, "2 earlier replies"))
	if m.writing || !strings.Contains(plain(m), "Two is on") {
		t.Errorf("a click didn't unfold:\n%s", plain(m))
	}
}

func TestWheelScrolls(t *testing.T) {
	m := view(t, &fakeServer{posts: many(30)}, 60, 10)
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if m.top != 3 || !strings.Contains(plain(m), "newer above, older below") {
		t.Fatalf("%d down after a turn of the wheel:\n%s", m.top, plain(m))
	}
	for range 20 {
		m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	}
	if got := plain(m); !strings.Contains(got, "number 1 are") || !strings.Contains(got, " newer above ") {
		t.Errorf("at the end:\n%s", got)
	}
	for range 20 {
		m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	}
	if m.top != 0 {
		t.Errorf("%d down at the top", m.top)
	}
}

func TestEnterOpensTheDecision(t *testing.T) {
	m, srv := busyView(t, 80, 14)
	m.show("p10")
	press(m, "enter")
	if len(srv.opened) != 1 || srv.opened[0] != [3]string{"decisions", "decisions.overlay", "d201"} || m.writing {
		t.Fatalf("opened %v, writing %v", srv.opened, m.writing)
	}
	srv.openErr = errors.New("nope")
	if press(m, "enter"); !strings.Contains(plain(m), "Couldn't open d201. It's in the Decisions tab") {
		t.Fatalf("no hint:\n%s", plain(m))
	}
}

// Whatever its size, the view fills its window and no more.
func TestEverySizeFits(t *testing.T) {
	for _, w := range []int{1, 8, 20, 46, 80, 200} {
		for _, h := range []int{1, 2, 4, 7, 24} {
			for _, keys := range [][]string{nil, {"enter"}, {"enter", "right", "right"}, {"enter", "hi there"}, {"enter", "hi", "esc"}, {"hi"}, {"end"}} {
				m, _ := busyView(t, w, h)
				press(m, keys...)
				m.Update(tea.MouseMotionMsg{X: w / 2, Y: h / 2})
				lines := strings.Split(plain(m), "\n")
				if len(lines) != h {
					t.Errorf("%dx%d after %v: %d lines", w, h, keys, len(lines))
				}
			}
		}
	}
}

func TestPoster(t *testing.T) {
	for _, c := range []struct {
		from work.From
		want string
	}{
		{work.From{Key: "A"}, "you"},
		{work.From{Tab: "t1", Key: "A", Title: "workstream A"}, "A workstream A"},
		{work.From{Tab: "t2", Key: "1B1", Title: "Emails"}, "1B1 Emails"},
		{work.From{Title: "Look at the help pages"}, "Look at the help pages"},
		{work.From{Key: "main", Title: "Launch", Home: "Billing"}, "Billing: main Launch"},
		{work.From{}, "someone"},
	} {
		if got := poster(c.from); got != c.want {
			t.Errorf("%+v shows as %q, want %q", c.from, got, c.want)
		}
	}
}

// A forum tab nobody is using reads the forum every second, so a read with
// nothing new, and drawing the same view again, must cost next to nothing
// however many posts there are, and moving no more than the rows on screen.
func TestAnIdleForumIsNotLaidOutAgain(t *testing.T) {
	srv := &fakeServer{posts: many(600)}
	for i := range srv.posts {
		srv.posts[i].Text = strings.Repeat("some words ", 60)
	}
	m := view(t, srv, 100, 40)
	first := m.View().Content
	if n := testing.AllocsPerRun(5, func() {
		m.Update(readMsg{})
		m.View()
	}); n > 200 {
		t.Errorf("a read with nothing new and a draw make %.0f allocations", n)
	}
	if got := m.View().Content; got != first {
		t.Error("the view changed with nothing new")
	}
	down := true
	if n := testing.AllocsPerRun(10, func() {
		m.moveCursor(map[bool]int{true: 1, false: -1}[down])
		down = !down
		m.View()
	}); n > 2000 {
		t.Errorf("moving a row makes %.0f allocations", n)
	}
	// Everything the lines depend on still changes them.
	was := m.now()
	m.now = func() time.Time { return was.AddDate(0, 0, 1) }
	if got := plain(m); !strings.Contains(got, "YESTERDAY") {
		t.Errorf("the day didn't change:\n%s", got)
	}
}
