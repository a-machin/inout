package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/testprocs"
)

// harnessTabServer is a server with InOut's roles installed, the harness left
// fresh after 30 minutes, and a fake claude that writes its arguments to
// the file it returns.
func harnessTabServer(t *testing.T) (*Server, *Tabs, string) {
	t.Helper()
	dir := setup(t)
	if err := roles.InstallBuiltins(paths.Roles()); err != nil {
		t.Fatal(err)
	}
	bin, err := testprocs.FakeClaude(filepath.Join(dir, "fakebin"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	argvFile := filepath.Join(dir, "claude-argv")
	t.Setenv(testprocs.FakeClaudeArgvEnv, argvFile)
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, Harness: settings.Harness{FreshAfterMinutes: 30}})
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	return srv, ts, argvFile
}

// harnessWant is the argv the harness's Claude is started with for session.
func harnessWant(t *testing.T, session string) []string {
	t.Helper()
	role, err := roles.Load(paths.Roles(), roles.Harness)
	if err != nil {
		t.Fatal(err)
	}
	return append(roleArgv(t, role, ""), "--session-id", session, "--", "Read memory.md in this folder, then wait for the user.")
}

// startedHarness opens the harness and waits for its Claude to start, then
// says its Claude was last active at last and is done.
func startedHarness(t *testing.T, srv *Server, ts *Tabs, argvFile string, last time.Time) (string, *Tab) {
	t.Helper()
	id := srv.ensureHarness()
	if id == "" {
		t.Fatal("ensureHarness opened no harness")
	}
	fakeClaudeArgv(t, argvFile)
	os.Remove(argvFile)
	ts.update(id, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: r.ClaudeSession, State: claude.Done, Since: last}
		return true
	})
	return id, ts.Get(id)
}

