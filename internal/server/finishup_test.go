package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"

	uv "github.com/charmbracelet/ultraviolet"
)

// finishHook sends hook e from the Claude in tab, whose session is s-key, and
// gives what InOut answered, having said that it was printed.
func finishHook(t *testing.T, srv *Server, ts *Tabs, tab, key string, e claude.Event) hookAnswer {
	t.Helper()
	ans := lostHook(t, srv, ts, tab, key, e)
	if ans.Finish {
		srv.call(protocol.Message{Type: protocol.TypeCall, Op: "finish-given", Caller: tab})
	}
	return ans
}

// lostHook is finishHook for a hook that has given up by the time InOut
// answers, so it never says it printed anything.
func lostHook(t *testing.T, srv *Server, ts *Tabs, tab, key string, e claude.Event) hookAnswer {
	t.Helper()
	e.SessionID = "s-" + key
	raw, err := json.Marshal(hookArgs{PID: pidOf(ts, tab), Event: e})
	if err != nil {
		t.Fatal(err)
	}
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "hook", Caller: tab, Args: raw})
	var ans hookAnswer
	if err := json.Unmarshal(reply.Data, &ans); err != nil || reply.Error != "" || !ans.Taken {
		t.Fatalf("%s: %s %s", e.Name, reply.Error, reply.Data)
	}
	return ans
}

// finishRowOf is tab's row as the windows have it.
func finishRowOf(srv *Server, tab string) (protocol.FinishRow, bool) {
	if f := srv.finishMessage().Finish; f != nil {
		for _, r := range f.Rows {
			if r.Tab == tab {
				return r, true
			}
		}
	}
	return protocol.FinishRow{}, false
}

func wantFinish(t *testing.T, srv *Server, tab, what string, is func(protocol.FinishRow) bool) {
	t.Helper()
	eventually(t, busy, what, func() bool {
		r, ok := finishRowOf(srv, tab)
		return ok && is(r)
	})
}

// Those part way through something are asked, main agents too, and nobody else.
func TestFinishUpAsksThoseAtWork(t *testing.T) {
	srv, ts, dir := forumServer(t)
	if n := srv.finishUp(); n != 0 || srv.finishMessage().Finish != nil {
		t.Fatalf("with no session it asked %d: %+v", n, srv.finishMessage())
	}
	main, _ := sessionTab(t, ts, dir, "main", claude.Working)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	question, _ := sessionTab(t, ts, dir, "1C1", claude.NeedsYou)
	behind, _ := sessionTab(t, ts, dir, "1D1", claude.Working)
	ts.update(behind, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.TurnEnded, c.Background = time.Now(), 1
		r.Claude = &c
		return true
	})
	done, _ := sessionTab(t, ts, dir, "1E1", claude.Done)
	paused, _ := sessionTab(t, ts, dir, "1F1", claude.Paused)
	shell, err := ts.New("shell", dir, "shell", []string{"/bin/sh"})
	if err != nil {
		t.Fatal(err)
	}
	if n := srv.finishUp(); n != 4 {
		t.Errorf("it asked %d, want 4", n)
	}
	for id, does := range map[string]string{main: protocol.FinishWorking, one: protocol.FinishWorking,
		question: protocol.FinishNeedsYou, behind: protocol.FinishBackground} {
		if r, ok := finishRowOf(srv, id); !ok || r.Does != does || r.Told != 0 || r.Until-r.Asked != int64(finishTime/time.Second) {
			t.Errorf("want one that's %s: %v %+v", does, ok, r)
		}
	}
	for _, id := range []string{done, paused, shell.Record.ID} {
		if r, ok := finishRowOf(srv, id); ok {
			t.Errorf("it asked %+v", r)
		}
	}
	if n := srv.finishUp(); n != 0 {
		t.Errorf("asked again, it asked %d that had been", n)
	}
}

