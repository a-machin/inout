package server

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/store"
)

// modWatcher is the mod's own watcher running for a tab, with the inout a tab
// has: only Claude Code around it is stood in for (testdata/watchmod.mjs).
type modWatcher struct {
	t   *testing.T
	in  io.Writer
	out chan string
	// leave closes the sockets it came to, as InOut does before it stops.
	leave func()
}

// modWays are the ways the mod can listen: on a stream, or by the process it
// runs in a Claude that has none.
var modWays = []string{"stream", "process"}

func startMod(t *testing.T, srv *Server, tab, session, way string) *modWatcher {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node isn't installed")
	}
	if exec.Command(node, "-e", "process.exit(process.features.typescript ? 0 : 1)").Run() != nil {
		t.Skip("this node can't run TypeScript")
	}
	callsFrom(t, srv.tabs.Get(tab).Term.ProgramPID()) // it's the test's own program, not the tab's
	ln, err := net.Listen("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	srv.wg.Add(1)
	go srv.accept(ln)
	t.Cleanup(func() { ln.Close() })
	streams := takeStreams(t, srv, true)
	dir := t.TempDir()
	for _, f := range []string{"testdata/watchmod.mjs", "../claudeplugin/plugin/hooks/watch.ts"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(f)), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(node, filepath.Join(dir, "watchmod.mjs"), session, way)
	cmd.Env = append(os.Environ(), "INOUT_SOCKET="+paths.Socket(), "INOUT_TAB_ID="+tab, "FLOATTERM_TAB_ID=")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	m := &modWatcher{t: t, in: in, out: make(chan string, 16), leave: func() { ln.Close(); streams.Close() }}
	go func() {
		for sc := bufio.NewScanner(out); sc.Scan(); {
			m.out <- sc.Text()
		}
	}()
	t.Cleanup(func() { in.Close(); cmd.Process.Kill(); cmd.Wait() })
	eventually(t, busy, "the mod's watcher", func() bool { return srv.watchers.has(tab) })
	if by := watchedBy(srv, tab); by != way {
		t.Fatalf("the mod listens by %s, want %s", by, way)
	}
	return m
}

// watchedBy is which of modWays tab's watcher is.
func watchedBy(srv *Server, tab string) string {
	srv.watchers.mu.Lock()
	defer srv.watchers.mu.Unlock()
	if w := srv.watchers.byTab[tab]; w == nil {
		return "nothing"
	} else if _, ok := w.c.(*stream); ok {
		return "stream"
	}
	return "process"
}

// says waits for the next thing the mod does.
func (m *modWatcher) says(want string) {
	m.t.Helper()
	select {
	case got := <-m.out:
		if got != want {
			m.t.Fatalf("the mod said %q, want %q", got, want)
		}
	case <-time.After(busy):
		m.t.Fatalf("the mod never said %q", want)
	}
}

// nothing checks the mod gives Claude nothing for a while.
func (m *modWatcher) nothing() {
	m.t.Helper()
	select {
	case got := <-m.out:
		m.t.Fatalf("the mod said %q", got)
	case <-time.After(time.Second):
	}
}

// turn starts or ends the turn.
func (m *modWatcher) turn(what string) {
	m.t.Helper()
	io.WriteString(m.in, what+"\n")
	m.says(what + "ed")
}

func takeBack(t *testing.T, srv *Server, tab, id string) string {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{"tab": tab, "id": id})
	out, err := srv.pluginMethods["claude/takeBack"](plugin.Caller{Plugin: "fake"}, raw)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	return string(b)
}

const (
	tookBack   = `{"given":false,"takenBack":true}`
	hadGiven   = `{"given":true,"takenBack":false}`
	knowsNone  = `{"given":false,"takenBack":false}`
	withMod    = `{"queued":true,"watching":true}`
	hadItReply = `{"queued":false,"watching":false}`
)

// During a turn the mod holds what it is sent, so all of it can still be taken
// back, replaced or queued again; when the turn ends Claude is given what is left,
// once.
func TestTheModGivesClaudeOnlyWhatInOutStillHas(t *testing.T) {
	for _, way := range modWays {
		t.Run(way, func(t *testing.T) { givesOnlyWhatInOutHas(t, way) })
	}
}

