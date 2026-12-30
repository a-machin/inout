package server

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/emoji"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/repos"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/testprocs"
	"github.com/AaronMachin/inout/internal/theme"
)

// testBinDir is this run's folder, where TestMain puts the binaries it
// builds. Everything started from it goes when the tests end, however they do.
var testBinDir string

// TestMain builds inout once and points SpawnHolder at it.
func TestMain(m *testing.M) {
	run := testprocs.Guard()
	dir := run.Dir
	testBinDir = dir
	repos.RootTimeout = busy
	bin := filepath.Join(dir, "inout")
	if err := testprocs.Build(bin, "cmd/inout", "-tags", "inouttest"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		run.Exit(1)
	}
	os.Setenv("INOUT_BIN", bin)
	// A test that forgets setup still never reads or writes A's live state
	// or config (tabs.json, closed.json, notifications.json, the socket):
	// by default they are in this run's own folder.
	for _, v := range []string{"INOUT_STATE_DIR", "INOUT_CONFIG_DIR"} {
		os.Setenv(v, filepath.Join(dir, "default-"+strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(v, "INOUT_"), "_DIR"))))
	}
	os.Setenv("INOUT_SOCKET", "")
	os.Setenv("INOUT_TAB_ID", "")
	os.Unsetenv("INOUT_RESTARTED") // a session InOut reopened has it, and its tests would pass it on
	var err error
	if fakePluginBin, err = testprocs.BuildFakePlugin(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		run.Exit(1)
	}
	// A server opens the harness, a Claude tab, as it starts: never the real claude.
	quiet, err := testprocs.QuietClaude(filepath.Join(dir, "quietclaude"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		run.Exit(1)
	}
	os.Setenv("PATH", quiet+":"+os.Getenv("PATH"))
	emojiSeed = func() int64 { return 1 }
	claudeGap = shortGap    // realClaudeGap puts it back
	improveAfter = 0        // or a test of it would take a minute
	harnessAtStart = false  // TestRunOpensTheHarness turns it on
	standingAtStart = false // the TestRunStanding tests turn it on
	run.Exit(run.Tests(m, 3))
}

// shortGap is claudeGap in the tests, but for those that call realClaudeGap.
const shortGap = 100 * time.Millisecond

// asBuilt is claudeGap as InOut has it.
var asBuilt = claudeGap

// realClaudeGap starts Claude tabs as far apart as InOut does, for a test
// about that, or one that needs a restore still going. Call it before
// anything starts one.
func realClaudeGap(t *testing.T) {
	t.Helper()
	claudeGap = asBuilt
	t.Cleanup(func() { claudeGap = shortGap })
}

// setup gives the test its own short state and config folders (holder
// socket paths must stay under macOS's 104 bytes) and returns the folder.
func setup(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(testBinDir, "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("INOUT_STATE_DIR", dir)
	t.Setenv("INOUT_CONFIG_DIR", dir)
	// Never A's live server: a call goes to this test's socket.
	t.Setenv("INOUT_SOCKET", "")
	t.Setenv("INOUT_TAB_ID", "")
	cleanupHolders(t)
	return dir
}

// cleanupHolders makes sure that, when the test ends, no holder it started
// is left running, nor any holder's program: each holder socket still in the
// state folder is dialled and its program's group killed, then every process
// whose command line names the state folder (the holders) is killed. Cleanups
// run last first, so this runs before the folder is removed.
func cleanupHolders(t *testing.T) {
	t.Helper()
	dir := paths.StateDir()
	t.Cleanup(func() { killHolders(dir) })
}

// newTabs makes a Tabs whose programs are hung up when the test ends. Its
// Claude home is a folder of its own, with no transcripts until transcripts
// puts some there.
func newTabs(t *testing.T) *Tabs {
	t.Helper()
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: true, ArchiveAfterHours: 24})
	ts.claudeHome = t.TempDir()
	t.Cleanup(ts.CloseAll)
	return ts
}

// busy is how long to wait for something a busy Mac may take many seconds
// over, when nothing in InOut would put it right late and so hide a fault. A
// shorter wait has a reason to be short.
const busy = 30 * time.Second

func eventually(t *testing.T, within time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %v waiting for %s", within, what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitEvent reads events until one of kind for tab arrives.
func waitEvent(t *testing.T, ts *Tabs, kind, tab string) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case e := <-ts.Events():
			if e.Kind == kind && e.Tab == tab {
				return
			}
		case <-timeout:
			t.Fatalf("no %q event for %s", kind, tab)
		}
	}
}

