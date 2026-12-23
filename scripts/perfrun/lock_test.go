package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestHoldKeepsTheLockWhileItsCommandRuns(t *testing.T) {
	t.Setenv(holdsEnv, "")
	dir := t.TempDir()
	lock, up, done := filepath.Join(dir, "lock"), filepath.Join(dir, "up"), filepath.Join(dir, "done")
	code := make(chan int, 1)
	go func() {
		code <- hold(lock, []string{"/bin/sh", "-c", `[ "$INOUT_TIMING_HOLDS" = 1 ] || exit 9; touch "$0"; until [ -e "$1" ]; do sleep 0.05; done; exit 7`, up, done})
	}()
	for end := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(up); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the command never started")
		}
	}
	f, err := os.Open(lock)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		t.Error("the lock was free while the command ran")
	}
	if err := os.WriteFile(done, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := <-code; got != 7 {
		t.Errorf("exit code %d, want the command's 7", got)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Errorf("the lock is still held: %v", err)
	}
}

// scripts/test waits for the lock a timing takes, for as long as is said here.
func TestScriptsTestLooksAtTheSameLock(t *testing.T) {
	b, err := os.ReadFile("../test")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"INOUT_TEST_TIMING_LOCK:-" + timingLock + "}", "INOUT_TEST_TIMING_WAIT:-2700}"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("scripts/test has no %q", want)
		}
	}
	if testsWait != 2700*time.Second {
		t.Errorf("testsWait is %v", testsWait)
	}
}

const holdChildEnv = "PERF_HOLD_CHILD"

// TestHoldChild is the hold that TestStoppingAHoldStopsWhatItsScriptRuns
// stops.
func TestHoldChild(t *testing.T) {
	dir := os.Getenv(holdChildEnv)
	if dir == "" {
		t.Skip("TestStoppingAHoldStopsWhatItsScriptRuns runs this")
	}
	// A script whose own program takes a moment to tidy up, as scripts/perf does.
	hold(filepath.Join(dir, "lock"), []string{"/bin/sh", "-c",
		`sh -c 'trap "sleep 0.5; touch $0/tidied; exit" TERM; touch $0/up; while :; do sleep 0.05; done' "$0"; echo not reached`, dir})
}

func TestStoppingAHoldStopsWhatItsScriptRuns(t *testing.T) {
	dir := t.TempDir()
	there := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(time.Minute); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("waited a minute for %s", what)
			}
		}
	}
	child := exec.Command(os.Args[0], "-test.run=^TestHoldChild$")
	child.Env = append(os.Environ(), holdChildEnv+"="+dir, holdsEnv+"=")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	until("the script's program", func() bool { return there("up") })
	child.Process.Signal(syscall.SIGTERM)
	child.Wait()
	f, err := os.Open(filepath.Join(dir, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	until("the lock", func() bool { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil })
	if !there("tidied") {
		t.Error("the lock went before the script's program had tidied up")
	}
}

// Something a hold's command leaves running doesn't keep the lock.
func TestAHoldThatEndsLetsTheLockGo(t *testing.T) {
	t.Setenv(holdsEnv, "")
	lock := filepath.Join(t.TempDir(), "lock")
	pid := lock + ".pid"
	if code := hold(lock, []string{"/bin/sh", "-c", `sleep 60 >/dev/null 2>&1 & echo $! > "$0"`, pid}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	b, _ := os.ReadFile(pid)
	left, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Kill(left, syscall.SIGKILL)
	if err := syscall.Kill(left, 0); err != nil {
		t.Fatalf("nothing was left running: %v", err)
	}
	f, err := os.Open(lock)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Errorf("the lock is still held: %v", err)
	}
}
