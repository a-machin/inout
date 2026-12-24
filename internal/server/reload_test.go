package server

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/testprocs"
)

// oldHolderBin makes inout built with no build string the binary new
// holders start from for the rest of the test, so its holders say no Build
// in their Hello, as holders from before reloading do. It is built once
// for the package: linking it took most of each reload test's time.
func oldHolderBin(t *testing.T) {
	t.Helper()
	oldHolder.once.Do(func() {
		bin := filepath.Join(testBinDir, "inout-oldholder")
		if oldHolder.err = testprocs.BuildInout(bin, ""); oldHolder.err != nil {
			return
		}
		// Run it once: macOS checks a new binary on its first run, which can
		// take longer than a holder has to make its socket.
		exec.Command(bin, "version").Run()
		oldHolder.bin = bin
	})
	if oldHolder.err != nil {
		t.Fatal(oldHolder.err)
	}
	t.Setenv("INOUT_BIN", oldHolder.bin)
}

// A Claude left waiting for a SIGCONT after Ctrl+Z (the one sent then was
// lost) comes back when its tab is reloaded, though a swap keeps the program.
func TestReloadContinuesASwappedProgram(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	prog := pidScript(t, dir, "waits", `trap 'echo woke up' CONT; echo ready; while :; do sleep 0.1; done`)
	tab, err := ts.New("command", dir, "", []string{"sh", prog})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "the program ready", func() bool {
		lines, _, _ := ts.Get(id).Term.Screen()
		return strings.Contains(strings.Join(lines, "\n"), "ready")
	})
	got, err := ts.Reload(id)
	if err != nil || got != Swapped {
		t.Fatalf("Reload = %q, %v; want swapped", got, err)
	}
	eventually(t, 5*time.Second, "the program continued", func() bool {
		lines, _, _ := ts.Get(id).Term.Screen()
		return strings.Contains(strings.Join(lines, "\n"), "woke up")
	})
}

// One stopped with more typed at it than the pty holds is continued before
// the swap, which would lose what it hasn't read.
func TestReloadContinuesAStoppedProgramFirst(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sh", "-c", "stty raw -echo; echo ready; exec cat >got"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 10*time.Second, "the program ready", func() bool { return strings.Contains(screenOf(ts, id), "ready") })
	program := tab.Term.ProgramPID()
	syscall.Kill(-program, syscall.SIGSTOP)
	t.Cleanup(func() { syscall.Kill(-program, syscall.SIGCONT) })
	text := strings.Repeat("x", 5000)
	tab.Term.Paste(text)
	if got, err := ts.Reload(id); err != nil || got != Swapped {
		t.Fatalf("Reload = %q, %v; want swapped", got, err)
	}
	eventually(t, 10*time.Second, "all that was typed", func() bool { return typed(filepath.Join(dir, "got")) == text })
}

// What's typed while a tab reloads reaches its program after the swap, all of
// it and in order.
func TestTypingDuringAReloadIsKept(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	tab, err := ts.New("command", dir, "", []string{"sh", "-c", "stty raw -echo; echo ready; exec cat >got"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 10*time.Second, "the program ready", func() bool { return strings.Contains(screenOf(ts, id), "ready") })
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	done := make(chan error, 1)
	go func() { _, err := ts.Reload(id); done <- err }()
	want := ""
	for going := true; going; time.Sleep(10 * time.Millisecond) {
		r := rune('a' + len(want)%26)
		c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &protocol.Key{Text: string(r), Code: r}})
		want += string(r)
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			going = false
		default:
		}
	}
	got := func() string { return typed(filepath.Join(dir, "got")) }
	for end := time.Now().Add(10 * time.Second); got() != want && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	if got() != want {
		t.Fatalf("the program was given %q\nwant %q", got(), want)
	}
}

// oldHolder is the binary oldHolderBin builds, once.
var oldHolder struct {
	once sync.Once
	bin  string
	err  error
}

func isRunning(pid int) bool { return pid > 0 && syscall.Kill(pid, 0) == nil }

