package starting

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// short is limits for a start that is stuck on purpose.
var short = Limits{Held: 20 * time.Millisecond, Try: []time.Duration{50 * time.Millisecond, 30 * time.Second}, End: 20 * time.Second}

// appends is a command that writes a line to file each time it runs.
func appends(file string) func() (*exec.Cmd, error) {
	return func() (*exec.Cmd, error) {
		return Detached(filepath.Join(filepath.Dir(file), "log"), nil, "/bin/sh", "-c", "echo ran >> "+file)
	}
}

func runs(t *testing.T, file string) int {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(b), "ran")
}

// frozenOnce stands in for a macOS that freezes the first copy: killing it
// ends the start, which then looks like a good one, of a program that is dead.
func frozenOnce(t *testing.T) (tries *atomic.Int64) {
	t.Helper()
	tries = new(atomic.Int64)
	kill, pid := make(chan struct{}), make(chan int, 1)
	t.Cleanup(StandIn(func(cmd *exec.Cmd) error {
		if tries.Add(1) > 1 {
			return cmd.Start()
		}
		<-kill
		cmd.Path, cmd.Args = "/bin/sh", []string{"sh", "-c", "kill -9 $$"}
		err := cmd.Start()
		pid <- cmd.Process.Pid
		return err
	}, nil, short))
	hooksMu.Lock()
	current.end = func(time.Duration) []int {
		close(kill)
		p := <-pid
		noteEnded(p)
		return []int{p}
	}
	hooksMu.Unlock()
	return tries
}

func TestAProgramStarts(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ran")
	r, err := Program(appends(file), Watch{Held: func() { t.Error("said to be held up") }})
	if err != nil {
		t.Fatal(err)
	}
	<-r.Exited
	if n := runs(t, file); n != 1 || r.Pid == 0 {
		t.Errorf("ran %d times, pid %d", n, r.Pid)
	}
}

func TestAProgramThatIsntThereSaysSo(t *testing.T) {
	_, err := Program(func() (*exec.Cmd, error) { return exec.Command("/none/such"), nil }, Watch{})
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("got %v", err)
	}
}

// A copy that froze is killed, and the program is started again, once.
func TestAFrozenStartIsTriedAgain(t *testing.T) {
	tries := frozenOnce(t)
	file, held := filepath.Join(t.TempDir(), "ran"), 0
	r, err := Program(appends(file), Watch{Held: func() { held++ }})
	if err != nil {
		t.Fatal(err)
	}
	<-r.Exited
	if n := runs(t, file); n != 1 || tries.Load() != 2 || held != 1 {
		t.Errorf("ran %d times in %d tries, said to be held up %d times; want 1, 2 and 1", n, tries.Load(), held)
	}
}

// With no copy to be sure of having killed, it isn't tried again: the first
// could still start. When it does, it's ended.
func TestAStartThatMayYetHappenIsNotTriedAgain(t *testing.T) {
	var tries atomic.Int64
	release, late := make(chan struct{}), make(chan int, 1)
	t.Cleanup(StandIn(func(cmd *exec.Cmd) error {
		tries.Add(1)
		<-release
		err := cmd.Start()
		late <- cmd.Process.Pid
		return err
	}, func() []int { return nil }, Limits{Held: short.Held, Try: short.Try, End: 50 * time.Millisecond}))
	_, err := Program(func() (*exec.Cmd, error) { return exec.Command("/bin/sleep", "60"), nil }, Watch{})
	if !errors.Is(err, ErrStuck) || tries.Load() != 1 {
		t.Fatalf("got %v after %d tries, want ErrStuck after 1", err, tries.Load())
	}
	close(release)
	pid := <-late
	for deadline := time.Now().Add(20 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("the late program is still running")
		}
	}
}

// A caller that is stopping doesn't wait for the limit, nor try again.
func TestAHeldUpStartIsGivenUpWhenItsCallerStops(t *testing.T) {
	tries := frozenOnce(t)
	hooksMu.Lock()
	current.limits.Try = []time.Duration{time.Hour, time.Hour}
	hooksMu.Unlock()
	stop := make(chan struct{})
	_, err := Program(appends(filepath.Join(t.TempDir(), "ran")), Watch{Held: func() { close(stop) }, Stop: stop})
	if !errors.Is(err, ErrStuck) || tries.Load() != 1 {
		t.Errorf("got %v after %d tries", err, tries.Load())
	}
}

// Another start's sweep can kill this one's copy before this one has had its
// time. That isn't one of its tries.
func TestAStartSweptByAnotherKeepsItsTries(t *testing.T) {
	var tries atomic.Int64
	long := Limits{Held: time.Hour, Try: []time.Duration{time.Hour}, End: 20 * time.Second}
	t.Cleanup(StandIn(func(cmd *exec.Cmd) error {
		if tries.Add(1) > 2 {
			return cmd.Start()
		}
		cmd.Path, cmd.Args = "/bin/sh", []string{"sh", "-c", "sleep 60"}
		err := cmd.Start()
		noteEnded(cmd.Process.Pid)
		cmd.Process.Kill()
		return err
	}, nil, long))
	file := filepath.Join(t.TempDir(), "ran")
	r, err := Program(appends(file), Watch{})
	if err != nil {
		t.Fatal(err)
	}
	<-r.Exited
	if n := runs(t, file); n != 1 || tries.Load() != 3 {
		t.Errorf("ran %d times after %d tries, want once after 3", n, tries.Load())
	}
}

// The pid of a copy killed earlier can come round again: that program is well.
func TestAPidKilledBeforeIsNotTakenForThisStart(t *testing.T) {
	t.Cleanup(StandIn(func(cmd *exec.Cmd) error {
		err := cmd.Start()
		endedMu.Lock()
		ended[cmd.Process.Pid] = time.Now().Add(-time.Minute)
		endedMu.Unlock()
		return err
	}, nil, Limits{}))
	r, err := Program(appends(filepath.Join(t.TempDir(), "ran")), Watch{})
	if err != nil {
		t.Fatal(err)
	}
	<-r.Exited
}
