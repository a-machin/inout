package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// kilnTree is a repo on branch oven with a worktree on kiln-fix beside it,
// which has a commit of its own.
func kilnTree(t *testing.T) (repo, tree string) {
	t.Helper()
	repo = gitRepo(t, "oven")
	tree = repo + "-kiln-fix"
	gitIn(t, repo, "worktree", "add", "-q", tree, "-b", "kiln-fix")
	must(t, os.WriteFile(filepath.Join(tree, "glaze"), []byte("blue\n"), 0o600))
	gitIn(t, tree, "add", "glaze")
	gitIn(t, tree, "commit", "-q", "-m", "The glaze")
	t.Cleanup(func() { os.RemoveAll(tree) })
	return repo, tree
}

// putIn has tab id's record say it's in cwd of repo, once git has answered for
// the folder it was in: that answer would go over this one.
func putIn(t *testing.T, ts *Tabs, id, cwd, repo string) {
	t.Helper()
	eventually(t, busy, "git to answer for the tab", func() bool {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		e := ts.tabs[id]
		if e.repoBusy || e.repoCwd != e.tab.Record.Cwd {
			return false
		}
		e.tab.Record.Cwd, e.tab.Record.Repo, e.repoCwd = cwd, repo, cwd
		return true
	})
}

// sleeperIn is sleeper, asleep, whose folder is a worktree that has gone since.
func sleeperIn(t *testing.T, script string) (srv *Server, ts *Tabs, id, repo, tree string) {
	t.Helper()
	srv, ts, id, _ = sleeper(t)
	wakesInto(t, strings.Replace(script, "WOKEN", wokenCat(), 1)) // now, as it goes by the folder sleeper made
	repo, tree = kilnTree(t)
	srv.sleepIdle(later2h())
	if !asleep(ts, id) {
		t.Fatal("it isn't asleep")
	}
	putIn(t, ts, id, tree, repo)
	ts.refreshFacts(id, false)
	gitIn(t, repo, "worktree", "remove", tree)
	time.Sleep(2 * glance) // for what going to sleep looks at
	return srv, ts, id, repo, tree
}

// A sleeping session whose worktree has gone isn't woken by a forum post: it
// would carry on in the main checkout, on another branch, not knowing. It
// stays asleep, says why, and the post is still to come.
func TestNothingWakesASessionWhoseWorktreeHasGone(t *testing.T) {
	srv, ts, id, _, tree := sleeperIn(t, drawBox+"; WOKEN")
	_, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "contract", Text: "It returns 409.", Affects: []string{"1B"}})
	must(t, err)
	eventually(t, busy, "it to need the user", func() bool {
		c := ts.Get(id).Record.Claude
		return strings.Contains(c.Look, "worktree has gone") || !asleep(ts, id)
	})
	time.Sleep(time.Second)
	if r := ts.Get(id).Record; !r.Asleep || r.Cwd != tree {
		t.Fatalf("asleep %v in %s", r.Asleep, r.Cwd)
	}
	if n := notes(t); len(n) != 0 {
		t.Fatalf("typed %v", n)
	}
}

// One that was running when the Mac stopped comes back asleep, not started in
// the main checkout, and needs the user. One that was asleep already comes
// back as it was.
func TestComingBackWithTheWorktreeGone(t *testing.T) {
	const session = "11111111-2222-4333-8444-555555555555"
	for name, rec := range map[string]store.TabRecord{
		"running":    {Kind: "claude", ClaudeSession: session, Claude: &claude.Session{ID: session, State: claude.Working, PID: 4242}},
		"asleep":     {Kind: "claude", ClaudeSession: session, Asleep: true, Claude: &claude.Session{ID: session, State: claude.Done}},
		"in a shell": {Kind: "shell", Resume: session},
	} {
		dir := setup(t)
		fakeClaude(t, dir)
		ts := newTabs(t)
		ts.claudeHome = dir
		talk(t, dir, session)
		repo, tree := goneWorktree(t, dir)
		rec.ID, rec.Name, rec.Cwd, rec.Repo = "was", "Fix the kiln", tree, repo
		back, _ := ts.restored(rec)
		if !back.Asleep || back.Cwd != tree || back.Repo != repo || back.Kind != "claude" || back.Claude == nil || back.Claude.ID != session || back.Claude.PID != 0 {
			t.Errorf("%s came back as %+v", name, back)
			continue
		}
		if flagged := back.Claude.Look != ""; flagged != (name != "asleep") {
			t.Errorf("%s: flagged %v", name, flagged)
		}
		if name == "running" && back.Claude.State != "" {
			t.Errorf("it's asleep and %s", back.Claude.State)
		}
		if again := restartRecord(rec); name != "asleep" && (!again.Asleep || again.Cwd != tree) {
			t.Errorf("%s, reloaded, is %+v", name, again)
		}
		// Its folder wasn't a worktree: it carries on in the main folder.
		rec.Cwd = filepath.Join(repo, "docs")
		if back, _ := ts.restored(rec); back.Cwd != repo || back.Asleep != (name == "asleep") {
			t.Errorf("%s in a folder of the repo came back in %s, asleep %v", name, back.Cwd, back.Asleep)
		}
	}
}

// talk writes a conversation Claude Code kept in home.
func talk(t *testing.T, home, session string) {
	t.Helper()
	talks := filepath.Join(home, ".claude", "projects", "-src-kiln-fix")
	must(t, os.MkdirAll(talks, 0o700))
	must(t, os.WriteFile(filepath.Join(talks, session+".jsonl"), []byte("{}\n"), 0o600))
}

