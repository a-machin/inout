package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// These hold open the gap between a reopened tab's program starting and
// Server.reopened, by calling Tabs.Reopen and not that.

// marked is a closed session that was given one post, and its id.
func marked(t *testing.T) (*Server, *Tabs, string) {
	t.Helper()
	srv, ts, dir := forumServer(t)
	if _, err := srv.work.Create("AB-642", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	id, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	ts.update(id, func(r *store.TabRecord) bool {
		r.Kind, r.Claude, r.Created = "shell", nil, time.Now().Add(-time.Hour).Unix()
		return true
	})
	if _, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "main"}, Kind: "status", Text: "Old", Affects: []string{"1B1"}}); err != nil {
		t.Fatal(err)
	}
	if got := srv.pendingPosts(id); len(got) != 1 {
		t.Fatalf("it was given %d posts", len(got))
	}
	closeAndWait(t, ts, id)
	return srv, ts, id
}

func marksIn(t *testing.T, srv *Server) map[string]tabMarks {
	t.Helper()
	pf, err := srv.forumFor(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	pf.mu.Lock()
	defer pf.mu.Unlock()
	out := map[string]tabMarks{}
	for id, m := range pf.marks {
		out[id] = *m
	}
	return out
}

// What a hook gives a Claude, and what wakes any session, both go by this.
func TestAReopenedTabHasItsPostsAsItStarts(t *testing.T) {
	srv, ts, id := marked(t)
	var early map[string]tabMarks
	launchedHook(func(string) { early = marksIn(t, srv) })
	t.Cleanup(func() { addLaunched.Store(nil) })
	got, err := ts.Reopen(id, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	now := got.Tab.Record.ID
	if m, ok := early[now]; !ok || len(m.Delivered) != 1 || len(m.Was) != 1 || m.Was[0] != id {
		t.Errorf("as its program started the marks were %+v", early)
	}
	if posts := srv.unseenPosts(now); len(posts) != 0 {
		t.Errorf("it would be given %+v again", posts)
	}
	srv.reopened(got)
	if m := marksIn(t, srv); len(m) != 1 || len(m[now].Was) != 1 || len(m[now].Delivered) != 1 {
		t.Errorf("in the end the marks are %+v", m)
	}
}

func TestATabThatCantBeReopenedKeepsItsPosts(t *testing.T) {
	srv, ts, id := marked(t)
	launchedHook(func(string) {
		ts.mu.Lock()
		ts.closed = true
		ts.mu.Unlock()
	})
	t.Cleanup(func() { addLaunched.Store(nil) })
	_, err := ts.Reopen(id, 0, "")
	ts.mu.Lock()
	ts.closed = false // for the clean-up
	ts.mu.Unlock()
	if !errors.Is(err, errStopping) || errors.Is(err, errLeftRunning) {
		t.Fatalf("reopening gave %v", err)
	}
	m := marksIn(t, srv)
	if len(m) != 1 || len(m[id].Delivered) != 1 || len(m[id].Was) != 0 {
		t.Errorf("the marks are %+v", m)
	}
}

// The next server lists it under its new id, so that's where they stay.
func TestATabLeftToTheNextServerTakesItsPosts(t *testing.T) {
	srv, ts, id := marked(t)
	now := ""
	launchedHook(func(new string) { now = new; ts.DetachAll() })
	t.Cleanup(func() { addLaunched.Store(nil) })
	if _, err := ts.Reopen(id, 0, ""); !errors.Is(err, errLeftRunning) {
		t.Fatalf("reopening gave %v", err)
	}
	if m := marksIn(t, srv); len(m) != 1 || len(m[now].Delivered) != 1 {
		t.Errorf("the marks are %+v, and it's now %s", m, now)
	}
}

// An agent other than Claude is typed what waits for it as soon as it's idle.
func TestACodexReopenedIsNotSentAnOldPost(t *testing.T) {
	j, _ := newJourney(t)
	actor(t, j.dir, "codex", true, true)
	writeRole(t, "digger", "", "Dig.")
	j.id, _ = startID(t, j.srv, "start-session", j.main, map[string]any{"role": "digger", "agent": "codex", "prompt": "first", "key": "1B2", "title": "Dig"})
	heardBy(t, j.dir, j.id, "message: first")
	j.finished()
	j.posts("One thing")
	heardBy(t, j.dir, j.id, "message: New forum post...")
	j.finished()
	closeAndWait(t, j.ts, j.id)
	got, err := j.ts.Reopen(j.id, 0, "")
	must(t, err)
	j.id = got.Tab.Record.ID
	ready(t, j.ts, j.id)
	j.srv.wakeWaiting(j.id)
	time.Sleep(time.Second)
	if b, _ := os.ReadFile(filepath.Join(j.dir, j.id+".heard")); strings.Contains(string(b), "One thing") {
		t.Errorf("it was sent the post again:\n%s", b)
	}
	j.srv.reopened(got)
}
