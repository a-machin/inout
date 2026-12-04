package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

const forumProject = "sd-616"

// forumServer is a server reading its events, with the folder of project
// sd-616 made.
func forumServer(t *testing.T) (*Server, *Tabs, string) {
	t.Helper()
	srv, ts, _, dir := callServer(t)
	if err := os.MkdirAll(paths.ProjectDir(forumProject), 0o700); err != nil {
		t.Fatal(err)
	}
	return srv, ts, dir
}

// sessionTab is a Claude tab in sd-616 with key and state whose program is
// cat writing what is typed into it to the file it returns.
func sessionTab(t *testing.T, ts *Tabs, dir, key string, state claude.State) (string, string) {
	t.Helper()
	out := filepath.Join(dir, "typed-"+key)
	tab, err := ts.New("command", dir, key, []string{"/bin/sh", "-c", "exec cat > " + out})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	ts.update(id, func(r *store.TabRecord) bool {
		r.Kind, r.ProjectID, r.Key, r.Title = "claude", forumProject, key, "Work on "+key
		r.Claude = &claude.Session{ID: "s-" + key, State: state}
		return true
	})
	return id, out
}

// typed is what has been typed into the tab writing out.
func typed(out string) string {
	b, _ := os.ReadFile(out)
	return string(b)
}

// forumPosts is every post in sd-616's forum.
func forumPosts(t *testing.T) []work.Post {
	t.Helper()
	f, err := work.OpenForum(paths.ProjectDir(forumProject))
	if err != nil {
		t.Fatal(err)
	}
	posts, err := f.Read("", "")
	if err != nil {
		t.Fatal(err)
	}
	return posts
}

func TestWakeText(t *testing.T) {
	p := work.Post{ID: "p17", From: work.From{Key: "1C1", Title: "Session policy"}, Kind: "contract",
		Text: "The session policy endpoint now returns 409 for an expired policy.\n```diff\n+ 409\n```"}
	want := "New forum post for you from 1C1 Session policy, contract: The session policy endpoint now returns 409 for an expired policy. Read it with forum_read p17 and carry on."
	if got := wakeText(p); got != want {
		t.Fatalf("wakeText =\n%q\nwant\n%q", got, want)
	}
	if got := wakeText(work.Post{ID: "p4", From: work.From{Key: "A"}, Kind: "question", Text: "Which way?"}); got != "New forum post for you from A, question: Which way? Read it with forum_read p4 and carry on." {
		t.Fatalf("a question came out as %q", got)
	}
	long := work.Post{ID: "p3", From: work.From{Key: "A"}, Kind: "question", Text: strings.Repeat("word ", 40)}
	got := wakeText(long)
	if !strings.HasPrefix(got, "New forum post for you from A, question: word word") || !strings.Contains(got, "... Read it with forum_read p3 and carry on.") {
		t.Fatalf("a long first line came out as %q", got)
	}
}

