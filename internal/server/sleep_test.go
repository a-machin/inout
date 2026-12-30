package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/pprof"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/work"
	uv "github.com/charmbracelet/ultraviolet"
)

// idleBox is Claude's input box with nothing in it, as its screen ends, and
// drawBox a shell command that draws it.
var (
	rule    = strings.Repeat("─", 40)
	idleBox = rule + " Builder ─\n❯ \n" + rule + "\n  ⏵⏵ auto mode on\n"
	drawBox = "printf '%s' '" + idleBox + "'"
)

// paint puts text on tab id's screen and waits for it.
func paint(t *testing.T, srv *Server, id, text string) {
	t.Helper()
	srv.tabs.Get(id).Term.Paste(text)
	lines := strings.Split(strings.TrimSpace(text), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	eventually(t, 5*time.Second, "the screen", func() bool {
		on := srv.screen(id)
		return len(on) > 0 && on[len(on)-1] == last
	})
}

// wakesInto has a session that wakes run script, once it has drawn the box,
// in place of Claude.
func wakesInto(t *testing.T, script string) {
	was := awakeArgv
	awakeArgv = func(store.TabRecord) []string { return []string{"/bin/sh", "-c", script} }
	t.Cleanup(func() { awakeArgv = was })
}

// wokenCat keeps what is typed into a woken session for waitWoken.
func wokenCat() string { return "exec cat > " + filepath.Join(os.Getenv("INOUT_STATE_DIR"), "woken") }

// sleeper is a server that puts sessions to sleep after an hour, and a
// session (its Claude is cat) that finished two hours ago.
func sleeper(t *testing.T) (srv *Server, ts *Tabs, id, transcript string) {
	t.Helper()
	srv, ts, dir := forumServer(t)
	cfg := ts.cfg()
	cfg.SleepAfterHours = 1
	ts.setSettings(cfg)
	id, _ = sessionTab(t, ts, dir, "1B1", claude.Done)
	transcript = filepath.Join(dir, "s-1B1.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"type":"user"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ts.update(id, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.Transcript, c.Since = transcript, time.Now().Add(-2*time.Hour)
		r.Claude, r.ClaudeSession = &c, c.ID
		r.Argv = []string{"claude", "--session-id", c.ID}
		return true
	})
	paint(t, srv, id, idleBox)
	return srv, ts, id, transcript
}

// later2h is a time the tab's last output is two hours before.
func later2h() time.Time { return time.Now().Add(2 * time.Hour) }

func asleep(ts *Tabs, id string) bool {
	tab := ts.Get(id)
	return tab != nil && tab.Record.Asleep
}

func TestAnIdleSessionSleepsAndKeepsItsPlace(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	before := ts.Get(id).Record
	pid := before.Claude.PID
	if got := srv.sleepIdle(later2h()); !slices.Equal(got, []string{id}) {
		t.Fatalf("put to sleep %v, want %s", got, id)
	}
	r := ts.Get(id).Record
	if !r.Asleep || r.Kind != "claude" || r.ClaudeSession != "s-1B1" || r.Claude.PID != 0 || r.Claude.State != claude.Done {
		t.Fatalf("asleep as %+v, Claude %+v", r, r.Claude)
	}
	if r.Name != before.Name || r.Order != before.Order || r.Key != before.Key || r.Title != before.Title || r.ProjectID != before.ProjectID {
		t.Errorf("the tab changed from %+v to %+v", before, r)
	}
	eventually(t, 5*time.Second, "its Claude to end", func() bool { return !proc.Alive(pid) })
	var list []listedTab
	opAnswer(t, srv, "list", id, nil, &list)
	if list[0].State != "asleep" {
		t.Errorf("listed as %q", list[0].State)
	}
	if got := srv.sleepIdle(later2h()); len(got) != 0 {
		t.Errorf("put to sleep again: %v", got)
	}
	// Brought back after its program was lost too, it stays asleep.
	if back, fresh := ts.restored(r); fresh || !back.Asleep || slices.Contains(back.Argv, "--resume") {
		t.Errorf("restored as %+v", back)
	}
	// Awake, it resumes the same conversation, still done.
	if up := awakeRecord(r); up.Asleep || !slices.Equal(up.Argv, []string{"claude", "--resume", "s-1B1"}) || up.Claude.State != claude.Done {
		t.Errorf("woken as %+v, Claude %+v", up, up.Claude)
	}
}

// One resumed after a restart and not used since has no state, and sleeps
// too. A post doesn't wake it, as it wouldn't were it awake.
func TestAnUnusedSessionSleeps(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	ts.update(id, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.State, c.Since = "", time.Time{}
		r.Claude, r.Argv = &c, []string{"claude", "--resume", c.ID}
		return true
	})
	if got := srv.sleepIdle(time.Now()); len(got) != 0 {
		t.Fatalf("put to sleep %v straight after it came back", got)
	}
	if got := srv.sleepIdle(later2h()); !slices.Equal(got, []string{id}) {
		t.Fatalf("put to sleep %v, want %s", got, id)
	}
	if _, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "note", Text: "Hello", Affects: []string{"1B"}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if !asleep(ts, id) {
		t.Fatal("a post woke it")
	}
}

