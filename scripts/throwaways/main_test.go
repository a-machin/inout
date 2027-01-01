package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/testprocs"
)

// TestMain has this test binary be the throwaway's inout as well, which only
// sleeps: a copy of the system's sleep is killed as it starts on a Mac.
func TestMain(m *testing.M) {
	exe, _ := os.Executable()
	switch {
	case filepath.Base(exe) == "claude":
		main()
		return
	case len(os.Args) > 1 && filepath.Base(exe) == "inout" && os.Args[1] != "60":
		pretendInout(filepath.Dir(filepath.Dir(exe)), os.Args[1])
		return
	case filepath.Base(os.Args[0]) == "inout":
		time.Sleep(time.Minute)
		return
	}
	os.Exit(m.Run())
}

// runs fails the test unless process pid is still going a moment after it was
// started.
func runs(t *testing.T, pid int) {
	t.Helper()
	time.Sleep(200 * time.Millisecond)
	if !proc.Alive(pid) || len(proc.Args(pid)) == 0 {
		t.Fatalf("process %d ended before it was to be stopped", pid)
	}
}

func made(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := makeFolder(self)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestOnlyAThrowawaysFolderIsTaken(t *testing.T) {
	dir := made(t)
	if got, err := checked(dir); err != nil || got != dir {
		t.Fatalf("its own folder: %q, %v", got, err)
	}
	home, _ := os.UserHomeDir()
	copied, err := os.MkdirTemp(in, prefix) // with a mark copied from another
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(copied) })
	if err := os.WriteFile(filepath.Join(copied, mark), []byte(dir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", " ", "/", ".", "..", "/tmp", "/private/tmp", home, dir + "/b", filepath.Base(dir), t.TempDir(), copied, dir + "gone"} {
		if got, err := checked(bad); err == nil {
			t.Errorf("%q was taken, as %s", bad, got)
		}
	}
}

// TestStopAndRemoveTakeOnlyAThrowaway: neither goes by a folder that checked
// hasn't passed.
func TestStopAndRemoveTakeOnlyAThrowaway(t *testing.T) {
	other := t.TempDir()
	for _, what := range []string{"stop", "remove"} {
		for _, dir := range []string{"", other} {
			_, want := checked(dir)
			if err := do([]string{what, dir}); err == nil || err.Error() != want.Error() {
				t.Errorf("%s %q: %v, want %v", what, dir, err, want)
			}
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("the folder has gone: %v", err)
	}
}

// A folder nothing can be deleted from, as Go leaves its modules, goes too, and
// what a link in it leads to is left as it was.
func TestRemoveAllTakesReadOnlyFolders(t *testing.T) {
	outside := t.TempDir()
	if err := os.Chmod(outside, 0o500); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "try")
	mod := filepath.Join(dir, "h", "go", "pkg", "mod", "kiln")
	if err := os.MkdirAll(mod, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "LICENSE"), []byte("x"), 0o400); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(mod, 0o500); err != nil {
		t.Fatal(err)
	}
	if err := removeAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder is still there: %v", err)
	}
	if st, err := os.Stat(outside); err != nil || st.Mode().Perm() != 0o500 {
		t.Errorf("what the link leads to is now %v, %v", st, err)
	}
}

