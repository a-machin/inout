package server

// These tests are InOut on a computer with no Claude: nothing starts it by
// itself, and what needs it says so before anything is made.

import (
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/app"
	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/improve"
	weekly "github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// withoutClaude leaves no claude on PATH, nor in the home folder, until the
// function it gives installs a stand-in.
func withoutClaude(t *testing.T) (install func()) {
	t.Helper()
	bin := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	known := claudewire.DefaultSystemDirs
	claudewire.DefaultSystemDirs = nil
	t.Cleanup(func() { claudewire.DefaultSystemDirs = known })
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
	args := map[string]any{"name": "AB-927 Reply", "shape": "single", "role": "builder", "cwd": dir}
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
	id, err := runner.Start(ctx, true, true)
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

// noClaudeSays is what every way to a harness says without Claude.
const noClaudeSays = "No harness: Claude isn't installed. README: inout setup."

// Each way to the main harness or a project's main agent from a window says
// why it can't open, starts nothing, and keeps what's in the tab history for
// when Claude is there.
func TestEveryWayToAHarnessSaysThereIsNoClaude(t *testing.T) {
	type place struct {
		srv      *Server
		ts       *Tabs
		project  string
		reopened string // the closed tab to reopen, "" for none
	}
	closedMain := func(t *testing.T) place {
		srv, ts, p := restartServer(t)
		return place{srv, ts, p, exitedHarness(t, srv, ts, p).ID}
	}
	for how, c := range map[string]struct {
		set func(t *testing.T) place
		ask func(p place) protocol.Message
	}{
		"the harness": {
			func(t *testing.T) place { srv, ts, _ := restartServer(t); return place{srv, ts, "", ""} },
			func(place) protocol.Message { return protocol.Message{Type: protocol.TypeHarness} },
		},
		"the closed harness, from the tab history": {
			func(t *testing.T) place {
				srv, ts, _ := restartServer(t)
				id := srv.ensureHarness()
				closeAndWait(t, ts, id)
				return place{srv, ts, "", id}
			},
			func(p place) protocol.Message {
				return protocol.Message{Type: protocol.TypeReopen, Tab: p.reopened}
			},
		},
		"a main agent that never ran": {
			func(t *testing.T) place { srv, ts, p := restartServer(t); return place{srv, ts, p, ""} },
			func(p place) protocol.Message {
				return protocol.Message{Type: protocol.TypeHarness, Project: p.project}
			},
		},
		"a main agent with a conversation to go back to": {
			closedMain,
			func(p place) protocol.Message {
				return protocol.Message{Type: protocol.TypeHarness, Project: p.project}
			},
		},
		"a closed main agent, from the tab history": {
			closedMain,
			func(p place) protocol.Message {
				return protocol.Message{Type: protocol.TypeReopen, Tab: p.reopened}
			},
		},
		"a repo's main agent": {
			func(t *testing.T) place {
				srv, ts, p, _, was := repoAgentServer(t)
				return place{srv, ts, p, was.ID}
			},
			func(p place) protocol.Message {
				return protocol.Message{Type: protocol.TypeRepoHome, Project: p.project}
			},
		},
	} {
		t.Run(how, func(t *testing.T) {
			p := c.set(t)
			w := pipeClient(t, p.srv)
			w.hello()
			withoutClaude(t)
			m := c.ask(p)
			m.ID = "ask-1"
			w.send(m)
			got := w.next("an answer", func(m protocol.Message) bool { return m.ID == "ask-1" })
			if got.Type != protocol.TypeError || got.Text != noClaudeSays {
				t.Errorf("it got %s %q, want %q", got.Type, got.Text, noClaudeSays)
			}
			if n := len(p.ts.List()); n != 0 {
				t.Errorf("%d tabs were started", n)
			}
			closed := p.ts.ClosedTabs()
			if p.reopened == "" && len(closed) != 0 || p.reopened != "" && (len(closed) != 1 || closed[0].Record.ID != p.reopened) {
				t.Errorf("the tab history has %+v", closed)
			}
		})
	}
}

// The line is whole in the bottom bar of a window 80 columns wide. The rarer
// reasons are longer, and keep the reason.
func TestTheBarHasRoomToSayThereIsNoClaude(t *testing.T) {
	j := join(t, false)
	defer j.notePrograms()
	j.size(80, 24)
	withoutClaude(t)
	line := func(how, want string) {
		t.Helper()
		switch how {
		case "float":
			j.ctrl(tea.KeySpace)
		case "key":
			j.give(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl | tea.ModShift})
		case "row":
			j.do(func() tea.Cmd { j.m.Focus(app.BlockList); return nil })
			j.typed("gg\r") // the harness, the first row the keys stop on
		}
		j.sees(how, want)
		for _, l := range strings.Split(j.drawn(), "\n") {
			if strings.Contains(l, want) {
				t.Logf("%s, %d columns: %q", how, ansi.StringWidth(l), l)
			}
		}
		j.put(false)
	}
	said := strings.TrimSuffix(noClaudeSays, ".") // the bar drops it
	line("float", said)
	line("key", said)
	line("row", said)
	bin := filepath.Join(os.Getenv("HOME"), ".local", "bin")
	must(t, os.MkdirAll(bin, 0o700))
	must(t, os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o700))
	line("key", "Claude is in ~/.local/bin, not on InOut's PATH")
	writeAgent(t, "claude", `{"extends": "claude", "command": ["my-wrap"]}`)
	line("key", "Claude runs my-wrap, which isn't installed")
}

// A project set to keep its main agent says why in the log, once for each
// start of InOut, and has it once Claude is there.
func TestAStandingProjectSaysThereIsNoClaude(t *testing.T) {
	srv, ts, _ := standingServer(t)
	install := withoutClaude(t)
	said := &logBuffer{}
	log.SetOutput(said)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	list := []settings.StandingProject{{Name: "General"}}
	srv.ensureStanding(list)
	if want := `standing project "General": ` + noClaudeSays; strings.Count(said.String(), want) != 1 {
		t.Errorf("the log has %q, want one line with %q", said.String(), want)
	}
	if n := len(ts.List()) + len(ts.ClosedTabs()); n != 0 {
		t.Errorf("%d tabs were started", n)
	}
	install()
	srv.ensureStanding(list)
	if n := len(ts.List()); n != 1 {
		t.Errorf("%d tabs once Claude is there", n)
	}
}