func TestEnsureHarnessOnce(t *testing.T) {
	srv, ts, argvFile := harnessTabServer(t)
	loose, err := ts.New("shell", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := srv.ensureHarness()
	if id == "" {
		t.Fatal("ensureHarness opened no harness")
	}
	if again := srv.ensureHarness(); again != id {
		t.Fatalf("ensureHarness again gave %q, want %q", again, id)
	}
	n := 0
	for _, tab := range ts.List() {
		if tab.Record.Role == roles.Harness {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d tabs in the harness role, want 1", n)
	}
	r := ts.Get(id).Record
	if r.Kind != "claude" || r.ProjectID != "" || r.Parent != "" || r.OpenedBy != nil {
		t.Fatalf("the harness's record %+v", r)
	}
	if r.Cwd != paths.Harness() {
		t.Fatalf("the harness works in %q, want %q", r.Cwd, paths.Harness())
	}
	if b, err := os.ReadFile(filepath.Join(paths.Harness(), "memory.md")); err != nil || len(b) != 0 {
		t.Fatalf("memory.md: %q, %v; want it there and empty", b, err)
	}
	if want := harnessWant(t, r.ClaudeSession); !slices.Equal(r.Argv, want) {
		t.Fatalf("the harness's argv %q\nwant %q", r.Argv, want)
	}
	if got, want := fakeClaudeArgv(t, argvFile), launchArgv(r)[1:]; !slices.Equal(got, want) {
		t.Fatalf("claude got %q\nwant %q", got, want)
	}
	var top []string
	for _, rec := range treeOrder(records(ts), "") {
		top = append(top, rec.ID)
	}
	if !slices.Equal(top, []string{id, loose.Record.ID}) {
		t.Fatalf("the top level is %v, want the harness %s first", top, id)
	}
}

// A harness brought back from tabs.json, while it is still waiting to be
// started, is the harness: no second one is opened, and memory.md A wrote
// is left alone.
func TestEnsureHarnessKeepsARestoredOne(t *testing.T) {
	srv, ts, _ := harnessTabServer(t)
	if err := os.MkdirAll(paths.Harness(), 0o700); err != nil {
		t.Fatal(err)
	}
	memory := filepath.Join(paths.Harness(), "memory.md")
	if err := os.WriteFile(memory, []byte("kept\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	prepareStart(ts, []store.TabRecord{{ID: "h1", Kind: "claude", Role: roles.Harness, ClaudeSession: "s",
		Cwd: paths.Harness(), Argv: []string{"claude", "--session-id", "s"}}})
	if got := srv.ensureHarness(); got != "h1" {
		t.Fatalf("ensureHarness gave %q, want the restored h1", got)
	}
	if got := srv.openHarness("w", time.Now()); got != "h1" {
		t.Fatalf("openHarness gave %q, want the restored h1", got)
	}
	if n := len(ts.List()); n != 0 {
		t.Fatalf("%d tabs were opened beside the restored harness", n)
	}
	if b, _ := os.ReadFile(memory); string(b) != "kept\n" {
		t.Fatalf("memory.md is now %q", b)
	}
}

func TestOpenHarnessFreshAfterIdle(t *testing.T) {
	srv, ts, argvFile := harnessTabServer(t)
	now := time.Now()
	id, before := startedHarness(t, srv, ts, argvFile, now)
	program := before.Term.ProgramPID()

	if got := srv.openHarness("w", now.Add(31*time.Minute)); got != id {
		t.Fatalf("openHarness gave %q, want %q", got, id)
	}
	after := ts.Get(id)
	if after == nil {
		t.Fatal("the harness tab went")
	}
	r := after.Record
	if r.ClaudeSession == before.Record.ClaudeSession || r.Claude != nil {
		t.Fatalf("session %q (was %q), Claude %+v: want a new session", r.ClaudeSession, before.Record.ClaudeSession, r.Claude)
	}
	if after.Term.ProgramPID() == program {
		t.Fatal("the harness's program is the same one")
	}
	if want := harnessWant(t, r.ClaudeSession); !slices.Equal(r.Argv, want) {
		t.Fatalf("the harness's argv %q\nwant %q", r.Argv, want)
	}
	if got, want := fakeClaudeArgv(t, argvFile), launchArgv(r)[1:]; !slices.Equal(got, want) {
		t.Fatalf("claude got %q\nwant %q", got, want)
	}
	if r.Role != roles.Harness || r.Cwd != paths.Harness() || r.Order != before.Record.Order {
		t.Fatalf("the harness's record after %+v", r)
	}
	eventually(t, 5*time.Second, "the old program to end", func() bool { return !isRunning(program) })
}

func TestOpenHarnessKeepsRecent(t *testing.T) {
	srv, ts, argvFile := harnessTabServer(t)
	now := time.Now()
	id, before := startedHarness(t, srv, ts, argvFile, now)
	srv.openHarness("w", now.Add(10*time.Minute))
	after := ts.Get(id)
	if after.Term.ProgramPID() != before.Term.ProgramPID() || after.Record.ClaudeSession != before.Record.ClaudeSession {
		t.Fatal("the harness was started fresh after 10 minutes")
	}
}

// A Claude still working, or waiting on A, isn't idle however long ago its
// turn started.
func TestOpenHarnessKeepsABusyClaude(t *testing.T) {
	srv, ts, argvFile := harnessTabServer(t)
	now := time.Now()
	id, before := startedHarness(t, srv, ts, argvFile, now)
	for _, state := range []claude.State{claude.Working, claude.NeedsYou} {
		ts.update(id, func(r *store.TabRecord) bool { r.Claude.State = state; return true })
		srv.openHarness("w", now.Add(31*time.Minute))
		if ts.Get(id).Term.ProgramPID() != before.Term.ProgramPID() {
			t.Fatalf("a harness %s was started fresh", state)
		}
	}
}

// Review Focus 5: a window showing the harness is A being with it, so the
// drop-down opened 31 minutes after Claude's last activity, while a window
// shows it, doesn't start it fresh.
func TestNoFreshWhileShown(t *testing.T) {
	srv, ts, argvFile := harnessTabServer(t)
	now := time.Now()
	id, before := startedHarness(t, srv, ts, argvFile, now)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	eventually(t, 10*time.Second, "the window to show the harness", func() bool { return srv.shownInWindow(id) })

	srv.openHarness("w", now.Add(31*time.Minute))
	if ts.Get(id).Term.ProgramPID() != before.Term.ProgramPID() {
		t.Fatal("the harness was started fresh while a window showed it")
	}
}

// Idle counts from the last time a window showed the harness, when that is
// later than its Claude's last activity.
func TestOpenHarnessCountsFromLastShown(t *testing.T) {
	srv, ts, argvFile := harnessTabServer(t)
	now := time.Now()
	var at atomic.Int64 // the server's clock, as minutes after now
	srv.setClock(func() time.Time { return now.Add(time.Duration(at.Load()) * time.Minute) })
	id, before := startedHarness(t, srv, ts, argvFile, now)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	eventually(t, 10*time.Second, "the window to show the harness", func() bool { return srv.shownInWindow(id) })
	at.Store(25)
	c.show("", 80, 24)
	// The window stops showing it a moment before the server notes when.
	eventually(t, 10*time.Second, "the server to note when the window left the harness", func() bool {
		srv.harnessMu.Lock()
		defer srv.harnessMu.Unlock()
		return srv.harnessShown.Equal(now.Add(25 * time.Minute))
	})
	if srv.shownInWindow(id) {
		t.Fatal("the window still shows the harness")
	}

	srv.openHarness("w", now.Add(40*time.Minute)) // 15 minutes since it was shown
	if ts.Get(id).Term.ProgramPID() != before.Term.ProgramPID() {
		t.Fatal("the harness was started fresh 15 minutes after a window last showed it")
	}
}

// records is every listed tab's record.
func records(ts *Tabs) []store.TabRecord {
	var out []store.TabRecord
	for _, tab := range ts.List() {
		out = append(out, tab.Record)
	}
	return out
}

// A starting server opens the harness; one started after a restart finds
// the harness tabs.json kept and opens no second one.
func TestRunOpensTheHarness(t *testing.T) {
	dir := setup(t)
	harnessAtStart = true
	t.Cleanup(func() { harnessAtStart = false })
	srv := runServer(t, dir)
	c := dial(t)
	harness := func(tabs []protocol.TabInfo) bool {
		return len(tabs) == 1 && tabs[0].Kind == "claude" && tabs[0].Name == "Harness"
	}
	tabs := c.hello()
	if !harness(tabs) {
		tabs = c.next("the harness to open", func(m protocol.Message) bool {
			return m.Type == protocol.TypeTabs && harness(m.Tabs)
		}).Tabs
	}
	id := tabs[0].ID
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)

	runServer(t, dir)
	dial(t).helloRestored(id)
	time.Sleep(time.Second) // time for a second harness to open, if one would
	if tabs := dial(t).hello(); len(tabs) != 1 || tabs[0].ID != id {
		t.Fatalf("after the restart the tabs are %+v, want only the harness %s", tabs, id)
	}
}