func saved(t *testing.T) []store.TabRecord {
	t.Helper()
	recs, err := store.LoadTabs(paths.Tabs())
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

// savedSoon waits for tabs.json to match. It's saved saveDelay after a
// change, but a busy Mac can take longer than a second over it.
func savedSoon(t *testing.T, what string, ok func([]store.TabRecord) bool) {
	t.Helper()
	eventually(t, 10*time.Second, what, func() bool { return ok(saved(t)) })
}

func ids(tabs []*Tab) []string {
	var out []string
	for _, tab := range tabs {
		out = append(out, tab.Record.ID)
	}
	return out
}

func screenHas(tab *Tab, s string) bool {
	lines, _, _ := tab.Term.Screen()
	return strings.Contains(strings.Join(lines, "\n"), s)
}

func TestNewRenameMoveClose(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	var made []*Tab
	for range 3 {
		tab, err := ts.New("command", "", "", []string{"sleep", "60"})
		if err != nil {
			t.Fatal(err)
		}
		waitEvent(t, ts, "added", tab.Record.ID)
		made = append(made, tab)
	}
	a, b, c := made[0].Record.ID, made[1].Record.ID, made[2].Record.ID
	savedSoon(t, "three saved tabs", func(r []store.TabRecord) bool { return len(r) == 3 })
	if got := ids(ts.List()); !reflect.DeepEqual(got, []string{a, b, c}) {
		t.Fatalf("list order %v", got)
	}
	if tab := ts.Get(a); tab.Record.Name != "sleep" || tab.Record.Renamed || tab.Record.Kind != "command" {
		t.Fatalf("new record %+v", tab.Record)
	}

	ts.Rename(b, "build")
	waitEvent(t, ts, "changed", b)
	savedSoon(t, "the rename", func(r []store.TabRecord) bool {
		for _, rec := range r {
			if rec.ID == b {
				return rec.Name == "build" && rec.Renamed
			}
		}
		return false
	})

	ts.Move(c, 0)
	waitEvent(t, ts, "changed", c)
	if got := ids(ts.List()); !reflect.DeepEqual(got, []string{c, a, b}) {
		t.Fatalf("after move %v", got)
	}
	savedSoon(t, "the move", func(r []store.TabRecord) bool {
		order := map[string]int{}
		for _, rec := range r {
			order[rec.ID] = rec.Order
		}
		return order[c] < order[a] && order[a] < order[b]
	})

	ts.Close(a)
	waitEvent(t, ts, "removed", a)
	if ts.Get(a) != nil {
		t.Fatal("closed tab still listed")
	}
	savedSoon(t, "the close", func(r []store.TabRecord) bool { return len(r) == 2 })
}

func TestSavesOncePerBurst(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", "", "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	savedSoon(t, "the new tab", func(r []store.TabRecord) bool { return len(r) == 1 })
	for i := range 20 {
		ts.Rename(tab.Record.ID, "n"+strconv.Itoa(i))
	}
	savedSoon(t, "the last rename", func(r []store.TabRecord) bool { return r[0].Name == "n19" })
	if ts.saves.Load() > 3 { // one for New, one for the burst, and slack for a burst split by the timer
		t.Fatalf("%d saves for a burst of renames", ts.saves.Load())
	}
}

func TestNewKinds(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)

	sh, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sh.Record.Argv, []string{"/bin/sh", "-l"}) {
		t.Fatalf("shell argv %v", sh.Record.Argv)
	}

	cl, err := ts.New("claude", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cl.Record.ClaudeSession) != 36 ||
		!reflect.DeepEqual(cl.Record.Argv, []string{"claude", "--session-id", cl.Record.ClaudeSession}) {
		t.Fatalf("claude record %+v", cl.Record)
	}
	args := claudeArgs(t, dir, cl.Record.ID)
	if args[0] != "--session-id "+cl.Record.ClaudeSession {
		t.Fatalf("claude ran with %q", args[0])
	}

	resumed, err := ts.New("command", dir, "", []string{"claude", "--resume", "sess-9", "resume"})
	if err != nil {
		t.Fatal(err)
	}
	if r := resumed.Record; r.Kind != "claude" || r.ClaudeSession != "sess-9" ||
		!reflect.DeepEqual(r.Argv, []string{"claude", "--resume", "sess-9", "resume"}) {
		t.Fatalf("resumed record %+v", r)
	}

	named, err := ts.New("command", dir, "logs", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	if named.Record.Name != "logs" || !named.Record.Renamed {
		t.Fatalf("named record %+v", named.Record)
	}
}

func TestProgramExitRemovesTabAndExitFile(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", "", "", []string{"sh", "-c", "sleep 0.5; exit 3"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	waitEvent(t, ts, "removed", id)
	if ts.Get(id) != nil {
		t.Fatal("tab still listed")
	}
	if _, err := os.Stat(paths.HolderExit(id)); !os.IsNotExist(err) {
		t.Fatalf("exit file still there: %v", err)
	}
	if _, err := os.Stat(paths.HolderLog(id)); !os.IsNotExist(err) {
		t.Fatalf("holder log still there: %v", err)
	}
	savedSoon(t, "no tabs", func(r []store.TabRecord) bool { return len(r) == 0 })
}

func TestModesSaved(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	// Turn on the alternate screen and SGR mouse once a file appears.
	script := `while [ ! -e go ]; do sleep 0.05; done; printf '\033[?1049h\033[?1006h'; exec sleep 60`
	tab, err := ts.New("command", dir, "", []string{"sh", "-c", script})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "modes on the term", func() bool { return tab.Term.Modes().AltScreen })
	savedSoon(t, "the modes", func(r []store.TabRecord) bool {
		return len(r) == 1 && r[0].Modes.AltScreen && reflect.DeepEqual(r[0].Modes.Mouse, []int{1006})
	})
}

// holderPID finds the holder process for tab id.
func holderPID(t *testing.T, id string) int {
	t.Helper()
	procs := holderProcs(id)
	if len(procs) == 0 {
		t.Fatalf("no holder running for tab %s", id)
	}
	return procs[0].PID
}

func TestKilledHolderIsRestored(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	oldTerm := tab.Term
	oldPID, _, _ := oldTerm.Info()
	if err := syscall.Kill(holderPID(t, id), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the tab to come back", func() bool {
		got := ts.Get(id)
		return got != nil && got.Term != oldTerm
	})
	got := ts.Get(id)
	if got.Record.Kind != "shell" || !reflect.DeepEqual(got.Record.Argv, []string{"/bin/sh", "-l"}) {
		t.Fatalf("restored record %+v", got.Record)
	}
	eventually(t, 5*time.Second, "a new program", func() bool {
		pid, name, _ := got.Term.Info()
		return pid != 0 && pid != oldPID && name == "sh"
	})
	savedSoon(t, "the restored shell", func(r []store.TabRecord) bool {
		return len(r) == 1 && r[0].Kind == "shell"
	})
}