// A session is told once, after the tool call it's on, and a subagent of its
// own never is. A main agent is told about its sessions as well.
func TestFinishUpTellsEachOnce(t *testing.T) {
	srv, ts, dir := forumServer(t)
	main, _ := sessionTab(t, ts, dir, "main", claude.Working)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	tool := claude.Event{Name: "PostToolUse", ToolName: "Edit"}
	if got := finishHook(t, srv, ts, one, "1B1", tool); got.Context != "" {
		t.Fatalf("before anyone asked: %q", got.Context)
	}
	srv.finishUp()
	inside := tool
	inside.AgentID = "helper"
	if got := finishHook(t, srv, ts, one, "1B1", inside); got.Context != "" {
		t.Errorf("a subagent was told %q", got.Context)
	}
	if got := finishHook(t, srv, ts, one, "1B1", tool); got.Context != finishText {
		t.Errorf("it was told %q", got.Context)
	}
	if r, _ := finishRowOf(srv, one); r.Told == 0 || r.Over() {
		t.Errorf("once told: %+v", r)
	}
	if got := finishHook(t, srv, ts, one, "1B1", tool); got.Context != "" {
		t.Errorf("told again: %q", got.Context)
	}
	if got := finishHook(t, srv, ts, main, "main", tool); !strings.Contains(got.Context, finishText) || !strings.Contains(got.Context, finishMainText) {
		t.Errorf("the main agent was told %q", got.Context)
	}
}

// One about to stop is told then and kept going, so it hasn't stopped until it
// stops again, though it may use no tool in between.
func TestFinishUpAtAStop(t *testing.T) {
	srv, ts, dir := forumServer(t)
	repo := gitRepo(t, "soup")
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.finishUp()
	stop := claude.Event{Name: "Stop", Cwd: repo}
	if got := finishHook(t, srv, ts, one, "1B1", stop); got.Block != finishText {
		t.Fatalf("its stop was answered %+v", got)
	}
	if r, _ := finishRowOf(srv, one); r.Does != protocol.FinishWorking || r.Stopped != 0 {
		t.Errorf("kept going, it's %+v", r)
	}
	if got := finishHook(t, srv, ts, one, "1B1", stop); got.Block != "" {
		t.Fatalf("its second stop was answered %+v", got)
	}
	wantFinish(t, srv, one, "it to be ticked off", func(r protocol.FinishRow) bool {
		return r.Does == protocol.FinishStopped && r.Stopped != 0 && r.Git == protocol.GitClean
	})
}

// The row goes by git, not by what the session says, and catches up when the
// page opens.
func TestFinishUpGoesByGit(t *testing.T) {
	srv, ts, dir := forumServer(t)
	repo := gitRepo(t, "soup")
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.finishUp()
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit", Cwd: repo})
	soup := filepath.Join(repo, "soup.txt")
	if err := os.WriteFile(soup, []byte("salt"), 0o600); err != nil {
		t.Fatal(err)
	}
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop", Cwd: repo, LastMessage: "All committed."})
	wantFinish(t, srv, one, "its file to be missed", func(r protocol.FinishRow) bool { return r.Git == protocol.GitDirty && r.Files == 1 })
	gitIn(t, repo, "add", "soup.txt")
	gitIn(t, repo, "commit", "-qm", "Salt")
	srv.finishAgain()
	wantFinish(t, srv, one, "the commit to be seen", func(r protocol.FinishRow) bool { return r.Git == protocol.GitClean && r.Files == 0 })
}

// Outside git there's nothing to commit.
func TestFinishUpOutsideGit(t *testing.T) {
	srv, ts, dir := forumServer(t)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.finishUp()
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit", Cwd: t.TempDir()})
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"})
	wantFinish(t, srv, one, "it to have stopped", func(r protocol.FinishRow) bool { return r.Over() && r.Git == protocol.GitNone })
}