func TestReloadSwapsAHolderOfTheCurrentBuild(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"cat"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	if tab.Term.Build() != "dev" {
		t.Fatalf("holder build %q, want dev", tab.Term.Build())
	}
	program := tab.Term.ProgramPID()
	before := holderProcs(id)
	if len(before) != 1 {
		t.Fatalf("holders %v", before)
	}

	got, err := ts.Reload(id)
	if err != nil || got != Swapped {
		t.Fatalf("Reload = %q, %v; want swapped", got, err)
	}
	now := ts.Get(id)
	if now.Gen != tab.Gen+1 || now.Term == tab.Term {
		t.Fatalf("gen %d (was %d), same term %v", now.Gen, tab.Gen, now.Term == tab.Term)
	}
	if now.Term.ProgramPID() != program || !isRunning(program) {
		t.Fatalf("program %d now %d, running %v", program, now.Term.ProgramPID(), isRunning(program))
	}
	if after := holderProcs(id); len(after) != 1 || after[0].PID != before[0].PID {
		t.Fatalf("holders before %v, after %v: want the same process", before, after)
	}
	// The program still takes input through the same pty.
	now.Term.Paste("swapped\r")
	eventually(t, 5*time.Second, "the echo", func() bool {
		lines, _, _ := now.Term.Screen()
		return strings.Count(strings.Join(lines, "\n"), "swapped") >= 2 // typed, then cat's copy
	})
}

func TestReloadRestartsAnOldHoldersProgram(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	oldHolderBin(t)
	ts := newTabs(t)
	tab, err := ts.New("claude", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	claudeArgs(t, dir, id)
	if tab.Term.Build() != "" {
		t.Fatalf("holder build %q, want none", tab.Term.Build())
	}
	withSession(ts, id, "sess-now") // the session it runs now, after a /clear say
	os.Remove(filepath.Join(dir, "args", id))
	program := tab.Term.ProgramPID()

	got, err := ts.Reload(id)
	if err != nil || got != Restarted {
		t.Fatalf("Reload = %q, %v; want restarted", got, err)
	}
	args := claudeArgs(t, dir, id)
	if args[0] != "--resume sess-now" || args[1] != realPath(t, dir) {
		t.Fatalf("restarted as %q in %q", args[0], args[1])
	}
	if got := claudeRestarted(t, dir, id); got != "reload" {
		t.Fatalf("INOUT_RESTARTED = %q, want reload", got)
	}
	if slices.ContainsFunc(ts.Get(id).Record.Env, func(kv string) bool { return strings.HasPrefix(kv, "INOUT_RESTARTED") }) {
		t.Fatalf("the stored record holds INOUT_RESTARTED: %v", ts.Get(id).Record.Env)
	}
	now := ts.Get(id)
	if now == nil || now.Record.Kind != "claude" || now.Gen != tab.Gen+1 {
		t.Fatalf("tab after the restart %+v", now)
	}
	eventually(t, 5*time.Second, "the old program to end", func() bool { return !isRunning(program) })
}

func TestReloadRestartsAShellInItsFolder(t *testing.T) {
	dir := setup(t)
	oldHolderBin(t)
	work := filepath.Join(dir, "work")
	os.MkdirAll(work, 0o700)
	ts := newTabs(t)
	tab, err := ts.New("shell", work, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	if got, err := ts.Reload(id); err != nil || got != Restarted {
		t.Fatalf("Reload = %q, %v", got, err)
	}
	now := ts.Get(id)
	if now.Record.Kind != "shell" || now.Record.Argv[0] != "/bin/sh" || now.Term.ProgramPID() == tab.Term.ProgramPID() {
		t.Fatalf("after the restart %+v", now.Record)
	}
	eventually(t, 5*time.Second, "a shell in the work folder", func() bool {
		_, name, cwd := now.Term.Info()
		return name == "sh" && cwd == realPath(t, work)
	})
}

func TestStaleFollowsTheBuilds(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	if _, err := ts.New("command", dir, "", []string{"sleep", "60"}); err != nil {
		t.Fatal(err)
	}
	oldHolderBin(t)
	if _, err := ts.New("command", dir, "", []string{"sleep", "60"}); err != nil {
		t.Fatal(err)
	}
	list := ts.List()
	same := listMessage(list, "dev").Tabs
	if same[0].Stale || same[0].OldHolder {
		t.Fatalf("a holder of the server's build: %+v", same[0])
	}
	if !same[1].Stale || !same[1].OldHolder {
		t.Fatalf("a holder with no build: %+v", same[1])
	}
	other := listMessage(list, "v2").Tabs
	if !other[0].Stale || other[0].OldHolder {
		t.Fatalf("a holder of another build: %+v", other[0])
	}
}

func TestReloadAllReportsTheSplit(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "one", "two")
	oldHolderBin(t)
	if _, err := ts.New("command", t.TempDir(), "three", []string{"sleep", "60"}); err != nil {
		t.Fatal(err)
	}
	c := pipeClient(t, srv)
	c.hello()
	c.send(protocol.Message{Type: protocol.TypeReloadAll})
	if m := c.next("how reload all went", isType(protocol.TypeInfo)); m.Text != "Reloaded 3 tabs (1 started their program again)" {
		t.Fatalf("reload all said %q", m.Text)
	}
	c.send(protocol.Message{Type: protocol.TypeReload, Tab: ids["one"]})
	if m := c.next("how the reload went", isType(protocol.TypeInfo)); m.Text != "Reloaded one - it kept running" {
		t.Fatalf("reload said %q", m.Text)
	}
	c.send(protocol.Message{Type: protocol.TypeReload, Tab: "nope"})
	c.next("reloading no tab fails", isType(protocol.TypeError))
}

// Reloading is only ever done after the user's y/n: nothing running in a tab
// can reload tabs over the socket without it (see yesfirst_test.go).
func TestReloadIsNoCallWithoutAYes(t *testing.T) {
	srv, _, ids, _ := callServer(t, "one")
	for _, op := range []string{"reload-tab", "reload-all"} {
		for _, caller := range []string{"", ids["one"]} {
			if _, e := opCall(t, srv, op, caller, map[string]string{"id": ids["one"]}); e == "" {
				t.Errorf("%s from %q worked", op, caller)
			}
		}
	}
}

func TestRestartRecordResumesTheSessionItRunsNow(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		rec  store.TabRecord
		want []string
		kind string
	}{
		{"a Claude tab after a /clear", store.TabRecord{Kind: "claude", ClaudeSession: "first", Cwd: dir,
			Argv: []string{"claude", "--session-id", "first", "--", "-a prompt"}, Claude: &claude.Session{ID: "now", PID: 42}},
			[]string{"claude", "--resume", "now"}, "claude"},
		{"a Claude tab with no hook heard yet", store.TabRecord{Kind: "claude", ClaudeSession: "first", Cwd: dir,
			Argv: []string{"claude", "--session-id", "first"}}, []string{"claude", "--resume", "first"}, "claude"},
		{"a shell running Claude", store.TabRecord{Kind: "shell", Cwd: dir, Argv: []string{"/bin/zsh", "-l"},
			Claude: &claude.Session{ID: "inner", PID: 42}}, []string{"claude", "--resume", "inner"}, "claude"},
		{"a shell", store.TabRecord{Kind: "shell", Cwd: dir, Argv: []string{"/bin/zsh", "-l"}},
			[]string{"/bin/zsh", "-l"}, "shell"},
		{"a command", store.TabRecord{Kind: "command", Cwd: dir, Argv: []string{"tail", "-f", "log"}},
			[]string{"tail", "-f", "log"}, "command"},
	}
	for _, c := range cases {
		got := restartRecord(c.rec)
		if !slices.Equal(got.Argv, c.want) || got.Kind != c.kind {
			t.Errorf("%s: %s %v, want %s %v", c.name, got.Kind, got.Argv, c.kind, c.want)
		}
		if got.Claude != nil && got.Claude.PID != 0 {
			t.Errorf("%s: the old Claude's pid stayed", c.name)
		}
	}
}

