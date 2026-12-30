package server

// These tests start agents' programs again and look at exactly what is run,
// with stand-ins for the agents.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// chosen is the agent and model a session named asked for.
func chosen(t *testing.T, id, model string) *agent.Choice {
	t.Helper()
	c, err := agent.Shipped().Choose(agent.Levels{Session: agent.Pick{Agent: id, Model: model}})
	must(t, err)
	return &c
}

// Every way of resuming a Claude runs what it always has. The lines are
// written out, as they were before any other agent could be resumed.
func TestClaudesResumeAsTheyAlwaysHave(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	transcripts(t, ts, "s1")
	writeRole(t, "digger", "model: haiku\n", "Dig <deep>.")
	role := []string{"claude", "--agents", `{"digger":{"description":"Does digger.","prompt":"Dig <deep>.","model":"haiku"}}`, "--agent", "digger", "--resume", "s1"}
	plain := []string{"claude", "--resume", "s1"}
	for name, tc := range map[string]struct {
		rec  store.TabRecord
		want []string
	}{
		"plain":             {store.TabRecord{Agent: chosen(t, "claude", "")}, plain},
		"from before":       {store.TabRecord{}, plain},
		"role":              {store.TabRecord{Role: "digger", Agent: chosen(t, "claude", "")}, role},
		"role gone":         {store.TabRecord{Role: "gone", Agent: chosen(t, "claude", "")}, plain},
		"model":             {store.TabRecord{Agent: chosen(t, "claude", "opus"), ClaudeArgs: []string{"--model", "opus"}}, append(slices.Clone(plain), "--model", "opus")},
		"role and model":    {store.TabRecord{Role: "digger", Agent: chosen(t, "claude", "opus"), ClaudeArgs: []string{"--model", "opus"}}, append(slices.Clone(role), "--model", "opus")},
		"plugin":            {store.TabRecord{Agent: chosen(t, "claude", ""), ClaudeArgs: []string{"--add-dir", "/x"}}, append(slices.Clone(plain), "--add-dir", "/x")},
		"plugin and a role": {store.TabRecord{Role: "digger", ClaudeArgs: []string{"--add-dir", "/x"}}, append(slices.Clone(role), "--add-dir", "/x")},
		"named":             {store.TabRecord{Name: "Deep hole", Renamed: true, Agent: chosen(t, "claude", "")}, append(slices.Clone(plain), "--name=Deep hole")},
	} {
		rec := tc.rec
		rec.Kind, rec.ClaudeSession, rec.Cwd = "claude", "s1", t.TempDir()
		rec.Argv = []string{"claude", "--session-id", "s1", "--", "ONCE"}
		rec.Claude = &claude.Session{ID: "s1"}
		again, fresh := ts.restored(rec)
		asleep := rec
		asleep.Asleep = true
		for how, r := range map[string]store.TabRecord{"restart": again, "reload": withRole(restartRecord(rec)), "wake": withRole(awakeRecord(asleep))} {
			if got := launchArgv(r); !slices.Equal(got, tc.want) || fresh {
				t.Errorf("%s, after a %s:\n got %q\nwant %q", name, how, got, tc.want)
			}
		}
	}
}

// digging is a Codex session started as a role on a model, with a first
// message, that has said its conversation is conv-1. resumed is the folder and
// arguments it's to be resumed with.
func digging(t *testing.T) (srv *Server, ts *Tabs, dir, id string, resumed []string) {
	t.Helper()
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", true)
	writeRole(t, "digger", "", "Dig.")
	where := filepath.Join(dir, "work")
	must(t, os.MkdirAll(where, 0o700))
	id, _ = startID(t, srv, "start-session", ids["caller"], map[string]any{"role": "digger", "agent": "codex", "model": "some-model", "prompt": "ONCE", "cwd": where})
	if got := strings.Join(startsOf(t, dir, id, 1)[0], " "); !strings.Contains(got, "ONCE") || strings.Contains(got, "resume") {
		t.Fatalf("it started with %q", got)
	}
	_, err := ts.Report(id, reportArgs{Session: "conv-1"})
	must(t, err)
	resumed = append([]string{realPath(t, where), "resume", "conv-1"}, codexTools(t)...)
	return srv, ts, dir, id, append(resumed, "-c", `developer_instructions="Dig."`, "--model", "some-model")
}