// An agent, or inout tab reopen, can't open one whose worktree has gone: it
// stays closed and they're told whose it is to say where.
func TestReopeningByACommandWithTheWorktreeGone(t *testing.T) {
	const session = "11111111-2222-4333-8444-555555555555"
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	ts.claudeHome = dir
	talk(t, dir, session)
	repo, tree := goneWorktree(t, dir)
	ts.closedTabs.push(closedTab{Record: store.TabRecord{ID: "was", Name: "Fix the kiln", Kind: "claude", ClaudeSession: session, Cwd: tree, Repo: repo}, At: time.Now().Unix()})
	_, err := ts.Reopen("was", 0, "")
	if err == nil || !strings.Contains(err.Error(), "worktree") || !slices.Equal(closedIDs(ts), []string{"was"}) {
		t.Fatalf("it gave %v, closed %v", err, closedIDs(ts))
	}
}

// goTo has window c go to tab id, and gives the question it's asked.
func goTo(t *testing.T, c *testClient, id string) protocol.Message {
	t.Helper()
	c.show(id, 80, 24, id)
	return c.next("the question", func(m protocol.Message) bool { return m.Type == protocol.TypeFolderGone && m.Open })
}

func choices(m protocol.Message) string {
	var keys []string
	for _, c := range m.Choices {
		keys = append(keys, c.Key)
	}
	return strings.Join(keys, " ")
}

// Going to it asks where it opens. The worktree made again has its branch and
// what was committed, and the post that waited reaches the session there.
func TestMakingTheWorktreeAgain(t *testing.T) {
	for _, how := range []string{"removed with git", "deleted by hand"} {
		t.Run(how, func(t *testing.T) {
			srv, ts, id, repo, tree := sleeperIn(t, drawBox+"; WOKEN")
			if how == "deleted by hand" { // git still has it down as there
				gitIn(t, repo, "worktree", "add", "-q", tree, "kiln-fix")
				must(t, os.RemoveAll(tree))
			}
			p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "contract", Text: "It returns 409.", Affects: []string{"1B"}})
			must(t, err)
			other := mustNew(t, ts, "shell", repo, "")
			c := pipeClient(t, srv)
			c.hello()
			ask := goTo(t, c, id)
			if choices(ask) != "worktree main" || !strings.Contains(ask.Text, "branch kiln-fix") || !strings.Contains(ask.Text, "which is on oven") {
				t.Fatalf("asked %q with %s", ask.Text, choices(ask))
			}
			if !asleep(ts, id) {
				t.Fatal("it woke before the answer")
			}
			c.send(protocol.Message{Type: protocol.TypeOpenWhere, Tab: id, Choice: protocol.OpenInWorktree})
			eventually(t, busy, "it to wake", func() bool { return ts.Get(id).Record.Waking && atEmptyPrompt(srv.screen(id)) })
			if got := branchOf(tree); got != "kiln-fix" {
				t.Errorf("the worktree is on %q", got)
			}
			if b, _ := os.ReadFile(filepath.Join(tree, "glaze")); string(b) != "blue\n" {
				t.Errorf("its file has %q", b)
			}
			r := ts.Get(id).Record
			if r.Cwd != tree || r.Repo != repo || !strings.Contains(r.StartNote, "made it again on its branch kiln-fix") {
				t.Errorf("it's in %s, told %q", r.Cwd, r.StartNote)
			}
			c.pick(other, 80, 24, other) // away from it, so the post may be typed
			hookVia(t, srv, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
			waitWoken(t, wakeText(p))
			if got := ts.Get(id).Record.StartNote; got != "" {
				t.Errorf("it would be told again: %q", got)
			}
		})
	}
}

// In the main folder instead, the session is told, as nothing in its
// conversation says so.
func TestOpeningInTheMainFolderTellsTheSession(t *testing.T) {
	srv, ts, id, repo, tree := sleeperIn(t, `printf '%s' "$INOUT_START_NOTE" > "$INOUT_STATE_DIR/told"; `+drawBox+"; exec cat")
	c := pipeClient(t, srv)
	c.hello()
	goTo(t, c, id)
	c.send(protocol.Message{Type: protocol.TypeOpenWhere, Tab: id, Choice: protocol.OpenInMain})
	told := ""
	eventually(t, busy, "it to be told", func() bool {
		b, _ := os.ReadFile(filepath.Join(os.Getenv("INOUT_STATE_DIR"), "told"))
		told = string(b)
		return told != ""
	})
	for _, want := range []string{tree + " (branch kiln-fix) has gone", "opened it in " + repo, "on oven, which isn't the branch you were on", "Don't edit or commit"} {
		if !strings.Contains(told, want) {
			t.Errorf("it's told %q, without %q", told, want)
		}
	}
	if r := ts.Get(id).Record; r.Cwd != repo || r.Worktree != nil {
		t.Errorf("it's in %s of %+v", r.Cwd, r.Worktree)
	}
	if isFolder(tree) {
		t.Error("the worktree was made too")
	}
}

