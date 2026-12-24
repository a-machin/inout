package app

import (
	"context"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/perflog"
)

const startingEnv = "INOUT_TEST_STARTING"

// The terminal's window closing while InOut is still starting ends the log of
// slow moments with what it had: main.go's own way of ending it never runs.
func TestTheTerminalClosingWhileInOutStartsKeepsTheLog(t *testing.T) {
	if dir := os.Getenv(startingEnv); dir != "" {
		startingWindow(dir)
		return
	}
	if signal.Ignored(syscall.SIGHUP) {
		t.Skip("these tests were started with hangups ignored, and so would it be")
	}
	dir := t.TempDir()
	c := exec.Command(os.Args[0], "-test.run=^TestTheTerminalClosingWhileInOutStartsKeepsTheLog$")
	c.Env = append(os.Environ(), startingEnv+"="+dir, "INOUT_PERF_LOG=")
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	late := time.AfterFunc(30*time.Second, func() { _ = c.Process.Kill() })
	defer late.Stop()
	said := make([]byte, len("starting"))
	if _, err := io.ReadFull(out, said); err != nil {
		t.Fatal(err)
	}
	if err := c.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, out)
	err = c.Wait()
	if ws, ok := c.ProcessState.Sys().(syscall.WaitStatus); !ok || ws.Signal() != syscall.SIGHUP {
		t.Fatalf("it ended with %v, want the hangup", err)
	}
	list, err := perflog.Load(dir, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		if e.Kind == perflog.KindSlow {
			return
		}
	}
	t.Fatalf("what was slow isn't in the log: %+v", list)
}

// startingWindow is a window whose server never answers, with something slow
// that the log hasn't written yet.
func startingWindow(dir string) {
	defer perflog.Start(dir, perflog.Window)()
	o := NewOpening(Options{}, func(ctx context.Context, _ Say) (Server, error) {
		perflog.Since(perflog.Waited, "list", time.Now().Add(-time.Second))
		_, _ = io.Copy(os.Stdout, strings.NewReader("starting"))
		<-ctx.Done()
		return nil, ctx.Err()
	})
	_, _ = tea.NewProgram(o, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithFilter(Filter)).Run()
	o.Left()
}
