package server

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// lostClaudes is a saved Claude tab for each id, in that order, whose program
// went with the Mac.
func lostClaudes(dir string, ids ...string) []store.TabRecord {
	var recs []store.TabRecord
	for i, id := range ids {
		recs = append(recs, store.TabRecord{ID: id, Kind: "claude", Name: id, ClaudeSession: "sess-" + id, Cwd: dir,
			Argv: []string{"claude", "--session-id", "sess-" + id}, Order: i})
	}
	return recs
}

// startOrder follows ts's tabs as they come back, for the order they did it in.
func startOrder(t *testing.T, ts *Tabs) func() []string {
	t.Helper()
	got := make(chan []string, 1)
	stop := make(chan struct{})
	go func() {
		var order []string
		for {
			select {
			case e := <-ts.Events():
				if e.Kind == EventAdded {
					order = append(order, e.Tab)
				}
			case <-stop:
				got <- order
				return
			}
		}
	}()
	return func() []string { time.Sleep(100 * time.Millisecond); close(stop); return <-got }
}

// The main harness, which a window opens on, comes back before the other
// Claudes, then the tabs the user was in last, then the rest in their order.
func TestTabsTheUserWasInLastComeBackFirst(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	state := `{"recent":["d","b"],"notesVisited":{"a":5,"c":9,"b":1}}`
	if err := os.WriteFile(paths.AppState(), []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}
	recs := lostClaudes(dir, "never", "a", "b", "c", "d", "harness")
	recs[5].Role = roles.Harness
	ts := newTabs(t)
	order := startOrder(t, ts)
	Start(ts, recs)
	if got, want := order(), []string{"harness", "d", "b", "c", "a", "never"}; !slices.Equal(got, want) {
		t.Fatalf("they came back as %v, want %v", got, want)
	}
}

// waitingForTurn starts bringing records back in ts, whose next Claude may not
// start for an hour.
func waitingForTurn(t *testing.T, ts *Tabs, records ...store.TabRecord) {
	t.Helper()
	ts.claudeMu.Lock()
	ts.lastClaude = time.Now().Add(time.Hour)
	ts.claudeMu.Unlock()
	left := prepareStart(ts, records)
	done := make(chan struct{})
	go func() { ts.restore(left); close(done) }()
	t.Cleanup(func() { ts.CloseAll(); <-done })
}

// The tab a window shows comes back with no wait for its turn, and going to
// another moves that one up.
func TestTheTabOnScreenComesBackAtOnce(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	waitingForTurn(t, ts, lostClaudes(dir, "a", "b", "c", "d")...)
	w := pipeClient(t, srv)
	w.hello()
	w.show("c", 80, 24, "c")
	eventually(t, 10*time.Second, "the tab on screen", func() bool { return !ts.isReturning("c") })
	w.show("b", 80, 24, "b")
	eventually(t, 10*time.Second, "the tab gone to", func() bool { return !ts.isReturning("b") })
	if !ts.isReturning("a") || !ts.isReturning("d") {
		t.Error("the others came back without their turn")
	}
}

// Tabs passed on the way to another don't all start at once: each one put on
// screen after the first waits at least half a gap.
func TestTabsPassedOnTheWayDoNotStartAtOnce(t *testing.T) {
	ts := &Tabs{claudeGap: time.Second, finished: make(chan struct{}), wake: make(chan struct{}, 1),
		returning: map[string]bool{"a": true, "b": true, "c": true},
		pending:   map[string]store.TabRecord{"a": {Kind: "claude"}, "b": {Kind: "claude"}, "c": {Kind: "claude"}}}
	now := time.Now()
	ts.lastClaude = now
	ts.onScreen("a")
	if got := ts.turnIn(true, now); got != 0 {
		t.Errorf("the first waits %v", got)
	}
	ts.claudeStarted("a", true, now)
	if got := ts.turnIn(true, now); got != 500*time.Millisecond {
		t.Errorf("the second waits %v, want 500ms", got)
	}
	if got := ts.turnIn(false, now); got != time.Second {
		t.Errorf("one that isn't on screen waits %v, want 1s", got)
	}
	ts.onScreen("b")
	ts.onScreen("c", "a")
	if got := ts.wanted; !slices.Equal(got, []string{"c", "a", "b"}) {
		t.Errorf("wanted %v, want what's on screen first, then where the user was", got)
	}
	ts.onScreen("back")
	if got := ts.wanted; !slices.Equal(got, []string{"c", "a", "b"}) || ts.shownNow != 0 {
		t.Errorf("a tab that's back is wanted: %v, %d on screen", got, ts.shownNow)
	}
}

