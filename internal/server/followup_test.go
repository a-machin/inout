package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// hold posts, as main to all, what 1B1 then says it's waiting on, and gives
// main and what is typed into 1B1.
func hold(t *testing.T, srv *Server, ts *Tabs, dir string) (main, waits, out string) {
	t.Helper()
	main, _ = sessionTab(t, ts, dir, "main", claude.Working)
	waits, out = sessionTab(t, ts, dir, "1B1", claude.Working)
	if got := postAffecting(t, srv, main, map[string]any{"text": "Start no builds until I say."}, "all"); got != "p1" {
		t.Fatalf("answered %q", got)
	}
	postAffecting(t, srv, waits, map[string]any{"text": "Holding until you say.", "replyTo": "p1"}, "1Z")
	srv.markDelivered(waits, []string{"p1"})
	rests(ts, waits)
	return main, waits, out
}

// rests has a session's turn be over, with no hook to say so.
func rests(ts *Tabs, ids ...string) {
	for _, id := range ids {
		ts.update(id, func(r *store.TabRecord) bool {
			c := *r.Claude
			c.State = claude.Done
			r.Claude = &c
			return true
		})
	}
}

// What cost 20 minutes: a hold posted to all, answered by those it stopped, and
// ended by another post to all. It wakes them and nobody else, and the poster is
// told of both.
func TestAPostToAllWakesThoseWhoAnsweredWhatItAnswers(t *testing.T) {
	srv, ts, dir := forumServer(t)
	main, waits, out := hold(t, srv, ts, dir)
	_, idle := sessionTab(t, ts, dir, "1C1", claude.Done)
	_, busyOut := sessionTab(t, ts, dir, "1D1", claude.Working)
	got := postAffecting(t, srv, main, map[string]any{"text": "The hold is over.", "replyTo": "p1"}, "all")
	eventually(t, busy, "the one that waits to be woken", func() bool { return strings.Contains(typed(out), "The hold is over") })
	time.Sleep(200 * time.Millisecond)
	if typed(idle) != "" || typed(busyOut) != "" {
		t.Errorf("others were typed into: %q, %q", typed(idle), typed(busyOut))
	}
	for _, want := range []string{"p3, ", "it wakes 1B1", "1C1 has finished", "affects"} {
		if !strings.Contains(got, want) {
			t.Errorf("answered %q, without %q", got, want)
		}
	}
	if strings.Contains(got, "1D1") || strings.Contains(got, "main") {
		t.Errorf("answered %q, with one that's working", got)
	}
	posts := srv.unseenPosts(waits)
	if len(posts) != 1 || !slices.Equal(posts[0].Affects, []string{"all"}) {
		t.Errorf("it's given %+v", posts)
	}
}

// Whoever wrote the post that's answered waits for the answer too.
func TestAPostToAllWakesTheOneItAnswers(t *testing.T) {
	srv, ts, dir := forumServer(t)
	main, _ := sessionTab(t, ts, dir, "main", claude.Working)
	asks, out := keyless(t, ts, dir, "baker", "Baking", claude.Working)
	postAffecting(t, srv, asks, map[string]any{"kind": "question", "text": "Which oven?"}, "main")
	rests(ts, asks)
	postAffecting(t, srv, main, map[string]any{"text": "The left one.", "replyTo": "p1"}, "all")
	eventually(t, busy, "the asker to be woken", func() bool { return strings.Contains(typed(out), "The left one") })
}