// Left asleep, it stays so with nothing said for each thing that comes, isn't
// asked about for a resize, and is when a key is typed at it.
func TestLeavingItAsleep(t *testing.T) {
	srv, ts, id, repo, _ := sleeperIn(t, drawBox+"; WOKEN")
	other := mustNew(t, ts, "shell", repo, "")
	c := pipeClient(t, srv)
	c.hello()
	goTo(t, c, id)
	c.show(id, 90, 30, id)
	c.none("a question for a resize", 2*glance, func(m protocol.Message) bool { return m.Type == protocol.TypeFolderGone })
	c.typeText(id, "h")
	c.next("the question again", func(m protocol.Message) bool { return m.Type == protocol.TypeFolderGone && m.Open })
	c.none("a third question", 2*glance, func(m protocol.Message) bool { return m.Type == protocol.TypeFolderGone })
	if !asleep(ts, id) || len(notes(t)) != 0 {
		t.Fatal("it was woken")
	}
	c.pick(other, 80, 24, other)
	eventually(t, busy, "the window to have left", func() bool { return !srv.shownInWindow(id) })
	flags := 0
	for range 3 {
		srv.wakeAsleep(id)
		time.Sleep(200 * time.Millisecond)
		if srv.tabs.takeLook(id) != "" {
			flags++
		}
	}
	if flags != 1 {
		t.Errorf("flagged %d times", flags)
	}
	if err := srv.typeInto(id, "hello", true); err != errTreeGone {
		t.Errorf("an agent typing into it is told %v", err)
	}
}

// Being taken to it asks too: inout goto, "go to next" and a click on a
// notification all move the window from the server.
func TestBeingTakenToOneAsleepAsks(t *testing.T) {
	srv, ts, id, repo, _ := sleeperIn(t, drawBox+"; WOKEN")
	other := mustNew(t, ts, "shell", repo, "")
	c := pipeClient(t, srv)
	c.hello()
	c.pick(other, 80, 24, other)
	if got, fail := opCall(t, srv, "goto", other, map[string]string{"id": id}); got != "ok" {
		t.Fatalf("goto answered %q, %q", got, fail)
	}
	c.next("the window going there", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Focused == id })
	goTo(t, c, id)
	c.show(id, 90, 30, id)
	c.none("a question for a resize", 2*glance, func(m protocol.Message) bool { return m.Type == protocol.TypeFolderGone })
}

// Without its branch, or with that checked out somewhere else, the worktree
// can't be made again, and the question says why.
func TestAWorktreeThatCantBeMadeAgain(t *testing.T) {
	repo, tree := kilnTree(t)
	rec := store.TabRecord{ID: "was", Name: "Fix the kiln", Kind: "claude", Cwd: tree, Repo: repo}
	ts := newTabs(t)
	ask := func() (protocol.Message, error) {
		q := ts.whereGone(rec, repo).question()
		_, err := ts.remakeTree(rec, nil)
		return q, err
	}
	must(t, os.RemoveAll(tree))
	if q := ts.whereGone(rec, repo).question(); choices(q) != "worktree main" || !strings.Contains(q.Text, "on its branch kiln-fix") {
		t.Errorf("with only git knowing its branch, asked %+v", q)
	}
	gitIn(t, repo, "worktree", "prune")
	if q, err := ask(); choices(q) != "main" || !strings.Contains(q.Text, "doesn't know which") || err == nil {
		t.Errorf("with its branch not known, asked %+v, %v", q, err)
	}
	rec.Worktree = &store.Worktree{Dir: tree, Branch: "kiln-fix"}
	gitIn(t, repo, "checkout", "-q", "kiln-fix")
	if q, err := ask(); choices(q) != "main" || !strings.Contains(q.Text, "kiln-fix is checked out in") || err == nil {
		t.Errorf("with its branch in use, asked %+v, %v", q, err)
	}
	gitIn(t, repo, "checkout", "-q", "oven")
	gitIn(t, repo, "branch", "-q", "-D", "kiln-fix")
	if q, err := ask(); choices(q) != "main" || !strings.Contains(q.Text, "kiln-fix has gone too") || err == nil {
		t.Errorf("with its branch gone, asked %+v, %v", q, err)
	}
	if isFolder(tree) {
		t.Error("it was made all the same")
	}
}

// What a tab's record keeps of its worktree, which outlives it: also one inside
// the repo's main folder, and while git is part way through taking it away.
func TestATabKeepsItsWorktree(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	repo := gitRepo(t, "oven")
	tree := filepath.Join(repo, "trees", "kiln-fix")
	gitIn(t, repo, "worktree", "add", "-q", tree, "-b", "kiln-fix")
	sub := filepath.Join(tree, "docs")
	must(t, os.Mkdir(sub, 0o700))
	id := mustNew(t, ts, "shell", dir, "")
	in := func(cwd string) *store.Worktree {
		ts.update(id, func(r *store.TabRecord) bool { r.Cwd, r.Repo = cwd, repo; return true })
		ts.keepTree(id, cwd, worktreeOf(cwd))
		return ts.Get(id).Record.Worktree
	}
	if w := in(sub); w == nil || w.Dir != tree || w.Branch != "kiln-fix" {
		t.Fatalf("it keeps %+v", w)
	}
	git := filepath.Join(tree, ".git")
	must(t, os.Rename(git, git+"-was"))
	if w := in(sub); w == nil {
		t.Fatal("it was forgotten as its files went")
	}
	must(t, os.Rename(git+"-was", git))
	r := ts.Get(id).Record
	must(t, os.Remove(sub))
	r.Cwd = sub
	if dir, gone := insteadOf(r); !gone || dir != tree {
		t.Errorf("with the worktree there it opens in %s", dir)
	}
	if _, gone := goneTree(r); gone {
		t.Error("the worktree is said to have gone")
	}
	must(t, os.RemoveAll(tree))
	if w, gone := goneTree(r); !gone || w.Dir != tree {
		t.Errorf("the worktree has gone: %v, %+v", gone, w)
	}
	if w := in(repo); w != nil {
		t.Errorf("in the main folder it keeps %+v", w)
	}
}

