// Package testqueue tests how runs of scripts/test take turns.
package testqueue

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// script is scripts/test with a go of its own, which sleeps while the file
// "hold" is there, and queues nobody else uses.
type script struct {
	dir string
	env []string
}

func newScript(t *testing.T) *script {
	t.Helper()
	// Read so that go test doesn't answer from its cache once it changes.
	if _, err := os.ReadFile("../test"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	goes := "#!/bin/sh\necho \"go $*\"\nwhile [ -e " + dir + "/hold ]; do sleep 0.05; done\nexit 7\n"
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(goes), 0o700); err != nil {
		t.Fatal(err)
	}
	s := &script{dir: dir}
	s.env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"),
		"INOUT_TEST_HOLDS=", "INOUT_TEST_ENTRY=", "INOUT_TIMING_HOLDS=", "INOUT_TEST_TIMING_UNTIL=", "INOUT_TEST_BASE=", "INOUT_TEST_KEEP=run", "INOUT_TEST_TRIM=off",
		"INOUT_TEST_FULL_LOCK="+dir+"/full", "INOUT_TEST_SERVER_LOCK="+dir+"/server",
		"INOUT_TEST_SMALL_LOCK="+dir+"/small", "INOUT_TEST_QUEUE="+dir+"/queue",
		"INOUT_TEST_MEMORY="+dir+"/memory", "INOUT_TEST_TIMING_LOCK="+dir+"/timing",
		"INOUT_TEST_SMALL_SLOTS=2 1 1")
	return s
}

func (s *script) memory(t *testing.T, level string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, "memory"), []byte(level+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (s *script) touch(t *testing.T, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (s *script) remove(name string) { os.Remove(filepath.Join(s.dir, name)) }

// turn is one run of the script, writing to a file as it goes.
type turn struct {
	cmd *exec.Cmd
	out string
}

func (s *script) start(t *testing.T, env ...string) *turn {
	t.Helper()
	return s.startOf(t, []string{"./internal/some", "-run", "X"}, env...)
}

// startOf is start with other arguments: none for a full run.
func (s *script) startOf(t *testing.T, args []string, env ...string) *turn {
	t.Helper()
	f, err := os.CreateTemp(s.dir, "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := &turn{cmd: exec.Command("../test", args...), out: f.Name()}
	r.cmd.Env = append(s.env[:len(s.env):len(s.env)], env...)
	r.cmd.Stdout, r.cmd.Stderr = f, f
	r.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(-r.cmd.Process.Pid, syscall.SIGKILL) })
	return r
}

func (r *turn) said(what string) bool {
	b, _ := os.ReadFile(r.out)
	return bytes.Contains(b, []byte(what))
}

func (r *turn) wait(t *testing.T, what string) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !r.said(what); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			b, _ := os.ReadFile(r.out)
			t.Fatalf("never said %q, only:\n%s", what, b)
		}
	}
}

func (r *turn) code() int {
	r.cmd.Wait()
	return r.cmd.ProcessState.ExitCode()
}

func needsLock(t *testing.T) {
	t.Helper()
	for _, name := range []string{"lockf", "flock"} {
		if _, err := exec.LookPath(name); err == nil {
			return
		}
	}
	t.Skip("neither lockf nor flock is here, so runs don't take turns")
}

func TestScriptThirdSmallRunWaits(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	s.touch(t, "hold")
	one := s.start(t)
	one.wait(t, "go test")
	two := s.start(t)
	two.wait(t, "go test")
	three := s.start(t)
	three.wait(t, "Waiting for a turn")
	three.wait(t, "running since") // what's ahead of it
	if three.said("go test") {
		t.Error("the third run didn't wait")
	}

	// The first dies without tidying up. Its go ends when the group does.
	syscall.Kill(-one.cmd.Process.Pid, syscall.SIGKILL)
	one.cmd.Wait()
	three.wait(t, "go test")

	s.remove("hold")
	if a, b := two.code(), three.code(); a != 7 || b != 7 {
		t.Errorf("exit codes %d and %d, want go's 7", a, b)
	}
}

