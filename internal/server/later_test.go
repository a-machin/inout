package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// laterPost is a status 1A1 posts naming names, with 1B1 having nothing to do
// about it.
func laterPost(t *testing.T, srv *Server, text string, names ...string) work.Post {
	t.Helper()
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Tab: "elsewhere", Key: "1A1"}, Kind: "status",
		Text: text, Affects: append([]string{"1B1"}, names...), Later: []string{"1B1"}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// leftAlone fails if anything is typed into the tab writing out.
func leftAlone(t *testing.T, srv *Server, id, out, when string) {
	t.Helper()
	time.Sleep(200 * time.Millisecond)
	inputSettled(t, srv, id)
	if got := typed(out); got != "" {
		t.Fatalf("%s: it was woken: %q", when, got)
	}
}

// after moves the server's clock on by d from now.
func after(srv *Server, d time.Duration) {
	at := time.Now().Add(d)
	srv.setClock(func() time.Time { return at })
}

func waitingIDs(srv *Server, id string) []string {
	var out []string
	for _, p := range srv.unseenPosts(id) {
		out = append(out, p.ID)
	}
	return out
}

func TestAPostForLaterWakesOnlyTheOthers(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	_, other := sessionTab(t, ts, dir, "1C1", claude.Done)
	p := laterPost(t, srv, "The login route is done", "1C1")
	eventually(t, 10*time.Second, "1C1 to be woken", func() bool { return typed(other) == wakeText(p)+"\n" })
	leftAlone(t, srv, id, out, "a post for later")
	if got := waitingIDs(srv, id); !slices.Equal(got, []string{p.ID}) {
		t.Fatalf("its next prompt gives it %v, want %s", got, p.ID)
	}
}

// Neither the end of a turn nor a window leaving wakes a session for one.
func TestAPostForLaterWaitsPastATurnsEnd(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Working)
	laterPost(t, srv, "The login route is done")
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "Stop", SessionID: "s-1B1"})
	leftAlone(t, srv, id, out, "its turn ended")
	srv.letGo([]string{id})
	leftAlone(t, srv, id, out, "a window let go of it")

	// One it has to have still wakes it, past the one that can wait, and the
	// hook gives it both, oldest first.
	now, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1A1"}, Kind: "status", Text: "Yours to test", Affects: []string{"1B1"}})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "1B1 to be woken", func() bool { return typed(out) == wakeText(now)+"\n" })
	if got := waitingIDs(srv, id); !slices.Equal(got, []string{"p1", now.ID}) {
		t.Fatalf("the wake gives it %v, want p1 then %s", got, now.ID)
	}
}

func TestHeldPostsWakeASessionOnceInTime(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	first := laterPost(t, srv, "One")
	second := laterPost(t, srv, "Two")
	srv.wakeForHeld(forumProject)
	after(srv, laterWait-time.Minute)
	srv.wakeForHeld(forumProject)
	leftAlone(t, srv, id, out, "before the wait is over")

	after(srv, laterWait+time.Minute)
	srv.wakeForHeld(forumProject)
	want := wakeText(first) + "\n"
	eventually(t, 10*time.Second, "one wake", func() bool { return typed(out) == want })
	got := srv.pendingPosts(id) // as its hook does
	if len(got) != 2 || got[0].ID != first.ID || got[1].ID != second.ID {
		t.Fatalf("the wake gives it %+v, want both, oldest first", got)
	}
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "UserPromptSubmit", SessionID: "s-1B1", Prompt: want})
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "Stop", SessionID: "s-1B1"})
	after(srv, 3*laterWait)
	srv.wakeForHeld(forumProject)
	time.Sleep(200 * time.Millisecond)
	inputSettled(t, srv, id)
	if got := typed(out); got != want {
		t.Fatalf("it was woken again: %q", got)
	}
	if got := srv.pendingPosts(id); len(got) != 0 {
		t.Fatalf("it was given %+v again", got)
	}
}

