package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

const forumProject = "ab-616"

// forumServer is a server reading its events, with the folder of project
// ab-616 made.
func forumServer(t *testing.T) (*Server, *Tabs, string) {
	t.Helper()
	srv, ts, _, dir := callServer(t)
	if err := os.MkdirAll(paths.ProjectDir(forumProject), 0o700); err != nil {
		t.Fatal(err)
	}
	return srv, ts, dir
}

// sessionTab is a Claude tab in ab-616 with key and state whose program is
// cat, taken as its Claude, with an empty prompt box drawn, writing what is
// typed into it to the file it returns.
func sessionTab(t *testing.T, ts *Tabs, dir, key string, state claude.State) (string, string) {
	t.Helper()
	out := filepath.Join(dir, "typed-"+key)
	drawn := filepath.Join(dir, "box-"+key)
	if err := os.WriteFile(drawn, []byte(emptyBox+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tab, err := ts.New("command", dir, key, []string{"/bin/sh", "-c", "cat " + drawn + "; exec cat > " + out})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, busy, "the prompt box", func() bool { return strings.Contains(lastLines(tab.Term, 40), "auto mode on") })
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	ts.update(id, func(r *store.TabRecord) bool {
		r.Kind, r.ProjectID, r.Key, r.Title = "claude", forumProject, key, "Work on "+key
		r.Claude = &claude.Session{ID: "s-" + key, PID: pid, State: state}
		return true
	})
	return id, out
}

// typed is what has been typed into the tab writing out.
func typed(out string) string {
	b, _ := os.ReadFile(out)
	return string(b)
}

// forumPosts is every post in ab-616's forum.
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
	want := "New forum post for you from 1C1 Session policy, contract: The session policy endpoint now returns 409 for an expired policy. The post comes with this message, so carry on from it. If it isn't there, read it with forum_read since p16."
	if got := wakeText(p); got != want {
		t.Fatalf("wakeText =\n%q\nwant\n%q", got, want)
	}
	if got := wakeText(work.Post{ID: "p4", From: work.From{Key: "A"}, Kind: "question", Text: "Which way?"}); got != "New forum post for you from the user, question: Which way? The post comes with this message, so carry on from it. If it isn't there, read it with forum_read since p3." {
		t.Fatalf("a question came out as %q", got)
	}
	away := work.Post{ID: "p9", From: work.From{Key: "main", Title: "Shop", Home: "shop"}, Kind: "question", Text: "Which way?"}
	if got := wakeText(away); !strings.HasSuffix(got, ` An answer reaches them only with forum_post's project set to "shop".`) {
		t.Fatalf("one from another project came out as %q", got)
	}
	long := work.Post{ID: "p3", From: work.From{Key: "A"}, Kind: "question", Text: strings.Repeat("word ", 40)}
	got := wakeText(long)
	if !strings.HasPrefix(got, "New forum post for you from the user, question: word word") || !strings.Contains(got, "... The post comes with this message, so carry on from it. If it isn't there, read it with forum_read since p2.") {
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

	eventually(t, 10*time.Second, "the note saying 1B2 was woken", func() bool { return len(forumPosts(t)) == 2 })
	posts := forumPosts(t)
	if n := posts[1]; n.Kind != "note" || n.Text != "woke 1B2" || n.From.Key != "InOut" {
		t.Fatalf("the note is %+v", n)
	}
	eventually(t, 10*time.Second, "the note in the history", func() bool {
		return slices.ContainsFunc(srv.history.list(), func(n protocol.Notification) bool {
			return n.Kind == protocol.NotifyForum && n.Project == forumProject && n.Text == "note: woke 1B2"
		})
	})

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
	// The prompt's hook gives 1B2 the whole post, once.
	id := tabByKey(srv, "1B2")
	if got := srv.pendingPosts(id); len(got) != 1 || got[0].Text != p.Text {
		t.Fatalf("the hook gives %+v with the wake, want the post itself", got)
	}
	if got := srv.pendingPosts(id); len(got) != 0 {
		t.Fatalf("the post is given again: %+v", got)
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
	eventually(t, 10*time.Second, "the note saying main was woken", func() bool { return len(forumPosts(t)) == 2 })
	if got := typed(writerOut); got != "" {
		t.Fatalf("the writer was typed into: %q", got)
	}
	posts := forumPosts(t)
	if len(posts) != 2 || posts[1].Text != "woke main" {
		t.Fatalf("the forum is %+v, want the post and \"woke main\"", posts)
	}
}

// tabByKey is the id of the tab in ab-616 with key.
func tabByKey(s *Server, key string) string {
	for _, tab := range s.tabs.List() {
		if r := tab.Record; r.ProjectID == forumProject && r.Key == key {
			return r.ID
		}
	}
	return ""
}

// notes is the notes InOut has posted in ab-616's forum.
func notes(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, p := range forumPosts(t) {
		if p.From.Key == "InOut" {
			out = append(out, p.Text)
		}
	}
	return out
}

// Something A typed into a done tab and left without sending holds the
// wake: the post waits for the hook. Once A sends it, a post wakes the tab.
func TestDraftHoldsTheWake(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	other, _ := sessionTab(t, ts, dir, "1A1", claude.Working)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.typeText(id, "let's also")
	eventually(t, 10*time.Second, "the draft to be noted", func() bool { return srv.wakeFactsOf(id).Draft })
	c.show(other, 80, 24, other) // A goes to another tab, leaving the draft
	eventually(t, 10*time.Second, "1B1 to be shown nowhere", func() bool { return !srv.shownInWindow(id) })

	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "One thing", Affects: []string{"1B1"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := notes(t); len(got) != 0 {
		t.Fatalf("a tab holding A's draft was woken: %v", got)
	}
	if got := srv.pendingPosts(id); len(got) != 1 || got[0].ID != p.ID {
		t.Fatalf("pendingPosts = %+v, want %s", got, p.ID)
	}

	c.typeText(id, "\r")
	eventually(t, 10*time.Second, "Enter to clear the draft", func() bool { return !srv.wakeFactsOf(id).Draft })
	eventually(t, 10*time.Second, "cat to get A's line", func() bool { return typed(out) == "let's also\n" })
	p2, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "Another", Affects: []string{"1B1"}})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the wake once A's line was sent", func() bool { return typed(out) == "let's also\n"+wakeText(p2)+"\n" })
}

// Two posts close together wake a session once: after the first wake it
// is still done until its Claude starts, so the second waits for the hook.
// Once its state moves, a later post wakes it again.
func TestTwoPostsWakeOnce(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	post := func(text string) work.Post {
		t.Helper()
		p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: text, Affects: []string{"1B"}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p1, p2 := post("First"), post("Second")
	eventually(t, 10*time.Second, "the first wake", func() bool { return typed(out) == wakeText(p1)+"\n" })
	eventually(t, 10*time.Second, "its note", func() bool { return len(notes(t)) == 1 })
	if got := srv.pendingPosts(id); len(got) != 2 || got[0].ID != p1.ID || got[1].ID != p2.ID {
		t.Fatalf("pendingPosts = %+v, want %s, which woke it, and %s", got, p1.ID, p2.ID)
	}

	srv.claudeMoved(id, claude.Event{Name: "UserPromptSubmit"}, claude.Done, claude.Working) // it started, and has since stopped
	p3 := post("Third")
	eventually(t, 10*time.Second, "the next wake", func() bool { return typed(out) == wakeText(p1)+"\n"+wakeText(p3)+"\n" })
	if got := typed(out); strings.Contains(got, wakeText(p2)) {
		t.Fatalf("the second post was typed too: %q", got)
	}
}

// A Claude suspended with Ctrl+Z isn't woken: its shell would get the prompt
// and run it. The post waits for its hook, once A has it going again.
func TestSuspendedClaudeIsntWoken(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, pid, _ := claudeInShell(t, ts, dir, "1B1")
	suspend(t, ts, id, pid)
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "question", Text: "Which way?", Affects: []string{"1B1"}})
	if err != nil {
		t.Fatal(err)
	}
	drained(t, srv, id)
	time.Sleep(200 * time.Millisecond)
	if lines, _, _ := ts.Get(id).Term.Screen(); strings.Contains(strings.Join(lines, "\n"), "New forum post") {
		t.Fatalf("the wake was typed into the shell: %q", lines)
	}
	if len(notes(t)) != 0 || srv.wakeFactsOf(id).Starting {
		t.Fatalf("notes %v, starting %v", notes(t), srv.wakeFactsOf(id).Starting)
	}
	if got := srv.pendingPosts(id); len(got) != 1 || got[0].ID != p.ID {
		t.Fatalf("pendingPosts = %+v, want %s", got, p.ID)
	}
}