// Another agent comes back asleep too, and its first message says where it is,
// as it has no hook to be told by.
func TestAnotherAgentWithItsWorktreeGone(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id := codexTab(t, ts, dir, "1B1", true)
	repo, tree := kilnTree(t)
	must(t, os.RemoveAll(tree))
	putIn(t, ts, id, tree, repo)
	ts.update(id, func(r *store.TabRecord) bool { r.AgentSession = "c-1"; return true })
	back, _ := ts.restored(ts.Get(id).Record)
	if !back.Asleep || back.Kind != agentKind || back.Cwd != tree || back.AgentSession != "c-1" {
		t.Fatalf("it came back as %+v", back)
	}
	must(t, ts.Renew(id, restartRecord))
	if r := ts.Get(id).Record; !r.Asleep || r.Kind != agentKind {
		t.Fatalf("reloaded, it's %+v", r)
	}
	if err := srv.typeToAgent(id, "hello", nil); err != errTreeGone {
		t.Errorf("typing into it gives %v", err)
	}
	c := pipeClient(t, srv)
	c.hello()
	goTo(t, c, id)
	c.send(protocol.Message{Type: protocol.TypeOpenWhere, Tab: id, Choice: protocol.OpenInMain})
	eventually(t, busy, "it to be started", func() bool { return !asleep(ts, id) })
	r := ts.Get(id).Record
	if line := strings.Join(r.Argv, " "); r.Waking || r.Kind != agentKind || r.Cwd != repo || !strings.Contains(line, "c-1") || !strings.Contains(line, "has gone") || r.StartNote != "" {
		t.Errorf("a %s in %s, waking %v, to be told %q, runs %q", r.Kind, r.Cwd, r.Waking, r.StartNote, r.Argv)
	}
}

// A build or a dev server can leave a folder where the worktree was. That isn't
// the worktree: with it inside the repo, git there would mean the main checkout.
func TestAFolderLeftWhereTheWorktreeWas(t *testing.T) {
	repo, tree := kilnTree(t)
	ts := newTabs(t)
	rec := store.TabRecord{ID: "was", Name: "Fix the kiln", Kind: "claude", Asleep: true, Cwd: tree, Repo: repo, Worktree: &store.Worktree{Dir: tree, Branch: "kiln-fix"}}
	if _, gone := goneTree(rec); gone {
		t.Fatal("it's there")
	}
	gitIn(t, repo, "worktree", "remove", tree)
	must(t, os.Mkdir(tree, 0o700))
	if _, gone := goneTree(rec); !gone {
		t.Fatal("an empty folder is taken for it")
	}
	cache := filepath.Join(tree, "cache")
	must(t, os.WriteFile(cache, nil, 0o600))
	if q := ts.whereGone(rec, repo).question(); choices(q) != "main" || !strings.Contains(q.Text, "other files in it") {
		t.Errorf("asked %+v", q)
	}
	if _, err := ts.remakeTree(rec, nil); err == nil {
		t.Error("it was made over them")
	}
	must(t, os.Remove(cache))
	if made, err := ts.remakeTree(rec, nil); err != nil || branchOf(tree) != "kiln-fix" || made.StartNote == "" {
		t.Errorf("in an empty folder: %+v, %v", made, err)
	}
}

// Git's own record of a worktree is left alone when its folder may only be out
// of reach, on a disk that isn't connected.
func TestAWorktreeOutOfReach(t *testing.T) {
	repo, _ := kilnTree(t)
	disk := filepath.Join(t.TempDir(), "disk")
	tree := filepath.Join(disk, "vent")
	gitIn(t, repo, "worktree", "add", "-q", tree, "-b", "vent")
	rec := store.TabRecord{ID: "was", Name: "Fix the vent", Kind: "claude", Asleep: true, Cwd: tree, Repo: repo, Worktree: &store.Worktree{Dir: tree, Branch: "vent"}}
	ts := newTabs(t)
	must(t, os.Rename(disk, disk+"-away"))
	cant := func(why string) {
		t.Helper()
		if q := ts.whereGone(rec, repo).question(); choices(q) != "main" || !strings.Contains(q.Text, why) {
			t.Errorf("asked %+v", q)
		}
		if _, err := ts.remakeTree(rec, nil); err == nil {
			t.Error("it was made again")
		}
	}
	cant("a disk that isn't connected")
	must(t, os.Mkdir(disk, 0o700))
	gitIn(t, repo, "worktree", "lock", tree)
	cant("locked")
	must(t, os.Remove(disk))
	must(t, os.Rename(disk+"-away", disk))
	if _, gone := goneTree(rec); gone || branchOf(tree) != "vent" {
		t.Errorf("back again it's gone %v, on %q", gone, branchOf(tree))
	}
}

