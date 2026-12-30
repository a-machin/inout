package server

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// windowAs says hello as a window of process pid's, and is its connection and
// what it was answered.
func windowAs(t *testing.T, dial func() net.Conn, pid int) (*testClient, protocol.Message) {
	t.Helper()
	callsFrom(t, pid)
	c := newTestClient(t, dial())
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version, TakesAsks: true, TakesActs: true})
	return c, c.next("an answer to hello", func(m protocol.Message) bool {
		return m.Type == protocol.TypeWelcome || m.Type == protocol.TypeError
	})
}

// aSessions makes tab id a session's, and is its program.
func aSessions(ts *Tabs, id string) int {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.tabs[id].tab.Record.Kind = "claude"
	return ts.tabs[id].tab.Term.ProgramPID()
}

// asksAs puts question a as process pid, which says it's in tab id.
func asksAs(t *testing.T, dial func() net.Conn, pid int, id string, a questionArgs) (reply func() protocol.Message) {
	t.Helper()
	callsFrom(t, pid)
	raw, err := json.Marshal(a)
	must(t, err)
	nc := dial()
	must(t, protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, ID: "1", Op: "ask", Caller: id, Args: raw}))
	return func() protocol.Message {
		t.Helper()
		nc.SetReadDeadline(time.Now().Add(busy))
		m, err := protocol.NewDecoder(nc).Next()
		must(t, err)
		return m
	}
}

// A window opened from a session's tab, or from any other an agent can type in
// or a plugin runs, is refused with the reason.
func TestAWindowInATabThatIsntTheUsersIsRefused(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	dir := t.TempDir()
	sp := plugin.Space{ID: "page", Title: "Page", Command: []string{"sleep", "60"}}
	open := func(tab *Tab, err error) int {
		t.Helper()
		must(t, err)
		return tab.Term.ProgramPID()
	}
	typed, err := ts.Open("", Opening{Kind: "shell", Cwd: dir})
	must(t, err)
	must(t, srv.typeInto(typed.Record.ID, "true", true))
	srv.holdInput(typed.Record.ID)()
	for what, pid := range map[string]int{
		"a session's tab":              aSessions(ts, ids["agent"]),
		"a shell a session opened":     open(ts.Open(ids["agent"], Opening{Kind: "shell", Cwd: dir})),
		"a shell a session typed into": typed.Term.ProgramPID(),
		"a plugin's page over a tab":   open(ts.OpenSpace(ids["agent"], "fake", dir, sp, nil)),
		"a plugin's own page":          open(ts.OpenSpaceTab("", "fake", dir, sp, nil)),
		"a plugin's panel":             open(ts.OpenPanel("fake/side", dir, []string{"sleep", "60"}, nil, "Side")),
	} {
		c, m := windowAs(t, dial, pid)
		if m.Type != protocol.TypeError || !strings.Contains(m.Text, "only the user") {
			t.Errorf("%s: answered %s %q", what, m.Type, m.Text)
		}
		if m.Type == protocol.TypeWelcome {
			c.conn.Close()
		}
	}
	if n := len(srv.windows()); n != 1 {
		t.Errorf("%d windows are open", n)
	}
}

