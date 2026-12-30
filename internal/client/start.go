package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	begin "github.com/AaronMachin/inout/internal/starting"
)

// waitedFor is how long a server that then exits must have run for it to
// have been waiting on an old one's lock, rather than broken. It waits 5 s.
const waitedFor = 2 * time.Second

// ErrNotStarted is Connect's error when no server answered and, for the reason
// it gives, none was started.
var ErrNotStarted = errors.New("no server was started")

type sparingKey struct{}

// Sparing is ctx for a Connect that is one of many tries, by a window that has
// found no server for a while. It starts one only if start is true, and not
// while another holds the lock: that one is stopping or still starting, and
// the new one could only wait for it.
func Sparing(ctx context.Context, start bool) context.Context {
	return context.WithValue(ctx, sparingKey{}, start)
}

// spared is why ctx's Connect starts no server now, nil when it may.
func spared(ctx context.Context) error {
	start, sparing := ctx.Value(sparingKey{}).(bool)
	switch {
	case !sparing:
		return nil
	case !start:
		return fmt.Errorf("%w: one was tried a short while ago", ErrNotStarted)
	case locked(paths.Socket() + ".lock"):
		return fmt.Errorf("%w: another is stopping or starting", ErrNotStarted)
	}
	return nil
}

// locked is whether a server holds the lock file at path (see lockServer in
// internal/server).
func locked(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
		return errors.Is(err, syscall.EWOULDBLOCK)
	}
	syscall.Flock(int(f.Fd()), syscall.LOCK_UN) // closing isn't enough: see lockServer
	return false
}

// startAndDial starts a server, unless one answers by the time it looks,
// and connects to it, retrying for startWait while it comes up. A server
// gives up when an old one takes too long to stop, so then another is
// started, and the first time that happens it gets a startWait of its own.
// starting is called before it starts one, and slow when macOS holds up the
// start.
func startAndDial(ctx context.Context, starting, slow func()) (*Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Another app may have started one since we last tried.
	c, err := dialHello(ctx)
	if err == nil || !isNoServer(err) {
		return c, err
	}
	if err := spared(ctx); err != nil {
		return nil, err
	}
	starting()
	exited, err := startServer(ctx, slow)
	if err != nil {
		return nil, err
	}
	started, again := time.Now(), false
	deadline := started.Add(startWait)
	for {
		c, err := dialHello(ctx)
		if err == nil || !isNoServer(err) {
			return c, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("started a server but it didn't answer within %v (see %s)", startWait, paths.ServerLog())
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-exited:
			exited = nil // a nil channel is never ready: it's looked at once
			if time.Since(started) < waitedFor {
				continue
			}
			if exited, err = startServer(ctx, slow); err != nil {
				return nil, err
			}
			started = time.Now()
			if !again {
				again, deadline = true, started.Add(startWait)
			}
		case <-time.After(30 * time.Millisecond):
		}
	}
}

// serverBinary is the binary a new server is started from: INOUT_BIN when set
// (the tests', and how a build is chosen), otherwise this executable.
func serverBinary() (string, error) {
	if bin := os.Getenv("INOUT_BIN"); bin != "" {
		return bin, nil
	}
	return os.Executable()
}

// startServer starts a server from serverBinary. exited is closed when it
// exits. slow is called when macOS holds up the start, which ends with ctx.
func startServer(ctx context.Context, slow func()) (exited <-chan struct{}, err error) {
	bin, err := serverBinary()
	if err != nil {
		return nil, err
	}
	return runServer(bin, begin.Watch{Held: slow, Stop: ctx.Done()})
}

// StartServer runs `<bin> server` detached: its own session, stdin
// /dev/null, output appended to the server log. A stale socket file is left
// for the server, which removes it when nothing answers on it. If another app
// starts a server at the same moment, whichever second one finds the
// socket answering exits at once. A server swapping itself for a new build
// uses it to start its successor.
func StartServer(bin string) error {
	_, err := runServer(bin, begin.Watch{})
	return err
}

// runServer is StartServer, with a channel that's closed when the server
// exits.
func runServer(bin string, w begin.Watch) (exited <-chan struct{}, err error) {
	if err := os.MkdirAll(filepath.Dir(paths.ServerLog()), 0o700); err != nil {
		return nil, err
	}
	run, err := begin.Program(func() (*exec.Cmd, error) {
		return begin.Detached(paths.ServerLog(), nil, bin, "server")
	}, w)
	if err != nil {
		return nil, fmt.Errorf("starting the server: %w", err)
	}
	return run.Exited, nil
}