// A post that waited because a window showed the tab wakes it once the
// window stops showing it.
func TestLeavingWakesWaitingPost(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	other, _ := sessionTab(t, ts, dir, "1A1", claude.Working)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	eventually(t, 10*time.Second, "the window to show 1B1", func() bool { return srv.shownInWindow(id) })
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "question", Text: "Which way?", Affects: []string{"1B1"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := notes(t); len(got) != 0 {
		t.Fatalf("a shown tab was woken: %v", got)
	}
	c.show(other, 80, 24, other)
	eventually(t, 10*time.Second, "1B1 to be woken once A left it", func() bool { return typed(out) == wakeText(p)+"\n" })
	eventually(t, 10*time.Second, "the note", func() bool { return slices.Equal(notes(t), []string{"woke 1B1"}) })
	if got := srv.pendingPosts(id); len(got) != 1 || got[0].ID != p.ID {
		t.Fatalf("the wake's hook gives %+v, want %s", got, p.ID)
	}
}

// A new session's posts start when its tab was made: 1B2 isn't given the
// posts to 1B from before it was there.
func TestPendingPostsStartWhenTabMade(t *testing.T) {
	srv, ts, dir := forumServer(t)
	var shift atomic.Int64
	srv.setClock(func() time.Time { return time.Now().Add(time.Duration(shift.Load())) })
	sessionTab(t, ts, dir, "1B1", claude.Working)
	shift.Store(int64(-time.Hour))
	if _, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "Old", Affects: []string{"1B"}}); err != nil {
		t.Fatal(err)
	}
	shift.Store(0)
	id, _ := sessionTab(t, ts, dir, "1B2", claude.Working)
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "New", Affects: []string{"1B"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := srv.pendingPosts(id); len(got) != 1 || got[0].ID != p.ID {
		t.Fatalf("pendingPosts = %+v, want only %s", got, p.ID)
	}
}

