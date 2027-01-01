package server

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/update"
)

// fakeClock is a clock a test moves by hand.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// installs is a stand-in for update.Run that installs tag, counting its calls.
func installs(tag string, calls *atomic.Int32) func(context.Context, update.Options) (update.Result, error) {
	return func(_ context.Context, o update.Options) (update.Result, error) {
		calls.Add(1)
		return update.Result{From: o.Version, To: tag, Installed: true}, nil
	}
}

// updServer is a server of build v0.1.0 with an updater whose update is run
// and whose clock the test controls, and whose waits are milliseconds. No
// real update ever runs.
func updServer(t *testing.T, run func(context.Context, update.Options) (update.Result, error)) (*Server, *fakeClock) {
	t.Helper()
	dir := setup(t)
	ts := NewTabs(testSettings)
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "v0.1.0")
	srv.notify = func(string, string, string) {}
	clk := &fakeClock{t: time.Unix(1_000_000_000, 0)}
	srv.clock = clk.now
	srv.upd = &updater{
		url:        "https://releases.example",
		dest:       filepath.Join(dir, "bin", "inout"),
		statePath:  paths.UpdateState(),
		logPath:    paths.UpdateLog(),
		run:        run,
		notes:      func(context.Context, string) string { return "" },
		protocolOf: func(string) (int, error) { return protocol.Version, nil },
		first:      time.Millisecond,
		every:      time.Hour,
		poll:       5 * time.Millisecond,
		quiet:      time.Minute,
	}
	t.Cleanup(srv.close)
	go srv.readEvents()
	return srv, clk
}

// stoppedHow is how the server was asked to stop, or -1 if it wasn't.
func stoppedHow(srv *Server) int {
	select {
	case how := <-srv.stopping:
		srv.stopping <- how
		return how
	default:
		return -1
	}
}

// staysUp checks the server isn't asked to stop for a while.
func staysUp(t *testing.T, srv *Server, why string) {
	t.Helper()
	time.Sleep(150 * time.Millisecond)
	if how := stoppedHow(srv); how != -1 {
		t.Fatalf("%s, but the server was asked to stop (%d)", why, how)
	}
}

func historyTexts(srv *Server) []string {
	var out []string
	for _, n := range srv.history.list() {
		out = append(out, n.Text)
	}
	return out
}

// A paste or active message counts as input; a window saying hello or
// asking for history doesn't.
func TestPasteCountsAsInputHelloDoesNot(t *testing.T) {
	srv, _, _, id, _ := notifyServer(t, false)
	c := pipeClient(t, srv)
	c.hello()
	srv.mu.Lock()
	after := srv.lastInput
	srv.mu.Unlock()
	if !after.IsZero() {
		t.Fatalf("hello set lastInput to %v", after)
	}
	for _, m := range []protocol.Message{
		{Type: protocol.TypePaste, Tab: id, Text: "x"},
		{Type: protocol.TypeActive},
	} {
		srv.mu.Lock()
		srv.lastInput = time.Time{}
		srv.mu.Unlock()
		c.send(m)
		eventually(t, 3*time.Second, "a "+m.Type+" to count as input", func() bool {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			return !srv.lastInput.IsZero()
		})
	}
}

// A window left scrolled back asks for history on every screen, so a history
// request isn't a sign A is there.
func TestHistoryRequestIsNotInput(t *testing.T) {
	srv, _, _, id, _ := notifyServer(t, false)
	c := pipeClient(t, srv)
	c.hello()
	c.send(protocol.Message{Type: protocol.TypeHistory, ID: "h1", Tab: id, From: 0, Count: 1, Plain: true})
	c.next("the history answer", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == "h1" })
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if !srv.lastInput.IsZero() {
		t.Fatalf("a history request set lastInput to %v", srv.lastInput)
	}
}