func TestTheEnvironmentIsTheThrowawaysAlone(t *testing.T) {
	was := []string{"HOME=/home/bob", "PATH=/usr/bin", "INOUT_SOCKET=/real/inout.sock", "INOUT_TAB_ID=t1", "INOUT_STATE_DIR=/real",
		"INOUT_ANYTHING=1", "CLAUDE_CODE_PLUGIN_DIRS=/real", "CLAUDECODE=1", "FLOATTERM_TAB_ID=3", "SECRET_TOKEN=x", "USER=bob", "TERM=xterm-kitty"}
	for real, home := range map[bool]string{false: "/tmp/t/h", true: "/home/bob"} {
		got := environ("/tmp/t", was, real)
		want := []string{"HOME=" + home, "INOUT_STATE_DIR=/tmp/t/s", "INOUT_CONFIG_DIR=/tmp/t/c", "INOUT_DECISIONS_DIR=/tmp/t/d",
			"PATH=/tmp/t/b:/usr/bin", "USER=bob", "TERM=xterm-kitty"}
		for _, kv := range want {
			if !slices.Contains(got, kv) {
				t.Errorf("home %v: no %s in %q", real, kv, got)
			}
		}
		for _, kv := range got {
			for _, not := range []string{"INOUT_SOCKET", "INOUT_TAB_ID", "INOUT_ANYTHING", "CLAUDE", "FLOATTERM_", "SECRET_"} {
				if strings.HasPrefix(kv, not) {
					t.Errorf("home %v: it has %s", real, kv)
				}
			}
		}
	}
}

// TestStopEndsOnlyItsOwn: one program runs from the throwaway, and one only has
// its folder in its arguments, as an agent's own shell does.
func TestStopEndsOnlyItsOwn(t *testing.T) {
	dir := made(t)
	start := func(name string, args ...string) *exec.Cmd {
		c := exec.Command(name, args...)
		c.Args[0] = "inout" // see TestMain
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Process.Kill() })
		return c
	}
	its := start(filepath.Join(dir, "b", "inout"), "60")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	other := start(self, dir+"/b/inout")
	runs(t, its.Process.Pid)
	runs(t, other.Process.Pid)
	ended := make(chan struct{})
	go func() { its.Wait(); close(ended) }()
	var said strings.Builder
	if err := stop(&said, dir); err != nil {
		t.Fatalf("%v\n%s", err, said.String())
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("its program still runs")
	}
	if !slices.ContainsFunc(testprocs.List(), func(p testprocs.Proc) bool { return p.PID == other.Process.Pid }) {
		t.Fatal("it stopped a program that only names the folder")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("stop took the folder away too")
	}
}

// TestStopFindsOnesStartedByNameAndOnesLeftBehind: a shell gives a program it
// finds on PATH only its name, and one that takes its time to end outlives the
// program that started it.
func TestStopFindsOnesStartedByNameAndOnesLeftBehind(t *testing.T) {
	dir := made(t)
	named := exec.Command(filepath.Join(dir, "b", "inout"), "60")
	named.Args[0] = "inout"
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	// A shell of the throwaway's that ends at once when told to, with one under
	// it that won't.
	if err := os.Symlink(shell, filepath.Join(dir, "b", "sh")); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(dir, "t", "pid")
	parent := exec.Command(filepath.Join(dir, "b", "sh"), "-c",
		`/bin/sh -c 'trap "" TERM; echo $$ > "$1"; n=0; while [ $n -lt 60 ]; do sleep 1; n=$((n+1)); done' stubborn "$1" & wait`, "parent", pidFile)
	t.Cleanup(func() { // before it starts, so it's stopped however the test ends
		for _, p := range testprocs.List() {
			if slices.Contains(proc.Args(p.PID), pidFile) {
				syscall.Kill(p.PID, syscall.SIGKILL)
			}
		}
	})
	for _, c := range []*exec.Cmd{named, parent} {
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Process.Kill() })
		go c.Wait()
	}
	runs(t, named.Process.Pid)
	stubborn := 0
	for until := time.Now().Add(5 * time.Second); stubborn == 0 && time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(pidFile)
		stubborn, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if stubborn == 0 {
		t.Fatal("the stubborn one never started")
	}
	var said strings.Builder
	if err := stop(&said, dir); err != nil {
		t.Fatalf("%v\n%s", err, said.String())
	}
	for what, pid := range map[string]int{"the one started by name": named.Process.Pid, "the stubborn one": stubborn} {
		if proc.Alive(pid) {
			t.Errorf("%s still runs:\n%s", what, said.String())
		}
	}
}
