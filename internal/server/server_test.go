package server

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/testprocs"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
	uv "github.com/charmbracelet/ultraviolet"
)

var testSettings = settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: true, ArchiveAfterHours: 24, LookForUpdates: true, AutoUpdate: true}

// running is a Run in progress.
type running struct {
	done chan struct{} // closed when Run returns
	err  error
}

// runServer starts Run on the test's socket. When the test ends the server
// is stopped and every holder it started is killed.
func runServer(t *testing.T, dir string) *running {
	t.Helper()
	return runServerWith(t, dir, testSettings)
}

// runServerWith is runServer with the given settings.
func runServerWith(t *testing.T, dir string, s settings.Settings) *running {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	r := &running{done: make(chan struct{})}
	go func() { r.err = Run(ctx, paths.Socket(), s, "test"); close(r.done) }()
	t.Cleanup(func() {
		stop()
		select {
		case <-r.done:
		case <-time.After(10 * time.Second):
			t.Error("Run didn't return")
		}
		killHolders(dir)
	})
	return r
}

// callsAs is the process every call counts as made by, 0 for the one that made
// it. A server can still be answering a call as its test ends, so what it reads
// is set once, here, and only this changes.
var callsAs atomic.Int64

func init() {
	peer := peerPID
	peerPID = func(c net.Conn) int {
		if pid := callsAs.Load(); pid != 0 {
			return int(pid)
		}
		if _, ok := c.(syscall.Conn); !ok {
			return os.Getpid() // a pipe's other end is the test
		}
		return peer(c)
	}
}

// asTheUser has what connects from here on count as outside the tabs again, as the
// user's window is.
func asTheUser() { callsAs.Store(0) }

// callsFrom has the calls made over a connection here count as made by process
// pid, as a program in its tab would.
func callsFrom(t *testing.T, pid int) {
	t.Helper()
	was := callsAs.Swap(int64(pid))
	t.Cleanup(func() { callsAs.Store(was) })
}

// programOf is the pid of the program in tab id, of a server the test can't
// ask: the one its holder started. Asking the holder would take the tab from
// the server.
func programOf(t *testing.T, id string) int {
	t.Helper()
	out, err := exec.Command("ps", "-axwwo", "pid=,ppid=,command=").Output()
	must(t, err)
	started := map[string]string{} // by what started it
	holds := ""
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		started[f[1]] = f[0]
		if slices.Contains(f[2:], id) {
			holds = f[0]
		}
	}
	pid, err := strconv.Atoi(started[holds])
	if err != nil {
		t.Fatalf("no program found in tab %s", id)
	}
	return pid
}

// killHolders kills the program of every holder with a socket in dir, then
// every holder started with a socket in dir.
func killHolders(dir string) {
	socks, _ := filepath.Glob(filepath.Join(dir, "holders", "*.sock"))
	for _, sock := range socks {
		if c, err := holder.Dial(sock); err == nil {
			if pid := c.Hello().PID; pid > 0 {
				syscall.Kill(-pid, syscall.SIGKILL)
				syscall.Kill(pid, syscall.SIGKILL)
			}
			c.Close()
		}
	}
	testprocs.KillContaining(dir + "/")
}

// holderProcs is the holder process for tab id, as a list that is empty when
// none is running. Only holders of the build under test count.
func holderProcs(id string) []testprocs.Proc {
	prefix := os.Getenv("INOUT_BIN") + " hold --id " + id + " "
	return testprocs.Matching(func(c string) bool { return strings.HasPrefix(c, prefix) })
}