// An idle main agent isn't asked. It's told only if something wakes it in the
// time allowed, and only shows then.
func TestFinishUpAndAnIdleMainAgent(t *testing.T) {
	for _, late := range []bool{false, true} {
		srv, ts, dir := forumServer(t)
		main, _ := sessionTab(t, ts, dir, "main", claude.Done)
		sessionTab(t, ts, dir, "1B1", claude.Working)
		if n := srv.finishUp(); n != 1 {
			t.Fatalf("it asked %d", n)
		}
		if r, ok := finishRowOf(srv, main); ok {
			t.Fatalf("it shows: %+v", r)
		}
		want := finishQuietText
		if late {
			then := time.Now().Add(finishTime + time.Minute)
			srv.setClock(func() time.Time { return then })
			want = ""
		}
		got := finishHook(t, srv, ts, main, "main", claude.Event{Name: "UserPromptSubmit", Prompt: "New forum post for you"})
		if strings.Contains(got.Context, finishQuietText) != (want != "") {
			t.Errorf("late %v: it was told %q", late, got.Context)
		}
		if _, ok := finishRowOf(srv, main); ok == late {
			t.Errorf("late %v: it shows: %v", late, ok)
		}
	}
}

// A question answered days later isn't answered with "stop".
func TestFinishUpIsNotToldDaysLater(t *testing.T) {
	srv, ts, dir := forumServer(t)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.NeedsYou)
	srv.finishUp()
	then := time.Now().Add(60 * time.Hour)
	srv.setClock(func() time.Time { return then })
	if got := finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Bash"}); got.Context != "" {
		t.Errorf("told %q", got.Context)
	}
	srv.finishAgain()
	if r, ok := finishRowOf(srv, one); ok {
		t.Errorf("it still shows: %+v", r)
	}
}

// Carrying on types into those that have stopped, tells those still going with
// their next hook, and says nothing to one that was never told.
func TestFinishUndo(t *testing.T) {
	srv, ts, dir := forumServer(t)
	if got := srv.finishUndo(); got != "No session has been asked to finish up" {
		t.Fatalf("with none: %q", got)
	}
	stopped, stoppedOut := sessionTab(t, ts, dir, "1B1", claude.Working)
	going, goingOut := sessionTab(t, ts, dir, "1C1", claude.Working)
	untold, untoldOut := sessionTab(t, ts, dir, "1D1", claude.Working)
	srv.finishUp()
	tool := claude.Event{Name: "PostToolUse", ToolName: "Edit"}
	finishHook(t, srv, ts, stopped, "1B1", tool)
	finishHook(t, srv, ts, going, "1C1", tool)
	finishHook(t, srv, ts, stopped, "1B1", claude.Event{Name: "Stop"})

	if got, want := srv.finishUndo(), "Carrying on 1 session. 1 still working, and told to carry on"; got != want {
		t.Errorf("it says %q, want %q", got, want)
	}
	if srv.finishMessage().Finish != nil {
		t.Error("the page still has rows")
	}
	eventually(t, busy, "carry on to be typed", func() bool { return typed(stoppedOut) == "carry on\n" })
	knownAsInOuts(t, ts, stopped, carryOnText)
	if got := finishHook(t, srv, ts, going, "1C1", tool); got.Context != finishUndoText {
		t.Errorf("the one still going was told %q", got.Context)
	}
	if got := finishHook(t, srv, ts, going, "1C1", tool); got.Context != "" {
		t.Errorf("and again: %q", got.Context)
	}
	if got := finishHook(t, srv, ts, untold, "1D1", tool); got.Context != "" {
		t.Errorf("the one never told to stop was told %q", got.Context)
	}
	if typed(goingOut)+typed(untoldOut) != "" {
		t.Errorf("typed into others: %q %q", typed(goingOut), typed(untoldOut))
	}
}

