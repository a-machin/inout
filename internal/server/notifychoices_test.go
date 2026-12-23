package server

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// choose changes the notification settings ts goes by.
func choose(ts *Tabs, change func(*settings.Notifications)) {
	set := ts.cfg()
	change(&set.Notifications)
	ts.setSettings(set)
}

// atTime is a server whose clock is clk.
func atTime(clk *fakeClock) func(*Server) { return func(s *Server) { s.clock = clk.now } }

func noon() *fakeClock { return &fakeClock{t: time.Date(2027, 6, 1, 12, 0, 0, 0, time.Local)} }

// aTurn has tab id's Claude ask, finish and then stop by itself, and gives
// which of those notified.
func aTurn(t *testing.T, ts *Tabs, n *notified, id string) (asked, finished, stopped bool) {
	t.Helper()
	pid := pidOf(ts, id)
	n.take()
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "ship it"})
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", Message: "Approve?"})
	asked = len(n.take()) == 1
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	finished = len(n.take()) == 1
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "other"})
	stopped = len(n.take()) == 1
	return asked, finished, stopped
}

// A turn that stopped on an error goes by the switch for stopped sessions.
func TestAFailedTurnGoesByStopped(t *testing.T) {
	for _, on := range []bool{true, false} {
		_, ts, n, id, _ := notifyServer(t, true)
		choose(ts, func(c *settings.Notifications) { c.NeedsYou, c.Finished, c.Stopped = !on, !on, on })
		pid := pidOf(ts, id)
		mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
		mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go on"})
		mustTake(t, ts, id, pid, claude.Event{Name: "StopFailure", SessionID: "s1", Error: "server_error"})
		if got := n.take(); (len(got) == 1) != on {
			t.Errorf("with stopped %v it notified %q", on, got)
		}
	}
}

// Each kind goes on and off by itself, notify off beats them all, and the
// Notifications list has everything whatever is off.
func TestEachKindOfNotification(t *testing.T) {
	srv, ts, n, id, _ := notifyServer(t, true)
	for _, on := range []settings.Notifications{
		everyKind, {NeedsYou: true}, {Finished: true}, {Stopped: true}, {},
	} {
		choose(ts, func(c *settings.Notifications) { *c = on })
		before := len(srv.history.list())
		asked, finished, stopped := aTurn(t, ts, n, id)
		if asked != on.NeedsYou || finished != on.Finished || stopped != on.Stopped {
			t.Errorf("%+v notified asked %v, finished %v, stopped %v", on, asked, finished, stopped)
		}
		if got := len(srv.history.list()) - before; got != 3 {
			t.Errorf("%+v put %d in the list, want 3", on, got)
		}
	}
	set := ts.cfg()
	set.Notify, set.Notifications = false, everyKind
	ts.setSettings(set)
	if asked, finished, stopped := aTurn(t, ts, n, id); asked || finished || stopped {
		t.Error("notified with notify off")
	}
	if _, fail := lookCall(t, srv, id, "Which region?"); fail != "" || len(n.take()) != 0 {
		t.Error("a flag notified with notify off", fail)
	}
}

func TestNotificationsMakeTheSoundChosen(t *testing.T) {
	srv, ts, n, id, _ := notifyServer(t, true)
	choose(ts, func(c *settings.Notifications) { c.Sound = "Glass" })
	asks(t, ts, id, "Which region?")
	srv.tellImprove("Weekly improvements are ready")
	want := []string{"InOut: " + who(ts, id) + " needs you: Which region? (Glass)", "InOut: Weekly improvements are ready (Glass)"}
	if got := n.take(); !slices.Equal(got, want) {
		t.Errorf("notified %q, want %q", got, want)
	}
}

// In quiet time nothing is sent, a question included, and nothing is sent
// about it afterwards. The Notifications list still has it.
func TestQuietTime(t *testing.T) {
	clk := &fakeClock{t: time.Date(2027, 6, 1, 21, 59, 0, 0, time.Local)}
	srv, ts, n, id, other := notifyServer(t, true, atTime(clk))
	choose(ts, func(c *settings.Notifications) { c.Quiet = "22:00-07:00" })
	asks(t, ts, id, "Before?")
	if got := n.take(); len(got) != 1 {
		t.Fatalf("a minute before, notified %q", got)
	}
	clk.advance(3 * time.Hour) // past midnight
	before := len(srv.history.list())
	asks(t, ts, id, "During?")
	srv.tellImprove("Weekly improvements are ready")
	if _, fail := lookCall(t, srv, other, "Which region?"); fail != "" {
		t.Fatal(fail)
	}
	if got := n.take(); len(got) != 0 {
		t.Fatalf("in quiet time, notified %q", got)
	}
	if got := len(srv.history.list()) - before; got != 3 {
		t.Errorf("the list has %d of the 3", got)
	}
	clk.advance(7 * time.Hour)
	if got := n.take(); len(got) != 0 {
		t.Fatalf("afterwards, notified %q", got)
	}
	asks(t, ts, id, "After?")
	if got := n.take(); len(got) != 1 {
		t.Fatalf("after it, notified %q", got)
	}
}