// The server's welcome says it takes active messages.
func TestWelcomeSaysItTakesActive(t *testing.T) {
	srv, _, _, _, _ := notifyServer(t, false)
	c := pipeClient(t, srv)
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	if m := c.next("welcome", isType(protocol.TypeWelcome)); !m.TakesActive {
		t.Error("welcome doesn't say it takes active messages")
	}
}

// A server stopped while an update is running waits for the update to stop
// (and so for its build to be killed) before Run returns.
func TestStopWaitsForTheUpdateToStop(t *testing.T) {
	dir := setup(t)
	t.Cleanup(func() { killHolders(dir) })
	started := make(chan struct{})
	var finished atomic.Bool
	fake := func(ctx context.Context, o update.Options) (update.Result, error) {
		close(started)
		<-ctx.Done()
		time.Sleep(300 * time.Millisecond) // the build being killed
		finished.Store(true)
		return update.Result{From: o.Version}, ctx.Err()
	}
	u := &updater{
		dest:      filepath.Join(dir, "inout"),
		statePath: paths.UpdateState(), logPath: paths.UpdateLog(),
		run: fake, protocolOf: func(string) (int, error) { return protocol.Version, nil },
		first: time.Millisecond, every: time.Hour, poll: time.Millisecond, quiet: time.Minute,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, paths.Socket(), testSettings, "v0.1.0", withUpdater(u)) }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the update never started")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("run didn't return")
	}
	if !finished.Load() {
		t.Error("run returned before the update had stopped")
	}
}

// With input a moment ago, the server waits; a quiet minute later it swaps
// itself, having noted the release to announce.
func TestUpdateSwapsOnlyAfterAQuietMinute(t *testing.T) {
	var calls atomic.Int32
	srv, clk := updServer(t, installs("v0.2.0", &calls))
	srv.mu.Lock()
	srv.lastInput = clk.now()
	srv.mu.Unlock()
	go srv.runUpdater()
	eventually(t, 3*time.Second, "the update to run", func() bool { return calls.Load() == 1 })

	clk.advance(59 * time.Second)
	staysUp(t, srv, "A typed 59 seconds ago")

	clk.advance(time.Second)
	eventually(t, 3*time.Second, "the swap", func() bool { return stoppedHow(srv) == stopUpdate })
	if n := calls.Load(); n != 1 {
		t.Errorf("update ran %d times", n)
	}
}

// An open plugin popup holds the swap until it is answered.
func TestUpdateWaitsForAnOpenPopup(t *testing.T) {
	var calls atomic.Int32
	srv, _ := updServer(t, installs("v0.2.0", &calls))
	pipeClient(t, srv).hello()
	srv.plugMu.Lock()
	srv.popups["p1"] = &popup{id: "p1", plugin: "x", tab: "t1", title: "Ship it?"}
	srv.popupOn["t1"] = "p1"
	srv.plugMu.Unlock()
	go srv.runUpdater()
	eventually(t, 3*time.Second, "the update to run", func() bool { return calls.Load() == 1 })
	staysUp(t, srv, "a popup is open")

	srv.plugMu.Lock()
	delete(srv.popups, "p1")
	delete(srv.popupOn, "t1")
	srv.plugMu.Unlock()
	eventually(t, 3*time.Second, "the swap", func() bool { return stoppedHow(srv) == stopUpdate })
}

// With no window attached, nobody can answer a popup, so it doesn't hold
// the swap.
func TestUpdateIgnoresAPopupWithNoWindow(t *testing.T) {
	var calls atomic.Int32
	srv, _ := updServer(t, installs("v0.2.0", &calls))
	srv.plugMu.Lock()
	srv.popups["p1"] = &popup{id: "p1", plugin: "x", tab: "t1", title: "Ship it?"}
	srv.popupOn["t1"] = "p1"
	srv.plugMu.Unlock()
	go srv.runUpdater()
	eventually(t, 3*time.Second, "the swap", func() bool { return stoppedHow(srv) == stopUpdate })
}

