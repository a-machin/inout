package client

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
)

// waitedFor is how long a server that then exits must have run for it to
// have been waiting on an old one's lock, rather than broken. It waits 5 s.
const waitedFor = 2 * time.Second

// startAndDial starts a server, unless one answers by the time it looks,
// and connects to it, retrying for startWait while it comes up. A server
// gives up when an old one takes too long to stop, so then another is
// started, and the first time that happens it gets a startWait of its own.
// starting is called before it starts one.
func startAndDial(ctx context.Context, starting func()) (*Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Another app may have started one since we last tried.
	c, err := dialHello(ctx)
	if err == nil || !isNoServer(err) {
		return c, err
	}
	starting()
	exited, err := startServer()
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
			if exited, err = startServer(); err != nil {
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
// exits.
func startServer() (exited <-chan struct{}, err error) {
	bin, err := serverBinary()
	if err != nil {
		return nil, err
	}
	return runServer(bin)
}

// StartServer runs `<bin> server` detached: its own session, stdin
// /dev/null, output appended to the server log. A stale socket file is left
// for the server, which removes it when nothing answers on it. If another app
// starts a server at the same moment, whichever second one finds the
// socket answering exits at once. A server swapping itself for a new build
// uses it to start its successor.
func StartServer(bin string) error {
	_, err := runServer(bin)
	return err
}

// runServer is StartServer, with a channel that's closed when the server
// exits.
func runServer(bin string) (exited <-chan struct{}, err error) {
	if err := os.MkdirAll(filepath.Dir(paths.ServerLog()), 0o700); err != nil {
		return nil, err
	}
	// A file, never a pipe: a server writing to a pipe nobody reads would
	// die of SIGPIPE once this app closed it.
	logFile, err := os.OpenFile(paths.ServerLog(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	defer logFile.Close()
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		return nil, err
	}
	defer devNull.Close()
	cmd := exec.Command(bin, "server")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devNull, logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting the server: %w", err)
	}
	gone := make(chan struct{})
	go func() {
		cmd.Wait() // reap it if it exits while we are still running
		close(gone)
	}()
	return gone, nil
}
