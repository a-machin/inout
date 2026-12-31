// Package client is the app's side of the server's socket: it connects,
// starting the server if none runs, and swaps a server from another build for
// this one without touching any tab.
package client

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/version"
)

const (
	// startWait is how long Connect keeps trying a server it has just
	// started; a busy Mac can take seconds.
	startWait = 10 * time.Second
	// goneWait is how long a restarting server has to stop. Its plugins may
	// take 4 s of it (twice plugin.ShutdownWait) before it lets go of its
	// tabs, and a busy Mac makes all of that slower.
	goneWait = 10 * time.Second
	// helloWait is how long a server has to answer hello.
	helloWait = 5 * time.Second
)

// refusedWait is how long Connect keeps trying a server that refuses its
// hello (it speaks another protocol). A server that has just installed an
// update which speaks a new one swaps itself the moment its last window
// goes, so reopening InOut straight after finds the old server stopping.
// A variable so tests can shorten it.
var refusedWait = 5 * time.Second

// Conn is a connection to the server after hello and welcome.
type Conn struct {
	nc       net.Conn
	enc      *protocol.Encoder
	dec      *protocol.Decoder
	build    string // the server's build, from welcome
	needsYou string // the tab waiting longest on A, from welcome
	light    bool   // a pair of themes shows its light side, from welcome
	active   bool   // the server takes active messages, from welcome
	find     bool   // and find messages
	finished bool   // and finished messages
	splits   bool   // and keeps splits
	shows    string // why the window can only show things, from welcome
	msgs     chan protocol.Message
}

// NeedsYou is the tab that was waiting longest on A when the connection was
// made, from the server's welcome, or "".
func (c *Conn) NeedsYou() string { return c.needsYou }

// Light says a light and dark pair of themes shows its light side, as of the
// server's welcome.
func (c *Conn) Light() bool { return c.light }

// TakesActive says the server understands active messages.
func (c *Conn) TakesActive() bool { return c.active }

// TakesFind says the server understands find messages.
func (c *Conn) TakesFind() bool { return c.find }

// TakesFinished says the server understands finished messages.
func (c *Conn) TakesFinished() bool { return c.finished }

// TakesSplits says the server keeps splits.
func (c *Conn) TakesSplits() bool { return c.splits }

// ShowsOnly is why this window can only show things, "" when it can do them all.
func (c *Conn) ShowsOnly() string { return c.shows }

// AnswersNew says the server answers a new message with the tab it made:
// one of this build does, and there's no telling with another.
func (c *Conn) AnswersNew() bool { return c.build == version.Version }

// Send sends a message to the server.
func (c *Conn) Send(m protocol.Message) error { return c.enc.Send(m) }

// Messages delivers what the server sends after welcome (tabs, screens,
// errors). The channel is closed when the connection ends: the server went
// away, a message couldn't be read, or Close was called.
func (c *Conn) Messages() <-chan protocol.Message { return c.msgs }

// Close ends the connection; Messages is then closed.
func (c *Conn) Close() error { return c.nc.Close() }

// What Connect may be waiting for, in words for the loading screen.
const (
	SaysStarting = "Starting InOut"
	SaysStopping = "Waiting for the old InOut to stop"
	SaysNew      = "Starting the new InOut"

	saysRunning = "Your sessions keep running"
	saysSlow    = "This computer is slow to start it. InOut is still trying"
)

// Connect connects to the server, starting one if nothing answers. A server
// from another build than this one is asked to restart and replaced; its
// tabs' programs keep running throughout.
func Connect(ctx context.Context) (*Conn, error) { return ConnectSaying(ctx, func(string, string) {}) }

// ConnectSaying is Connect, telling say what it's about to wait for, and
// what to add to that.
func ConnectSaying(ctx context.Context, say func(what, more string)) (*Conn, error) {
	starting := func() { say(SaysStarting, "") }
	c, err := startAndDial(ctx, starting, func() { say(SaysStarting, saysSlow) })
	deadline := time.Now().Add(refusedWait)
	// Once refused, the server is on its way out, and a later try can as
	// well find it hanging up, so any failure is waited out.
	refused := errors.As(err, new(errRefused))
	if refused {
		say(SaysStopping, saysRunning)
	}
	for refused && err != nil && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		c, err = startAndDial(ctx, starting, func() { say(SaysStarting, saysSlow) })
	}
	if err != nil {
		return nil, err
	}
	if c.build == version.Version || c.shows != "" || !canReplace(ctx, c.build) {
		go c.read()
		return c, nil
	}
	// A server from another build, and the binary we'd start in its place is
	// this build. Swap it, once.
	say(SaysStopping, saysRunning)
	err = c.restartAndWait()
	c.Close()
	if err != nil {
		return nil, err
	}
	say(SaysNew, saysRunning)
	ctx = context.WithValue(ctx, sparingKey{}, nil) // it has just stopped one
	c, err = startAndDial(ctx, func() {}, func() { say(SaysNew, saysSlow) })
	if err != nil {
		return nil, err
	}
	if c.build != version.Version {
		got := c.build
		c.Close()
		return nil, fmt.Errorf("the server that started is build %q, not %q", got, version.Version)
	}
	go c.read()
	return c, nil
}

