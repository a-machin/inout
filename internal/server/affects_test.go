package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
)

// keyless is a sessionTab with no key, called title.
func keyless(t *testing.T, ts *Tabs, dir, name, title string, state claude.State) (string, string) {
	t.Helper()
	id, out := sessionTab(t, ts, dir, name, state)
	ts.update(id, func(r *store.TabRecord) bool { r.Key, r.Title = "", title; return true })
	return id, out
}

func postAffecting(t *testing.T, srv *Server, from string, args map[string]any, affects ...string) string {
	t.Helper()
	all := map[string]any{"kind": "note", "text": "The oven is on.", "affects": affects}
	for k, v := range args {
		all[k] = v
	}
	got, fail := opCall(t, srv, "forum-post", from, all)
	if fail != "" {
		t.Fatalf("forum-post to %v failed: %s", affects, fail)
	}
	return got
}

// A session with no key is woken by its tab's id or its title, as one with a
// key is by any of the three.
func TestAPostFindsASessionByItsIDOrTitle(t *testing.T) {
	for name, to := range map[string]func(id string) string{
		"id":    func(id string) string { return id },
		"title": func(string) string { return "baking and tasting" },
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			from, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
			id, out := keyless(t, ts, dir, "baker", "Baking and tasting", claude.Done)
			_, other := keyless(t, ts, dir, "other", "Washing up", claude.Done)
			if got := postAffecting(t, srv, from, nil, to(id)); got != "p1" {
				t.Fatalf("answered %q", got)
			}
			p := forumPosts(t)[0]
			eventually(t, 10*time.Second, "the session to be woken", func() bool { return typed(out) == wakeText(p)+"\n" })
			eventually(t, 10*time.Second, "the note saying so", func() bool { return len(forumPosts(t)) == 2 })
			if got := forumPosts(t)[1].Text; got != "woke Baking and tasting" {
				t.Errorf("the note is %q", got)
			}
			if !slices.Equal(p.Affects, []string{"Baking and tasting"}) {
				t.Errorf("the forum says it affects %v", p.Affects)
			}
			if typed(other) != "" {
				t.Error("another session was woken")
			}
		})
	}
	srv, ts, dir := forumServer(t)
	from, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	main, _ := sessionTab(t, ts, dir, "main", claude.Working)
	if got := postAffecting(t, srv, from, nil, main); got != "p1" {
		t.Fatalf("answered %q", got)
	}
	if p := forumPosts(t)[0]; !slices.Equal(p.Affects, []string{"main"}) || len(srv.unseenPosts(main)) != 1 {
		t.Errorf("a session with a key was named by its id as %v", p.Affects)
	}
}

// One that's working is given it by its hook, whatever it's called by then, and
// one that stops without having been given it is woken.
func TestAPostWaitsForASessionWithNoKey(t *testing.T) {
	srv, ts, dir := forumServer(t)
	from, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	id, out := keyless(t, ts, dir, "baker", "Baking", claude.Working)
	postAffecting(t, srv, from, nil, "all")
	postAffecting(t, srv, from, nil, "Baking")
	ts.update(id, func(r *store.TabRecord) bool { r.Title = "Icing"; return true })
	if got := srv.unseenPosts(id); len(got) != 2 {
		t.Fatalf("it's to be given %+v", got)
	}
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "Stop", SessionID: "s-baker"})
	// Not for the first, as a post to all wakes nobody.
	want := wakeText(forumPosts(t)[1]) + "\n"
	eventually(t, 10*time.Second, "it to be woken as it stopped", func() bool { return typed(out) != "" })
	if got := typed(out); got != want {
		t.Errorf("typed %q, want %q", got, want)
	}
}