func isResumed(t *testing.T, ts *Tabs, id string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("it was started with\n     %q\nwant %q", got, want)
	}
	if r := ts.Get(id).Record; r.Kind != agentKind || r.AgentSession != "conv-1" || r.Role != "digger" || agentIn(r).ID() != "codex" || r.Run == "" {
		t.Errorf("record %+v", r)
	}
}

func TestAnotherAgentCarriesOn(t *testing.T) {
	t.Run("its program was lost", func(t *testing.T) {
		_, ts, dir, id, want := digging(t)
		run := ts.Get(id).Record.Run
		must(t, syscall.Kill(holderPID(t, id), syscall.SIGKILL))
		isResumed(t, ts, id, startsOf(t, dir, id, 2)[1], want)
		eventually(t, 5*time.Second, "a new run", func() bool { return ts.Get(id).Record.Run != run })
	})
	t.Run("the Mac restarted", func(t *testing.T) {
		_, ts, dir, id, want := digging(t)
		rec := ts.Get(id).Record
		rec.ID = "after"
		Start(ts, []store.TabRecord{rec})
		isResumed(t, ts, "after", startsOf(t, dir, "after", 1)[0], want)
	})
	t.Run("a reload", func(t *testing.T) {
		_, ts, dir, id, want := digging(t)
		must(t, ts.Renew(id, restartRecord))
		isResumed(t, ts, id, startsOf(t, dir, id, 2)[1], want)
	})
	t.Run("closed and reopened, twice", func(t *testing.T) {
		_, ts, dir, id, want := digging(t)
		for range 2 {
			ts.Close(id)
			eventually(t, 10*time.Second, "the tab to close", func() bool { return ts.Get(id) == nil })
			got, err := ts.Reopen(id, 0, "")
			must(t, err)
			id = got.Tab.Record.ID
			isResumed(t, ts, id, startsOf(t, dir, id, 1)[0], want)
		}
	})
}

// A role edited since is given as it is now, and one that has gone isn't.
func TestAnotherAgentsRoleIsReadAgain(t *testing.T) {
	_, ts, dir, id, _ := digging(t)
	writeRole(t, "digger", "", "Dig deeper.")
	must(t, ts.Renew(id, restartRecord))
	if got := startsOf(t, dir, id, 2)[1]; !slices.Contains(got, `developer_instructions="Dig deeper."`) {
		t.Errorf("it was started with %q", got)
	}
	must(t, os.Remove(filepath.Join(paths.Roles(), "digger.md")))
	must(t, ts.Renew(id, restartRecord))
	if got := strings.Join(startsOf(t, dir, id, 3)[2], " "); strings.Contains(got, "developer_instructions") || !strings.Contains(got, "resume conv-1") {
		t.Errorf("with the role gone it was started with %q", got)
	}
}

func isLeftShell(t *testing.T, ts *Tabs, id, ran string) {
	t.Helper()
	eventually(t, 10*time.Second, "a shell", func() bool { r := ts.Get(id); return r != nil && r.Record.Kind == "shell" })
	r := ts.Get(id).Record
	if r.RanBefore != ran || r.LastRan != "" || r.AgentSession != "" || !slices.Equal(r.Argv, ts.shellArgv()) {
		t.Errorf("the shell is %+v", r)
	}
}