// waitRun waits for Run to return.
func waitRun(t *testing.T, r *running) {
	t.Helper()
	select {
	case <-r.done:
		if r.err != nil {
			t.Fatalf("Run: %v", r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run didn't return")
	}
}

// testClient is an app window: it keeps each shown tab's screen from the
// screen messages it is sent.
type testClient struct {
	t    *testing.T
	conn net.Conn
	enc  *protocol.Encoder
	msgs chan protocol.Message

	mu      sync.Mutex
	tabs    []protocol.TabInfo // from the last tabs message
	screens map[string][]string
	times   map[string][]time.Time // when each screen arrived
}

func dial(t *testing.T) *testClient {
	t.Helper()
	var nc net.Conn
	eventually(t, 5*time.Second, "the server to listen", func() bool {
		var err error
		nc, err = net.Dial("unix", paths.Socket())
		return err == nil
	})
	return newTestClient(t, nc)
}

func newTestClient(t *testing.T, nc net.Conn) *testClient {
	c := &testClient{t: t, conn: nc, enc: protocol.NewEncoder(nc), msgs: make(chan protocol.Message, 100000),
		screens: map[string][]string{}, times: map[string][]time.Time{}}
	t.Cleanup(func() { nc.Close() })
	go c.read()
	return c
}

func (c *testClient) read() {
	defer close(c.msgs)
	dec := protocol.NewDecoder(c.conn)
	for {
		m, err := dec.Next()
		if err != nil {
			return
		}
		if m.Type == protocol.TypeTabs {
			c.mu.Lock()
			c.tabs = m.Tabs
			c.mu.Unlock()
		}
		if m.Type == protocol.TypeScreen {
			c.mu.Lock()
			rows := c.screens[m.Tab]
			if m.Full || len(rows) != m.Rows {
				rows = make([]string, m.Rows)
			}
			for y, l := range m.Lines {
				if y >= 0 && y < len(rows) {
					rows[y] = l
				}
			}
			c.screens[m.Tab] = rows
			c.times[m.Tab] = append(c.times[m.Tab], time.Now())
			c.mu.Unlock()
		}
		c.msgs <- m
	}
}

func (c *testClient) send(m protocol.Message) {
	c.t.Helper()
	if err := c.enc.Send(m); err != nil {
		c.t.Fatal(err)
	}
}

// next returns the next message that matches, skipping the rest.
func (c *testClient) next(what string, match func(protocol.Message) bool) protocol.Message {
	c.t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				c.t.Fatalf("connection closed waiting for %s", what)
			}
			if match(m) {
				return m
			}
		case <-timeout:
			c.t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func (c *testClient) hello() []protocol.TabInfo {
	c.t.Helper()
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	c.next("welcome", func(m protocol.Message) bool { return m.Type == protocol.TypeWelcome && m.Version == protocol.Version })
	tabs := c.next("tabs", isType(protocol.TypeTabs)).Tabs
	c.next("plugins", isType(protocol.TypePlugins))
	return tabs
}

// helloRestored says hello to a server that has just started and returns
// the first tabs message listing exactly want (in any order). A starting
// server answers windows while it is still bringing its saved tabs back,
// so the first tabs message can list only some of them.
func (c *testClient) helloRestored(want ...string) []protocol.TabInfo {
	c.t.Helper()
	sorted := func(ids []string) []string { return slices.Sorted(slices.Values(ids)) }
	want = sorted(want)
	if tabs := c.hello(); slices.Equal(sorted(tabIDs(tabs)), want) {
		return tabs
	}
	return c.next(fmt.Sprintf("tabs %v to come back", want), func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && slices.Equal(sorted(tabIDs(m.Tabs)), want)
	}).Tabs
}

func isType(typ string) func(protocol.Message) bool {
	return func(m protocol.Message) bool { return m.Type == typ }
}

// newTab asks for a tab and returns its id once a tabs message lists it.
func (c *testClient) newTab(kind string, argv ...string) string {
	c.t.Helper()
	before := map[string]bool{}
	c.mu.Lock()
	for _, tab := range c.tabs {
		before[tab.ID] = true
	}
	c.mu.Unlock()
	c.send(protocol.Message{Type: protocol.TypeNew, Kind: kind, Argv: argv, Cwd: os.TempDir()})
	var id string
	c.next("a tabs message with the new tab", func(m protocol.Message) bool {
		if m.Type != protocol.TypeTabs {
			return false
		}
		for _, tab := range m.Tabs {
			if !before[tab.ID] {
				id = tab.ID
			}
		}
		return id != ""
	})
	return id
}

func (c *testClient) show(focused string, cols, rows int, tabs ...string) {
	c.sendShow(false, focused, cols, rows, tabs)
}

// pick is show for a tab the user went to in the window. A test that takes the
// window on from where the server has just moved it uses this: the server
// can still be about to note that the window was told, and until then it
// ignores any other show.
func (c *testClient) pick(focused string, cols, rows int, tabs ...string) {
	c.sendShow(true, focused, cols, rows, tabs)
}

func (c *testClient) sendShow(input bool, focused string, cols, rows int, tabs []string) {
	var shown []protocol.ShownTab
	for _, tab := range tabs {
		shown = append(shown, protocol.ShownTab{Tab: tab, Cols: cols, Rows: rows})
	}
	c.send(protocol.Message{Type: protocol.TypeShow, Shown: shown, Focused: focused, Input: input})
}

// typeText sends s a key at a time; \r is Enter.
func (c *testClient) typeText(tab, s string) {
	for _, r := range s {
		k := protocol.Key{Text: string(r), Code: r}
		if r == '\r' {
			k = protocol.Key{Code: uv.KeyEnter}
		}
		c.send(protocol.Message{Type: protocol.TypeKey, Tab: tab, Key: &k})
	}
}

var ansiSeq = regexp.MustCompile(`\x1b\[[0-9;:?]*[A-Za-z]`)

// screenText is the client's copy of tab's screen, without styles.
func (c *testClient) screenText(tab string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, l := range c.screens[tab] {
		out = append(out, strings.TrimRight(ansiSeq.ReplaceAllString(l, ""), " "))
	}
	return out
}

func (c *testClient) waitScreen(tab, what string, ok func(rows []string) bool) {
	c.t.Helper()
	eventually(c.t, 10*time.Second, what, func() bool { return ok(c.screenText(tab)) })
}

func hasRow(rows []string, want string) bool {
	for _, r := range rows {
		if strings.TrimSpace(r) == want {
			return true
		}
	}
	return false
}

func tabIDs(tabs []protocol.TabInfo) []string {
	out := []string{}
	for _, tab := range tabs {
		out = append(out, tab.ID)
	}
	return out
}

func TestHelloThenShowGetsFullScreen(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	if tabs := c.hello(); len(tabs) != 0 {
		t.Fatalf("tabs %+v, want none", tabs)
	}
	id := c.newTab("shell")
	c.show(id, 80, 24, id)
	full := c.next("a full screen", isType(protocol.TypeScreen))
	if !full.Full || full.Tab != id || full.Rows != 24 || len(full.Lines) != 24 {
		t.Fatalf("first screen %+v, want a full 24-row screen of %s", full, id)
	}
	c.typeText(id, "echo hi\r")
	c.waitScreen(id, "hi on the screen", func(rows []string) bool { return hasRow(rows, "hi") })
}

func TestRestartKeepsProgramAndHistory(t *testing.T) {
	dir := setup(t)
	srv := runServer(t, dir)
	c := dial(t)
	c.hello()
	// About 2 s of output, so the restart lands while it streams, then a
	// last line to wait for with plenty of headroom.
	id := c.newTab("command", "sh", "-c",
		"echo pid $$; seq 1 400 | while read i; do echo line $i; [ $((i % 20)) = 0 ] && sleep 0.1; done; echo finished; sleep 30")
	c.show(id, 80, 24, id)
	c.waitScreen(id, "the program's pid", func(rows []string) bool { return programPID(rows) != 0 })
	pid := programPID(c.screenText(id))
	holder := holderPID(t, id)
	time.Sleep(time.Second)
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)

	runServer(t, dir)
	c = dial(t)
	c.helloRestored(id)
	if h := holderPID(t, id); h != holder {
		t.Fatalf("holder pid %d, was %d", h, holder)
	}
	if syscall.Kill(pid, 0) != nil {
		t.Fatalf("program %d is no longer running", pid)
	}
	c.show(id, 80, 24, id)
	eventually(t, 30*time.Second, "finished", func() bool { return hasRow(c.screenText(id), "finished") })
	c.send(protocol.Message{Type: protocol.TypeHistory, ID: "h", Tab: id, Count: 2000, Plain: true})
	h := c.next("the history reply", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == "h" })
	if got := programPID(plainTexts(h.PlainLines)); got != pid {
		t.Fatalf("history has pid %d, want %d: it was restored, not reattached", got, pid)
	}
	next := 1
	for _, l := range h.PlainLines {
		if n, ok := strings.CutPrefix(l.Text, "line "); ok {
			if got, _ := strconv.Atoi(strings.TrimSpace(n)); got != next {
				t.Fatalf("history has line %d where line %d should be", got, next)
			}
			next++
		}
	}
	if next != 401 {
		t.Fatalf("history ends at line %d, want 400", next-1)
	}
}

// TestRestartKeepsTheTabsSize: a tab shown at 120 columns keeps its 100
// character line on one row after a restart. The new server has to build the
// tab's screen at the pty's size: the window shows it at that same size, so
// the program gets no SIGWINCH and never redraws.
func TestRestartKeepsTheTabsSize(t *testing.T) {
	dir := setup(t)
	srv := runServer(t, dir)
	c := dial(t)
	c.hello()
	id := c.newTab("command", "sh", "-c", "echo ready; read x; printf '%0100d\\n' 0; echo done; sleep 30")
	c.show(id, 120, 30, id)
	c.waitScreen(id, "ready", func(rows []string) bool { return hasRow(rows, "ready") })
	c.typeText(id, "\r")
	zeros := strings.Repeat("0", 100)
	unsplit := func(rows []string) bool {
		for i, r := range rows {
			if strings.TrimSpace(r) == zeros {
				return i+1 < len(rows) && strings.TrimSpace(rows[i+1]) == "done"
			}
		}
		return false
	}
	c.waitScreen(id, "the 100 zeros on one row", unsplit)
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)

	runServer(t, dir)
	c = dial(t)
	c.hello()
	c.show(id, 120, 30, id)
	c.waitScreen(id, "done after the restart", func(rows []string) bool { return hasRow(rows, "done") })
	if rows := c.screenText(id); !unsplit(rows) {
		t.Fatalf("after the restart the line is split:\n%s", strings.Join(rows, "\n"))
	}
}

func plainTexts(lines []protocol.PlainLine) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Text)
	}
	return out
}

// programPID finds "pid N" among rows.
func programPID(rows []string) int {
	for _, r := range rows {
		if n, ok := strings.CutPrefix(strings.TrimSpace(r), "pid "); ok {
			pid, _ := strconv.Atoi(n)
			return pid
		}
	}
	return 0
}

