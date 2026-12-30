package repos

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/perflog"
)

// inTime runs Root on dir and fails if it takes as long as a hang.
func inTime(t *testing.T, dir string) (root string, answered bool) {
	t.Helper()
	done := make(chan struct{})
	go func() { root, answered = Root(dir); close(done) }()
	select {
	case <-done:
		return root, answered
	case <-time.After(20 * time.Second):
		t.Fatal("the lookup never ended")
		return "", false
	}
}

// A git that has ended has answered, even when something else still holds the
// pipe it wrote to, as a program that never finished starting does.
func TestRootWhenSomethingElseHoldsGitsPipe(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\nsleep 60 &\necho $! > " + filepath.Join(bin, "pid") + "\necho /work/shop/.git\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { exec.Command("/bin/sh", "-c", "kill $(cat "+filepath.Join(bin, "pid")+")").Run() })
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	was := RootTimeout
	RootTimeout = 15 * time.Second // for a busy Mac: the pipe is held for longer
	t.Cleanup(func() { RootTimeout = was })
	if root, answered := inTime(t, t.TempDir()); root != "/work/shop" || !answered {
		t.Errorf("got %q, %v; want what git said", root, answered)
	}
}

// A git that macOS never finishes starting is no answer, not a wait for ever.
func TestRootWhenGitNeverStarts(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	was, wait := output, RootTimeout
	output = func(*exec.Cmd) ([]byte, error) { <-release; return nil, os.ErrClosed }
	RootTimeout = 50 * time.Millisecond
	t.Cleanup(func() { output, RootTimeout = was, wait })
	if root, answered := inTime(t, t.TempDir()); root != "" || answered {
		t.Errorf("got %q, %v; want no answer", root, answered)
	}
}

// A git that something killed didn't say no, so it's asked again.
func TestRootWhenGitIsKilled(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nkill -9 $$\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	if root, answered := inTime(t, t.TempDir()); root != "" || answered {
		t.Errorf("got %q, %v; want no answer", root, answered)
	}
}

// Nor did one whose words hadn't all been read when its pipe was given up on.
func TestRootWhenGitsAnswerIsCutShort(t *testing.T) {
	was := output
	t.Cleanup(func() { output = was })
	for _, out := range []string{"", "/work/sh"} {
		output = func(*exec.Cmd) ([]byte, error) { return []byte(out), exec.ErrWaitDelay }
		if root, answered := inTime(t, t.TempDir()); root != "" || answered {
			t.Errorf("having read %q it's %q, %v; want no answer", out, root, answered)
		}
	}
}

// The slow log has the wait for a git that never starts, though git itself
// never ends.
func TestAGitThatNeverStartsIsInTheSlowLog(t *testing.T) {
	t.Setenv("INOUT_PERF_LOG", "")
	dir, began := t.TempDir(), time.Now()
	stop := perflog.Start(dir, "test")
	defer stop()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	was, wait := output, RootTimeout
	output = func(*exec.Cmd) ([]byte, error) { <-release; return nil, os.ErrClosed }
	RootTimeout = time.Second
	t.Cleanup(func() { output, RootTimeout = was, wait })
	inTime(t, t.TempDir())
	stop()
	entries, err := perflog.Load(dir, began.Add(-time.Minute), time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name == "git" && e.Ms >= 1000 {
			return
		}
	}
	t.Errorf("the log has %+v, want the wait for git", entries)
}

// macOS can hold a program for about 3 seconds before any of it runs, and what
// git then says still counts.
func TestRootWhenGitIsHeldAsItStarts(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nsleep 3.2\necho /work/shop/.git\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	if root, answered := Root(t.TempDir()); root != "/work/shop" || !answered {
		t.Errorf("got %q, %v; want what git said", root, answered)
	}
}
