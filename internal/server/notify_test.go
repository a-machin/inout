package server

import (
	"os"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

func init() {
	// No test ever shows a real notification.
	macNotify = func(title, text, sound string) {}
	macClickable = func(note) bool { return false }
}

// notified is a fake notify that keeps what it was asked to show.
type notified struct {
	mu  sync.Mutex
	got []string
}

func (n *notified) notify(title, text, sound string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if sound != "" {
		text += " (" + sound + ")"
	}
	n.got = append(n.got, title+": "+text)
}

func (n *notified) take() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := n.got
	n.got = nil
	return out
}

// everyKind is the notifications someone has who changed nothing.
var everyKind = settings.Notifications{NeedsYou: true, Finished: true, Stopped: true, Sound: "off", Quiet: "off"}

// notifyServer is a server with settings notify set as given, notify
// faked, and two tabs running sleep: the first named "deploy".
func notifyServer(t *testing.T, notify bool, opts ...func(*Server)) (*Server, *Tabs, *notified, string, string) {
	t.Helper()
	dir := setup(t)
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, Notify: notify,
		Notifications: everyKind})
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "", opts...)
	n := &notified{}
	srv.notify = n.notify
	t.Cleanup(srv.close)
	go srv.readEvents()
	var ids []string
	for range 2 {
		tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tab.Record.ID)
	}
	ts.Rename(ids[0], "deploy")
	return srv, ts, n, ids[0], ids[1]
}

// who is how a notification names tab id: its emoji, if it has one, and name.
func who(ts *Tabs, id string) string {
	r := ts.Get(id).Record
	if r.Emoji != "" {
		return r.Emoji + " " + r.Name
	}
	return r.Name
}

func pidOf(ts *Tabs, id string) int { return ts.Get(id).Term.ProgramPID() }

// A Claude needing you, finishing or stopping on its own each notify once,
// with no window open.
func TestNotifyOnNeedsYouDoneAndStopped(t *testing.T) {
	_, ts, n, id, _ := notifyServer(t, true)
	pid := pidOf(ts, id)
	name := who(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "ship it"})
	if got := n.take(); len(got) != 0 {
		t.Fatalf("starting and working notified %q", got)
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", NotificationType: "permission_prompt",
		Message: "Claude needs your\npermission to use Bash"})
	if got, want := n.take(), []string{"InOut: " + name + " needs you: Claude needs your permission to use Bash"}; !slices.Equal(got, want) {
		t.Fatalf("needs you notified %q, want %q", got, want)
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "PostToolUse", ToolName: "Bash"})
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1"})
	if got, want := n.take(), []string{"InOut: " + name + " needs you: Claude is waiting"}; !slices.Equal(got, want) {
		t.Fatalf("an ask with no message notified %q, want %q", got, want)
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	if got, want := n.take(), []string{"InOut: " + name + " has finished"}; !slices.Equal(got, want) {
		t.Fatalf("done notified %q, want %q", got, want)
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "other"})
	if got, want := n.take(), []string{"InOut: " + name + ": Claude stopped unexpectedly"}; !slices.Equal(got, want) {
		t.Fatalf("stopping notified %q, want %q", got, want)
	}

	// Ended by A: nothing.
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: os.TempDir()})
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s2", Reason: "prompt_input_exit"})
	if got := n.take(); len(got) != 0 {
		t.Fatalf("ending Claude notified %q", got)
	}
}

// A Claude whose process has gone without a SessionEnd stopped unexpectedly.
func TestNotifyWhenClaudeIsFoundGone(t *testing.T) {
	_, ts, n, id, _ := notifyServer(t, true)
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	// As though the tab's program had become another one.
	ts.update(id, func(r *store.TabRecord) bool {
		c := *r.Claude
		c.PID = pid + 1_000_000
		r.Claude = &c
		return true
	})
	ts.checkClaudesOnce()
	if got, want := n.take(), []string{"InOut: " + who(ts, id) + ": Claude stopped unexpectedly"}; !slices.Equal(got, want) {
		t.Fatalf("notified %q, want %q", got, want)
	}
}