func TestVanishedTabRefocusesNeighbour(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	a, b := dial(t), dial(t)
	a.hello()
	b.hello()
	first := a.newTab("command", "sleep", "60")
	second := a.newTab("command", "sh", "-c", "read x") // exits on Enter
	third := a.newTab("command", "sleep", "60")
	for _, c := range []*testClient{a, b} {
		c.show(second, 70, 20, second)
		c.next("a screen of the second tab", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == second })
	}

	// Its program exits, and the next by order takes over.
	a.typeText(second, "\r")
	for _, c := range []*testClient{a, b} {
		tabs := c.next("tabs without the second tab", func(m protocol.Message) bool {
			return m.Type == protocol.TypeTabs && len(m.Tabs) == 2
		})
		if got := tabIDs(tabs.Tabs); !reflect.DeepEqual(got, []string{first, third}) {
			t.Fatalf("tabs %v", got)
		}
		s := c.next("a screen", isType(protocol.TypeScreen))
		if s.Tab != third || s.Focused != third || !s.Full || s.Rows != 20 {
			t.Fatalf("screen %+v, want a full 20-row screen of the third tab with focus", s)
		}
	}

	// With nothing after it, the previous one does.
	a.send(protocol.Message{Type: protocol.TypeClose, Tab: third})
	for _, c := range []*testClient{a, b} {
		c.next("tabs with only the first tab", func(m protocol.Message) bool {
			return m.Type == protocol.TypeTabs && reflect.DeepEqual(tabIDs(m.Tabs), []string{first})
		})
		s := c.next("a screen", isType(protocol.TypeScreen))
		if s.Tab != first || s.Focused != first || !s.Full {
			t.Fatalf("screen %+v, want a full screen of the first tab with focus", s)
		}
	}

	// With none left, tabs is empty and no screen follows.
	a.send(protocol.Message{Type: protocol.TypeClose, Tab: first})
	for _, c := range []*testClient{a, b} {
		c.next("empty tabs", func(m protocol.Message) bool { return m.Type == protocol.TypeTabs && len(m.Tabs) == 0 })
	}
	time.Sleep(200 * time.Millisecond)
	for _, c := range []*testClient{a, b} {
		for len(c.msgs) > 0 {
			if m := <-c.msgs; m.Type == protocol.TypeScreen {
				t.Fatalf("a screen after the last tab went: %+v", m)
			}
		}
	}
}

func TestFloodStaysResponsive(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	big := filepath.Join(dir, "big")
	var sb strings.Builder
	for i := 0; sb.Len() < 5<<20; i++ {
		fmt.Fprintf(&sb, "flood line %d with some more text to fill it out\n", i)
	}
	if err := os.WriteFile(big, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	c := dial(t)
	c.hello()
	flood := c.newTab("command", "sh", "-c", "sleep 0.5; cat "+big+"; echo flood done; sleep 60")
	echo := c.newTab("command", "cat")
	c.show(echo, 80, 24, flood, echo)
	c.waitScreen(flood, "the flood to start", func(rows []string) bool {
		return strings.Contains(strings.Join(rows, "\n"), "flood line")
	})
	start := time.Now()
	c.typeText(echo, "z")
	c.waitScreen(echo, "the key to come back", func(rows []string) bool { return strings.Contains(strings.Join(rows, ""), "z") })
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Fatalf("a key took %v to come back during the flood", took)
	}
	if hasRow(c.screenText(flood), "flood done") {
		t.Fatal("the flood had finished before the key, so this didn't test a key during it")
	}
	c.waitScreen(flood, "the flood to finish", func(rows []string) bool { return hasRow(rows, "flood done") })

	c.mu.Lock()
	times := c.times[flood]
	c.mu.Unlock()
	// At most one screen per 16 ms: the gaps between them add up to no less
	// than 16 ms each, allowing for one arriving late against the next.
	span := times[len(times)-1].Sub(times[0])
	if most := int(span/screenEvery) + 2; len(times) > most {
		t.Fatalf("%d screens in %v, more than one per %v", len(times), span, screenEvery)
	}
}

func TestEmojiInLastColumnSendsWholeRow(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	c.hello()
	id := c.newTab("command", "sh", "-c", `sleep 1; printf '\033[H\033[2J%18s\360\237\230\200' a; sleep 0.5; printf '\rB'; sleep 60`)
	c.show(id, 20, 5, id)
	c.waitScreen(id, "the emoji", func(rows []string) bool { return len(rows) > 0 && strings.HasSuffix(rows[0], "a😀") })
	diff := c.next("the row's change", func(m protocol.Message) bool {
		return m.Type == protocol.TypeScreen && !m.Full && strings.Contains(m.Lines[0], "B")
	})
	row := ansiSeq.ReplaceAllString(diff.Lines[0], "")
	if want := "B" + strings.Repeat(" ", 16) + "a😀"; row != want {
		t.Fatalf("row 0 sent as %q, want the whole row %q", row, want)
	}
}

func TestSizingFollowsLastUser(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	a, b := dial(t), dial(t)
	a.hello()
	b.hello()
	id := a.newTab("shell")
	a.show(id, 72, 29, id)
	a.next("a screen", isType(protocol.TypeScreen))
	a.typeText(id, "clear; stty size\r")
	a.waitScreen(id, "29 72", func(rows []string) bool { return len(rows) == 29 && hasRow(rows, "29 72") })

	b.show(id, 52, 19, id)
	b.next("a screen", isType(protocol.TypeScreen))
	b.typeText(id, "clear; stty size\r")
	b.waitScreen(id, "19 52", func(rows []string) bool { return len(rows) == 19 && hasRow(rows, "19 52") })
	// A's copy follows the tab's new size too.
	a.waitScreen(id, "A's screen at 19 rows", func(rows []string) bool { return len(rows) == 19 })
}

// holderRunning reports whether tab id's holder process is running.
func holderRunning(id string) bool {
	return len(holderProcs(id)) > 0
}