// reopenTabs off is about what Start does with tabs lost before it: a tab
// whose holder is killed while the server runs still gets a new program
// and stays in the bar, not in the tab history.
func TestKilledHolderIsRestoredWithReopenTabsOff(t *testing.T) {
	dir := setup(t)
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: false})
	t.Cleanup(ts.CloseAll)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	oldTerm := tab.Term
	oldPID, _, _ := oldTerm.Info()
	if err := syscall.Kill(holderPID(t, id), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the tab to come back", func() bool {
		got := ts.Get(id)
		return got != nil && got.Term != oldTerm
	})
	got := ts.Get(id)
	eventually(t, 5*time.Second, "a new program", func() bool {
		pid, name, _ := got.Term.Info()
		return pid != 0 && pid != oldPID && name == "sh"
	})
	if h := closedIDs(ts); len(h) != 0 {
		t.Fatalf("tab history %v, want none", h)
	}
}

func TestDetachedWhileHolderAnswersReattaches(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	pid, _, _ := tab.Term.Info()
	// A second connection takes the holder over, so the server's drops
	// while the holder carries on: the same thing the server sees when a
	// holder drops it for reading too slowly.
	nc, err := net.Dial("unix", paths.HolderSocket(id))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	eventually(t, 5*time.Second, "the tab to reattach", func() bool {
		got := ts.Get(id)
		return got != nil && got.Term != tab.Term
	})
	got := ts.Get(id)
	if got.Record.Kind != "command" || !reflect.DeepEqual(got.Record.Argv, []string{"sleep", "60"}) {
		t.Fatalf("record changed to %+v: it was restored, not reattached", got.Record)
	}
	if p, _, _ := got.Term.Info(); p != pid {
		t.Fatalf("pid %d, was %d", p, pid)
	}
}

func TestEventQueueDropsTabsTheReaderNeverSaw(t *testing.T) {
	q := idleEventQueue() // nothing delivered, so the test sees all that waits
	for i := range 1000 {
		id := strconv.Itoa(i)
		q.push(Event{EventAdded, id})
		q.push(Event{EventOutput, id})
		q.push(Event{EventChanged, id})
		q.push(Event{EventRemoved, id})
	}
	q.push(Event{EventAdded, "kept"})
	q.push(Event{EventOutput, "kept"})
	q.push(Event{EventOutput, "kept"})
	q.mu.Lock()
	got := slices.Clone(q.pending)
	q.mu.Unlock()
	want := []Event{{EventAdded, "kept"}, {EventOutput, "kept"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pending %v", got)
	}
}

// logBuffer collects what the package logs, safely across goroutines.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestFailedRestoreKeepsItsLog(t *testing.T) {
	dir := setup(t)
	logs := &logBuffer{}
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	// The tab comes back as a shell after its holder dies, and this shell can't be run.
	ts := NewTabs(settings.Settings{Shell: filepath.Join(dir, "no-such-shell"), Scrollback: 1000, ReopenTabs: true})
	t.Cleanup(ts.CloseAll)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	if err := syscall.Kill(holderPID(t, id), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ts, "removed", id)
	logPath := paths.HolderLog(id)
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("the holder log of the failed restore is gone: %v", err)
	}
	if !strings.Contains(string(b), "no-such-shell") {
		t.Fatalf("holder log doesn't say why: %q", b)
	}
	if !strings.Contains(logs.String(), "(see "+logPath+")") {
		t.Fatalf("server log doesn't point to the holder log: %q", logs.String())
	}
	if _, err := os.Stat(paths.HolderExit(id)); !os.IsNotExist(err) {
		t.Fatalf("exit file still there: %v", err)
	}
	savedSoon(t, "the tab dropped", func(r []store.TabRecord) bool { return len(r) == 0 })
}

// repoIn makes an empty git repository under dir and returns its path.
func repoIn(t *testing.T, name string) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo = filepath.Join(repo, name)
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return repo
}