// waitScreen waits for the tab's screen to show text.
func waitScreen(t *testing.T, tab *Tab, text string) {
	t.Helper()
	eventually(t, 5*time.Second, text, func() bool { return screenHas(tab, text) })
}

func TestReloadAllRestartsManyOldClaudeTabs(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	oldHolderBin(t)
	ts := newTabs(t)
	// More Claude tabs than fit in the time a swap gets at claudeGap apart,
	// with room.
	const n = 13
	was := reloadWait
	t.Cleanup(func() { reloadWait = was })
	reloadWait = (n - 3) * claudeGap
	var tabIDs []string
	for i := range n {
		tab, err := ts.New("claude", dir, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		id := tab.Record.ID
		claudeArgs(t, dir, id)
		withSession(ts, id, "sess-"+strconv.Itoa(i))
		os.Remove(filepath.Join(dir, "args", id))
		tabIDs = append(tabIDs, id)
	}
	began := time.Now()
	split := ts.ReloadAll()
	if split.Restarted != n || split.Swapped != 0 || len(split.Failed) != 0 {
		t.Fatalf("split %+v after %v", split, time.Since(began))
	}
	if took := time.Since(began); took < time.Duration(n-1)*claudeGap {
		t.Fatalf("restarted in %v, want them claudeGap apart", took)
	}
	for i, id := range tabIDs {
		if args := claudeArgs(t, dir, id); args[0] != "--resume sess-"+strconv.Itoa(i) {
			t.Errorf("tab %d restarted as %q", i, args[0])
		}
		if ts.Get(id) == nil {
			t.Errorf("tab %d went", i)
		}
	}
}

func TestRestartWaitsForAProgramSlowToExit(t *testing.T) {
	dir := setup(t)
	oldHolderBin(t)
	t.Cleanup(func() { reloadWait, restartKillAfter = 15*time.Second, 5*time.Second })
	reloadWait, restartKillAfter = 200*time.Millisecond, 20*time.Second // the swap's limit no longer applies
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "slow", []string{"sh", "-c", "trap 'sleep 1.5; exit 0' HUP; echo ready; while :; do sleep 0.1; done"})
	if err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tab, "ready")
	program := tab.Term.ProgramPID()
	if got, err := ts.Reload(tab.Record.ID); err != nil || got != Restarted {
		t.Fatalf("Reload = %q, %v", got, err)
	}
	now := ts.Get(tab.Record.ID)
	if now == nil || now.Term.ProgramPID() == program || isRunning(program) {
		t.Fatalf("after the restart %+v, old program running %v", now, isRunning(program))
	}
	waitScreen(t, now, "ready")
}