// One in a shell the user opened shows what there is, and does nothing an agent
// would be asked about or refused: what an agent left running there looks the
// same.
func TestAWindowInTheUsersOwnShellOnlyShows(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	shell, err := ts.Open("", Opening{Kind: "shell", Cwd: t.TempDir()})
	must(t, err)
	inner, m := windowAs(t, dial, shell.Term.ProgramPID())
	if m.Type != protocol.TypeWelcome {
		t.Fatalf("answered %s %q", m.Type, m.Text)
	}
	inner.next("tabs", isType(protocol.TypeTabs))
	inner.send(protocol.Message{Type: protocol.TypeShow, Shown: []protocol.ShownTab{{Tab: ids["agent"], Cols: 60, Rows: 10}}, Focused: ids["agent"], Input: true})
	inner.next("its screen", isType(protocol.TypeScreen))
	inner.send(protocol.Message{Type: protocol.TypeNotifications, ID: "n"})
	inner.next("the notifications", isType(protocol.TypeNotifications))

	// A question goes to the user's window alone, and only that one answers it.
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	reply := askThere(t, dial())
	q := win.next("the question", isType(protocol.TypeAsk))
	inner.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "y"})
	inner.next("a refusal", isType(protocol.TypeError))
	if n := questionsUp(srv); n != 1 {
		t.Errorf("%d questions are up", n)
	}
	win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "n"})
	if got := reply(); string(got.Data) != `"no"` {
		t.Errorf("answered %s %q", got.Data, got.Error)
	}

	before := len(ts.List())
	k := protocol.KeyFrom(uv.Key{Code: 'x', Text: "x"})
	for _, m := range []protocol.Message{
		{Type: protocol.TypeKey, Tab: ids["agent"], Key: &k},
		{Type: protocol.TypePaste, Tab: ids["agent"], Text: "yes"},
		{Type: protocol.TypeClose, Tab: ids["agent"]},
		{Type: protocol.TypeRename, Tab: ids["agent"], Name: "other"},
		{Type: protocol.TypeNew, Kind: "shell"},
		{Type: protocol.TypeSettingsChanged},
		{Type: protocol.TypeCommand, Name: "fake.go"},
		{Type: protocol.TypePopupAnswer, Choice: "y"},
		{Type: protocol.TypeInputAnswer, Text: "yes"},
		{Type: protocol.TypeListChosen},
		{Type: protocol.TypeNewProject, Name: "Garden"},
		{Type: protocol.TypeProjectSet, Name: "colour"},
		{Type: protocol.TypeReloadAll},
		{Type: protocol.TypeFinishUp},
		{Type: protocol.TypeStopPrograms, Tab: ids["agent"]},
		{Type: protocol.TypeImprove, Text: "a prompt"},
		{Type: protocol.TypeFinished, Finished: []protocol.FinishedSession{{Tab: ids["agent"]}}},
		{Type: protocol.TypeRestart},
		{Type: protocol.TypeShutdown},
		{Type: "something new"},
	} {
		m.ID = "no-" + m.Type
		inner.send(m)
		got := inner.next("an answer to "+m.Type, func(a protocol.Message) bool { return a.Type == protocol.TypeError })
		if got.ID != m.ID || !strings.Contains(got.Text, "only shows") {
			t.Errorf("%s: answered %q %q", m.Type, got.ID, got.Text)
		}
	}
	if r := ts.Get(ids["agent"]); r == nil || r.Record.Name == "other" || r.Record.Draft {
		t.Error("the tab was changed")
	}
	if n := len(ts.List()); n != before {
		t.Errorf("%d tabs are open, not %d", n, before)
	}
	if n := len(srv.work.List()); n > 0 {
		t.Errorf("%d projects were made", n)
	}
	select {
	case <-srv.stopping:
		t.Error("the server was told to stop")
	default:
	}
	// What asks for the window in use gets the user's own.
	if w := srv.lastUsed(); w == nil || !w.showsAsks() {
		t.Error("the window in use is the one that only shows")
	}
}

// A window outside every tab is as it was, tmux's too.
func TestAWindowOutsideTheTabsIsTheUsers(t *testing.T) {
	srv, ts, ids, dial, _ := askServer(t)
	c, m := windowAs(t, dial, aProgramApart(t))
	if m.Type != protocol.TypeWelcome {
		t.Fatalf("answered %s %q", m.Type, m.Text)
	}
	c.send(protocol.Message{Type: protocol.TypeRename, Tab: ids["agent"], Name: "other"})
	eventually(t, busy, "it's renamed", func() bool { return ts.Get(ids["agent"]).Record.Name == "other" })
	if w := srv.windows(); len(w) != 1 || !w[0].showsAsks() {
		t.Error("it isn't asked anything")
	}
}