// wantHoldersGone waits for the holders of ids to go: each says its program
// has exited just before it exits itself. One that stays was left running.
func wantHoldersGone(t *testing.T, after string, ids ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for _, id := range ids {
		for holderRunning(id) {
			if time.Now().After(deadline) {
				t.Fatalf("%s left the holder of %s running", after, id)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func TestRestartLeavesHoldersShutdownStopsThem(t *testing.T) {
	dir := setup(t)
	srv := runServer(t, dir)
	c := dial(t)
	c.hello()
	ids := []string{c.newTab("command", "sleep", "60"), c.newTab("shell")}
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)
	time.Sleep(200 * time.Millisecond)
	for _, id := range ids {
		if !holderRunning(id) {
			t.Fatalf("restart stopped the holder of %s", id)
		}
	}

	srv = runServer(t, dir)
	c = dial(t)
	c.helloRestored(ids...)
	c.send(protocol.Message{Type: protocol.TypeShutdown})
	waitRun(t, srv)
	wantHoldersGone(t, "shutdown", ids...)
	if recs := saved(t); len(recs) != 0 {
		t.Fatalf("tabs.json after shutdown has %v", savedIDs(recs))
	}
	if _, err := os.Stat(paths.Socket()); err == nil {
		t.Fatal("the socket was left behind")
	}
}

func TestRestartDuringStartKeepsEveryRecord(t *testing.T) {
	realClaudeGap(t)
	dir := setup(t)
	fakeClaude(t, dir)
	if err := store.Save(paths.Tabs(), threeClaudes(dir)); err != nil {
		t.Fatal(err)
	}
	srv := runServer(t, dir)
	c := dial(t)
	c.hello()
	c.send(protocol.Message{Type: protocol.TypeRestart}) // Start restores Claude tabs 1.5 s apart
	waitRun(t, srv)
	if got := savedIDs(saved(t)); !reflect.DeepEqual(got, []string{"c1", "c2", "c3"}) {
		t.Fatalf("saved %v", got)
	}

	// The earliest a restart can come: ctx has already ended when Run
	// starts, so it detaches straight away, before Start has brought back
	// a single tab.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(ctx, paths.Socket(), testSettings, "test"); err != nil {
		t.Fatal(err)
	}
	if got := savedIDs(saved(t)); !reflect.DeepEqual(got, []string{"c1", "c2", "c3"}) {
		t.Fatalf("saved %v after a restart as Run started", got)
	}
}

func TestSecondServerRefusedWhileFirstAnswers(t *testing.T) {
	dir := setup(t)
	t.Cleanup(shortLockWait(200 * time.Millisecond)) // set before any server runs, restored after they stop
	runServer(t, dir)
	dial(t)
	err := Run(context.Background(), paths.Socket(), testSettings, "test")
	if err == nil {
		t.Fatal("a second server ran on a socket the first one answers on")
	}
	// The first is still there.
	c := dial(t)
	c.hello()
}

func shortLockWait(d time.Duration) (restore func()) {
	was := lockWait
	lockWait = d
	return func() { lockWait = was }
}

// Two servers started at the same moment, as two windows opening together
// would: exactly one may run, and it must be the one answering the socket.
func TestTwoServersStartedTogetherOneRuns(t *testing.T) {
	t.Cleanup(shortLockWait(300 * time.Millisecond))
	for round := 0; round < 10; round++ {
		dir := setup(t)
		results := make(chan error, 2)
		start := make(chan struct{})
		for range 2 {
			go func() {
				<-start
				results <- Run(context.Background(), paths.Socket(), testSettings, "test")
			}()
		}
		close(start)
		// The loser returns an error once the lock wait is up.
		if err := <-results; err == nil {
			t.Fatalf("round %d: a server stopped without an error while two were starting", round)
		}
		c := dial(t)
		c.hello()
		select {
		case err := <-results:
			t.Fatalf("round %d: the second server returned too (%v)", round, err)
		default:
		}
		c.send(protocol.Message{Type: protocol.TypeRestart})
		if err := <-results; err != nil {
			t.Fatalf("round %d: the winner: %v", round, err)
		}
		killHolders(dir)
	}
}

// Server A has the lock but isn't listening yet (the moment two servers used
// to collide in). Server B must not listen, delete A's socket or restore tabs.
func TestServerWaitsForTheLockAndThenGivesUp(t *testing.T) {
	setup(t)
	t.Cleanup(shortLockWait(200 * time.Millisecond))
	unlock, err := lockServer(context.Background(), paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := Run(context.Background(), paths.Socket(), testSettings, "test"); err == nil {
		t.Fatal("a server ran while another held the lock")
	}
	if exists(paths.Socket()) {
		t.Error("the refused server made a socket")
	}
}

// A server that starts while the old one is still stopping waits for it.
func TestServerStartingDuringAStopWaits(t *testing.T) {
	dir := setup(t)
	t.Cleanup(shortLockWait(3 * time.Second))
	unlock, err := lockServer(context.Background(), paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(300*time.Millisecond, unlock)
	runServer(t, dir)
	c := dial(t)
	c.hello()
}

func TestStaleSocketIsReplaced(t *testing.T) {
	dir := setup(t)
	ln, err := net.Listen("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close() // the file stays, nothing answers
	runServer(t, dir)
	c := dial(t)
	c.hello()
}

// pipeClient connects a test client to srv without a socket.
func pipeClient(t *testing.T, srv *Server) *testClient {
	ours, theirs := net.Pipe()
	if !srv.addClient(theirs) {
		t.Fatal("the server refused a client")
	}
	return newTestClient(t, ours)
}

func TestTwoTabsGoingTogetherKeepFocus(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	waitForGo := []string{"sh", "-c", "while [ ! -e " + dir + "/go ]; do sleep 0.05; done"}
	var made []string
	for _, argv := range [][]string{{"sleep", "60"}, waitForGo, waitForGo} {
		tab, err := ts.New("command", dir, "", argv)
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, tab.Record.ID)
	}
	// The event reader isn't running: the test hands the server its events,
	// so it can hold both removals back until both programs have gone.
	handleUntil := func(what string, done func(Event) bool) {
		t.Helper()
		timeout := time.After(10 * time.Second)
		for {
			select {
			case e := <-ts.Events():
				srv.handle(e)
				if done(e) {
					return
				}
			case <-timeout:
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	added := 0
	handleUntil("the tabs to be added", func(e Event) bool {
		if e.Kind == EventAdded {
			added++
		}
		return added == 3
	})
	one, two := pipeClient(t, srv), pipeClient(t, srv)
	one.hello()
	two.hello()
	one.show(made[1], 60, 15, made[1])
	two.show(made[2], 60, 15, made[2])
	one.next("a screen", isType(protocol.TypeScreen))
	two.next("a screen", isType(protocol.TypeScreen))

	// Both programs exit before the server hears of either.
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "both programs to exit", func() bool {
		return reflect.DeepEqual(ids(ts.List()), made[:1])
	})
	removed := 0
	handleUntil("both removals", func(e Event) bool {
		if e.Kind == EventRemoved {
			removed++
		}
		return removed == 2
	})
	for _, c := range []*testClient{one, two} {
		s := c.next("a screen", isType(protocol.TypeScreen))
		if s.Tab != made[0] || s.Focused != made[0] || !s.Full {
			t.Fatalf("screen %+v, want a full screen of the first tab with focus", s)
		}
	}
}

func TestWrongVersionAlwaysGetsItsError(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	for range 20 {
		c := dial(t)
		c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version + 1})
		m := c.next("the error", func(protocol.Message) bool { return true })
		if m.Type != protocol.TypeError || !strings.Contains(m.Text, "protocol version") {
			t.Fatalf("got %+v, want the version error", m)
		}
		c.conn.Close()
	}
}

// TestStuckTabHoldsUpNothingElse stops a tab's holder, so the server's
// writes to it fill the socket and block, then pastes a lot into it.
func TestStuckTabHoldsUpNothingElse(t *testing.T) {
	dir := setup(t)
	srv := runServer(t, dir)
	c := dial(t)
	c.hello()
	stuck := c.newTab("command", "sleep", "600")
	other := c.newTab("shell")
	c.show(stuck, 80, 24, stuck)
	c.next("a screen", isType(protocol.TypeScreen))
	pid := holderPID(t, stuck)
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGCONT) })
	c.send(protocol.Message{Type: protocol.TypePaste, Tab: stuck, Text: strings.Repeat("x", 4<<20)})
	c.typeText(stuck, "more")

	// The window shows both, at a new size, and types into the other one.
	c.show(other, 70, 20, stuck, other)
	c.typeText(other, "echo ok\r")
	c.waitScreen(other, "ok in the other tab", func(rows []string) bool { return hasRow(rows, "ok") })

	// Long enough for the tab's watcher to ask the stuck holder for its
	// folder (every 2 s), which waits too.
	time.Sleep(2500 * time.Millisecond)
	start := time.Now()
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("restart took %v", took)
	}
	if syscall.Kill(pid, 0) != nil {
		t.Fatal("restart stopped the stuck tab's holder")
	}
}

// TestRunningFollowsTheForegroundProgram: a shell at its prompt is idle; a
// program it runs makes the tab running, and the tabs message says so.
func TestRunningFollowsTheForegroundProgram(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	c.hello()
	id := c.newTab("shell")
	c.show(id, 80, 24, id)
	running := func(want bool) func(protocol.Message) bool {
		return func(m protocol.Message) bool {
			if m.Type != protocol.TypeTabs {
				return false
			}
			for _, tab := range m.Tabs {
				if tab.ID == id {
					return tab.Running == want
				}
			}
			return false
		}
	}
	c.mu.Lock()
	for _, tab := range c.tabs {
		if tab.ID == id && tab.Running {
			t.Error("a new shell at its prompt is listed as running")
		}
	}
	c.mu.Unlock()
	// Within one refresh, plus the holder's answer and some slack.
	within := infoEvery + time.Second
	c.typeText(id, "sleep 30\r")
	at := time.Now()
	c.next("the tab running sleep", running(true))
	if took := time.Since(at); took > within {
		t.Errorf("running took %v to show, more than %v", took, within)
	}
	ctrlC := protocol.Key{Code: 'c', Mod: int(uv.ModCtrl)}
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &ctrlC})
	at = time.Now()
	c.next("idle again after ctrl+c", running(false))
	if took := time.Since(at); took > within {
		t.Errorf("idle took %v to show, more than %v", took, within)
	}
}

