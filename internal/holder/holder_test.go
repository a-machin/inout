package holder

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/AaronMachin/inout/internal/claudeplugin"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/testprocs"
	"github.com/creack/pty"
)

// testRun is this run of the tests, whose holders go when it ends.
var testRun *testprocs.Run

func TestMain(m *testing.M) {
	testRun = testprocs.Guard()
	// Where a holder looks for Claude's mod, and puts it if it isn't there.
	state, err := os.MkdirTemp("", "io")
	if err != nil {
		panic(err)
	}
	os.Setenv("INOUT_STATE_DIR", state)
	code := m.Run()
	os.RemoveAll(state)
	testRun.Exit(code)
}

// shortDir returns a temp dir short enough for a Unix socket path on macOS.
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

// baseEnv is what a server would pass, including values inherited from a
// parent tab that the holder must replace.
func baseEnv(home string) []string {
	return []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + home,
		"INOUT_TAB_ID=parent-tab", "INOUT_SOCKET=/parent/inout.sock"}
}

type running struct {
	opts     Options
	finished chan struct{} // closed when Run returns
	err      error         // what Run returned, once finished is closed
}

// start runs a holder in this process and stops its program when the test ends.
func start(t *testing.T, cwd string, argv ...string) *running {
	t.Helper()
	return startWith(t, func(o *Options) { o.Argv, o.Cwd = argv, cmp.Or(cwd, o.Cwd) })
}

// startWith is start with set having changed the options.
func startWith(t *testing.T, set func(*Options)) *running {
	t.Helper()
	dir := shortDir(t)
	o := Options{
		ID: "t1", Cwd: dir, Env: baseEnv(dir), Cols: 80, Rows: 24,
		Socket: filepath.Join(dir, "h.sock"), ServerSocket: filepath.Join(dir, "server.sock"),
		ExitFile: filepath.Join(dir, "h.exit"), Inout: os.Args[0],
	}
	set(&o)
	r := &running{opts: o, finished: make(chan struct{})}
	go func() { r.err = Run(o); close(r.finished) }()
	waitFor(t, func() bool {
		select {
		case <-r.finished:
			return true // a program that exits at once may remove its socket before we look
		default:
		}
		_, err := os.Stat(o.Socket)
		return err == nil
	}, "socket to appear")
	t.Cleanup(func() {
		if c, err := Dial(o.Socket); err == nil {
			syscall.Kill(-c.Hello().PID, syscall.SIGKILL)
			c.Close()
		}
		select {
		case <-r.finished:
		case <-time.After(5 * time.Second):
			t.Error("holder did not stop")
		}
	})
	return r
}

