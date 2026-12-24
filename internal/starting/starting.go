// Package starting starts a program that is to outlive the start, with a limit
// on how long macOS may take over it.
//
// Go starts a program by copying itself (fork), and the copy then becomes the
// program (exec). Go waits, for as long as it takes, to hear that the second
// step happened. Now and then a copy freezes between the two, and the wait
// never ends (see go.dev/issue/33565 and go.dev/issue/56784).
package starting

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"time"
)

// ErrStuck is a program that macOS never finished starting, though it was
// tried again where that was safe.
var ErrStuck = errors.New("macOS didn't start its program in time")

// Limits is how long each part of a start may take. The slowest of 37,224
// starts on a busy Mac took 1.2 s.
type Limits struct {
	Held time.Duration   // after this a start is held up, and nothing else should wait for it
	Try  []time.Duration // each try, before it's taken as frozen
	End  time.Duration   // for a try to end once its frozen copy has been killed
}

// Watch is what a caller may want of a start while it's held up.
type Watch struct {
	Held func()          // called once, when the start has been held up; nil for no one
	Stop <-chan struct{} // closed to give up on a start that is held up
}

// Running is a program that has started.
type Running struct {
	Pid    int
	Exited <-chan struct{} // closed once it has exited and been reaped
}

// hooks is what a start is made of, so that tests can stand in for macOS.
type hooks struct {
	begin  func(*exec.Cmd) error
	end    func(age time.Duration) []int
	limits Limits
}

var (
	hooksMu sync.Mutex
	current = hooks{
		begin:  (*exec.Cmd).Start,
		end:    func(age time.Duration) []int { return endFrozen(os.Getpid(), age, noteEnded) },
		limits: Limits{Held: 2 * time.Second, Try: []time.Duration{5 * time.Second, 10 * time.Second}, End: 2 * time.Second},
	}

	endedMu sync.Mutex
	ended   = map[int]bool{} // the frozen copies killed, by pid, until their start has seen it
)

func now() hooks {
	hooksMu.Lock()
	defer hooksMu.Unlock()
	return current
}

// StandIn is for tests: begin starts a program in place of macOS, end gives
// the pids of the frozen copies it killed, and l is the limits. A nil or zero
// one stays as it is. restore puts them back.
func StandIn(begin func(*exec.Cmd) error, end func() []int, l Limits) (restore func()) {
	hooksMu.Lock()
	defer hooksMu.Unlock()
	was := current
	if begin != nil {
		current.begin = begin
	}
	if end != nil {
		current.end = func(time.Duration) []int {
			pids := end()
			for _, pid := range pids {
				noteEnded(pid)
			}
			return pids
		}
	}
	if l.Try != nil {
		current.limits = l
	}
	return func() { hooksMu.Lock(); current = was; hooksMu.Unlock() }
}

// HeldAfter is how long a start takes before it counts as held up.
func HeldAfter() time.Duration { return now().limits.Held }

// Program starts the command that command makes. One that macOS doesn't finish
// starting in time is killed, and another is made and tried, but only when the
// first is known to be dead: a frozen copy never ran any of its program, so
// there are never two. command's files (Stdin, Stdout and Stderr) are closed
// here, once the start no longer needs them.
func Program(command func() (*exec.Cmd, error), w Watch) (*Running, error) {
	h := now()
	held := sync.OnceFunc(func() {
		if w.Held != nil {
			w.Held()
		}
	})
	for i, limit := range h.limits.Try {
		cmd, err := command()
		if err != nil {
			return nil, err
		}
		r, dead, err := h.try(cmd, limit, held, w.Stop)
		if !errors.Is(err, ErrStuck) {
			return r, err
		}
		stopping := false
		select {
		case <-w.Stop:
			stopping = true
		default:
		}
		if !dead || stopping || i == len(h.limits.Try)-1 {
			return nil, err
		}
		log.Printf("starting: macOS froze the start of %s, so it's tried again", cmd.Path)
	}
	return nil, ErrStuck
}

// try starts cmd once. dead is whether a try that was ErrStuck can't ever
// start now.
func (h hooks) try(cmd *exec.Cmd, limit time.Duration, held func(), stop <-chan struct{}) (r *Running, dead bool, err error) {
	began, done := time.Now(), make(chan error, 1)
	go func() {
		err := h.begin(cmd)
		// Not before: a start that hasn't got as far as copying them would
		// give the program whatever has their numbers next.
		closeFiles(cmd)
		done <- err
	}()
	late := time.NewTimer(limit)
	defer late.Stop()
	slow := time.NewTimer(min(h.limits.Held, limit))
	defer slow.Stop()
	var stopped <-chan struct{} // nil, so never ready, until it's held up
	for waiting := true; waiting; {
		select {
		case err := <-done:
			return started(cmd, err)
		case <-slow.C:
			held()
			stopped = stop
		case <-late.C:
			waiting = false
		case <-stopped:
			waiting = false
		}
	}
	// The copy was made at most a moment after the start began.
	waited := time.Since(began)
	pids := h.end(waited * 3 / 4)
	log.Printf("starting: %s hadn't started after %.1f s, and %d frozen copies of InOut were killed (%v)", cmd.Path, waited.Seconds(), len(pids), pids)
	select {
	case err := <-done:
		return started(cmd, err)
	case <-time.After(h.limits.End):
	}
	go func() { // should it start after all, nobody is waiting for it
		if <-done == nil {
			log.Printf("starting: %s started after it was given up on, so it was ended", cmd.Path)
			if a := cmd.SysProcAttr; a != nil && a.Setsid {
				syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // it leads its own process group
			}
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	return nil, false, ErrStuck
}

// started is cmd once its start has ended with err. A start whose copy was
// killed ends as a good one does.
func started(cmd *exec.Cmd, err error) (*Running, bool, error) {
	if err != nil {
		return nil, true, err
	}
	pid, exited := cmd.Process.Pid, make(chan struct{})
	go func() { cmd.Wait(); close(exited) }() // reap it while it's our child
	if wasEnded(pid) {
		<-exited
		return nil, true, ErrStuck
	}
	return &Running{Pid: pid, Exited: exited}, false, nil
}

func closeFiles(cmd *exec.Cmd) {
	var files []*os.File
	for _, f := range []any{cmd.Stdin, cmd.Stdout, cmd.Stderr} {
		if f, ok := f.(*os.File); ok && f != nil && !slices.Contains(files, f) {
			files = append(files, f)
			f.Close()
		}
	}
}

func noteEnded(pid int) {
	endedMu.Lock()
	defer endedMu.Unlock()
	ended[pid] = true
}

func wasEnded(pid int) bool {
	endedMu.Lock()
	defer endedMu.Unlock()
	was := ended[pid]
	delete(ended, pid)
	return was
}

// Detached is a command for Program: argv in a session of its own, with
// nothing to read, writing to the end of the file at logPath. A file, never a
// pipe: a program writing to a pipe whose reader has gone dies of SIGPIPE.
func Detached(logPath string, env []string, argv ...string) (*exec.Cmd, error) {
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		logFile.Close()
		return nil, fmt.Errorf("opening %s: %w", os.DevNull, err)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devNull, logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd, nil
}