// TestSeveralTabsAllShowRunning: four shells each running sleep are all
// listed as running. Every tab asks its holder at the same refresh, so the
// answers must not slow each other past the server's wait.
func TestSeveralTabsAllShowRunning(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	c.hello()
	var ids []string
	for range 4 {
		ids = append(ids, c.newTab("shell"))
	}
	c.show(ids[0], 80, 24, ids...)
	for _, id := range ids {
		c.typeText(id, "sleep 30\r")
	}
	c.next("every tab running sleep", func(m protocol.Message) bool {
		if m.Type != protocol.TypeTabs {
			return false
		}
		running := 0
		for _, tab := range m.Tabs {
			if tab.Running && tab.Name == "sleep" {
				running++
			}
		}
		return running == len(ids)
	})
}

// Screens say where they sit among the tab's lines, and history is asked
// for by line number, which still names the same line once the 1000-line
// history is full and lines drop off its top.
func TestScreensCarryTheirLineNumbers(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	c.hello()
	id := c.newTab("command", "sh", "-c", "seq 1 1500; sleep 10")
	c.show(id, 80, 24, id)
	s := c.next("the screen with 1500", func(m protocol.Message) bool {
		if m.Type != protocol.TypeScreen || m.Tab != id {
			return false
		}
		for _, l := range m.Lines {
			if strings.TrimSpace(ansi.Strip(l)) == "1500" {
				return true
			}
		}
		return false
	})
	if s.History != 1000 || s.Dropped == 0 {
		t.Fatalf("screen history %d dropped %d, want a full 1000-line history", s.History, s.Dropped)
	}
	// The screen's first row is line Dropped+History, which seq printed as
	// that number plus one; the line above it is that number.
	above := s.Dropped + s.History - 1
	c.send(protocol.Message{Type: protocol.TypeHistory, ID: "h", Tab: id, From: above, Count: 1, Plain: true})
	h := c.next("the history reply", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == "h" })
	if h.From != above || h.Dropped != s.Dropped || len(h.PlainLines) != 1 || h.PlainLines[0].Text != strconv.Itoa(above+1) {
		t.Fatalf("history at line %d: %+v", above, h)
	}
	c.send(protocol.Message{Type: protocol.TypeHistory, ID: "s", Tab: id, From: above, Count: 1})
	h = c.next("the styled reply", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == "s" })
	if got := strings.TrimSpace(ansi.Strip(h.Lines[above])); got != strconv.Itoa(above+1) {
		t.Fatalf("styled line %d = %q", above, got)
	}
}

// A busy Mac (Spotlight, many shells starting at once during Reload all)
// can take seconds to start a holder; a tab whose holder is slow mustn't be
// lost for it.
func TestHolderStartLimitIsTenSeconds(t *testing.T) {
	if spawnWait != 10*time.Second {
		t.Fatalf("a holder has %v to start, want 10s", spawnWait)
	}
}

// projectWindow is harnessServer with a window: project ab-642 holds
// main (its main agent, a planner) and a2, project ab-700 holds b1 and b2,
// and top is at the top level with the harness.
func projectWindow(t *testing.T) (*Server, *Tabs, map[string]string, *testClient) {
	t.Helper()
	srv, ts, ids, _, _ := harnessServer(t, "main", "a2", "top", "b1", "b2")
	for _, name := range []string{"AB-642", "AB-700"} {
		if _, err := srv.work.Create(name, "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	inProject(ts, ids["main"], "ab-642", "planner", "main", "AB-642")
	if err := srv.work.SetMain("ab-642", ids["main"]); err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["a2"], "ab-642", "", "", "")
	inProject(ts, ids["b1"], "ab-700", "", "", "")
	inProject(ts, ids["b2"], "ab-700", "", "", "")
	c := pipeClient(t, srv)
	c.hello()
	return srv, ts, ids, c
}

// inProjectNow waits for a tabs message saying the window is in project.
func (c *testClient) inProjectNow(project string) protocol.Message {
	c.t.Helper()
	return c.next("the window to be in project "+strconv.Quote(project), func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && m.Project == project
	})
}

// movedTo waits, in either order, for the server to move the window to tab
// id (any tab, for "") and to tell it it is in project, and gives the tab.
func (c *testClient) movedTo(id, project string) string {
	c.t.Helper()
	focused, in := "", false
	c.next("the window to move to "+id+" in "+strconv.Quote(project), func(m protocol.Message) bool {
		if m.Type == protocol.TypeScreen && m.Focused != "" && (id == "" || m.Focused == id) {
			focused = m.Focused
		}
		in = in || m.Type == protocol.TypeTabs && m.Project == project
		return focused != "" && in
	})
	return focused
}

// focusedOn waits for the server to move the window to tab id.
func (c *testClient) focusedOn(id string) {
	c.t.Helper()
	c.next("the window to move to "+id, func(m protocol.Message) bool {
		return m.Type == protocol.TypeScreen && m.Focused == id
	})
}

// Next, previous and go-to-number move through the window's project's
// tabs in tree order, going round at the ends, and never leave it.
func TestNextTabStaysInProject(t *testing.T) {
	_, _, ids, c := projectWindow(t)
	c.show(ids["main"], 80, 24, ids["main"])
	c.inProjectNow("ab-642")
	c.send(protocol.Message{Type: protocol.TypeNext})
	c.focusedOn(ids["a2"])
	c.send(protocol.Message{Type: protocol.TypeNext})
	c.focusedOn(ids["main"])
	c.send(protocol.Message{Type: protocol.TypePrevious})
	c.focusedOn(ids["a2"])
	c.send(protocol.Message{Type: protocol.TypeGoToNumber, Index: 1})
	c.focusedOn(ids["main"])
	c.send(protocol.Message{Type: protocol.TypeGoToNumber, Index: 3}) // there is no third
	// Still on main, so previous goes round to a2.
	c.send(protocol.Message{Type: protocol.TypePrevious})
	c.focusedOn(ids["a2"])
	c.send(protocol.Message{Type: protocol.TypeGoToNumber, Index: 2})

	// Switching to the top level moves to its first tab, the harness.
	c.send(protocol.Message{Type: protocol.TypeProject})
	c.movedTo(ids["harness"], "")
	c.send(protocol.Message{Type: protocol.TypeNext})
	c.focusedOn(ids["top"])
	c.send(protocol.Message{Type: protocol.TypeNext})
	c.focusedOn(ids["harness"])
}

// Go-to-number 1 is the project's forum, as the bar numbers it.
func TestGoToNumberOneIsTheForum(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	ts.update(ids["a2"], func(r *store.TabRecord) bool { r.Kind, r.Parent = "forum", ids["main"]; return true })
	c.show(ids["main"], 80, 24, ids["main"])
	c.inProjectNow("ab-642")
	c.send(protocol.Message{Type: protocol.TypeGoToNumber, Index: 1})
	c.focusedOn(ids["a2"])
	c.send(protocol.Message{Type: protocol.TypeNext})
	c.focusedOn(ids["main"])
}