func waitFor(t *testing.T, ok func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func dial(t *testing.T, socket string) *Conn {
	t.Helper()
	c, err := Dial(socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

// nextOutput returns the payload of the next Output frame. The first one after
// a dial is the replay, which is empty when the program hasn't printed yet: to
// wait for what it prints use readUntil.
func nextOutput(t *testing.T, c *Conn) []byte {
	t.Helper()
	for {
		select {
		case f, ok := <-c.Frames():
			if !ok {
				t.Fatal("connection closed")
			}
			if f.Type == Output {
				return f.Payload
			}
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for output")
		}
	}
}

// readUntil collects Output until it contains want.
func readUntil(t *testing.T, c *Conn, want string) string {
	t.Helper()
	var got bytes.Buffer
	for !strings.Contains(got.String(), want) {
		got.Write(nextOutput(t, c))
	}
	return got.String()
}

func TestReplayOnConnect(t *testing.T) {
	r := start(t, "", "sh", "-c", "echo one; sleep 30")
	readUntil(t, dial(t, r.opts.Socket), "one") // the holder has it
	c := dial(t, r.opts.Socket)
	if c.Hello().Version != WireVersion || c.Hello().PID == 0 ||
		c.Hello().Wrapped == nil || *c.Hello().Wrapped {
		t.Fatalf("hello: %+v", c.Hello())
	}
	if got := nextOutput(t, c); !strings.Contains(string(got), "one") {
		t.Fatalf("first output %q has no 'one'", got)
	}
}

func TestHelloSaysWhenTheRingHasWrapped(t *testing.T) {
	dir := shortDir(t)
	done := filepath.Join(dir, "done")
	r := start(t, dir, "sh", "-c", "head -c 9437184 /dev/zero; touch done; sleep 30")
	// By then the holder has read all but what the pty itself holds, a few KB.
	waitFor(t, func() bool { _, err := os.Stat(done); return err == nil }, "9 MB of output")
	c := dial(t, r.opts.Socket)
	if w := c.Hello().Wrapped; w == nil || !*w {
		t.Fatalf("hello after 9 MB into an 8 MB ring: %+v, want Wrapped", c.Hello())
	}
}

func TestOutputWhileNobodyConnected(t *testing.T) {
	dir := shortDir(t)
	r := start(t, dir, "sh", "-c", "echo two; until [ -e go ]; do sleep 0.05; done; echo three; touch said; sleep 30")
	c := dial(t, r.opts.Socket)
	readUntil(t, c, "two")
	c.Close()
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, err := os.Stat(filepath.Join(dir, "said")); return err == nil }, "the program to print again")
	c = dial(t, r.opts.Socket)
	if got := readUntil(t, c, "three\r\n"); got != "two\r\nthree\r\n" {
		t.Fatalf("output after a gap %q, want two then three", got)
	}
}

func TestReconnectReplacesOld(t *testing.T) {
	r := start(t, "", "sh", "-c", "echo old; sleep 30")
	first := dial(t, r.opts.Socket)
	readUntil(t, first, "old")
	second := dial(t, r.opts.Socket)
	if got := nextOutput(t, second); !strings.Contains(string(got), "old") {
		t.Fatalf("second replay %q has no 'old'", got)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-first.Frames():
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("first connection was not closed")
		}
	}
}