// A tab that closes says so, with what git says of its folder, and InOut
// restarting loses nothing.
func TestFinishUpClosedAndRestarted(t *testing.T) {
	srv, ts, dir := forumServer(t)
	repo := gitRepo(t, "soup")
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	two, _ := sessionTab(t, ts, dir, "1C1", claude.Working)
	srv.finishUp()
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit", Cwd: repo})
	ts.Close(one)
	wantFinish(t, srv, one, "it to have closed", func(r protocol.FinishRow) bool {
		return r.Does == protocol.FinishClosed && r.Git == protocol.GitClean && r.Name == "1B1"
	})
	var next Server
	eventually(t, busy, "both to be saved", func() bool {
		next.finish.rows = nil
		next.loadFinish()
		r := next.finish.row(one)
		return r != nil && r.Does == protocol.FinishClosed && r.Git == protocol.GitClean && next.finish.row(two) != nil
	})
}

// One that was told and starts again stays on the page, as it may be a report
// that woke it, so carrying on still reaches it. It can be asked again too.
func TestFinishUpStartedAgain(t *testing.T) {
	srv, ts, dir := forumServer(t)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.finishUp()
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"})
	then := time.Now().Add(finishTime + time.Minute)
	srv.setClock(func() time.Time { return then })
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "1C1 has reported"})
	if r, ok := finishRowOf(srv, one); !ok || r.Does != protocol.FinishWorking || r.Stopped == 0 {
		t.Errorf("started again it's %v %+v", ok, r)
	}
	if n := srv.finishUp(); n != 1 {
		t.Errorf("asked again, it asked %d", n)
	}
}

// cutOffs is what Claude sends instead of a Stop: for esc, and for an error.
var cutOffs = []claude.Event{{Name: "Interrupt", Source: "user"}, {Name: "StopFailure", Error: "server_error", LastMessage: "API Error: made up"}}

// One that A stopped before it was told, and then gave something else to do,
// isn't told to stop.
func TestFinishUpLeavesOneAStoppedFirst(t *testing.T) {
	for _, cut := range cutOffs {
		srv, ts, dir := forumServer(t)
		one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
		srv.finishUp()
		finishHook(t, srv, ts, one, "1B1", cut)
		if got := finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "now the bread"}); strings.Contains(got.Context, finishText) {
			t.Errorf("%s: it was told %q", cut.Name, got.Context)
		}
		if r, ok := finishRowOf(srv, one); ok {
			t.Errorf("%s: it still shows: %+v", cut.Name, r)
		}
	}
}

// Carrying on types into those an error or esc stopped as well.
func TestFinishUndoStartsThoseCutOff(t *testing.T) {
	for _, cut := range cutOffs {
		srv, ts, dir := forumServer(t)
		one, out := sessionTab(t, ts, dir, "1B1", claude.Working)
		srv.finishUp()
		finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
		finishHook(t, srv, ts, one, "1B1", cut)
		if got := srv.finishUndo(); got != "Carrying on 1 session" {
			t.Errorf("%s: it says %q", cut.Name, got)
		}
		eventually(t, busy, "carry on to be typed", func() bool { return typed(out) == "carry on\n" })
	}
}

// One still going from another day is asked again.
func TestFinishUpAsksAgainAnotherDay(t *testing.T) {
	srv, ts, dir := forumServer(t)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.finishUp()
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	then := time.Now().Add(13 * time.Hour)
	srv.setClock(func() time.Time { return then })
	if n := srv.finishUp(); n != 1 {
		t.Fatalf("it asked %d", n)
	}
	if r, _ := finishRowOf(srv, one); r.Asked != then.Unix() || r.Told != 0 {
		t.Errorf("its row is %+v", r)
	}
}

// What's still to be said is forgotten in the file too once it's said, so a
// restart doesn't say it twice.
func TestFinishUndoIsSaidOnceAcrossARestart(t *testing.T) {
	srv, ts, dir := forumServer(t)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.finishUp()
	tool := claude.Event{Name: "PostToolUse", ToolName: "Edit"}
	finishHook(t, srv, ts, one, "1B1", tool)
	srv.finishUndo()
	eventually(t, busy, "it to be saved", func() bool { var next Server; next.loadFinish(); return next.finish.on[one] != "" })
	finishHook(t, srv, ts, one, "1B1", tool)
	eventually(t, busy, "it to be forgotten", func() bool { _, err := os.Stat(finishFile()); return os.IsNotExist(err) })
}