func TestTabsGetRepoAndColour(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	one, two := repoIn(t, "one"), repoIn(t, "two")
	a, err := ts.New("shell", filepath.Join(one), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ts.New("shell", two, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "both tabs to get a repo and a colour", func() bool {
		ta, tb := ts.Get(a.Record.ID), ts.Get(b.Record.ID)
		return ta.Colour != "" && tb.Colour != ""
	})
	ta, tb := ts.Get(a.Record.ID), ts.Get(b.Record.ID)
	if ta.Record.Repo != one || tb.Record.Repo != two {
		t.Errorf("repos %q and %q, want %q and %q", ta.Record.Repo, tb.Record.Repo, one, two)
	}
	if ta.Colour == tb.Colour {
		t.Errorf("both repos are %s", ta.Colour)
	}
	msg := listMessage(ts.List(), "")
	for _, info := range msg.Tabs {
		tab := ts.Get(info.ID)
		if info.Repo != tab.Record.Repo || info.Colour != tab.Colour {
			t.Errorf("tabs message has %q %q for %s, want %q %q", info.Repo, info.Colour, info.ID, tab.Record.Repo, tab.Colour)
		}
	}
	savedSoon(t, "the repo in tabs.json", func(recs []store.TabRecord) bool {
		got := map[string]string{}
		for _, r := range recs {
			got[r.ID] = r.Repo
		}
		return got[a.Record.ID] == one && got[b.Record.ID] == two
	})
	cols := repos.Load(paths.ReposFile())
	colOne, _ := cols.For(one)
	colTwo, _ := cols.For(two)
	if colOne != ta.Colour || colTwo != tb.Colour {
		t.Errorf("repos.json doesn't hold the colours the tabs have")
	}
}

func TestTabsRepoFollowsFolderAndColourStays(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	one, two := repoIn(t, "one"), repoIn(t, "two")
	tab, err := ts.New("shell", one, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "a colour", func() bool { return ts.Get(id).Colour != "" })
	first := ts.Get(id).Colour
	// Called straight in, so the info refresh putting the real folder back can't get in the way.
	ts.resolveRepo(id, two)
	got := ts.Get(id)
	if got.Record.Repo != two || got.Colour == first {
		t.Errorf("after cd: repo %q colour %q (was %q), want repo %q and a new colour", got.Record.Repo, got.Colour, first, two)
	}
	ts.resolveRepo(id, one)
	if got := ts.Get(id); got.Colour != first {
		t.Errorf("back in the first repo its colour is %q, want %q again", got.Colour, first)
	}
}

func resolved(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTabsRepoLookupRunsOncePerFolder(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	var runs atomic.Int64
	ts.rootOf = func(dir string) (string, bool) { runs.Add(1); return "", true }
	dir := resolved(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "a repo", func() bool { return ts.Get(id).Record.Repo != "" })
	for range 5 {
		ts.refreshRepo(id)
	}
	if n := runs.Load(); n != 1 {
		t.Errorf("looked up the repo %d times for one folder, want 1", n)
	}
}

func TestTabsOutsideGitIsNotARepo(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	dir := resolved(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "a repo", func() bool { return ts.Get(id).Record.Repo != "" })
	for _, d := range []string{resolved(t), resolved(t), resolved(t)} {
		ts.resolveRepo(id, d)
		got := ts.Get(id)
		if got.Colour != "" || got.Record.Repo != d {
			t.Errorf("in %s: repo %q colour %q, want the folder itself and no colour", d, got.Record.Repo, got.Colour)
		}
	}
	// The window is told, so it doesn't name the folder as a repo.
	notGit := func() bool { return newServer(ts, "").tabsMessage(ts.List()).Tabs[0].NotGit }
	if !notGit() {
		t.Error("a folder outside git isn't marked for the window")
	}
	time.Sleep(2 * saveDelay)
	if _, err := os.Stat(paths.ReposFile()); !os.IsNotExist(err) {
		t.Errorf("repos.json written for folders outside git (stat err %v)", err)
	}
	repo := repoIn(t, "r")
	ts.resolveRepo(id, repo)
	if got := ts.Get(id).Colour; got != theme.RepoColours[0] {
		t.Errorf("the first repository got %q, want the first colour, as no plain folder used one", got)
	}
	if notGit() {
		t.Error("a repo is marked as outside git")
	}
}

func TestSlowRepoLookupHoldsUpNeitherOutputNorDetach(t *testing.T) {
	dir := setup(t)
	// DetachAll leaves the holder running, so CloseAll can't stop it.
	t.Cleanup(func() { killHolders(dir) })
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000})
	release := make(chan struct{})
	ts.rootOf = func(dir string) (string, bool) { <-release; return "", true }
	t.Cleanup(ts.CloseAll)
	t.Cleanup(func() { close(release) }) // runs first, so a stuck lookup can't hold CloseAll
	tab, err := ts.New("shell", resolved(t), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	tab.Term.Paste("echo hello\n")
	waitEvent(t, ts, EventOutput, id)
	done := make(chan struct{})
	go func() { ts.DetachAll(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("DetachAll waited on a repo lookup")
	}
}

// A restart that comes while a new tab's program is starting, before the
// tab is listed, keeps the tab: it is saved, its program keeps running, and
// the next server brings it back.
func TestDetachWhileAddingKeepsTab(t *testing.T) {
	dir := setup(t)
	// DetachAll leaves the holder running, so CloseAll can't stop it.
	t.Cleanup(func() { killHolders(dir) })
	ts := newTabs(t)
	launched, release := make(chan string, 1), make(chan struct{})
	var releaseOnce sync.Once
	letGo := func() { releaseOnce.Do(func() { close(release) }) }
	launchedHook(func(id string) { launched <- id; <-release })
	t.Cleanup(func() { addLaunched.Store(nil) })
	t.Cleanup(letGo) // runs first, so a held add can't hold the cleanups
	added := make(chan error, 1)
	go func() {
		_, err := ts.New("command", dir, "", []string{"sleep", "60"})
		added <- err
	}()
	var id string
	select {
	case id = <-launched:
	case <-time.After(10 * time.Second):
		t.Fatal("the new tab's program didn't start")
	}
	ts.DetachAll()
	letGo()
	if err := <-added; !errors.Is(err, errStopping) {
		t.Errorf("add returned %v, want errStopping", err)
	}
	recs := saved(t)
	if got := savedIDs(recs); !reflect.DeepEqual(got, []string{id}) {
		t.Fatalf("saved %v, want the tab that was starting (%s)", got, id)
	}
	if !holderRunning(id) {
		t.Fatal("the starting tab's program was ended")
	}
	next := newTabs(t)
	Start(next, recs)
	back := next.Get(id)
	if back == nil {
		t.Fatalf("the next server didn't bring it back: %v", ids(next.List()))
	}
	if back.Record.Name != "sleep" {
		t.Errorf("brought back as %q, want sleep", back.Record.Name)
	}
}

func TestLookupFinishingAfterDetachWritesNothing(t *testing.T) {
	dir := setup(t)
	// DetachAll leaves the holder running, so CloseAll can't stop it.
	t.Cleanup(func() { killHolders(dir) })
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000})
	repo := repoIn(t, "late")
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	ts.rootOf = func(dir string) (string, bool) {
		once.Do(func() { close(started) })
		<-release
		return repo, true
	}
	t.Cleanup(ts.CloseAll)
	tab, err := ts.New("shell", resolved(t), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	ts.DetachAll()
	late := make(chan struct{})
	go func() { ts.resolveRepo(tab.Record.ID, tab.Record.Cwd); close(late) }()
	close(release)
	<-late
	time.Sleep(2 * saveDelay)
	if _, err := os.Stat(paths.ReposFile()); !os.IsNotExist(err) {
		t.Errorf("repos.json written after DetachAll (stat err %v)", err)
	}
	if ts.colours != nil {
		if probe, _ := ts.colours.For("/probe"); probe != theme.RepoColours[0] {
			t.Errorf("the late lookup used up a colour")
		}
	}
}

func TestLookupGitCouldNotAnswerIsAskedAgain(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	var calls atomic.Int64
	repo := repoIn(t, "slow")
	ts.rootOf = func(dir string) (string, bool) {
		if calls.Add(1) == 1 {
			return "", false // timed out
		}
		return repo, true
	}
	tab, err := ts.New("shell", resolved(t), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 10*time.Second, "the tab to get the repo's repo after the retry", func() bool {
		return ts.Get(id).Record.Repo == repo && ts.Get(id).Colour != ""
	})
}

// floatsOf is the listed tabs that are floats.
func floatsOf(ts *Tabs) []*Tab {
	var out []*Tab
	for _, tab := range ts.List() {
		if tab.Record.FloatOf != "" {
			out = append(out, tab)
		}
	}
	return out
}

// ownedShell starts a shell in dir that is a float of owner's, as a server
// from before shells had floats of their own left.
func ownedShell(ts *Tabs, owner, dir string) (*Tab, error) {
	if ts.Get(owner) == nil {
		return nil, errors.New("no such tab")
	}
	return ts.add(store.TabRecord{ID: newID(), Kind: "shell", Cwd: dir, Argv: ts.shellArgv(), FloatOf: owner}, "", false)
}

func TestClosingOwnerClosesItsFloat(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	other, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	ownedShell(ts, other.Record.ID, dir)
	if _, err := ownedShell(ts, owner.Record.ID, dir); err != nil {
		t.Fatal(err)
	}
	ts.Close(owner.Record.ID)
	eventually(t, 5*time.Second, "the owner and its float to go", func() bool { return len(ts.List()) == 2 })
	if fs := floatsOf(ts); len(fs) != 1 || fs[0].Record.FloatOf != other.Record.ID {
		t.Fatalf("floats left %+v", fs)
	}
}

func TestOwnerExitingClosesItsFloat(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "1"})
	if _, err := ownedShell(ts, owner.Record.ID, dir); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the owner and its float to go", func() bool { return len(ts.List()) == 0 })
}