// While git is still filling the folder nothing starts the session in it, and
// it's told once it does start.
func TestNothingStartsInAHalfMadeWorktree(t *testing.T) {
	srv, ts, id, repo, tree := sleeperIn(t, drawBox+"; WOKEN")
	done := filepath.Join(repo, "done")
	must(t, os.WriteFile(filepath.Join(repo, ".git", "hooks", "post-checkout"), []byte("#!/bin/sh\nwhile [ ! -e '"+done+"' ]; do sleep 0.05; done\n"), 0o700))
	c := pipeClient(t, srv)
	c.hello()
	goTo(t, c, id)
	c.send(protocol.Message{Type: protocol.TypeOpenWhere, Tab: id, Choice: protocol.OpenInWorktree})
	eventually(t, busy, "git to be filling it", func() bool { return branchOf(tree) == "kiln-fix" })
	srv.wakeAsleep(id)
	c.send(protocol.Message{Type: protocol.TypeOpenWhere, Tab: id, Choice: protocol.OpenInMain}) // too late
	time.Sleep(time.Second)
	if r := ts.Get(id).Record; !r.Asleep {
		t.Error("it started before git was done")
	}
	must(t, os.WriteFile(done, nil, 0o600))
	eventually(t, busy, "it to wake", func() bool { return !asleep(ts, id) })
	if r := ts.Get(id).Record; r.Cwd != tree || !strings.Contains(r.StartNote, "made it again") {
		t.Errorf("it's in %s, told %q", r.Cwd, r.StartNote)
	}
}

// Only a session is told, and another agent once: its program starting again
// later isn't news.
func TestWhoIsToldOfTheWorktree(t *testing.T) {
	srv, ts, dir := forumServer(t)
	repo, tree := kilnTree(t)
	must(t, os.RemoveAll(tree))
	made, err := ts.remakeTree(store.TabRecord{ID: "was", Name: "zsh", Kind: "shell", Cwd: tree, Repo: repo, Worktree: &store.Worktree{Dir: tree, Branch: "kiln-fix"}}, nil)
	if err != nil || made.StartNote != "" {
		t.Errorf("a shell: %q, %v", made.StartNote, err)
	}
	r := srv.tabs.Get(codexTab(t, ts, dir, "1B1", true)).Record
	r.AgentSession, r.StartNote = "c-1", "It has moved."
	r = ts.agentAgain(r)
	if line := strings.Join(r.Argv, " "); !strings.Contains(line, "It has moved.") || r.StartNote != "" {
		t.Errorf("it runs %q, and would be told %q again", line, r.StartNote)
	}
}

// Records from before the worktree was kept in them.
func TestAnOlderRecordsWorktree(t *testing.T) {
	repo, tree := kilnTree(t)
	ts := newTabs(t)
	inside := filepath.Join(repo, ".claude", "worktrees", "vent")
	if w, gone := goneTree(store.TabRecord{Cwd: filepath.Join(inside, "docs"), Repo: repo}); !gone || w.Dir != inside {
		t.Errorf("inside the repo: %+v, gone %v", w, gone)
	}
	rec := store.TabRecord{ID: "was", Kind: "claude", Asleep: true, Cwd: filepath.Join(tree, "docs"), Repo: repo}
	if _, gone := goneTree(rec); gone {
		t.Error("only the folder in it has gone")
	}
	if dir, gone := insteadOf(rec); !gone || dir != tree {
		t.Errorf("it opens in %s", dir)
	}
	must(t, os.RemoveAll(tree))
	if made, err := ts.remakeTree(rec, nil); err != nil || made.Cwd != tree || branchOf(tree) != "kiln-fix" {
		t.Errorf("made again: %+v, %v", made, err)
	}
}

// gitOut is what git says in dir.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// Git keeps things of a worktree's own that go with its record: what's staged,
// commits on no branch, a rebase that stopped, a submodule's repo. One deleted
// without git is brought back from that, and the record is never taken away.
func TestAWorktreeComesBackWithWhatGitHas(t *testing.T) {
	for name, tc := range map[string]struct {
		before func(t *testing.T, repo, tree string)
		said   string
	}{
		"staged": {func(t *testing.T, _, tree string) {
			must(t, os.WriteFile(filepath.Join(tree, "tiles"), []byte("red\n"), 0o600))
			gitIn(t, tree, "add", "tiles")
		}, "on its branch kiln-fix"},
		"on no branch": {func(t *testing.T, _, tree string) {
			gitIn(t, tree, "checkout", "-q", "--detach")
			gitIn(t, tree, "commit", "-q", "--allow-empty", "-m", "Only here")
		}, "on no branch"},
		"a stopped rebase": {func(t *testing.T, repo, tree string) {
			gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "Another")
			if err := exec.Command("git", "-C", tree, "rebase", "--exec", "false", "oven").Run(); err == nil {
				t.Fatal("the rebase didn't stop")
			}
		}, "on no branch"},
		"a submodule": {func(t *testing.T, _, tree string) {
			lib := gitRepo(t, "lib")
			gitIn(t, tree, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", lib, "lib")
			gitIn(t, tree, "commit", "-q", "-m", "The lib")
			gitIn(t, filepath.Join(tree, "lib"), "commit", "-q", "--allow-empty", "-m", "Only in the lib")
		}, "on its branch kiln-fix"},
	} {
		t.Run(name, func(t *testing.T) {
			repo, tree := kilnTree(t)
			tc.before(t, repo, tree)
			record := gitOut(t, tree, "rev-parse", "--absolute-git-dir")
			facts := func() string { // of the files git tracks, but for a submodule's
				return gitOut(t, tree, "rev-parse", "HEAD") + "\n" + gitOut(t, tree, "diff", "--cached", "--name-status") + "\n" + gitOut(t, tree, "ls-files", "-u")
			}
			lib := ""
			if name == "a submodule" {
				lib = gitOut(t, filepath.Join(tree, "lib"), "rev-parse", "HEAD")
			}
			was := facts()
			must(t, os.RemoveAll(tree))
			ts := newTabs(t)
			rec := store.TabRecord{ID: "was", Name: "Fix the kiln", Kind: "claude", Asleep: true, Cwd: tree, Repo: repo, Worktree: &store.Worktree{Dir: tree, Branch: "kiln-fix"}}
			if q := ts.whereGone(rec, repo).question(); choices(q) != "worktree main" || !strings.Contains(q.Text, tc.said) || !strings.Contains(q.Text, "weren't staged won't come back") {
				t.Fatalf("asked %+v", q.Text)
			}
			made, err := ts.remakeTree(rec, nil)
			if err != nil || !strings.Contains(made.StartNote, tc.said) {
				t.Fatalf("told %q, %v", made.StartNote, err)
			}
			if now := facts(); now != was {
				t.Errorf("it came back with\n%s\nand had\n%s", now, was)
			}
			if at := gitOut(t, tree, "rev-parse", "--absolute-git-dir"); at != record {
				t.Errorf("its record is %s, and was %s", at, record)
			}
			if name == "a stopped rebase" {
				if _, err := os.Stat(filepath.Join(record, "rebase-merge")); err != nil {
					t.Error("the rebase is forgotten")
				}
			}
			if b, _ := os.ReadFile(filepath.Join(tree, "glaze")); string(b) != "blue\n" {
				t.Errorf("its file has %q", b)
			}
			if lib != "" {
				gitIn(t, tree, "--git-dir", filepath.Join(record, "modules", "lib"), "cat-file", "-e", lib)
			}
		})
	}
}

