package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// oldHolderBin builds inout with no build string, so its holders say no
// Build in their Hello, as holders from before reloading do, and makes it
// the binary new holders start from for the rest of the test.
func oldHolderBin(t *testing.T) {
	t.Helper()
	dir, err := os.MkdirTemp("", "iobin")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	bin := filepath.Join(dir, "inout")
	ld := "-X github.com/AaronMachin/inout/internal/version.Version="
	if out, err := exec.Command("go", "build", "-ldflags", ld, "-o", bin, "github.com/AaronMachin/inout/cmd/inout").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	t.Setenv("INOUT_BIN", bin)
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
	same := tabsMessage(list, "dev").Tabs
	if same[0].Stale || same[0].OldHolder {
		t.Fatalf("a holder of the server's build: %+v", same[0])
	}
	if !same[1].Stale || !same[1].OldHolder {
		t.Fatalf("a holder with no build: %+v", same[1])
	}
	other := tabsMessage(list, "v2").Tabs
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
	raw, _ := json.Marshal(struct{}{})
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "reload-all", Args: raw})
	if reply.Error != "" {
		t.Fatal(reply.Error)
	}
	var split ReloadSplit
	if err := json.Unmarshal(reply.Data, &split); err != nil {
		t.Fatal(err)
	}
	if split.Swapped != 2 || split.Restarted != 1 || len(split.Failed) != 0 {
		t.Fatalf("split %+v", split)
	}
	if got, e := opCall(t, srv, "reload-tab", "", map[string]string{"id": ids["one"]}); e != "" || got != Swapped {
		t.Fatalf("reload-tab = %q, %q", got, e)
	}
	if _, e := opCall(t, srv, "reload-tab", "", map[string]string{"id": "nope"}); e == "" {
		t.Fatal("reload-tab of no tab worked")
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