// A post to all still wakes nobody when it answers nothing, when its author
// says it can wait, on low, or when so many answered that it's a whole project.
func TestAPostToAllThatWakesNobody(t *testing.T) {
	for name, c := range map[string]struct {
		args map[string]any
		low  bool
		more []string
	}{
		"answers nothing": {args: map[string]any{}},
		"can wait":        {args: map[string]any{"replyTo": "p1", "later": []string{"all"}}},
		"on low":          {args: map[string]any{"replyTo": "p1"}, low: true},
		"too many":        {args: map[string]any{"replyTo": "p1"}, more: []string{"1E1", "1F1", "1G1"}},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			main, _, out := hold(t, srv, ts, dir)
			for _, key := range c.more {
				id, _ := sessionTab(t, ts, dir, key, claude.Working)
				postAffecting(t, srv, id, map[string]any{"replyTo": "p1"}, "1Z")
				rests(ts, id)
			}
			if c.low {
				srv.spend.Set(spend.Low)
			}
			got := postAffecting(t, srv, main, c.args, "all")
			time.Sleep(200 * time.Millisecond)
			if typed(out) != "" {
				t.Errorf("typed %q", typed(out))
			}
			for _, want := range append([]string{"1B1"}, c.more...) {
				if !strings.Contains(got, want) {
					t.Errorf("the poster isn't told of %s: %q", want, got)
				}
			}
			if strings.Contains(got, "it wakes") {
				t.Errorf("answered %q", got)
			}
			if c.low && len(got) > 160 {
				t.Errorf("on low it's %d characters: %q", len(got), got)
			}
		})
	}
}

// One that's named and can't be typed into now is said to the poster, with what
// it waits for.
func TestThePosterIsToldWhoCantBeWokenYet(t *testing.T) {
	srv, ts, dir := forumServer(t)
	from, _ := sessionTab(t, ts, dir, "main", claude.Working)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	srv.drafting(id, true)
	got := postAffecting(t, srv, from, nil, "1B")
	if !strings.Contains(got, "1B1 isn't woken yet") || !strings.Contains(got, "typed") || typed(out) != "" {
		t.Errorf("answered %q, typed %q", got, typed(out))
	}
	srv.drafting(id, false)
	if got := postAffecting(t, srv, from, nil, "1B"); got != "p2" {
		t.Errorf("one that's woken is told of: %q", got)
	}
}

// Sessions that answer a hold to all wake only its author, not each other: they
// could go on doing it for ever.
func TestAnswersToAllDontWakeEachOther(t *testing.T) {
	srv, ts, dir := forumServer(t)
	_, _, out := hold(t, srv, ts, dir)
	other, _ := sessionTab(t, ts, dir, "1C1", claude.Working)
	got := postAffecting(t, srv, other, map[string]any{"text": "Holding too.", "replyTo": "p1"}, "all")
	time.Sleep(200 * time.Millisecond)
	if typed(out) != "" || !strings.Contains(got, "1B1 has finished") {
		t.Errorf("typed %q, answered %q", typed(out), got)
	}
	// The user can end anybody's hold.
	if _, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "Go on.", Affects: []string{"all"}, ReplyTo: "p1",
		Tabs: srv.followed(forumProject, projectRecords(ts.List(), forumProject), work.Post{From: work.From{Key: "A"}, Affects: []string{"all"}, ReplyTo: "p1"})}); err != nil {
		t.Fatal(err)
	}
	eventually(t, busy, "it to be woken for the user's", func() bool { return strings.Contains(typed(out), "Go on") })
}

// What the poster is told of a post to all stays true: a session with a key
// isn't woken for it later either, as a window lets go of its tab.
func TestAPostToAllWakesNobodyLater(t *testing.T) {
	srv, ts, dir := forumServer(t)
	from, _ := sessionTab(t, ts, dir, "main", claude.Working)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	postAffecting(t, srv, from, nil, "all")
	srv.wakeWaiting(id)
	time.Sleep(200 * time.Millisecond)
	if typed(out) != "" || len(srv.unseenPosts(id)) != 1 {
		t.Errorf("typed %q, to be given %d", typed(out), len(srv.unseenPosts(id)))
	}
}