// The folder can come back after git was asked, as a disk is connected or it's
// moved back. Nothing in it is touched.
func TestAWorktreeThatComesBackMeanwhile(t *testing.T) {
	repo, tree := kilnTree(t)
	gitIn(t, tree, "checkout", "-q", "--detach")
	must(t, os.WriteFile(filepath.Join(tree, ".env"), []byte("KILN=1\n"), 0o600))
	must(t, os.Rename(tree, tree+"-away"))
	rec := store.TabRecord{Worktree: &store.Worktree{Dir: tree}}
	st := treeNow(repo, *rec.Worktree, "", false)
	if !st.back {
		t.Fatal(st.said)
	}
	must(t, os.Rename(tree+"-away", tree))
	if err := st.refill(); err == nil {
		t.Error("it was filled again")
	}
	if b, _ := os.ReadFile(filepath.Join(tree, ".env")); string(b) != "KILN=1\n" || !strings.Contains(gitOut(t, repo, "worktree", "list"), "detached") {
		t.Errorf(".env has %q", b)
	}
}

// A folder git was stopped part way through filling isn't the worktree yet, and
// one it kept on no branch isn't put on the branch the tab was on before.
func TestAWorktreeThatIsntWhole(t *testing.T) {
	repo, tree := kilnTree(t)
	rec := store.TabRecord{ID: "was", Name: "Fix the kiln", Kind: "claude", Asleep: true, Cwd: tree, Repo: repo, Worktree: &store.Worktree{Dir: tree, Branch: "kiln-fix"}}
	lock := filepath.Join(gitOut(t, tree, "rev-parse", "--absolute-git-dir"), "locked")
	must(t, os.WriteFile(lock, []byte("initializing"), 0o600))
	if _, gone := goneTree(rec); !gone {
		t.Error("half made, it counts as there")
	}
	must(t, os.WriteFile(lock, []byte("on the shelf"), 0o600))
	if _, gone := goneTree(rec); gone {
		t.Error("locked by hand, it counts as gone")
	}
	must(t, os.Remove(lock))
	gitIn(t, repo, "worktree", "remove", tree)
	rec.Worktree.Branch = ""
	ts := newTabs(t)
	ts.onBranches(func(string) string { return "kiln-fix" }, nil)
	if q := ts.whereGone(rec, repo).question(); choices(q) != "main" || !strings.Contains(q.Text, "wasn't on a branch") {
		t.Errorf("asked %+v", q.Text)
	}
}

// An empty folder where git still has a worktree, or one at the root of a disk,
// can be a disk that isn't connected.
func TestAWorktreeOnADiskOfItsOwn(t *testing.T) {
	repo, tree := kilnTree(t)
	must(t, os.RemoveAll(tree))
	must(t, os.Mkdir(tree, 0o700))
	if st := treeNow(repo, store.Worktree{Dir: tree, Branch: "kiln-fix"}, "", false); st.back || !strings.Contains(st.said, "disk that isn't connected") {
		t.Errorf("an empty folder: %+v", st)
	}
	for dir, want := range map[string]bool{"/Volumes/Kiln": true, "/media/sam/Kiln": true, "/run/media/sam/Kiln": true, "/mnt/kiln": true, "/Volumes/Kiln/src": false, "/src/kiln": false} {
		if got := diskRoot(dir); got != want {
			t.Errorf("%s: %v", dir, got)
		}
	}
}