// With no id, one that can't be an argument, or an agent that can't resume,
// it's a shell. No new conversation is started.
func TestNothingToResumeIsAShell(t *testing.T) {
	for what, change := range map[string]func(*store.TabRecord){
		"no id":     func(r *store.TabRecord) { r.AgentSession = "" },
		"an option": func(r *store.TabRecord) { r.AgentSession = "--last" },
		"too long":  func(r *store.TabRecord) { r.AgentSession = strings.Repeat("x", 300) },
		"can't resume": func(r *store.TabRecord) {
			d, _, err := agent.Parse("codex", []byte(`{"command": ["codex"]}`))
			must(t, err)
			r.Agent = &agent.Choice{Agent: d}
		},
		"an agent this build can't read": func(r *store.TabRecord) {
			var c agent.Choice
			must(t, c.UnmarshalJSON([]byte(`{"agent": 7}`)))
			r.Agent = &c
		},
	} {
		t.Run(what, func(t *testing.T) {
			_, ts, dir, id, _ := digging(t)
			ts.update(id, func(r *store.TabRecord) bool { change(r); return true })
			rec := ts.Get(id).Record
			rec.ID = "after"
			must(t, ts.Renew(id, restartRecord))
			Start(ts, []store.TabRecord{rec})
			for _, tab := range []string{id, "after"} {
				isLeftShell(t, ts, tab, "codex")
			}
			startsOf(t, dir, id, 1)
			if _, err := os.Stat(filepath.Join(dir, "after.starts")); err == nil {
				t.Error("it was started again")
			}
		})
	}
}

// refuses has codex refuse to resume, after wait.
func refuses(t *testing.T, dir, wait string) (tries func() int) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(dir, "bin", "codex"), []byte("#!/bin/sh\necho x >> "+dir+"/tries\nsleep "+wait+"\necho 'no such conversation'\nexit 1\n"), 0o700))
	return func() int {
		b, _ := os.ReadFile(filepath.Join(dir, "tries"))
		return strings.Count(string(b), "x")
	}
}

// A resume the agent refuses leaves the tab as a shell, and it's tried once.
func TestARefusedResumeIsAShellOnce(t *testing.T) {
	for _, wait := range []string{"0", "0.5"} { // before and after the server has reached it
		for how, again := range map[string]func(*Tabs, string) string{
			"lost":   func(ts *Tabs, id string) string { must(t, syscall.Kill(holderPID(t, id), syscall.SIGKILL)); return id },
			"reload": func(ts *Tabs, id string) string { ts.Renew(id, restartRecord); return id },
			"restart": func(ts *Tabs, id string) string {
				rec := ts.Get(id).Record
				rec.ID = "after"
				Start(ts, []store.TabRecord{rec})
				return "after"
			},
			"reopen": func(ts *Tabs, id string) string {
				ts.Close(id)
				eventually(t, 10*time.Second, "the tab to close", func() bool { return ts.Get(id) == nil })
				got, err := ts.Reopen(id, 0, "")
				must(t, err)
				return got.Tab.Record.ID
			},
		} {
			t.Run(how+" "+wait, func(t *testing.T) {
				_, ts, dir, id, _ := digging(t)
				tries, said := refuses(t, dir, wait), restoreToasts(ts)
				id = again(ts, id)
				isLeftShell(t, ts, id, "codex")
				if cwd := ts.Get(id).Record.Cwd; filepath.Base(cwd) != "work" {
					t.Errorf("it's in %s", cwd)
				}
				must(t, syscall.Kill(holderPID(t, id), syscall.SIGKILL)) // and it's an ordinary shell now
				time.Sleep(300 * time.Millisecond)
				isLeftShell(t, ts, id, "codex")
				if n := tries(); n != 1 {
					t.Errorf("it was tried %d times", n)
				}
				if got := strings.Join(said(), "\n"); strings.Count(got, "Codex didn't resume") != 1 {
					t.Errorf("windows were told %q", got)
				}
			})
		}
	}
}