func TestWhatNeverSleeps(t *testing.T) {
	line := func(tool string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"` + tool + `","input":{}}]}}` + "\n"
	}
	record := func(change func(*store.TabRecord)) func(*testing.T, *Server, *Tabs, string, string) {
		return func(_ *testing.T, _ *Server, ts *Tabs, id, _ string) {
			ts.update(id, func(r *store.TabRecord) bool {
				c := *r.Claude
				r.Claude = &c
				change(r)
				return true
			})
		}
	}
	for name, change := range map[string]func(*testing.T, *Server, *Tabs, string, string){
		"the setting off": func(_ *testing.T, _ *Server, ts *Tabs, _, _ string) {
			cfg := ts.cfg()
			cfg.SleepAfterHours = 0
			ts.setSettings(cfg)
		},
		"working":          record(func(r *store.TabRecord) { r.Claude.State = claude.Working }),
		"waiting on you":   record(func(r *store.TabRecord) { r.Claude.State = claude.NeedsYou }),
		"flagged":          record(func(r *store.TabRecord) { r.Claude.Look = "Which region?" }),
		"flagged and seen": record(func(r *store.TabRecord) { r.Claude.LookFlagged = true }),
		"cleared": record(func(r *store.TabRecord) {
			r.Claude.State, r.Claude.Since, r.Argv = "", time.Time{}, []string{"claude", "--resume", "the-one-before"}
		}),
		"cleared and used since": record(func(r *store.TabRecord) { r.Argv = []string{"claude", "--resume", "the-one-before"} }),
		"cleared and gone back": func(t *testing.T, srv *Server, ts *Tabs, id, transcript string) {
			pid := ts.Get(id).Term.ProgramPID()
			for _, e := range []claude.Event{
				{Name: "SessionEnd", Reason: "clear", SessionID: "s-1B1"}, {Name: "SessionStart", Source: "clear", SessionID: "other"},
				{Name: "SessionEnd", Reason: "resume", SessionID: "other"}, {Name: "SessionStart", Source: "resume", SessionID: "s-1B1", TranscriptPath: transcript},
				{Name: "UserPromptSubmit", SessionID: "s-1B1", Prompt: "hi"}, {Name: "Stop", SessionID: "s-1B1"},
			} {
				hookVia(t, srv, id, pid, e)
			}
			ts.update(id, func(r *store.TabRecord) bool {
				c := *r.Claude
				c.Since = time.Now().Add(-2 * time.Hour)
				r.Claude = &c
				return true
			})
		},
		// Claude started a turn itself, or Enter only added a line: what the user
		// typed is still there, though InOut's own note of it has gone.
		"half typed, on screen": func(t *testing.T, srv *Server, _ *Tabs, id, _ string) {
			paint(t, srv, id, rule+"\n❯ and then\n"+rule+"\n  ⏵⏵ auto mode on\n")
		},
		"half typed on a second line": func(t *testing.T, srv *Server, _ *Tabs, id, _ string) {
			paint(t, srv, id, rule+"\n❯ \n  more\n"+rule+"\n  ⏵⏵ auto mode on\n")
		},
		"a background task in its footer": func(t *testing.T, srv *Server, _ *Tabs, id, _ string) {
			paint(t, srv, id, rule+"\n❯ \n"+rule+"\n  ⏵⏵ auto mode on · 1 shell\n")
		},
		"a workflow's agent set a timer": func(t *testing.T, _ *Server, _ *Tabs, _, transcript string) {
			dir := filepath.Join(strings.TrimSuffix(transcript, ".jsonl"), "subagents", "workflows", "wf_1")
			os.MkdirAll(dir, 0o700)
			os.WriteFile(filepath.Join(dir, "agent-1.jsonl"), []byte(line("ScheduleWakeup")), 0o600)
		},
		"its folder gone": record(func(r *store.TabRecord) { r.Cwd = "/no/such/folder" }),
		"text put aside": func(t *testing.T, srv *Server, _ *Tabs, id, _ string) {
			paint(t, srv, id, "› Stashed (ctrl+s to restore)\n"+idleBox)
		},
		"a message queued": func(t *testing.T, srv *Server, _ *Tabs, id, _ string) {
			paint(t, srv, id, "1 message queued\n"+idleBox)
		},
		"running something of its own": func(t *testing.T, _ *Server, ts *Tabs, id, _ string) {
			pid := ts.Get(id).Record.Claude.PID
			was := listProcesses
			listProcesses = func() ([]process, error) {
				return []process{{pid, 1, 2 * time.Hour, "claude"}, {pid + 1, pid, time.Hour, "npm"}}, nil
			}
			t.Cleanup(func() { listProcesses = was })
		},
		"a decision waiting on you": func(_ *testing.T, srv *Server, _ *Tabs, id, _ string) {
			srv.plugMu.Lock()
			defer srv.plugMu.Unlock()
			if srv.attention == nil {
				srv.attention = map[string]map[string]pluginCall{}
			}
			srv.attention[id] = map[string]pluginCall{"decisions": {}}
		},
		"a float open": func(t *testing.T, _ *Server, ts *Tabs, id, _ string) {
			f, err := ts.New("command", ts.Get(id).Record.Cwd, "", []string{"cat"})
			if err != nil {
				t.Fatal(err)
			}
			ts.update(f.Record.ID, func(r *store.TabRecord) bool { r.FloatOf = id; return true })
		},
		"a line on its way into it": func(_ *testing.T, srv *Server, _ *Tabs, id, _ string) {
			srv.input(id, "a line", func(in *tabInput) {
				time.Sleep(700 * time.Millisecond)
				in.withTerm(srv, func(tm *term.Term) { tm.Paste(strings.Replace(idleBox, "❯ ", "❯ half a line", 1)) })
			})
		},
		"a subagent set a timer": func(t *testing.T, _ *Server, _ *Tabs, _, transcript string) {
			dir := filepath.Join(strings.TrimSuffix(transcript, ".jsonl"), "subagents")
			os.MkdirAll(dir, 0o700)
			os.WriteFile(filepath.Join(dir, "agent-1.jsonl"), []byte(line("Monitor")), 0o600)
		},
		"a menu open": func(t *testing.T, srv *Server, _ *Tabs, id, _ string) {
			paint(t, srv, id, "Select model\nEnter to confirm · Esc to exit\n")
		},
		"asked how to resume": func(t *testing.T, srv *Server, _ *Tabs, id, _ string) {
			paint(t, srv, id, "1. Resume from summary\n2. Resume full session as-is\n")
		},
		"finished lately":     record(func(r *store.TabRecord) { r.Claude.Since = later2h().Add(-time.Minute) }),
		"a main agent":        record(func(r *store.TabRecord) { r.Key = "main" }),
		"the harness":         record(func(r *store.TabRecord) { r.Role = "harness" }),
		"no conversation":     record(func(r *store.TabRecord) { r.Claude.Transcript = "/nowhere/x.jsonl" }),
		"a claude in a shell": record(func(r *store.TabRecord) { r.Claude.PID = os.Getpid() }),
		"half typed":          func(_ *testing.T, srv *Server, _ *Tabs, id, _ string) { srv.drafting(id, true) },
		"shown in a window": func(t *testing.T, srv *Server, _ *Tabs, id, _ string) {
			c := pipeClient(t, srv)
			c.hello()
			c.show(id, 80, 24, id)
			eventually(t, 10*time.Second, "the window to show it", func() bool { return srv.shownInWindow(id) })
		},
		"a timer set": func(t *testing.T, _ *Server, _ *Tabs, _, transcript string) {
			os.WriteFile(transcript, []byte(line("Bash")+line("ScheduleWakeup")), 0o600)
		},
		"a watch set": func(t *testing.T, _ *Server, _ *Tabs, _, transcript string) {
			os.WriteFile(transcript, []byte(line("mcp__x__watch")), 0o600)
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, id, transcript := sleeper(t)
			change(t, srv, ts, id, transcript)
			if got := srv.sleepIdle(later2h()); len(got) != 0 || asleep(ts, id) {
				t.Fatalf("put to sleep %v", got)
			}
		})
	}
}

// watcherArgs is Claude Code's own file watcher, and watcherShellOf args in the shell
// it runs that in.
var watcherArgs = []string{"/opt/homebrew/bin/git", "-c", "core.fsmonitor=", "--literal-pathspecs", "-c", "core.hooksPath=/dev/null", "fsmonitor--daemon", "run"}

func watcherShellOf(args ...string) []string {
	return append([]string{"/bin/sh", "-c", watcherShell, "sh"}, args...)
}

// claudeRuns has Claude pid run each command line in under, by process id, whose
// parent is parents's or else Claude, all begun long after it.
func claudeRuns(t *testing.T, pid int, under map[int][]string, parents map[int]int) {
	list, args := listProcesses, processArgs
	t.Cleanup(func() { listProcesses, processArgs = list, args })
	listProcesses = func() ([]process, error) {
		ps := []process{{pid, 1, 30 * time.Hour, "claude"}}
		for id, a := range under {
			parent := pid
			if p, ok := parents[id]; ok {
				parent = p
			}
			command := "gone"
			if len(a) > 0 {
				command = a[0]
			}
			ps = append(ps, process{id, parent, time.Hour, command})
		}
		return ps, nil
	}
	processArgs = func(id int) []string { return under[id] }
}

// A session whose Claude only has its own watcher going sleeps, and wakes in
// its conversation. With a server of the session's going too it stays awake.
func TestClaudesWatcherDoesntKeepASessionAwake(t *testing.T) {
	shell := watcherShellOf(watcherArgs...)
	const sh, git, stopper, dev = 900001, 900002, 900003, 900004
	parents := map[int]int{git: sh, stopper: sh}

	srv, ts, id, _ := sleeper(t)
	pid := ts.Get(id).Record.Claude.PID
	claudeRuns(t, pid, map[int][]string{sh: shell, git: watcherArgs, stopper: shell, dev: {"node", "server.js"}}, parents)
	if got := srv.sleepIdle(later2h()); len(got) != 0 {
		t.Fatalf("with a dev server, put to sleep %v", got)
	}
	claudeRuns(t, pid, map[int][]string{sh: shell, git: watcherArgs, stopper: shell}, parents)
	ts.update(id, func(r *store.TabRecord) bool { r.OutputAt = time.Now().Add(-3 * time.Hour).Unix(); return true })
	if got := srv.sleepIdle(later2h()); !slices.Equal(got, []string{id}) {
		t.Fatalf("with only the watcher, put to sleep %v", got)
	}
	was := awakeArgv
	t.Cleanup(func() { awakeArgv = was })
	resumed := make(chan []string, 1)
	awakeArgv = func(r store.TabRecord) []string {
		resumed <- was(r)
		return []string{"/bin/sh", "-c", drawBox + "; exec cat"}
	}
	srv.wakeAsleep(id)
	select {
	case got := <-resumed:
		if want := []string{"claude", "--resume", "s-1B1"}; !slices.Equal(got, want) {
			t.Errorf("woken with %q, want %q", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("not woken")
	}
	eventually(t, 10*time.Second, "it to be awake", func() bool { return !asleep(ts, id) })
	if idle := time.Since(ts.lastUse(id)); idle > time.Minute {
		t.Errorf("just woken, it looks idle for %v", idle)
	}
}

func TestWhatIsntClaudesWatcher(t *testing.T) {
	const pid, a, b = 10, 11, 12
	other := watcherShellOf(watcherArgs...)
	other[2] += "; npm run dev"
	for name, c := range map[string]struct {
		under   map[int][]string
		parents map[int]int
		want    bool
	}{
		"the watcher with no shell":        {map[int][]string{a: watcherArgs}, nil, false},
		"another git command":              {map[int][]string{a: {"git", "-c", "x=y", "fetch"}}, nil, true},
		"its shell round another command":  {map[int][]string{a: watcherShellOf("npm", "run", "dev")}, nil, true},
		"another fsmonitor command":        {map[int][]string{a: {"git", "fsmonitor--daemon", "start"}}, nil, true},
		"more after it":                    {map[int][]string{a: append(slices.Clone(watcherArgs), "extra")}, nil, true},
		"a shell that does something else": {map[int][]string{a: other}, nil, true},
		"one that can't be read":           {map[int][]string{a: nil}, nil, true},
		"one under a shell of its own":     {map[int][]string{a: {"/bin/zsh"}, b: watcherArgs}, map[int]int{b: a}, true},
		"something under the watcher":      {map[int][]string{a: watcherShellOf(watcherArgs...), b: {"sleep", "9"}}, map[int]int{b: a}, true},
	} {
		claudeRuns(t, pid, c.under, c.parents)
		list, _ := listProcesses()
		if got := startedBySession(list, pid); got != c.want {
			t.Errorf("%s: counts as its work %v, want %v", name, got, c.want)
		}
	}
}

// Something the session started itself is still running; what came up with
// its Claude, and InOut's own, isn't that.
func TestStartedBySession(t *testing.T) {
	h := time.Hour
	base := []process{{1, 0, 100 * h, "launchd"}, {10, 1, 30 * h, "claude --resume x"}, {11, 10, 30*h - 10*time.Second, "node server.js"}, {12, 11, 30*h - 30*time.Second, "helper"},
		{13, 10, h, "/opt/x/inout deliveries watch"}, {20, 1, h, "elsewhere"}}
	if startedBySession(base, 10) {
		t.Error("its MCP servers and InOut's own count as its work")
	}
	if !startedBySession(append(slices.Clone(base), process{14, 12, 5 * h, "npm run dev"}), 10) {
		t.Error("a server it started later doesn't count")
	}
	if !startedBySession(base[:1], 10) {
		t.Error("a Claude that isn't in the list is taken as quiet")
	}
	for in, want := range map[string]time.Duration{"05:09": 5*time.Minute + 9*time.Second, "01:02:03": time.Hour + 2*time.Minute + 3*time.Second, "2-01:00:00": 49 * time.Hour} {
		if got, ok := parseElapsed(in); !ok || got != want {
			t.Errorf("parseElapsed(%q) = %v, %v", in, got, ok)
		}
	}
}

// waitWoken waits for text to be typed into the session that was woken.
func waitWoken(t *testing.T, text string) {
	t.Helper()
	eventually(t, 10*time.Second, "the post to be typed", func() bool {
		return strings.Contains(typed(filepath.Join(os.Getenv("INOUT_STATE_DIR"), "woken")), text)
	})
}

func wakes(t *testing.T, act func(t *testing.T, srv *Server, ts *Tabs, id string)) {
	t.Helper()
	srv, ts, id, _ := sleeper(t)
	wakesInto(t, drawBox+"; "+wokenCat())
	if len(srv.sleepIdle(later2h())) != 1 {
		t.Fatal("it didn't go to sleep")
	}
	act(t, srv, ts, id)
	eventually(t, 15*time.Second, "it to wake", func() bool { return !asleep(ts, id) })
}

func TestShowingWakes(t *testing.T) {
	wakes(t, func(t *testing.T, srv *Server, _ *Tabs, id string) {
		c := pipeClient(t, srv)
		c.hello()
		c.show(id, 80, 24, id)
	})
}

// What is typed as soon as a sleeping tab is opened, before its Claude has been
// started again, goes to that Claude.
func TestTypingAtOnceReachesTheWokenClaude(t *testing.T) {
	wakes(t, func(t *testing.T, srv *Server, ts *Tabs, id string) {
		c := pipeClient(t, srv)
		c.hello()
		c.show(id, 80, 24, id)
		for _, r := range "early" {
			c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &protocol.Key{Code: r, Text: string(r)}})
		}
		c.send(protocol.Message{Type: protocol.TypePaste, Tab: id, Text: "bird\n"})
		waitWoken(t, "early")
		waitWoken(t, "bird")
		if !ts.Get(id).Record.Draft {
			t.Error("not down as half typed")
		}
	})
}

// However long starting its Claude takes, no part of what was typed is lost.
func TestTypingIntoASlowWake(t *testing.T) {
	srv, _, id, _ := sleeper(t)
	wakesInto(t, drawBox+"; "+wokenCat())
	if len(srv.sleepIdle(later2h())) != 1 {
		t.Fatal("it didn't go to sleep")
	}
	// As when another reload of the tab is under way.
	srv.setWakeFact(id, func(f *wakeFacts) { f.Rousing = true })
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &protocol.Key{Code: 'e', Text: "e"}})
	c.send(protocol.Message{Type: protocol.TypePaste, Tab: id, Text: "arly bird\n"})
	time.Sleep(6 * time.Second)
	srv.setWakeFact(id, func(f *wakeFacts) { f.Rousing = false })
	waitWoken(t, "early bird")
}

// What is typed after a wake that failed gets a wait of its own.
func TestTypingAfterAFailedWake(t *testing.T) {
	was := startWait
	startWait = 8 * time.Second
	t.Cleanup(func() { startWait = was })
	srv, _, id, _ := sleeper(t)
	wakesInto(t, drawBox+"; "+wokenCat())
	if len(srv.sleepIdle(later2h())) != 1 {
		t.Fatal("it didn't go to sleep")
	}
	srv.setWakeFact(id, func(f *wakeFacts) { f.Rousing = true }) // nothing can wake it
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.send(protocol.Message{Type: protocol.TypePaste, Tab: id, Text: "lost "})
	time.Sleep(startWait + time.Second)
	srv.setWakeFact(id, func(f *wakeFacts) { f.Rousing = false })
	c.send(protocol.Message{Type: protocol.TypePaste, Tab: id, Text: "later "})
	c.send(protocol.Message{Type: protocol.TypePaste, Tab: id, Text: "bird\n"})
	waitWoken(t, "later bird")
}

// A ctrl+c typed at a sleeping tab wakes it, and doesn't end its Claude.
func TestCtrlCWakes(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	wakesInto(t, "sleep 1; "+drawBox+"; "+wokenCat())
	if len(srv.sleepIdle(later2h())) != 1 {
		t.Fatal("it didn't go to sleep")
	}
	c := pipeClient(t, srv)
	c.hello()
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &protocol.Key{Code: 'c', Mod: int(uv.ModCtrl)}})
	eventually(t, 15*time.Second, "it to wake", func() bool { return ts.Get(id) == nil || atEmptyPrompt(srv.screen(id)) })
	if ts.Get(id) == nil {
		t.Fatal("the tab closed")
	}
}

func TestAPostWakesASleepingSessionAndIsTypedOnceItIsBack(t *testing.T) {
	var srv *Server
	var ts *Tabs
	var id string
	var p work.Post
	wakes(t, func(t *testing.T, s *Server, tabs *Tabs, tab string) {
		srv, ts, id = s, tabs, tab
		var err error
		if p, err = srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "contract", Text: "It returns 409.", Affects: []string{"1B"}}); err != nil {
			t.Fatal(err)
		}
	})
	if len(notes(t)) != 0 {
		t.Fatal("it says it was woken for the post before its Claude is back")
	}
	hookVia(t, srv, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	waitWoken(t, wakeText(p))
}

func TestAPostToAllLeavesItAsleep(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	srv.sleepIdle(later2h())
	if _, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "note", Text: "Hello", Affects: []string{"all"}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if !asleep(ts, id) {
		t.Fatal("it woke")
	}
}

func TestTypingWakesAndSaysToTryAgain(t *testing.T) {
	wakes(t, func(t *testing.T, srv *Server, ts *Tabs, id string) {
		main, _ := sessionTab(t, ts, os.TempDir(), "main", claude.Working)
		ts.update(id, func(r *store.TabRecord) bool {
			r.OpenedBy = &store.Opener{Tab: main, Session: "s-main"}
			return true
		})
		withSession(ts, main, "s-main")
		if _, fail := opCall(t, srv, "send-tab", main, map[string]any{"id": id, "text": "hi", "enter": true}); !strings.Contains(fail, "asleep") {
			t.Fatalf("send-tab gave %q", fail)
		}
	})
}

func TestAVisibleDeliveryWakes(t *testing.T) {
	wakes(t, func(t *testing.T, srv *Server, _ *Tabs, id string) {
		if _, err := callAs(t, srv, "fake", "claude/deliver", json.RawMessage(`{"tab":"`+id+`","id":"d1","text":"Answered","visible":true}`)); err != nil {
			t.Fatal(err)
		}
	})
}

// Claude's own question about resuming a long conversation is flagged, and a
// post isn't typed into it.
func TestAWakeIsntTypedIntoTheResumeQuestion(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	// It is quiet for a while before it asks, as a Claude that is loading is.
	wakesInto(t, "sleep 2; echo '1. Resume from summary (recommended)'; echo '2. Resume full session as-is'; read x; "+drawBox+"; "+wokenCat())
	srv.sleepIdle(later2h())
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "contract", Text: "It returns 409.", Affects: []string{"1B"}})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 15*time.Second, "the flag", func() bool {
		r := ts.Get(id).Record
		return r.Claude != nil && r.Claude.Look != ""
	})
	hookVia(t, srv, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	time.Sleep(2500 * time.Millisecond)
	if typed(filepath.Join(os.Getenv("INOUT_STATE_DIR"), "woken")) != "" {
		t.Fatal("the post was typed into the question")
	}
	if err := srv.typeInto(id, "text", true); err == nil {
		t.Fatal("an agent typed into the question")
	}
	ts.Get(id).Term.SendKey(uv.Key{Code: uv.KeyEnter}) // the user answers it
	waitWoken(t, wakeText(p))
}

// toldFile is where slowSleeper's Claude writes, as it is told to end, how
// many lines of the saved tabs say a program is being replaced.
func toldFile() string { return filepath.Join(os.Getenv("INOUT_STATE_DIR"), "told") }

// slowSleeper is a sleeper whose Claude takes a moment to end, being put to
// sleep now. slept is closed once sleepIdle is done.
func slowSleeper(t *testing.T, takes string) (srv *Server, ts *Tabs, id string, slept chan struct{}) {
	t.Helper()
	srv, ts, old, transcript := sleeper(t)
	from := ts.Get(old).Record
	ts.Close(old)
	told := toldFile()
	tab, err := ts.New("command", from.Cwd, "1B1", []string{"/bin/sh", "-c", "trap 'grep -c replacing " + paths.Tabs() + " > " + told + "; sleep " + takes + "; exit' HUP; " + drawBox + "; while :; do sleep 0.05; done"})
	if err != nil {
		t.Fatal(err)
	}
	id = tab.Record.ID
	eventually(t, 10*time.Second, "its screen", func() bool { return atEmptyPrompt(srv.screen(id)) })
	ts.update(id, func(r *store.TabRecord) bool {
		r.Kind, r.ProjectID, r.Key, r.Title, r.ClaudeSession, r.Argv = "claude", from.ProjectID, from.Key, from.Title, "s-1B1", from.Argv
		r.Claude = &claude.Session{ID: "s-1B1", PID: tab.Term.ProgramPID(), State: claude.Done, Transcript: transcript, Since: time.Now().Add(-2 * time.Hour)}
		return true
	})
	slept = make(chan struct{})
	var put []string // what sleepIdle gave, once slept is closed
	go func() {
		put = srv.sleepIdle(later2h())
		close(slept)
	}()
	// This has timed out twice, on 24 December, and nobody knows why. So it says
	// what it can: its processes are looked at before the holder would kill them.
	asked, early := time.Now(), ""
	for {
		if b, _ := os.ReadFile(told); len(b) > 0 {
			return srv, ts, id, slept
		}
		if early == "" && time.Since(asked) > 2*time.Second {
			out, err := exec.Command("ps", "-o", "pid,ppid,stat,etime,command", "-g", strconv.Itoa(tab.Term.ProgramPID())).CombinedOutput()
			early = fmt.Sprintf("after %.1f s its record had replacing %q, and its processes were (%v)\n%s", time.Since(asked).Seconds(), ts.Get(id).Record.Replacing, err, out)
		}
		if time.Since(asked) > 10*time.Second {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	went := "sleepIdle is still going"
	select {
	case <-slept:
		went = fmt.Sprintf("sleepIdle put %v to sleep", put)
	default:
	}
	_, err = os.Stat(told)
	var stacks bytes.Buffer
	pprof.Lookup("goroutine").WriteTo(&stacks, 1)
	t.Fatalf("its Claude wasn't told to end in 10 s: %s; the file it writes is there: %v; asleep %v\n%s\n%s", went, err == nil, asleep(ts, id), early, stacks.String())
	return nil, nil, "", nil
}

// InOut stopping while a session is going to sleep leaves it for the next
// server to bring back, whether its Claude has ended by then or not.
func TestStoppingWhileGoingToSleepKeepsTheTab(t *testing.T) {
	for name, takes := range map[string]string{"ended by then": "0.2", "not yet": "3"} {
		t.Run(name, func(t *testing.T) {
			_, ts, id, slept := slowSleeper(t, takes)
			exactClaude(t, t.TempDir())
			pid := ts.Get(id).Term.ProgramPID()
			ts.DetachAll()
			<-slept
			if takes == "0.2" {
				eventually(t, 10*time.Second, "its Claude to end", func() bool { return !proc.Alive(pid) })
			}
			_, second := startAgain(t)
			eventually(t, 20*time.Second, "the session to be resumed", func() bool {
				tab := second.Get(id)
				return tab != nil && tab.Record.Replacing == "" && tab.Record.Kind == "claude" && slices.Contains(tab.Record.Argv, "s-1B1")
			})
		})
	}
}

// A post that comes while the Claude is ending wakes the session after.
func TestAPostWhileGoingToSleepWakesIt(t *testing.T) {
	srv, ts, id, slept := slowSleeper(t, "1")
	wakesInto(t, drawBox+"; "+wokenCat())
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "contract", Text: "It returns 409.", Affects: []string{"1B"}})
	if err != nil {
		t.Fatal(err)
	}
	if n := notes(t); len(n) != 0 {
		t.Fatalf("it says %v of a Claude that is ending", n)
	}
	<-slept
	eventually(t, 15*time.Second, "it to wake", func() bool { r := ts.Get(id).Record; return r.Waking && !r.Asleep })
	hookVia(t, srv, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	waitWoken(t, wakeText(p))
}

// A server that takes over while a session is waking still knows it is, and
// types what waits once it is up.
func TestASwapWhileWakingKeepsWaking(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	wakesInto(t, drawBox+"; "+wokenCat())
	srv.sleepIdle(later2h())
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "contract", Text: "It returns 409.", Affects: []string{"1B"}})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 15*time.Second, "it to wake", func() bool { return ts.Get(id).Record.Waking })
	ts.DetachAll()
	srv2, second := startAgain(t)
	go srv2.readEvents()
	eventually(t, 20*time.Second, "the tab", func() bool { return second.Get(id) != nil })
	if srv2.up(id) {
		t.Fatal("the next server takes it as up")
	}
	hookVia(t, srv2, id, second.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	waitWoken(t, wakeText(p))
}

// A window already on a sleeping tab when it is brought back wakes it.
func TestAWindowThereFirstWakes(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	wakesInto(t, drawBox+"; exec cat")
	srv.sleepIdle(later2h())
	ts.DetachAll()
	ws, records, err := loadState(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	second := newTabs(t)
	records = prepareStart(second, records)
	srv2 := newServer(second, "test")
	t.Cleanup(srv2.close)
	srv2.work = ws
	go srv2.readEvents()
	c := pipeClient(t, srv2)
	c.hello()
	c.show(id, 80, 24, id)
	time.Sleep(time.Second)
	second.restore(records)
	eventually(t, 20*time.Second, "it to wake", func() bool { tab := second.Get(id); return tab != nil && !tab.Record.Asleep })
}

// While it sleeps the tab keeps its name, and typing it into fails.
func TestAsleepItKeepsItsNameAndTakesNoText(t *testing.T) {
	wakes(t, func(t *testing.T, srv *Server, ts *Tabs, id string) {
		name := ts.Get(id).Record.Name
		ts.refreshInfo(id, ts.Get(id).Term)
		if got := ts.Get(id).Record.Name; got != name {
			t.Errorf("called %q asleep, was %q", got, name)
		}
		if err := srv.typeInto(id, "hi", true); err != errAsleep {
			t.Fatalf("typing gave %v", err)
		}
	})
}

// A session closed while it goes to sleep stays closed when InOut stops
// meanwhile, before the close or after it.
func TestCloseAfterSwapMidSleep(t *testing.T) {
	_, ts, id, slept := slowSleeper(t, "2")
	exactClaude(t, t.TempDir())
	ts.DetachAll()
	<-slept
	_, second := startAgain(t)
	if second.Get(id) == nil {
		t.Fatal("not back")
	}
	second.Close(id)
	time.Sleep(6 * time.Second)
	if tab := second.Get(id); tab != nil {
		t.Fatalf("closed, but it's there again running %v", tab.Record.Argv)
	}
}

func TestCloseThenSwapMidSleep(t *testing.T) {
	_, ts, id, slept := slowSleeper(t, "1")
	exactClaude(t, t.TempDir())
	ts.Close(id)
	ts.DetachAll()
	<-slept
	time.Sleep(3 * time.Second)
	_, second := startAgain(t)
	time.Sleep(2 * time.Second)
	if tab := second.Get(id); tab != nil {
		t.Fatalf("closed, but the next server has it running %v", tab.Record.Argv)
	}
}

// A server that dies once the waiting program is there, before that is saved,
// leaves the tab to be started again.
func TestCrashBeforeAsleepIsSaved(t *testing.T) {
	_, ts, id, slept := slowSleeper(t, "1")
	time.Sleep(400 * time.Millisecond)
	was, err := os.ReadFile(paths.Tabs())
	if err != nil || !strings.Contains(string(was), "replacing") {
		t.Fatal("no mark saved", err)
	}
	<-slept
	if !asleep(ts, id) {
		t.Fatal("not asleep")
	}
	ts.DetachAll()
	os.WriteFile(paths.Tabs(), was, 0o600)
	srv2, second := startAgain(t)
	go srv2.readEvents()
	exactClaude(t, t.TempDir())
	c := pipeClient(t, srv2)
	c.hello()
	c.show(id, 80, 24, id)
	time.Sleep(8 * time.Second)
	tab := second.Get(id)
	if tab == nil {
		t.Fatal("gone")
	}
	r := tab.Record
	t.Logf("kind=%s asleep=%v replacing=%v waking=%v resume=%q argv=%v screen=%q", r.Kind, r.Asleep, r.Replacing, r.Waking, r.Resume, r.Argv, lastLines(tab.Term, 3))
	if strings.Contains(lastLines(tab.Term, 24), "Asleep since") {
		t.Fatal("shown for 8s and it never woke")
	}
}

// The mark is saved before the Claude is told to end.
func TestTheMarkIsSavedBeforeItEnds(t *testing.T) {
	slowSleeper(t, "0.2")
	if b, _ := os.ReadFile(toldFile()); strings.TrimSpace(string(b)) == "0" {
		t.Fatal("told to end with no mark saved")
	}
}

// A server that stops after saving the mark and before telling the Claude to
// end leaves it running, and the next one leaves it be.
func TestAMarkOnAClaudeNeverToldToEndGoes(t *testing.T) {
	was := restartKillAfter
	restartKillAfter = 300 * time.Millisecond
	t.Cleanup(func() { restartKillAfter = was })
	_, ts, id, _ := sleeper(t)
	pid := ts.Get(id).Term.ProgramPID()
	ts.update(id, func(r *store.TabRecord) bool { r.Replacing = store.ReplacingDone; return true })
	ts.DetachAll()
	srv2, second := startAgain(t)
	go srv2.readEvents()
	eventually(t, 15*time.Second, "the mark to go", func() bool { tab := second.Get(id); return tab != nil && tab.Record.Replacing == "" })
	if tab := second.Get(id); tab.Term.ProgramPID() != pid || !proc.Alive(pid) || tab.Record.Asleep {
		t.Fatalf("its Claude was changed: %+v", tab.Record)
	}
}

// A plugin's text for a session going to sleep isn't given to the Claude that
// is ending, and wakes the session after.
func TestADeliveryWhileGoingToSleepWakesIt(t *testing.T) {
	wakesInto(t, drawBox+"; exec cat")
	srv, ts, id, slept := slowSleeper(t, "1")
	watching(t, srv, id, "s-1B1")
	if _, err := callAs(t, srv, "fake", "claude/deliver", json.RawMessage(`{"tab":"`+id+`","id":"d1","text":"Answered","visible":true}`)); err != nil {
		t.Fatal(err)
	}
	if !srv.deliveries.hasVisible(id) {
		t.Fatal("given to the watcher of a Claude that is ending")
	}
	<-slept
	eventually(t, 15*time.Second, "it to wake", func() bool { return ts.Get(id).Record.Waking })
	hookVia(t, srv, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	if !srv.deliveries.hasVisible(id) {
		t.Fatal("its first hook took it, which starts nothing")
	}
}

// A post that comes as a session goes to sleep is typed by the next server
// when InOut stops before that is done.
func TestPostThenStopMidSleep(t *testing.T) {
	srv, ts, id, slept := slowSleeper(t, "2")
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"+drawBox+"\nexec cat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	if _, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "contract", Text: "It returns 409.", Affects: []string{"1B"}}); err != nil {
		t.Fatal(err)
	}
	ts.DetachAll()
	<-slept
	srv2, second := startAgain(t)
	go srv2.readEvents()
	eventually(t, 20*time.Second, "resumed", func() bool { tab := second.Get(id); return tab != nil && tab.Record.Replacing == "" })
	hookVia(t, srv2, id, second.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	eventually(t, 10*time.Second, "the post to be typed", func() bool { return len(notes(t)) > 0 })
}

// With the setting off, words on a session's screen stop nothing.
func TestScreenTextDoesntStopAWake(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	cfg := ts.cfg()
	cfg.SleepAfterHours = 0
	ts.setSettings(cfg)
	ts.Get(id).Term.Paste("I fixed it: \"Resume from summary\" and \"Resume full session\" are matched.\n")
	time.Sleep(500 * time.Millisecond)
	if _, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "contract", Text: "It returns 409.", Affects: []string{"1B"}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if len(notes(t)) == 0 {
		t.Fatal("not woken")
	}
}

// A restart of InOut doesn't make an idle session look used.
func TestARestartKeepsHowLongItWasIdle(t *testing.T) {
	_, ts, id, _ := sleeper(t)
	ts.update(id, func(r *store.TabRecord) bool { r.OutputAt = time.Now().Add(-3 * time.Hour).Unix(); return true })
	ts.DetachAll()
	srv2, second := startAgain(t)
	eventually(t, 10*time.Second, "the tab", func() bool { return second.Get(id) != nil && atEmptyPrompt(srv2.screen(id)) })
	cfg := second.cfg()
	cfg.SleepAfterHours = 1
	second.setSettings(cfg)
	if got := srv2.sleepIdle(time.Now()); !slices.Equal(got, []string{id}) {
		t.Fatalf("put to sleep %v", got)
	}
}

// Nor does what a program draws again because InOut reloaded, resized or
// recoloured the tab, or A looked at it. Its own output and typing do.
func TestOnlyOutputAndTypingAreUse(t *testing.T) {
	for name, c := range map[string]struct {
		first func(*testing.T, *Server, string)
		used  bool
	}{
		"reloaded": {func(t *testing.T, srv *Server, id string) {
			old := srv.tabs.Get(id).Term
			nc, err := net.Dial("unix", paths.HolderSocket(id)) // takes the holder from the server, as a reload does
			if err != nil {
				t.Fatal(err)
			}
			nc.Close()
			eventually(t, 10*time.Second, "the tab again", func() bool { return srv.tabs.Get(id).Term != old })
		}, false},
		"resized": {func(t *testing.T, srv *Server, id string) {
			done := make(chan struct{})
			srv.resize(id, 91, 31, func() { close(done) })
			<-done
		}, false},
		"looked at": {func(t *testing.T, srv *Server, id string) {
			srv.focusReport(id, true)
			done := make(chan struct{})
			srv.input(id, "a test", func(*tabInput) { close(done) })
			<-done
		}, false},
		"recoloured": {func(t *testing.T, srv *Server, _ string) { srv.tellTheme(!themeNow().Light) }, false},
		"left alone": {func(*testing.T, *Server, string) {}, true},
		"typed in after a resize": {func(t *testing.T, srv *Server, id string) {
			done := make(chan struct{})
			srv.resize(id, 91, 31, func() { close(done) })
			<-done
			srv.tabs.keyed(id)
		}, true},
		"typed in by an agent after a resize": {func(t *testing.T, srv *Server, id string) {
			done := make(chan struct{})
			srv.resize(id, 91, 31, func() { close(done) })
			<-done
			done = make(chan struct{})
			srv.input(id, "a test", func(in *tabInput) { in.typeText(srv, "/compact", true); close(done) })
			<-done
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, id, _ := sleeper(t)
			quiet := func() {
				t.Helper()
				eventually(t, 10*time.Second, "its output to stop", func() bool { return time.Since(ts.Get(id).LastOutput) > 300*time.Millisecond })
			}
			quiet()
			ts.mu.Lock()
			ts.tabs[id].redrawn = time.Now().Add(-time.Hour)
			ts.tabs[id].tab.Record.OutputAt = time.Now().Add(-3 * time.Hour).Unix()
			ts.mu.Unlock()
			c.first(t, srv, id)
			paint(t, srv, id, "\nnew words\n"+idleBox)
			eventually(t, 5*time.Second, "the output", func() bool { return slices.Contains(srv.screen(id), "new words") })
			quiet()
			if got := len(srv.sleepIdle(time.Now())) == 0; got != c.used {
				t.Errorf("stays awake: %v, want %v", got, c.used)
			}
		})
	}
}

// dropWhileEnding drops the server's connection to tab id's holder once its
// program has been told to end, and lets the server look again only when that
// has gone.
func dropWhileEnding(t *testing.T, ts *Tabs, id string) {
	pid := ts.Get(id).Term.ProgramPID()
	ts.mu.Lock()
	ts.reconnecting = func(string) {
		for deadline := time.Now().Add(10 * time.Second); (proc.Alive(pid) || answers(paths.HolderSocket(id))) && time.Now().Before(deadline); {
			time.Sleep(20 * time.Millisecond)
		}
	}
	ts.mu.Unlock()
	nc, err := net.Dial("unix", paths.HolderSocket(id))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nc.Close() })
}

// One asleep whose folder has gone, one inside its repo's main folder, wakes in
// that, and says so: it's on the same branch there. See
// TestNothingWakesASessionWhoseWorktreeHasGone for a worktree.
func TestWakingInTheMainFolder(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	wakesInto(t, drawBox+"; exec cat")
	srv.sleepIdle(later2h())
	repo, _ := goneWorktree(t, t.TempDir())
	gone := filepath.Join(repo, "kiln-fix")
	ts.update(id, func(r *store.TabRecord) bool { r.Cwd, r.Repo = gone, repo; return true })
	c := pipeClient(t, srv)
	c.hello()
	srv.wakeAsleep(id)
	c.next("where it woke", func(m protocol.Message) bool {
		return m.Type == protocol.TypeToast && strings.HasSuffix(m.Text, "kiln-fix has gone, so it woke in "+tildePath(repo, os.Getenv("HOME")))
	})
	if r := ts.Get(id).Record; r.Cwd != repo || r.Repo != repo {
		t.Errorf("it woke in %q of %q, want %q", r.Cwd, r.Repo, repo)
	}
}

// A holder's connection that drops while its Claude is ending doesn't leave
// the sleep, or a reload, waiting for ever.
func TestADroppedConnectionWhileGoingToSleep(t *testing.T) {
	_, ts, id, slept := slowSleeper(t, "1")
	dropWhileEnding(t, ts, id)
	select {
	case <-slept:
	case <-time.After(20 * time.Second):
		t.Fatal("still waiting")
	}
	eventually(t, 5*time.Second, "it to be asleep", func() bool { return asleep(ts, id) })
}

// A server that dies once a session's Claude has started again, before that
// is saved, leaves the next to find it running, and not to end it.
func TestACrashAsItWakesLeavesItsClaudeRunning(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	wakesInto(t, drawBox+"; exec cat")
	srv.sleepIdle(later2h())
	srv.wakeAsleep(id)
	eventually(t, 15*time.Second, "it to wake", func() bool { return ts.Get(id).Record.Waking })
	pid := ts.Get(id).Term.ProgramPID()
	ts.update(id, func(r *store.TabRecord) bool {
		r.Asleep, r.Waking, r.Replacing, r.Argv = true, false, store.ReplacingDone, asleepArgv
		return true
	})
	ts.DetachAll()
	srv2, second := startAgain(t)
	go srv2.readEvents()
	c := pipeClient(t, srv2)
	c.hello()
	eventually(t, 10*time.Second, "the tab", func() bool { return second.Get(id) != nil })
	c.show(id, 80, 24, id)
	eventually(t, 10*time.Second, "it to be up", func() bool { r := second.Get(id).Record; return !r.Asleep && r.Replacing == "" })
	time.Sleep(time.Second)
	if got := second.Get(id).Term.ProgramPID(); got != pid || !proc.Alive(pid) {
		t.Fatalf("its Claude %d was ended for %d", pid, got)
	}
	if argv := second.Get(id).Record.Argv; slices.Equal(argv, asleepArgv) {
		t.Fatal("it is still down as running the waiting program")
	}
}

// A woken Claude that never reaches its prompt is flagged, and one whose
// status line names something in the background is still up.
func TestAWokenClaudeNotAtItsPromptIsFlagged(t *testing.T) {
	was := wakeLimit
	wakeLimit = time.Second
	t.Cleanup(func() { wakeLimit = was })
	srv, ts, id, _ := sleeper(t)
	wakesInto(t, "echo something else; exec cat")
	srv.sleepIdle(later2h())
	srv.wakeAsleep(id)
	eventually(t, 15*time.Second, "it to be flagged", func() bool {
		c := ts.Get(id).Record.Claude
		return ts.Get(id).Record.Waking && c != nil && c.Look != ""
	})
	if on := []string{rule + " Builder ─", "❯", rule, "in ~/app on git:(fix/background-sync)", "⏵⏵ auto mode on"}; !atEmptyPrompt(on) || atRest(on) {
		t.Fatal("a branch's name keeps it from being up, or doesn't keep it awake")
	}
}

// One with something half typed in it is at its prompt.
func TestAWokenClaudeWithADraftIsntFlagged(t *testing.T) {
	was := wakeLimit
	wakeLimit = 3 * time.Second
	t.Cleanup(func() { wakeLimit = was })
	srv, ts, id, _ := sleeper(t)
	wakesInto(t, strings.Replace(drawBox, "❯", "❯ half typed", 1)+"; exec cat")
	srv.sleepIdle(later2h())
	srv.wakeAsleep(id)
	eventually(t, 10*time.Second, "it to be started", func() bool { return !asleep(ts, id) })
	time.Sleep(wakeLimit + 2*time.Second)
	if !strings.Contains(strings.Join(srv.screen(id), "\n"), "❯ half typed") {
		t.Fatal("the box isn't on screen")
	}
	if c := ts.Get(id).Record.Claude; c.Look != "" {
		t.Errorf("flagged with %q", c.Look)
	}
}

// A post isn't typed before the woken Claude's first hook, which says which
// process it is, and isn't lost for having come before it.
func TestAPostWaitsForTheFirstHook(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	wakesInto(t, drawBox+"; "+wokenCat())
	srv.sleepIdle(later2h())
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "contract", Text: "It returns 409.", Affects: []string{"1B"}})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 15*time.Second, "it to wake", func() bool { return ts.Get(id).Record.Waking && atEmptyPrompt(srv.screen(id)) })
	time.Sleep(2 * time.Second)
	hookVia(t, srv, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	waitWoken(t, wakeText(p))
}

// A post that comes to the next server while the Claude an earlier one told
// to end is still ending waits for the one that is started in its place.
func TestAPostAfterASwapMidSleepWaits(t *testing.T) {
	_, ts, id, slept := slowSleeper(t, "3")
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"+drawBox+"\n"+wokenCat()+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	pid := ts.Get(id).Term.ProgramPID()
	ts.DetachAll()
	<-slept
	srv2, second := startAgain(t)
	go srv2.readEvents()
	eventually(t, 5*time.Second, "the tab", func() bool { return second.Get(id) != nil })
	if !proc.Alive(pid) || srv2.up(id) {
		t.Fatalf("alive %v, up %v", proc.Alive(pid), srv2.up(id))
	}
	p, err := srv2.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "contract", Text: "It returns 409.", Affects: []string{"1B"}})
	if err != nil {
		t.Fatal(err)
	}
	if n := notes(t); len(n) != 0 {
		t.Fatalf("typed into the one that is ending: %v", n)
	}
	eventually(t, 20*time.Second, "it to be started again", func() bool { return second.Get(id).Record.Waking })
	hookVia(t, srv2, id, second.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	waitWoken(t, wakeText(p))
}

// A session that is closing isn't put to sleep, which would bring it back.
func TestAClosingSessionIsntPutToSleep(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	ts.mu.Lock()
	ts.tabs[id].hungUp = true // as CloseFor leaves it until its program ends
	ts.mu.Unlock()
	if got := srv.sleepIdle(later2h()); len(got) != 0 {
		t.Fatalf("put to sleep %v", got)
	}
}

// A holder that dies while its Claude is ending doesn't stop every other
// session from sleeping.
func TestAHolderLostWhileGoingToSleep(t *testing.T) {
	_, ts, id, slept := slowSleeper(t, "3")
	exactClaude(t, t.TempDir())
	if err := syscall.Kill(proc.Parent(ts.Get(id).Term.ProgramPID()), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	select {
	case <-slept:
	case <-time.After(20 * time.Second):
		t.Fatal("still waiting")
	}
}

// A save that comes after the tabs were handed over doesn't write none.
func TestASaveAfterDetachKeepsTheTabs(t *testing.T) {
	_, ts, id, _ := sleeper(t)
	ts.DetachAll()
	ts.save()
	if b, _ := os.ReadFile(paths.Tabs()); !strings.Contains(string(b), id) {
		t.Fatalf("the tabs were lost: %s", b)
	}
}

// A post still reaches a woken Claude whose first hook was lost.
func TestAWokenClaudeWithNoHookGetsItsPost(t *testing.T) {
	was := hookLimit
	hookLimit = time.Second
	t.Cleanup(func() { hookLimit = was })
	srv, _, _, _ := sleeper(t)
	wakesInto(t, drawBox+"; "+wokenCat())
	srv.sleepIdle(later2h())
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "contract", Text: "It returns 409.", Affects: []string{"1B"}})
	if err != nil {
		t.Fatal(err)
	}
	waitWoken(t, wakeText(p))
}

// Claude's own hint in its empty box, drawn faint, isn't something typed.
func TestAHintInTheBoxIsntTyped(t *testing.T) {
	srv, _, id, _ := sleeper(t)
	hinted := strings.Replace(idleBox, "❯ ", "❯ \x1b[2mTry fixing the tests\x1b[0m", 1)
	wakesInto(t, "printf '%s' '"+hinted+"'; exec cat")
	srv.sleepIdle(later2h())
	srv.wakeAsleep(id)
	eventually(t, 15*time.Second, "its hint to be drawn", func() bool {
		return strings.Contains(lastLines(srv.tabs.Get(id).Term, 24), "Try fixing")
	})
	if !atEmptyPrompt(srv.screen(id)) {
		t.Fatalf("not taken as empty: %q", srv.screen(id))
	}
}

// send_to_tab on a sleeping session wakes it and says to try again.
func TestSendToTabWakesASleepingSession(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	wakesInto(t, drawBox+"; exec cat")
	caller, err := ts.New("command", ts.Get(id).Record.Cwd, "", []string{"cat"})
	if err != nil {
		t.Fatal(err)
	}
	ts.update(caller.Record.ID, func(r *store.TabRecord) bool { r.Claude = &claude.Session{ID: "c-1"}; return true })
	ts.update(id, func(r *store.TabRecord) bool {
		r.OpenedBy = &store.Opener{Tab: caller.Record.ID, Session: "c-1"}
		return true
	})
	srv.sleepIdle(later2h())
	if err := srv.typeFor(caller.Record.ID, id, "hi", true); !errors.Is(err, errAsleep) {
		t.Fatalf("got %v", err)
	}
	eventually(t, 15*time.Second, "it to wake", func() bool { return ts.Get(id).Record.Waking })
}