// A flag reaches the desktop as the session needing you, once, unless a
// window is on it.
func TestAFlaggedSessionNotifies(t *testing.T) {
	clk := noon()
	srv, ts, n, id, other := notifyServer(t, true, atTime(clk))
	flag := func(tab, line string) {
		t.Helper()
		if _, fail := lookCall(t, srv, tab, line); fail != "" {
			t.Fatal(fail)
		}
	}
	flag(id, "Which region?")
	if got, want := n.take(), []string{"InOut: " + who(ts, id) + " needs you: Which region?"}; !slices.Equal(got, want) {
		t.Fatalf("notified %q, want %q", got, want)
	}
	clk.advance(time.Hour)
	flag(id, "Which region?") // still lit, but it's asking again
	flag(id, "Which region?")
	if got := n.take(); len(got) != 1 {
		t.Fatalf("the same flag twice an hour later notified %q", got)
	}
	choose(ts, func(c *settings.Notifications) { c.NeedsYou = false })
	flag(other, "Which tag?")
	if got := n.take(); len(got) != 0 {
		t.Fatalf("notified %q with needsYou off", got)
	}
	choose(ts, func(c *settings.Notifications) { c.NeedsYou = true })
	clk.advance(time.Hour)
	c := pipeClient(t, srv)
	c.hello()
	c.show(other, 80, 24, other)
	eventually(t, 5*time.Second, "the window to come", func() bool { return len(srv.windowsOn(other)) == 1 })
	flag(other, "Which branch?")
	if got := n.take(); len(got) != 0 {
		t.Fatalf("notified %q with a window on the tab", got)
	}
}