// Login page has finished and waits for Import recipes, which is asked to stop.
// Login page isn't to be woken by that until the user lets them carry on, or
// starts Import recipes again themselves.
func TestStopsNow(t *testing.T) {
	srv, ts, dir := forumServer(t)
	importing, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	sessionTab(t, ts, dir, "1C1", claude.Done)
	is := func(want bool, when string) {
		t.Helper()
		if got := srv.stopsNow(forumProject); got != want {
			t.Errorf("%s: %v", when, got)
		}
	}
	stop := func() {
		finishHook(t, srv, ts, importing, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
		is(true, "told")
		finishHook(t, srv, ts, importing, "1B1", claude.Event{Name: "Stop"})
		is(true, "stopped")
	}
	is(false, "before")
	srv.finishUp()
	is(true, "asked")
	stop()
	srv.finishUndo()
	is(false, "let carry on")

	finishHook(t, srv, ts, importing, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "go on"})
	srv.finishUp()
	stop()
	finishHook(t, srv, ts, importing, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "1C1 has finished"})
	is(true, "started by something InOut typed")
	finishHook(t, srv, ts, importing, "1B1", claude.Event{Name: "Stop"})
	srv.keyTyped(importing, uv.Key{Code: uv.KeyUp})
	finishHook(t, srv, ts, importing, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "1D1 has finished"})
	finishHook(t, srv, ts, importing, "1B1", claude.Event{Name: "Stop"})
	is(true, "a key pressed, and then a report")
	srv.keyTyped(importing, uv.Key{Code: uv.KeyEnter})
	finishHook(t, srv, ts, importing, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "now the bread"})
	is(false, "started again by hand")
	finishHook(t, srv, ts, importing, "1B1", claude.Event{Name: "Stop"})
	is(false, "and finished what it was given")

	// One that never answers its question, so is never told, holds nobody up.
	finishHook(t, srv, ts, importing, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "go on"})
	srv.finishUp()
	is(true, "asked a third time")
	srv.finish.mu.Lock()
	srv.finish.row(importing).Asked = time.Now().Add(-finishReach - time.Minute)
	srv.finish.mu.Unlock()
	is(false, "never told")

	// One they stopped with esc before it was told still does, until they say.
	srv.finish.mu.Lock()
	srv.finish.rows = nil
	srv.finish.mu.Unlock()
	srv.finishUp()
	finishHook(t, srv, ts, importing, "1B1", claude.Event{Name: "Interrupt", Source: "user"})
	srv.finish.mu.Lock()
	srv.finish.row(importing).Asked = time.Now().Add(-finishReach - time.Minute)
	srv.finish.mu.Unlock()
	srv.finishAgain() // the page opens
	is(true, "stopped with esc")
	srv.finishUndo()
	is(false, "let carry on after that")
}

// Windows hear how it's going as it changes, and one that opens later does too.
func TestFinishUpReachesTheWindows(t *testing.T) {
	srv, ts, dir := forumServer(t)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	c := pipeClient(t, srv)
	c.hello()
	c.send(protocol.Message{Type: protocol.TypeFinishUp})
	m := c.next("who was asked", func(m protocol.Message) bool { return m.Type == protocol.TypeFinishUp && m.Finish != nil })
	if len(m.Finish.Rows) != 1 || m.Finish.Rows[0].Tab != one {
		t.Fatalf("the window got %+v", m.Finish)
	}
	later := pipeClient(t, srv)
	later.hello()
	if m := later.next("the same", isType(protocol.TypeFinishUp)); m.Finish == nil || m.Finish.Rows[0].Tab != one {
		t.Fatalf("a window opened later got %+v", m.Finish)
	}
	c.send(protocol.Message{Type: protocol.TypeFinishUndo})
	c.next("nobody left", func(m protocol.Message) bool { return m.Type == protocol.TypeFinishUp && m.Finish == nil })
}

