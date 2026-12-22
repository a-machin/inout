package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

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
		return true
	})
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
		r.Claude = &c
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
		"working":             record(func(r *store.TabRecord) { r.Claude.State = claude.Working }),
		"waiting on you":      record(func(r *store.TabRecord) { r.Claude.State = claude.NeedsYou }),
		"flagged":             record(func(r *store.TabRecord) { r.Claude.Look = "Which region?" }),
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

// Something the session started itself is still running; what came up with
// its Claude, and InOut's own, isn't that.
func TestStartedBySession(t *testing.T) {
	h := time.Hour
	base := []process{{1, 0, 100 * h, "launchd"}, {10, 1, 30 * h, "claude --resume x"}, {11, 10, 30*h - time.Minute, "node server.js"}, {12, 11, 30*h - 2*time.Minute, "helper"},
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
	was := awakeArgv
	awakeArgv = func(store.TabRecord) []string { return []string{"/bin/sh", "-c", "exec cat > " + filepath.Join(os.Getenv("INOUT_STATE_DIR"), "woken")} }
	t.Cleanup(func() { awakeArgv = was })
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
	was := awakeArgv
	awakeArgv = func(store.TabRecord) []string {
		return []string{"/bin/sh", "-c", "echo '1. Resume from summary (recommended)'; read x; printf '\\033[2J\\033[H'; exec cat > " + filepath.Join(os.Getenv("INOUT_STATE_DIR"), "woken")}
	}
	t.Cleanup(func() { awakeArgv = was })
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
	srv.typeInto(id, "2", true)
	waitWoken(t, wakeText(p))
}