// One closed while its resume fails stays closed.
func TestClosingAFailingResumeKeepsItClosed(t *testing.T) {
	_, ts, dir, id, _ := digging(t)
	tries := refuses(t, dir, "1")
	must(t, ts.Renew(id, restartRecord))
	eventually(t, 5*time.Second, "the resume", func() bool { return tries() == 1 })
	ts.Close(id)
	eventually(t, 10*time.Second, "the tab to close", func() bool { return ts.Get(id) == nil })
	time.Sleep(300 * time.Millisecond)
	if ts.Get(id) != nil {
		t.Error("it came back")
	}
	if c := ts.ClosedTabs(); len(c) == 0 || c[0].Record.ID != id || c[0].Record.AgentSession != "conv-1" {
		t.Errorf("the tab history has %+v", c)
	}
}

// One that carried on and was used closes when it ends, as ever.
func TestAnAgentThatCarriedOnClosesWhenItEnds(t *testing.T) {
	_, ts, dir, id, _ := digging(t)
	must(t, os.WriteFile(filepath.Join(dir, "bin", "codex"), []byte("#!/bin/sh\nread x\nexit 0\n"), 0o700))
	must(t, ts.Renew(id, restartRecord))
	ts.setDraft(id, true)
	ts.Get(id).Term.Paste("bye\r")
	eventually(t, 10*time.Second, "the tab to close", func() bool { return ts.Get(id) == nil })
}

// Reopening one whose conversation is open goes to that tab, but never to a
// Claude's with the same id.
func TestAnotherAgentsConversationIsOpenOnce(t *testing.T) {
	_, ts, _, id, _ := digging(t)
	rec := ts.Get(id).Record
	if tab := ts.inSession("conv-1"); tab != nil {
		t.Errorf("a Claude's conversation is said to be in %s", tab.Record.Name)
	}
	ts.mu.Lock()
	closed := closedTab{Record: closedRecord(rec), inBar: true}
	closed.Record.ID = "was"
	ts.closedTabs.push(closed)
	ts.mu.Unlock()
	got, err := ts.Reopen("was", 0, "")
	must(t, err)
	if !got.Existing || got.Tab.Record.ID != id {
		t.Errorf("it opened %+v", got.Tab.Record)
	}
}

// A person's own Claude is resumed with its own command, on every path.
func TestAPersonsOwnClaudeKeepsItsCommand(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "my-claude", false)
	writeAgent(t, "claude", `{"name": "Mine", "extends": "claude", "command": ["my-claude", "--fast"], "model": ["--use", "{model}"]}`)
	writeRole(t, "digger", "", "Dig.")
	id, _ := startID(t, srv, "start-session", ids["caller"], map[string]any{"role": "digger", "model": "opus", "prompt": "ONCE"})
	startsOf(t, dir, id, 1)
	rec := ts.Get(id).Record
	transcripts(t, ts, rec.ClaudeSession)
	want := []string{"my-claude", "--fast", "--agents", `{"digger":{"description":"Does digger.","prompt":"Dig."}}`, "--agent", "digger",
		"--resume", rec.ClaudeSession, "--use", "opus", "--name=digger"}
	asleep := rec
	asleep.Claude = &claude.Session{ID: rec.ClaudeSession}
	again, fresh := ts.restored(rec)
	for how, r := range map[string]store.TabRecord{"restart": again, "reload": withRole(restartRecord(rec)), "wake": withRole(awakeRecord(asleep))} {
		if got := launchArgv(r); !slices.Equal(got, want) || fresh {
			t.Errorf("after a %s:\n got %q\nwant %q", how, got, want)
		}
		if !resumesClaude(r) {
			t.Errorf("after a %s it isn't taken for a resume", how)
		}
	}
	// Its conversation has gone, so it starts afresh, still with its own.
	rec.ClaudeSession, rec.Claude = "gone", nil
	again, fresh = ts.restored(rec)
	if got := launchArgv(again); !fresh || got[0] != "my-claude" || !slices.Contains(got, "--session-id") || slices.Contains(got, "ONCE") {
		t.Errorf("started afresh with %q", got)
	}
}

