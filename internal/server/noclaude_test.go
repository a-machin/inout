package server

// These tests are InOut on a computer with no Claude: nothing starts it by
// itself, and what needs it says so before anything is made.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/improve"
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
	runner.Tick(ctx) // the first ever: nothing is due yet
	now = now.Add(8 * 24 * time.Hour)

	before := len(*said)
	install := withoutClaude(t)
	t.Setenv("HOME", home)
	for range 3 {
		runner.Tick(ctx)
		now = now.Add(time.Minute)
	}
	if _, made := srv.work.FindByName(weekly.ProjectName); made || len(ts.List()) != 0 || len(*said) != before {
		t.Fatalf("without Claude: project made %v, %d tabs, said %q", made, len(ts.List()), (*said)[before:])
	}
	install()
	runner.Tick(ctx)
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
	own := filepath.Join(t.TempDir(), "own-claude") // one that takes Claude's options and stays
	must(t, os.WriteFile(own, []byte("#!/bin/sh\nexec sleep 60\n"), 0o700))
	writeAgent(t, "claude", `{"extends": "claude", "command": ["`+own+`"]}`)
	id := srv.ensureHarness()
	if tab := ts.Get(id); tab == nil || tab.Record.Argv[0] != own {
		t.Fatalf("the harness is %q", id)
	}
}

// A run that's going is still followed when its Claude goes.
func TestTheWeeklyLookFollowsItsRunWithoutClaude(t *testing.T) {
	srv, ts, _, said := improveServer(t)
	home := os.Getenv("HOME")
	set := *ts.set.Load()
	set.Improvements.Enabled, set.Notify = true, true
	ts.setSettings(set)
	now := time.Now()
	srv.clock = func() time.Time { return now }
	runner := srv.registerImprove()
	ctx := srv.untilClosed()
	withoutClaude(t)()
	t.Setenv("HOME", home)
	id, err := runner.Start(ctx, true)
	must(t, err)
	withoutClaude(t)
	t.Setenv("HOME", home)
	must(t, improve.UpdateRun(ctx, id, func(run *improve.Run) error {
		run.State = improve.Ready
		return nil
	}))
	before := len(*said)
	runner.Tick(ctx)
	if len(*said) == before {
		t.Error("nothing was said of a run that finished")
	}
}

// `claude --resume --some-option` is read as a conversation of that name, and
// a reload before Claude has told InOut the real one gives back what was typed.
func TestAnOptionReadAsAConversationIsKept(t *testing.T) {
	const odd = "--dangerously-skip-permissions"
	rec := store.TabRecord{Kind: "claude", ClaudeSession: odd, ClaudeArgs: []string{"--model", "opus"}}
	argv, err := resumeCommand(rec, roles.Role{})
	must(t, err)
	if want := []string{"claude", "--resume", odd, "--model", "opus"}; !slices.Equal(argv, want) {
		t.Errorf("%q, want %q", argv, want)
	}
	argv, err = resumeCommand(rec, roles.Role{Name: "plain", Description: "d", Prompt: "p"})
	must(t, err)
	want := []string{"claude", "--agents", `{"plain":{"description":"d","prompt":"p"}}`, "--agent", "plain", "--resume", odd, "--model", "opus"}
	if !slices.Equal(argv, want) {
		t.Errorf("%q, want %q", argv, want)
	}
}
