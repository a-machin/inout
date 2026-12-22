package testprocs

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

var run *Run

func TestMain(m *testing.M) {
	run = Guard()
	if os.Getenv(splitEnv) != "" {
		run.Exit(run.Tests(m, 2))
	}
	run.Exit(m.Run())
}

const guardChildEnv = "INOUT_GUARD_CHILD"

// TestGuardChild is the test run that TestGuard cuts short: it starts a
// program from its own folder, as a server starts a holder (a session of its
// own), which starts another, and leaves both running.
func TestGuardChild(t *testing.T) {
	how := os.Getenv(guardChildEnv)
	if how == "" {
		t.Skip("TestGuard runs this")
	}
	sh := filepath.Join(run.Dir, "sh")
	if err := os.Symlink("/bin/sh", sh); err != nil {
		t.Fatal(err)
	}
	holder := exec.Command(sh, "-c", "sleep 300 & echo $!; wait")
	holder.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	program, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("started %s %d %s %s\n", run.Dir, holder.Process.Pid, strings.TrimSpace(program), t.TempDir())
	if how != "ends" {
		select {}
	}
}

// Whatever ends a test run, what it started goes too, its folder with it,
// and nothing else does: not even a program that has the folder's name in its
// arguments, as a Claude tab asked about a test would.
func TestGuard(t *testing.T) {
	for _, how := range []string{"ends", "killed", "interrupted", "interrupted in the background", "times out"} {
		t.Run(how, func(t *testing.T) {
			timeout := "1m"
			if how == "times out" {
				timeout = "1s"
			}
			child := exec.Command(os.Args[0], "-test.run=^TestGuardChild$", "-test.timeout="+timeout)
			if how == "interrupted in the background" { // started as a shell starts a job in the background
				child = exec.Command("/bin/sh", append([]string{"-c", `trap '' INT; exec "$0" "$@"`}, child.Args...)...)
			}
			child.Env = append(os.Environ(), guardChildEnv+"="+how)
			out, err := child.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			line, err := bufio.NewReader(out).ReadString('\n')
			f := strings.Fields(line)
			if err != nil || len(f) != 5 || f[0] != "started" {
				t.Fatalf("the child said %q (%v)", line, err)
			}
			dir, temp := f[1], f[4]
			if !strings.HasPrefix(temp, dir+"/") {
				t.Errorf("a test's temp folder is %s, not in the run's folder %s", temp, dir)
			}
			other := exec.Command("/bin/sh", "-c", "sleep 60; : "+dir+"/sh")
			other.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := other.Start(); err != nil {
				t.Fatal(err)
			}
			otherGone := make(chan struct{})
			go func() { other.Wait(); close(otherGone) }()
			defer func() { syscall.Kill(-other.Process.Pid, syscall.SIGKILL); <-otherGone }()

			switch how {
			case "killed":
				child.Process.Kill()
			case "interrupted", "interrupted in the background":
				child.Process.Signal(os.Interrupt)
			}
			go child.Wait()

			for _, s := range f[2:4] {
				pid, err := strconv.Atoi(s)
				if err != nil {
					t.Fatal(err)
				}
				waitGone(t, "process "+s, func() bool { return syscall.Kill(pid, 0) == nil })
			}
			waitGone(t, dir, func() bool { _, err := os.Stat(dir); return err == nil })
			select {
			case <-otherGone:
				t.Error("a program the run didn't start was stopped")
			default:
			}
		})
	}
}

func waitGone(t *testing.T, what string, there func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); there(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s is still there", what)
		}
	}
}