// A restart forgets what's in memory: what waits is worked out again.
func TestHeldPostsOutliveARestart(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	given := laterPost(t, srv, "Given before")
	srv.markDelivered(id, []string{given.ID})
	first, second := laterPost(t, srv, "One"), laterPost(t, srv, "Two")
	srv.wakeForHeld(forumProject)
	restart := func() {
		srv.forumMu.Lock()
		srv.forums = map[string]*projectForum{}
		srv.forumMu.Unlock()
	}
	restart()
	srv.wakeForHeld(forumProject)
	leftAlone(t, srv, id, out, "after a restart")
	if got := waitingIDs(srv, id); !slices.Equal(got, []string{first.ID, second.ID}) {
		t.Fatalf("after a restart its next prompt gives it %v", got)
	}
	restart()
	after(srv, laterWait+time.Minute) // it came due while InOut was closed
	srv.wakeForHeld(forumProject)
	eventually(t, 10*time.Second, "the wake", func() bool { return typed(out) == wakeText(first)+"\n" })
}

// One that comes due while a window holds the tab wakes it afterwards.
func TestAHeldPostThatCantGoInYetIsTriedAgain(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	p := laterPost(t, srv, "One")
	ts.setDraft(id, true)
	after(srv, laterWait+time.Minute)
	srv.wakeForHeld(forumProject)
	leftAlone(t, srv, id, out, "with something half typed in it")
	ts.setDraft(id, false)
	after(srv, laterWait+3*time.Minute)
	srv.wakeForHeld(forumProject)
	eventually(t, 10*time.Second, "the wake", func() bool { return typed(out) == wakeText(p)+"\n" })
}

func TestLowTokenUseWaitsForTheNextTurn(t *testing.T) {
	srv, ts, dir := forumServer(t)
	low := true
	srv.mayWakeHeld = func() bool { return !low }
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	p := laterPost(t, srv, "One")
	after(srv, 3*laterWait)
	srv.wakeForHeld(forumProject)
	srv.wakeWaiting(id)
	leftAlone(t, srv, id, out, "on low")
	if got := waitingIDs(srv, id); !slices.Equal(got, []string{p.ID}) {
		t.Fatalf("its next prompt gives it %v", got)
	}
	low = false
	srv.lookAtHeldAgain()
	srv.wakeForHeld(forumProject)
	eventually(t, 10*time.Second, "the wake on high", func() bool { return typed(out) == wakeText(p)+"\n" })
}

func TestAHeldPostLeavesASessionAsleep(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	if len(srv.sleepIdle(later2h())) != 1 {
		t.Fatal("it didn't go to sleep")
	}
	p := laterPost(t, srv, "One")
	after(srv, 3*laterWait)
	srv.wakeForHeld(forumProject)
	srv.wakeWaiting(id)
	time.Sleep(300 * time.Millisecond)
	if !asleep(ts, id) {
		t.Fatal("a post for later woke it")
	}
	if got := waitingIDs(srv, id); !slices.Equal(got, []string{p.ID}) {
		t.Fatalf("it has %v waiting, want %s", got, p.ID)
	}
}

// The timer reads a project's forum only when something held may be due.
func TestAQuietForumIsntReadOnTheTimer(t *testing.T) {
	srv, ts, dir := forumServer(t)
	sessionTab(t, ts, dir, "1B1", claude.Done)
	pf, err := srv.forumFor(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		srv.wakeForHeld(forumProject)
	}
	if pf.heldReads != 1 {
		t.Fatalf("read %d times with nothing held, want 1", pf.heldReads)
	}
	laterPost(t, srv, "One")
	for range 5 {
		srv.wakeForHeld(forumProject)
	}
	if pf.heldReads != 1 {
		t.Fatalf("read %d times before anything is due, want 1", pf.heldReads)
	}
}

func TestForumPostTakesLater(t *testing.T) {
	srv, ts, dir := forumServer(t)
	from, _ := sessionTab(t, ts, dir, "1A1", claude.Working)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	args := map[string]any{"kind": "status", "text": "Done", "affects": []string{"main", "1B"}, "later": []string{"1B1"}}
	if _, fail := opCall(t, srv, "forum-post", from, args); fail != "" {
		t.Fatal(fail)
	}
	leftAlone(t, srv, id, out, "named in later by its session's key")
	args["later"] = []string{"1D"}
	if _, fail := opCall(t, srv, "forum-post", from, args); !strings.Contains(fail, "1D") || !strings.Contains(fail, "affects") {
		t.Fatalf("a name that isn't in affects: %q", fail)
	}
	if got := len(forumPosts(t)); got != 1 {
		t.Fatalf("%d posts, want the refused one not made", got)
	}
}

