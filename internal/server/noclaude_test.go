package server

// These tests are InOut on a computer with no Claude: nothing starts it by
// itself, and what needs it says so before anything is made.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	weekly "github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// withoutClaude leaves no claude on PATH, nor in the home folder, until the
// function it gives installs a stand-in.
func withoutClaude(t *testing.T) (install func()) {
	t.Helper()
	bin := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	return func() {
		must(t, os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nexec sleep 60\n"), 0o700))
	}
}

func TestTheHarnessWaitsForClaude(t *testing.T) {
	srv, ts, _ := harnessTabServer(t)
	install := withoutClaude(t)
	if id := srv.ensureHarness(); id != "" {
		t.Fatalf("it opened as %s", id)
	}
	if id := srv.openHarness("w", time.Now()); id != "" || len(ts.List()) != 0 || len(ts.ClosedTabs()) != 0 {
		t.Fatalf("opened from a window it's %q, with %d tabs", id, len(ts.List()))
	}
	if _, err := os.Stat(paths.Harness()); err == nil {
		t.Error("its folder was made")
	}
	if news := srv.history.list(); len(news) != 0 {
		t.Errorf("the user was told %+v", news)
	}
	install()
	id := srv.openHarness("w", time.Now())
	if tab := ts.Get(id); tab == nil || tab.Record.Role != roles.Harness {
		t.Fatalf("once Claude is there it's %q", id)
	}
	// One that's open is left alone when its Claude goes, however idle.
	run := ts.Get(id).Term.ProgramPID()
	withoutClaude(t)
	if again := srv.openHarness("w", time.Now().Add(time.Hour)); again != id || ts.Get(id).Term.ProgramPID() != run {
		t.Error("the open harness was ended with nothing to start instead")
	}
}

func TestTheWeeklyLookWaitsForClaude(t *testing.T) {
	srv, ts, _, said := improveServer(t)
	home := os.Getenv("HOME")
	set := *ts.set.Load()
	set.Improvements.Enabled, set.Notify = true, true
	ts.setSettings(set)
	now := time.Now()
	srv.clock = func() time.Time { return now }
	runner := srv.registerImprove()
	ctx := srv.untilClosed()
	srv.lookAtWeekly(ctx, runner) // the first ever: nothing is due yet
	now = now.Add(8 * 24 * time.Hour)

	before := len(*said)
	install := withoutClaude(t)
	t.Setenv("HOME", home)
	for range 3 {
		srv.lookAtWeekly(ctx, runner)
		now = now.Add(time.Minute)
	}
	if _, made := srv.work.FindByName(weekly.ProjectName); made || len(ts.List()) != 0 || len(*said) != before {
		t.Fatalf("without Claude: project made %v, %d tabs, said %q", made, len(ts.List()), (*said)[before:])
	}
	install()
	srv.lookAtWeekly(ctx, runner)
	if _, made := srv.work.FindByName(weekly.ProjectName); !made || len(ts.List()) != 1 {
		t.Fatalf("once Claude is there: project made %v, %d tabs, said %q", made, len(ts.List()), (*said)[before:])
	}
}

func TestAProjectIsntMadeWithoutClaude(t *testing.T) {
	srv, _, ids, dir, _ := harnessServer(t)
	install := withoutClaude(t)
	args := map[string]any{"name": "AB-901 Reply", "shape": "single", "role": "builder", "cwd": dir}
	_, fail := opCall(t, srv, "project-create", ids["harness"], args)
	if !strings.Contains(fail, "Claude") || !strings.Contains(fail, "nothing was made") || strings.Contains(fail, "prefix") {
		t.Errorf("it said %q", fail)
	}
	if n := len(srv.work.List()); n != 0 {
		t.Errorf("%d projects were made", n)
	}
	install()
	var made projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], args, &made)
	if made.Project == "" || made.Tab == "" || len(srv.work.List()) != 1 {
		t.Errorf("once Claude is there: %+v", made)
	}
}

// A person's own claude.json is judged by the program it names.
func TestAPersonsOwnClaudeCountsAsClaude(t *testing.T) {
	srv, ts, _ := harnessTabServer(t)
	withoutClaude(t)
	writeAgent(t, "claude", `{"extends": "claude", "command": ["/bin/cat"]}`)
	id := srv.ensureHarness()
	if tab := ts.Get(id); tab == nil || tab.Record.Argv[0] != "/bin/cat" {
		t.Fatalf("the harness is %q", id)
	}
}

// An id that can't be an argument never reaches Claude: a new conversation
// starts instead.
func TestAnOddConversationIDStartsAfresh(t *testing.T) {
	rec := store.TabRecord{Kind: "claude", ClaudeSession: "--dangerous"}
	argv, err := resumeCommand(rec, roles.Role{})
	if err != nil || len(argv) != 3 || argv[1] != "--session-id" || argv[2] == rec.ClaudeSession {
		t.Errorf("%q, %v", argv, err)
	}
}