// canReplace reports whether the binary that would start a new server is
// this app's own build. If not (an old window left running after an
// install), replacing the server would start the newer build again, so the
// app uses the server it found; the wire version check still guards
// compatibility.
func canReplace(ctx context.Context, serverBuild string) bool {
	bin, err := serverBinary()
	if err != nil {
		log.Printf("client: server is build %q, this is %q; not replacing it: %v", serverBuild, version.Version, err)
		return false
	}
	out, err := exec.CommandContext(ctx, bin, "version").Output()
	if err != nil {
		log.Printf("client: server is build %q, this is %q; not replacing it: %s version: %v", serverBuild, version.Version, bin, err)
		return false
	}
	if got := strings.TrimSpace(string(out)); got != version.Version {
		log.Printf("client: server is build %q, this is %q, and %s is build %q; using the running server", serverBuild, version.Version, bin, got)
		return false
	}
	return true
}

// Restart asks a running server to restart (every tab's program keeps
// running) and waits for it to stop. It reports false, having done
// nothing, when no server is running.
func Restart(ctx context.Context) (bool, error) {
	c, err := dialHello(ctx)
	if err != nil {
		if isNoServer(err) {
			return false, nil
		}
		return false, err
	}
	defer c.Close()
	return true, c.restartAndWait()
}

// restartAndWait sends restart and waits for the server to close this
// connection, which it does only once it has let go of every tab and saved
// them. The connection is this caller's own, so a successor server started
// meanwhile (by a window reconnecting) can't be mistaken for the old one.
func (c *Conn) restartAndWait() error {
	if err := c.Send(protocol.Message{Type: protocol.TypeRestart}); err != nil {
		return err
	}
	c.nc.SetReadDeadline(time.Now().Add(goneWait))
	for {
		_, err := c.dec.Next()
		var ne net.Error
		switch {
		case err == nil:
			continue // a tabs or screen message on its way out
		case errors.As(err, &ne) && ne.Timeout():
			return fmt.Errorf("the server didn't stop within %v", goneWait)
		default:
			return nil // the server closed the connection
		}
	}
}

// errRefused is a server answering hello with an error: it speaks another
// protocol.
type errRefused struct{ text string }

// ErrNoWindow is a server that gives this program no window, and why. Asking
// again gets the same.
type ErrNoWindow struct{ text string }

func (e ErrNoWindow) Error() string { return e.text }

func (e errRefused) Error() string { return "the server refused hello: " + e.text }

// errNoServer wraps a failure to reach the socket, as opposed to a server
// that answered badly.
type errNoServer struct{ err error }

func (e errNoServer) Error() string { return e.err.Error() }
func (e errNoServer) Unwrap() error { return e.err }

// Is makes errors.Is(err, ErrNoServer) true for Connect and Restart too.
func (e errNoServer) Is(target error) bool { return target == ErrNoServer }

func isNoServer(err error) bool { return errors.As(err, new(errNoServer)) }

// dialHello connects and says hello, returning once the server's welcome
// arrives. It does not start reading Messages.
func dialHello(ctx context.Context) (*Conn, error) {
	d := net.Dialer{Timeout: time.Second}
	nc, err := d.DialContext(ctx, "unix", paths.Socket())
	if err != nil {
		return nil, errNoServer{err}
	}
	c := &Conn{nc: nc, enc: protocol.NewEncoder(nc), msgs: make(chan protocol.Message, 256)}
	if err := c.handshake(ctx); err != nil {
		nc.Close()
		return nil, err
	}
	return c, nil
}

// handshake sends hello and waits for welcome. A server that answers with an
// error (a different protocol version) gives that error back.
func (c *Conn) handshake(ctx context.Context) error {
	stop := context.AfterFunc(ctx, func() { c.nc.Close() })
	defer stop()
	c.nc.SetDeadline(time.Now().Add(helloWait))
	defer c.nc.SetDeadline(time.Time{})
	if err := c.Send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version, Build: version.Version, TakesTabChanges: true, TakesActs: true, TakesAsks: true, MarksRead: true,
		Front: &protocol.Front{URL: os.Getenv("WARP_FOCUS_URL"), App: os.Getenv("__CFBundleIdentifier")}}); err != nil {
		return err
	}
	dec := protocol.NewDecoder(c.nc)
	c.dec = dec
	for {
		m, err := dec.Next()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("waiting for the server's welcome: %w", err)
		}
		switch m.Type {
		case protocol.TypeWelcome:
			c.build, c.needsYou, c.active, c.find, c.finished = m.Build, m.NeedsYou, m.TakesActive, m.TakesFind, m.TakesFinished
			c.light, c.shows = m.Light, m.ShowsOnly
			c.splits = m.TakesSplits
			return nil
		case protocol.TypeError:
			if m.NoWindow {
				return ErrNoWindow{m.Text}
			}
			return errRefused{m.Text}
		}
	}
}

// read passes the server's messages on until the connection ends, and then
// closes this end too: a server that's restarting reads what was sent until
// it does. Anything sent after that fails.
func (c *Conn) read() {
	defer close(c.msgs)
	defer c.nc.Close()
	var lists protocol.TabLists
	for {
		m, err := c.dec.Next()
		if err != nil {
			return
		}
		c.msgs <- lists.Whole(m)
	}
}
