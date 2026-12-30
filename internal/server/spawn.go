package server

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/holderbin"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/starting"
)

// spawnWait is how long SpawnHolder waits for a new holder's socket. A busy
// Mac starting many shells at once (Reload all) can take seconds, and a tab
// whose holder misses it is lost.
const spawnWait = 10 * time.Second

// SpawnHolder starts a holder for tab id running argv in cwd, detached from
// the server (its own session, stdin /dev/null, output to the tab's holder
// log), and returns once its socket is there. The holder is the small one this
// build carries when that's ready, or else inout itself: INOUT_BIN when set,
// otherwise this executable.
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

	self, err := os.Executable()
	bin := cmp.Or(os.Getenv("INOUT_BIN"), self)
	if bin == "" {
		return 0, err
	}
	logPath := paths.HolderLog(id)
	args := []string{"hold", "--id", id, "--cols", strconv.Itoa(cols), "--rows", strconv.Itoa(rows),
		"--cwd", cwd, "--server-socket", paths.Socket(), "--"}
	args = append(args, argv...)
	if small := smallHolder(bin, self); small != "" {
		from := append(slices.Clone(env), holderbin.FromEnv+"="+bin)
		pid, err := startHolder(id, logPath, append([]string{small}, args...), from, w)
		// Stuck, or slow, it may have the program running.
		if err == nil || errors.Is(err, starting.ErrStuck) || errors.Is(err, errHolderSlow) {
			return pid, err
		}
		stopped := errors.Is(err, errHolderStopped)
		if stopped && exists(paths.HolderExit(id)) {
			return pid, err // the program ran, and has ended
		}
		if bad := holderbin.Try(small); bad != nil {
			log.Printf("server: the small holder doesn't run, so inout holds later tabs itself: %v", bad)
			holderbin.Discard(small) // or inout would become it
		} else if stopped {
			return pid, err // it does run, so it may have started the program
		}
		log.Printf("server: inout holds tab %s itself: %v", id, err)
	}
	return startHolder(id, logPath, append([]string{bin}, args...), env, w)
}

// smallHolder is the small holder to start for a tab that inout bin would
// hold, "" for none. INOUT_BIN can be another build than this one, self, whose
// holder is then not the one to use. Swapped by tests.
var smallHolder = func(bin, self string) string {
	if bin != self {
		return ""
	}
	return installedHolder()
}

// installedHolder is a variable so tests can stand in for it.
var installedHolder = holderbin.Installed

// installSmallHolder writes and tries the small holder this build carries,
// away from the server's start. Tabs opened before it's ready are held by
// inout itself.
func installSmallHolder() {
	install := func() {
		if err := holderbin.Install(); err != nil {
			log.Printf("server: installing the small holder: %v", err)
		}
	}
	if holderbin.InPlace() {
		install() // now, so tabs started again after a reboot have it
		return
	}
	go install()
}

// errHolderStopped is a holder that ended before it had a socket.
var errHolderStopped = errors.New("stopped before it was ready")

// errHolderSlow is one that had no socket in time.
var errHolderSlow = errors.New("wasn't ready")

// startHolder starts argv, a holder for tab id, and returns its pid once its
// socket is there. env is as in spawnHolder.
func startHolder(id, logPath string, argv, env []string, w starting.Watch) (int, error) {
	socket := paths.HolderSocket(id)
	var all []string // nil for this process's own
	if len(env) > 0 {
		all = append(os.Environ(), env...)
	}
	run, err := starting.Program(func() (*exec.Cmd, error) { return starting.Detached(logPath, all, argv...) }, w)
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
			return 0, fmt.Errorf("the holder for tab %s %w after %v (see %s)", id, errHolderSlow, spawnWait, logPath)
		}
	}
	return run.Pid, nil
}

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
