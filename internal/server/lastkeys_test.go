package server

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// These tests are about what the user types as the server restarts: whatever the
// window managed to send reaches the program, and nothing that won't answer
// holds the restart up.

// socketClient is pipeClient over a real socket, of which one way can be
// closed.
func socketClient(t *testing.T, srv *Server) *testClient {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ends [2]net.Conn
	for i, fd := range fds {
		f := os.NewFile(uintptr(fd), "socketpair")
		ends[i], err = net.FileConn(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	if !srv.addClient(ends[1]) {
		t.Fatal("the server refused a client")
	}
	return newTestClient(t, ends[0])
}

// socketWindow is projectWindow with its window on a real socket.
func socketWindow(t *testing.T) (*Server, map[string]string, *testClient) {
	t.Helper()
	srv, _, ids, first := projectWindow(t)
	first.conn.Close()
	eventually(t, 5*time.Second, "the first window to go", func() bool { return len(srv.clientsNow()) == 0 })
	c := socketClient(t, srv)
	c.hello()
	return srv, ids, c
}

// keysFile opens a tab in c's window that writes every key it's sent to a
// file, and gives the tab and the file once it's reading.
func keysFile(t *testing.T, c *testClient, dir string) (tab, file string) {
	t.Helper()
	file = filepath.Join(dir, "keys")
	tab = c.newTab("command", "sh", "-c", "stty raw -echo; echo ready; exec cat > '"+file+"'")
	c.show(tab, 80, 24, tab)
	c.waitScreen(tab, "ready", func(rows []string) bool { return hasRow(rows, "ready") })
	return tab, file
}

// restarter is a connection that asks for a restart as inout restart does:
// it says hello, shows nothing, and waits to be closed.
func restarter(t *testing.T) *testClient {
	t.Helper()
	c := dial(t)
	c.hello()
	return c
}

// keysAhead is how many keys the test below has on their way at most. A
// holder keeps 64 for its program and drops any more, restart or not, and on a
// busy Mac the holder or the program can go that long without a turn.
const keysAhead = 64

// A window typing all through a restart stops when it sees its connection
// end, as the real one does. Every key it had sent by then arrives.
func TestKeysTypedAsTheServerRestartsArrive(t *testing.T) {
	for i := range 5 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			dir := setup(t)
			srv := runServer(t, dir)
			c := dial(t)
			c.hello()
			tab, file := keysFile(t, c, dir)
			r := restarter(t)

			ended := make(chan struct{})
			go func() {
				for range c.msgs {
				}
				close(ended)
			}()
			arrived := func() int {
				fi, err := os.Stat(file)
				if err != nil {
					return 0
				}
				return int(fi.Size())
			}
			sent := make(chan int)
			go func() {
				n := 0
				defer func() { c.conn.Close(); sent <- n }()
				for {
					select {
					case <-ended:
						return
					default:
					}
					if n-arrived() >= keysAhead {
						time.Sleep(time.Millisecond)
						continue
					}
					if c.enc.Send(protocol.Message{Type: protocol.TypeKey, Tab: tab, Key: &protocol.Key{Text: "k", Code: 'k'}}) != nil {
						return
					}
					n++
					time.Sleep(200 * time.Microsecond)
				}
			}()
			time.Sleep(100 * time.Millisecond)
			r.send(protocol.Message{Type: protocol.TypeRestart})
			n := <-sent
			waitRun(t, srv)
			// The holder and cat may still be writing.
			for end := time.Now().Add(10 * time.Second); arrived() != n && time.Now().Before(end); {
				time.Sleep(20 * time.Millisecond)
			}
			if got := arrived(); got != n {
				t.Errorf("%d of the %d keys sent arrived", got, n)
			}
		})
	}
}

