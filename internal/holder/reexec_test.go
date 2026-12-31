package holder

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/testprocs"
)

// builds is the inouts installInout has built, by version. Tests here never
// run in parallel.
var builds = map[string]string{}

// installInout puts an inout with version as its build at path, renamed into
// place as make install replaces the installed binary. Each version is built
// once for the package: linking it took most of each test's time.
func installInout(t *testing.T, path, version string) {
	t.Helper()
	if builds[version] == "" {
		bin := filepath.Join(testRun.Dir, "inout-"+version)
		if err := testprocs.BuildInout(bin, version); err != nil {
			t.Fatal(err)
		}
		builds[version] = bin
	}
	tmp := path + ".new"
	if err := os.Link(builds[version], tmp); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

// realHolder is a holder process started from a binary, as the server starts one.
type realHolder struct {
	pid    int // the holder's own pid
	socket string
	exit   string
}

// startRealHolder runs `bin hold` for tab id with argv, its state under
// state, and stops the holder and its program when the test ends.
func startRealHolder(t *testing.T, bin, state, id string, argv ...string) *realHolder {
	t.Helper()
	args := append([]string{"hold", "--id", id, "--cols", "80", "--rows", "24", "--cwd", state, "--server-socket", filepath.Join(state, "s.sock"), "--"}, argv...)
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), "INOUT_STATE_DIR="+state)
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	logFile, err := os.Create(filepath.Join(state, id+".holder-out"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { logFile.Close() })
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go cmd.Wait()
	h := &realHolder{pid: cmd.Process.Pid, socket: filepath.Join(state, "holders", id+".sock"),
		exit: filepath.Join(state, "holders", id+".exit")}
	t.Cleanup(func() {
		if c, err := Dial(h.socket); err == nil {
			syscall.Kill(-c.Hello().PID, syscall.SIGKILL)
			c.Close()
		}
		syscall.Kill(h.pid, syscall.SIGKILL)
		testprocs.KillContaining(state + "/")
	})
	waitFor(t, func() bool { _, err := os.Stat(h.socket); return err == nil }, "holder socket")
	return h
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// dialRetry dials until the holder answers.
func dialRetry(t *testing.T, socket string) *Conn {
	t.Helper()
	var c *Conn
	waitFor(t, func() bool {
		var err error
		c, err = Dial(socket)
		return err == nil
	}, "the holder to answer")
	t.Cleanup(c.Close)
	return c
}

// closedWithout waits for c to close, failing if a frame of type bad comes first.
func closedWithout(t *testing.T, c *Conn, bad byte) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case f, ok := <-c.Frames():
			if !ok {
				return
			}
			if f.Type == bad {
				t.Fatalf("got frame %d: %s", f.Type, f.Payload)
			}
		case <-deadline:
			t.Fatal("the connection didn't close")
		}
	}
}

// reexecError waits for the holder's answer that the swap failed.
func reexecError(t *testing.T, c *Conn) string {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case f, ok := <-c.Frames():
			if !ok {
				t.Fatal("the connection closed: the holder swapped or died")
			}
			if f.Type == ReexecFailed {
				var e struct {
					Error string `json:"error"`
				}
				json.Unmarshal(f.Payload, &e)
				return e.Error
			}
		case <-deadline:
			t.Fatal("no answer to reexec")
		}
	}
}