// A build speaking another protocol waits for every window to close, idle
// or not, and says so once. It swaps the moment the last window goes, not
// at its next look. A build that can't say its protocol is treated the
// same.
func TestUpdateWithAnotherProtocolWaitsForNoWindows(t *testing.T) {
	for name, protocolOf := range map[string]func(string) (int, error){
		"different": func(string) (int, error) { return protocol.Version + 1, nil },
		"unknown":   func(string) (int, error) { return 0, errors.New("unknown flag") },
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			srv, _ := updServer(t, installs("v0.5.0", &calls))
			srv.upd.protocolOf = protocolOf
			srv.upd.poll = time.Hour // the swap can't be from a later look
			c := pipeClient(t, srv)
			c.hello()
			go srv.runUpdater()
			m := c.next("the toast", isType(protocol.TypeToast))
			if m.Text != "InOut v0.5.0 installed - close and reopen InOut to finish" {
				t.Errorf("toast %q", m.Text)
			}
			staysUp(t, srv, "a window is open")
			if got := historyTexts(srv); len(got) != 1 {
				t.Errorf("history %q, want the toast once", got)
			}

			c.conn.Close()
			eventually(t, 3*time.Second, "the swap", func() bool { return stoppedHow(srv) == stopUpdate })
			if got := historyTexts(srv); len(got) != 1 {
				t.Errorf("history %q, want the toast once", got)
			}
		})
	}
}

// A release that failed its checks is toasted and logged; a failed fetch is only
// logged. Neither swaps the server.
func TestUpdateFailures(t *testing.T) {
	var fail atomic.Bool
	run := func(_ context.Context, o update.Options) (update.Result, error) {
		o.Log.Write([]byte("compiling...\n"))
		if fail.Load() {
			return update.Result{From: o.Version, To: "v0.2.0", Failed: true}, errors.New("v0.2.0 didn't say its version")
		}
		return update.Result{From: o.Version}, errors.New("fetching: could not read from remote")
	}
	srv, _ := updServer(t, run)
	c := pipeClient(t, srv)
	c.hello()

	if srv.checkForUpdate() {
		t.Fatal("a failed fetch stopped the updater")
	}
	if got := historyTexts(srv); len(got) != 0 {
		t.Fatalf("a failed fetch was told: %q", got)
	}

	fail.Store(true)
	if srv.checkForUpdate() {
		t.Fatal("a failed build stopped the updater")
	}
	home, _ := os.UserHomeDir()
	didnt := "InOut v0.2.0 failed its checks, so this one stays. Why is in " + tildePath(srv.upd.logPath, home)
	if m := c.next("the toast", isType(protocol.TypeToast)); m.Text != didnt {
		t.Errorf("toast %q", m.Text)
	}
	if got := historyTexts(srv); len(got) != 1 || got[0] != didnt {
		t.Errorf("history %q", got)
	}
	if how := stoppedHow(srv); how != -1 {
		t.Errorf("asked to stop (%d)", how)
	}
	b, _ := os.ReadFile(srv.upd.logPath)
	for _, want := range []string{"compiling...", "could not read from remote", "didn't say its version"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("update.log has no %q:\n%s", want, b)
		}
	}
}

// helloAs says hello as a window of build, and waits for the welcome.
func helloAs(c *testClient, build string) {
	c.t.Helper()
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version, Build: build})
	c.next("welcome", isType(protocol.TypeWelcome))
}