// Going to a tab in another project, as goto does, puts the window in that
// project, and next then stays there.
func TestGotoOtherProjectSwitchesWindow(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	c.show(ids["main"], 80, 24, ids["main"])
	c.inProjectNow("ab-642")
	if _, fail := opCall(t, srv, "goto", "", map[string]any{"id": ids["b2"]}); fail != "" {
		t.Fatal(fail)
	}
	c.movedTo(ids["b2"], "ab-700")
	c.send(protocol.Message{Type: protocol.TypeNext})
	c.focusedOn(ids["b1"])
}

// "Go to what needs me" crosses projects: a window opens on a tab that
// needs A wherever it is, and showing it switches the window's project.
func TestGoToNeedsYouCrossesProjects(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.show(ids["main"], 80, 24, ids["main"])
	c.inProjectNow("ab-642")
	withState(ts, ids["b2"], "sess-b2", claude.NeedsYou)
	m := c.next("ab-700 waiting", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && len(m.Projects) == 2 && m.Projects[1].Waiting == 1
	})
	if m.Project != "ab-642" || m.Projects[0].Waiting != 0 {
		t.Fatalf("tabs message %+v", m)
	}
	other := pipeClient(t, srv)
	other.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	if w := other.next("welcome", isType(protocol.TypeWelcome)); w.NeedsYou != ids["b2"] {
		t.Fatalf("welcome opens on %q, want b2 in another project", w.NeedsYou)
	}
	c.show(ids["b2"], 80, 24, ids["b2"])
	c.inProjectNow("ab-700")
}

// The tabs message has every project and every tab in tree order, each
// with its project, role, key, title and depth.
func TestTabsMessageHasProjectsAndDepth(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	if _, err := roles.Write(paths.Roles(), "scribe",
		"---\nname: scribe\ndescription: Writes.\ninout:\n  label: Scribe\n---\nYou write.\n"); err != nil {
		t.Fatal(err)
	}
	if err := srv.work.Archive("ab-700"); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.work.Create("AB-927 Reply", "AB-927", time.Now()); err != nil {
		t.Fatal(err)
	}
	a3, err := ts.New("command", os.TempDir(), "a3", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["a2"], "ab-642", "scribe", "1A", "Sign-in")
	ts.update(ids["a2"], func(r *store.TabRecord) bool { r.Parent = ids["main"]; return true })
	ts.update(a3.Record.ID, func(r *store.TabRecord) bool { r.ProjectID, r.Parent = "ab-642", ids["a2"]; return true })
	withState(ts, a3.Record.ID, "sess-a3", claude.NeedsYou)
	m := c.next("the tree", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && len(m.Tabs) == 7 && m.Tabs[4].Depth == 2 && m.Projects[0].Waiting == 1
	})
	type row struct {
		id, project, role, label, key, title string
		depth                                int
	}
	var got []row
	for _, tab := range m.Tabs {
		got = append(got, row{tab.ID, tab.ProjectID, tab.Role, tab.RoleLabel, tab.Key, tab.Title, tab.Depth})
	}
	want := []row{
		{ids["harness"], "", "harness", "Harness", "", "", 0},
		{ids["top"], "", "", "", "", "", 0},
		{ids["main"], "ab-642", "planner", "Planner", "main", "AB-642", 0},
		{ids["a2"], "ab-642", "scribe", "Scribe", "1A", "Sign-in", 1},
		{a3.Record.ID, "ab-642", "", "", "", "", 2},
		{ids["b1"], "ab-700", "", "", "", "", 0},
		{ids["b2"], "ab-700", "", "", "", "", 0},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("tabs\n%+v\nwant\n%+v", got, want)
	}
	scribe, err := roles.Load(paths.Roles(), "scribe")
	if err != nil {
		t.Fatal(err)
	}
	if line := m.Tabs[3].RoleLine; line == "" || line != scribe.Describe() {
		t.Errorf("a2's role line %q, want %q", line, scribe.Describe())
	}
	wantProjects := []protocol.ProjectInfo{
		{ID: "ab-642", Name: "AB-642", Main: ids["main"], Waiting: 1, NeedsYou: 1},
		{ID: "ab-927-reply", Name: "AB-927 Reply", Ticket: "AB-927"},
		{ID: "ab-700", Name: "AB-700", Archived: true},
	}
	if !reflect.DeepEqual(m.Projects, wantProjects) {
		t.Fatalf("projects\n%+v\nwant\n%+v", m.Projects, wantProjects)
	}
}

// Closing the window's tab moves it to the next tab of its project in
// tree order, not to the tab after it in the bar's order (top, at the top
// level).
func TestClosingStaysInProject(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("ab-642")
	ts.Close(ids["a2"])
	c.focusedOn(ids["main"])
}

// move-tab moves a tab by the harness's rules, new-project makes a
// project with a planner main agent and moves the window to it, and
// archive-project closes a project's tabs and archives it.
func TestProjectWindowMessages(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: ids["top"], Project: "ab-642"})
	eventually(t, 5*time.Second, "top to move", func() bool { return ts.Get(ids["top"]).Record.ProjectID == "ab-642" })
	c.send(protocol.Message{Type: protocol.TypeMoveTab, ID: "m1", Tab: ids["harness"], Project: "ab-642"})
	if e := c.next("the refusal", isType(protocol.TypeError)); e.ID != "m1" || e.Text != "the harness stays at the top level" {
		t.Fatalf("error %+v", e)
	}
	c.send(protocol.Message{Type: protocol.TypeProject, ID: "p1", Project: "nope"})
	if e := c.next("the refusal", isType(protocol.TypeError)); e.ID != "p1" || e.Text != `no project "nope"` {
		t.Fatalf("error %+v", e)
	}

	c.send(protocol.Message{Type: protocol.TypeNewProject, Name: "Tidy up"})
	on := c.movedTo("", "tidy-up")
	p, ok := srv.work.Get("tidy-up")
	if !ok || p.Main == "" || p.Main != on {
		t.Fatalf("project %+v, window on %s", p, on)
	}
	if r := ts.Get(p.Main).Record; r.Role != "planner" || r.Key != "main" || r.ProjectID != "tidy-up" ||
		r.Parent != "" || r.OpenedBy != nil || r.Cwd != paths.ProjectDir("tidy-up") {
		t.Fatalf("main agent %+v", r)
	}

	c.send(protocol.Message{Type: protocol.TypeArchiveProject, Project: "ab-700"})
	eventually(t, 5*time.Second, "ab-700's tabs to close", func() bool {
		return ts.Get(ids["b1"]) == nil && ts.Get(ids["b2"]) == nil
	})
	if p, _ := srv.work.Get("ab-700"); !p.Archived {
		t.Fatalf("project %+v isn't archived", p)
	}
}

