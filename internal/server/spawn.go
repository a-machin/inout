package server

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/starting"
)

// spawnWait is how long SpawnHolder waits for a new holder's socket. A busy
// Mac starting many shells at once (Reload all) can take seconds, and a tab
// whose holder misses it is lost.
const spawnWait = 10 * time.Second

// SpawnHolder starts a holder for tab id running argv in cwd, detached from
// the server (its own session, stdin /dev/null, output to the tab's holder
// log), and returns once its socket is there. The binary is INOUT_BIN when
// set, otherwise this executable.
func SpawnHolder(id string, argv []string, cwd string, cols, rows int) error {
	_, err := spawnHolder(id, argv, cwd, cols, rows, nil, starting.Watch{})
	return err
}

// spawnHolder is SpawnHolder, also returning the holder's pid, which is
// its process group too. env (KEY=value) is added to the holder's
// environment, which its program inherits. w is told of a start macOS holds up
// (see starting.Program).
func spawnHolder(id string, argv []string, cwd string, cols, rows int, env []string, w starting.Watch) (int, error) {
	socket := paths.HolderSocket(id)
	if answers(socket) {
		return 0, fmt.Errorf("a holder for tab %s is already running", id)
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return 0, err
	}
	// What's left of an earlier holder for this tab: a socket nothing serves
	// and an exit file already dealt with.
	os.Remove(socket)
	os.Remove(paths.HolderExit(id))

	bin := os.Getenv("INOUT_BIN")
	if bin == "" {
		var err error
		if bin, err = os.Executable(); err != nil {
			return 0, err
		}
	}
	logPath := paths.HolderLog(id)
	args := []string{"hold", "--id", id, "--cols", strconv.Itoa(cols), "--rows", strconv.Itoa(rows),
		"--cwd", cwd, "--server-socket", paths.Socket(), "--"}
	args = append([]string{bin}, append(args, argv...)...)
	var all []string // nil for this process's own
	if len(env) > 0 {
		all = append(os.Environ(), env...)
	}
	run, err := starting.Program(func() (*exec.Cmd, error) { return starting.Detached(logPath, all, args...) }, w)
	if err != nil {
		return 0, err
	}

	// Wait for the socket file rather than connecting to it: a holder takes
	// the newest connection as its server, and a probe whose attach ran
	// after the real one would push the real one off.
	deadline := time.Now().Add(spawnWait)
	for !exists(socket) {
		select {
		case <-run.Exited:
			return 0, fmt.Errorf("the holder for tab %s %w (see %s)", id, errHolderStopped, logPath)
		case <-time.After(20 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			syscall.Kill(-run.Pid, syscall.SIGKILL) // the holder leads its own process group
			return 0, fmt.Errorf("the holder for tab %s wasn't ready after %v (see %s)", id, spawnWait, logPath)
		}
	}
	return run.Pid, nil
}

// errHolderStopped is a holder that ended before it had a socket.
var errHolderStopped = errors.New("stopped before it was ready")

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// answers reports whether something is listening on socket.
func answers(socket string) bool {
	nc, err := net.DialTimeout("unix", socket, 500*time.Millisecond)
	if err != nil {
		return false
	}
	nc.Close()
	return true
}