// Several that start together never settle for a lock that is held while the
// other is free.
func TestScriptSmallRunsStartingTogether(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	s.touch(t, "hold")
	var runs []*turn
	for range 4 {
		runs = append(runs, s.start(t))
	}
	going := func() (n int) {
		for _, r := range runs {
			if r.said("go test") {
				n++
			}
		}
		return n
	}
	for end := time.Now().Add(time.Minute); going() < 2; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d of 4 are going, want 2", going())
		}
	}
	for _, r := range runs {
		if !r.said("go test") {
			r.wait(t, "Waiting for a turn")
		}
	}
	if n := going(); n != 2 {
		t.Errorf("%d of 4 are going, want 2", n)
	}
	s.remove("hold")
	for _, r := range runs {
		if code := r.code(); code != 7 {
			t.Errorf("exit code %d, want go's 7", code)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(s.dir, "queue")); len(left) != 0 {
		t.Errorf("%d entries left in the queue", len(left))
	}
}

func TestScriptGoesAnywayAfterItsWait(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	s.touch(t, "hold")
	for range 2 {
		s.start(t).wait(t, "go test")
	}
	late := s.start(t, "INOUT_TEST_SMALL_WAIT=2")
	late.wait(t, "one more than usual")
	late.wait(t, "go test")
	s.remove("hold")
	if code := late.code(); code != 7 {
		t.Errorf("exit code %d, want go's 7", code)
	}
}

func TestScriptSaysWhenMemoryRunsShort(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	s.touch(t, "hold")
	for range 2 {
		s.start(t).wait(t, "go test")
	}
	late := s.start(t)
	late.wait(t, "Waiting for a turn.")
	s.memory(t, "warning")
	late.wait(t, "fewer at once as memory is short")
}

func TestScriptGoesWithoutALockItCantOpen(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	if code := s.start(t, "INOUT_TEST_SMALL_LOCK="+s.dir+"/none/small").code(); code != 7 {
		t.Errorf("exit code %d, want go's 7", code)
	}
}

func TestScriptOneAtATimeWhenMemoryIsShort(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	s.memory(t, "warning")
	s.touch(t, "hold")
	one := s.start(t)
	one.wait(t, "go test")
	two := s.start(t)
	two.wait(t, "fewer at once as memory is short")
	s.memory(t, "ok") // there's room for two again
	two.wait(t, "go test")
	s.memory(t, "warning")
	// The first ends, leaving the one that has the second lock.
	syscall.Kill(-one.cmd.Process.Pid, syscall.SIGKILL)
	one.cmd.Wait()
	three := s.start(t)
	three.wait(t, "fewer at once as memory is short")
	if three.said("go test") {
		t.Error("the third started beside the second")
	}
	s.remove("hold")
	if a, b := two.code(), three.code(); a != 7 || b != 7 {
		t.Errorf("exit codes %d and %d, want go's 7", a, b)
	}
}

func TestScriptWaitsForMemory(t *testing.T) {
	s := newScript(t)
	s.memory(t, "critical")
	r := s.start(t)
	r.wait(t, "nearly out of memory")
	if r.said("go test") {
		t.Error("it didn't wait")
	}
	s.memory(t, "warning")
	r.wait(t, "go test")
	if code := r.code(); code != 7 {
		t.Errorf("exit code %d, want go's 7", code)
	}

	s.memory(t, "critical")
	r = s.start(t, "INOUT_TEST_MEMORY_WAIT=5")
	r.wait(t, "go test") // it doesn't wait for ever
	b, _ := os.ReadFile(r.out)
	if !strings.Contains(string(b), "nearly out of memory") {
		t.Error("it didn't say it was waiting")
	}
}