func TestRestartKillsAProgramThatIgnoresTheHangup(t *testing.T) {
	dir := setup(t)
	oldHolderBin(t)
	t.Cleanup(func() { restartKillAfter = 5 * time.Second })
	restartKillAfter = time.Second
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "stubborn", []string{"sh", "-c", "trap '' HUP; echo ready; while :; do sleep 0.1; done"})
	if err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tab, "ready")
	program := tab.Term.ProgramPID()
	began := time.Now()
	if got, err := ts.Reload(tab.Record.ID); err != nil || got != Restarted {
		t.Fatalf("Reload = %q, %v", got, err)
	}
	// The test's holders kill a program 3 s after a hangup themselves; A's
	// oldest holders don't. Only the server's kill explains a restart
	// well before 3 s.
	if took := time.Since(began); took < time.Second || took > 2500*time.Millisecond {
		t.Fatalf("restarted after %v, want between the server's kill (1 s) and the holder's own (3 s)", took)
	}
	if isRunning(program) {
		t.Fatal("the old program is still running")
	}
	now := ts.Get(tab.Record.ID)
	if now == nil || now.Term.ProgramPID() == program {
		t.Fatalf("after the restart %+v", now)
	}
	waitScreen(t, now, "ready")
}

func TestClosingATabMidRestartClosesIt(t *testing.T) {
	dir := setup(t)
	oldHolderBin(t)
	t.Cleanup(func() { restartKillAfter = 5 * time.Second })
	restartKillAfter = 2 * time.Second
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sh", "-c", "trap 'sleep 0.5; exit 0' HUP; echo ready; while :; do sleep 0.1; done"})
	if err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tab, "ready")
	done := make(chan error, 1)
	go func() { _, err := ts.Reload(tab.Record.ID); done <- err }()
	time.Sleep(100 * time.Millisecond)
	ts.Close(tab.Record.ID)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Reload says it restarted a tab A closed")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Reload never returned")
	}
	eventually(t, 5*time.Second, "the tab to go", func() bool { return ts.Get(tab.Record.ID) == nil })
}