func TestMoveCountsOwnersOnly(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	a, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	ownedShell(ts, a.Record.ID, dir)
	b, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	// a is 1st and b 2nd among owners; moving a to 2nd puts it after b.
	ts.Move(a.Record.ID, 1)
	var owners []string
	for _, tab := range ts.List() {
		if tab.Record.FloatOf == "" {
			owners = append(owners, tab.Record.ID)
		}
	}
	if want := []string{b.Record.ID, a.Record.ID}; !reflect.DeepEqual(owners, want) {
		t.Fatalf("owners %v, want %v", owners, want)
	}
}

func TestFloatsSurviveStart(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	owner, _ := first.New("command", dir, "", []string{"sleep", "60"})
	f, err := ownedShell(first, owner.Record.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	first.DetachAll()

	second := newTabs(t)
	Start(second, saved(t))
	back := second.Get(f.Record.ID)
	if back == nil || back.Record.FloatOf != owner.Record.ID || second.Get(owner.Record.ID) == nil {
		t.Fatalf("after Start: %v", ids(second.List()))
	}
}

func TestFloatWithoutItsOwnerIsClosedAtStart(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	owner, _ := first.New("command", dir, "", []string{"sleep", "60"})
	f, err := ownedShell(first, owner.Record.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	first.DetachAll()
	// The owner's program exited while no server ran.
	var recs []store.TabRecord
	for _, r := range saved(t) {
		if r.ID != owner.Record.ID {
			recs = append(recs, r)
		}
	}
	second := newTabs(t)
	Start(second, recs)
	eventually(t, 5*time.Second, "the orphaned float to close", func() bool { return second.Get(f.Record.ID) == nil })
	eventually(t, 5*time.Second, "the orphaned float's program to stop", func() bool { return !holderRunning(f.Record.ID) })
}

// A float whose program exits hands focus back to its owner.
func TestFloatExitingFocusesItsOwner(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	c := pipeClient(t, srv)
	c.hello()
	owner := c.newTab("command", "sleep", "60")
	f, err := ownedShell(ts, owner, dir)
	if err != nil {
		t.Fatal(err)
	}
	float := f.Record.ID
	c.newTab("command", "sleep", "60") // after the float by order, so not who it hands back to
	c.show(float, 60, 15, owner, float)
	c.next("a screen of the float", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == float })
	c.typeText(float, "exit\r")
	s := c.next("a screen that moves focus", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Focused != "" })
	if s.Tab != owner || s.Focused != owner {
		t.Fatalf("screen %+v, want the owner with focus", s)
	}
}

// A window from before shells had floats of their own asks for one of a
// tab's: it's refused, and nothing opens.
func TestShellOfATabIsRefused(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	c := pipeClient(t, srv)
	c.hello()
	owner := c.newTab("command", "sleep", "60")
	c.send(protocol.Message{Type: protocol.TypeNew, ID: "float-1", Kind: "shell", FloatOf: owner})
	if m := c.next("a refusal", isType(protocol.TypeError)); m.ID != "float-1" {
		t.Fatalf("refused %+v", m)
	}
	if n := len(ts.List()); n != 1 {
		t.Fatalf("%d tabs, want only the one there was", n)
	}
}

func TestTwoAsksForAPinAtOnceMakeOneFloat(t *testing.T) {
	dir := setup(t)
	ts := pinTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	pin := pinned(t, ts, owner.Record.ID)
	var wg sync.WaitGroup
	got := make([]string, 2)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if f, err := ts.OpenPin(owner.Record.ID, pin); err == nil {
				got[i] = f.Record.ID
			}
		}()
	}
	wg.Wait()
	if got[0] == "" || got[0] != got[1] || len(floatsOf(ts)) != 1 {
		t.Fatalf("floats %v, listed %d", got, len(floatsOf(ts)))
	}
}