// A float a window shows counts as shown, and so does the tab it floats
// over.
func TestShownCountsFloats(t *testing.T) {
	srv, ts, dir := forumServer(t)
	owner, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	fl, err := ownedShell(ts, owner, dir)
	if err != nil {
		t.Fatal(err)
	}
	c := pipeClient(t, srv)
	c.hello()
	c.show(fl.Record.ID, 80, 24, fl.Record.ID)
	eventually(t, 10*time.Second, "the float to count as shown", func() bool { return srv.shownInWindow(fl.Record.ID) })
	if !srv.shownInWindow(owner) {
		t.Fatal("the tab under a shown float doesn't count as shown")
	}
}

// forum-pending offers a tab the posts waiting for it, with the project
// they are in, and nothing to a tab outside a project; they stay on offer
// until forum-delivered says they were given.
func TestForumPendingCall(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	plain, err := ts.New("command", dir, "plain", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	post, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "Heads up", Affects: []string{"all"}})
	if err != nil {
		t.Fatal(err)
	}
	pending := func(tab string) forumPending {
		reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "forum-pending", Caller: tab})
		var got forumPending
		if reply.Error != "" || json.Unmarshal(reply.Data, &got) != nil {
			t.Fatalf("forum-pending: %+v", reply)
		}
		return got
	}
	ack := func(tab string, ids ...string) {
		args, _ := json.Marshal(map[string]any{"ids": ids})
		if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "forum-delivered", Caller: tab, Args: args}); reply.Error != "" {
			t.Fatalf("forum-delivered: %+v", reply)
		}
	}
	if got := pending(id); len(got.Posts) != 1 || got.Project != forumProject {
		t.Fatalf("forum-pending = %+v", got)
	}
	if got := pending(id); len(got.Posts) != 1 {
		t.Fatalf("a fetch nobody acknowledged wasn't offered again: %+v", got)
	}
	ack(id, post.ID)
	if got := pending(id); len(got.Posts) != 0 {
		t.Fatalf("the post was given twice: %+v", got)
	}
	if got := pending(plain.Record.ID); len(got.Posts) != 0 {
		t.Fatalf("a tab outside a project got %+v", got)
	}
}

