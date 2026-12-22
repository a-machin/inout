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
	uv "github.com/charmbracelet/ultraviolet"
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
		r.Argv = []string{"claude", "--session-id", c.ID}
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
		"cleared and gone back": func(t *testing.T, srv *Server, ts *Tabs, id, _ string) {
			pid := ts.Get(id).Term.ProgramPID()
			for _, e := range []claude.Event{{Name: "SessionStart", Source: "clear", SessionID: "other"}, {Name: "SessionStart", Source: "resume", SessionID: "s-1B1"}} {
				hookVia(t, srv, id, pid, e)
			}
		},
		"a menu open": func(t *testing.T, _ *Server, ts *Tabs, id, _ string) {
			ts.Get(id).Term.Paste("Select model\nEnter to confirm · Esc to exit\n")
			eventually(t, 5*time.Second, "the menu", func() bool { return strings.Contains(lastLines(ts.Get(id).Term, 50), "Esc to exit") })
		},
		"asked how to resume": func(t *testing.T, _ *Server, ts *Tabs, id, _ string) {
			ts.Get(id).Term.Paste("1. Resume from summary\n2. Resume full session as-is\n")
			eventually(t, 5*time.Second, "the question", func() bool { return strings.Contains(lastLines(ts.Get(id).Term, 50), "full session") })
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
	was := awakeArgv
	awakeArgv = func(store.TabRecord) []string {
		return []string{"/bin/sh", "-c", "exec cat > " + filepath.Join(os.Getenv("INOUT_STATE_DIR"), "woken")}
	}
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
		return []string{"/bin/sh", "-c", "echo '1. Resume from summary (recommended)'; echo '2. Resume full session as-is'; read x; printf '\\033[2J\\033[H'; exec cat > " + filepath.Join(os.Getenv("INOUT_STATE_DIR"), "woken")}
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
	if err := srv.typeInto(id, "text", true); err == nil {
		t.Fatal("an agent typed into the question")
	}
	ts.Get(id).Term.SendKey(uv.Key{Code: uv.KeyEnter}) // Ash answers it
	waitWoken(t, wakeText(p))
}

// slowSleeper is a sleeper whose Claude takes a moment to end, being put to
// sleep now. slept is closed once sleepIdle is done.
func slowSleeper(t *testing.T, takes string) (srv *Server, ts *Tabs, id string, slept chan struct{}) {
	t.Helper()
	srv, ts, old, transcript := sleeper(t)
	from := ts.Get(old).Record
	ts.Close(old)
	tab, err := ts.New("command", from.Cwd, "1B1", []string{"/bin/sh", "-c", "trap 'sleep " + takes + "; exit' HUP; while :; do sleep 0.05; done"})
	if err != nil {
		t.Fatal(err)
	}
	id = tab.Record.ID
	time.Sleep(300 * time.Millisecond) // its trap
	ts.update(id, func(r *store.TabRecord) bool {
		r.Kind, r.ProjectID, r.Key, r.Title, r.ClaudeSession, r.Argv = "claude", from.ProjectID, from.Key, from.Title, "s-1B1", from.Argv
		r.Claude = &claude.Session{ID: "s-1B1", PID: tab.Term.ProgramPID(), State: claude.Done, Transcript: transcript, Since: time.Now().Add(-2 * time.Hour)}
		return true
	})
	slept = make(chan struct{})
	go func() {
		srv.sleepIdle(later2h())
		close(slept)
	}()
	eventually(t, 10*time.Second, "its Claude to be told to end", func() bool { return ts.Get(id).Record.Replacing })
	return srv, ts, id, slept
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
				return tab != nil && !tab.Record.Replacing && tab.Record.Kind == "claude" && slices.Contains(tab.Record.Argv, "s-1B1")
			})
		})
	}
}

// A post that comes while the Claude is ending wakes the session after.
func TestAPostWhileGoingToSleepWakesIt(t *testing.T) {
	was := awakeArgv
	awakeArgv = func(store.TabRecord) []string {
		return []string{"/bin/sh", "-c", "exec cat > " + filepath.Join(os.Getenv("INOUT_STATE_DIR"), "woken")}
	}
	t.Cleanup(func() { awakeArgv = was })
	srv, ts, id, slept := slowSleeper(t, "1")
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
	was := awakeArgv
	awakeArgv = func(store.TabRecord) []string {
		return []string{"/bin/sh", "-c", "exec cat > " + filepath.Join(os.Getenv("INOUT_STATE_DIR"), "woken")}
	}
	t.Cleanup(func() { awakeArgv = was })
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
	was := awakeArgv
	awakeArgv = func(store.TabRecord) []string { return []string{"/bin/sh", "-c", "exec cat"} }
	t.Cleanup(func() { awakeArgv = was })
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