// inout restart connects as a window does. From a session's tab it still works
// once the user has said yes to it there, and to nothing else.
func TestARestartAgreedToGoesAheadFromASessionsTab(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	at := aSessions(ts, ids["agent"])
	restarts := func(what string, want bool) {
		t.Helper()
		c, m := windowAs(t, dial, at)
		if (m.Type == protocol.TypeWelcome) != want {
			t.Errorf("%s: answered %s %q", what, m.Type, m.Text)
		}
		if m.Type != protocol.TypeWelcome {
			return
		}
		defer c.conn.Close()
		c.send(protocol.Message{Type: protocol.TypeRename, ID: "r", Tab: ids["agent"], Name: "other"})
		c.next("a refusal", isType(protocol.TypeError))
		c.send(protocol.Message{Type: protocol.TypeRestart})
		select {
		case <-srv.stopping:
		case <-time.After(busy):
			t.Errorf("%s: it wasn't told to restart", what)
		}
	}
	answer := func(a questionArgs, key string) string {
		t.Helper()
		reply := asksAs(t, dial, at, ids["agent"], a)
		if key != "" {
			q := win.next("the question", func(m protocol.Message) bool { return m.Type == protocol.TypeAsk && m.Open })
			win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: key})
		}
		return string(reply().Data)
	}
	restarts("nobody was asked", false)
	answer(questionArgs{Title: "Restart InOut?", Yes: "restart it", Own: true}, "n")
	restarts("the user said no", false)
	answer(questionArgs{Title: "Install Tally?", Yes: "install it", Own: true}, "y")
	restarts("a yes to something else", false)
	// One that says it changes nothing of this InOut's isn't asked about.
	if got := answer(questionArgs{Title: "Restart InOut?", Yes: "restart it", Own: true, Changes: []string{t.TempDir()}}, ""); got != `"own"` {
		t.Fatalf("answered %s", got)
	}
	restarts("nobody was asked, as it's another InOut's", false)
	if got := answer(questionArgs{Title: "Restart InOut?", Yes: "restart it", Own: true}, "y"); got != `"yes"` {
		t.Fatalf("answered %s", got)
	}
	restarts("the user said yes", true)
	if r := ts.Get(ids["agent"]); r.Record.Name == "other" {
		t.Error("it renamed a tab")
	}
	if n := len(srv.windows()); n != 1 {
		t.Errorf("%d windows are open", n)
	}

	// Typed in the user's own shell, it's theirs.
	shell, err := ts.Open("", Opening{Kind: "shell", Cwd: t.TempDir()})
	must(t, err)
	at = shell.Term.ProgramPID()
	if got := string(asksAs(t, dial, at, shell.Record.ID, questionArgs{Title: "Restart InOut?", Yes: "restart it", Own: true})().Data); got != `"own"` {
		t.Fatalf("answered %s", got)
	}
	restarts("in the user's own shell", true)
}

// While a server that has just started brings its tabs back, a window from one
// of them isn't taken for one outside them.
func TestAWindowFromATabStillComingBackWaits(t *testing.T) {
	_, ts, ids, dial, _ := askServer(t)
	id := ids["agent"]
	pid := ts.Get(id).Term.ProgramPID()
	ts.mu.Lock()
	e := ts.tabs[id]
	delete(ts.tabs, id)
	ts.pending[id], ts.returning[id] = e.tab.Record, true
	ts.mu.Unlock()
	defer func() {
		ts.mu.Lock()
		delete(ts.pending, id)
		delete(ts.returning, id)
		ts.tabs[id] = e
		ts.mu.Unlock()
	}()
	if _, m := windowAs(t, dial, pid); m.Type != protocol.TypeError {
		t.Errorf("answered %s", m.Type)
	}
}

// A program InOut itself starts for a session, as git's hooks are when it makes
// a worktree, is in no tab and isn't the user's all the same.
func TestWhatInOutStartsIsntTheUsers(t *testing.T) {
	srv, _, _, dial, win := askServer(t)
	win.greetAsking()
	cmd := exec.Command("sh", "-c", "sleep 60; true")
	must(t, cmd.Start())
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	if _, m := windowAs(t, dial, cmd.Process.Pid); m.Type != protocol.TypeError || !m.NoWindow {
		t.Errorf("answered %s %q", m.Type, m.Text)
	}
	if m := asksAs(t, dial, cmd.Process.Pid, "", questionArgs{Title: "Restart InOut?", Yes: "restart it", Own: true})(); m.Error == "" {
		t.Errorf("its question was answered %s", m.Data)
	}
	if srv.usersOwn(cmd.Process.Pid, "", nil) {
		t.Error("it's taken for the user's own")
	}
}

