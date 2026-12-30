package holder

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// waitForFirst has a holder nobody has connected to wait as long as d.
func waitForFirst(t *testing.T, d time.Duration) {
	was := firstWait
	firstWait = d
	t.Cleanup(func() { firstWait = was })
}

func finishes(t *testing.T, finished <-chan struct{}) {
	t.Helper()
	select {
	case <-finished:
	case <-time.After(30 * time.Second):
		t.Fatal("the holder didn't stop")
	}
}

// A server that connects only once the program has ended still gets what it
// printed and how it ended, and the holder goes as soon as it has.
func TestAProgramThatEndsBeforeTheServerConnects(t *testing.T) {
	waitForFirst(t, time.Hour)
	r := start(t, "", "sh", "-c", "echo printed; exit 3")
	waitFor(t, func() bool { _, err := os.Stat(r.opts.ExitFile); return err == nil }, "the program to end")
	c := dial(t, r.opts.Socket)
	var printed, exit string
	for f := range c.Frames() {
		switch f.Type {
		case Output:
			printed += string(f.Payload)
		case Exit:
			exit = string(f.Payload)
		}
	}
	if !strings.Contains(printed, "printed") || !strings.HasPrefix(exit, `{"code":3,"pid":`) {
		t.Fatalf("got %q and exit %q", printed, exit)
	}
	finishes(t, r.finished)
}

// Only a holder no server has connected to waits: not one whose tab is closed,
// nor one whose server has been and gone.
func TestNoWaitOnceAServerHasConnected(t *testing.T) {
	waitForFirst(t, time.Hour)
	closed := start(t, "", "cat")
	if err := dial(t, closed.opts.Socket).Send(Close, nil); err != nil {
		t.Fatal(err)
	}
	finishes(t, closed.finished)

	left := start(t, "", "sh", "-c", "while [ ! -e go ]; do sleep 0.02; done")
	dial(t, left.opts.Socket).Close()
	if err := os.WriteFile(filepath.Join(left.opts.Cwd, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	finishes(t, left.finished)
}

// Nor does one carried over a reload.
func TestNoWaitForAHolderCarriedOver(t *testing.T) {
	waitForFirst(t, time.Hour)
	dir := shortDir(t)
	o := Options{ID: "c1", Cwd: dir, Socket: filepath.Join(dir, "h.sock"), ExitFile: filepath.Join(dir, "h.exit"),
		Carried: filepath.Join(dir, "carried.json"), Inout: os.Args[0]}
	ln, err := net.Listen("unix", o.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	lnFile, err := ln.(*net.UnixListener).File()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", "exit 5")
	ptmx, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	// resume closes the two it's given, so it has copies to itself.
	fds := []int{dupFD(t, ptmx), dupFD(t, lnFile)}
	ptmx.Close()
	lnFile.Close()
	b, _ := json.Marshal(carried{PTY: fds[0], Listener: fds[1], PID: cmd.Process.Pid, Started: time.Now()})
	if err := os.WriteFile(o.Carried, b, 0o600); err != nil {
		t.Fatal(err)
	}
	finished := make(chan struct{})
	go func() { defer close(finished); err = Run(o) }()
	finishes(t, finished)
	if got, _ := os.ReadFile(o.ExitFile); err != nil || !strings.HasPrefix(strings.TrimSpace(string(got)), `{"code":5,"pid":`) {
		t.Fatalf("exit file %q, %v", got, err)
	}
}

func dupFD(t *testing.T, f *os.File) int {
	t.Helper()
	fd, err := syscall.Dup(int(f.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	return fd
}