// later takes the same names, whichever of them affects has.
func TestLaterFindsASessionByItsIDOrTitle(t *testing.T) {
	srv, ts, dir := forumServer(t)
	from, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	id, out := keyless(t, ts, dir, "baker", "Baking", claude.Done)
	postAffecting(t, srv, from, map[string]any{"later": []string{id}}, "Baking")
	time.Sleep(100 * time.Millisecond)
	if typed(out) != "" || len(srv.unseenPosts(id)) != 1 {
		t.Errorf("typed %q, to be given %d", typed(out), len(srv.unseenPosts(id)))
	}
	sessionTab(t, ts, dir, "1C1", claude.Working)
	postAffecting(t, srv, from, map[string]any{"later": []string{"Work on 1C1"}}, "1C")
	if _, fail := opCall(t, srv, "forum-post", from, map[string]any{"kind": "note", "text": "x", "affects": []string{"Baking"}, "later": []string{"main"}}); !strings.Contains(fail, `later names "main"`) {
		t.Errorf("a name that isn't in affects failed with %q", fail)
	}
}

// When nobody is found the poster is told who could be.
func TestAPostToNobodySaysWhoThereIs(t *testing.T) {
	srv, ts, dir := forumServer(t)
	from, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	sessionTab(t, ts, dir, "main", claude.Working)
	keyless(t, ts, dir, "baker", "Baking", claude.Working)
	one, _ := keyless(t, ts, dir, "x1", "Washing up", claude.Working)
	two, _ := keyless(t, ts, dir, "x2", "Washing up", claude.Working)
	got := postAffecting(t, srv, from, nil, "Washing up")
	for _, want := range []string{"2 open sessions in this project are named Washing up", `"main"`, `"Baking"`, one, two} {
		if !strings.Contains(got, want) {
			t.Errorf("answered %q, without %s", got, want)
		}
	}
	if strings.Contains(got, `"1B1"`) {
		t.Errorf("the poster itself is offered: %q", got)
	}
}

// A tab that's been renamed goes by its new name too, and one with another
// session's key for a title doesn't bring that session its posts.
func TestAPostFindsARenamedSession(t *testing.T) {
	srv, ts, dir := forumServer(t)
	from, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	id, _ := keyless(t, ts, dir, "baker", "docs", claude.Working)
	keyed, _ := sessionTab(t, ts, dir, "docs1", claude.Working)
	ts.update(id, func(r *store.TabRecord) bool { r.Name = "Icing"; return true })
	if got := postAffecting(t, srv, from, nil, "Icing"); got != "p1" {
		t.Errorf("answered %q", got)
	}
	if len(srv.unseenPosts(id)) != 1 || len(srv.unseenPosts(keyed)) != 0 {
		t.Errorf("it has %d posts and the other %d", len(srv.unseenPosts(id)), len(srv.unseenPosts(keyed)))
	}
}

// A title can't take what's for others: one called main or all is known by its
// id.
func TestATitleIsNeverTakenForAKey(t *testing.T) {
	srv, ts, dir := forumServer(t)
	from, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	id, _ := keyless(t, ts, dir, "x1", "all", claude.Working)
	other, _ := keyless(t, ts, dir, "x2", "main", claude.Working)
	postAffecting(t, srv, from, nil, id)
	if got := srv.unseenPosts(other); len(got) != 0 {
		t.Errorf("a post to one called all went to everyone: %+v", got)
	}
	if got := postAffecting(t, srv, from, nil, "main"); !strings.Contains(got, "is named main") || len(srv.unseenPosts(other)) != 0 {
		t.Errorf("one called main was taken for the main agent: %q", got)
	}
}

func recordsFor(rs ...store.TabRecord) []store.TabRecord {
	for i := range rs {
		if rs[i].Kind == "" {
			rs[i].Kind = "claude"
		}
	}
	return rs
}

// A post to one session by its id is for no other, whatever their keys.
func TestAnIDReachesOneSession(t *testing.T) {
	for what, rs := range map[string][]store.TabRecord{
		"a workstream for a key":      recordsFor(store.TabRecord{ID: "t1", Key: "1B"}, store.TabRecord{ID: "t2", Key: "1B2"}),
		"all for a key":               recordsFor(store.TabRecord{ID: "t1", Key: "all"}, store.TabRecord{ID: "t2", Key: "1B2"}),
		"another's workstream, title": recordsFor(store.TabRecord{ID: "t1", Title: "docs"}, store.TabRecord{ID: "t2", Key: "docs1"}),
	} {
		names, _, none := addressed(rs, []string{"t1"})
		if got := reached(rs, []string{"t1"}); !slices.Equal(got, []string{"t1"}) || slices.Contains(names, "all") || len(none) > 0 {
			t.Errorf("%s: it's for %v as %v, none %v", what, got, names, none)
		}
	}
	rs := recordsFor(store.TabRecord{ID: "t1", Key: "1B"}, store.TabRecord{ID: "t2", Key: "1B2"})
	if got := laterFor(rs, []string{"t1"}); !slices.Equal(got, []string{"t1"}) {
		t.Errorf("later is %v", got)
	}
}