// What a tab leaves running as it closes isn't outside the tabs, after a restart too.
func TestWhatATabLeavesRunningIsntOutsideIt(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	leaves := func(opener string) int {
		t.Helper()
		argv, at := leavesOne(t, "sleep")
		tab, err := ts.Open(opener, Opening{Kind: "command", Cwd: t.TempDir(), Argv: argv})
		must(t, err)
		pid := 0
		eventually(t, busy, "what it leaves", func() bool {
			data, _ := os.ReadFile(at)
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			return pid > 0 && proc.Name(pid) == "sleep"
		})
		t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
		ts.Close(tab.Record.ID)
		eventually(t, busy, "the tab to go", func() bool { return ts.Get(tab.Record.ID) == nil && heldTab(pid) == "" })
		return pid
	}
	sessions, users := leaves(ids["agent"]), leaves("")
	for _, when := range []string{"as it is", "after a restart"} {
		if _, m := windowAs(t, dial, sessions); m.Type != protocol.TypeError || !m.NoWindow {
			t.Errorf("%s, a session's: answered %s %q", when, m.Type, m.Text)
		}
		if srv.usersOwn(sessions, "", nil) {
			t.Errorf("%s, a session's is taken for the user's own", when)
		}
		// Nothing says a session didn't run it there, and it has no terminal now.
		if _, m := windowAs(t, dial, users); m.Type != protocol.TypeError || !m.NoWindow {
			t.Errorf("%s, one in the user's shell: answered %s %q", when, m.Type, m.ShowsOnly)
		}
		ts.programs = loadPrograms()
	}
}

// Showing a tab in a window that only shows things leaves it as it was: what it
// asked of the user stays up, and it isn't taken as seen or in use.
func TestAWindowThatOnlyShowsLeavesTheTabAsItWas(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	id := ids["agent"]
	shell, err := ts.Open("", Opening{Kind: "shell", Cwd: t.TempDir()})
	must(t, err)
	_, err = srv.look(id, "which one?", false)
	must(t, err)
	rows := len(ts.Get(id).Term.View().Lines)
	srv.mu.Lock()
	used := srv.lastInput
	srv.mu.Unlock()
	inner, _ := windowAs(t, dial, shell.Term.ProgramPID())
	inner.send(protocol.Message{Type: protocol.TypeShow, Shown: []protocol.ShownTab{{Tab: id, Cols: 23, Rows: 7}}, Focused: id, Input: true})
	inner.next("its screen", isType(protocol.TypeScreen))
	inner.send(protocol.Message{Type: protocol.TypeActive})
	inner.send(protocol.Message{Type: protocol.TypeNext})
	inner.send(protocol.Message{Type: protocol.TypePrevious})
	inner.send(protocol.Message{Type: protocol.TypeNotifications})
	inner.next("the end of those", isType(protocol.TypeNotifications))
	r := ts.Get(id)
	if r.Record.Claude == nil || r.Record.Claude.Look == "" {
		t.Error("what it asked has gone")
	}
	if n := len(r.Term.View().Lines); n != rows || n == 7 {
		t.Errorf("it's %d rows high, not %d", n, rows)
	}
	// Nor does a change to the tab, or its coming back after a restart, size it
	// for that window or take what it asked as seen.
	ts.Rename(id, "other")
	ts.events.push(Event{EventAdded, id})
	inner.next("its new name", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && slices.ContainsFunc(m.Tabs, func(i protocol.TabInfo) bool { return i.Name == "other" })
	})
	time.Sleep(300 * time.Millisecond) // for what would come of it
	if r := ts.Get(id); len(r.Term.View().Lines) != rows || r.Record.Claude.Look == "" || r.LastUser != "" {
		t.Errorf("after a change it's %d rows high, asks %q and was last used by %q", len(r.Term.View().Lines), r.Record.Claude.Look, r.LastUser)
	}
	if len(srv.windowsOn(id)) > 0 || srv.heldByWindow(id) || srv.shownInWindow(id) {
		t.Error("it counts as on screen")
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if !srv.lastInput.Equal(used) {
		t.Error("InOut counts as in use")
	}
}