// What git has isn't always enough, or no longer fits: filled from it, the next
// commit there would undo work. So it isn't offered.
func TestAWorktreeGitCantFill(t *testing.T) {
	for name, tc := range map[string]struct {
		why string
		do  func(t *testing.T, repo, tree, record string)
	}{
		"a conflict": {"conflict", func(t *testing.T, repo, tree, _ string) {
			must(t, os.WriteFile(filepath.Join(repo, "glaze"), []byte("green\n"), 0o600))
			gitIn(t, repo, "add", "glaze")
			gitIn(t, repo, "commit", "-q", "-m", "Another glaze")
			if err := exec.Command("git", "-C", tree, "rebase", "oven").Run(); err == nil {
				t.Fatal("no conflict")
			}
			must(t, os.RemoveAll(tree))
		}},
		"its branch moved on": {"has moved on", func(t *testing.T, repo, tree, _ string) {
			must(t, os.RemoveAll(tree))
			gitIn(t, repo, "checkout", "-q", "--ignore-other-worktrees", "kiln-fix")
			gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "Later")
			gitIn(t, repo, "checkout", "-q", "oven")
		}},
		"its branch in use": {"is checked out in", func(t *testing.T, repo, tree, _ string) {
			must(t, os.RemoveAll(tree))
			gitIn(t, repo, "checkout", "-q", "--ignore-other-worktrees", "kiln-fix")
		}},
		"its branch deleted": {"has gone too", func(t *testing.T, repo, tree, _ string) {
			must(t, os.RemoveAll(tree))
			gitIn(t, repo, "update-ref", "-d", "refs/heads/kiln-fix")
		}},
		"its branch moved on and was renamed": {"has moved on", func(t *testing.T, repo, tree, _ string) {
			must(t, os.RemoveAll(tree))
			gitIn(t, repo, "checkout", "-q", "--ignore-other-worktrees", "kiln-fix")
			gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "Later")
			gitIn(t, repo, "checkout", "-q", "oven")
			gitIn(t, repo, "branch", "-m", "kiln-fix", "kiln-mend")
		}},
		"its branch being rebased elsewhere": {"is being rebased", func(t *testing.T, repo, tree, _ string) {
			must(t, os.RemoveAll(tree))
			gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "Another")
			gitIn(t, repo, "checkout", "-q", "--ignore-other-worktrees", "kiln-fix")
			if err := exec.Command("git", "-C", repo, "rebase", "--exec", "false", "oven").Run(); err == nil {
				t.Fatal("the rebase didn't stop")
			}
		}},
		"no log of where it was": {"can't tell whether", func(t *testing.T, _, tree, record string) {
			must(t, os.RemoveAll(tree))
			must(t, os.WriteFile(filepath.Join(record, "logs", "HEAD"), nil, 0o600))
		}},
		"no index": {"isn't whole", func(t *testing.T, _, tree, record string) {
			must(t, os.RemoveAll(tree))
			must(t, os.Remove(filepath.Join(record, "index")))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			repo, tree := kilnTree(t)
			tc.do(t, repo, tree, gitOut(t, tree, "rev-parse", "--absolute-git-dir"))
			rec := store.TabRecord{ID: "was", Kind: "claude", Asleep: true, Cwd: tree, Repo: repo, Worktree: &store.Worktree{Dir: tree, Branch: "kiln-fix"}}
			ts := newTabs(t)
			if q := ts.whereGone(rec, repo).question(); choices(q) != "main" || !strings.Contains(q.Text, tc.why) {
				t.Errorf("asked %q", q.Text)
			}
			if _, err := ts.remakeTree(rec, nil); err == nil || isFolder(tree) {
				t.Errorf("it was made: %v", err)
			}
		})
	}
}

// One git can't finish filling leaves nothing where the worktree was, or beside
// it, that could be taken for it.
func TestAFillThatFails(t *testing.T) {
	repo, tree := kilnTree(t)
	gitIn(t, repo, "config", "filter.fire.smudge", "false")
	gitIn(t, repo, "config", "filter.fire.required", "true")
	must(t, os.WriteFile(filepath.Join(repo, ".git", "info", "attributes"), []byte("glaze filter=fire\n"), 0o600))
	must(t, os.RemoveAll(tree))
	rec := store.TabRecord{ID: "was", Kind: "claude", Asleep: true, Cwd: tree, Repo: repo}
	ts := newTabs(t)
	if _, err := ts.remakeTree(rec, nil); err == nil {
		t.Error("it's said to be made")
	}
	if left, _ := filepath.Glob(tree + "*"); len(left) != 0 {
		t.Errorf("it left %v", left)
	}
	if _, gone := goneTree(rec); !gone {
		t.Error("it counts as there")
	}
	gitIn(t, repo, "config", "filter.fire.smudge", "cat")
	gitIn(t, repo, "config", "filter.fire.clean", "cat")
	if _, err := ts.remakeTree(rec, nil); err != nil || gitOut(t, tree, "status", "--short") != "" {
		t.Errorf("tried again: %v, %q", err, gitOut(t, tree, "status", "--short"))
	}
}

// One made inside another is itself, not that one, and a .git file with nothing
// in it is no worktree. A hook of the user's that fails doesn't undo one that's
// there.
func TestWhichWorktreeItWas(t *testing.T) {
	repo, tree := kilnTree(t)
	in := filepath.Join(tree, "vent")
	gitIn(t, repo, "worktree", "add", "-q", in, "-b", "vent")
	gitIn(t, repo, "worktree", "remove", in)
	must(t, os.RemoveAll(tree))
	if st := treeNow(repo, store.Worktree{Dir: in, Branch: "vent"}, "", false); st.dir != in || st.branch != "vent" {
		t.Errorf("the one inside is %+v", st)
	}
	must(t, os.Mkdir(tree, 0o700))
	must(t, os.WriteFile(filepath.Join(tree, ".git"), nil, 0o600))
	if treeThere(tree) {
		t.Error("an empty .git counts")
	}
	must(t, os.RemoveAll(tree))
	gitIn(t, repo, "worktree", "prune")
	must(t, os.WriteFile(filepath.Join(repo, ".git", "hooks", "post-checkout"), []byte("#!/bin/sh\nexit 1\n"), 0o700))
	rec := store.TabRecord{ID: "was", Kind: "claude", Asleep: true, Cwd: tree, Repo: repo, Worktree: &store.Worktree{Dir: tree, Branch: "kiln-fix"}}
	if made, err := newTabs(t).remakeTree(rec, nil); err != nil || made.StartNote == "" || branchOf(tree) != "kiln-fix" {
		t.Errorf("with a hook that fails: %v, told %q", err, made.StartNote)
	}
}