// restore-project and rename-project change the projects in the next tabs
// message, and a refused rename is an error and leaves the name.
func TestRestoreAndRenameProject(t *testing.T) {
	srv, _, _, c := projectWindow(t)
	ab700 := func(what string, ok func(protocol.ProjectInfo) bool) {
		t.Helper()
		c.next(what, func(m protocol.Message) bool {
			if m.Type != protocol.TypeTabs {
				return false
			}
			for _, p := range m.Projects {
				if p.ID == "ab-700" {
					return ok(p)
				}
			}
			return false
		})
	}
	if err := srv.work.Archive("ab-700"); err != nil {
		t.Fatal(err)
	}
	srv.resendTabs()
	ab700("ab-700 archived", func(p protocol.ProjectInfo) bool { return p.Archived })
	c.send(protocol.Message{Type: protocol.TypeRestoreProject, Project: "ab-700"})
	ab700("ab-700 restored", func(p protocol.ProjectInfo) bool { return !p.Archived })
	c.send(protocol.Message{Type: protocol.TypeRenameProject, Project: "ab-700", Name: "  Seven hundred "})
	ab700("ab-700 renamed", func(p protocol.ProjectInfo) bool { return p.Name == "Seven hundred" })
	c.send(protocol.Message{Type: protocol.TypeRenameProject, ID: "r1", Project: "ab-700", Name: "ab-642"})
	if e := c.next("the refusal", isType(protocol.TypeError)); e.ID != "r1" {
		t.Fatalf("error %+v", e)
	}
	if p, _ := srv.work.Get("ab-700"); p.Name != "Seven hundred" {
		t.Fatalf("a refused rename changed the name to %q", p.Name)
	}
}

// harness opens the harness and only then tells the window which tab it
// is. Showing it doesn't take the window out of its project.
func TestHarnessWindowMessage(t *testing.T) {
	_, _, ids, c := projectWindow(t)
	c.show(ids["main"], 80, 24, ids["main"])
	c.inProjectNow("ab-642")
	c.send(protocol.Message{Type: protocol.TypeHarness, ID: "h1"})
	if m := c.next("the harness", isType(protocol.TypeHarness)); m.ID != "h1" || m.Tab != ids["harness"] {
		t.Fatalf("harness reply %+v", m)
	}
	c.show(ids["harness"], 80, 24, ids["main"], ids["harness"])
	c.send(protocol.Message{Type: protocol.TypeNext})
	c.focusedOn(ids["main"]) // the project's first: at the top level it would be top
}

// The harness gone to as a tab puts the window at the top level, whether
// goto_tab took it there or the window showed it as its own tab; dropped
// down over a tab it leaves the window in the project, and a new tab A
// opens then goes after the tab under it, in its project and folder.
func TestHarnessAsATabIsAtTheTopLevel(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("ab-642")
	if got, fail := opCall(t, srv, "goto", ids["a2"], map[string]string{"id": ids["harness"]}); got != "ok" {
		t.Fatalf("goto the harness: %q %s", got, fail)
	}
	c.inProjectNow("")
	heardMove(t, srv)

	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("ab-642")
	c.show(ids["harness"], 80, 24, ids["harness"])
	c.inProjectNow("")

	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("ab-642")
	c.show(ids["harness"], 80, 24, ids["a2"], ids["harness"])
	eventually(t, 10*time.Second, "the window to be on the harness", func() bool { return c.srvFocus(srv) == ids["harness"] })
	if got := srv.clientsNow()[0].projectNow(); got != "ab-642" {
		t.Fatalf("the dropped-down harness took the window to %q", got)
	}
	added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, Kind: "command", Argv: []string{"sleep", "60"}, Tab: ids["a2"]})
	real := func(dir string) string { d, _ := filepath.EvalSymlinks(dir); return d }
	if r := ts.Get(added).Record; r.ProjectID != "ab-642" || real(r.Cwd) != real(ts.Get(ids["a2"]).Record.Cwd) {
		t.Fatalf("the new tab %+v, want it in ab-642 in a2's folder %s", r, ts.Get(ids["a2"]).Record.Cwd)
	}
	if got := srv.clientsNow()[0].projectNow(); got != "ab-642" {
		t.Fatalf("the window is in %q after the new tab", got)
	}
}

// A tab A opens sits under the tab A was on, in its project; from a
// project's main agent or its forum tab it sits at the project's root,
// and at the top level it sits beside the tab A was on.
func TestATabAOpensSitsUnderTheirTab(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	open := func(on, project string) store.TabRecord {
		t.Helper()
		c.show(on, 80, 24, on)
		c.inProjectNow(project)
		return ts.Get(windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, Kind: "command", Argv: []string{"sleep", "60"}})).Record
	}
	if r := open(ids["a2"], "ab-642"); r.Parent != ids["a2"] || r.ProjectID != "ab-642" {
		t.Fatalf("a tab opened on a2: parent %q, project %q", r.Parent, r.ProjectID)
	}
	if r := open(ids["main"], "ab-642"); r.Parent != "" || r.ProjectID != "ab-642" {
		t.Fatalf("a tab opened on the main agent: parent %q, project %q", r.Parent, r.ProjectID)
	}
	if r := open(ids["top"], ""); r.Parent != "" || r.ProjectID != "" {
		t.Fatalf("a tab opened on a top-level tab: parent %q, project %q", r.Parent, r.ProjectID)
	}
	ts.update(ids["a2"], func(r *store.TabRecord) bool { r.Kind = "forum"; return true })
	if r := open(ids["a2"], "ab-642"); r.Parent != "" || r.ProjectID != "ab-642" {
		t.Fatalf("a tab opened on the forum tab: parent %q, project %q", r.Parent, r.ProjectID)
	}
}

// windowNewTab sends m, a new-tab message, and gives the tab it opened.
func windowNewTab(t *testing.T, c *testClient, ts *Tabs, m protocol.Message) string {
	t.Helper()
	before := map[string]bool{}
	for _, tab := range ts.List() {
		before[tab.Record.ID] = true
	}
	c.send(m)
	var added string
	eventually(t, 10*time.Second, "the new tab", func() bool {
		for _, tab := range ts.List() {
			if !before[tab.Record.ID] {
				added = tab.Record.ID
			}
		}
		return added != ""
	})
	return added
}

// The window counts as showing the harness from the server's answer, before
// its show comes, so nothing wakes into it in between; a show without it
// stops that.
func TestHarnessCountsAsShownFromItsAnswer(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	c.show(ids["main"], 80, 24, ids["main"])
	c.send(protocol.Message{Type: protocol.TypeHarness, ID: "h1"})
	c.next("the harness", isType(protocol.TypeHarness))
	if !srv.shownInWindow(ids["harness"]) {
		t.Fatal("the harness isn't counted as shown after the answer")
	}
	c.show(ids["main"], 80, 24, ids["main"])
	eventually(t, 5*time.Second, "the harness to stop counting as shown", func() bool {
		return !srv.shownInWindow(ids["harness"])
	})
}

// A window on a tab that moves to another project goes with it, whether A
// moved it from the window or the harness did.
func TestWindowFollowsItsMovedTab(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("ab-642")
	c.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: ids["a2"], Project: "ab-700"})
	c.inProjectNow("ab-700")
	if _, fail := opCall(t, srv, "move-tab", ids["harness"], map[string]any{"id": ids["a2"], "project": "ab-642"}); fail != "" {
		t.Fatal(fail)
	}
	c.inProjectNow("ab-642")
}

// The harness closing while it is dropped down over a project hands the
// window back to the project's tab under it, not to the harness's
// neighbour in the bar (main).
func TestClosingTheDroppedDownHarnessStaysInProject(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("ab-642")
	c.show(ids["harness"], 80, 24, ids["a2"], ids["harness"])
	ts.Close(ids["harness"])
	c.focusedOn(ids["a2"])
	c.send(protocol.Message{Type: protocol.TypeNext})
	c.focusedOn(ids["main"]) // still in ab-642
}