// What a hook costs when nobody has been asked, which is nearly always.
func BenchmarkFinishUpWithNobodyAsked(b *testing.B) {
	var srv Server
	e := claude.Event{Name: "PostToolUse", SessionID: "s-1B1"}
	for b.Loop() {
		srv.finishTell("t", e.SessionID, e.Name)
		srv.finishMoved("t", e, false)
	}
}

// A hook that gave up before InOut answered told the session nothing, so the
// page doesn't say it was told, and the next hook tells it.
func TestFinishUpIsToldAgainAfterALostHook(t *testing.T) {
	was := hookGives
	t.Cleanup(func() { hookGives = was })
	hookGives = 50 * time.Millisecond
	srv, ts, dir := forumServer(t)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	tool := claude.Event{Name: "PostToolUse", ToolName: "Edit"}
	srv.finishUp()
	lostHook(t, srv, ts, one, "1B1", tool)
	wantFinish(t, srv, one, "it not to be told", func(r protocol.FinishRow) bool { return r.Told == 0 && !r.Over() })
	if got := finishHook(t, srv, ts, one, "1B1", tool); got.Context != finishText {
		t.Fatalf("the next hook said %q", got.Context)
	}
	time.Sleep(4 * hookGives)
	if r, _ := finishRowOf(srv, one); r.Told == 0 {
		t.Error("one that was told isn't any more")
	}

	srv.finishUndo() // it's still working, so its next hook says so
	lostHook(t, srv, ts, one, "1B1", tool)
	eventually(t, busy, "it to be told again to carry on", func() bool {
		return finishHook(t, srv, ts, one, "1B1", tool).Context == finishUndoText
	})
}

// Lost as it stopped, nothing kept it going, so it has stopped.
func TestFinishUpLostAtAStop(t *testing.T) {
	was := hookGives
	t.Cleanup(func() { hookGives = was })
	hookGives = 50 * time.Millisecond
	srv, ts, dir := forumServer(t)
	two, _ := sessionTab(t, ts, dir, "1C1", claude.Working)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.finishUp()
	lostHook(t, srv, ts, two, "1C1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	if got := finishHook(t, srv, ts, two, "1C1", claude.Event{Name: "Stop"}); got.Block != finishText {
		t.Errorf("one whose last tool call's hook was lost stopped with %+v", got)
	}
	if got := lostHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"}); got.Block != finishText {
		t.Fatalf("its stop was answered %+v", got)
	}
	wantFinish(t, srv, one, "it to have stopped untold", func(r protocol.FinishRow) bool { return r.Told == 0 && r.Over() })
	if got := finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "Now do the login page"}); strings.Contains(got.Context, finishText) {
		t.Error("what the user asks of it next is answered with finish up and stop")
	}
}