// Keys the server had read but not yet passed on, as the tab was busy for a
// moment, arrive too.
func TestKeysWaitingForATabArriveBeforeItIsLetGo(t *testing.T) {
	srv, ids, c := socketWindow(t)
	c.show(ids["b1"], 80, 24, ids["b1"])
	c.took()
	release := held(t, srv, ids["b1"])
	var ran atomic.Int32
	for range 100 {
		if !srv.input(ids["b1"], "a test's key", func(*tabInput) { ran.Add(1) }) {
			t.Fatal("the tab isn't taking input")
		}
	}
	c.closesAtEnd()
	time.AfterFunc(100*time.Millisecond, release)
	srv.takeLastKeys()
	if n := ran.Load(); n != 100 {
		t.Errorf("%d of the 100 waiting were passed on", n)
	}
}

// closesAtEnd has the window close its connection when it sees it end, as
// the real one does.
func (c *testClient) closesAtEnd() {
	go func() {
		for range c.msgs {
		}
		c.conn.Close()
	}()
}

// A window that never closes its end, a tab that's stuck, a Claude session
// listening for deliveries and the connection that asked don't hold a
// restart up.
func TestNothingHoldsUpARestart(t *testing.T) {
	t.Run("a window and a watcher that stay", func(t *testing.T) {
		dir := setup(t)
		srv := runServer(t, dir)
		c := dial(t)
		c.hello()
		tab, _ := keysFile(t, c, dir)
		callsFrom(t, programOf(t, tab))
		w := dial(t)
		args, _ := json.Marshal(map[string]string{"session": "s"})
		w.send(protocol.Message{Type: protocol.TypeCall, ID: "w", Op: "deliveries-watch", Caller: tab, Args: args})
		w.next("watching", isType(typeWatching))
		asTheUser()
		r := restarter(t)
		start := time.Now()
		r.send(protocol.Message{Type: protocol.TypeRestart})
		waitRun(t, srv)
		if took := time.Since(start); took > lastKeysWait+2*time.Second {
			t.Errorf("the restart took %v", took)
		}
	})
	t.Run("only a watcher and the one that asked", func(t *testing.T) {
		dir := setup(t)
		srv := runServer(t, dir)
		c := dial(t)
		c.hello()
		tab, _ := keysFile(t, c, dir)
		callsFrom(t, programOf(t, tab))
		w := dial(t)
		args, _ := json.Marshal(map[string]string{"session": "s"})
		w.send(protocol.Message{Type: protocol.TypeCall, ID: "w", Op: "deliveries-watch", Caller: tab, Args: args})
		w.next("watching", isType(typeWatching))
		c.closesAtEnd()
		asTheUser()
		r := restarter(t)
		start := time.Now()
		r.send(protocol.Message{Type: protocol.TypeRestart})
		waitRun(t, srv)
		if took := time.Since(start); took >= lastKeysWait {
			t.Errorf("the restart took %v, so it waited for one of them", took)
		}
	})
	t.Run("a stuck tab", func(t *testing.T) {
		srv, ids, c := socketWindow(t)
		c.show(ids["b1"], 80, 24, ids["b1"])
		c.took()
		held(t, srv, ids["b1"])
		for srv.input(ids["b1"], "a test's key", func(*tabInput) {}) { // until its queue is full
		}
		c.closesAtEnd()
		start := time.Now()
		srv.takeLastKeys()
		if took := time.Since(start); took > lastKeysWait+time.Second {
			t.Errorf("letting go took %v", took)
		}
	})
}

// The one that asked for the restart hears its end only once the tabs have
// been let go of and saved, as inout restart takes that for the server
// having stopped.
func TestTheOneThatAskedHearsLast(t *testing.T) {
	srv, ids, c := socketWindow(t)
	c.show(ids["b1"], 80, 24, ids["b1"])
	c.took()
	r := socketClient(t, srv)
	r.hello()
	c.closesAtEnd()
	srv.takeLastKeys()
	timeout := time.After(200 * time.Millisecond)
	for {
		select {
		case _, ok := <-r.msgs:
			if !ok {
				t.Fatal("it was told before the tabs were let go of")
			}
		case <-timeout:
			return
		}
	}
}