// Each name whoThereIs offers reaches the session it's offered for.
func TestEveryNameOfferedWorks(t *testing.T) {
	rs := recordsFor(store.TabRecord{ID: "t0", Title: "Me"}, store.TabRecord{ID: "t1", Title: "Docs", Name: "Icing"},
		store.TabRecord{ID: "t2", Name: "Docs"}, store.TabRecord{ID: "t3", Title: "t1"}, store.TabRecord{ID: "t4", Key: "1B1"}, store.TabRecord{ID: "t5", Key: "all"},
		store.TabRecord{ID: "t6", Title: "Oven\u200b"})
	who := whoThereIs(rs, "t0")
	for _, want := range []string{`"Docs", `, `"t2" (Docs)`, `"t3" (t1)`, `"1B1"`, `"t5" (all)`, `"t6" (Oven)`} {
		if !strings.Contains(who, want) {
			t.Errorf("%s isn't in %s", want, who)
		}
	}
}

func TestLaterIsAmongThoseAffected(t *testing.T) {
	rs := recordsFor(store.TabRecord{ID: "t1", Key: "1B1", Title: "Old"}, store.TabRecord{ID: "t2", Key: "1B2"},
		store.TabRecord{ID: "t3", Title: "Wash"}, store.TabRecord{ID: "t4", Title: "Wash"})
	for _, c := range []struct {
		affects, later string
		ok             bool
	}{
		{"1B", "1B", true}, {"1B", "1B2", true}, {"1B", "t2", true}, {"1B2", "1B", true}, {"t2", "1B", true}, {"Wash", "WASH", true}, {"9Z", "9Z", true},
		{"1B", "1B1", false}, {"1B", "Old", false}, {"1B2", "t3", false}, {"9Z", "8Z", false}, {"1B2", "1b2", false},
	} {
		if err := laterNames(rs, []string{c.later}, []string{c.affects}); (err == nil) != c.ok {
			t.Errorf("affects %s, later %s: %v", c.affects, c.later, err)
		}
	}
}

// One name twice is said once.
func TestAffectsIsSaidOnce(t *testing.T) {
	rs := recordsFor(store.TabRecord{ID: "t3", Title: "Wash"}, store.TabRecord{ID: "t4", Title: "Wash"}, store.TabRecord{ID: "t5", Title: "Dry"})
	names, tabs, none := addressed(rs, []string{"Dry", "t5", "Wash", "wash"})
	if !slices.Equal(tabs, []string{"t5"}) || !slices.Equal(none, []string{"Wash"}) || names[0] != "Dry" || names[1] != "Wash" {
		t.Errorf("%v %v %v", names, tabs, none)
	}
}

// A session with no key that's closed and reopened has another id, and is still
// given what named it before.
func TestAReopenedSessionWithNoKeyKeepsItsPosts(t *testing.T) {
	srv, ts, dir := forumServer(t)
	from, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	id, _ := keyless(t, ts, dir, "baker", "Baking", claude.Working)
	postAffecting(t, srv, from, nil, "Baking")
	old := ts.Get(id).Record
	now, _ := keyless(t, ts, dir, "again", "Baking", claude.Working)
	ts.update(now, func(r *store.TabRecord) bool { r.Created = old.Created; return true })
	srv.carryMarks(ts.Get(now).Record.ProjectID, id, now)
	if got := srv.unseenPosts(now); len(got) != 1 {
		t.Errorf("it has %d posts to be given", len(got))
	}
}