func TestInputAndResize(t *testing.T) {
	r := start(t, "", "sh")
	c := dial(t, r.opts.Socket)
	if err := c.Send(Input, []byte("echo h''i\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "hi\r\n")
	size, _ := json.Marshal(map[string]int{"cols": 50, "rows": 12})
	if err := c.Send(Resize, size); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(Input, []byte("stty size\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "12 50")
}

// A server that connects after a resize is told the pty's size, so it can
// rebuild the screen at the size the program drew for.
func TestHelloSaysThePtySize(t *testing.T) {
	r := start(t, "", "sh")
	c := dial(t, r.opts.Socket)
	if h := c.Hello(); h.Cols != 80 || h.Rows != 24 {
		t.Fatalf("hello %+v, want 80x24", h)
	}
	size, _ := json.Marshal(map[string]int{"cols": 120, "rows": 30})
	if err := c.Send(Resize, size); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(Input, []byte("stty size\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "30 120")
	c = dial(t, r.opts.Socket)
	if h := c.Hello(); h.Cols != 120 || h.Rows != 30 {
		t.Fatalf("hello after a resize %+v, want 120x30", h)
	}
}

func TestProgramEnvironment(t *testing.T) {
	r := start(t, "", "sh", "-c", `echo "[$TERM][$COLORTERM][$HOME][$INOUT_TAB_ID][$INOUT_SOCKET]"; sleep 5`)
	c := dial(t, r.opts.Socket)
	readUntil(t, c, "[xterm-256color][truecolor]["+filepath.Dir(r.opts.Socket)+"][t1]["+r.opts.ServerSocket+"]")
}

func TestProgramEnvironmentRules(t *testing.T) {
	state := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", state)
	got := programEnv([]string{"TERM=dumb", "NVIM=/tmp/n", "INOUT_SOCKET=/old.sock", "FLOATTERM_TAB_ID=3",
		"COLORTERM=no", "KEEP=1", "INOUT_TAB_ID=parent"}, "t2", "/s/inout.sock")
	want := []string{"KEEP=1", "TERM=xterm-256color", "COLORTERM=truecolor", "INOUT_TAB_ID=t2", "INOUT_SOCKET=/s/inout.sock",
		"CLAUDE_CODE_PLUGIN_DIRS=" + claudeplugin.Dir()}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// A claude says its drafts can be read, and any other program doesn't.
func TestHelloSaysDrafts(t *testing.T) {
	dir := shortDir(t)
	t.Setenv("INOUT_STATE_DIR", dir)
	path := filepath.Join(dir, "claude")
	os.WriteFile(path, []byte("#!/bin/sh\necho \"[$VISUAL]\"\nsleep 5\n"), 0o755)
	c := dial(t, start(t, "", path).opts.Socket)
	if !c.Hello().Drafts {
		t.Error("a claude's drafts can't be read")
	}
	readUntil(t, c, "["+filepath.Join(dir, "editor")+"/")
	if c := dial(t, start(t, "", "sleep", "5").opts.Socket); c.Hello().Drafts {
		t.Error("sleep has drafts")
	}
}

// The server that started it may be another build, which has written another mod.
func TestAProgramFindsTheModItIsPointedAt(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", shortDir(t))
	c := dial(t, start(t, "", "sh", "-c", `[ -f "$CLAUDE_CODE_PLUGIN_DIRS/hooks/watch.ts" ] && echo there || echo missing; sleep 5`).opts.Socket)
	readUntil(t, c, "there")
}

func TestProgramEnvKeepsExistingPluginDirs(t *testing.T) {
	state := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", state)
	dir := claudeplugin.Dir()
	find := func(env []string) []string {
		var out []string
		for _, kv := range env {
			if strings.HasPrefix(kv, "CLAUDE_CODE_PLUGIN_DIRS=") {
				out = append(out, kv)
			}
		}
		return out
	}
	got := find(programEnv([]string{"CLAUDE_CODE_PLUGIN_DIRS=/a"}, "t1", "/s"))
	if len(got) != 1 || got[0] != "CLAUDE_CODE_PLUGIN_DIRS=/a:"+dir {
		t.Fatalf("got %v", got)
	}
	got = find(programEnv([]string{"CLAUDE_CODE_PLUGIN_DIRS=/a:" + dir}, "t1", "/s"))
	if len(got) != 1 || got[0] != "CLAUDE_CODE_PLUGIN_DIRS=/a:"+dir {
		t.Fatalf("already there: got %v", got)
	}
	// Another build's isn't kept beside it, as in a tab started from a tab.
	older := filepath.Join(state, "claude-plugin")
	got = find(programEnv([]string{"CLAUDE_CODE_PLUGIN_DIRS=" + older + ":/a:" + older + "-0123456789ab"}, "t1", "/s"))
	if len(got) != 1 || got[0] != "CLAUDE_CODE_PLUGIN_DIRS=/a:"+dir {
		t.Fatalf("beside another build's: got %v", got)
	}
}

// Review Focus 2: a program exits while no server is connected.
func TestExitWithNobodyConnected(t *testing.T) {
	r := start(t, "", "sh", "-c", "exit 4")
	select {
	case <-r.finished:
		if r.err != nil {
			t.Fatal(r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("holder did not stop")
	}
	b, err := os.ReadFile(r.opts.ExitFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(b), `{"code":4,"pid":`) {
		t.Fatalf("exit file is %q", b)
	}
	if _, err := os.Stat(r.opts.Socket); !os.IsNotExist(err) {
		t.Fatalf("socket still there: %v", err)
	}
}

func TestExitWithServerConnected(t *testing.T) {
	r := start(t, "", "sh", "-c", "read line; exit 7")
	c := dial(t, r.opts.Socket)
	if err := c.Send(Input, []byte("\r")); err != nil {
		t.Fatal(err)
	}
	for f := range c.Frames() {
		if f.Type == Exit {
			if !strings.HasPrefix(string(f.Payload), `{"code":7,"pid":`) {
				t.Fatalf("exit frame %q", f.Payload)
			}
			return
		}
	}
	t.Fatal("no Exit frame before the connection closed")
}

func TestCloseHangsUpProgram(t *testing.T) {
	r := start(t, "", "sh")
	c := dial(t, r.opts.Socket)
	if err := c.Send(Close, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.finished:
	case <-time.After(10 * time.Second):
		t.Fatal("program was not hung up")
	}
}

// A Close that arrives the moment the holder answers still stops the program.
func TestCloseRightAfterStart(t *testing.T) {
	for i := range 100 {
		r := start(t, "", "sleep", "60")
		c, err := Dial(r.opts.Socket)
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		if err := c.Send(Close, nil); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		select {
		case <-r.finished:
		case <-time.After(5 * time.Second):
			t.Fatalf("run %d: program still running 5 s after Close", i)
		}
		c.Close()
	}
}

// A Close, an InfoRequest or a Resize that is still being handled as the
// program exits must not touch the pty once Run has closed it: run marks the
// holder exited and Run then closes the pty, which here happens alongside.
// Under -race this failed (holder.go's hangup read the pty's fd as Run's
// deferred Close wrote it); the program had been hung up, exited and been
// reaped between hangup's check of done and its ioctl.
func TestPtyNotUsedAfterRunClosesIt(t *testing.T) {
	for i := range 20 {
		cmd := exec.Command("sleep", "60")
		ptmx, err := pty.Start(cmd)
		if err != nil {
			t.Fatal(err)
		}
		h := &holder{ptmx: ptmx, pid: cmd.Process.Pid, ring: NewRing(1024), done: make(chan struct{})}
		closed := make(chan struct{})
		go func() {
			h.mu.Lock()
			h.exited = true
			h.mu.Unlock()
			ptmx.Close()
			close(closed)
		}()
		switch i % 3 {
		case 0:
			h.hangup()
		case 1:
			h.info()
		case 2:
			h.resize(100, 30)
		}
		<-closed
		cmd.Process.Kill()
		cmd.Wait()
		close(h.done)
	}
}

// A program that ignores SIGHUP is killed once it has had its chance to exit.
func TestCloseIgnoringHangup(t *testing.T) {
	dir := shortDir(t)
	r := start(t, dir, "sh", "-c", `trap "" HUP; touch ready; exec sleep 60`)
	c := dial(t, r.opts.Socket)
	waitFor(t, func() bool { _, err := os.Stat(filepath.Join(dir, "ready")); return err == nil }, "the trap")
	if err := c.Send(Close, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.finished:
	case <-time.After(5 * time.Second):
		t.Fatal("program still running 5 s after Close")
	}
}

// A hangup in the moment after the program has exited, before the holder
// has reaped it, signals nobody: the pty then has no foreground group, which
// the kernel reports as 0, and a SIGHUP to group 0 would go to the holder's
// own group. The hangup runs in a child process in a group of its own, so a
// regression fails this test rather than killing the test run.
func TestHangupAfterExitSignalsNoOneElse(t *testing.T) {
	if os.Getenv("INOUT_HANGUP_CHILD") == "1" {
		hangupAfterExit()
		return
	}
	child := exec.Command(os.Args[0], "-test.run=^TestHangupAfterExitSignalsNoOneElse$", "-test.count=1")
	child.Env = append(os.Environ(), "INOUT_HANGUP_CHILD=1")
	child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := child.CombinedOutput()
	if ws, ok := child.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		t.Fatalf("hangup sent %v to the holder's own process group\n%s", ws.Signal(), out)
	}
	if err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
}

// hangupAfterExit is the child's half of TestHangupAfterExitSignalsNoOneElse:
// it calls hangup for a program that has exited while the holder still counts
// it as running, then waits long enough for a stray SIGHUP to arrive.
func hangupAfterExit() {
	cmd := exec.Command("true")
	ptmx, err := pty.Start(cmd)
	if err != nil {
		panic(err)
	}
	defer ptmx.Close()
	cmd.Wait()
	h := &holder{ptmx: ptmx, pid: cmd.Process.Pid, done: make(chan struct{})}
	h.hangup()
	time.Sleep(200 * time.Millisecond)
}

// A Close that arrives once the program has been reaped (the holder is still
// draining its output) signals nothing: the pid and its group may belong to
// another process by then. A live sleep stands in for that other process.
func TestHangupAfterReapSignalsNothing(t *testing.T) {
	other := exec.Command("sleep", "60")
	ptmx, err := pty.Start(other)
	if err != nil {
		t.Fatal(err)
	}
	defer ptmx.Close()
	exited := make(chan struct{})
	go func() { other.Wait(); close(exited) }()
	defer func() { syscall.Kill(-other.Process.Pid, syscall.SIGKILL); <-exited }()

	h := &holder{ptmx: ptmx, pid: other.Process.Pid, done: make(chan struct{})}
	close(h.done)
	h.hangup()
	select {
	case <-exited:
		t.Fatal("hangup signalled a pid the holder had already reaped")
	case <-time.After(200 * time.Millisecond):
	}
}

// Review Focus 4: a burst of output with no server reading it.
func TestBurstWithNobodyReading(t *testing.T) {
	dir := shortDir(t)
	big := bytes.Repeat([]byte("0123456789abcdefghijklmnopqrstuvwxyz"), 5*1024*1024/36+1)[:5*1024*1024]
	if err := os.WriteFile(filepath.Join(dir, "big"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	r := start(t, dir, "sh", "-c", "cat big; touch done; sleep 30")
	waitFor(t, func() bool { _, err := os.Stat(filepath.Join(dir, "done")); return err == nil }, "cat to finish")
	c := dial(t, r.opts.Socket)
	if got := nextOutput(t, c); !bytes.Equal(got, big) {
		t.Fatalf("replay is %d bytes, want all %d", len(got), len(big))
	}
}

func TestInfo(t *testing.T) {
	dir := shortDir(t)
	r := start(t, dir, "sh")
	c := dial(t, r.opts.Socket)
	want, _ := filepath.EvalSymlinks(dir)
	shUp(t, c)
	info := requestInfo(t, c)
	if info.Name != "sh" || info.Cwd != want || info.PID != c.Hello().PID {
		t.Fatalf("info %+v, want sh in %s", info, want)
	}
	// The foreground process, not the shell, once the shell runs something.
	if err := c.Send(Input, []byte("sleep 30\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		info = requestInfo(t, c)
		return info.Name == "sleep"
	}, "sleep to be in the foreground")
	if info.Cwd != want || info.PID == c.Hello().PID {
		t.Fatalf("info %+v, want sleep's own process group in %s", info, want)
	}
}

// Info is answered straight away, without running lsof, so a server asking
// several holders at once gets every answer inside its timeout. Any one answer
// can be held up by a busy Mac, so it is the quickest that counts: running a
// program for each would make every one of them slow.
func TestInfoIsQuick(t *testing.T) {
	oldLsof := lsofCwd
	t.Cleanup(func() { lsofCwd = oldLsof }) // runs after the holder below has stopped
	var lsofs atomic.Int32
	lsofCwd = func(pid int) string {
		lsofs.Add(1)
		return oldLsof(pid)
	}
	dir := shortDir(t)
	r := start(t, dir, "sh")
	c := dial(t, r.opts.Socket)
	want, _ := filepath.EvalSymlinks(dir)
	shUp(t, c)
	quickest := time.Hour
	for range 5 {
		at := time.Now()
		info := requestInfo(t, c)
		quickest = min(quickest, time.Since(at))
		if info.Name != "sh" || info.Cwd != want {
			t.Fatalf("info %+v, want sh in %s", info, want)
		}
	}
	if n := lsofs.Load(); n > 0 {
		t.Fatalf("lsof was run %d times, want the kernel asked instead", n)
	}
	if quickest > 100*time.Millisecond {
		t.Fatalf("the quickest info took %v, want well under 100ms", quickest)
	}
}

// When the kernel can't say a process's folder, lsof is run for it, but one
// at a time, and its answer is reused rather than asked for again.
func TestFolderFallsBackToOneLsofAtATime(t *testing.T) {
	oldProc, oldLsof := procCwd, lsofCwd
	t.Cleanup(func() { procCwd, lsofCwd = oldProc, oldLsof })
	procCwd = func(int) (string, error) { return "", errors.New("no answer") }
	var runs atomic.Int32
	release := make(chan struct{})
	lsofCwd = func(pid int) string {
		runs.Add(1)
		<-release
		return "/folder"
	}
	var cc cwdCache
	first := make(chan string)
	go func() { first <- cc.of(7) }()
	waitFor(t, func() bool { return runs.Load() == 1 }, "lsof to start")
	if got := cc.of(7); got != "" {
		t.Fatalf("folder while lsof runs = %q, want none yet", got)
	}
	close(release)
	if got := <-first; got != "/folder" {
		t.Fatalf("folder from lsof = %q", got)
	}
	if got := cc.of(7); got != "/folder" || runs.Load() != 1 {
		t.Fatalf("folder asked again = %q after %d lsof runs, want /folder from the one run", got, runs.Load())
	}
}

type infoReply struct {
	PID  int    `json:"pid"`
	Name string `json:"name"`
	Cwd  string `json:"cwd"`
}

// shUp waits for the prompt of the holder's program, sh. macOS's /bin/sh runs
// bash in its own place as it starts, and while it does the kernel can't give
// its arguments, so for that moment its name is bash. At the prompt it's sh.
func shUp(t *testing.T, c *Conn) {
	t.Helper()
	readUntil(t, c, "$ ")
}

func requestInfo(t *testing.T, c *Conn) infoReply {
	t.Helper()
	if err := c.Send(InfoRequest, nil); err != nil {
		t.Fatal(err)
	}
	for f := range c.Frames() {
		if f.Type != Info {
			continue
		}
		var info infoReply
		if err := json.Unmarshal(f.Payload, &info); err != nil {
			t.Fatal(err)
		}
		return info
	}
	t.Fatal("no Info frame")
	return infoReply{}
}

// A server that stays connected but stops reading must not freeze the program.
func TestStuckServerIsDropped(t *testing.T) {
	old := sendTimeout
	sendTimeout = 500 * time.Millisecond
	t.Cleanup(func() { sendTimeout = old })
	dir := shortDir(t)
	big := bytes.Repeat([]byte("0123456789abcdefghijklmnopqrstuvwxyz"), 5*1024*1024/36+1)[:5*1024*1024]
	if err := os.WriteFile(filepath.Join(dir, "big"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	r := start(t, dir, "sh", "-c", "sleep 0.3; cat big; touch done; sleep 30")
	dial(t, r.opts.Socket) // never reads Frames()
	waitFor(t, func() bool { _, err := os.Stat(filepath.Join(dir, "done")); return err == nil }, "cat to finish")
	c := dial(t, r.opts.Socket)
	if got := nextOutput(t, c); !bytes.Equal(got, big) {
		t.Fatalf("replay is %d bytes, want all %d", len(got), len(big))
	}
}

// A program that stops reading input must not hold up Close.
func TestCloseWhileInputIsStuck(t *testing.T) {
	dir := shortDir(t)
	r := start(t, dir, "sh", "-c", "stty raw -echo; touch ready; sleep 30")
	c := dial(t, r.opts.Socket)
	waitFor(t, func() bool { _, err := os.Stat(filepath.Join(dir, "ready")); return err == nil }, "raw mode")
	chunk := bytes.Repeat([]byte("x"), 64<<10)
	for range 200 {
		if err := c.Send(Input, chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Send(Close, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.finished:
	case <-time.After(2 * time.Second):
		t.Fatal("program was not hung up within 2 s")
	}
}

func TestRefusesLiveSocket(t *testing.T) {
	r := start(t, "", "sh", "-c", "echo first; sleep 5")
	o := r.opts
	o.ExitFile = o.ExitFile + "2"
	if err := Run(o); err == nil {
		t.Fatal("a second holder started on a live socket")
	}
	c := dial(t, r.opts.Socket)
	readUntil(t, c, "first")
}

func TestStartFailureWritesExitFile(t *testing.T) {
	dir := shortDir(t)
	o := Options{ID: "t1", Argv: []string{"/nonexistent/program"}, Cwd: dir, Env: baseEnv(dir),
		Socket: filepath.Join(dir, "h.sock"), ExitFile: filepath.Join(dir, "h.exit")}
	if err := Run(o); err == nil {
		t.Fatal("expected an error")
	}
	if b, _ := os.ReadFile(o.ExitFile); strings.TrimSpace(string(b)) != `{"code":127}` {
		t.Fatalf("exit file is %q", b)
	}
	if _, err := os.Stat(o.Socket); !os.IsNotExist(err) {
		t.Fatalf("socket still there: %v", err)
	}
}

func TestSurvivesParentExit(t *testing.T) {
	dir := shortDir(t)
	bin := filepath.Join(dir, "inout")
	installInout(t, bin, "old1")
	state := filepath.Join(dir, "s")
	parent := exec.Command("sh", "-c", `"$0" hold --id p1 --cols 80 --rows 24 --cwd "$1" -- sh -c 'echo alive; sleep 30' >/dev/null 2>&1 &`, bin, dir)
	parent.Env = append(os.Environ(), "INOUT_STATE_DIR="+state)
	if out, err := parent.CombinedOutput(); err != nil {
		t.Fatalf("parent: %v\n%s", err, out)
	}
	socket := filepath.Join(state, "holders", "p1.sock")
	waitFor(t, func() bool { _, err := os.Stat(socket); return err == nil }, "holder socket")
	c := dial(t, socket)
	defer syscall.Kill(-c.Hello().PID, syscall.SIGKILL)
	readUntil(t, c, "alive")
	if err := c.Send(Close, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, err := os.Stat(socket); return os.IsNotExist(err) }, "holder to stop")
}

// Ruling H: an older connection that finishes attaching after a newer one is
// closed, and the newer one stays attached.
func TestNewestAcceptedWins(t *testing.T) {
	t.Cleanup(func() { beforeAttach = nil }) // runs after the holder below has stopped
	accepted, attach := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(attach) })
	defer release()
	beforeAttach = func(seq uint64) {
		if seq == 1 {
			close(accepted)
			<-attach
		}
	}
	r := start(t, "", "sh")
	older := make(chan error, 1)
	go func() {
		c, err := Dial(r.opts.Socket)
		if err == nil {
			c.Close()
		}
		older <- err
	}()
	select {
	case <-accepted:
	case err := <-older:
		t.Fatalf("the older connection ended before it was accepted: %v", err)
	}
	newer := dial(t, r.opts.Socket)
	nextOutput(t, newer) // replay: the newer one is attached
	release()
	if err := <-older; err == nil {
		t.Fatal("the older connection attached after the newer one")
	}
	if err := newer.Send(Input, []byte("echo st''ill\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, newer, "still\r\n")
}

func TestHelloSaysHowWideThePtyWas(t *testing.T) {
	r := start(t, "", "sh", "-c", "stty raw -echo; echo ready; exec cat")
	c := dial(t, r.opts.Socket)
	readUntil(t, c, "ready")
	for _, w := range []struct {
		cols, rows int
		say        string
	}{{30, 24, "narrow"}, {30, 10, "shorter"}, {50, 10, ""}, {120, 10, "wide"}} {
		if err := c.Send(Resize, fmt.Appendf(nil, `{"cols":%d,"rows":%d}`, w.cols, w.rows)); err != nil {
			t.Fatal(err)
		}
		if w.say != "" {
			c.Send(Input, []byte(w.say))
			readUntil(t, c, w.say)
		}
	}
	again := dial(t, r.opts.Socket)
	replay := string(nextOutput(t, again))
	want := []Width{{0, 80}, {int64(strings.Index(replay, "narrow")), 30}, {int64(strings.Index(replay, "wide")), 120}}
	if got := again.Hello().Widths; !slices.Equal(got, want) {
		t.Fatalf("widths %v, want %v, for %q", got, want, replay)
	}
}

// A program can change the pty's size itself, as stty does.
func TestHelloSaysTheWidthAProgramSet(t *testing.T) {
	r := start(t, "", "sh", "-c", "stty cols 200; echo ready; exec cat")
	readUntil(t, dial(t, r.opts.Socket), "ready")
	h := dial(t, r.opts.Socket).Hello()
	if n := len(h.Widths); h.Cols != 200 || n == 0 || h.Widths[n-1].Cols != 200 {
		t.Fatalf("%d wide, with widths %v", h.Cols, h.Widths)
	}
}

func TestWidthsGoWithTheOutputTheyWereFor(t *testing.T) {
	h := &holder{ring: NewRing(10)}
	h.noteWidth(80)
	h.ring.Write([]byte("12345"))
	h.noteWidth(30)
	h.ring.Write([]byte("67890"))
	h.noteWidth(120)
	h.ring.Write([]byte("123"))
	if got, want := h.replayWidths(), []Width{{0, 80}, {2, 30}, {7, 120}}; !slices.Equal(got, want) {
		t.Fatalf("widths %v, want %v", got, want)
	}
	h.ring.Write([]byte("4567"))
	if got, want := h.replayWidths(), []Width{{0, 30}, {3, 120}}; !slices.Equal(got, want) {
		t.Fatalf("widths %v, want %v once the first has gone from the ring", got, want)
	}
	h.noteWidth(40)
	if len(h.widths) != 3 {
		t.Fatalf("the holder still has %v", h.widths)
	}
}

// A program that starts to listen for its size just after it was changed has
// missed that. One that asks to be told again is, once, a moment after the
// last change.
func TestSizeAgain(t *testing.T) {
	was := sizeAgainAfter
	sizeAgainAfter = 1500 * time.Millisecond
	t.Cleanup(func() { sizeAgainAfter = was })
	for _, again := range []bool{true, false} {
		r := startWith(t, func(o *Options) {
			o.SizeAgain = again
			o.Argv = []string{"sh", "-c", `read x; trap 'echo told $(stty size)' WINCH; echo listening; while :; do sleep 0.05; done`}
		})
		c := dial(t, r.opts.Socket)
		for _, size := range []string{`{"cols":70,"rows":20}`, `{"cols":68,"rows":20}`} {
			if err := c.Send(Resize, []byte(size)); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.Send(Input, []byte("go\r")); err != nil {
			t.Fatal(err)
		}
		readUntil(t, c, map[bool]string{true: "told 20 68", false: "listening"}[again])
		// Nothing more comes after that, or at all when it isn't asked for.
		time.Sleep(2 * sizeAgainAfter)
		c.Close()
		r2 := dial(t, r.opts.Socket)
		all := string(nextOutput(t, r2))
		want := 0
		if again {
			want = 1
		}
		if n := strings.Count(all, "told "); n != want {
			t.Errorf("told %d times with SizeAgain %v, want %d:\n%s", n, again, want, all)
		}
	}
}