// The server's own timer looks for posts that have come due.
func TestTheTimerWakesForHeldPosts(t *testing.T) {
	srv, ts, dir := forumServer(t)
	p, err := srv.work.Create("AB-616", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != forumProject {
		t.Fatalf("the project is %s", p.ID)
	}
	_, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	go srv.watchForums()
	pf, err := srv.forumFor(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 15*time.Second, "the timer's first look", func() bool {
		pf.mu.Lock()
		defer pf.mu.Unlock()
		return pf.heldReads > 0
	})
	post := laterPost(t, srv, "One")
	after(srv, laterWait+time.Minute)
	eventually(t, 15*time.Second, "the wake", func() bool { return typed(out) == wakeText(post)+"\n" })
}

// A post made after a look at the forum is looked for once it's due, though
// the next look would have been later.
func TestAPostHeldAfterALookIsDueInTime(t *testing.T) {
	srv, ts, dir := forumServer(t)
	_, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	pf, err := srv.forumFor(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	pf.mu.Lock()
	pf.heldNext = time.Now().Add(4 * laterWait) // as if it had just been looked at
	pf.mu.Unlock()
	p := laterPost(t, srv, "One")
	after(srv, laterWait-time.Minute)
	srv.wakeForHeld(forumProject)
	after(srv, laterWait+time.Minute)
	srv.wakeForHeld(forumProject)
	eventually(t, 10*time.Second, "the wake", func() bool { return typed(out) == wakeText(p)+"\n" })
}

// A post for a workstream stays with the session that had it then, when a
// newer one starts there before it has been given.
func TestAHeldPostStaysWithTheSessionItNamed(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1A1"}, Kind: "status", Text: "One",
		Affects: []string{"1B"}, Later: []string{"1B"}})
	if err != nil {
		t.Fatal(err)
	}
	newer, theirs := sessionTab(t, ts, dir, "1B2", claude.Done)
	ts.update(newer, func(r *store.TabRecord) bool { r.Created = p.At + 5; return true })
	if got := waitingIDs(srv, id); !slices.Equal(got, []string{p.ID}) {
		t.Fatalf("1B1's next prompt gives it %v, want %s", got, p.ID)
	}
	if got := waitingIDs(srv, newer); len(got) != 0 {
		t.Fatalf("1B2 is given %v, from before it started", got)
	}
	after(srv, laterWait+time.Minute)
	srv.wakeForHeld(forumProject)
	eventually(t, 10*time.Second, "1B1's wake", func() bool { return typed(out) == wakeText(p)+"\n" })
	if got := typed(theirs); got != "" {
		t.Fatalf("1B2 was woken: %q", got)
	}
}

// Only Claude's prompts bring posts, so another agent is woken as ever.
func TestAPostForLaterWakesAnotherAgent(t *testing.T) {
	r := store.TabRecord{Kind: agentKind, Key: "1B1"}
	p := work.Post{ID: "p1", From: work.From{Tab: "x", Key: "1A1"}, Kind: "status", Text: "One", Affects: []string{"1B1"}, Later: []string{"1B1"}}
	if canHold([]work.Post{p}, r, p, true) {
		t.Fatal("it's held for an agent whose prompts don't bring it")
	}
	r.Kind = "claude"
	if !canHold([]work.Post{p}, r, p, true) {
		t.Fatal("it isn't held for a Claude")
	}
}

// Claude's cache lasts an hour from its last turn, not from the post.
func TestAHeldPostGoesInWhileTheCacheLasts(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	ts.update(id, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.Since = time.Now().Add(-30 * time.Minute)
		r.Claude = &c
		return true
	})
	p := laterPost(t, srv, "One")
	srv.wakeForHeld(forumProject)
	after(srv, 20*time.Minute)
	srv.wakeForHeld(forumProject)
	leftAlone(t, srv, id, out, "50 minutes after its last turn")
	after(srv, 27*time.Minute)
	srv.wakeForHeld(forumProject)
	eventually(t, 10*time.Second, "the wake, 57 minutes after its last turn", func() bool { return typed(out) == wakeText(p)+"\n" })
}