// A scratch shell's flag is its own.
func TestAFlaggedShellNotifiesByItsName(t *testing.T) {
	srv, ts, n, id, _ := notifyServer(t, true)
	f, err := ownedShell(ts, id, os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ts.update(f.Record.ID, func(r *store.TabRecord) bool { r.Name = "try a fix"; return true })
	if _, fail := lookCall(t, srv, f.Record.ID, "Run it?"); fail != "" {
		t.Fatal(fail)
	}
	if got, want := n.take(), []string{"InOut: " + who(ts, f.Record.ID) + " needs you: Run it?"}; !slices.Equal(got, want) {
		t.Fatalf("notified %q, want %q", got, want)
	}
}

// Flagging and finishing within seconds are one thing to be told of. A
// question is always told. Going to the session starts afresh, and so does time.
func TestOneNotificationForOneWait(t *testing.T) {
	clk := noon()
	srv, ts, n, id, other := notifyServer(t, true, atTime(clk))
	pid := pidOf(ts, id)
	one := func(what string) {
		t.Helper()
		if got := n.take(); len(got) != 1 {
			t.Fatalf("%s notified %q, want one", what, got)
		}
	}
	ask := func() {
		mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", Message: "Approve?"})
	}
	flag := func(line string) {
		t.Helper()
		if _, fail := lookCall(t, srv, id, line); fail != "" {
			t.Fatal(fail)
		}
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	flag("one")
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	one("a flag and finishing")

	clk.advance(time.Minute)
	flag("two")
	ask()
	if got := n.take(); len(got) != 2 {
		t.Fatalf("a flag and a question notified %q", got)
	}

	// Two questions one after the other are two, as they always were.
	clk.advance(time.Minute)
	ask()
	mustTake(t, ts, id, pid, claude.Event{Name: "PostToolUse", ToolName: "Bash"})
	ask()
	if got := n.take(); len(got) != 2 {
		t.Fatalf("two questions notified %q", got)
	}

	clk.advance(time.Minute)
	flag("three")
	clk.advance(time.Minute)
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	if got := n.take(); len(got) != 2 {
		t.Fatalf("a flag, and finishing a minute later, notified %q", got)
	}

	clk.advance(time.Minute)
	flag("four")
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.next("the note", isType(protocol.TypeNote))
	c.show(other, 80, 24, other)
	eventually(t, 5*time.Second, "the window to move", func() bool { return len(srv.windowsOn(id)) == 0 })
	flag("five")
	if got := n.take(); len(got) != 2 {
		t.Fatalf("a flag before you went to it and one after notified %q", got)
	}
}

// With needsYou off a flag isn't told, so finishing still is.
func TestAFlagNotToldLeavesFinished(t *testing.T) {
	srv, ts, n, id, _ := notifyServer(t, true)
	choose(ts, func(c *settings.Notifications) { c.NeedsYou = false })
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	if _, fail := lookCall(t, srv, id, "Which region?"); fail != "" {
		t.Fatal(fail)
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	if got, want := n.take(), []string{"InOut: " + who(ts, id) + " has finished"}; !slices.Equal(got, want) {
		t.Fatalf("notified %q, want %q", got, want)
	}
}

// A plugin calling for you on a session, as Decisions does while one holds
// it up, notifies once: not for new words, nor when a restart has it call
// again.
func TestASessionHeldUpOnADecisionNotifies(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", []string{"ui.notify"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	n := &notified{}
	srv.notify = n.notify
	set := ts.cfg()
	set.Notify, set.Notifications = true, everyKind
	ts.setSettings(set)
	x, y, z := threeTabs(t, ts, dir)
	windowOn(t, srv, y)
	attend := func(tab, text string) {
		t.Helper()
		if _, err := callAs(t, srv, "fake", "tab/attention", map[string]any{"tab": tab, "text": text}); err != nil {
			t.Fatal(err)
		}
	}
	attend(x, "blocked on a decision")
	if got, want := n.take(), []string{"InOut: " + who(ts, x) + " needs you: blocked on a decision"}; !slices.Equal(got, want) {
		t.Fatalf("notified %q, want %q", got, want)
	}
	attend(x, "blocked on 2 decisions")
	if got := n.take(); len(got) != 0 {
		t.Fatalf("new words notified %q", got)
	}
	attend(x, "")
	attend(x, "blocked on a decision") // the next one, straight after
	if got := n.take(); len(got) != 1 {
		t.Fatalf("a decision after an answered one notified %q", got)
	}
	if _, fail := lookCall(t, srv, x, "Which tag?"); fail != "" {
		t.Fatal(fail)
	}
	if got := n.take(); len(got) != 0 {
		t.Fatalf("a flag straight after a decision notified %q", got)
	}
	attend(x, "")
	if got, want := n.take(), []string{"InOut: " + who(ts, x) + " needs you: Which tag?"}; !slices.Equal(got, want) {
		t.Fatalf("with the decision answered, notified %q, want %q", got, want)
	}
	// Left out for a flag that's answered while the plugin restarts, it's told
	// when the plugin is back, and only then.
	srv.told.forget(x)
	if _, fail := lookCall(t, srv, x, "Which region?"); fail != "" {
		t.Fatal(fail)
	}
	attend(x, "blocked on a decision")
	srv.pluginGone("fake")
	srv.claudeNews(x, newsGoesOn, ts.Get(x).Record)
	if got := n.take(); len(got) != 1 {
		t.Fatalf("a flag, a decision and an answer notified %q", got)
	}
	attend(x, "blocked on a decision")
	if got, want := n.take(), []string{"InOut: " + who(ts, x) + " needs you: blocked on a decision"}; !slices.Equal(got, want) {
		t.Fatalf("with the plugin back, notified %q, want %q", got, want)
	}
	srv.pluginGone("fake")
	attend(x, "blocked on a decision")
	if got := n.take(); len(got) != 0 {
		t.Fatalf("a second restart notified %q", got)
	}
	attend(x, "")
	n.take()
	choose(ts, func(c *settings.Notifications) { c.NeedsYou = false })
	attend(x, "blocked on a decision")
	attend(x, "")
	choose(ts, func(c *settings.Notifications) { c.NeedsYou = true })
	attend(y, "blocked on a decision") // a window is on it
	srv.plugMu.Lock()
	srv.callTimes.at[callKey(z, "fake")] = time.Now().Add(-time.Hour).Unix()
	srv.plugMu.Unlock()
	attend(z, "blocked on a decision") // called an hour ago, before a restart
	if got := n.take(); len(got) != 0 {
		t.Fatalf("notified %q", got)
	}
}

// A project with notify on while the main one is off still keeps quiet time
// and the kinds. It needs a project's settings to take notify.
func TestAProjectsNotifyKeepsQuietTime(t *testing.T) {
	clk := noon()
	_, ts, n, id, _ := notifyServer(t, false, atTime(clk), func(s *Server) {
		ws, err := work.Open(paths.ProjectsFile())
		if err != nil {
			t.Fatal(err)
		}
		s.work = ws
	})
	if err := os.MkdirAll(paths.ProjectDir("ab-800"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := settings.ChangeProject(paths.ProjectSettings("ab-800"), map[string]any{"notify": true}, nil); err != nil {
		t.Skip("a project can't have notify yet:", err)
	}
	ts.update(id, func(r *store.TabRecord) bool { r.ProjectID = "ab-800"; return true })
	choose(ts, func(c *settings.Notifications) { c.Quiet, c.Finished = "22:00-07:00", false })
	if asked, finished, stopped := aTurn(t, ts, n, id); !asked || finished || !stopped {
		t.Errorf("notified asked %v, finished %v, stopped %v", asked, finished, stopped)
	}
	clk.advance(12 * time.Hour)
	if asked, finished, stopped := aTurn(t, ts, n, id); asked || finished || stopped {
		t.Error("notified in quiet time")
	}
}

// A wait that's over says nothing about the next one, wherever you answered
// it from: only going to the session isn't the end of it.
func TestAnAnsweredWaitDoesntHideTheNextNews(t *testing.T) {
	type step func(t *testing.T, srv *Server, ts *Tabs, id string)
	hook := func(e claude.Event) step {
		e.SessionID = "s1"
		return func(t *testing.T, _ *Server, ts *Tabs, id string) { mustTake(t, ts, id, pidOf(ts, id), e) }
	}
	prompt := hook(claude.Event{Name: "UserPromptSubmit", Prompt: "go on"})
	ask := hook(claude.Event{Name: "Notification", Message: "Approve?"})
	ran := hook(claude.Event{Name: "PostToolUse", ToolName: "Bash"})
	done := hook(claude.Event{Name: "Stop"})
	flag := func(line string) step {
		return func(t *testing.T, srv *Server, _ *Tabs, id string) {
			t.Helper()
			if _, fail := lookCall(t, srv, id, line); fail != "" {
				t.Fatal(fail)
			}
		}
	}
	calls := func(srv *Server, id, plugin, text string) {
		srv.plugMu.Lock()
		srv.setAttention(id, plugin, text, "")
		srv.plugMu.Unlock()
		if text == "" {
			srv.waitOver(id, plugin)
		} else {
			srv.waitsNews(id, plugin, text)
		}
	}
	held := func(_ *testing.T, srv *Server, _ *Tabs, id string) {
		calls(srv, id, "decisions", "blocked on a decision")
	}
	cleared := func(_ *testing.T, srv *Server, _ *Tabs, id string) { calls(srv, id, "decisions", "") }
	other := func(_ *testing.T, srv *Server, _ *Tabs, id string) { calls(srv, id, "other", "look at this") }
	otherOver := func(_ *testing.T, srv *Server, _ *Tabs, id string) { calls(srv, id, "other", "") }
	gone := func(_ *testing.T, srv *Server, _ *Tabs, _ string) { srv.pluginGone("decisions") }
	visited := func(_ *testing.T, srv *Server, ts *Tabs, id string) { ts.takeLook(id); srv.told.forget(id) }
	tool := hook(claude.Event{Name: "PreToolUse", ToolName: "Bash"})
	crash := hook(claude.Event{Name: "SessionEnd", Reason: "other"})
	start := hook(claude.Event{Name: "SessionStart", Cwd: os.TempDir()})
	failed := hook(claude.Event{Name: "StopFailure", Error: "server_error"})
	mainFlags := func(t *testing.T, srv *Server, _ *Tabs, id string) {
		t.Helper()
		if _, err := srv.look(id, "Look at the tag", true); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		noFinished bool
		steps      []step
		want       int
	}{
		"held up, answered elsewhere, finished":             {false, []step{held, prompt, done}, 2},
		"held up, answered elsewhere, asks":                 {false, []step{held, prompt, ask}, 2},
		"asks, approved elsewhere, flags":                   {false, []step{ask, ran, flag("Which tag?")}, 2},
		"flags, finishes, goes on, asks, with finished off": {true, []step{flag("Which tag?"), done, prompt, ask}, 2},
		"held up, asks, decision answered":                  {false, []step{held, ask, cleared}, 2},
		"held up, flags":                                    {false, []step{held, flag("Which tag?")}, 1},
		"held up, flags, decision answered":                 {false, []step{held, flag("Which tag?"), cleared}, 2},
		"held up, flags, goes on, decision answered":        {false, []step{held, flag("Which tag?"), prompt, cleared}, 2},
		"flags, held up, decision answered":                 {false, []step{flag("Which tag?"), held, cleared}, 1},
		"flags, a Stop hook carries it on, asks":            {false, []step{flag("Which tag?"), done, tool, ask}, 2},
		"asks, denied elsewhere, flags":                     {false, []step{ask, tool, flag("Which tag?")}, 2},
		"asks, denied elsewhere, held up, finished off":     {true, []step{ask, done, held}, 2},
		"flags, crashes, starts again, asks":                {false, []step{flag("Which tag?"), crash, start, ask}, 3},
		"flags, held up, goes on":                           {true, []step{flag("Which tag?"), held, prompt}, 2},
		"held up, flags, the plugin goes":                   {false, []step{held, flag("Which tag?"), gone}, 2},
		"held up, flags, visited, decision answered":        {false, []step{held, flag("Which tag?"), visited, cleared}, 1},
		"held up, flags, crashes, decision answered":        {false, []step{held, flag("Which tag?"), crash, cleared}, 2},
		"held up, flags, another calls, all answered":       {false, []step{held, flag("Which tag?"), other, cleared, otherOver}, 3},
		"flags, flags the same, held up, decision answered": {false, []step{flag("Which tag?"), flag("Which tag?"), held, cleared}, 1},
		"flags, cleared, flags again":                       {false, []step{flag("Which tag?"), flag(""), flag("Which tag?")}, 2},
		"held up, flags, cleared, decision answered":        {false, []step{held, flag("Which tag?"), flag(""), cleared}, 1},
		"flags, held up, flag cleared":                      {false, []step{flag("Which tag?"), held, flag("")}, 2},
		"held up, flagged twice, decision answered":         {false, []step{held, flag("Which tag?"), mainFlags, cleared}, 2},
		"flags, its turn fails":                             {false, []step{flag("Which tag?"), failed}, 2},
		"flags, finishes, held up":                          {false, []step{flag("Which tag?"), done, held}, 1},
		"flags, finishes, held up, with finished off":       {true, []step{flag("Which tag?"), done, held}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, n, id, _ := notifyServer(t, true, atTime(noon()))
			choose(ts, func(c *settings.Notifications) { c.Finished = !tc.noFinished })
			hook(claude.Event{Name: "SessionStart", Cwd: os.TempDir()})(t, srv, ts, id)
			for _, s := range tc.steps {
				s(t, srv, ts, id)
			}
			if got := n.take(); len(got) != tc.want {
				t.Errorf("notified %q, want %d", got, tc.want)
			}
		})
	}
}

// A flag that wasn't told, as in quiet time, is told when the next turn
// flags the same.
func TestTheSameFlagInANewTurn(t *testing.T) {
	clk := &fakeClock{t: time.Date(2027, 6, 1, 6, 50, 0, 0, time.Local)}
	srv, ts, n, id, _ := notifyServer(t, true, atTime(clk))
	choose(ts, func(c *settings.Notifications) { c.Quiet = "22:00-07:00" })
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	for _, want := range []int{0, 1} {
		mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go on"})
		if _, fail := lookCall(t, srv, id, "Which region?"); fail != "" {
			t.Fatal(fail)
		}
		if got := n.take(); len(got) != want {
			t.Fatalf("at %s notified %q, want %d", clk.now(), got, want)
		}
		clk.advance(2 * time.Hour)
	}
}

// A tab's Claude and one in a plugin's space over it are two sessions: a
// flag of one doesn't hide the other's question.
func TestASpacesQuestionIsToldAfterItsTabsFlag(t *testing.T) {
	srv, ts, n, id, _ := notifyServer(t, true, atTime(noon()))
	f, err := ts.OpenSpace(id, "fake", os.TempDir(), notesSpace, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, fail := lookCall(t, srv, id, "Which tag?"); fail != "" {
		t.Fatal(fail)
	}
	asks(t, ts, f.Record.ID, "Which region?")
	if got := n.take(); len(got) != 2 {
		t.Fatalf("notified %q, want both", got)
	}
}
