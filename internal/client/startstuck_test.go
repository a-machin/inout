package client

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	begin "github.com/AaronMachin/inout/internal/starting"
)

// isServerStart is whether cmd is a server being started.
func isServerStart(cmd *exec.Cmd) bool { return cmd.Args[len(cmd.Args)-1] == "server" }

// When macOS freezes the start of the server, the loading screen says so, and
// it's started again, once.
func TestAServerThatFrozeIsStartedAgain(t *testing.T) {
	setup(t)
	kill, pid := make(chan struct{}), make(chan int, 1)
	var tries atomic.Int64
	t.Cleanup(begin.StandIn(func(cmd *exec.Cmd) error {
		if !isServerStart(cmd) || tries.Add(1) > 1 {
			return cmd.Start()
		}
		<-kill // then the start ends as if all were well, and the program is dead
		cmd.Path, cmd.Args = "/bin/sh", []string{"sh", "-c", "kill -9 $$"}
		err := cmd.Start()
		pid <- cmd.Process.Pid
		return err
	}, func() []int { close(kill); return []int{<-pid} },
		begin.Limits{Held: 20 * time.Millisecond, Try: []time.Duration{100 * time.Millisecond, 30 * time.Second}, End: 5 * time.Second}))
	var said []string
	c, err := ConnectSaying(ctx(t), func(what, more string) { said = append(said, strings.TrimSpace(what+" "+more)) })
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if want := []string{SaysStarting, SaysStarting + " " + saysSlow}; !slices.Equal(said, want) || tries.Load() != 2 {
		t.Errorf("it says %q after %d tries, want %q after 2", said, tries.Load(), want)
	}
}

// Leaving while the start is held up doesn't wait for it.
func TestLeavingWhileTheServersStartIsHeldUp(t *testing.T) {
	setup(t)
	release := make(chan struct{})
	restore := begin.StandIn(func(cmd *exec.Cmd) error {
		if isServerStart(cmd) {
			<-release
			return errors.New("never started")
		}
		return cmd.Start()
	}, func() []int { return nil }, begin.Limits{Held: 20 * time.Millisecond, Try: []time.Duration{time.Hour}, End: 20 * time.Millisecond})
	t.Cleanup(func() { restore(); close(release) })
	leaving, leave := context.WithCancel(ctx(t))
	left := make(chan error, 1)
	go func() {
		_, err := ConnectSaying(leaving, func(_, more string) {
			if more == saysSlow {
				leave()
			}
		})
		left <- err
	}()
	select {
	case err := <-left:
		if err == nil {
			t.Error("it connected to a server that never started")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("it's still waiting")
	}
}