// Nothing is sent while a window is on the tab, or on its float.
func TestNotifyNotWhileAWindowIsOnTheTab(t *testing.T) {
	srv, ts, n, id, other := notifyServer(t, true)
	pid := pidOf(ts, id)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.next("the screen", isType(protocol.TypeScreen))
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", Message: "Approve?"})
	if got := n.take(); len(got) != 0 {
		t.Fatalf("notified %q with a window on the tab", got)
	}

	f, err := ownedShell(ts, id, os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.show(f.Record.ID, 80, 24, id, f.Record.ID)
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	if got := n.take(); len(got) != 0 {
		t.Fatalf("notified %q with a window on the tab's float", got)
	}

	// On another tab, it is sent.
	c.show(other, 80, 24, other)
	eventually(t, 5*time.Second, "the window to move", func() bool { return len(srv.windowsOn(id)) == 0 })
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go on"})
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	if got := n.take(); len(got) != 1 {
		t.Fatalf("notified %q with the window on another tab, want one", got)
	}
}

// behind has c on tab id with A in another app, or back.
func (c *testClient) behind(id string, away bool) {
	c.t.Helper()
	c.send(protocol.Message{Type: protocol.TypeShow, Focused: id, Behind: away, Shown: []protocol.ShownTab{{Tab: id, Cols: 80, Rows: 24}}})
	c.took()
}

// With A in another app, the tab that's open is told of like any other, once,
// unless another window is on it with A there.
func TestNotifyOfTheOpenTabWhileInAnotherApp(t *testing.T) {
	srv, ts, n, id, _ := notifyServer(t, true)
	pid := pidOf(ts, id)
	c := pipeClient(t, srv)
	c.hello()
	c.behind(id, false)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	turn := func() int {
		t.Helper()
		mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go on"})
		n.take()
		mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
		return len(n.take())
	}
	c.behind(id, true)
	if got := turn(); got != 1 {
		t.Errorf("in another app, %d notifications", got)
	}
	c.behind(id, false)
	if got := turn(); got != 0 {
		t.Errorf("back in InOut, %d notifications", got)
	}
	c.behind(id, true)
	d := pipeClient(t, srv)
	d.hello()
	d.behind(id, false)
	if got := turn(); got != 0 {
		t.Errorf("in another window on it, %d notifications", got)
	}
}

// A flag on the open tab while A is in another app lights it up until A is
// back, when the window shows its line.
func TestAFlagWaitsUntilAIsBackInInOut(t *testing.T) {
	srv, ts, id, _, c := lookServer(t)
	c.behind(id, true)
	if got, fail := lookCall(t, srv, id, "Which region?"); fail != "" || got != "flagged" {
		t.Fatalf("answered %q %q", got, fail)
	}
	c.behind(id, true) // resized, say
	if r := ts.Get(id).Record; r.Claude == nil || r.Claude.Look != "Which region?" {
		t.Fatalf("the flag went while A was away: %+v", r.Claude)
	}
	c.send(protocol.Message{Type: protocol.TypeShow, Focused: id, Shown: []protocol.ShownTab{{Tab: id, Cols: 80, Rows: 24}}})
	if m := c.next("the line", isType(protocol.TypeNote)); m.Text != "Which region?" {
		t.Fatalf("the window was told %q", m.Text)
	}
	if r := ts.Get(id).Record; r.Claude.Look != "" {
		t.Fatal("still lit up")
	}
}

// A window on no tab (an empty project picked) isn't on the tab it left: it
// is sent, and a look lights the tab up. The window stays in its project.
func TestNotifyWhenTheWindowIsOnNoTab(t *testing.T) {
	srv, ts, n, id, _ := notifyServer(t, true)
	pid := pidOf(ts, id)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.next("the screen", isType(protocol.TypeScreen))
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	c.show("", 80, 24)
	eventually(t, 5*time.Second, "the window to leave", func() bool { return len(srv.windowsOn(id)) == 0 })
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", Message: "Approve?"})
	if got := n.take(); len(got) != 1 {
		t.Fatalf("notified %q with the window on no tab, want one", got)
	}
	if got, fail := lookCall(t, srv, id, "Which region?"); fail != "" || got == "shown" {
		t.Fatalf("look answered %q, %q, want the tab lit up", got, fail)
	}
	if line, _ := look(ts, id); line != "Which region?" {
		t.Fatalf("the tab's line is %q", line)
	}
}

// With notify off, nothing is sent.
func TestNotifyOff(t *testing.T) {
	_, ts, n, id, _ := notifyServer(t, false)
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", Message: "Approve?"})
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	if got := n.take(); len(got) != 0 {
		t.Fatalf("notified %q with notify off", got)
	}
}

// The notification goes to osascript as AppleScript strings.
func TestNotifyScriptEscapes(t *testing.T) {
	got := notifyScript("InOut", `🐳 "ship" \ it`, "")
	want := `display notification "🐳 \"ship\" \\ it" with title "InOut"`
	if got != want {
		t.Fatalf("script %s\nwant   %s", got, want)
	}
	if got := notifyScript("InOut", "hello", "Glass"); got != `display notification "hello" with title "InOut" sound name "Glass"` {
		t.Fatalf("with a sound: %s", got)
	}
}

// welcome names the tab waiting longest on A: needing it or flagged.
func TestNeedsYouInWelcome(t *testing.T) {
	srv, ts, _, first, second := notifyServer(t, true)
	c := pipeClient(t, srv)
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	if m := c.next("welcome", isType(protocol.TypeWelcome)); m.NeedsYou != "" {
		t.Fatalf("welcome with nothing waiting names %q", m.NeedsYou)
	}

	// The second tab asks first; the first is flagged later.
	p2 := pidOf(ts, second)
	mustTake(t, ts, second, p2, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: os.TempDir()})
	mustTake(t, ts, second, p2, claude.Event{Name: "Notification", SessionID: "s2", Message: "Approve?"})
	time.Sleep(10 * time.Millisecond)
	p1 := pidOf(ts, first)
	mustTake(t, ts, first, p1, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	mustTake(t, ts, first, p1, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go"})
	ts.flagLook(first, "Read this", false)
	if got := ts.waitingOrder(); !slices.Equal(got, []string{second, first}) {
		t.Fatalf("waiting order %v, want %v", got, []string{second, first})
	}
	c2 := pipeClient(t, srv)
	c2.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	if m := c2.next("welcome", isType(protocol.TypeWelcome)); m.NeedsYou != second {
		t.Fatalf("welcome names %q, want the tab that asked first %q", m.NeedsYou, second)
	}

	// A float's Claude stands for its tab.
	ts.update(second, func(r *store.TabRecord) bool { r.Claude = nil; return true })
	f, err := ownedShell(ts, second, os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pf := pidOf(ts, f.Record.ID)
	mustTake(t, ts, f.Record.ID, pf, claude.Event{Name: "SessionStart", SessionID: "s3", Cwd: os.TempDir()})
	mustTake(t, ts, f.Record.ID, pf, claude.Event{Name: "Notification", SessionID: "s3", Message: "Which?"})
	if got := ts.waitingOrder(); !slices.Equal(got, []string{first, second}) {
		t.Fatalf("waiting order with a float asking %v, want %v", got, []string{first, second})
	}
}

// A tab that goes because its Claude died says so; one A closed doesn't.
func TestNotifyWhenAClaudeTabsProgramDies(t *testing.T) {
	_, ts, n, id, other := notifyServer(t, true)
	name := who(ts, id)
	for _, tab := range []string{id, other} {
		pid := pidOf(ts, tab)
		mustTake(t, ts, tab, pid, claude.Event{Name: "SessionStart", SessionID: "s-" + tab, Cwd: os.TempDir()})
	}
	ts.Close(other)
	eventually(t, 10*time.Second, "the closed tab to go", func() bool { return ts.Get(other) == nil })
	if got := n.take(); len(got) != 0 {
		t.Fatalf("closing a Claude tab notified %q", got)
	}
	syscall.Kill(pidOf(ts, id), syscall.SIGKILL)
	// The tab is unlisted before its news is sent, so wait on the news.
	var got []string
	eventually(t, 10*time.Second, "the dead Claude's notification", func() bool {
		got = append(got, n.take()...)
		return len(got) > 0
	})
	if want := []string{"InOut: " + name + ": Claude stopped unexpectedly"}; !slices.Equal(got, want) {
		t.Fatalf("a Claude tab whose program died notified %q, want %q", got, want)
	}
}

// A Claude in a plugin's space is named by the space's tab.
func TestNotifyNamesAPluginsSpaceByItsTab(t *testing.T) {
	srv, ts, n, id, _ := notifyServer(t, true)
	f, err := ts.OpenSpace(id, "fake", os.TempDir(), notesSpace, nil)
	if err != nil {
		t.Fatal(err)
	}
	asks(t, ts, f.Record.ID, "Which region?")
	if got, want := n.take(), []string{"InOut: " + who(ts, id) + " needs you: Which region?"}; !slices.Equal(got, want) {
		t.Fatalf("a space's Claude notified %q, want %q", got, want)
	}
	if e := srv.history.list()[0]; e.Tab != id || e.Kind != protocol.NotifyNeedsYou {
		t.Fatalf("recorded %+v, want it under the tab %s", e, id)
	}
}

// asks has a Claude start in tab id and ask question.
func asks(t *testing.T, ts *Tabs, id, question string) {
	t.Helper()
	p := pidOf(ts, id)
	mustTake(t, ts, id, p, claude.Event{Name: "SessionStart", SessionID: "s-" + id, Cwd: os.TempDir()})
	mustTake(t, ts, id, p, claude.Event{Name: "Notification", SessionID: "s-" + id, Message: question})
}

// A scratch shell's owner is only who it outlives: what its Claude does, and
// how it ends, is recorded as the shell's. A pin's tab is one too.
func TestAShellsNewsIsItsOwn(t *testing.T) {
	for _, kind := range []string{"a shell", "a pin's tab"} {
		t.Run(kind, func(t *testing.T) {
			srv, ts, n, id, _ := notifyServer(t, true)
			f, err := ownedShell(ts, id, os.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			shell := f.Record.ID
			ts.update(id, func(r *store.TabRecord) bool { r.ProjectID = "P"; return true })
			ts.update(shell, func(r *store.TabRecord) bool {
				r.Name = "try a fix"
				if kind == "a pin's tab" {
					r.Pin = "p1"
				}
				return true
			})
			newest := func(want string) {
				t.Helper()
				e := srv.history.list()[0]
				if e.Tab != shell || e.Name != "try a fix" || e.Kind != want || e.Project != "P" {
					t.Fatalf("recorded %+v, want %s of the shell %s in project P", e, want, shell)
				}
			}
			asks(t, ts, shell, "Which region?")
			newest(protocol.NotifyNeedsYou)
			if got, want := n.take(), []string{"InOut: " + who(ts, shell) + " needs you: Which region?"}; !slices.Equal(got, want) {
				t.Fatalf("notified %q, want %q", got, want)
			}
			if _, fail := lookCall(t, srv, shell, "See this"); fail != "" {
				t.Fatal(fail)
			}
			newest(protocol.NotifyLook)
			syscall.Kill(pidOf(ts, shell), syscall.SIGKILL)
			eventually(t, 10*time.Second, "the stopped entry", func() bool {
				return srv.history.list()[0].Kind == protocol.NotifyStopped
			})
			newest(protocol.NotifyStopped)
		})
	}
}

// A tab flagged before any hook waits from when it was flagged.
func TestFlaggedTabWaitsFromWhenItWasFlagged(t *testing.T) {
	_, ts, _, first, second := notifyServer(t, true)
	p2 := pidOf(ts, second)
	mustTake(t, ts, second, p2, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: os.TempDir()})
	mustTake(t, ts, second, p2, claude.Event{Name: "Notification", SessionID: "s2", Message: "Approve?"})
	time.Sleep(10 * time.Millisecond)
	ts.flagLook(first, "Look at this", false) // no Claude known in it yet
	if got := ts.waitingOrder(); !slices.Equal(got, []string{second, first}) {
		t.Fatalf("waiting order %v, want the ask before the later flag %v", got, []string{second, first})
	}
}

// A Claude dying in a float while a window is on the float's tab doesn't
// notify: A can see it already.
func TestNoNotifyWhenAFloatsClaudeDiesWhileAWindowIsOnItsTab(t *testing.T) {
	srv, ts, n, id, _ := notifyServer(t, true)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.next("the screen", isType(protocol.TypeScreen))
	f, err := ownedShell(ts, id, os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pf := pidOf(ts, f.Record.ID)
	mustTake(t, ts, f.Record.ID, pf, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	syscall.Kill(pf, syscall.SIGKILL)
	eventually(t, 10*time.Second, "the float to go", func() bool { return ts.Get(f.Record.ID) == nil })
	time.Sleep(100 * time.Millisecond)
	if got := n.take(); len(got) != 0 {
		t.Fatalf("a float's Claude dying with a window on its tab notified %q", got)
	}
}

// stoppedNews is what a notification says of a Claude that stopped on its own.
func stoppedNews(name string) []string {
	return []string{"InOut: " + name + ": Claude stopped unexpectedly"}
}

// A Claude stopped from outside whose tab goes while its SessionEnd is still
// being handled is news all the same, once.
func TestNotifyWhenTheTabGoesDuringItsSessionEnd(t *testing.T) {
	for reason, want := range map[string]bool{"other": true, "": true, "prompt_input_exit": false, "clear": false, "logout": false, "resume": false} {
		t.Run("reason "+reason, func(t *testing.T) {
			_, ts, n, id, _ := notifyServer(t, true)
			name, pid := who(ts, id), pidOf(ts, id)
			mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
			ts.hooked(func(tab string, e claude.Event, _ store.TabRecord, _ claude.State) {
				if e.Name == "SessionEnd" {
					syscall.Kill(pid, syscall.SIGKILL)
					eventually(t, 10*time.Second, "the tab to go", func() bool { return ts.Get(tab) == nil })
				}
			})
			mustTake(t, ts, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: reason})
			time.Sleep(200 * time.Millisecond) // for one told twice, or that shouldn't be
			var wanted []string
			if want {
				wanted = stoppedNews(name)
			}
			if got := n.take(); !slices.Equal(got, wanted) {
				t.Fatalf("notified %q, want %q", got, wanted)
			}
		})
	}
}

// A Claude tab that closes as its Claude stops is news even with a window on
// it: the tab goes from under A, with nothing left to say why.
func TestNotifyWhenTheTabAWindowIsOnGoes(t *testing.T) {
	srv, ts, n, _, _ := notifyServer(t, true)
	dir := t.TempDir()
	fakeClaude(t, dir)
	id := mustNew(t, ts, "claude", dir, "planner")
	name, pid := who(ts, id), pidOf(ts, id)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.next("the screen", isType(protocol.TypeScreen))
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir})
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "other"})
	syscall.Kill(pid, syscall.SIGKILL)
	eventually(t, 10*time.Second, "the tab to go", func() bool { return ts.Get(id) == nil })
	time.Sleep(200 * time.Millisecond)
	if got := n.take(); !slices.Equal(got, stoppedNews(name)) {
		t.Fatalf("notified %q", got)
	}
}