// An answer to what the session asked wakes it, whatever its author marked:
// as it's posted, and after a turn that was going then.
func TestAnAnswerIsNeverHeld(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Working)
	asked, err := srv.postToForum(forumProject, work.Post{From: work.From{Tab: id, Key: "1B1"}, Kind: "question", Text: "Which way?", Affects: []string{"1A1"}})
	if err != nil {
		t.Fatal(err)
	}
	answer := func(text string) work.Post {
		t.Helper()
		p, err := srv.postToForum(forumProject, work.Post{From: work.From{Tab: "x", Key: "1A1"}, Kind: "decision", Text: text,
			Affects: []string{"1B1"}, Later: []string{"1B1"}, ReplyTo: asked.ID})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := answer("Left")
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "Stop", SessionID: "s-1B1"})
	eventually(t, 10*time.Second, "the wake after its turn", func() bool { return typed(out) == wakeText(first)+"\n" })
	srv.markDelivered(id, []string{first.ID})
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "UserPromptSubmit", SessionID: "s-1B1", Prompt: wakeText(first)})
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "Stop", SessionID: "s-1B1"})
	second := answer("No, right")
	eventually(t, 10*time.Second, "the wake as it's posted", func() bool { return typed(out) == wakeText(first)+"\n"+wakeText(second)+"\n" })
}

// givenBy is the ids of the posts tab's hook is given, and says it gave, as
// Claude's hook does on a prompt and after a tool.
func givenBy(t *testing.T, srv *Server, tab string) []string {
	t.Helper()
	var got struct {
		Posts []work.Post `json:"posts"`
	}
	opAnswer(t, srv, "forum-pending", tab, nil, &got)
	var ids []string
	for _, p := range got.Posts {
		ids = append(ids, p.ID)
	}
	if len(ids) > 0 {
		if _, fail := opCall(t, srv, "forum-delivered", tab, map[string]any{"ids": ids}); fail != "" {
			t.Fatal(fail)
		}
	}
	return ids
}

// A new server that takes over the tabs from what the last one saved still has
// every held post to give, once and in order, and still wakes for one.
func TestHeldPostsOutliveANewServer(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	due, out := sessionTab(t, ts, dir, "1C1", claude.Done)
	var want []string
	for _, text := range []string{"One", "Two"} {
		p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1A1"}, Kind: "status", Text: text,
			Affects: []string{"1B1", "1C1"}, Later: []string{"1B1", "1C1"}})
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, p.ID)
	}
	restart := func() {
		t.Helper()
		ts.DetachAll()
		recs := saved(t)
		ts = newTabs(t)
		Start(ts, recs)
		srv = newServer(ts, "")
		t.Cleanup(srv.close)
		if ts.Get(id) == nil || ts.Get(due) == nil {
			t.Fatal("a tab didn't come back")
		}
	}

	restart()
	srv.wakeForHeld(forumProject)
	leftAlone(t, srv, due, out, "a new server started")
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "UserPromptSubmit", SessionID: "s-1B1", Prompt: "Carry on"})
	if got := givenBy(t, srv, id); !slices.Equal(got, want) {
		t.Fatalf("after a restart its next prompt gives it %v, want %v", got, want)
	}

	restart()
	if got := givenBy(t, srv, id); len(got) != 0 {
		t.Fatalf("after another restart it's given %v again", got)
	}
	after(srv, laterWait+time.Minute) // it came due while InOut was closed
	srv.wakeForHeld(forumProject)
	eventually(t, 10*time.Second, "1C1's wake", func() bool { return typed(out) != "" })
	if got := givenBy(t, srv, due); !slices.Equal(got, want) {
		t.Fatalf("its wake gives it %v, want %v", got, want)
	}
}

// A held post comes with the next turn whoever starts it, on low too: the
// user, another session, or Claude itself, whose first tool brings it.
func TestAHeldPostComesWithAnyTurn(t *testing.T) {
	for name, ev := range map[string]claude.Event{
		"the user":        {Name: "UserPromptSubmit", Prompt: "Carry on"},
		"another session": {Name: "UserPromptSubmit", Prompt: "From 1A1: how far have you got?"},
		"Claude itself":   {Name: "PostToolUse"},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			srv.mayWakeHeld = func() bool { return false }
			id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
			first, second := laterPost(t, srv, "One"), laterPost(t, srv, "Two")
			leftAlone(t, srv, id, out, "before its turn")
			ev.SessionID = "s-1B1"
			hookVia(t, srv, id, pidOf(ts, id), ev)
			if got := givenBy(t, srv, id); !slices.Equal(got, []string{first.ID, second.ID}) {
				t.Fatalf("it's given %v, want %s then %s", got, first.ID, second.ID)
			}
			if got := givenBy(t, srv, id); len(got) != 0 {
				t.Fatalf("it's given %v again", got)
			}
		})
	}
}