// A shell needs no turn, so it doesn't wait behind the Claudes.
func TestAShellDoesNotWaitBehindClaudes(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	recs := append(lostClaudes(dir, "a", "b"), store.TabRecord{ID: "sh", Kind: "shell", Cwd: dir, Argv: []string{"/bin/sh"}, Order: 9})
	waitingForTurn(t, ts, recs...)
	eventually(t, 10*time.Second, "the shell", func() bool { return !ts.isReturning("sh") })
	if !ts.isReturning("a") || !ts.isReturning("b") {
		t.Error("a Claude started without its turn")
	}
}

// Once the last Claude's session has started the next waits half as long. A
// Mac too busy for it to have started keeps the whole gap.
func TestTheGapHalvesOnceTheLastClaudeIsUp(t *testing.T) {
	ts := &Tabs{claudeGap: time.Second}
	now := time.Now()
	ts.claudeStarted("a", false, now)
	if got := ts.turnIn(false, now); got != time.Second {
		t.Errorf("waits %v before it's up, want 1s", got)
	}
	ts.claudeUp("other")
	if got := ts.turnIn(false, now); got != time.Second {
		t.Errorf("waits %v once another is up, want 1s", got)
	}
	ts.claudeUp("a")
	if got := ts.turnIn(false, now); got != 500*time.Millisecond {
		t.Errorf("waits %v once it's up, want 500ms", got)
	}
}

// Its SessionStart hook is what says that a Claude is up.
func TestASessionStartSaysTheClaudeIsUp(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	Start(ts, lostClaudes(dir, "a"))
	pid := ts.Get("a").Term.ProgramPID()
	if ts.isUp() {
		t.Fatal("up before its session started")
	}
	if !ts.Hook("a", pid, claude.Event{Name: "SessionStart", SessionID: "sess-a", Cwd: dir}) {
		t.Fatal("the hook wasn't taken")
	}
	if !ts.isUp() {
		t.Error("not up once its session started")
	}
}