// A post naming workstream 1B wakes its newest session, 1B2, once: the
// prompt is typed with Enter, and the forum gets "woke 1B2" from InOut.
// 1B1 (not the newest) and 1A1 (not named) are left alone.
func TestPostWakesDoneSession(t *testing.T) {
	srv, ts, dir := forumServer(t)
	writer, _ := sessionTab(t, ts, dir, "1C1", claude.Working)
	_, old := sessionTab(t, ts, dir, "1B1", claude.Done)
	_, newest := sessionTab(t, ts, dir, "1B2", claude.Done)
	_, other := sessionTab(t, ts, dir, "1A1", claude.Done)

	p, err := srv.postToForum(forumProject, work.Post{
		From: work.From{Tab: writer, Key: "1C1", Title: "Session policy"}, Kind: "contract",
		Text: "The endpoint returns 409.\nMore detail.", Affects: []string{"1B"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := wakeText(p) + "\n"
	eventually(t, 10*time.Second, "the wake prompt to be typed into 1B2", func() bool { return typed(newest) == want })

	posts := forumPosts(t)
	if len(posts) != 2 {
		t.Fatalf("the forum has %d posts, want the post and one note: %+v", len(posts), posts)
	}
	if n := posts[1]; n.Kind != "note" || n.Text != "woke 1B2" || n.From.Key != "InOut" {
		t.Fatalf("the note is %+v", n)
	}

	srv.wake(forumProject, p) // the same post again wakes nobody
	time.Sleep(200 * time.Millisecond)
	if got := typed(newest); got != want {
		t.Fatalf("1B2 was typed into again: %q", got)
	}
	if got := len(forumPosts(t)); got != 2 {
		t.Fatalf("waking again for the same post left %d posts", got)
	}
	if typed(old) != "" || typed(other) != "" {
		t.Fatalf("a session the post doesn't name was typed into: 1B1 %q, 1A1 %q", typed(old), typed(other))
	}
	if got := srv.pendingPosts(srv.tabByKey("1B2")); len(got) != 0 {
		t.Fatalf("a post 1B2 was woken for is still waiting for it: %+v", got)
	}
}

// With a window showing 1B1, the post isn't typed into it: it waits for the
// hook, which gets it once. A restart doesn't deliver it again.
func TestPostWaitsForShownTab(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	eventually(t, 10*time.Second, "the window to show 1B1", func() bool { return srv.shownInWindow(id) })

	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "question", Text: "Which way?", Affects: []string{"1B1"}})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if got := typed(out); got != "" {
		t.Fatalf("a tab a window shows was typed into: %q", got)
	}
	if got := len(forumPosts(t)); got != 1 {
		t.Fatalf("the forum has %d posts, want only the post", got)
	}
	got := srv.pendingPosts(id)
	if len(got) != 1 || got[0].ID != p.ID {
		t.Fatalf("pendingPosts = %+v, want %s", got, p.ID)
	}
	if again := srv.pendingPosts(id); len(again) != 0 {
		t.Fatalf("pendingPosts gave the post twice: %+v", again)
	}

	restarted := newServer(ts, "")
	t.Cleanup(restarted.close)
	if again := restarted.pendingPosts(id); len(again) != 0 {
		t.Fatalf("after a restart pendingPosts gave the post again: %+v", again)
	}
}

// A post to all wakes nobody; each session gets it from the hook.
func TestAllWakesNobody(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	mainID, mainOut := sessionTab(t, ts, dir, "main", claude.Done)
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "Heads up", Affects: []string{"all"}})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if typed(out) != "" || typed(mainOut) != "" {
		t.Fatalf("a post to all typed into a session: 1B1 %q, main %q", typed(out), typed(mainOut))
	}
	if got := len(forumPosts(t)); got != 1 {
		t.Fatalf("the forum has %d posts, want only the post", got)
	}
	for _, tab := range []string{id, mainID} {
		if got := srv.pendingPosts(tab); len(got) != 1 || got[0].ID != p.ID {
			t.Fatalf("pendingPosts(%s) = %+v, want %s", tab, got, p.ID)
		}
	}
}

// A workstream finishing posts status to main, which wakes the main agent.
func TestStatusToMainWakesMainAgent(t *testing.T) {
	srv, ts, dir := forumServer(t)
	writer, writerOut := sessionTab(t, ts, dir, "1B1", claude.Done)
	_, mainOut := sessionTab(t, ts, dir, "main", claude.Done)
	p, err := srv.postToForum(forumProject, work.Post{
		From: work.From{Tab: writer, Key: "1B1", Title: "Expired sign-in"}, Kind: "status",
		Text: "Done: expired sign-in is merged.", Affects: []string{"main"},
	})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the main agent to be woken", func() bool { return typed(mainOut) == wakeText(p)+"\n" })
	if got := typed(writerOut); got != "" {
		t.Fatalf("the writer was typed into: %q", got)
	}
	posts := forumPosts(t)
	if len(posts) != 2 || posts[1].Text != "woke main" {
		t.Fatalf("the forum is %+v, want the post and \"woke main\"", posts)
	}
}

// tabByKey is the id of the tab in sd-616 with key.
func (s *Server) tabByKey(key string) string {
	for _, tab := range s.tabs.List() {
		if r := tab.Record; r.ProjectID == forumProject && r.Key == key {
			return r.ID
		}
	}
	return ""
}