// One the post is for that can't be woken now is woken once it can be, though
// it was started again and has had no turn since.
func TestOneThatWaitsIsWokenOnceItCanBe(t *testing.T) {
	srv, ts, dir := forumServer(t)
	main, waits, out := hold(t, srv, ts, dir)
	ts.update(waits, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.State, c.Rested = "", time.Now()
		r.Claude = &c
		return true
	})
	srv.drafting(waits, true)
	got := postAffecting(t, srv, main, map[string]any{"text": "The hold is over.", "replyTo": "p1"}, "all")
	if !strings.Contains(got, "1B1 isn't woken yet") {
		t.Errorf("answered %q", got)
	}
	srv.drafting(waits, false)
	srv.wakeWaiting(waits)
	eventually(t, busy, "it to be woken", func() bool { return strings.Contains(typed(out), "The hold is over") })
}

// A session asleep is only said to be woken when nothing else keeps it.
func TestThePosterIsToldTheTruthOfOneAsleep(t *testing.T) {
	srv, ts, dir := forumServer(t)
	main, waits, _ := hold(t, srv, ts, dir)
	ts.update(waits, func(r *store.TabRecord) bool { r.Asleep = true; return true })
	srv.drafting(waits, true)
	got := postAffecting(t, srv, main, map[string]any{"replyTo": "p1"}, "all")
	if strings.Contains(got, "it wakes") || !strings.Contains(got, "1B1 isn't woken yet") {
		t.Errorf("answered %q", got)
	}
}

// One waiting on the user is said too, and with a name that's nobody's.
func TestThePosterIsToldOfOneThatNeedsTheUser(t *testing.T) {
	srv, ts, dir := forumServer(t)
	from, _ := sessionTab(t, ts, dir, "main", claude.Working)
	sessionTab(t, ts, dir, "1B1", claude.NeedsYou)
	for _, to := range [][]string{{"1B"}, {"1B", "mian"}} {
		if got := postAffecting(t, srv, from, nil, to...); !strings.Contains(got, "1B1 isn't woken yet") {
			t.Errorf("to %v answered %q", to, got)
		}
	}
}

// Every name the poster is given works when it's posted to.
func TestNamesThePosterIsGivenWork(t *testing.T) {
	srv, ts, dir := forumServer(t)
	from, _ := sessionTab(t, ts, dir, "main", claude.Working)
	long, _ := keyless(t, ts, dir, "long", "Working out how the oven keeps its heat overnight", claude.Done)
	one, _ := keyless(t, ts, dir, "x1", "Washing up", claude.Done)
	two, _ := keyless(t, ts, dir, "x2", "Washing up", claude.Done)
	keyless(t, ts, dir, "x3", "Baking", claude.Done)
	hidden, _ := keyless(t, ts, dir, "x4", "Icing\u200b", claude.Done)
	got := postAffecting(t, srv, from, nil, "all")
	for _, want := range []string{long, one, two, hidden, "Baking"} {
		if !strings.Contains(got, want) {
			t.Errorf("answered %q, without %s", got, want)
		}
	}
	// The user can't name a session by its title in the forum's tab.
	w := wokenText{idle: []string{"Baking"}}
	if s := w.full("p1", true) + w.short(true); strings.Contains(s, "affects") {
		t.Errorf("the user is told %q", s)
	}
}

// What the spend list says of its length holds for the longest there can be.
func TestWhoIsWokenIsShort(t *testing.T) {
	var many []string
	for range 30 {
		many = append(many, strings.Repeat("w", 16+len(" ()")+saidLong))
	}
	why := slices.Repeat([]string{"the user has something typed in it, and it gets this once that's sent"}, 30)
	w := wokenText{wakes: many[:followMost], idle: many, others: many, yet: many, why: why}
	if n := len(w.full("p12345", false)); n > 1600 {
		t.Errorf("%d characters, over 400 tokens: %s", n, w.full("p12345", false))
	}
	if n := len(w.short(false)); n > 800 {
		t.Errorf("%d characters on low, over 200 tokens: %s", n, w.short(false))
	}
	// The post this is for: five keys.
	usual := wokenText{wakes: []string{"5C1", "5E1"}, idle: []string{"5A1", "5B1", "5D1"}}
	if n := len(usual.full("p449", false)); n > 320 {
		t.Errorf("%d characters, over 80 tokens: %s", n, usual.full("p449", false))
	}
}