// A restart that comes while a reload is starting a tab's program again
// keeps the tab, running the new program, for the next server.
func TestDetachWhileReloadRestartsKeepsTab(t *testing.T) {
	dir := setup(t)
	// DetachAll leaves the holder running, so CloseAll can't stop it.
	t.Cleanup(func() { killHolders(dir) })
	oldHolderBin(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	old := tab.Term.ProgramPID()
	launched, release := make(chan struct{}, 1), make(chan struct{})
	var releaseOnce sync.Once
	letGo := func() { releaseOnce.Do(func() { close(release) }) }
	restartLaunched = func(string) { launched <- struct{}{}; <-release }
	t.Cleanup(func() { restartLaunched = nil })
	t.Cleanup(letGo) // runs first, so a held restart can't hold the cleanups
	go ts.Reload(id)
	select {
	case <-launched:
	case <-time.After(10 * time.Second):
		t.Fatal("the reload didn't start the program again")
	}
	detached := make(chan struct{})
	go func() { ts.DetachAll(); close(detached) }()
	eventually(t, 5*time.Second, "DetachAll to begin", ts.isClosed)
	letGo()
	select {
	case <-detached:
	case <-time.After(10 * time.Second):
		t.Fatal("DetachAll never returned")
	}
	recs := saved(t)
	if got := savedIDs(recs); !slices.Equal(got, []string{id}) {
		t.Fatalf("saved %v, want the tab being restarted (%s)", got, id)
	}
	if !holderRunning(id) {
		t.Fatal("the restarted program was ended")
	}
	next := newTabs(t)
	Start(next, recs)
	back := next.Get(id)
	if back == nil {
		t.Fatalf("the next server didn't bring it back: %v", ids(next.List()))
	}
	if pid := back.Term.ProgramPID(); pid == old || !isRunning(pid) {
		t.Fatalf("brought back with program %d (old %d), running %v; want the new one", pid, old, isRunning(pid))
	}
}

func TestStartSweepsStateFilesNoBuildTookUp(t *testing.T) {
	setup(t)
	dir := filepath.Dir(paths.HolderLog("x"))
	os.MkdirAll(dir, 0o700)
	old, fresh := filepath.Join(dir, "carried-1.json"), filepath.Join(dir, "carried-2.json")
	os.WriteFile(old, []byte("{}"), 0o600)
	os.WriteFile(fresh, []byte("{}"), 0o600)
	hourAgo := time.Now().Add(-time.Hour)
	os.Chtimes(old, hourAgo, hourAgo)
	pruneHolderFiles(map[string]bool{})
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("an hour-old state file is still there: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("a state file a swap may be about to read went: %v", err)
	}
}

// stubbornTab is an old-holder tab whose program ignores SIGHUP.
func stubbornTab(t *testing.T, ts *Tabs, dir string) *Tab {
	t.Helper()
	tab, err := ts.New("command", dir, "stubborn", []string{"sh", "-c", "trap '' HUP; echo ready; while :; do sleep 0.1; done"})
	if err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tab, "ready")
	return tab
}

func TestHoldingATabAsideEndsItsRestart(t *testing.T) {
	dir := setup(t)
	oldHolderBin(t)
	t.Cleanup(func() { restartKillAfter = 5 * time.Second })
	restartKillAfter = time.Second
	ts := newTabs(t)
	tab := stubbornTab(t, ts, dir)
	program := tab.Term.ProgramPID()
	done := make(chan error, 1)
	go func() { _, err := ts.Reload(tab.Record.ID); done <- err }()
	eventually(t, 2*time.Second, "the restart to begin", func() bool {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		e := ts.tabs[tab.Record.ID]
		return e != nil && e.restart != nil
	})
	ts.holdAside(tab.Record.ID, errors.New("a holder that stopped answering"))
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Reload says a held-aside tab restarted")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Reload still waits on a tab held aside")
	}
	time.Sleep(1500 * time.Millisecond) // past the server's kill, before the holder's own 3 s
	if !isRunning(program) {
		t.Fatal("the kill timer still fired for a restart that was given up")
	}
}

func TestClosingATabWaitingForItsTurnKeepsItClosed(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	oldHolderBin(t)
	ts := newTabs(t)
	tab, err := ts.New("claude", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	claudeArgs(t, dir, id)
	os.Remove(filepath.Join(dir, "args", id))
	program := tab.Term.ProgramPID()
	// Another Claude started a moment ago: this one waits claudeGap for its turn.
	ts.claudeMu.Lock()
	ts.lastClaude = time.Now().Add(time.Second)
	ts.claudeMu.Unlock()
	done := make(chan error, 1)
	go func() { _, err := ts.Reload(id); done <- err }()
	eventually(t, 3*time.Second, "the old program to end", func() bool { return !isRunning(program) })
	time.Sleep(300 * time.Millisecond) // the server has seen the exit and is waiting its turn
	ts.Close(id)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Reload says it restarted a tab A closed")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Reload never returned")
	}
	eventually(t, 5*time.Second, "the tab to go", func() bool { return ts.Get(id) == nil })
	time.Sleep(500 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "args", id)); err == nil {
		t.Fatal("claude was started again for a tab A closed")
	}
}