// One whose file only changes what's shown is resumed as Claude always is, and
// one that can't be resumed starts afresh, as a main agent has to come back.
func TestAPersonsOwnClaudeThatChangesLittleOrCannotResume(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	transcripts(t, ts, "s1")
	own := func(file string) store.TabRecord {
		writeAgent(t, "claude", file)
		c, err := agent.Open(paths.Agents()).Choose(agent.Levels{})
		must(t, err)
		return store.TabRecord{Kind: "claude", ClaudeSession: "s1", Agent: &c}
	}
	r, _ := ts.restored(own(`{"name": "Mine", "extends": "claude", "models": []}`))
	if want := []string{"claude", "--resume", "s1"}; !slices.Equal(r.Argv, want) {
		t.Errorf("got %q", r.Argv)
	}
	rec := own(`{"extends": "claude", "command": ["my-claude"], "resume": null}`)
	r, fresh := ts.restored(rec)
	if want := []string{"my-claude", "--session-id", r.ClaudeSession}; !fresh || r.ClaudeSession == "s1" || !slices.Equal(r.Argv, want) {
		t.Errorf("fresh %v, got %q", fresh, r.Argv)
	}
	r = withRole(restartRecord(rec))
	if want := []string{"my-claude", "--session-id", r.ClaudeSession}; r.ClaudeSession == "s1" || !slices.Equal(r.Argv, want) {
		t.Errorf("after a reload it runs %q", r.Argv)
	}
}

// Once it has carried on, its end is like any other's: the tab closes, and
// the tab history has its conversation. Only one that fails to start on it is
// a shell instead. Nothing is typed in any of these.
func TestTheEndOfAnAgentNobodyTypedIn(t *testing.T) {
	for what, tc := range map[string]struct {
		ends  string
		after time.Duration
		shell bool
	}{
		"stopped by a signal":       {"kill -TERM $$", 10 * time.Second, false},
		"quit":                      {"exit 0", 10 * time.Second, false},
		"failed hours later":        {"exit 1", 3 * time.Hour, false},
		"slow to fail":              {"exit 1", 20 * time.Second, true},
		"gave up without an error":  {"exit 0", 0, true},
		"ended by a signal, slowly": {"kill -HUP $$", 20 * time.Second, false},
	} {
		t.Run(what, func(t *testing.T) {
			_, ts, dir, id, _ := digging(t)
			must(t, os.WriteFile(filepath.Join(dir, "bin", "codex"), []byte("#!/bin/sh\necho ready\nread x\n"+tc.ends+"\n"), 0o700))
			must(t, ts.Renew(id, restartRecord))
			ts.mu.Lock()
			e := ts.tabs[id]
			e.agentResumedAt, e.relaunchedAt = e.agentResumedAt.Add(-tc.after), e.relaunchedAt.Add(-tc.after)
			ts.mu.Unlock()
			ts.Get(id).Term.Paste("\r")
			if tc.shell {
				isLeftShell(t, ts, id, "codex")
				return
			}
			eventually(t, 10*time.Second, "the tab to close", func() bool { return ts.Get(id) == nil })
			if c := ts.ClosedTabs(); len(c) == 0 || c[0].Record.ID != id || c[0].Record.AgentSession != "conv-1" {
				t.Errorf("the tab history has %+v", c)
			}
		})
	}
}

// One that something ended as InOut started it again didn't fail to carry on: it
// gets its conversation another time, not a shell, and its tab stays.
func TestAnAgentEndedAsItStartedIsTriedAgain(t *testing.T) {
	_, ts, dir, id, _ := digging(t)
	must(t, os.WriteFile(filepath.Join(dir, "bin", "codex"), []byte("#!/bin/sh\necho \"$@\" >>'"+dir+"/runs'\nread x\nkill -TERM $$\n"), 0o700))
	must(t, ts.Renew(id, restartRecord))
	was := ts.Get(id).Term
	was.Paste("\r")
	eventually(t, 10*time.Second, "it to be started again", func() bool {
		tab := ts.Get(id)
		return tab != nil && tab.Term != was
	})
	if r := ts.Get(id).Record; r.Kind != agentKind || r.AgentSession != "conv-1" {
		t.Errorf("it came back as %s on conversation %q", r.Kind, r.AgentSession)
	}
	var runs []string
	eventually(t, 10*time.Second, "both runs", func() bool {
		data, _ := os.ReadFile(filepath.Join(dir, "runs"))
		runs = strings.Split(strings.TrimSpace(string(data)), "\n")
		return len(runs) == 2
	})
	if runs[0] != runs[1] || !strings.Contains(runs[1], "conv-1") {
		t.Errorf("it was run with %q", runs)
	}
}

