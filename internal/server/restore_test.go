package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/testprocs"
)

// fakeClaude puts a claude on PATH that writes its arguments and folder to
// <dir>/args/<tab id>, then waits.
func fakeClaude(t *testing.T, dir string) {
	t.Helper()
	bin := filepath.Join(dir, "bin")
	argsDir := filepath.Join(dir, "args")
	for _, d := range []string{bin, argsDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	script := "#!/bin/sh\necho \"${INOUT_RESTARTED-unset}\" > \"$CLAUDE_ARGS_DIR/$INOUT_TAB_ID.restarted\"\n" +
		"{ echo \"$@\"; pwd -P; } > \"$CLAUDE_ARGS_DIR/$INOUT_TAB_ID.tmp\"\n" +
		"mv \"$CLAUDE_ARGS_DIR/$INOUT_TAB_ID.tmp\" \"$CLAUDE_ARGS_DIR/$INOUT_TAB_ID\"\nexec sleep 60\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("CLAUDE_ARGS_DIR", argsDir)
}

// claudeArgs returns the fake claude's arguments and folder for tab id.
func claudeArgs(t *testing.T, dir, id string) []string {
	t.Helper()
	p := filepath.Join(dir, "args", id)
	eventually(t, 5*time.Second, "claude to start", func() bool { _, err := os.Stat(p); return err == nil })
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// claudeRestarted is what INOUT_RESTARTED held for the fake claude of tab id
// ("unset" when it wasn't set). Read it after claudeArgs has returned.
func claudeRestarted(t *testing.T, dir, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "args", id+".restarted"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestStartReattachesLiveHolder(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	tab, err := first.New("command", dir, "", []string{"sh", "-c", "echo before-restart; exec sleep 60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "the program's output", func() bool { return screenHas(tab, "before-restart") })
	pid, _, _ := tab.Term.Info()
	first.DetachAll()

	recs := saved(t)
	if len(recs) != 1 || recs[0].ID != id {
		t.Fatalf("saved %+v", recs)
	}
	second := newTabs(t)
	Start(second, recs)
	again := second.Get(id)
	if again == nil {
		t.Fatal("tab not reattached")
	}
	if p, _, _ := again.Term.Info(); p != pid {
		t.Fatalf("pid %d, was %d: the program was restarted", p, pid)
	}
	eventually(t, 5*time.Second, "the earlier output", func() bool { return screenHas(again, "before-restart") })
}

// A program asks what its terminal is as it starts, and is answered. A server
// that takes the tab over sees the question again, and leaves it alone.
func TestStartDoesNotAnswerOldQuestions(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	file := filepath.Join(dir, "received")
	tab, err := first.New("command", dir, "", []string{"sh", "-c", `stty raw -echo; printf '\033[cready'; exec cat >'` + file + `'`})
	if err != nil {
		t.Fatal(err)
	}
	received := func() string {
		b, _ := os.ReadFile(file)
		return string(b)
	}
	const answer = "\x1b[?62;1;6;22c"
	eventually(t, 5*time.Second, "the answer", func() bool { return received() == answer })
	first.DetachAll()

	second := newTabs(t)
	Start(second, saved(t))
	again := second.Get(tab.Record.ID)
	if again == nil {
		t.Fatal("tab not reattached")
	}
	eventually(t, 5*time.Second, "the earlier output", func() bool { return screenHas(again, "ready") })
	again.Term.Paste("typed")
	eventually(t, 5*time.Second, "what was typed", func() bool { return strings.HasSuffix(received(), "typed") })
	if got := received(); got != answer+"typed" {
		t.Errorf("the program was sent %q, want one answer and what was typed", got)
	}
}

func TestStartDropsExitedRecord(t *testing.T) {
	setup(t)
	exit := paths.HolderExit("gone1")
	if err := os.MkdirAll(filepath.Dir(exit), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exit, []byte(`{"code":0}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	recs := []store.TabRecord{{ID: "gone1", Kind: "shell", Argv: []string{"/bin/sh", "-l"}}}
	if err := store.Save(paths.Tabs(), recs); err != nil {
		t.Fatal(err)
	}
	stray := paths.HolderLog("stray1")
	if err := os.WriteFile(stray, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ts := newTabs(t)
	Start(ts, recs)
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Fatalf("log of an unknown tab still there: %v", err)
	}
	if len(ts.List()) != 0 {
		t.Fatalf("listed %v", ids(ts.List()))
	}
	if _, err := os.Stat(exit); !os.IsNotExist(err) {
		t.Fatalf("exit file still there: %v", err)
	}
	savedSoon(t, "the record dropped", func(r []store.TabRecord) bool { return len(r) == 0 })
}

func TestStartRestoresAfterMacRestart(t *testing.T) {
	realClaudeGap(t)
	dir := setup(t)
	fakeClaude(t, dir)
	home := filepath.Join(dir, "home")
	work := filepath.Join(dir, "work")
	for _, d := range []string{home, work} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	recs := []store.TabRecord{
		{ID: "c1", Kind: "claude", ClaudeSession: "sess-1", Cwd: filepath.Join(dir, "deleted"),
			Argv: []string{"claude", "--session-id", "sess-1"}, Order: 0},
		{ID: "k1", Kind: "command", Cwd: work, Argv: []string{"sleep", "60"}, Name: "logs", Renamed: true, Order: 1},
		{ID: "c2", Kind: "claude", ClaudeSession: "sess-2", Cwd: work,
			Argv: []string{"claude", "--session-id", "sess-2"}, Order: 2},
		// Opened as a command running an earlier Claude session, with a first prompt.
		{ID: "c3", Kind: "command", Cwd: work, Name: "AB-616 · triage", Renamed: true,
			Argv: []string{"claude", "--resume", "sess-3", "resume"}, Order: 3},
	}
	ts := newTabs(t)
	transcripts(t, ts, "sess-1", "sess-2", "sess-3")
	began := time.Now()
	Start(ts, recs)
	if took := time.Since(began); took < 3000*time.Millisecond {
		t.Fatalf("three Claude tabs restored in %v, want 1.5 s apart", took)
	}
	if got := ids(ts.List()); !reflect.DeepEqual(got, []string{"c1", "k1", "c2", "c3"}) {
		t.Fatalf("restored %v", got)
	}

	c1 := claudeArgs(t, dir, "c1")
	if c1[0] != "--resume sess-1" || c1[1] != realPath(t, home) {
		t.Fatalf("c1 ran %q in %q", c1[0], c1[1])
	}
	c2 := claudeArgs(t, dir, "c2")
	if c2[0] != "--resume sess-2" || c2[1] != realPath(t, work) {
		t.Fatalf("c2 ran %q in %q", c2[0], c2[1])
	}
	c3 := claudeArgs(t, dir, "c3")
	if c3[0] != "--resume sess-3 --name=AB-616 · triage" || c3[1] != realPath(t, work) {
		t.Fatalf("c3 ran %q in %q", c3[0], c3[1])
	}
	if r := ts.Get("c3").Record; r.Kind != "claude" || r.ClaudeSession != "sess-3" || r.Name != "AB-616 · triage" {
		t.Fatalf("c3 record %+v", r)
	}
	// Once the program's folder is read back from the kernel the record holds
	// it with symlinks resolved (/private/tmp for /tmp), so compare those.
	if got := ts.Get("c1").Record.Cwd; realPath(t, got) != realPath(t, home) {
		t.Fatalf("c1 cwd %q", got)
	}

	k1 := ts.Get("k1")
	if k1.Record.Kind != "shell" || !reflect.DeepEqual(k1.Record.Argv, []string{"/bin/sh", "-l"}) ||
		k1.Record.Name != "logs" {
		t.Fatalf("k1 record %+v", k1.Record)
	}
	eventually(t, 5*time.Second, "a shell in the work folder", func() bool {
		_, name, cwd := k1.Term.Info()
		return name == "sh" && cwd == realPath(t, work)
	})
	savedSoon(t, "the restored records", func(r []store.TabRecord) bool {
		return len(r) == 4 && r[1].Kind == "shell" && r[0].Argv[1] == "--resume" && r[3].Kind == "claude"
	})
}

// fakeHolder listens on tab id's socket and greets every connection with a
// protocol version no build knows.
func fakeHolder(t *testing.T, id string) {
	t.Helper()
	socket := paths.HolderSocket(id)
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	hello, _ := json.Marshal(holder.HelloInfo{Version: 99, PID: 1})
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			holder.WriteFrame(nc, holder.Hello, hello)
			go func() { time.Sleep(time.Second); nc.Close() }()
		}
	}()
}

func TestUnreachableHolderIsHeldAside(t *testing.T) {
	dir := setup(t)
	held := store.TabRecord{ID: "v99", Kind: "claude", ClaudeSession: "sess-9", Cwd: dir, Name: "kept",
		Argv: []string{"claude", "--session-id", "sess-9"}, Order: 4,
		Modes: store.Modes{Kitty: []int{1}, Mouse: []int{}}}
	fakeHolder(t, held.ID)
	ts := newTabs(t)
	began := time.Now()
	Start(ts, []store.TabRecord{held})
	if took := time.Since(began); took > time.Second {
		t.Fatalf("Start took %v: it waited for a restore that could only fail", took)
	}
	if ts.Get(held.ID) != nil {
		t.Fatal("a tab it can't speak to is listed")
	}
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	if tab.Record.Order <= held.Order {
		t.Fatalf("new tab's Order %d collides with the held-aside one's %d", tab.Record.Order, held.Order)
	}
	savedSoon(t, "the held-aside record kept as it was", func(r []store.TabRecord) bool {
		// Start gave it an emoji, as it does any listed tab without one.
		if len(r) != 2 || r[0].Emoji == "" {
			return false
		}
		want := held
		want.Emoji = r[0].Emoji
		return reflect.DeepEqual(r[0], want)
	})
}

// threeClaudes is three saved Claude tabs, which Start restores claudeGap apart.
func threeClaudes(dir string) []store.TabRecord {
	var recs []store.TabRecord
	for i, id := range []string{"c1", "c2", "c3"} {
		recs = append(recs, store.TabRecord{ID: id, Kind: "claude", ClaudeSession: "sess-" + id, Cwd: dir,
			Argv: []string{"claude", "--session-id", "sess-" + id}, Order: i})
	}
	return recs
}

func savedIDs(r []store.TabRecord) []string {
	var out []string
	for _, rec := range r {
		out = append(out, rec.ID)
	}
	return out
}

func TestSaveDuringStartKeepsEveryRecord(t *testing.T) {
	realClaudeGap(t)
	dir := setup(t)
	fakeClaude(t, dir)
	recs := threeClaudes(dir)
	ts := newTabs(t)
	finished := make(chan struct{})
	go func() { Start(ts, recs); close(finished) }()
	eventually(t, 5*time.Second, "the first tab", func() bool { return ts.Get("c1") != nil })
	ts.Rename("c1", "first") // saves while Start waits to start the next Claude tab
	savedSoon(t, "every record with the rename", func(r []store.TabRecord) bool {
		return reflect.DeepEqual(savedIDs(r), []string{"c1", "c2", "c3"}) && r[0].Name == "first"
	})
	select {
	case <-finished:
		t.Fatal("Start had already finished, so this didn't test a save during it")
	default:
	}
	<-finished
}

func TestDetachAllDuringStartKeepsEveryRecord(t *testing.T) {
	realClaudeGap(t)
	dir := setup(t)
	fakeClaude(t, dir)
	recs := threeClaudes(dir)
	ts := newTabs(t)
	finished := make(chan struct{})
	go func() { Start(ts, recs); close(finished) }()
	eventually(t, 5*time.Second, "the first tab", func() bool { return ts.Get("c1") != nil })
	ts.DetachAll()
	<-finished
	if got := savedIDs(saved(t)); !reflect.DeepEqual(got, []string{"c1", "c2", "c3"}) {
		t.Fatalf("saved %v", got)
	}
	if ts.Get("c3") != nil {
		t.Fatal("Start kept adding tabs after DetachAll")
	}
	// The next server picks up where this one left off.
	claudeGap = shortGap
	next := newTabs(t)
	Start(next, saved(t))
	if got := ids(next.List()); !reflect.DeepEqual(got, []string{"c1", "c2", "c3"}) {
		t.Fatalf("next server has %v", got)
	}
}

// A shell tab whose Claude stopped without being ended comes back as that
// Claude resumed, in its folder.
func TestStartResumesStoppedClaude(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	work := filepath.Join(dir, "work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	recs := []store.TabRecord{{ID: "r1", Kind: "shell", Cwd: work, Argv: []string{"/bin/sh", "-l"}, Resume: "sess-r"}}
	ts := newTabs(t)
	transcripts(t, ts, "sess-r")
	Start(ts, recs)
	got := claudeArgs(t, dir, "r1")
	if got[0] != "--resume sess-r" || got[1] != realPath(t, work) {
		t.Fatalf("ran %q in %q", got[0], got[1])
	}
	r := ts.Get("r1").Record
	if r.Kind != "claude" || r.ClaudeSession != "sess-r" || r.Resume != "" {
		t.Fatalf("record %+v", r)
	}
}

// A Claude tab brought back after its program was lost keeps what its Claude
// was about (its last prompt, its look line) once the resumed Claude's first
// hook comes, but not what the old process was doing, nor its prompt lines
// (numbered against a terminal that has gone).
func TestRelaunchedClaudeKeepsWhatItWasAbout(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	old := &claude.Session{ID: "sess-k", PID: 999999, State: claude.NeedsYou, NeedsYou: "Allow?",
		LastPrompt: "fix the build", Look: "waiting on the deploy key", Prompts: []int{3, 40}}
	recs := []store.TabRecord{{ID: "k1", Kind: "claude", ClaudeSession: "sess-k", Cwd: dir,
		Argv: []string{"claude", "--session-id", "sess-k"}, Claude: old}}
	ts := newTabs(t)
	transcripts(t, ts, "sess-k")
	Start(ts, recs)
	claudeArgs(t, dir, "k1")
	tab := ts.Get("k1")
	if c := tab.Record.Claude; c == nil || c.PID != 0 || c.State != "" || c.NeedsYou != "" || c.LastPrompt != "fix the build" {
		t.Fatalf("restored claude %+v", c)
	}
	pid := tab.Term.ProgramPID()
	if !ts.Hook("k1", pid, claude.Event{Name: "SessionStart", SessionID: "sess-k", Cwd: dir}) {
		t.Fatal("the resumed Claude's SessionStart wasn't taken")
	}
	c := ts.Get("k1").Record.Claude
	if c.PID != pid || c.LastPrompt != "fix the build" || c.Look != "waiting on the deploy key" ||
		c.Prompts != nil || c.State != "" {
		t.Fatalf("after the first hook %+v", c)
	}
}

// TestPanelSurvivesRestart is Review Focus 4 for the tabs: a panel whose
// holder still runs comes back with its PanelOf and the same program; one
// whose holder has gone is dropped and nothing is started for it.
func TestPanelSurvivesRestart(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	live, err := first.OpenPanel("fake/live", dir, []string{"sleep", "60"}, []string{"INOUT_PANEL_ID=live"}, "Live")
	if err != nil {
		t.Fatal(err)
	}
	pid, _, _ := live.Term.Info()
	first.DetachAll()
	recs := saved(t)
	if len(recs) != 1 || recs[0].PanelOf != "fake/live" || !slices.Contains(recs[0].Env, "INOUT_PANEL_ID=live") {
		t.Fatalf("saved %+v", recs)
	}
	// A second panel whose holder went with no exit file (the Mac restarted).
	gone := store.TabRecord{ID: "gonepanel", Kind: "panel", Cwd: dir, Argv: []string{"sleep", "60"}, PanelOf: "fake/gone", Renamed: true, Name: "Gone"}
	recs = append(recs, gone)

	second := newTabs(t)
	Start(second, recs)
	back := second.Get(live.Record.ID)
	if back == nil || back.Record.PanelOf != "fake/live" || back.Record.Emoji != "" {
		t.Fatalf("after Start: %+v", back)
	}
	if p, _, _ := back.Term.Info(); p != pid {
		t.Fatalf("pid %d, was %d: the panel was started again", p, pid)
	}
	if second.Get(gone.ID) != nil || holderRunning(gone.ID) {
		t.Fatal("the panel whose holder had gone was started again")
	}
	savedSoon(t, "the gone panel dropped", func(r []store.TabRecord) bool { return len(r) == 1 && r[0].ID == live.Record.ID })
}

// A tab brought back when the server starts again is told so; a brand new
// tab isn't, and neither stored record holds the variable.
func TestReopenedClaudeIsToldItWasReopened(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	transcripts(t, ts, "sess-r")
	Start(ts, []store.TabRecord{{ID: "r1", Kind: "claude", ClaudeSession: "sess-r", Cwd: dir,
		Argv: []string{"claude", "--session-id", "sess-r"}}})
	claudeArgs(t, dir, "r1")
	if got := claudeRestarted(t, dir, "r1"); got != "reopen" {
		t.Fatalf("INOUT_RESTARTED = %q, want reopen", got)
	}
	fresh, err := ts.New("claude", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	claudeArgs(t, dir, fresh.Record.ID)
	if got := claudeRestarted(t, dir, fresh.Record.ID); got != "unset" {
		t.Fatalf("a new tab had INOUT_RESTARTED = %q", got)
	}
	for _, id := range []string{"r1", fresh.Record.ID} {
		if slices.ContainsFunc(ts.Get(id).Record.Env, func(kv string) bool { return strings.HasPrefix(kv, "INOUT_RESTARTED") }) {
			t.Fatalf("tab %s's record holds INOUT_RESTARTED: %v", id, ts.Get(id).Record.Env)
		}
	}
}

// A server started from inside a session InOut reopened has that session's
// mark in its own environment, and doesn't pass it on to the tabs it starts.
func TestAServerDropsTheRestartedMarkItWasStartedWith(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	t.Setenv("INOUT_RESTARTED", "reopen")
	if err := store.Save(paths.Tabs(), []store.TabRecord{{ID: "gone", Kind: "claude", ClaudeSession: "sess-gone", Cwd: dir,
		Argv: []string{"claude", "--session-id", "sess-gone"}}}); err != nil {
		t.Fatal(err)
	}
	runServer(t, dir)
	claudeArgs(t, dir, "gone")
	if got := claudeRestarted(t, dir, "gone"); got != "unset" {
		t.Fatalf("a fresh claude was told it was restarted: %q", got)
	}
}

func TestLaunchArgvNamesAClaudeTabOnlyWhenItWasNamed(t *testing.T) {
	cases := []struct {
		name string
		rec  store.TabRecord
		want []string
	}{
		{"new session, named", store.TabRecord{Kind: "claude", Name: "Decisions plugin", Renamed: true,
			Argv: []string{"claude", "--session-id", "s1"}},
			[]string{"claude", "--session-id", "s1", "--name=Decisions plugin"}},
		{"default name", store.TabRecord{Kind: "claude", Name: "claude",
			Argv: []string{"claude", "--session-id", "s1"}},
			[]string{"claude", "--session-id", "s1"}},
		{"resume after a rename", store.TabRecord{Kind: "claude", Name: "Renamed", Renamed: true,
			Argv: []string{"claude", "--resume", "s2"}},
			[]string{"claude", "--resume", "s2", "--name=Renamed"}},
		{"prompt stays last", store.TabRecord{Kind: "claude", Name: "Named", Renamed: true,
			Argv: []string{"claude", "--session-id", "s3", "--", "-n is my prompt"}},
			[]string{"claude", "--session-id", "s3", "--name=Named", "--", "-n is my prompt"}},
		{"a command that names the session itself", store.TabRecord{Kind: "claude", Name: "Named", Renamed: true,
			Argv: []string{"claude", "--resume", "s4", "--name", "mine"}},
			[]string{"claude", "--resume", "s4", "--name", "mine"}},
		{"a shell", store.TabRecord{Kind: "shell", Name: "Named", Renamed: true, Argv: []string{"/bin/sh", "-l"}},
			[]string{"/bin/sh", "-l"}},
		{"another command", store.TabRecord{Kind: "command", Name: "Named", Renamed: true, Argv: []string{"tail", "-f", "x"}},
			[]string{"tail", "-f", "x"}},
	}
	for _, c := range cases {
		before := slices.Clone(c.rec.Argv)
		if got := launchArgv(c.rec); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if !slices.Equal(c.rec.Argv, before) {
			t.Errorf("%s: the saved Argv changed to %q", c.name, c.rec.Argv)
		}
	}
}

// A new Claude tab with a label starts with -n, and the label stays out of
// its saved Argv; one with no label starts without.
func TestNewClaudeTabLaunchesWithItsLabel(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	named, err := ts.New("claude", dir, "Decisions plugin", nil)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := ts.New("claude", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := claudeArgs(t, dir, named.Record.ID)[0]; got != "--session-id "+named.Record.ClaudeSession+" --name=Decisions plugin" {
		t.Fatalf("named tab ran with %q", got)
	}
	if got := claudeArgs(t, dir, plain.Record.ID)[0]; got != "--session-id "+plain.Record.ClaudeSession {
		t.Fatalf("unnamed tab ran with %q", got)
	}
	if slices.ContainsFunc(named.Record.Argv, func(a string) bool { return strings.HasPrefix(a, "--name") }) {
		t.Fatalf("saved Argv %q holds the name", named.Record.Argv)
	}
}

// Restoring a tab after it was renamed resumes with the new name, and the
// positions asClaude and restore read in Argv are untouched.
func TestRestoredClaudeResumesWithItsCurrentName(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	recs := []store.TabRecord{
		{ID: "n1", Kind: "claude", ClaudeSession: "sess-n1", Cwd: dir, Name: "New name", Renamed: true,
			Argv: []string{"claude", "--session-id", "sess-n1"}},
		{ID: "n2", Kind: "claude", ClaudeSession: "sess-n2", Cwd: dir, Name: "claude",
			Argv: []string{"claude", "--session-id", "sess-n2"}},
	}
	ts := newTabs(t)
	transcripts(t, ts, "sess-n1", "sess-n2")
	Start(ts, recs)
	if got := claudeArgs(t, dir, "n1")[0]; got != "--resume sess-n1 --name=New name" {
		t.Fatalf("renamed tab ran with %q", got)
	}
	if got := claudeArgs(t, dir, "n2")[0]; got != "--resume sess-n2" {
		t.Fatalf("default-named tab ran with %q", got)
	}
	if r := ts.Get("n1").Record; r.Argv[1] != "--resume" || r.Argv[2] != "sess-n1" || len(r.Argv) != 3 {
		t.Fatalf("saved Argv %q", r.Argv)
	}
}

// builderRole saves a builder role in the roles folder, has InstalledPlugins
// give a fixed list for the test, and puts the fake claude first on PATH,
// writing its arguments to the file returned.
func builderRole(t *testing.T, dir string) (roles.Role, string) {
	t.Helper()
	old := roles.InstalledPlugins
	roles.InstalledPlugins = func() []string { return []string{"postman@claude-plugins-official", "decisions@claude-decisions"} }
	t.Cleanup(func() { roles.InstalledPlugins = old })
	r, err := roles.Write(paths.Roles(), "builder",
		"---\nname: builder\ndescription: Builds.\ntools: Read, Edit, Bash\ninout:\n  mcp: [inout]\n  plugins: [decisions]\n---\nYou build.\n")
	if err != nil {
		t.Fatal(err)
	}
	bin, err := testprocs.FakeClaude(filepath.Join(dir, "fakebin"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	argvFile := filepath.Join(dir, "claude-argv")
	t.Setenv(testprocs.FakeClaudeArgvEnv, argvFile)
	return r, argvFile
}

// fakeClaudeArgv waits for the fake claude to write its arguments.
func fakeClaudeArgv(t *testing.T, file string) []string {
	t.Helper()
	var got []string
	eventually(t, 5*time.Second, "the fake claude's arguments", func() bool {
		var ok bool
		got, ok = testprocs.ReadFakeClaudeArgv(file)
		return ok
	})
	return got
}

// A Claude tab started as a role is resumed as that role: Claude Code keeps
// none of the role's flags across --resume.
func TestRestoreRepassesRole(t *testing.T) {
	dir := setup(t)
	role, argvFile := builderRole(t, dir)
	ts := newTabs(t)
	transcripts(t, ts, "sess-b")
	Start(ts, []store.TabRecord{{ID: "b1", Kind: "claude", Role: "builder", ClaudeSession: "sess-b", Cwd: dir,
		Argv: []string{"claude", "--session-id", "sess-b"}}})
	got := fakeClaudeArgv(t, argvFile)
	want := roleArgv(t, role, "sess-b")[1:]
	if !slices.Equal(got, want) {
		t.Fatalf("claude got %q\nwant %q", got, want)
	}
	if r := ts.Get("b1").Record; r.Role != "builder" || !slices.Equal(r.Argv, roleArgv(t, role, "sess-b")) {
		t.Fatalf("record %+v", r)
	}
}

// A role tab with no session yet starts a new one as the role.
func TestRestoreStartsANewSessionAsTheRole(t *testing.T) {
	dir := setup(t)
	role, _ := builderRole(t, dir)
	rec, _ := newTabs(t).restored(store.TabRecord{ID: "b2", Kind: "claude", Role: "builder", Cwd: dir})
	want := append(roleArgv(t, role, ""), "--session-id", rec.ClaudeSession)
	if rec.ClaudeSession == "" || !slices.Equal(rec.Argv, want) {
		t.Fatalf("argv %q, want %q", rec.Argv, want)
	}
}

// A role whose file has gone resumes as plain Claude rather than not at all.
func TestRestoreWithoutTheRoleFileResumesPlainClaude(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	transcripts(t, ts, "sess-g")
	rec, fresh := ts.restored(store.TabRecord{ID: "b3", Kind: "claude", Role: "gone", ClaudeSession: "sess-g", Cwd: dir})
	if fresh {
		t.Fatal("started fresh, want a resume")
	}
	if !slices.Equal(rec.Argv, []string{"claude", "--resume", "sess-g"}) || rec.Role != "gone" {
		t.Fatalf("record %+v", rec)
	}
}

// lostAndLive is a tab whose program still runs (its holder answers) and
// what Start is given for it, followed by two bar tabs and a float on the
// second whose holders went with no exit file, as after a Mac restart.
func lostAndLive(t *testing.T, dir string) (live *Tab, pid int, recs []store.TabRecord) {
	t.Helper()
	first := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: true})
	t.Cleanup(first.CloseAll)
	tab, err := first.New("command", dir, "", []string{"sh", "-c", "echo still-here; exec sleep 60"})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "the program's output", func() bool { return screenHas(tab, "still-here") })
	pid, _, _ = tab.Term.Info()
	first.DetachAll()
	recs = saved(t)
	if len(recs) != 1 {
		t.Fatalf("saved %+v", recs)
	}
	recs[0].Order = 0
	pins := []store.Pin{{ID: "0123456789abcdef", Text: "kept text"}}
	recs = append(recs,
		store.TabRecord{ID: "lost1", Kind: "shell", Cwd: dir, Name: "notes", Renamed: true,
			Argv: []string{"/bin/sh", "-l"}, Pins: pins, Order: 1},
		store.TabRecord{ID: "lost2", Kind: "claude", ClaudeSession: "sess-2", Cwd: dir,
			Argv: []string{"claude", "--session-id", "sess-2"}, Order: 2},
		store.TabRecord{ID: "float2", Kind: "shell", Cwd: dir, FloatOf: "lost2",
			Argv: []string{"/bin/sh", "-l"}, Order: 3},
	)
	return tab, pid, recs
}

func TestReopenTabsOffKeepsLostTabsInHistory(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	live, livePID, recs := lostAndLive(t, dir)
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: false})
	t.Cleanup(ts.CloseAll)
	told := 0
	ts.onClosedTabs(func() { told++ })
	Start(ts, recs)

	again := ts.Get(live.Record.ID)
	if again == nil {
		t.Fatal("the tab whose program still runs wasn't reattached")
	}
	if p, _, _ := again.Term.Info(); p != livePID {
		t.Fatalf("pid %d, was %d: a running program was replaced", p, livePID)
	}
	if got := ids(ts.List()); !reflect.DeepEqual(got, []string{live.Record.ID}) {
		t.Fatalf("listed %v, want only the running tab", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "args", "lost2")); err == nil {
		t.Fatal("the lost Claude tab was started again")
	}

	closed := ts.ClosedTabs()
	if got := closedIDs(ts); !reflect.DeepEqual(got, []string{"lost1", "lost2"}) {
		t.Fatalf("tab history %v, want the top lost tab newest and no float", got)
	}
	if closed[0].After != live.Record.ID || closed[1].After != "lost1" {
		t.Fatalf("after %q and %q", closed[0].After, closed[1].After)
	}
	r := closed[0].Record
	if r.Name != "notes" || !r.Renamed || r.Kind != "shell" || r.Cwd != dir || len(r.Pins) != 1 || r.Pins[0].Text != "kept text" {
		t.Fatalf("kept %+v", r)
	}
	if r := closed[1].Record; r.Kind != "claude" || r.ClaudeSession != "sess-2" {
		t.Fatalf("kept %+v", r)
	}
	if told != 1 {
		t.Fatalf("windows told of the tab history %d times, want once", told)
	}
	eventually(t, 5*time.Second, "closed.json to have the lost tabs", func() bool {
		b, err := os.ReadFile(paths.Closed())
		return err == nil && strings.Contains(string(b), `"lost1"`) && strings.Contains(string(b), `"lost2"`)
	})
	savedSoon(t, "only the running tab saved", func(r []store.TabRecord) bool {
		return reflect.DeepEqual(savedIDs(r), []string{live.Record.ID})
	})
}

// With reopenTabs off, a lost tab that has a float whose program still runs
// is restored as if reopenTabs were on, so the float isn't closed with it.
func TestReopenTabsOffKeepsALostOwnerWithARunningFloat(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	owner, err := first.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := ownedShell(first, owner.Record.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	floatPID, _, _ := f.Term.Info()
	first.DetachAll()
	if err := syscall.Kill(holderPID(t, owner.Record.ID), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "the owner's holder to stop answering", func() bool {
		return !answers(paths.HolderSocket(owner.Record.ID))
	})

	second := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: false})
	t.Cleanup(second.CloseAll)
	Start(second, saved(t))
	time.Sleep(300 * time.Millisecond)
	if !slices.Contains(ids(second.List()), f.Record.ID) {
		t.Fatalf("the running float was closed; listed %v", ids(second.List()))
	}
	if err := syscall.Kill(floatPID, 0); err != nil {
		t.Fatalf("the float's program was stopped: %v", err)
	}
	if second.Get(owner.Record.ID) == nil {
		t.Fatalf("the owner wasn't restored; listed %v", ids(second.List()))
	}
	if h := closedIDs(second); len(h) != 0 {
		t.Fatalf("tab history %v, want none", h)
	}
}

func TestReopenTabsOnRestoresAsBefore(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	live, _, recs := lostAndLive(t, dir)
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: true})
	t.Cleanup(ts.CloseAll)
	Start(ts, recs)
	if got := ids(ts.List()); !reflect.DeepEqual(got, []string{live.Record.ID, "lost1", "lost2", "float2"}) {
		t.Fatalf("listed %v", got)
	}
	if got := closedIDs(ts); len(got) != 0 {
		t.Fatalf("tab history %v, want none", got)
	}
}

// A lost tab kept in the tab history reopens as a closed one does, though
// the tab it sat after has gone and it has no colour, and keeps its pins.
func TestLostTabReopensFromTheHistory(t *testing.T) {
	dir := setup(t)
	exit := paths.HolderExit("gone1")
	if err := os.MkdirAll(filepath.Dir(exit), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exit, []byte(`{"code":0}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pins := []store.Pin{{ID: "0123456789abcdef", Text: "kept text", At: 1}}
	recs := []store.TabRecord{
		{ID: "gone1", Kind: "shell", Cwd: dir, Argv: []string{"/bin/sh", "-l"}, Order: 0},
		{ID: "lost1", Kind: "shell", Cwd: dir, Name: "notes", Renamed: true,
			Argv: []string{"/bin/sh", "-l"}, Pins: pins, Order: 1},
	}
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: false})
	t.Cleanup(ts.CloseAll)
	Start(ts, recs)
	closed := ts.ClosedTabs()
	if len(closed) != 2 || closed[1].After != "gone1" || closed[1].Colour != "" {
		t.Fatalf("tab history %+v", closed)
	}
	if got, want := closed[0].Reason, "found ended when InOut started: its program exited with status 0"; closed[0].Record.ID != "gone1" || got != want {
		t.Fatalf("the ended tab is %q, for %q", closed[0].Record.ID, got)
	}
	got, err := ts.Reopen("", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if bar := barIDs(ts); !reflect.DeepEqual(bar, []string{got.Tab.Record.ID}) {
		t.Fatalf("bar %v, want the reopened tab", bar)
	}
	r := ts.Get(got.Tab.Record.ID).Record
	if r.Name != "notes" || r.Kind != "shell" || len(r.Pins) != 1 || r.Pins[0].Text != "kept text" {
		t.Fatalf("reopened %+v", r)
	}
	if got := closedIDs(ts); !slices.Equal(got, []string{"gone1"}) {
		t.Fatalf("still in the history: %v", got)
	}
}

// A lost tab past the tab history's limit is left out with a line in the log,
// and is still in the permanent record.
func TestLostTabPastAFullHistoryIsLogged(t *testing.T) {
	dir := setup(t)
	logs := &logBuffer{}
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	var recs []store.TabRecord
	for i := range closedKept + 1 {
		recs = append(recs, store.TabRecord{ID: fmt.Sprintf("lost%03d", i), Kind: "shell", Cwd: dir,
			Argv: []string{"/bin/sh", "-l"}, Order: i})
	}
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: false})
	t.Cleanup(ts.CloseAll)
	Start(ts, recs)
	if got := closedIDs(ts); len(got) != closedKept || got[0] != "lost000" || got[closedKept-1] != fmt.Sprintf("lost%03d", closedKept-1) {
		t.Fatalf("tab history %v", got)
	}
	past := fmt.Sprintf("lost%03d", closedKept)
	if !strings.Contains(logs.String(), "the tab history is full, so tab "+past+" is only in the permanent record") {
		t.Fatalf("log %q", logs.String())
	}
	if all := ts.everClosed(); len(all) != closedKept+1 || all[closedKept].ID != past {
		t.Fatalf("%d in the permanent record", len(all))
	}
	if got, err := ts.Reopen(past, 0, ""); err != nil || got.Tab.Record.Cwd != dir {
		t.Fatalf("reopened %+v, %v", got, err)
	}
}

// transcripts gives ts a Claude home of its own, with a transcript for each
// of sessions in it, and returns that home.
func transcripts(t *testing.T, ts *Tabs, sessions ...string) string {
	t.Helper()
	proj := filepath.Join(ts.claudeHome, ".claude", "projects", "-work")
	if err := os.MkdirAll(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, s := range sessions {
		if err := os.WriteFile(filepath.Join(proj, s+".jsonl"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return ts.claudeHome
}

// restoreToasts has ts's restore toasts gathered, for reading with the
// function returned.
func restoreToasts(ts *Tabs) func() []string {
	var mu sync.Mutex
	var got []string
	ts.onRestoreNews(func(text string) { mu.Lock(); got = append(got, text); mu.Unlock() })
	return func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(got) }
}

// A restored Claude tab whose conversation has gone starts a fresh claude in
// its folder, under a new session, rather than a resume that exits at once;
// one whose transcript is there (by the record's path, or in Claude's
// projects) resumes.
func TestRestoredClaudeWithoutItsConversationStartsFresh(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	work := filepath.Join(dir, "work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	ts := newTabs(t)
	transcripts(t, ts, "sess-here")
	kept := filepath.Join(dir, "elsewhere.jsonl")
	if err := os.WriteFile(kept, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	recs := []store.TabRecord{
		{ID: "here", Kind: "claude", ClaudeSession: "sess-here", Cwd: work,
			Argv: []string{"claude", "--session-id", "sess-here"}, Order: 0},
		{ID: "gone", Kind: "claude", ClaudeSession: "sess-gone", Cwd: work,
			Argv: []string{"claude", "--session-id", "sess-gone"}, Order: 1,
			Claude: &claude.Session{ID: "sess-gone", LastPrompt: "fix the build"}},
		{ID: "path", Kind: "claude", ClaudeSession: "sess-path", Cwd: work,
			Argv: []string{"claude", "--session-id", "sess-path"}, Order: 2,
			Claude: &claude.Session{ID: "sess-path", Transcript: kept}},
	}
	Start(ts, recs)
	if got := claudeArgs(t, dir, "here"); got[0] != "--resume sess-here" {
		t.Fatalf("here ran %q", got[0])
	}
	if got := claudeArgs(t, dir, "path"); got[0] != "--resume sess-path" {
		t.Fatalf("path ran %q", got[0])
	}
	got := claudeArgs(t, dir, "gone")
	r := ts.Get("gone").Record
	if r.Kind != "claude" || r.ClaudeSession == "" || r.ClaudeSession == "sess-gone" {
		t.Fatalf("gone record %+v", r)
	}
	if got[0] != "--session-id "+r.ClaudeSession || got[1] != realPath(t, work) {
		t.Fatalf("gone ran %q in %q, want a fresh claude in its folder", got[0], got[1])
	}
	if !reflect.DeepEqual(r.Argv, []string{"claude", "--session-id", r.ClaudeSession}) {
		t.Fatalf("gone argv %v", r.Argv)
	}
	if r.Claude != nil && r.Claude.ID == "sess-gone" {
		t.Fatalf("gone still names its old conversation: %+v", r.Claude)
	}
	if got := claudeRestarted(t, dir, "gone"); got != "unset" {
		t.Fatalf("a fresh claude was told it was restarted: %q", got)
	}
}

// Reopening a Claude tab from the tab history whose conversation has gone
// starts a fresh claude too.
func TestReopenedClaudeWithoutItsConversationStartsFresh(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	id := mustNew(t, ts, "claude", dir, "Plan review")
	old := ts.Get(id).Record.ClaudeSession
	claudeArgs(t, dir, id)
	closeAndWait(t, ts, id)
	got, err := ts.Reopen("", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	r := got.Tab.Record
	if r.Kind != "claude" || r.ClaudeSession == "" || r.ClaudeSession == old {
		t.Fatalf("reopened %+v", r)
	}
	if args := claudeArgs(t, dir, r.ID); args[0] != "--session-id "+r.ClaudeSession+" --name=Plan review" || args[1] != realPath(t, dir) {
		t.Fatalf("reopened claude ran %q in %q", args[0], args[1])
	}
}

// A Start that starts programs again says so once it finishes, with how many
// Claude tabs started fresh.
func TestRestoreSaysWhatItDid(t *testing.T) {
	cases := []struct {
		name  string
		have  []string
		toast []string
	}{
		{"one fresh", []string{"sess-a"}, []string{
			"Reopened 3 tabs · 1 started fresh, its conversation had gone"}},
		{"two fresh", nil, []string{
			"Reopened 3 tabs · 2 started fresh, their conversation had gone"}},
		{"none fresh", []string{"sess-a", "sess-b"}, []string{
			"Reopened 3 tabs"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := setup(t)
			fakeClaude(t, dir)
			ts := newTabs(t)
			transcripts(t, ts, c.have...)
			toasts := restoreToasts(ts)
			Start(ts, []store.TabRecord{
				{ID: "a", Kind: "claude", ClaudeSession: "sess-a", Cwd: dir, Argv: []string{"claude", "--session-id", "sess-a"}, Order: 0},
				{ID: "s", Kind: "shell", Cwd: dir, Argv: []string{"/bin/sh", "-l"}, Order: 1},
				{ID: "b", Kind: "claude", ClaudeSession: "sess-b", Cwd: dir, Argv: []string{"claude", "--session-id", "sess-b"}, Order: 2},
			})
			if got := toasts(); !reflect.DeepEqual(got, c.toast) {
				t.Fatalf("toasts %q, want %q", got, c.toast)
			}
		})
	}
}

// One tab started again is "1 tab".
func TestRestoreOfOneTabSaysOneTab(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	transcripts(t, ts, "sess-a")
	toasts := restoreToasts(ts)
	Start(ts, []store.TabRecord{{ID: "a", Kind: "claude", ClaudeSession: "sess-a", Cwd: dir,
		Argv: []string{"claude", "--session-id", "sess-a"}}})
	if got, want := toasts(), []string{"Reopened 1 tab"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("toasts %q, want %q", got, want)
	}
}

// A Start that only reattached says nothing.
func TestReattachOnlyRestoreIsQuiet(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	if _, err := first.New("command", dir, "", []string{"sleep", "60"}); err != nil {
		t.Fatal(err)
	}
	first.DetachAll()
	second := newTabs(t)
	toasts := restoreToasts(second)
	Start(second, saved(t))
	if len(second.List()) != 1 {
		t.Fatalf("listed %v", ids(second.List()))
	}
	if got := toasts(); len(got) != 0 {
		t.Fatalf("toasts %q, want none", got)
	}
}

// With reopenTabs off, tabs sent to the tab history aren't counted as
// reopened, nor as Claude tabs to start.
func TestRestoreWithReopenTabsOffCountsNoLostTabs(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	_, _, recs := lostAndLive(t, dir)
	recs = append(recs, store.TabRecord{ID: "lost3", Kind: "claude", ClaudeSession: "sess-3", Cwd: dir,
		Argv: []string{"claude", "--session-id", "sess-3"}, Order: 4})
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: false})
	t.Cleanup(ts.CloseAll)
	toasts := restoreToasts(ts)
	Start(ts, recs)
	if got := toasts(); len(got) != 0 {
		t.Fatalf("toasts %q, want none", got)
	}
}

// What a restore says before anyone listens for it is kept, in order, for
// the first to listen.
func TestRestoreNewsWaitsForAListener(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	Start(ts, []store.TabRecord{{ID: "s", Kind: "shell", Cwd: dir, Argv: []string{"/bin/sh", "-l"}}})
	toasts := restoreToasts(ts)
	if got, want := toasts(), []string{"Reopened 1 tab"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("toasts %q, want %q", got, want)
	}
}

// A Claude tab whose program still runs is reattached, so it is neither
// counted among the Claude tabs to start nor among those reopened.
func TestRestoreCountsOnlyClaudesItStarts(t *testing.T) {
	realClaudeGap(t)
	dir := setup(t)
	fakeClaude(t, dir)
	first := newTabs(t)
	live := mustNew(t, first, "claude", dir, "")
	claudeArgs(t, dir, live)
	first.DetachAll()
	recs := saved(t)
	for i, s := range []string{"sess-a", "sess-b"} {
		recs = append(recs, store.TabRecord{ID: fmt.Sprintf("lost%d", i), Kind: "claude", ClaudeSession: s, Cwd: dir,
			Argv: []string{"claude", "--session-id", s}, Order: i + 1})
	}
	second := newTabs(t)
	transcripts(t, second, "sess-a", "sess-b")
	toasts := restoreToasts(second)
	Start(second, recs)
	if len(second.List()) != 3 {
		t.Fatalf("listed %v", ids(second.List()))
	}
	want := []string{"Reopened 2 tabs"}
	if got := toasts(); !reflect.DeepEqual(got, want) {
		t.Fatalf("toasts %q, want %q", got, want)
	}
}

// With no home folder to look in, a conversation is taken to be there, so
// the tab resumes it as it did before transcripts were looked for.
func TestNoHomeFolderResumesTheConversation(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	ts.claudeHome = ""
	t.Setenv("HOME", "")
	if !ts.hasConversation(store.TabRecord{ID: "a", Kind: "claude", ClaudeSession: "sess-a"}) {
		t.Fatal("with no home folder the conversation was taken to have gone")
	}
}

// A Claude in a floating-space tab isn't counted among the Claude tabs to
// start, as it isn't among those reopened: the two toasts count the same
// tabs.
func TestRestoreCountsNoFloatsAmongClaudesToStart(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	transcripts(t, ts, "sess-a", "sess-f", "sess-g")
	toasts := restoreToasts(ts)
	Start(ts, []store.TabRecord{
		{ID: "f", Kind: "claude", ClaudeSession: "sess-f", Cwd: dir, FloatOf: "a", Argv: []string{"claude", "--session-id", "sess-f"}, Order: 0},
		{ID: "a", Kind: "claude", ClaudeSession: "sess-a", Cwd: dir, Argv: []string{"claude", "--session-id", "sess-a"}, Order: 1},
		{ID: "g", Kind: "claude", ClaudeSession: "sess-g", Cwd: dir, FloatOf: "a", Argv: []string{"claude", "--session-id", "sess-g"}, Order: 2},
	})
	if got, want := toasts(), []string{"Reopened 1 tab"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("toasts %q, want %q", got, want)
	}
}

// A tab whose role file doesn't read comes back as plain Claude, and A is
// told which tab and role; one whose role reads says nothing.
func TestRestoredRoleThatDoesNotReadTellsA(t *testing.T) {
	setup(t)
	if err := roles.InstallBuiltins(paths.Roles()); err != nil {
		t.Fatal(err)
	}
	ts := newTabs(t)
	var mu sync.Mutex
	var said []string
	ts.onRestoreNews(func(text string) { mu.Lock(); said = append(said, text); mu.Unlock() })
	if rec, _ := ts.restored(store.TabRecord{ID: "b", Kind: "claude", Role: "builder", Name: "1B1 Sign-in", ClaudeSession: "s-b"}); len(said) != 0 || rec.Role != "builder" {
		t.Fatalf("a role that reads said %q", said)
	}
	if err := os.WriteFile(filepath.Join(paths.Roles(), "writer.md"), []byte("---\nname: [writer\n---\nYou write.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec, _ := ts.restored(store.TabRecord{ID: "w", Kind: "claude", Role: "writer", Name: "1D1 Docs", ClaudeSession: "s-w"})
	if slices.Contains(rec.Argv, "--agent") || rec.Argv[0] != "claude" {
		t.Fatalf("the tab came back as %q", rec.Argv)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"writer's role file doesn't read, so 1D1 Docs came back without it"}; !slices.Equal(said, want) {
		t.Fatalf("said %q, want %q", said, want)
	}
}

// askArgs are an Ask's claude options as tab/open puts them on the record.
var askArgs = []string{"--append-system-prompt=Answer briefly.", "--add-dir", "/tmp", "--model", "opus"}

// A Claude tab a plugin opened with claude options is brought back after a
// reboot with them, whether its conversation is resumed or has gone.
func TestRestoredAskKeepsItsClaudeOptions(t *testing.T) {
	dir := setup(t)
	exactClaude(t, dir)
	ask := func(id, session string) store.TabRecord {
		return store.TabRecord{ID: id, Kind: "claude", ClaudeSession: session, Cwd: dir, ClaudeArgs: askArgs,
			Argv:     append(append([]string{"claude", "--session-id", session}, askArgs...), "--", "first question"),
			OpenedBy: &store.Opener{Plugin: "notes"}}
	}
	ts := newTabs(t)
	transcripts(t, ts, "sess-kept")
	Start(ts, []store.TabRecord{ask("a1", "sess-kept"), ask("a2", "sess-gone")})
	if got, want := pluginClaudeArgs(t, dir, "a1"), append([]string{"--resume", "sess-kept"}, askArgs...); !slices.Equal(got, want) {
		t.Errorf("resumed with %q, want %q", got, want)
	}
	fresh := ts.Get("a2").Record.ClaudeSession
	if got, want := pluginClaudeArgs(t, dir, "a2"), append([]string{"--session-id", fresh}, askArgs...); fresh == "sess-gone" || !slices.Equal(got, want) {
		t.Errorf("started fresh with %q, want %q", got, want)
	}
	if r := ts.Get("a1").Record; !slices.Equal(r.ClaudeArgs, askArgs) {
		t.Errorf("the record lost its options: %q", r.ClaudeArgs)
	}
}
