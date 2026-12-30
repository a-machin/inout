package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/testprocs"
	"github.com/AaronMachin/inout/internal/version"
)

// build compiles inout with the given version into dir and returns its path.
// Each version is built once per dir: linking it is slow under load, and
// tests only run the binary.
func build(dir, ver string) (string, error) {
	bin := filepath.Join(dir, "inout-"+ver)
	if built[bin] {
		return bin, nil
	}
	if err := testprocs.BuildInout(bin, ver); err != nil {
		return "", err
	}
	built[bin] = true
	return bin, nil
}

// built is the binaries build has made. Tests here never run in parallel.
var built = map[string]bool{}

var binDir string

// TestMain builds inout once, for INOUT_BIN, unless INOUT_BIN is already set.
func TestMain(m *testing.M) {
	run := testprocs.Guard()
	dir := run.Dir
	binDir = dir
	if os.Getenv("INOUT_BIN") == "" {
		bin, err := build(dir, "dev")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			run.Exit(1)
		}
		os.Setenv("INOUT_BIN", bin)
	}
	// A server opens the harness, a Claude tab, as it starts: never the real claude.
	quiet, err := testprocs.QuietClaude(filepath.Join(dir, "quietclaude"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		run.Exit(1)
	}
	os.Setenv("PATH", quiet+":"+os.Getenv("PATH"))
	run.Exit(m.Run())
}

// setup gives the test its own short config and state folder and, when the
// test ends, shuts down whatever server is left and kills its holders.
func setup(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(binDir, "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("INOUT_STATE_DIR", dir)
	t.Setenv("INOUT_CONFIG_DIR", dir)
	t.Cleanup(func() {
		shutdown()
		testprocs.KillContaining(dir + "/")
		os.RemoveAll(dir)
	})
	return dir
}

// shutdown asks a running server to close every tab and exit.
func shutdown() {
	nc, err := net.DialTimeout("unix", paths.Socket(), time.Second)
	if err != nil {
		return
	}
	defer nc.Close()
	enc := protocol.NewEncoder(nc)
	enc.Send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	enc.Send(protocol.Message{Type: protocol.TypeShutdown})
	nc.SetReadDeadline(time.Now().Add(5 * time.Second))
	dec := protocol.NewDecoder(nc)
	for {
		if _, err := dec.Next(); err != nil {
			return
		}
	}
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return c
}

// next returns the next message of the type, failing if none comes.
func next(t *testing.T, c *Conn, typ string) protocol.Message {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case m, ok := <-c.Messages():
			if !ok {
				t.Fatalf("connection closed waiting for %s", typ)
			}
			if m.Type == typ {
				return m
			}
		case <-timeout:
			t.Fatalf("timed out waiting for %s", typ)
		}
	}
}

func TestConnectStartsAServer(t *testing.T) {
	setup(t)
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	next(t, c, protocol.TypeTabs) // the first thing the server sends after welcome
	if _, err := os.Stat(paths.ServerLog()); err != nil {
		t.Errorf("the server's log isn't there: %v", err)
	}
}

func TestConnectReplacesAStaleSocket(t *testing.T) {
	setup(t)
	// A socket file nothing listens on, as a crashed server leaves.
	ln, err := net.Listen("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	if _, err := os.Stat(paths.Socket()); err != nil {
		t.Fatal("the stale socket isn't there")
	}
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	next(t, c, protocol.TypeTabs)
}

func TestTwoConnectsShareOneServer(t *testing.T) {
	setup(t)
	type result struct {
		c   *Conn
		err error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() { c, err := Connect(ctx(t)); results <- result{c, err} }()
	}
	for range 2 {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		defer r.c.Close()
	}
	server := os.Getenv("INOUT_BIN") + " server"
	// A server that is starting a program is there twice for a moment, as its
	// copy has its command line until the program takes over: that's its child.
	running := func() []testprocs.Proc {
		all := testprocs.Matching(func(c string) bool { return c == server })
		return slices.DeleteFunc(slices.Clone(all), func(p testprocs.Proc) bool {
			return slices.ContainsFunc(all, func(o testprocs.Proc) bool { return o.PID == p.PPID })
		})
	}
	// Each window may have started one. The one that didn't get the lock leaves
	// by itself, which takes a while on a busy Mac.
	began, procs := time.Now(), running()
	for ; len(procs) != 1 && time.Since(began) < 10*time.Second; procs = running() {
		t.Logf("after %v: %+v", time.Since(began).Round(time.Millisecond), procs)
		time.Sleep(50 * time.Millisecond)
	}
	for end := time.Now().Add(500 * time.Millisecond); len(procs) == 1 && time.Now().Before(end); procs = running() {
		time.Sleep(50 * time.Millisecond)
	}
	if len(procs) != 1 {
		t.Errorf("%d servers running, want 1: %+v", len(procs), procs)
	}
}