// A Claude whose saved definition this build can't read, as after going back
// to an older one, is resumed with plain claude: its conversation is still
// there.
func TestAClaudeSavedByANewerBuildCarriesOn(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	transcripts(t, ts, "s1")
	var c agent.Choice
	must(t, c.UnmarshalJSON([]byte(`{"agent": {"id": "claude", "file": {"command": ["my-claude"], "resume": {"new": 1}}}}`)))
	if !isClaude(c.Agent) {
		t.Fatalf("it's read as %q", c.Agent.ID())
	}
	rec := store.TabRecord{Kind: "claude", ClaudeSession: "s1", Agent: &c}
	again, fresh := ts.restored(rec)
	for how, r := range map[string]store.TabRecord{"restart": again, "reload": withRole(restartRecord(rec)), "wake": withRole(awakeRecord(rec))} {
		if want := []string{"claude", "--resume", "s1"}; fresh || r.ClaudeSession != "s1" || !slices.Equal(r.Argv, want) {
			t.Errorf("after a %s it runs %q (fresh %v)", how, r.Argv, fresh)
		}
	}
}

// Plugins are told of a new session, and one that carries on isn't one.
func TestAnotherAgentReopenedIsNotANewSession(t *testing.T) {
	_, ts, _, id, _ := digging(t)
	if !ts.Get(id).NewSession {
		t.Error("the first wasn't new")
	}
	ts.Close(id)
	eventually(t, 10*time.Second, "the tab to close", func() bool { return ts.Get(id) == nil })
	got, err := ts.Reopen(id, 0, "")
	must(t, err)
	if got.Tab.NewSession {
		t.Error("the reopened one is said to be new")
	}
}

// A plugin that resumes a session gets the person's own Claude it runs in,
// wherever InOut has its tab, and whatever conversation the tab began with.
func TestAPluginResumesAPersonsOwnClaude(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	writeAgent(t, "claude", `{"extends": "claude", "command": ["my-claude"]}`)
	c, err := agent.Open(paths.Agents()).Choose(agent.Levels{})
	must(t, err)
	rec := store.TabRecord{ID: "waiting", Kind: "claude", ClaudeSession: "s1", Agent: &c, Claude: &claude.Session{ID: "s2"}}
	ts.mu.Lock()
	ts.pending["waiting"] = rec
	ts.mu.Unlock()
	for _, session := range []string{"s1", "s2"} {
		if own := ts.sessionsOwnClaude(session); own == nil || !ownClaude(store.TabRecord{Kind: "claude", Agent: own}) {
			t.Errorf("%s has %+v", session, own)
		}
	}
	if own := ts.sessionsOwnClaude("s3"); own != nil {
		t.Errorf("another's has %+v", own)
	}
}