// pinned pins a text to tab id, and gives the pin's id.
func pinned(t *testing.T, ts *Tabs, id string) string {
	t.Helper()
	if err := ts.AddPin(id, "text"); err != nil {
		t.Fatal(err)
	}
	return ts.Get(id).Record.Pins[0].ID
}

func TestOwnerClosingWhileItsFloatStartsLeavesNoFloat(t *testing.T) {
	dir := setup(t)
	ts := pinTabs(t)
	for range 3 {
		owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
		pin := pinned(t, ts, owner.Record.ID)
		done := make(chan struct{})
		go func() { ts.OpenPin(owner.Record.ID, pin); close(done) }()
		ts.Close(owner.Record.ID)
		<-done
		eventually(t, 5*time.Second, "the owner and any float to go", func() bool { return len(ts.List()) == 0 })
	}
}

func TestReconnectBumpsGen(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sleep", "30"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	if tab.Gen != 0 {
		t.Fatalf("a new tab's gen is %d", tab.Gen)
	}
	pid, _, _ := tab.Term.Info()
	// Taking the holder over drops the server's connection, so watch reconnects.
	nc, err := net.Dial("unix", paths.HolderSocket(id))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case e := <-ts.Events():
			if e.Kind != EventChanged || e.Tab != id {
				continue
			}
			got := ts.Get(id)
			if got == nil || got.Gen == 0 {
				continue // a change from before the reconnect
			}
			if got.Gen != 1 {
				t.Fatalf("gen %d after one reconnect", got.Gen)
			}
			if p, _, _ := got.Term.Info(); p != pid {
				t.Fatalf("pid %d, was %d", p, pid)
			}
			return
		case <-timeout:
			t.Fatalf("no changed event with gen 1 within 5 s (gen %d)", ts.Get(id).Gen)
		}
	}
}

func TestColourSaveOutsideTabsLock(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	ts.rootOf = func(string) (string, bool) { return "/work/slow-disk", true }
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	ts.saveColours = func() error {
		once.Do(func() { close(entered) })
		<-release
		return nil
	}
	defer close(release)
	if _, err := ts.New("command", dir, "", []string{"sleep", "60"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the new repo's colour was never saved")
	}
	listed := make(chan struct{})
	go func() { ts.List(); close(listed) }()
	select {
	case <-listed:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("List waited on repos.json being written")
	}
}

func TestFloatLocksEmptyAfterUse(t *testing.T) {
	dir := setup(t)
	ts := pinTabs(t)
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			if _, err := ts.OpenPin(fmt.Sprintf("nosuchtab%d", i), "pin"); err == nil {
				t.Errorf("a float of no tab %d was made", i)
			}
		})
	}
	owner, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ts.OpenPin(owner.Record.ID, pinned(t, ts, owner.Record.ID)); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	ts.Close(owner.Record.ID)
	eventually(t, 5*time.Second, "the owner and its float to go", func() bool { return len(ts.List()) == 0 })
	ts.mu.Lock()
	n := len(ts.floatLocks)
	ts.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d float locks left, want none", n)
	}
}

func TestEmojiNewTabsDiffer(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	live, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	// 81 of the 82 emoji are taken: one by the live tab, the rest split
	// between records Start hasn't reached and records held aside. The new
	// tab can only have the one left.
	left := emoji.Set[0]
	if live.Record.Emoji == left {
		left = emoji.Set[1]
	}
	var others []string
	for _, e := range emoji.Set {
		if e != left && e != live.Record.Emoji {
			others = append(others, e)
		}
	}
	ts.mu.Lock()
	for i, e := range others {
		rec := store.TabRecord{ID: fmt.Sprintf("x%d", i), Emoji: e}
		if i%2 == 0 {
			ts.pending[rec.ID] = rec
		} else {
			ts.heldAside[rec.ID] = rec
		}
	}
	ts.mu.Unlock()
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	if tab.Record.Emoji != left {
		t.Fatalf("new tab has %q, want the only free one %q", tab.Record.Emoji, left)
	}
}

func TestEmojiFloatHasNone(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	f, err := ownedShell(ts, owner.Record.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	if f.Record.Emoji != "" {
		t.Fatalf("float has emoji %q", f.Record.Emoji)
	}
}

func TestEmojiOffGivesNone(t *testing.T) {
	dir := setup(t)
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, TabIcons: "off"})
	t.Cleanup(ts.CloseAll)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	if tab.Record.Emoji != "" {
		t.Fatalf("emoji %q with tabIcons off", tab.Record.Emoji)
	}
}

func TestEmojiSurviveStart(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	a, _ := first.New("command", dir, "", []string{"sleep", "60"})
	b, _ := first.New("command", dir, "", []string{"sleep", "60"})
	first.DetachAll()

	second := newTabs(t)
	Start(second, saved(t))
	for _, want := range []*Tab{a, b} {
		got := second.Get(want.Record.ID)
		if got == nil || got.Record.Emoji != want.Record.Emoji {
			t.Fatalf("tab %s has emoji %v after Start, want %q", want.Record.ID, got, want.Record.Emoji)
		}
	}
}

func TestEmojiSameSavedOnesComeBackDifferent(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	a, _ := first.New("command", dir, "", []string{"sleep", "60"})
	b, _ := first.New("command", dir, "", []string{"sleep", "60"})
	f, _ := ownedShell(first, a.Record.ID, dir)
	first.DetachAll()

	recs := saved(t)
	for i := range recs {
		if recs[i].FloatOf == "" {
			recs[i].Emoji = "🦊"
		}
	}
	second := newTabs(t)
	Start(second, recs)
	ga, gb := second.Get(a.Record.ID), second.Get(b.Record.ID)
	if ga == nil || gb == nil {
		t.Fatalf("after Start: %v", ids(second.List()))
	}
	if ga.Record.Emoji != "🦊" || gb.Record.Emoji == "🦊" || gb.Record.Emoji == "" {
		t.Fatalf("emoji %q and %q, want the first unchanged and the second new", ga.Record.Emoji, gb.Record.Emoji)
	}
	if gf := second.Get(f.Record.ID); gf == nil || gf.Record.Emoji != "" {
		t.Fatalf("float after Start: %+v", gf)
	}
}

