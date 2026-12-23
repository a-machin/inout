package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestHoldKeepsTheLockWhileItsCommandRuns(t *testing.T) {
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