// harnessTabs is the ids of the listed tabs in the harness's role.
func harnessTabs(ts *Tabs) []string {
	var out []string
	for _, tab := range ts.List() {
		if tab.Record.Role == roles.Harness {
			out = append(out, tab.Record.ID)
		}
	}
	return out
}

// Reopening a closed harness after another was opened goes to the live one,
// so there is never a second tab that can read every tab.
func TestReopeningAClosedHarnessGoesToTheLiveOne(t *testing.T) {
	srv, ts, argvFile := harnessTabServer(t)
	old, _ := startedHarness(t, srv, ts, argvFile, time.Now())
	closeAndWait(t, ts, old)
	live := srv.ensureHarness()
	if live == "" || live == old {
		t.Fatalf("ensureHarness gave %q after %q closed", live, old)
	}
	got, err := ts.Reopen(old, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Existing || got.Tab.Record.ID != live {
		t.Fatalf("reopen gave %s (existing %v), want the live harness %s", got.Tab.Record.ID, got.Existing, live)
	}
	if h := harnessTabs(ts); !slices.Equal(h, []string{live}) {
		t.Fatalf("harness tabs %v, want only %s", h, live)
	}
	if h := closedIDs(ts); slices.Contains(h, old) {
		t.Fatalf("the closed harness is still in the tab history: %v", h)
	}
}

// With no live harness, reopening the closed one opens the harness as
// ensureHarness does.
func TestReopeningAClosedHarnessOpensOneWhenThereIsNone(t *testing.T) {
	srv, ts, argvFile := harnessTabServer(t)
	old, _ := startedHarness(t, srv, ts, argvFile, time.Now())
	closeAndWait(t, ts, old)
	got, err := ts.Reopen(old, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if h := harnessTabs(ts); !slices.Equal(h, []string{got.Tab.Record.ID}) {
		t.Fatalf("harness tabs %v, want only the reopened %s", h, got.Tab.Record.ID)
	}
	if again := srv.ensureHarness(); again != got.Tab.Record.ID {
		t.Fatalf("ensureHarness gave %q, want %q", again, got.Tab.Record.ID)
	}
}

// Tabs with no server to ask reopen a closed harness as plain Claude at
// the top level, never in the harness's role.
func TestReopeningAClosedHarnessWithoutAServerIsPlainClaude(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	ts.closedTabs.insert(0, closedTab{Record: store.TabRecord{ID: "h1", Kind: "claude", Role: roles.Harness,
		Key: "1A", Title: "Harness", ProjectID: "p1", ClaudeSession: "s", Cwd: dir}})
	got, err := ts.Reopen("h1", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	r := ts.Get(got.Tab.Record.ID).Record
	if r.Role != "" || r.Key != "" || r.Title != "" || r.ProjectID != "" || r.Kind != "claude" {
		t.Fatalf("reopened %+v", r)
	}
}

// A harness message naming a project asks for that project's main agent,
// with none of the harness's fresh-start rules (they would count a window
// showing the harness). A project with no main agent gets the harness.
func TestHarnessMessageWithProjectGivesMain(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	c.show(ids["main"], 80, 24, ids["main"])
	c.inProjectNow("ab-642")
	before := func() time.Time {
		srv.harnessMu.Lock()
		defer srv.harnessMu.Unlock()
		return srv.harnessShown
	}
	shown := before()

	c.send(protocol.Message{Type: protocol.TypeHarness, ID: "a1", Project: "ab-642"})
	if m := c.next("the main agent", isType(protocol.TypeHarness)); m.ID != "a1" || m.Tab != ids["main"] {
		t.Fatalf("reply %+v, want the main agent %s", m, ids["main"])
	}
	if got := before(); !got.Equal(shown) {
		t.Fatalf("harnessShown moved from %v to %v: the harness's rules ran", shown, got)
	}

	// A project with none has its own started: never the main harness.
	c.send(protocol.Message{Type: protocol.TypeHarness, ID: "a2", Project: "ab-700"})
	m := c.next("its own harness", isType(protocol.TypeHarness))
	if r, ok := srv.tabs.listedRecord(m.Tab); m.ID != "a2" || !ok || r.ProjectID != "ab-700" || r.Key != "main" || m.Tab == ids["harness"] {
		t.Fatalf("reply %+v (%+v), want a harness of ab-700's own", m, r)
	}
	c.send(protocol.Message{Type: protocol.TypeHarness, ID: "a3", Project: "gone"})
	if m := c.next("a refusal", isType(protocol.TypeError)); m.ID != "a3" || !strings.Contains(m.Text, "that project has gone") {
		t.Fatalf("reply %+v, want a refusal for a project that isn't there", m)
	}
}

// A prompt A has half typed isn't dropped, however long the harness has been
// idle.
func TestHarnessWithADraftIsNotStartedFresh(t *testing.T) {
	srv, ts, argvFile := harnessTabServer(t)
	now := time.Now()
	id, _ := startedHarness(t, srv, ts, argvFile, now)
	srv.drafting(id, true)
	before := ts.Get(id).Record.ClaudeSession
	srv.openHarness("w", now.Add(31*time.Minute))
	if after := ts.Get(id).Record.ClaudeSession; after != before {
		t.Fatalf("started fresh, from %s to %s", before, after)
	}
}
