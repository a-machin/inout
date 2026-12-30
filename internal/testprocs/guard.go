package testprocs

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Run is one run of a test binary.
type Run struct {
	// Dir is the run's own folder. Its path is short, as holder sockets under
	// it must stay within macOS's 104 bytes. It is also TMPDIR, so t.TempDir
	// is inside it.
	Dir string
	// Worker is whether this is one of several a run is split over (Tests).
	Worker bool

	sweeper *exec.Cmd
	alive   io.Closer    // the sweeper's stdin: it reads its end when this process goes
	reached bytes.Buffer // what the sweeper says reached outside
}

// sweepEnv tells a test binary it is the sweeper for the folder it names.
const sweepEnv = "INOUT_TEST_SWEEP"

// Guard makes the run's folder and starts a second process that waits for
// this one to end, however it ends (a test timeout or a SIGKILL runs no
// cleanup of its own). It then stops every program started from the folder,
// and whatever those started, and removes the folder. So a test starts its
// holders, servers and plugins from a binary in Dir. Call it first in
// TestMain, and end TestMain with Exit.
//
// The run has a home folder of its own, and stand-ins on PATH for what reaches
// the clipboard, notifications, browser or Claude of whoever runs it: see
// keepIn. A program run by its full path isn't caught.
func Guard() *Run {
	if dir := os.Getenv(sweepEnv); dir != "" {
		signal.Ignore(os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		io.Copy(io.Discard, os.Stdin)
		lines := sweep(dir)
		fmt.Print(strings.Join(lines, "\n")) // last, as the run may be gone
		os.Exit(0)
	}
	takeInterrupts()
	if dir := os.Getenv(workerEnv); dir != "" {
		os.Unsetenv(workerEnv) // a program it starts isn't one
		os.Setenv("TMPDIR", dir)
		if err := keepIn(dir); err != nil { // not shared with the others
			panic(err)
		}
		return &Run{Dir: dir, Worker: true}
	}
	dir, err := os.MkdirTemp("/tmp", "io")
	if err != nil {
		panic(err)
	}
	r := &Run{Dir: dir}
	r.sweeper = exec.Command(os.Args[0])
	r.sweeper.Env = append(os.Environ(), sweepEnv+"="+dir)
	r.sweeper.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // a Ctrl-C isn't for it
	r.sweeper.Stdout = &r.reached
	stdin, err := r.sweeper.StdinPipe()
	if err == nil {
		err = r.sweeper.Start()
	}
	if err != nil {
		os.RemoveAll(dir)
		panic(err)
	}
	r.alive = stdin
	os.Setenv("TMPDIR", dir)
	if err := keepIn(dir); err != nil {
		panic(err) // the sweeper removes dir
	}
	return r
}

// takeInterrupts has Ctrl-C work in a run that was started with it ignored, as
// a shell starts a job in the background. Every program below would ignore it
// too, so a test that types it in a tab would fail.
func takeInterrupts() {
	if !signal.Ignored(os.Interrupt) {
		return
	}
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt)
	go func() {
		<-c
		os.Exit(130)
	}()
}

// Exit has the sweeper clean up, waits for it, and exits with code, or with a
// failure when a test reached outside.
func (r *Run) Exit(code int) {
	if r.Worker {
		os.Exit(sayReached(reached(r.Dir), code)) // the run it is part of has the sweeper
	}
	r.alive.Close()
	r.sweeper.Wait()
	os.Exit(sayReached(lines(r.reached.Bytes()), code))
}

// sweep stops what was started from dir until nothing is left, as a server
// may start a holder while it's being stopped, then removes dir. It gives what
// reached outside, which is only sure once nothing is running.
func sweep(dir string) []string {
	for range 50 {
		all := List()
		pids := startedFrom(dir, all)
		if len(all) > 0 && len(pids) == 0 { // an empty list is the kernel not saying
			break
		}
		for _, pid := range pids {
			syscall.Kill(-pid, syscall.SIGKILL) // its group, if it leads one
			syscall.Kill(pid, syscall.SIGKILL)
		}
		time.Sleep(20 * time.Millisecond)
	}
	all := reached(dir)
	workers, _ := filepath.Glob(filepath.Join(dir, "w[0-9]*"))
	for _, w := range workers {
		all = append(all, reached(w)...)
	}
	os.RemoveAll(dir)
	return all
}

// startedFrom is the processes whose program is in dir, and every process
// under one of them. Only the program counts, not its arguments: a Claude tab
// may have dir's name in its prompt.
func startedFrom(dir string, all []Proc) []int {
	in := func(path string) bool { // /tmp is a link to /private/tmp
		return strings.HasPrefix(strings.TrimPrefix(path, "/private"), dir+"/")
	}
	children := map[int][]int{}
	var pids []int
	for _, p := range all {
		children[p.PPID] = append(children[p.PPID], p.PID)
		if in(p.Program) || in(p.Command) {
			pids = append(pids, p.PID)
		}
	}
	seen := map[int]bool{}
	for i := 0; i < len(pids); i++ {
		if !seen[pids[i]] {
			seen[pids[i]] = true
			pids = append(pids, children[pids[i]]...)
		}
	}
	return pids
}