// A Claude in a float is given none of its owner tab's posts and can't
// mark them as given: they are the owner's own Claude's, which still gets
// them.
func TestForumPendingForAFloat(t *testing.T) {
	srv, ts, dir := forumServer(t)
	owner, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	fl, err := ts.New("command", dir, "float", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	ts.update(fl.Record.ID, func(r *store.TabRecord) bool { r.FloatOf = owner; return true })
	post, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "Heads up", Affects: []string{"all"}})
	if err != nil {
		t.Fatal(err)
	}
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "forum-pending", Caller: fl.Record.ID})
	var got forumPending
	if reply.Error != "" || json.Unmarshal(reply.Data, &got) != nil || len(got.Posts) != 0 {
		t.Fatalf("a float's forum-pending: %+v", reply)
	}
	args, _ := json.Marshal(map[string]any{"ids": []string{post.ID}})
	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "forum-delivered", Caller: fl.Record.ID, Args: args}); reply.Error != "" {
		t.Fatalf("a float's forum-delivered: %+v", reply)
	}
	if again := srv.unseenPosts(owner); len(again) != 1 || again[0].ID != post.ID {
		t.Fatalf("the owner is offered %+v, want %s", again, post.ID)
	}
}

// A answering a prompt with a key that types text (a permission prompt's
// "2", say) leaves no draft, and once the session stops and nothing shows
// it, a post wakes it. Something A typed while it was working stays a
// draft after A answers a prompt, since it may still be waiting under it.
func TestAnsweringAPromptLeavesNoDraft(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "main", claude.Working)
	other, _ := sessionTab(t, ts, dir, "1A1", claude.Working)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.typeText(id, "h") // one key, so the next can't land before it
	eventually(t, 10*time.Second, "the draft to be noted", func() bool { return srv.wakeFactsOf(id).Draft })
	ts.update(id, func(r *store.TabRecord) bool {
		s := *r.Claude
		s.State = claude.NeedsYou
		r.Claude = &s
		return true
	})
	c.typeText(id, "2")
	eventually(t, 10*time.Second, "the answer to start it working", func() bool { return state(ts, id) == claude.Working })
	if !srv.wakeFactsOf(id).Draft {
		t.Fatal("answering a prompt let go of what A typed before it")
	}
	c.typeText(id, "\r")
	eventually(t, 10*time.Second, "Enter to clear the draft", func() bool { return !srv.wakeFactsOf(id).Draft })

	// It asks again, A answers with 2 from nothing typed, and it stops.
	ts.update(id, func(r *store.TabRecord) bool {
		s := *r.Claude
		s.State = claude.NeedsYou
		r.Claude = &s
		return true
	})
	c.typeText(id, "2")
	eventually(t, 10*time.Second, "the second answer", func() bool { return state(ts, id) == claude.Working })
	if srv.wakeFactsOf(id).Draft {
		t.Fatal("answering a prompt counted as a draft")
	}
	ts.update(id, func(r *store.TabRecord) bool {
		s := *r.Claude
		s.State = claude.Done
		r.Claude = &s
		return true
	})
	c.show(other, 80, 24, other)
	eventually(t, 10*time.Second, "main to be shown nowhere", func() bool { return !srv.shownInWindow(id) })
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1B1"}, Kind: "status", Text: "Done", Affects: []string{"main"}})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "main to be woken", func() bool { return strings.HasSuffix(typed(out), wakeText(p)+"\n") })
}

// A post that lands while a session is working waits for its hook; if its
// turn ends with no hook left to give it, it is woken for the post once
// its Claude is done.
func TestDoneWakesForPostThatCameWhileWorking(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "main", claude.Working)
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "status", Text: "Done", Affects: []string{"main"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := notes(t); len(got) != 0 {
		t.Fatalf("a working session was woken: %v", got)
	}
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "Stop", SessionID: "s-main"})
	eventually(t, 10*time.Second, "main to be woken once done", func() bool { return typed(out) == wakeText(p)+"\n" })
	eventually(t, 10*time.Second, "the note", func() bool { return slices.Equal(notes(t), []string{"woke main"}) })
}