func TestMessagesCloseWhenTheServerGoes(t *testing.T) {
	setup(t)
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Send(protocol.Message{Type: protocol.TypeShutdown})
	timeout := time.After(10 * time.Second)
	for {
		select {
		case _, ok := <-c.Messages():
			if !ok {
				return
			}
		case <-timeout:
			t.Fatal("Messages never closed")
		}
	}
}

// A server that's restarting closes only its own way of the connection, and
// reads what the window has sent until the window closes the other.
func TestTheWindowClosesItsEndWhenTheServersEnds(t *testing.T) {
	ln, err := net.Listen("unix", filepath.Join(setup(t), "end.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	nc, err := net.Dial("unix", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	server, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	c := &Conn{nc: nc, enc: protocol.NewEncoder(nc), dec: protocol.NewDecoder(nc), msgs: make(chan protocol.Message, 1)}
	go c.read()
	if err := c.Send(protocol.Message{Type: protocol.TypeActive}); err != nil {
		t.Fatal(err)
	}
	if err := server.(*net.UnixConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	server.SetReadDeadline(time.Now().Add(5 * time.Second))
	dec := protocol.NewDecoder(server)
	if m, err := dec.Next(); err != nil || m.Type != protocol.TypeActive {
		t.Fatalf("read %+v, %v; want what the window had sent", m, err)
	}
	if _, err := dec.Next(); err != io.EOF {
		t.Fatalf("the window's end gave %v, want EOF", err)
	}
	if _, ok := <-c.Messages(); ok {
		t.Fatal("a message came")
	}
	if c.Send(protocol.Message{Type: protocol.TypeActive}) == nil {
		t.Error("a message sent after the end didn't fail")
	}
}

// sleepPid is the pid of `sleep n` run by one of this test's holders (each
// names the test's state folder on its command line), or 0.
func sleepPid(n string) int {
	dir := paths.StateDir() + "/"
	holders := testprocs.Matching(func(c string) bool { return strings.Contains(c, " hold ") && strings.Contains(c, dir) })
	if p := testprocs.ChildOf(holders, "sleep "+n); p != nil {
		return p.PID
	}
	return 0
}

// startServerBy starts `bin server` by hand, as a window of that build would,
// and returns a connection to it.
func startServerBy(t *testing.T, bin string) *Conn {
	t.Helper()
	t.Setenv("INOUT_BIN", bin)
	srv := exec.Command(bin, "server")
	srv.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	go srv.Wait()
	c, err := dialHello(ctx(t))
	for i := 0; err != nil && i < 100; i++ {
		time.Sleep(50 * time.Millisecond)
		c, err = dialHello(ctx(t))
	}
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// openSleepTab opens a tab running sleep n and returns the sleep's pid.
func openSleepTab(t *testing.T, c *Conn, n string) int {
	t.Helper()
	c.Send(protocol.Message{Type: protocol.TypeNew, Kind: "command", Argv: []string{"sleep", n}, Cwd: os.TempDir()})
	for i := 0; i < 100; i++ {
		time.Sleep(10 * time.Millisecond)
		if pid := sleepPid(n); pid != 0 {
			return pid
		}
	}
	t.Fatal("the tab's sleep never started")
	return 0
}

func setBuild(t *testing.T, v string) {
	was := version.Version
	version.Version = v
	t.Cleanup(func() { version.Version = was })
}

// swapKeepsTab opens a tab on an old server, waits settle, then connects as
// the new build: the tab must be there, with the same program running.
func swapKeepsTab(t *testing.T, settle time.Duration) {
	setup(t)
	oldBin, err := build(binDir, "old")
	if err != nil {
		t.Fatal(err)
	}
	newBin, err := build(binDir, "new")
	if err != nil {
		t.Fatal(err)
	}
	old := startServerBy(t, oldBin)
	if old.build != "old" {
		t.Fatalf("server build %q, want old", old.build)
	}
	before := openSleepTab(t, old, "3071")
	old.Close()
	time.Sleep(settle)

	t.Setenv("INOUT_BIN", newBin)
	setBuild(t, "new")
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// The new server brings its tabs back after it starts answering, so
	// the first tabs message can come before the tab is back.
	timeout := time.After(10 * time.Second)
	var last []protocol.TabInfo
	for back := false; !back; {
		select {
		case m, ok := <-c.Messages():
			if !ok {
				t.Fatal("connection closed waiting for the tab to come back")
			}
			if m.Type == protocol.TypeTabs {
				last = m.Tabs
				// The server opens the harness beside it.
				ours := slices.DeleteFunc(slices.Clone(last), func(t protocol.TabInfo) bool { return t.Kind == "claude" })
				back = len(ours) == 1 && ours[0].Running
			}
		case <-timeout:
			t.Fatalf("tabs after the swap: %+v", last)
		}
	}
	if after := sleepPid("3071"); after != before {
		t.Errorf("the tab's program had pid %d, now %d", before, after)
	}
	again, err := dialHello(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if again.build != "new" {
		t.Errorf("server build %q, want new", again.build)
	}
}

func TestConnectSwapsAnOldServerWithoutTouchingTabs(t *testing.T) {
	swapKeepsTab(t, 500*time.Millisecond)
}

// The swap comes straight after the tab opens, before anything has had time
// to save it by itself.
func TestSwapRightAfterANewTabKeepsIt(t *testing.T) { swapKeepsTab(t, 0) }

func TestOlderAppUsesTheNewerServer(t *testing.T) {
	setup(t)
	newBin, err := build(binDir, "new")
	if err != nil {
		t.Fatal(err)
	}
	srv := startServerBy(t, newBin) // INOUT_BIN is now the newly installed binary
	pid := openSleepTab(t, srv, "3072")
	srv.Close()

	setBuild(t, "old") // this window is still the old build
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.build != "new" {
		t.Errorf("connected to build %q, want the running server, new", c.build)
	}
	next(t, c, protocol.TypeTabs)
	if after := sleepPid("3072"); after != pid {
		t.Errorf("the tab's program had pid %d, now %d", pid, after)
	}
}

func TestConnectWithACancelledContextStartsNothing(t *testing.T) {
	setup(t)
	c, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Connect(c); err == nil {
		t.Fatal("Connect succeeded with a cancelled context")
	}
	if _, err := os.Stat(paths.ServerLog()); err == nil {
		t.Error("a server was started")
	}
}

func TestRestartWithNoServer(t *testing.T) {
	setup(t)
	running, err := Restart(ctx(t))
	if err != nil || running {
		t.Fatalf("Restart = %v, %v; want false, nil", running, err)
	}
	if _, err := os.Stat(paths.Socket()); err == nil {
		t.Error("Restart started a server")
	}
}

// TestRestartWithAWindowThatReconnectsAtOnce: a window that calls Connect
// the moment its server goes starts a successor straight away; Restart must
// still see its own server stop.
func TestRestartWithAWindowThatReconnectsAtOnce(t *testing.T) {
	for i := range 3 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			setup(t)
			window, err := Connect(ctx(t))
			if err != nil {
				t.Fatal(err)
			}
			// The window's Connect is reported here, by the test itself: it
			// may still be going when Restart fails the test.
			type result struct {
				c   *Conn
				err error
			}
			reconnected := make(chan result, 1)
			again := ctx(t)
			go func() {
				for range window.Messages() {
				}
				c, err := Connect(again) // no pause
				reconnected <- result{c, err}
			}()
			running, err := Restart(ctx(t))
			if err != nil || !running {
				t.Fatalf("Restart = %v, %v; want true, nil", running, err)
			}
			r := <-reconnected // Connect gives up by itself, when again ends
			if r.err != nil {
				t.Fatalf("the window didn't reconnect: %v", r.err)
			}
			r.c.Close()
		})
	}
}

// An old server that's slow to stop holds the lock for longer than a new one
// waits for it. The new one gives up, so Connect starts another.
func TestConnectOutlastsAnOldServerSlowToStop(t *testing.T) {
	dir := setup(t)
	if err := os.MkdirAll(filepath.Dir(paths.Socket()), 0o700); err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(paths.Socket()+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	fd := int(lock.Fd())
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	// Longer than the 5 s a server waits (lockWait in internal/server).
	released := make(chan struct{})
	time.AfterFunc(6500*time.Millisecond, func() { syscall.Flock(fd, syscall.LOCK_UN); close(released) })
	defer func() { <-released }()
	c, err := Connect(ctx(t))
	if err != nil {
		log, _ := os.ReadFile(paths.ServerLog())
		t.Fatalf("%v (state in %s); the server's log:\n%s", err, dir, log)
	}
	defer c.Close()
	next(t, c, protocol.TypeTabs)
}

// A window that has looked for a while starts nothing while another server holds
// the lock, nor while it's too soon for another try, and connects to one that
// answers. Without a lock held it starts one.
func TestSparingStartsOneOnlyWhenItCanRun(t *testing.T) {
	setup(t)
	if err := os.MkdirAll(filepath.Dir(paths.Socket()), 0o700); err != nil {
		t.Fatal(err)
	}
	try := func(start bool) (*Conn, error) { return Connect(Sparing(ctx(t), start)) }
	if _, err := try(false); !errors.Is(err, ErrNotStarted) {
		t.Fatalf("too soon: %v", err)
	}
	lock, err := os.OpenFile(paths.Socket()+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	fd := int(lock.Fd())
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if _, err := try(true); !errors.Is(err, ErrNotStarted) {
		t.Fatalf("with the lock held: %v", err)
	}
	if _, err := os.Stat(paths.ServerLog()); err == nil {
		t.Fatal("a server was started")
	}
	syscall.Flock(fd, syscall.LOCK_UN)
	c, err := try(true)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	again, err := try(false)
	if err != nil {
		t.Fatalf("with a server there: %v", err)
	}
	again.Close()
}

// A build that can't run at all isn't started over and over.
func TestConnectStartsABrokenServerOnce(t *testing.T) {
	dir := setup(t)
	runs := filepath.Join(dir, "runs")
	bin := filepath.Join(dir, "broken")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho run >> '"+runs+"'\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INOUT_BIN", bin)
	short, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if c, err := Connect(short); err == nil {
		c.Close()
		t.Fatal("connected to a server that can't run")
	}
	if b, _ := os.ReadFile(runs); string(b) != "run\n" {
		t.Fatalf("it was started %d times, want once", strings.Count(string(b), "run"))
	}
}

// A busy Mac can take seconds to start the server; Connect waits for it.
func TestServerStartLimitIsTenSeconds(t *testing.T) {
	if startWait != 10*time.Second {
		t.Fatalf("a started server has %v to answer, want 10s", startWait)
	}
}

// A restarting server first gives its plugins ShutdownWait to go by
// themselves and as long again after SIGTERM, and only then lets go of its
// tabs and closes its connections. Giving up before that calls a restart that
// is going to plan a failure, and stops a window opening after an install.
func TestARestartingServerHasTimeToStopItsPlugins(t *testing.T) {
	if least := 2*plugin.ShutdownWait + 5*time.Second; goneWait < least {
		t.Fatalf("a restarting server has %v to stop, want at least %v: its plugins alone may take %v", goneWait, least, 2*plugin.ShutdownWait)
	}
}

// The loading screen is told each thing Connect waits for, and nothing when a
// server of this build answers at once.
func TestConnectSaysWhatItWaitsFor(t *testing.T) {
	setup(t)
	connect := func() []string {
		t.Helper()
		var said []string
		c, err := ConnectSaying(ctx(t), func(what, _ string) { said = append(said, what) })
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		return said
	}
	if got, want := connect(), []string{SaysStarting}; !slices.Equal(got, want) {
		t.Errorf("with no server it says %q, want %q", got, want)
	}
	if got := connect(); len(got) != 0 {
		t.Errorf("with one running it says %q", got)
	}
	bin, err := build(binDir, "newer")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("INOUT_BIN", bin)
	setBuild(t, "newer")
	if got, want := connect(), []string{SaysStopping, SaysNew}; !slices.Equal(got, want) {
		t.Errorf("with an old one running it says %q, want %q", got, want)
	}
}