// Tests pick emoji from a fixed seed, so a broken uniqueness check fails
// every run, not only some.
func TestEmojiPicksAreSeededInTests(t *testing.T) {
	setup(t)
	first := func() int64 {
		ts := NewTabs(settings.Settings{Shell: "/bin/sh"})
		ts.mu.Lock()
		defer ts.mu.Unlock()
		return ts.rand().Int63()
	}
	if a, b := first(), first(); a != b {
		t.Fatalf("two Tabs picked from different sources: %d, %d", a, b)
	}
}

func TestCommandOfBusyShell(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	tab, err := ts.New("shell", resolved(t), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	// An idle shell's command is the shell itself.
	eventually(t, 5*time.Second, "the idle shell's command", func() bool {
		return ts.Get(id).Command == "/bin/sh -l"
	})
	// The comment is the shell's, so sleep's own command line has none.
	tab.Term.Paste("sleep 30 # marker\n")
	eventually(t, 5*time.Second, "the running command", func() bool {
		return ts.Get(id).Command == "sleep 30"
	})
	msg := listMessage(ts.List(), "")
	if got := msg.Tabs[0].Command; got != "sleep 30" {
		t.Fatalf("TabInfo.Command = %q, want sleep 30", got)
	}
}

// A command line is shown quoted, so copying it runs the same thing.
func TestCommandIsQuoted(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	tab, err := ts.New("shell", resolved(t), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "the idle shell's command", func() bool {
		return ts.Get(id).Command == "/bin/sh -l"
	})
	tab.Term.Paste("sh -c 'sleep 31; true' it\\'s\n")
	want := `sh -c 'sleep 31; true' 'it'\''s'`
	eventually(t, 5*time.Second, "the quoted command "+want, func() bool {
		return ts.Get(id).Command == want
	})
}

func TestEmojiSymbolsGivesNewTabsDistinctSlots(t *testing.T) {
	dir := setup(t)
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, TabIcons: "symbols"})
	t.Cleanup(ts.CloseAll)
	slots := map[int]bool{}
	for i := 0; i < 20; i++ {
		tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
		if err != nil {
			t.Fatal(err)
		}
		s := emoji.Slot(tab.Record.Emoji)
		if tab.Record.Emoji == "" || slots[s] {
			t.Fatalf("tab %d has emoji %q, slot %d: empty or already used", i, tab.Record.Emoji, s)
		}
		slots[s] = true
	}
}