func TestReexecSwapsTheHolderAndKeepsTheProgram(t *testing.T) {
	dir := shortDir(t)
	bin := filepath.Join(dir, "inout")
	installInout(t, bin, "old1")
	state := filepath.Join(dir, "s")
	h := startRealHolder(t, bin, state, "r1", "cat")

	c := dialRetry(t, h.socket)
	if c.Hello().Build != "old1" {
		t.Fatalf("hello build %q, want old1", c.Hello().Build)
	}
	child, started := c.Hello().PID, c.Hello().Started
	if err := c.Send(Input, []byte("before\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "before\r\n")

	if err := c.Send(Resize, []byte(`{"cols":33,"rows":24}`)); err != nil {
		t.Fatal(err)
	}

	installInout(t, bin, "new1") // make install
	if err := c.Send(Reexec, nil); err != nil {
		t.Fatal(err)
	}
	closedWithout(t, c, ReexecFailed)

	c2 := dialRetry(t, h.socket)
	if w := c2.Hello().Widths; len(w) != 2 || w[0].At != 0 || w[1].At == 0 || w[1].Cols != 33 {
		t.Fatalf("widths %v after a swap, want the first one and then 33", w)
	}
	if got := c2.Hello(); got.Build != "new1" || got.StartedBy != "old1" || got.PID != child || !got.Started.Equal(started) {
		t.Fatalf("hello after the swap %+v, want build new1, pid %d, started %v", got, child, started)
	}
	if !alive(h.pid) || !alive(child) {
		t.Fatalf("holder alive %v, program alive %v", alive(h.pid), alive(child))
	}
	if w := c2.Hello().Wrapped; w == nil || *w {
		t.Fatalf("wrapped %v after a swap of an unwrapped ring", w)
	}
	if got := readUntil(t, c2, "before"); !strings.Contains(got, "before") {
		t.Fatalf("replay %q", got)
	}
	if err := c2.Send(Input, []byte("after\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c2, "after\r\n") // the pty came through

	// The swapped holder still sees its program exit, and cleans up as before.
	if err := c2.Send(Close, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, err := os.Stat(h.socket); return os.IsNotExist(err) }, "the holder to stop")
	b, err := os.ReadFile(h.exit)
	if err != nil || !strings.Contains(string(b), `"code"`) {
		t.Fatalf("exit file %q, %v", b, err)
	}
	if alive(child) {
		t.Fatal("the program is still running after Close")
	}
}

// The new build goes on telling a program its size again.
func TestReexecKeepsTellingTheSizeAgain(t *testing.T) {
	dir := shortDir(t)
	bin := filepath.Join(dir, "inout")
	installInout(t, bin, "old1")
	t.Setenv(SizeAgainEnv, "1")
	h := startRealHolder(t, bin, filepath.Join(dir, "s"), "r1", "sh", "-c", `trap 'n=$((n+1)); echo told $n: $(stty size)' WINCH; echo ready; while :; do sleep 0.05; done`)
	c := dialRetry(t, h.socket)
	readUntil(t, c, "ready")
	if err := c.Send(Reexec, nil); err != nil {
		t.Fatal(err)
	}
	closedWithout(t, c, ReexecFailed)
	c = dialRetry(t, h.socket)
	readUntil(t, c, "told 1: 24 80") // one could have been due as it was swapped
	if err := c.Send(Resize, []byte(`{"cols":33,"rows":24}`)); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "told 3: 24 33")
}

func TestReexecTwiceInARow(t *testing.T) {
	dir := shortDir(t)
	bin := filepath.Join(dir, "inout")
	installInout(t, bin, "old1")
	state := filepath.Join(dir, "s")
	h := startRealHolder(t, bin, state, "r2", "cat")
	c := dialRetry(t, h.socket)
	child := c.Hello().PID
	for range 2 {
		if err := c.Send(Reexec, nil); err != nil {
			t.Fatal(err)
		}
		closedWithout(t, c, ReexecFailed)
		c = dialRetry(t, h.socket)
		if c.Hello().PID != child {
			t.Fatalf("pid %d, want %d", c.Hello().PID, child)
		}
	}
	if err := c.Send(Input, []byte("twice\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "twice\r\n")
}

func TestReexecWithTheBinaryGoneKeepsServing(t *testing.T) {
	dir := shortDir(t)
	bin := filepath.Join(dir, "inout")
	installInout(t, bin, "old1")
	state := filepath.Join(dir, "s")
	h := startRealHolder(t, bin, state, "r3", "cat")
	c := dialRetry(t, h.socket)
	child := c.Hello().PID

	os.Remove(bin)
	if err := c.Send(Reexec, nil); err != nil {
		t.Fatal(err)
	}
	if e := reexecError(t, c); e == "" {
		t.Fatal("no error text")
	}
	if !alive(child) {
		t.Fatal("the program died")
	}
	if err := c.Send(Input, []byte("still\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "still\r\n")
}

func TestReexecRefusesABinaryThatCantTakeOver(t *testing.T) {
	dir := shortDir(t)
	bin := filepath.Join(dir, "inout")
	installInout(t, bin, "old1")
	state := filepath.Join(dir, "s")
	h := startRealHolder(t, bin, state, "r4", "cat")
	c := dialRetry(t, h.socket)
	child := c.Hello().PID

	// An older inout installed over it: it doesn't know --can-resume.
	old := filepath.Join(dir, "old.sh")
	os.WriteFile(old, []byte("#!/bin/sh\necho 'flag provided but not defined' >&2\nexit 1\n"), 0o755)
	if err := os.Rename(old, bin); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(Reexec, nil); err != nil {
		t.Fatal(err)
	}
	if e := reexecError(t, c); !strings.Contains(e, "can't take over") {
		t.Fatalf("error %q", e)
	}
	if !alive(child) || !alive(h.pid) {
		t.Fatal("the holder or its program died")
	}
	if err := c.Send(Input, []byte("still\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "still\r\n")
}

// An exec that fails after everything is prepared leaves the holder serving
// as before, with no state file left behind.
func TestFailedExecLeavesTheHolderServing(t *testing.T) {
	t.Cleanup(func() { canResume, execImage = probeResume, syscall.Exec })
	canResume = func(string) error { return nil }
	var carried string
	execImage = func(path string, argv, env []string) error {
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, CarryEnv+"="); ok {
				carried = v
			}
		}
		return errors.New("exec format error")
	}
	r := start(t, "", "cat")
	c := dial(t, r.opts.Socket)
	if err := c.Send(Reexec, nil); err != nil {
		t.Fatal(err)
	}
	if e := reexecError(t, c); !strings.Contains(e, "exec format error") {
		t.Fatalf("error %q", e)
	}
	if carried == "" {
		t.Fatal("exec was given no state file")
	}
	if _, err := os.Stat(carried); !os.IsNotExist(err) {
		t.Fatalf("state file left behind: %v", err)
	}
	if err := c.Send(Input, []byte("still\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "still\r\n")
}

// A holder with something typed still waiting for the program doesn't swap
// itself, which would lose it.
func TestReexecKeepsWhatWaitsForTheProgram(t *testing.T) {
	dir := shortDir(t)
	bin := filepath.Join(dir, "inout")
	installInout(t, bin, "old1")
	h := startRealHolder(t, bin, filepath.Join(dir, "s"), "r1", "sh", "-c", "stty raw -echo; echo raw; sleep 1000")
	c := dialRetry(t, h.socket)
	readUntil(t, c, "raw")
	if err := c.Send(Input, make([]byte, 5000)); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(Reexec, nil); err != nil {
		t.Fatal(err)
	}
	if got := reexecError(t, c); !strings.Contains(got, "hasn't read") {
		t.Fatalf("the swap failed with %q", got)
	}
}

// The installed inout is a new file, which macOS can hold for seconds before
// any of it runs. It can still take over.
func TestAnInoutHeldAsItStartsCanStillTakeOver(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "inout")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 5.5\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := probeResume(bin); err != nil {
		t.Error(err)
	}
}
