package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

// timingLock is held while a build is being timed, and scripts/test waits for
// it. The system lets it go when its holder ends, however it ends.
const timingLock = "/tmp/inout-timing.lock"

// testsWait is how long scripts/test waits for a timing.
const testsWait = 45 * time.Minute

// tidyWait is the longest a stopped hold waits for its round to tidy up.
const tidyWait = 30 * time.Second

// holdsEnv tells a run that `scripts/perf hold` has the lock for it.
const holdsEnv = "INOUT_TIMING_HOLDS"

// lockTiming takes the lock at path and keeps it until this process ends or
// the file is closed. While another timing has it, it says so and waits.
func lockTiming(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_EX | syscall.LOCK_NB
	for tries := 0; ; {
		switch err := syscall.Flock(int(f.Fd()), how); {
		case err == nil:
			return f, nil
		case errors.Is(err, syscall.EWOULDBLOCK) && tries < 10: // scripts/test looking takes it for a moment
			tries++
			time.Sleep(50 * time.Millisecond)
		case errors.Is(err, syscall.EWOULDBLOCK):
			fmt.Fprintln(os.Stderr, "Another timing is going: waiting for it to end.")
			how = syscall.LOCK_EX
		case errors.Is(err, syscall.EINTR):
		default:
			f.Close()
			return nil, fmt.Errorf("locking %s: %w", path, err)
		}
	}
}

// hold runs a command with the lock held throughout, so nothing starts
// between the rounds of a comparison, and is its exit code. The command is
// told to stop when this is, or when what started this has gone.
func hold(path string, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: scripts/perf hold <command> [its arguments]")
		return 2
	}
	parent := os.Getppid()
	cmd := exec.Command(args[0], args[1:]...)
	if os.Getenv(holdsEnv) == "" { // else it's inside a hold that has it
		lock, err := lockTiming(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, "perf:", err)
			return 1
		}
		defer func() {
			// For every copy: something the command left running has one.
			syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
			lock.Close()
		}()
		// The command has it too, so if this is killed the lock stays until
		// the round it was in has ended.
		cmd.ExtraFiles = []*os.File{lock}
	}
	stop := make(chan os.Signal, 1) // not before, or it couldn't be stopped while it waits
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGHUP)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // a script's own programs are told to stop with it
	cmd.Env = append(os.Environ(), holdsEnv+"=1")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "perf:", err)
		return 1
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	stopped := false
	end := func() {
		stopped = true
		syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
	long := time.After(testsWait)
	look := time.NewTicker(time.Second)
	defer look.Stop()
	for {
		select {
		case <-done:
			// A script told to stop ends before the round it was running has
			// tidied up, which the lock is kept for.
			for until := time.Now().Add(tidyWait); stopped && time.Now().Before(until) && syscall.Kill(-cmd.Process.Pid, 0) == nil; {
				time.Sleep(50 * time.Millisecond)
			}
			if code := cmd.ProcessState.ExitCode(); code >= 0 {
				return code
			}
			return 1
		case <-stop:
			end()
		case <-long:
			fmt.Fprintf(os.Stderr, "This hold is %v old: test runs that were waiting for it start now, so check the load of what's still to come.\n", testsWait)
		case <-look.C:
			if os.Getppid() != parent {
				end()
			}
		}
	}
}