// A post whose wake's hook never gave it (the server was too slow, say)
// stays on offer, and doesn't keep a later post from waking the session.
func TestAWakeWithNoHookHoldsNothingUp(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "main", claude.Done)
	post := func(text string) work.Post {
		t.Helper()
		p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "status", Text: text, Affects: []string{"main"}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := post("First")
	eventually(t, 10*time.Second, "the first wake", func() bool { return typed(out) == wakeText(first)+"\n" })
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "UserPromptSubmit", SessionID: "s-main", Prompt: wakeText(first)})
	second := post("Second")
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "Stop", SessionID: "s-main"})
	eventually(t, 10*time.Second, "the second wake", func() bool { return typed(out) == wakeText(first)+"\n"+wakeText(second)+"\n" })
	if got := srv.unseenPosts(id); len(got) != 2 {
		t.Fatalf("on offer to the hook: %+v, want both posts", got)
	}
}

// A session reopened after it closed isn't given again the posts it had
// been given, and is given the ones made while it was closed.
func TestReopenedSessionKeepsItsPosts(t *testing.T) {
	srv, ts, dir := forumServer(t)
	if _, err := srv.work.Create("AB-616", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	id, _ := sessionTab(t, ts, dir, "main", claude.Working)
	// Made two hours ago, and the posts an hour ago: a reopened tab that
	// took the time it reopened as when it was made would miss them.
	ts.update(id, func(r *store.TabRecord) bool {
		r.Kind, r.Claude, r.Created = "shell", nil, time.Now().Add(-2*time.Hour).Unix()
		return true
	})
	srv.setClock(func() time.Time { return time.Now().Add(-time.Hour) })
	post := func(text string) work.Post {
		t.Helper()
		p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1B1"}, Kind: "status", Text: text, Affects: []string{"main"}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	post("Before")
	if got := srv.pendingPosts(id); len(got) != 1 {
		t.Fatalf("pendingPosts before closing = %+v", got)
	}
	ts.Close(id)
	eventually(t, 5*time.Second, "the tab to close", func() bool { return ts.Get(id) == nil })
	while := post("While closed")
	mine, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "reopen-tab", Caller: mine.Record.ID, PID: mine.Term.ProgramPID(), Args: json.RawMessage(`{}`)})
	var got struct {
		ID string `json:"id"`
	}
	if reply.Error != "" || json.Unmarshal(reply.Data, &got) != nil || got.ID == "" {
		t.Fatalf("reopen-tab: %+v", reply)
	}
	if r := ts.Get(got.ID).Record; r.ProjectID != forumProject || r.Key != "main" {
		t.Fatalf("reopened %+v", r)
	}
	if posts := srv.pendingPosts(got.ID); len(posts) != 1 || posts[0].ID != while.ID {
		t.Fatalf("the reopened session was given %+v, want only %s", posts, while.ID)
	}
}

// A wake whose session started between the claim and the typing (a
// send_to_tab from the main agent, say) types nothing: the claim is let
// go and the post waits for the hook.
func TestWakeTypesNothingIntoASessionThatStarted(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	gate := make(chan struct{})
	if !srv.input(id, "a test's hold", func(*tabInput) { <-gate }) {
		t.Fatal("the tab isn't taking input")
	}
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "One thing", Affects: []string{"1B1"}})
	if err != nil {
		close(gate)
		t.Fatal(err)
	}
	ts.update(id, func(r *store.TabRecord) bool {
		s := *r.Claude
		s.State = claude.Working
		r.Claude = &s
		return true
	})
	close(gate)
	inputSettled(t, srv, id)
	if got := typed(out); got != "" {
		t.Fatalf("a session that had started was typed into: %q", got)
	}
	if got := notes(t); len(got) != 0 {
		t.Fatalf("InOut's notes %q, want none", got)
	}
	if got := srv.unseenPosts(id); len(got) != 1 || got[0].ID != p.ID {
		t.Fatalf("the post waiting for the hook: %+v, want %s", got, p.ID)
	}
}

// forumInfoOf is project's entry in the projects of a tabs message now.
func forumInfoOf(t *testing.T, srv *Server, ts *Tabs, project string) protocol.ProjectInfo {
	t.Helper()
	for _, p := range srv.tabsMessage(ts.List()).Projects {
		if p.ID == project {
			return p
		}
	}
	t.Fatalf("no project %q in the tabs message", project)
	return protocol.ProjectInfo{}
}