func TestKillOnlyTouchesTheTabsOwnProgram(t *testing.T) {
	if killableProgram(0, os.Getpid()) || killableProgram(1, os.Getpid()) {
		t.Fatal("pid 0 or 1 is never killed")
	}
	leader := exec.Command("sleep", "30")
	leader.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	follower := exec.Command("sleep", "30") // in this test's group, not its own
	for _, c := range []*exec.Cmd{leader, follower} {
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	}
	if !killableProgram(leader.Process.Pid, os.Getpid()) {
		t.Fatal("a group leader whose parent is its holder is the tab's program")
	}
	if killableProgram(leader.Process.Pid, os.Getpid()+100000) {
		t.Fatal("a process whose parent isn't the holder was taken as the program")
	}
	if killableProgram(follower.Process.Pid, os.Getpid()) {
		t.Fatal("a process that doesn't lead its group was taken as the program")
	}
}

// restartRecord runs with ts.mu held, so it never reads a role (which can
// mean asking claude for its plugins): the role's flags go on at launch.
func TestRestartRecordLeavesTheRoleForLaunch(t *testing.T) {
	dir := setup(t)
	role, _ := builderRole(t, dir)
	roles.InstalledPlugins = func() []string { t.Error("restartRecord read a role"); return nil }
	rec := restartRecord(store.TabRecord{Kind: "claude", Role: "builder", ClaudeSession: "first", Cwd: dir,
		Argv: []string{"claude", "--agent", "builder"}, Claude: &claude.Session{ID: "now", PID: 42}})
	if !slices.Equal(rec.Argv, []string{"claude", "--resume", "now"}) {
		t.Fatalf("argv %q", rec.Argv)
	}
	roles.InstalledPlugins = func() []string { return nil }
	if got := withRole(rec).Argv; !slices.Equal(got, roleArgv(t, role, "now")) {
		t.Fatalf("withRole argv %q, want %q", got, roleArgv(t, role, "now"))
	}
	plain := restartRecord(store.TabRecord{Kind: "claude", ClaudeSession: "s", Cwd: dir})
	if got := withRole(plain).Argv; !slices.Equal(got, []string{"claude", "--resume", "s"}) {
		t.Fatalf("a tab with no role: %q", got)
	}
}

// A reload that restarts a role's Claude starts it as the role again.
func TestReloadRestartsARoleTabAsItsRole(t *testing.T) {
	dir := setup(t)
	role, argvFile := builderRole(t, dir)
	oldHolderBin(t)
	ts := newTabs(t)
	tab, err := ts.New("claude", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	fakeClaudeArgv(t, argvFile)
	ts.update(id, func(r *store.TabRecord) bool { r.Role = "builder"; return true })
	withSession(ts, id, "sess-now")
	os.Remove(argvFile)
	if got, err := ts.Reload(id); err != nil || got != Restarted {
		t.Fatalf("Reload = %q, %v; want restarted", got, err)
	}
	if got, want := fakeClaudeArgv(t, argvFile), roleArgv(t, role, "sess-now")[1:]; !slices.Equal(got, want) {
		t.Fatalf("claude got %q\nwant %q", got, want)
	}
	if r := ts.Get(id).Record; !slices.Equal(r.Argv, roleArgv(t, role, "sess-now")) {
		t.Fatalf("saved argv %q", r.Argv)
	}
}

// A Claude tab a plugin opened with claude options resumes with them after
// a reload, without its first prompt.
func TestReloadedAskKeepsItsClaudeOptions(t *testing.T) {
	dir := setup(t)
	exactClaude(t, dir)
	oldHolderBin(t)
	ts := newTabs(t)
	opts := []string{"--append-system-prompt=Answer briefly.", "--add-dir", "/tmp", "--model", "opus"}
	tab, err := ts.OpenFor("notes", "", Opening{Kind: "claude", Cwd: dir, Prompt: "first question", ClaudeArgs: opts})
	if err != nil {
		t.Fatal(err)
	}
	id, session := tab.Record.ID, tab.Record.ClaudeSession
	pluginClaudeArgs(t, dir, id)
	os.Remove(filepath.Join(dir, "args-"+id))
	if got, err := ts.Reload(id); err != nil || got != Restarted {
		t.Fatalf("Reload = %q, %v; want restarted", got, err)
	}
	if got, want := pluginClaudeArgs(t, dir, id), append([]string{"--resume", session}, opts...); !slices.Equal(got, want) {
		t.Fatalf("reloaded with %q, want %q", got, want)
	}
	if got := restartRecord(ts.Get(id).Record); !slices.Equal(got.Argv, append([]string{"claude", "--resume", session}, opts...)) {
		t.Fatalf("restartRecord %q", got.Argv)
	}
}