// A run waits while a build is being timed, says why, and goes when the
// timing dies without tidying up.
func TestScriptWaitsForATiming(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	f, err := os.Create(filepath.Join(s.dir, "timing"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	r := s.start(t)
	r.wait(t, "scripts/perf is timing a build")
	entries, _ := filepath.Glob(filepath.Join(s.dir, "queue", "*"))
	for _, e := range entries {
		if b, _ := os.ReadFile(e); bytes.Contains(b, []byte("|running|")) {
			t.Errorf("it counts as running while it waits: %s", b)
		}
	}
	if r.said("go test") {
		t.Error("it didn't wait")
	}
	f.Close() // as when its holder is killed
	if code := r.code(); code != 7 || !r.said("go test") {
		t.Errorf("exit code %d, want go's 7", code)
	}

	// A lock nobody lets go of is waited for only so long.
	g, err := os.Open(filepath.Join(s.dir, "timing"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if err := syscall.Flock(int(g.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if code := s.start(t, "INOUT_TEST_TIMING_WAIT=1").code(); code != 7 {
		t.Errorf("exit code %d after its wait, want go's 7", code)
	}
}

// Runs that queued during a timing still go two at a time once it ends,
// however long it was.
func TestScriptKeepsItsTurnsAfterATiming(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	s.touch(t, "hold")
	f, err := os.Create(filepath.Join(s.dir, "timing"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	var runs []*turn
	for range 3 {
		runs = append(runs, s.start(t, "INOUT_TEST_SMALL_WAIT=4"))
	}
	for _, r := range runs {
		r.wait(t, "scripts/perf is timing a build")
	}
	time.Sleep(5 * time.Second) // longer than any waits for a turn
	f.Close()
	going := func() (n int) {
		for _, r := range runs {
			if r.said("go test") {
				n++
			}
		}
		return n
	}
	for end := time.Now().Add(time.Minute); going() < 2 && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(time.Second)
	if n := going(); n != 2 {
		t.Errorf("%d went at once, want 2", n)
	}
	s.remove("hold")
	for _, r := range runs {
		if code := r.code(); code != 7 {
			t.Errorf("exit code %d, want go's 7", code)
		}
	}
}

func TestScriptRefusesInsideAHold(t *testing.T) {
	s := newScript(t)
	r := s.start(t, "INOUT_TIMING_HOLDS=1")
	if code := r.code(); code != 1 || !r.said("inside scripts/perf hold") {
		t.Errorf("exit code %d, want 1 and why", code)
	}
}

// going is how many of the runs have started go.
func going(runs []*turn) (n int) {
	for _, r := range runs {
		if r.said("go test") {
			n++
		}
	}
	return n
}

// settles is whether n of the runs come to be going and it stays at that.
func settles(t *testing.T, runs []*turn, n int) {
	t.Helper()
	for end := time.Now().Add(time.Minute); going(runs) < n; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d are going, want %d", going(runs), n)
		}
	}
	time.Sleep(5 * time.Second) // two looks by each that waits
	if got := going(runs); got != n {
		t.Fatalf("%d are going, want %d", got, n)
	}
}

// kill ends a run and all it started, as when its session's tab closes.
func (r *turn) kill() {
	syscall.Kill(-r.cmd.Process.Pid, syscall.SIGKILL)
	r.cmd.Wait()
}

// queued starts runs that all wait, each a second after the one before, as
// the queue goes by the second a run asked.
func (s *script) queued(t *testing.T, n int, env ...string) (runs []*turn) {
	t.Helper()
	for range n {
		r := s.start(t, env...)
		r.wait(t, "Waiting for a turn")
		runs = append(runs, r)
		time.Sleep(1100 * time.Millisecond)
	}
	return runs
}

func TestScriptSmallRunsGoInTheOrderTheyAsked(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	s.touch(t, "hold")
	first := []*turn{s.start(t), s.start(t)}
	settles(t, first, 2)
	waiting := s.queued(t, 4)
	going := first
	for i, next := range waiting {
		going[i].kill()
		next.wait(t, "go test")
		for _, later := range waiting[i+1:] {
			if later.said("go test") {
				t.Fatalf("one that asked after run %d went before it", i+1)
			}
		}
		going = append(going, next)
	}
}

// However many have waited too long, only one more than the slots goes.
func TestScriptOnlyOneGoesBeyondTheSlots(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	s.touch(t, "hold")
	runs := []*turn{s.start(t), s.start(t)}
	settles(t, runs, 2)
	runs = append(runs, s.queued(t, 4, "INOUT_TEST_SMALL_WAIT=2")...)
	settles(t, runs, 3)
	if !runs[2].said("one more than usual") {
		t.Error("it didn't say it was one more than usual")
	}
}

func TestScriptSlotsGoByMemory(t *testing.T) {
	needsLock(t)
	for _, c := range []struct {
		level string
		want  int
	}{{"ok", 2}, {"warning", 2}, {"critical", 1}} {
		t.Run(c.level, func(t *testing.T) {
			s := newScript(t)
			s.memory(t, c.level)
			s.touch(t, "hold")
			var runs []*turn
			for range 6 {
				// Empty is the script's own number of slots.
				runs = append(runs, s.start(t, "INOUT_TEST_SMALL_SLOTS=", "INOUT_TEST_MEMORY_WAIT=0"))
			}
			settles(t, runs, c.want)
		})
	}
}

// The script is killed but its go isn't, so the slot is still taken.
func TestScriptAKilledRunsTestsKeepTheirSlot(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	s.touch(t, "hold")
	one, two := s.start(t), s.start(t)
	settles(t, []*turn{one, two}, 2)
	next := s.queued(t, 1)[0]
	syscall.Kill(one.cmd.Process.Pid, syscall.SIGKILL)
	one.cmd.Wait()
	time.Sleep(5 * time.Second)
	if next.said("go test") {
		t.Fatal("the next went while the killed run's tests were still going")
	}
	one.kill()
	next.wait(t, "go test")
}

// A run that waits but has been stopped, as with ctrl-z, mustn't block those
// after it.
func TestScriptPassesOverAWaitingRunThatHasStopped(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	s.touch(t, "hold")
	one, two := s.start(t), s.start(t)
	settles(t, []*turn{one, two}, 2)
	waiting := s.queued(t, 2)
	stopped, next := waiting[0], waiting[1]
	syscall.Kill(-stopped.cmd.Process.Pid, syscall.SIGSTOP)
	long := time.Now().Add(-10 * time.Minute)
	entry := filepath.Join(s.dir, "queue", strconv.Itoa(stopped.cmd.Process.Pid))
	if err := os.Chtimes(entry, long, long); err != nil {
		t.Fatal(err)
	}
	one.kill()
	next.wait(t, "go test")
}

// After the Mac sleeps every waiting run looks as if it had stopped, so one
// that slept too gives those in front a moment to look again.
func TestScriptKeepsTheOrderAfterASleep(t *testing.T) {
	needsLock(t)
	s := newScript(t)
	s.touch(t, "hold")
	one, two := s.start(t), s.start(t)
	settles(t, []*turn{one, two}, 2)
	waiting := s.queued(t, 2)
	long := time.Now().Add(-10 * time.Minute)
	for _, r := range waiting {
		syscall.Kill(-r.cmd.Process.Pid, syscall.SIGSTOP)
		entry := filepath.Join(s.dir, "queue", strconv.Itoa(r.cmd.Process.Pid))
		if err := os.Chtimes(entry, long, long); err != nil {
			t.Fatal(err)
		}
	}
	one.kill()
	time.Sleep(3 * time.Second) // so both look as soon as they wake
	syscall.Kill(-waiting[1].cmd.Process.Pid, syscall.SIGCONT)
	time.Sleep(500 * time.Millisecond)
	syscall.Kill(-waiting[0].cmd.Process.Pid, syscall.SIGCONT)
	waiting[0].wait(t, "go test")
	if waiting[1].said("go test") {
		t.Fatal("the second went before the first, or as well")
	}
}