// A window in a tab can have started the server, which is then under that tab,
// and so is all it starts. None of that is in the tab.
func TestWhatAServerUnderATabStartsIsntInTheTab(t *testing.T) {
	_, ts, _, _, _ := askServer(t)
	at := filepath.Join(t.TempDir(), "pid")
	tab, err := ts.Open("", Opening{Kind: "command", Cwd: t.TempDir(), Argv: []string{"sh", "-c", "sleep 60 & echo $! >" + at + "; wait"}})
	must(t, err)
	pid := 0
	eventually(t, busy, "its program", func() bool {
		data, _ := os.ReadFile(at)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		return pid > 0
	})
	if got := heldUnder(pid, os.Getpid()); got != tab.Record.ID {
		t.Errorf("in the tab it's in %q", got)
	}
	// The tab's own program as the server. A real one has a session to itself.
	if got := heldAbove(pid, tab.Term.ProgramPID()); got != "" {
		t.Errorf("started by the server it's in %q", got)
	}
}

// A tab's program can have ended before InOut writes it down. What it left
// running is still that tab's.
func TestWhatAnEndedProgramLeftIsKnown(t *testing.T) {
	srv, ts, _, dial, win := askServer(t)
	win.greetAsking()
	left := aProgramApart(t)
	ts.programs.noteEnded(proc.Session(left))
	for _, when := range []string{"as it is", "after a restart"} {
		if _, m := windowAs(t, dial, left); m.Type != protocol.TypeError || !m.NoWindow {
			t.Errorf("%s: answered %s %q", when, m.Type, m.Text)
		}
		if srv.usersOwn(left, "", nil) {
			t.Errorf("%s: it's taken for the user's own", when)
		}
		ts.programs = loadPrograms()
	}
}

// What a session typed in the user's shell and left there isn't the user's own
// once the tab has closed, as it wasn't before.
func TestWhatASessionLeftInTheUsersShellIsAskedAbout(t *testing.T) {
	srv, ts, _, _, _ := askServer(t)
	at := filepath.Join(t.TempDir(), "pid")
	shell, err := ts.Open("", Opening{Kind: "command", Cwd: t.TempDir(), Argv: []string{"sh"}})
	must(t, err)
	must(t, srv.typeInto(shell.Record.ID, "nohup sleep 60 >/dev/null 2>&1 & echo $! >"+at, true))
	pid := 0
	eventually(t, busy, "what it leaves", func() bool {
		data, _ := os.ReadFile(at)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		return pid > 0 && proc.Name(pid) == "sleep"
	})
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	if srv.usersOwn(pid, "", nil) {
		t.Error("it's taken for the user's own while the tab is open")
	}
	ts.Close(shell.Record.ID)
	eventually(t, busy, "the tab to go", func() bool { return ts.Get(shell.Record.ID) == nil && heldTab(pid) == "" })
	if srv.usersOwn(pid, "", nil) {
		t.Error("it's taken for the user's own once the tab has closed")
	}
}

// leavesOne is a command that leaves a program running which calls itself name,
// and the file its pid goes in.
func leavesOne(t *testing.T, name string) (argv []string, at string) {
	at = filepath.Join(t.TempDir(), "pid")
	return []string{"bash", "-c", "(trap '' HUP; exec -a " + name + " sleep 60 >/dev/null 2>&1) & echo $! >" + at + "; wait"}, at
}

// theOneLeft is its pid, once it runs under that name.
func theOneLeft(t *testing.T, at, name string) int {
	t.Helper()
	pid := 0
	eventually(t, busy, "what it leaves", func() bool {
		data, _ := os.ReadFile(at)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		return pid > 0 && proc.Name(pid) == name
	})
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	return pid
}