// A server that is the build the last one swapped itself for says so once,
// to the first window, adding "reopen" when that window is an older build.
func TestUpdatedServerAnnouncesOnce(t *testing.T) {
	for _, tc := range []struct{ window, want string }{
		{"v0.0.9", "InOut updated to v0.1.0 - reopen InOut to see what's new"},
		{"", "InOut updated to v0.1.0 - reopen InOut to see what's new"},
		{"v0.1.0", "InOut updated to v0.1.0"},
	} {
		t.Run(tc.window, func(t *testing.T) {
			var calls atomic.Int32
			srv, _ := updServer(t, installs("v0.2.0", &calls))
			if err := (update.State{Newest: "v0.1.0", Announce: "v0.1.0"}).Save(paths.UpdateState()); err != nil {
				t.Fatal(err)
			}
			srv.announceUpdate()
			time.Sleep(50 * time.Millisecond) // no window yet: nothing told
			if got := historyTexts(srv); len(got) != 0 {
				t.Fatalf("told before a window came: %q", got)
			}
			c := pipeClient(t, srv)
			helloAs(c, tc.window)
			if m := c.next("the toast", isType(protocol.TypeToast)); m.Text != tc.want {
				t.Errorf("toast %q, want %q", m.Text, tc.want)
			}
			st := update.LoadState(paths.UpdateState())
			if st.Announce != "" || st.Newest != "v0.1.0" {
				t.Errorf("state after %+v", st)
			}

			// The next start of the same build says nothing.
			srv.announceUpdate()
			time.Sleep(150 * time.Millisecond)
			if got := historyTexts(srv); len(got) != 1 {
				t.Errorf("history %q, want one entry", got)
			}
		})
	}
}

// A server of another build doesn't announce someone else's update.
func TestAnnounceIsOnlyForItsBuild(t *testing.T) {
	var calls atomic.Int32
	srv, _ := updServer(t, installs("v0.2.0", &calls))
	if err := (update.State{Announce: "v0.2.0"}).Save(paths.UpdateState()); err != nil {
		t.Fatal(err)
	}
	srv.announceUpdate()
	c := pipeClient(t, srv)
	helloAs(c, "v0.1.0")
	time.Sleep(150 * time.Millisecond)
	if got := historyTexts(srv); len(got) != 0 {
		t.Errorf("history %q", got)
	}
}

// After swapping itself for an update with no window attached, the server
// has started its successor from the installed binary, which is running
// and answering on the socket.
func TestSwapStartsTheSuccessor(t *testing.T) {
	dir := setup(t)
	bin := os.Getenv("INOUT_BIN")
	var calls atomic.Int32
	u := &updater{
		url:        "https://releases.example",
		dest:       bin,
		statePath:  paths.UpdateState(),
		logPath:    paths.UpdateLog(),
		run:        installs("v9.9.9", &calls),
		protocolOf: binaryProtocol,
		first:      10 * time.Millisecond,
		every:      time.Hour,
		poll:       5 * time.Millisecond,
		quiet:      time.Minute,
	}
	t.Cleanup(func() {
		// The successor: shut down, then anything of this test's left killed.
		if nc, err := net.DialTimeout("unix", paths.Socket(), time.Second); err == nil {
			enc := protocol.NewEncoder(nc)
			enc.Send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
			enc.Send(protocol.Message{Type: protocol.TypeShutdown})
			nc.SetReadDeadline(time.Now().Add(5 * time.Second))
			dec := protocol.NewDecoder(nc)
			for {
				if _, err := dec.Next(); err != nil {
					break
				}
			}
			nc.Close()
		}
		killHolders(dir)
	})
	done := make(chan error, 1)
	go func() { done <- run(context.Background(), paths.Socket(), testSettings, "v0.1.0", withUpdater(u)) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the server didn't swap itself")
	}
	// The successor is the test build, which says its build in welcome.
	var nc net.Conn
	eventually(t, 10*time.Second, "the successor to answer", func() bool {
		var err error
		nc, err = net.Dial("unix", paths.Socket())
		return err == nil
	})
	c := newTestClient(t, nc)
	c.hello()
	if b, err := os.ReadFile(paths.ServerLog()); err != nil || !strings.Contains(string(b), "listening on") {
		t.Errorf("server log: %v\n%s", err, b)
	}
}