// A project says its forum's latest post and how many are new since A last
// opened the forum: a forum-seen message clears the count, and a later post
// makes it one.
func TestForumFactsFollowPosts(t *testing.T) {
	srv, ts, _, c := projectWindow(t)
	from := work.From{Key: "1B1"}
	post := func(text string) {
		t.Helper()
		if _, err := srv.postToForum("ab-616", work.Post{From: from, Kind: "note", Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	post("one")
	post("two")
	post("three")
	got := forumInfoOf(t, srv, ts, "ab-616")
	if got.ForumLatest == nil || got.ForumLatest.ID != "p3" || got.ForumLatest.Text != "three" || got.ForumLatest.From != from.Name() || got.ForumNew != 3 {
		t.Fatalf("after three posts: latest %+v, new %d", got.ForumLatest, got.ForumNew)
	}
	c.send(protocol.Message{Type: protocol.TypeForumSeen, Project: "ab-616"})
	eventually(t, 5*time.Second, "the forum to be seen", func() bool { return forumInfoOf(t, srv, ts, "ab-616").ForumNew == 0 })
	if p, _ := srv.work.Get("ab-616"); p.ForumSeen != 3 {
		t.Fatalf("stored ForumSeen = %d, want 3", p.ForumSeen)
	}
	post("four")
	got = forumInfoOf(t, srv, ts, "ab-616")
	if got.ForumLatest.ID != "p4" || got.ForumNew != 1 {
		t.Fatalf("after a fourth: latest %+v, new %d", got.ForumLatest, got.ForumNew)
	}
	if other := forumInfoOf(t, srv, ts, "ab-700"); other.ForumLatest != nil || other.ForumNew != 0 {
		t.Fatalf("a project with no forum: %+v, %d", other.ForumLatest, other.ForumNew)
	}
}

// A post written by another process shows once the forum file is checked
// again, and a check that finds nothing changed says so.
func TestForumFactsSeeOtherWriters(t *testing.T) {
	srv, ts, _, _ := projectWindow(t)
	if _, err := srv.postToForum("ab-616", work.Post{From: work.From{Key: "1B1"}, Kind: "note", Text: "one"}); err != nil {
		t.Fatal(err)
	}
	if srv.refreshForumFacts("ab-616") {
		t.Fatal("a check with nothing new said it changed")
	}
	other, err := work.OpenForum(paths.ProjectDir("ab-616"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Post(work.Post{From: work.From{Key: "1B2"}, Kind: "note", Text: "from elsewhere"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !srv.refreshForumFacts("ab-616") {
		t.Fatal("a post from another process wasn't noticed")
	}
	if got := forumInfoOf(t, srv, ts, "ab-616"); got.ForumLatest.Text != "from elsewhere" || got.ForumNew != 2 {
		t.Fatalf("latest %+v, new %d", got.ForumLatest, got.ForumNew)
	}
}

// The forum message, which takes the window to the forum tab, also counts
// as having seen its posts.
func TestForumMessageMarksSeen(t *testing.T) {
	srv, ts, _, c := projectWindow(t)
	if _, err := srv.postToForum("ab-616", work.Post{From: work.From{Key: "1B1"}, Kind: "note", Text: "one"}); err != nil {
		t.Fatal(err)
	}
	if got := forumInfoOf(t, srv, ts, "ab-616").ForumNew; got != 1 {
		t.Fatalf("new before opening = %d", got)
	}
	c.send(protocol.Message{Type: protocol.TypeForum, Project: "ab-616"})
	eventually(t, 10*time.Second, "the forum to be seen", func() bool { return forumInfoOf(t, srv, ts, "ab-616").ForumNew == 0 })
}

// More seen than there are posts (a forum file that was trimmed) is no new
// posts, never a negative count.
func TestForumNewNeverNegative(t *testing.T) {
	srv, ts, _, _ := projectWindow(t)
	if err := srv.work.SetForumSeen("ab-616", 10); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"one", "two"} {
		if _, err := srv.postToForum("ab-616", work.Post{From: work.From{Key: "1B1"}, Kind: "note", Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	if got := forumInfoOf(t, srv, ts, "ab-616").ForumNew; got != 0 {
		t.Fatalf("new = %d, want 0", got)
	}
}

// A forum-all message is answered to the window that sent it with every
// post of every project that isn't archived, newest first, cut to
// forumAllCap.
func TestForumAllAnswersOneWindow(t *testing.T) {
	srv, _, _, c := projectWindow(t)
	other := pipeClient(t, srv)
	other.hello()
	post := func(project, text string, at int64) {
		t.Helper()
		pf, err := srv.forumFor(project)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pf.forum.Post(work.Post{From: work.From{Key: "A"}, Kind: "note", Text: text}, time.Unix(at, 0)); err != nil {
			t.Fatal(err)
		}
	}
	post("ab-616", "a", 100)
	post("ab-700", "b", 300)
	post("ab-616", "c", 300) // the same second as b, and later
	post("ab-700", "d", 200)
	post("ab-616", "gone", 500) // in the forum of a project archived below
	if _, err := srv.work.Create("Old", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	post("old", "archived", 900)
	if err := srv.work.Archive("old"); err != nil {
		t.Fatal(err)
	}
	texts := func(m protocol.Message) string {
		var out []string
		for _, p := range m.ForumAll {
			out = append(out, p.Project+":"+p.Post.Text)
		}
		return strings.Join(out, " ")
	}

	c.send(protocol.Message{Type: protocol.TypeForumAll})
	m := c.next("the forum-all reply", isType(protocol.TypeForumAll))
	if got, want := texts(m), "ab-616:gone ab-616:c ab-700:b ab-700:d ab-616:a"; got != want {
		t.Fatalf("every post: %q, want %q", got, want)
	}

	old := forumAllCap
	forumAllCap = 3
	defer func() { forumAllCap = old }()
	c.send(protocol.Message{Type: protocol.TypeForumAll})
	m = c.next("the capped reply", isType(protocol.TypeForumAll))
	if got, want := texts(m), "ab-616:gone ab-616:c ab-700:b"; got != want {
		t.Fatalf("capped: %q, want %q", got, want)
	}

	timeout := time.After(300 * time.Millisecond)
	for {
		select {
		case m := <-other.msgs:
			if m.Type == protocol.TypeForumAll {
				t.Fatalf("another window was sent %+v", m)
			}
			continue
		case <-timeout:
		}
		break
	}
}

// A show saying a page of the window's own covers its tab (the settings page)
// stops the tab counting as shown, so a post that waited for it wakes it,
// and the tab under the page keeps its view.
func TestCoveredTabIsWoken(t *testing.T) {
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
	if got := typed(out); got != "" {
		t.Fatalf("a shown tab was woken: %q", got)
	}
	c.send(protocol.Message{Type: protocol.TypeShow, Shown: []protocol.ShownTab{{Tab: id, Cols: 80, Rows: 24}}, Focused: id, Covered: true})
	eventually(t, 10*time.Second, "1B1 to be woken under the page", func() bool { return typed(out) == wakeText(p)+"\n" })
	if srv.shownInWindow(id) {
		t.Fatal("a covered tab still counts as shown")
	}
	c.show(id, 80, 24, id)
	eventually(t, 10*time.Second, "1B1 to count as shown again", func() bool { return srv.shownInWindow(id) })
}

// With a float's tab over a page, the session the page hides is woken and the
// float's isn't. It's in view again once the page has gone.
func TestATabHiddenByAPageUnderAFloatIsWoken(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	over, _ := sessionTab(t, ts, dir, "1C1", claude.Done)
	c := pipeClient(t, srv)
	c.hello()
	show := func(hidden bool) {
		c.send(protocol.Message{Type: protocol.TypeShow, Focused: over, Shown: []protocol.ShownTab{
			{Tab: id, Cols: 80, Rows: 24, Hidden: hidden}, {Tab: over, Cols: 60, Rows: 20}}})
	}
	show(false)
	eventually(t, 10*time.Second, "the window to show both", func() bool { return srv.shownInWindow(id) && srv.shownInWindow(over) })
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "question", Text: "Which way?", Affects: []string{"1B1"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := typed(out); got != "" {
		t.Fatalf("a shown tab was woken: %q", got)
	}
	show(true)
	eventually(t, 10*time.Second, "1B1 to be woken under the page", func() bool { return typed(out) == wakeText(p)+"\n" })
	if srv.shownInWindow(id) || !srv.shownInWindow(over) {
		t.Fatalf("shown: under the page %v, in the float %v; want the float's only", srv.shownInWindow(id), srv.shownInWindow(over))
	}
	show(false)
	eventually(t, 10*time.Second, "1B1 to count as shown again", func() bool { return srv.shownInWindow(id) })
}
