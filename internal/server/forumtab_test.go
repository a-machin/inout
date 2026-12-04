package server

import (
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// forumTabs is the ids of the forum tabs of project.
func forumTabs(ts *Tabs, project string) []string {
	var out []string
	for _, tab := range ts.List() {
		if r := tab.Record; r.Kind == "forum" && r.ProjectID == project {
			out = append(out, r.ID)
		}
	}
	return out
}

// A post from the forum tab comes from A, with no tab; a float over the
// forum tab, and any other tab, can't post as A.
func TestForumViewPostsAsA(t *testing.T) {
	srv, ts, dir := forumServer(t)
	forum, err := srv.ensureForumTab(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	if _, fail := opCall(t, srv, "forum-post", forum, map[string]any{"kind": "note", "text": "Go with 409 @1B", "affects": []string{"1B"}}); fail != "" {
		t.Fatalf("forum-post from the forum tab failed: %s", fail)
	}
	var posts []work.Post
	opAnswer(t, srv, "forum-read", forum, nil, &posts)
	if len(posts) != 1 || posts[0].From != (work.From{Key: "A"}) || !slices.Equal(posts[0].Affects, []string{"1B"}) {
		t.Fatalf("posts %+v, want one from A", posts)
	}

	f, err := ts.NewFloat(forum, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, fail := opCall(t, srv, "forum-post", f.Record.ID, map[string]any{"kind": "note", "text": "me too"}); fail == "" {
		t.Fatal("a float over the forum tab posted")
	}

	// A session can't take A's key, and a tab that has it anyway can't post.
	worker, _ := sessionTab(t, ts, dir, "1B1", "done")
	withSession(ts, worker, "s-1B1")
	if _, fail := opCall(t, srv, "start-session", worker, map[string]any{"role": "builder", "key": "a"}); fail == "" {
		t.Fatal("start-session gave a session A's key")
	}
	if _, fail := opCall(t, srv, "start-session", worker, map[string]any{"role": "builder", "title": " a "}); fail == "" {
		t.Fatal("start-session titled a session with no key A")
	}
	// One named A anyway (a key and title from before) is never shown as A.
	if got := (work.From{Tab: worker, Title: "A"}).Name(); got != "session A" {
		t.Fatalf("a session titled A is shown as %q", got)
	}
	if got := wakeText(work.Post{ID: "p9", From: work.From{Tab: worker, Title: "A"}, Kind: "decision", Text: "Ship it."}); !strings.Contains(got, "from session A, decision") {
		t.Fatalf("wake prompt %q", got)
	}
	inProject(ts, worker, forumProject, "", "A", "")
	if _, fail := opCall(t, srv, "forum-post", worker, map[string]any{"kind": "note", "text": "I am A"}); fail == "" {
		t.Fatal("a tab with key A posted")
	}
	opAnswer(t, srv, "forum-read", forum, nil, &posts)
	if len(posts) != 1 {
		t.Fatalf("posts %+v, want only A's own", posts)
	}

	// The forum tab is never given posts as a session is.
	if _, fail := opCall(t, srv, "forum-post", forum, map[string]any{"kind": "note", "text": "To everyone", "affects": []string{"all"}}); fail != "" {
		t.Fatal(fail)
	}
	if got := srv.unseenPosts(forum); len(got) != 0 {
		t.Fatalf("the forum tab has posts waiting for it: %+v", got)
	}
}

// The first post in a project opens its forum tab, and a planned project's
// main agent opens it as it starts. There is never a second one, and once
// closed only the window's forum key opens it again.
func TestOneForumTabPerProject(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "worker")
	if err := os.MkdirAll(paths.ProjectDir(forumProject), 0o700); err != nil {
		t.Fatal(err)
	}
	worker := ids["worker"]
	inProject(ts, worker, forumProject, "builder", "1B1", "Expired sign-in")
	if got := forumTabs(ts, forumProject); len(got) != 0 {
		t.Fatalf("a forum tab before any post: %v", got)
	}
	if _, fail := opCall(t, srv, "forum-post", worker, map[string]any{"kind": "status", "text": "Started."}); fail != "" {
		t.Fatal(fail)
	}
	got := forumTabs(ts, forumProject)
	if len(got) != 1 {
		t.Fatalf("forum tabs after the first post: %v", got)
	}
	forum := ts.Get(got[0]).Record
	if !forum.InBar() || forum.Parent != "" || forum.OpenedBy != nil || forum.Name != "Forum" ||
		!slices.Equal(forum.Argv, forumArgv(forumProject)) || !slices.Contains(forum.Env, "INOUT_COLOUR_TEXT=#d7d9e6") {
		t.Fatalf("forum tab %+v", forum)
	}
	if _, fail := opCall(t, srv, "forum-post", worker, map[string]any{"kind": "status", "text": "Still going."}); fail != "" {
		t.Fatal(fail)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if id, err := srv.ensureForumTab(forumProject); err != nil || id != forum.ID {
				t.Errorf("ensureForumTab gave %q, %v, want %s", id, err, forum.ID)
			}
		}()
	}
	wg.Wait()
	if got := forumTabs(ts, forumProject); !slices.Equal(got, []string{forum.ID}) {
		t.Fatalf("forum tabs %v, want only %s", got, forum.ID)
	}
	if _, err := srv.moveTab(forum.ID, ""); err == nil {
		t.Fatal("the forum tab moved out of its project")
	}

	// Closed, it stays closed through more posts, and out of the tab history.
	ts.Close(forum.ID)
	eventually(t, 5*time.Second, "the forum tab to close", func() bool { return len(forumTabs(ts, forumProject)) == 0 })
	if _, fail := opCall(t, srv, "forum-post", worker, map[string]any{"kind": "status", "text": "Done."}); fail != "" {
		t.Fatal(fail)
	}
	if got := forumTabs(ts, forumProject); len(got) != 0 {
		t.Fatalf("a later post opened the forum again: %v", got)
	}
	for _, c := range ts.ClosedTabs() {
		if c.Record.Kind == "forum" {
			t.Fatalf("the forum tab is in the tab history: %+v", c)
		}
	}
}

// A planned project's main agent opens its forum as it starts, whether the
// harness makes it or A does from a window.
func TestPlannedProjectOpensItsForum(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t)
	var made projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], map[string]any{"name": "SD-900", "shape": "planned"}, &made)
	if got := forumTabs(ts, made.Project); len(got) != 1 {
		t.Fatalf("forum tabs of %q: %v", made.Project, got)
	}
}