// A session's report wakes nobody that was asked to stop, nor a main agent that
// was idle then. The user's own post does, and the rest come once they carry on.
func TestPostsWakeNoStoppedSession(t *testing.T) {
	srv, ts, dir := forumServer(t)
	main, mainOut := sessionTab(t, ts, dir, "main", claude.Done)
	one, oneOut := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.finishUp()
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"})
	fresh, freshOut := sessionTab(t, ts, dir, "1C1", claude.Done)
	ts.update(fresh, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.Since = time.Now().Add(time.Second)
		r.Claude = &c
		return true
	})
	post := func(from work.From, text string, affects ...string) work.Post {
		t.Helper()
		p, err := srv.postToForum(forumProject, work.Post{From: from, Kind: "status", Text: text, Affects: affects})
		must(t, err)
		return p
	}
	report := post(work.From{Tab: "elsewhere", Key: "1D1"}, "The login route is done", "main", "1B1", "1C1")
	eventually(t, busy, "one started since to be woken", func() bool { return typed(freshOut) == wakeText(report)+"\n" })
	leftAlone(t, srv, main, mainOut, "a report to an idle main agent")
	leftAlone(t, srv, one, oneOut, "a report to one that stopped")
	pf, err := srv.forumFor(forumProject)
	must(t, err)
	srv.wakeAfterStop(pf)
	leftAlone(t, srv, main, mainOut, "looked at again while it's stopped")

	mine := post(work.From{Key: "A"}, "Look at the login page", "main")
	eventually(t, busy, "the user's post to wake it", func() bool { return strings.Contains(typed(mainOut), wakeText(mine)) })

	srv.finish.mu.Lock()
	srv.finish.rows = nil // as when they're let carry on
	srv.finish.mu.Unlock()
	srv.wakeAfterStop(pf)
	eventually(t, busy, "the report to come once they carry on", func() bool { return strings.Contains(typed(oneOut), wakeText(report)) })
}

// Only the hook's word that it printed it was lost: the session went on, so it
// was told.
func TestFinishUpGoesOnAfterAStop(t *testing.T) {
	was := hookGives
	t.Cleanup(func() { hookGives = was })
	hookGives = 200 * time.Millisecond
	srv, ts, dir := forumServer(t)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.finishUp()
	lostHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop"})
	lostHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	time.Sleep(3 * hookGives)
	if r, ok := finishRowOf(srv, one); !ok || r.Told == 0 || r.Over() {
		t.Errorf("one that went on to finish up: %v %+v", ok, r)
	}
}

// Whoever the user has started since goes on being woken, and one they started
// after an earlier stop is held by the next.
func TestStopHoldsUntilTheUserStartsIt(t *testing.T) {
	srv, ts, project, _, _ := budgetServer(t, "85", "finish")
	dir := t.TempDir()
	idle := func(key string) string {
		id, _ := sessionTab(t, ts, dir, key, claude.Done)
		inThe(ts, id, project)
		return id
	}
	ended := func(id string, at time.Time) {
		ts.update(id, func(r *store.TabRecord) bool {
			c := *r.Claude
			c.State, c.Since = claude.Done, at
			r.Claude = &c
			return true
		})
	}
	holds := func(id string) bool {
		r, _ := ts.listedRecord(id)
		return srv.stopHolds(r, work.Post{From: work.From{Tab: "elsewhere", Key: "1D1"}})
	}
	main, other := idle("main"), idle("1C1")
	ended(main, time.Now().Add(-time.Hour))
	ended(other, time.Now()) // its last reply is what reaches the budget
	week(t, srv, 85, time.Now().Add(48*time.Hour))
	if !holds(main) || !holds(other) {
		t.Fatal("one that was idle when the budget was reached isn't held")
	}
	// The user prompts both, the main agent while its note still stands.
	finishHook(t, srv, ts, main, "main", claude.Event{Name: "UserPromptSubmit", Prompt: "Look at the login page"})
	ended(main, time.Now().Add(2*time.Second))
	ended(other, time.Now().Add(2*time.Second))
	if holds(main) || holds(other) {
		t.Error("one the user has started since is held")
	}

	// Asked again later, by hand, they're idle once more.
	then := time.Now().Add(time.Minute)
	srv.setClock(func() time.Time { return then })
	srv.finish.mu.Lock()
	srv.finish.row(main).His = true
	srv.finish.row(main).Quiet = false
	srv.finish.mu.Unlock()
	busyOne, _ := sessionTab(t, ts, dir, "1E1", claude.Working)
	inThe(ts, busyOne, project)
	if srv.finishUp() == 0 {
		t.Fatal("nobody was asked")
	}
	if !holds(main) || !holds(other) {
		t.Error("one the user started after an earlier stop isn't held by the next")
	}
}