// What a program calls itself changes nothing of whose it is.
func TestWhatAProgramIsCalledDoesntMatter(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	argv, at := leavesOne(t, "tmux")
	tab, err := ts.Open(ids["agent"], Opening{Kind: "command", Cwd: t.TempDir(), Argv: argv})
	must(t, err)
	pid := theOneLeft(t, at, "tmux")
	ts.Close(tab.Record.ID)
	eventually(t, busy, "the tab to go", func() bool { return ts.Get(tab.Record.ID) == nil && heldTab(pid) == "" })
	if _, m := windowAs(t, dial, pid); m.Type != protocol.TypeError || !m.NoWindow {
		t.Errorf("answered %s %q", m.Type, m.Text)
	}
	if srv.usersOwn(pid, "", nil) {
		t.Error("it's taken for the user's own")
	}
}

// A tab can close while its program is started, which InOut then ends. What that
// left running is still the tab's.
func TestAProgramStartedForATabThatClosedIsKnown(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	argv, at := leavesOne(t, "sleep")
	rec := ts.Get(ids["agent"]).Record
	rec.ID, rec.Kind, rec.Argv, rec.Cwd, rec.OpenedBy = "c105ed", "command", argv, t.TempDir(), &store.Opener{Tab: ids["agent"]}
	tm, err := ts.launch(rec, "")
	must(t, err)
	pid := theOneLeft(t, at, "sleep")
	if srv.usersOwn(pid, "", nil) {
		t.Error("it's taken for the user's own while its tab isn't listed")
	}
	tm.Close()
	eventually(t, busy, "its holder to go", func() bool { return heldTab(pid) == "" })
	if _, m := windowAs(t, dial, pid); m.Type != protocol.TypeError || !m.NoWindow {
		t.Errorf("answered %s %q", m.Type, m.Text)
	}
	if srv.usersOwn(pid, "", nil) {
		t.Error("it's taken for the user's own")
	}
}

// With too many to remember, one that still runs is kept, however old, and none
// is from before the computer started.
func TestWhichProgramsAreRemembered(t *testing.T) {
	askServer(t)
	runs := aProgramApart(t)
	p := &tabPrograms{kept: map[int]tabProgram{runs: {PID: runs, Started: startedAt(runs), Noted: time.Now().Unix() - 1000}}}
	const none = 10_000_000 // above any pid
	for i := range programsKept {
		p.kept[none+i] = tabProgram{PID: none + i, Noted: time.Now().Unix() - 500 + int64(i%2)}
	}
	p.keep(none-1, 0)
	if len(p.kept) != programsKept {
		t.Errorf("%d are kept", len(p.kept))
	}
	for _, pid := range []int{runs, none - 1} {
		if _, ok := p.kept[pid]; !ok {
			t.Errorf("%d isn't", pid)
		}
	}
	for boot, want := range map[string]int{proc.Boot(): 1, "another": 0} {
		must(t, os.WriteFile(programsFile(), []byte(`{"boot": "`+boot+`", "programs": [{"pid": 10000001}]}`), 0o600))
		if got := loadPrograms().kept; len(got) != want {
			t.Errorf("from boot %q it reads %v", boot, got)
		}
	}
	if proc.Boot() == "" {
		t.Error("nothing says which boot this is")
	}
}

// A program that ended before the server had connected is in what its holder wrote.
func TestAProgramThatEndedAtOnceIsRemembered(t *testing.T) {
	_, ts, ids, _, _ := askServer(t)
	rec := ts.Get(ids["agent"]).Record
	rec.ID = "e4ded"
	must(t, os.WriteFile(paths.HolderExit(rec.ID), []byte(`{"code":0,"pid":10000003}`), 0o600))
	if err := ts.exitOf(rec); !onlyGone(err) {
		t.Error(err)
	}
	if _, ok := ts.programs.kept[10000003]; !ok {
		t.Error("it isn't")
	}
}