// openAt is sessionTab for a session made at at.
func openAt(t *testing.T, ts *Tabs, dir, key string, at int64) string {
	t.Helper()
	id, _ := sessionTab(t, ts, dir, key, claude.Done)
	ts.update(id, func(r *store.TabRecord) bool { r.Created = at; return true })
	return id
}

func closeTab(t *testing.T, ts *Tabs, id string) {
	t.Helper()
	ts.Close(id)
	eventually(t, 10*time.Second, "the tab to go", func() bool { return ts.Get(id) == nil })
}

func hasWaiting(t *testing.T, srv *Server, id, who string, want ...string) {
	t.Helper()
	if got := waitingIDs(srv, id); !slices.Equal(got, want) {
		t.Fatalf("%s's next prompt gives it %v, want %v", who, got, want)
	}
}

// A session closed before it was given a held post leaves it to the next one
// on its workstream, and to no other once that one has had it.
func TestAHeldPostPassesToTheNextSession(t *testing.T) {
	srv, ts, dir := forumServer(t)
	first, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	p := laterPost(t, srv, "One")
	next := openAt(t, ts, dir, "1B2", p.At+5)
	hasWaiting(t, srv, next, "1B2, with 1B1 still there")
	closeTab(t, ts, first)
	hasWaiting(t, srv, next, "1B2", p.ID)
	srv.markDelivered(next, []string{p.ID})
	closeTab(t, ts, next)
	hasWaiting(t, srv, openAt(t, ts, dir, "1B3", p.At+9), "1B3")
}

// The same for a main agent another takes over from, whose tab stays open.
func TestAHeldPostPassesToTheNextMain(t *testing.T) {
	srv, ts, dir := forumServer(t)
	was, _ := sessionTab(t, ts, dir, "main", claude.Done)
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1A1"}, Kind: "status", Text: "One",
		Affects: []string{"main"}, Later: []string{"main"}})
	if err != nil {
		t.Fatal(err)
	}
	ts.update(was, func(r *store.TabRecord) bool { r.Key = "0"; return true })
	next := openAt(t, ts, dir, "main", p.At+5)
	hasWaiting(t, srv, next, "the new main agent", p.ID)
	hasWaiting(t, srv, was, "the old one")
}

// A newer session that was closed when the post was made, and opened again
// since, doesn't take it from the one it was held for.
func TestAReopenedSessionTakesNoHeldPost(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1A1"}, Kind: "status", Text: "One",
		Affects: []string{"1B"}, Later: []string{"1B"}})
	if err != nil {
		t.Fatal(err)
	}
	ts.update(id, func(r *store.TabRecord) bool { r.Created = p.At - 9; return true })
	reopened := openAt(t, ts, dir, "1B3", p.At-5)
	hasWaiting(t, srv, id, "1B2", p.ID)
	hasWaiting(t, srv, reopened, "1B3")
}

// Posts a closed session dealt with don't go back to an older one on its
// workstream because a newer one has started.
func TestAnOlderSessionIsntGivenWhatAnotherHad(t *testing.T) {
	srv, ts, dir := forumServer(t)
	old, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	had, _ := sessionTab(t, ts, dir, "1B2", claude.Working)
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1A1"}, Kind: "status", Text: "One", Affects: []string{"1B"}})
	if err != nil {
		t.Fatal(err)
	}
	srv.markDelivered(had, []string{p.ID})
	openAt(t, ts, dir, "1B3", p.At+5)
	closeTab(t, ts, had)
	hasWaiting(t, srv, old, "1B1")
}

// A held post passed on to another agent than Claude wakes it: its prompts
// wouldn't bring it.
func TestAPostPassedToAnotherAgentWakesIt(t *testing.T) {
	srv, _, _ := forumServer(t)
	p := work.Post{ID: "p1", At: time.Now().Unix()}
	if srv.heldStill(store.TabRecord{Kind: agentKind, Key: "1B2"}, p) {
		t.Fatal("it waits for a prompt that won't bring it")
	}
	if !srv.heldStill(store.TabRecord{Kind: "claude", Key: "1B2"}, p) {
		t.Fatal("it doesn't wait for a Claude's next prompt")
	}
}