func TestNewTabJoinsOpenersProject(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	in, err := ts.New("shell", "", "in", nil)
	if err != nil {
		t.Fatal(err)
	}
	top, err := ts.New("shell", "", "top", nil)
	if err != nil {
		t.Fatal(err)
	}
	ts.update(in.Record.ID, func(r *store.TabRecord) bool { r.ProjectID = "ab-616"; return true })
	a, err := ts.Open(in.Record.ID, Opening{Kind: "shell"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := ts.Open(top.Record.ID, Opening{Kind: "shell", Under: true})
	if err != nil {
		t.Fatal(err)
	}
	if a.Record.ProjectID != "ab-616" || b.Record.ProjectID != "" {
		t.Fatalf("projects = %q, %q", a.Record.ProjectID, b.Record.ProjectID)
	}
	c, err := ts.Open(in.Record.ID, Opening{Kind: "shell", Under: true})
	if err != nil || c.Record.ProjectID != "ab-616" {
		t.Fatalf("child project = %+v, %v", c, err)
	}
}

// loaded puts records in ts as if they were running tabs, without programs.
func loaded(ts *Tabs, recs ...store.TabRecord) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for _, r := range recs {
		ts.tabs[r.ID] = &entry{tab: Tab{Record: r}}
	}
}

func TestMoveToProjectTakesSubtree(t *testing.T) {
	ts := NewTabs(settings.Settings{})
	loaded(ts,
		store.TabRecord{ID: "s", Order: 0},
		store.TabRecord{ID: "c1", Parent: "s", Order: 1},
		store.TabRecord{ID: "c2", Parent: "s", Order: 2},
		store.TabRecord{ID: "g", Parent: "c1", Order: 3},
		store.TabRecord{ID: "sib", Order: 4},
	)
	got := ts.MoveToProject("s", "ab-616", "")
	slices.Sort(got)
	if !reflect.DeepEqual(got, []string{"c1", "c2", "g", "s"}) {
		t.Fatalf("moved %v", got)
	}
	for id, want := range map[string]string{"s": "ab-616", "c1": "ab-616", "c2": "ab-616", "g": "ab-616", "sib": ""} {
		if p := ts.Get(id).Record.ProjectID; p != want {
			t.Errorf("%s is in %q, want %q", id, p, want)
		}
	}
	if got := ts.MoveToProject("nope", "x", ""); len(got) != 0 {
		t.Fatalf("moved %v for an unknown tab", got)
	}
}

// A tab under the moving tab but in another project, and the tabs under
// it, stay where they are.
func TestMoveToProjectLeavesOtherProjects(t *testing.T) {
	ts := NewTabs(settings.Settings{})
	loaded(ts,
		store.TabRecord{ID: "s", Order: 0},
		store.TabRecord{ID: "c", Parent: "s", Order: 1},
		store.TabRecord{ID: "away", Parent: "s", ProjectID: "inout", Order: 2},
		store.TabRecord{ID: "awaykid", Parent: "away", ProjectID: "inout", Order: 3},
	)
	got := ts.MoveToProject("s", "ab-616", "")
	slices.Sort(got)
	if !reflect.DeepEqual(got, []string{"c", "s"}) {
		t.Fatalf("moved %v", got)
	}
	for id, want := range map[string]string{"s": "ab-616", "c": "ab-616", "away": "inout", "awaykid": "inout"} {
		if p := ts.Get(id).Record.ProjectID; p != want {
			t.Errorf("%s is in %q, want %q", id, p, want)
		}
	}
}

func recordIDs(list []store.TabRecord) []string {
	var out []string
	for _, r := range list {
		out = append(out, r.ID)
	}
	return out
}

func TestTreeOrder(t *testing.T) {
	list := []store.TabRecord{
		{ID: "other", Order: 0},
		{ID: "1C1", ProjectID: "p", Parent: "main", Order: 5},
		{ID: "sh", ProjectID: "p", Parent: "1B1", Order: 9},
		{ID: "1B1", ProjectID: "p", Parent: "main", Order: 3},
		{ID: "main", ProjectID: "p", Key: "main", Order: 7},
		{ID: "loose", ProjectID: "p", Order: 2},
		{ID: "float", ProjectID: "p", FloatOf: "main", Order: 1},
	}
	if got := recordIDs(treeOrder(list, "p")); !reflect.DeepEqual(got, []string{"main", "1B1", "sh", "1C1", "loose"}) {
		t.Fatalf("order = %v", got)
	}
}

func TestTreeOrderOrphanAtRoot(t *testing.T) {
	list := []store.TabRecord{
		{ID: "gone-child", ProjectID: "p", Parent: "closed", Order: 1},
		{ID: "main", ProjectID: "p", Key: "main", Order: 4},
		{ID: "away-child", ProjectID: "p", Parent: "elsewhere", Order: 2},
		{ID: "elsewhere", ProjectID: "q", Order: 0},
		{ID: "kid", ProjectID: "p", Parent: "gone-child", Order: 3},
	}
	want := []string{"main", "gone-child", "kid", "away-child"}
	if got := recordIDs(treeOrder(list, "p")); !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

// A project's forum comes first, before its main agent, at the root, so
// the bar's numbers and go-to-number agree that it is 1.
func TestTreeOrderPinsForumFirst(t *testing.T) {
	list := []store.TabRecord{
		{ID: "main", ProjectID: "p", Key: "main", Order: 0},
		{ID: "a", ProjectID: "p", Parent: "main", Order: 1},
		{ID: "forum", ProjectID: "p", Kind: "forum", Parent: "main", Order: 2},
		{ID: "top-forum", Kind: "forum", Order: 3},
	}
	order := treeOrder(list, "p")
	if got, want := recordIDs(order), []string{"forum", "main", "a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if d := treeDepths(order); d["forum"] != 0 || d["a"] != 1 {
		t.Fatalf("depths %v", d)
	}
}

// A plugin resuming a session a role tab runs gets it as that role, but
// never as the harness's role, which may read every tab.
func TestOpenForResumesAsTheSessionsRole(t *testing.T) {
	dir := setup(t)
	role, argvFile := builderRole(t, dir)
	if err := roles.InstallBuiltins(paths.Roles()); err != nil {
		t.Fatal(err)
	}
	ts := newTabs(t)
	for session, r := range map[string]string{"sess-b": "builder", "sess-h": roles.Harness} {
		tab, err := ts.New("command", dir, "", []string{"cat"})
		if err != nil {
			t.Fatal(err)
		}
		ts.update(tab.Record.ID, func(rec *store.TabRecord) bool { rec.Role, rec.ClaudeSession = r, session; return true })
	}

	harness, err := ts.OpenFor("fake/p", "", Opening{Kind: "claude", Cwd: dir, Resume: "sess-h"})
	if err != nil {
		t.Fatal(err)
	}
	if got := fakeClaudeArgv(t, argvFile); !slices.Equal(got, []string{"--resume", "sess-h"}) {
		t.Fatalf("the harness's session: claude got %q", got)
	}
	if r := ts.Get(harness.Record.ID).Record.Role; r != "" {
		t.Fatalf("the harness's session opened with Role %q", r)
	}

	os.Remove(argvFile)
	built, err := ts.OpenFor("fake/p", "", Opening{Kind: "claude", Cwd: dir, Resume: "sess-b", Prompt: "go on"})
	if err != nil {
		t.Fatal(err)
	}
	want := append(roleArgv(t, role, "sess-b")[1:], "--", "go on")
	if got := fakeClaudeArgv(t, argvFile); !slices.Equal(got, want) {
		t.Fatalf("claude got %q\nwant %q", got, want)
	}
	if r := ts.Get(built.Record.ID).Record.Role; r != "builder" {
		t.Fatalf("Role %q, want builder", r)
	}
}

// launchedHook sets addLaunched to f.
func launchedHook(f func(id string)) { addLaunched.Store(&f) }

// Before the folder has been looked up it isn't known to be outside git, so
// the window keeps naming it: a restart mustn't blank every repo.
func TestATabNotYetLookedUpIsNotMarkedOutsideGit(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	release := make(chan struct{})
	ts.rootOf = func(string) (string, bool) { <-release; return "", true }
	t.Cleanup(func() { close(release) })
	tab, err := ts.New("shell", resolved(t), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	// As a restart leaves it: the repo saved, whether it's git's not.
	ts.mu.Lock()
	ts.tabs[tab.Record.ID].tab.Record.Repo = "/somewhere/saved"
	ts.mu.Unlock()
	if newServer(ts, "").tabsMessage(ts.List()).Tabs[0].NotGit {
		t.Error("marked outside git before anyone looked")
	}
}