func givesOnlyWhatInOutHas(t *testing.T, way string) {
	srv, tab, msgs, _ := watchTab(t, "s1")
	id := tab.Record.ID
	m := startMod(t, srv, id, "s1", way)
	m.turn("start")
	send := func(did, text string) {
		t.Helper()
		if got := deliver(t, srv, id, did, text, "s1", true); got != withMod {
			t.Fatalf("%s: %s", did, got)
		}
	}
	send("back", "taken back")
	send("same", "sent twice")
	send("same", "sent twice")
	send("new", "as it was")
	send("new", "as it is now")
	send("none", "for nobody")
	// Replaced by one for a session that isn't there, as the decisions plugin does.
	deliver(t, srv, id, "none", "Nothing to do.", "none", false)
	m.nothing()
	if got := takeBack(t, srv, id, "back"); got != tookBack {
		t.Fatalf("taking it back: %s", got)
	}
	if got := takeBack(t, srv, id, "back"); got != knowsNone {
		t.Fatalf("again: %s", got)
	}
	m.turn("end")
	m.says("gave sent twice")
	m.says("gave as it is now")
	m.nothing()
	eventually(t, busy, "both to be told of", func() bool { return len(heard(msgs, "claude/delivered")) == 2 })
	for _, did := range []string{"same", "new"} {
		if got := takeBack(t, srv, id, did); got != hadGiven {
			t.Errorf("%s, once given: %s", did, got)
		}
	}
	if got := deliver(t, srv, id, "same", "sent twice", "s1", true); got != hadItReply {
		t.Errorf("queued again once given: %s", got)
	}
	m.nothing()
	hookGets(t, srv, tab, "s1", "")
}

// Whichever comes first, taking it back or the turn's end, what the plugin is told
// is what happened.
func TestTakingBackRacingTheMod(t *testing.T) {
	for _, way := range modWays {
		t.Run(way, func(t *testing.T) { takingBackRacing(t, way) })
	}
}

func takingBackRacing(t *testing.T, way string) {
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	m := startMod(t, srv, id, "s1", way)
	taken := 0
	for i := range 12 {
		did := string(rune('a' + i))
		m.turn("start")
		deliver(t, srv, id, did, did, "s1", true)
		io.WriteString(m.in, "end\n")
		time.Sleep(time.Duration(i*4) * time.Millisecond)
		got := takeBack(t, srv, id, did)
		m.says("ended")
		switch got {
		case tookBack:
			taken++
			m.nothing()
		case hadGiven:
			m.says("gave " + did)
		default:
			t.Fatalf("round %d: %s", i, got)
		}
	}
	t.Logf("taken back %d times of 12", taken)
}

// Its stream renewed under it, during turns and between them, the mod gives Claude
// all it's sent, once each and in order, and hooks get none of it.
func TestTheModAcrossRenewals(t *testing.T) {
	shortStreams(t, 600, time.Hour) // five or so to a stream
	srv, tab, _, _ := watchTab(t, "s1")
	id := tab.Record.ID
	m := startMod(t, srv, id, "s1", "stream")
	for round := range 4 {
		during := round%2 == 0
		if during {
			m.turn("start")
		}
		var want []string
		for i := range 4 {
			did := string(rune('a'+round)) + string(rune('0'+i))
			text := did + strings.Repeat(".", 60)
			if got := deliver(t, srv, id, did, text, "s1", true); got != withMod {
				t.Fatalf("%s: %s", did, got)
			}
			want = append(want, "gave "+text)
			hookGets(t, srv, tab, "s1", "")
		}
		if during {
			m.turn("end")
		}
		for _, text := range want {
			m.says(text)
		}
	}
	m.nothing()
}

// InOut going away and coming back with nothing remembered, while the mod holds
// one through a turn: its plugin sends it again, and Claude is given it once, by
// stream still.
func TestTheModAcrossARestart(t *testing.T) {
	dir := setup(t)
	ts := NewTabs(testSettings)
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "")
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	ts.update(id, func(r *store.TabRecord) bool { r.ClaudeSession = "s1"; return true })
	m := startMod(t, srv, id, "s1", "stream")
	m.turn("start")
	deliver(t, srv, id, "a", "held through it", "s1", true)
	m.nothing()
	m.leave()
	srv.close()
	os.Remove(paths.Socket())

	again := newServer(ts, "")
	t.Cleanup(again.close)
	again.watchersBack = time.Now().Add(watcherWait)
	ln, err := net.Listen("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	again.wg.Add(1)
	go again.accept(ln)
	takeStreams(t, again, true)
	deliver(t, again, id, "a", "held through it", "s1", true)
	deliver(t, again, id, "b", "sent since", "s1", true)
	hookGets(t, again, tab, "s1", "")
	eventually(t, busy, "the mod to come back", func() bool { return again.watchers.has(id) })
	if by := watchedBy(again, id); by != "stream" {
		t.Errorf("it came back by %s", by)
	}
	m.nothing()
	m.turn("end")
	m.says("gave held through it")
	m.says("gave sent since")
	m.nothing()
}