// A state file saved before InOut kept a tab's agent loads, and its tabs come
// back running what that build ran. The keys are the ones it wrote.
func TestAStateFileFromBeforeAgentsResumesTheSame(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	transcripts(t, ts, "s1", "s2")
	writeRole(t, "digger", "", "Dig.")
	file := filepath.Join(dir, "old-tabs.json")
	must(t, os.WriteFile(file, []byte(`[
		{"id": "a", "name": "Plan", "renamed": true, "kind": "claude", "cwd": "/", "argv": ["claude", "--session-id", "s1", "--model", "opus", "--", "ONCE"], "claudeSession": "s1", "claudeArgs": ["--model", "opus"], "order": 1, "created": 1766000000},
		{"id": "b", "name": "digger", "kind": "claude", "cwd": "/", "argv": ["claude", "--session-id", "s0", "--", "ONCE"], "claudeSession": "s2", "claude": {"id": "s2"}, "role": "digger", "order": 2},
		{"id": "c", "name": "Logs", "renamed": true, "kind": "shell", "cwd": "/", "argv": ["/bin/zsh", "-l"], "lastRan": "codex", "order": 3}
	]`), 0o600))
	recs, err := store.LoadTabs(file)
	must(t, err)
	want := [][]string{
		{"claude", "--resume", "s1", "--model", "opus", "--name=Plan"},
		{"claude", "--agents", `{"digger":{"description":"Does digger.","prompt":"Dig."}}`, "--agent", "digger", "--resume", "s2"},
		ts.shellArgv(),
	}
	if len(recs) != len(want) {
		t.Fatalf("%d tabs loaded", len(recs))
	}
	for i, rec := range recs {
		got, fresh := ts.restored(rec)
		if argv := launchArgv(got); fresh || !slices.Equal(argv, want[i]) {
			t.Errorf("%s runs %q, want %q", rec.Name, argv, want[i])
		}
		if rec.Kind == "claude" {
			if argv := launchArgv(withRole(restartRecord(rec))); !slices.Equal(argv, want[i]) {
				t.Errorf("%s reloaded runs %q, want %q", rec.Name, argv, want[i])
			}
		} else if got.RanBefore != "codex" {
			t.Errorf("the shell says %q ran", got.RanBefore)
		}
	}
}

// A conversation its tab has left, as after /clear, opens from search with the
// Claude it ran in: a person's own, or InOut's with the line it always had.
func TestSearchResumesTheClaudeItWas(t *testing.T) {
	for name, file := range map[string]string{"claude": "", "my-claude": `{"extends": "claude", "command": ["my-claude"]}`} {
		t.Run(name, func(t *testing.T) {
			srv, ts, ids, dir := callServer(t, "caller")
			standIn(t, dir, name, false)
			if file != "" {
				writeAgent(t, "claude", file)
			}
			writeRole(t, "digger", "", "Dig.")
			id, _ := startID(t, srv, "start-session", ids["caller"], map[string]any{"role": "digger", "prompt": "ONCE"})
			startsOf(t, dir, id, 1)
			first := ts.Get(id).Record.ClaudeSession
			transcripts(t, ts, first)
			ts.record.Saw(forRecord([]store.TabRecord{ts.Get(id).Record}))
			ts.update(id, func(r *store.TabRecord) bool { r.ClaudeSession = "later"; return true })
			ts.record.Saw(forRecord([]store.TabRecord{ts.Get(id).Record}))
			got, err := ts.ReopenConversation(first, "")
			must(t, err)
			want := []string{name, "--agents", `{"digger":{"description":"Does digger.","prompt":"Dig."}}`, "--agent", "digger", "--resume", first}
			if r := got.Tab.Record; got.Existing || !slices.Equal(launchArgv(r), append(want, "--name=digger")) {
				t.Errorf("it opened %q (existing %v)", launchArgv(r), got.Existing)
			}
		})
	}
}

// A toast has room for 44 columns: internal/app's TestANoticeOfAFailedResumeFits
// draws these.
func TestWhatAFailedResumeSays(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	said := restoreToasts(ts)
	codex, _, err := agent.Shipped().Get("codex")
	must(t, err)
	rec := store.TabRecord{Kind: agentKind, Name: "Basket total wrong", Renamed: true, Agent: &agent.Choice{Agent: codex}}
	ts.sayNotResumed(rec)
	rec.Name, rec.Renamed = "Codex", false
	ts.sayNotResumed(rec)
	want := []string{"Codex didn't resume in Basket total wrong", "Codex didn't resume: its tab is a shell"}
	if got := said(); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}