// A tab opened to be first (an Ask) is first among its project's tabs, but
// switching to the project still lands on the project's own first tab, and
// at the top level the harness stays ahead of it. Only a project with
// nothing else lands on it.
func TestProjectSwitchSkipsFirstTabs(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	for _, id := range []string{ids["b2"], ids["top"]} {
		ts.update(id, func(r *store.TabRecord) bool { r.First = true; return true })
	}
	if got := recordIDs(treeOrder(tabRecords(ts.List()), "ab-700")); !slices.Equal(got, []string{ids["b2"], ids["b1"]}) {
		t.Fatalf("ab-700 = %v", got)
	}
	if got := recordIDs(treeOrder(tabRecords(ts.List()), "")); !slices.Equal(got, []string{ids["harness"], ids["top"]}) {
		t.Fatalf("the top level = %v", got)
	}
	c.show(ids["main"], 80, 24, ids["main"])
	c.inProjectNow("ab-642")
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-700"})
	c.movedTo(ids["b1"], "ab-700")
	c.send(protocol.Message{Type: protocol.TypeProject})
	c.movedTo(ids["harness"], "")

	// With only the first tab left, the switch lands on it.
	ts.update(ids["b1"], func(r *store.TabRecord) bool { r.ProjectID = "ab-642"; return true })
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-700"})
	c.movedTo(ids["b2"], "ab-700")
}

// A project's waiting count is the tabs in the bar whose Claude needs A or
// has flagged A (is purple), and a tab that is both counts once.
func TestProjectWaitingCountsLook(t *testing.T) {
	tab := func(id string, state claude.State, look string) *Tab {
		return &Tab{Record: store.TabRecord{ID: id, ProjectID: "p",
			Claude: &claude.Session{State: state, Look: look}}}
	}
	list := []*Tab{
		tab("1", claude.NeedsYou, ""),
		tab("2", claude.Done, "flagged"),
		tab("3", claude.Working, ""),
	}
	projects := []work.Project{{ID: "p", Name: "P"}}
	if got := projectInfos(projects, list, nil, nil)[0].Waiting; got != 2 {
		t.Fatalf("waiting = %d, want 2 (needs you, and done but flagged)", got)
	}
	list = append(list, tab("4", claude.NeedsYou, "flagged"))
	if got := projectInfos(projects, list, nil, nil)[0].Waiting; got != 3 {
		t.Fatalf("waiting = %d, want 3 (a tab both needing A and flagged counts once)", got)
	}
}

// A project remembers the tab A last had open, and switching back to it
// lands there, not on the first tab. It is saved in the work file.
func TestSwitchProjectLandsOnLastTab(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	c.show(ids["b2"], 80, 24, ids["b2"])
	c.inProjectNow("ab-700")
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-642"})
	c.movedTo(ids["main"], "ab-642")
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-700"})
	c.movedTo(ids["b2"], "ab-700")
	eventually(t, 5*time.Second, "ab-700's last tab to be saved", srv.lastTabs.idle)
	if p, _ := srv.work.Get("ab-700"); p.LastTab != ids["b2"] {
		t.Fatalf("LastTab = %q, want %q", p.LastTab, ids["b2"])
	}
	reopened, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := reopened.Get("ab-700"); p.LastTab != ids["b2"] {
		t.Fatalf("reopened LastTab = %q, want %q", p.LastTab, ids["b2"])
	}
}

// A change to the focused tab that isn't a move to another project (its
// name, say, or its holder starting late) leaves the window in the project
// A switched to, rather than pulling it back to the tab's project.
func TestFocusedTabChangeKeepsProject(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	if _, err := srv.work.Create("AB-800", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	c.show(ids["b2"], 80, 24, ids["b2"])
	c.inProjectNow("ab-700")
	// AB-800 has no tabs, so the window stays on b2.
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-800"})
	c.inProjectNow("ab-800")
	for _, name := range []string{"renamed", "renamed again"} {
		ts.update(ids["b2"], func(r *store.TabRecord) bool { r.Name = name; return true })
		c.next("the tab list with b2 named "+name, func(m protocol.Message) bool {
			if m.Type != protocol.TypeTabs {
				return false
			}
			if m.Project != "ab-800" {
				t.Fatalf("the window moved to %q after b2 was renamed, want ab-800", m.Project)
			}
			return slices.ContainsFunc(m.Tabs, func(i protocol.TabInfo) bool { return i.ID == ids["b2"] && i.Name == name })
		})
	}
}

// Last tabs chosen quickly one after another are saved in the order they
// were chosen: the latest for each project is the one that stays, even when
// it is the tab the projects file already held before the save.
func TestLastTabLatestWins(t *testing.T) {
	srv, _, ids, _ := projectWindow(t)
	for i := 0; i < 50; i++ {
		srv.rememberLastTab("ab-700", ids["b1"])
		srv.rememberLastTab("ab-642", ids["a2"])
		srv.rememberLastTab("ab-700", ids["b2"])
	}
	srv.rememberLastTab("ab-700", ids["b1"])
	eventually(t, 5*time.Second, "the last tabs to be saved", srv.lastTabs.idle)
	for project, want := range map[string]string{"ab-700": ids["b1"], "ab-642": ids["a2"]} {
		if p, _ := srv.work.Get(project); p.LastTab != want {
			t.Fatalf("%s LastTab = %q, want %q", project, p.LastTab, want)
		}
	}
}

// The project's main agent is never the remembered tab.
func TestLastTabNeverTheHarness(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("ab-642")
	c.show(ids["main"], 80, 24, ids["main"])
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.show(ids["main"], 80, 24, ids["main"])
	// The reader handles shows in order, so once b2's has moved the window
	// to ab-700 the last show of main has been decided on; then wait for
	// anything it queued to be saved.
	c.show(ids["b2"], 80, 24, ids["b2"])
	c.inProjectNow("ab-700")
	eventually(t, 5*time.Second, "the last tabs to be saved", srv.lastTabs.idle)
	if p, _ := srv.work.Get("ab-642"); p.LastTab != ids["a2"] {
		t.Fatalf("LastTab = %q, want %q", p.LastTab, ids["a2"])
	}
}

// A last tab that has gone is not offered, and the switch falls back to the
// first tab in tree order.
func TestLastTabGoneFallsBack(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.show(ids["b2"], 80, 24, ids["b2"])
	c.inProjectNow("ab-700")
	eventually(t, 5*time.Second, "ab-700's last tab to be saved", srv.lastTabs.idle)
	ts.update(ids["b2"], func(r *store.TabRecord) bool { r.ProjectID = "ab-642"; return true })
	// The window follows b2 into ab-642; switching before it has would
	// have that follow land after the switches and undo them.
	c.inProjectNow("ab-642")
	p, _ := srv.work.Get("ab-700")
	if p.LastTab != ids["b2"] {
		t.Fatalf("LastTab = %q, want %q", p.LastTab, ids["b2"])
	}
	if got := projectInfos([]work.Project{p}, ts.List(), nil, nil)[0].LastTab; got != "" {
		t.Fatalf("ProjectInfo.LastTab = %q, want empty", got)
	}
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-642"})
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "ab-700"})
	c.movedTo(ids["b1"], "ab-700")
}

// Peek asks a tab the window isn't showing how many lines it has, then for
// the last of them.
func TestHistoryOfATabNotShown(t *testing.T) {
	_, _, ids, c := projectWindow(t)
	ask := func(id string, from, count int) protocol.Message {
		c.send(protocol.Message{Type: protocol.TypeHistory, ID: id, Tab: ids["b2"], From: from, Count: count, Plain: true})
		return c.next("the history answer", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == id })
	}
	total := ask("size", 0, 0)
	if total.Total == 0 || len(total.PlainLines) != 0 {
		t.Fatalf("a zero-count ask: total %d, %d lines", total.Total, len(total.PlainLines))
	}
	if last := ask("tail", total.From+total.Total-3, 3); len(last.PlainLines) != 3 {
		t.Fatalf("the last three: %d lines", len(last.PlainLines))
	}
}
