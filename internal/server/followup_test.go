package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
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
	for _, want := range []string{"p3, ", "which wakes 1B1", "1C1 has finished", "affects"} {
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
			if strings.Contains(got, "which wakes") {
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

// What the spend list says of its length holds for the longest there can be.
func TestWhoIsWokenIsShort(t *testing.T) {
	var many []string
	for range 30 {
		many = append(many, strings.Repeat("w", saidLong))
	}
	why := slices.Repeat([]string{"the user has something typed in it, and it gets this once that's sent"}, 30)
	w := wokenText{wakes: many[:followMost], idle: many, others: many, yet: many, why: why}
	if n := len(w.full("p12345", false)); n > 1200 {
		t.Errorf("%d characters, over 300 tokens: %s", n, w.full("p12345", false))
	}
	if n := len(w.short()); n > 520 {
		t.Errorf("%d characters on low, over 130 tokens: %s", n, w.short())
	}
	// The post this is for: five keys.
	usual := wokenText{wakes: []string{"5C1", "5E1"}, idle: []string{"5A1", "5B1", "5D1"}}
	if n := len(usual.full("p449", false)); n > 320 {
		t.Errorf("%d characters, over 80 tokens: %s", n, usual.full("p449", false))
	}
	t.Log(usual.full("p449", false))
}