// A git that won't stop when it's told to isn't waited on. Until it has, the
// user is told so and can still open the main folder.
func TestAGitThatWontStop(t *testing.T) {
	repo, tree := kilnTree(t)
	gitIn(t, repo, "worktree", "remove", tree)
	real, err := exec.LookPath("git")
	must(t, err)
	bin, end := t.TempDir(), filepath.Join(t.TempDir(), "end")
	must(t, os.WriteFile(filepath.Join(bin, "git"), []byte(`#!/bin/sh
case "$*" in *"worktree add"*)
	trap '' TERM
	n=0
	while [ ! -e "`+end+`" ] && [ $n -lt 600 ]; do sleep 0.05; n=$((n+1)); done
	exit 1
esac
exec "`+real+`" "$@"
`), 0o700))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	wait, grace := worktreeWait, gitGrace
	worktreeWait, gitGrace = 100*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { worktreeWait, gitGrace = wait, grace })
	rec := store.TabRecord{ID: "was", Kind: "claude", Asleep: true, Cwd: tree, Repo: repo, Worktree: &store.Worktree{Dir: tree, Branch: "kiln-fix"}}
	ts := newTabs(t)
	begun := time.Now()
	if _, err := ts.remakeTree(rec, nil); err == nil || time.Since(begun) > 10*time.Second {
		t.Errorf("after %v: %v", time.Since(begun), err)
	}
	if q := ts.whereGone(rec, repo).question(); choices(q) != "main" || !strings.Contains(q.Text, "hasn't stopped") {
		t.Errorf("while it runs, asked %q", q.Text)
	}
	must(t, os.WriteFile(end, nil, 0o600))
	eventually(t, busy, "git to have ended", func() bool { return !beingMade(tree) })
	if q := ts.whereGone(rec, repo).question(); choices(q) != "worktree main" {
		t.Errorf("once it has, asked %q", q.Text)
	}
}

// An InOut that ended part way through leaves the folder it was filling, which
// the next question names. It isn't taken away: InOut can't be sure of it.
func TestAFolderLeftPartFilled(t *testing.T) {
	repo, tree := kilnTree(t)
	must(t, os.RemoveAll(tree))
	left := tree + "-being-made-0123"
	must(t, os.Mkdir(left, 0o700))
	t.Cleanup(func() { os.RemoveAll(left) })
	rec := store.TabRecord{ID: "was", Kind: "claude", Asleep: true, Cwd: tree, Repo: repo}
	ts := newTabs(t)
	if q := ts.whereGone(rec, repo).question(); !strings.Contains(q.Text, filepath.Base(left)) {
		t.Errorf("asked %q", q.Text)
	}
	if _, err := ts.remakeTree(rec, nil); err != nil || !isFolder(left) {
		t.Errorf("made: %v, and the one left is there: %v", err, isFolder(left))
	}
}

// What InOut was started with doesn't point git at another index, a file git was
// only told of isn't brought back empty, and one half made is known in any
// language.
func TestAFillGoesByTheRecordOnly(t *testing.T) {
	repo, tree := kilnTree(t)
	must(t, os.WriteFile(filepath.Join(tree, "sketch"), []byte("a plan\n"), 0o600))
	must(t, os.WriteFile(filepath.Join(tree, "vent"), []byte("open\n"), 0o600))
	must(t, os.WriteFile(filepath.Join(tree, "log"), nil, 0o600)) // empty there, and not since
	must(t, os.WriteFile(filepath.Join(tree, "keep"), nil, 0o600))
	gitIn(t, tree, "add", "vent", "log", "keep")
	gitIn(t, tree, "commit", "-q", "-m", "The vent")
	gitIn(t, tree, "rm", "-q", "--cached", "vent", "log")
	must(t, os.WriteFile(filepath.Join(tree, "log"), []byte("fired\n"), 0o600))
	gitIn(t, tree, "add", "-N", "sketch", "vent", "log")
	gitIn(t, repo, "config", "diff.orderFile", "no/such/file")
	must(t, os.RemoveAll(tree))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "other"))
	rec := store.TabRecord{ID: "was", Kind: "claude", Asleep: true, Cwd: tree, Repo: repo}
	_, err := newTabs(t).remakeTree(rec, nil)
	os.Unsetenv("GIT_INDEX_FILE")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(tree, "glaze")); string(b) != "blue\n" {
		t.Errorf("the glaze is %q", b)
	}
	for _, name := range []string{"sketch", "vent", "log"} {
		if _, err := os.Lstat(filepath.Join(tree, name)); err == nil {
			t.Errorf("the %s came back empty", name)
		}
	}
	if _, err := os.Lstat(filepath.Join(tree, "keep")); err != nil {
		t.Errorf("an empty file git has didn't come back: %v", err)
	}
	record := gitOut(t, tree, "rev-parse", "--absolute-git-dir")
	must(t, os.WriteFile(filepath.Join(record, "locked"), []byte("wird initialisiert"), 0o600))
	must(t, os.Remove(filepath.Join(record, "index")))
	if treeThere(tree) {
		t.Error("half made, it counts as there")
	}
}