// The window's forum message moves it to the project's forum tab, opening
// it when it is closed; at the top level it is refused.
func TestWindowGoesToTheForum(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	if err := os.MkdirAll(paths.ProjectDir("sd-616"), 0o700); err != nil {
		t.Fatal(err)
	}
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("sd-616")
	c.send(protocol.Message{Type: protocol.TypeForum, Project: "sd-616"})
	forum := c.movedTo("", "sd-616")
	if r := ts.Get(forum).Record; r.Kind != "forum" || r.ProjectID != "sd-616" {
		t.Fatalf("moved to %+v", r)
	}
	c.send(protocol.Message{Type: protocol.TypeGoToNumber, Index: 2})
	c.focusedOn(ids["main"])
	c.send(protocol.Message{Type: protocol.TypeForum, Project: "sd-616"})
	c.focusedOn(forum)
	if got := forumTabs(ts, "sd-616"); !slices.Equal(got, []string{forum}) {
		t.Fatalf("forum tabs %v", got)
	}
	c.send(protocol.Message{Type: protocol.TypeForum, ID: "f1"})
	c.next("the top level refused", func(m protocol.Message) bool {
		return m.Type == protocol.TypeError && m.ID == "f1" && strings.Contains(m.Text, "top level has no forum")
	})
}

// A forum tab whose program was lost comes back as the forum, running this
// build's forum program, even with reopenTabs off.
func TestForumTabRestoredAsForum(t *testing.T) {
	dir := setup(t)
	rec := store.TabRecord{ID: "goneforum", Kind: "forum", Cwd: dir, Argv: []string{"/old/inout", "forum", "sd-616"},
		ProjectID: "sd-616", Name: "Forum", Renamed: true}
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: false})
	ts.claudeHome = t.TempDir()
	t.Cleanup(ts.CloseAll)
	Start(ts, []store.TabRecord{rec})
	back := ts.Get(rec.ID)
	if back == nil {
		t.Fatalf("the forum tab wasn't brought back; tab history %+v", ts.ClosedTabs())
	}
	if r := back.Record; r.Kind != "forum" || !slices.Equal(r.Argv, forumArgv("sd-616")) || !slices.Contains(r.Env, "INOUT_COLOUR_TEXT=#d7d9e6") {
		t.Fatalf("brought back as %+v", r)
	}
}

// A forum tab that couldn't be opened on a project's first post is tried
// again on its next post.
func TestForumTabTriedAgainOnTheNextPost(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "worker")
	if err := os.MkdirAll(paths.ProjectDir(forumProject), 0o700); err != nil {
		t.Fatal(err)
	}
	worker := ids["worker"]
	inProject(ts, worker, forumProject, "builder", "1B1", "Expired sign-in")
	bin := os.Getenv("INOUT_BIN")
	t.Setenv("INOUT_BIN", "/nonexistent/inout") // no holder can start
	if _, fail := opCall(t, srv, "forum-post", worker, map[string]any{"kind": "status", "text": "Started."}); fail != "" {
		t.Fatal(fail)
	}
	if got := forumTabs(ts, forumProject); len(got) != 0 {
		t.Fatalf("forum tabs %v with no binary to run", got)
	}
	t.Setenv("INOUT_BIN", bin)
	if _, fail := opCall(t, srv, "forum-post", worker, map[string]any{"kind": "status", "text": "Still going."}); fail != "" {
		t.Fatal(fail)
	}
	if got := forumTabs(ts, forumProject); len(got) != 1 {
		t.Fatalf("forum tabs %v after the second post", got)
	}
	if srv.forumTabFailedFor(forumProject) {
		t.Fatal("still marked as failed once open")
	}
}