// Quitting doesn't wait for a Claude's turn.
func TestQuittingDoesNotWaitForATurn(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	waitingForTurn(t, ts, lostClaudes(dir, "a")...)
	done := make(chan struct{})
	go func() { ts.DetachAll(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("it waited")
	}
	if got := savedIDs(saved(t)); !slices.Equal(got, []string{"a"}) {
		t.Errorf("saved %v, want a", got)
	}
}

// A window shows a float's tab with the one under it: the one with the keys
// comes back first.
func TestTheTabWithTheKeysComesFirst(t *testing.T) {
	got := shownOrder([]protocol.ShownTab{{Tab: "under"}, {Tab: ""}, {Tab: "float"}, {Tab: "pane"}}, "float")
	if want := []string{"float", "under", "pane"}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// The restore itself starts the next Claude early once the last one is up.
func TestTheNextClaudeStartsOnceTheLastIsUp(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	ts.claudeGap = 40 * time.Second
	left := prepareStart(ts, lostClaudes(dir, "a", "b"))
	done := make(chan struct{})
	go func() { ts.restore(left); close(done) }()
	t.Cleanup(func() { ts.CloseAll(); <-done })
	eventually(t, 10*time.Second, "the first", func() bool { return ts.Get("a") != nil })
	began := time.Now()
	ts.claudeMu.Lock()
	ts.lastClaude = began.Add(-20 * time.Second) // half the gap ago
	ts.claudeMu.Unlock()
	time.Sleep(200 * time.Millisecond)
	if !ts.isReturning("b") {
		t.Fatal("the second started before the first was up")
	}
	if !ts.Hook("a", ts.Get("a").Term.ProgramPID(), claude.Event{Name: "SessionStart", SessionID: "sess-a", Cwd: dir}) {
		t.Fatal("the hook wasn't taken")
	}
	eventually(t, 10*time.Second, "the second", func() bool { return !ts.isReturning("b") })
}

// Two panes on screen don't start their Claudes together, though the first had
// its turn.
func TestTwoOnScreenDoNotStartTogether(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	ts.claudeGap = time.Hour
	left := prepareStart(ts, lostClaudes(dir, "a", "b", "c"))
	ts.onScreen("c", "b")
	done := make(chan struct{})
	go func() { ts.restore(left); close(done) }()
	t.Cleanup(func() { ts.CloseAll(); <-done })
	eventually(t, 10*time.Second, "the one with the keys", func() bool { return !ts.isReturning("c") })
	time.Sleep(300 * time.Millisecond)
	if !ts.isReturning("b") || !ts.isReturning("a") {
		t.Error("another started with it")
	}
}

// A sleeping session starts no Claude, so it needs no turn.
func TestASleepingSessionNeedsNoTurn(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	transcripts(t, ts, "sess-z")
	recs := lostClaudes(dir, "a", "z")
	recs[1].Asleep, recs[1].Claude = true, &claude.Session{ID: "sess-z"}
	waitingForTurn(t, ts, recs...)
	eventually(t, 10*time.Second, "the sleeping one", func() bool { return !ts.isReturning("z") })
	if !ts.isReturning("a") {
		t.Error("the other started without its turn")
	}
}

// Claudes queueing for a turn don't hold up a hook.
func TestAQueueForTurnsDoesNotHoldUpAHook(t *testing.T) {
	ts := &Tabs{claudeGap: 3 * time.Second, lastClaude: time.Now()}
	go ts.waitClaudeTurn()
	time.Sleep(100 * time.Millisecond)
	done := make(chan struct{})
	go func() { ts.claudeUp("x"); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("it waited for the turn")
	}
}

// Tabs that aren't started again are in the tab history in the bar's order,
// whatever order they were reached in.
func TestLostTabsKeepTheBarsOrderInTheHistory(t *testing.T) {
	dir := setup(t)
	if err := os.WriteFile(paths.AppState(), []byte(`{"recent":["c","a"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: false})
	t.Cleanup(ts.CloseAll)
	Start(ts, lostClaudes(dir, "a", "b", "c"))
	if got := closedIDs(ts); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("the history has %v", got)
	}
}

// One asleep whose worktree has gone stays asleep in the repo's main folder
// after the computer restarts, and InOut says so then.
func TestComingBackInTheMainFolderIsSaid(t *testing.T) {
	ts := newTabs(t)
	repo, gone := goneWorktree(t, setup(t))
	var said []string
	ts.onRestoreNews(func(text string) { said = append(said, text) })
	rec, _ := ts.restored(store.TabRecord{ID: "x", Name: "Nap", Renamed: true, Kind: "shell", Cwd: gone, Repo: repo})
	if rec.Cwd != repo || len(said) != 1 || !strings.HasSuffix(said[0], "kiln-fix has gone, so Nap came back in "+tildePath(repo, os.Getenv("HOME"))) {
		t.Errorf("it came back in %s, saying %q", rec.Cwd, said)
	}
}

// A tab whose folder and repo have gone comes back in the home folder, and
// doesn't say it's still in its old repo.
func TestATabWhoseFolderHasGoneLeavesItsRepo(t *testing.T) {
	setup(t)
	there := t.TempDir()
	if r := inUsableDir(store.TabRecord{Cwd: there, Repo: "/repo"}); r.Cwd != there || r.Repo != "/repo" {
		t.Errorf("one still there became %q in %q", r.Cwd, r.Repo)
	}
	if r := inUsableDir(store.TabRecord{Cwd: there + "/gone", Repo: "/repo"}); r.Cwd != os.Getenv("HOME") || r.Repo != "" {
		t.Errorf("one that has gone became %q in %q", r.Cwd, r.Repo)
	}
}

// Another agent that carries on its conversation takes a turn as a Claude
// does, and one with none to carry on, which comes back as a shell, doesn't.
func TestAnotherAgentWaitsForItsTurnOnlyWhenItResumes(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	rec := store.TabRecord{ID: "x", Kind: agentKind, Agent: chosen(t, "codex", ""), AgentSession: "conv-1"}
	run := &restoreRun{}
	if !ts.startsClaude(run, rec) {
		t.Error("one that resumes doesn't wait")
	}
	rec.AgentSession = ""
	if ts.startsClaude(run, rec) {
		t.Error("one that comes back as a shell waits")
	}
}
