package proc

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestParentAndName(t *testing.T) {
	if got, want := Parent(os.Getpid()), os.Getppid(); got != want {
		t.Fatalf("Parent(self) = %d, want %d", got, want)
	}
	if got, want := Name(os.Getpid()), filepath.Base(os.Args[0]); got != want {
		t.Fatalf("Name(self) = %q, want %q", got, want)
	}
}

func TestNameIsArgvZero(t *testing.T) {
	// /bin/sh started as sh is named sh, whatever binary it really runs.
	cmd := exec.Command("/bin/sh", "-c", "sleep 5")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	if got := Name(cmd.Process.Pid); got != "sh" {
		t.Fatalf("Name = %q, want sh", got)
	}
	if got := Parent(cmd.Process.Pid); got != os.Getpid() {
		t.Fatalf("Parent = %d, want %d", got, os.Getpid())
	}
}

// Gone is only what's known: a program that runs, or may, isn't.
func TestGone(t *testing.T) {
	for _, pid := range []int{os.Getpid(), 1, 0, -1} { // 1 is another user's
		if Gone(pid) {
			t.Errorf("%d is gone", pid)
		}
	}
	z := exec.Command("true")
	if err := z.Start(); err != nil {
		t.Fatal(err)
	}
	for range 500 { // exited, and not reaped yet
		if Gone(z.Process.Pid) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !Gone(z.Process.Pid) {
		t.Error("one that has exited isn't gone")
	}
	z.Wait()
	if !Gone(z.Process.Pid) {
		t.Error("one that was reaped isn't gone")
	}
}

func TestAlive(t *testing.T) {
	if !Alive(os.Getpid()) {
		t.Fatal("this process isn't alive")
	}
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if Alive(cmd.Process.Pid) {
		t.Fatalf("pid %d is alive after it was reaped", cmd.Process.Pid)
	}
	// Exited but not yet reaped is not alive either.
	z := exec.Command("true")
	if err := z.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { z.Wait() })
	deadline := 0
	for Alive(z.Process.Pid) && deadline < 200 {
		deadline++
		exec.Command("sleep", "0.01").Run()
	}
	if Alive(z.Process.Pid) {
		t.Fatal("a zombie counts as alive")
	}
	if Parent(-1) != 0 || Name(-1) != "" || Alive(-1) {
		t.Fatal("pid -1 gives answers")
	}
}

func TestArgsOfThisProcess(t *testing.T) {
	if got := Args(os.Getpid()); !slices.Equal(got, os.Args) {
		t.Fatalf("Args(self) = %q, want %q", got, os.Args)
	}
	if got := Args(0); got != nil {
		t.Fatalf("Args(0) = %q, want nil", got)
	}
	// The second command stops sh from replacing itself with sleep.
	cmd := exec.Command("/bin/sh", "-c", "sleep 5; :", "zero", "with space")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	if got := Args(cmd.Process.Pid); !slices.Equal(got, []string{"/bin/sh", "-c", "sleep 5; :", "zero", "with space"}) {
		t.Fatalf("Args(sh) = %q", got)
	}
}

func TestNameIsArgvZeroNotComm(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash isn't on PATH")
	}
	// comm would be "sleep", and the kernel cuts it at 15 characters.
	cmd := exec.Command(bash, "-c", "exec -a my-very-long-program-name sleep 5")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	want := "my-very-long-program-name"
	for i := 0; i < 200; i++ {
		if Name(cmd.Process.Pid) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("Name = %q, want %q", Name(cmd.Process.Pid), want)
}

// A program has the terminal while its group is in the foreground and it
// runs: not once it is stopped, in the background, gone, or with no terminal.
func TestHasTerminal(t *testing.T) {
	becomes := func(pid int, want bool, what string) {
		t.Helper()
		for range 500 {
			if HasTerminal(pid) == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s: HasTerminal = %v", what, !want)
	}
	cmd := exec.Command("cat")
	tty, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait(); tty.Close() })
	pid := cmd.Process.Pid
	becomes(pid, true, "in the foreground")
	if got := Front(pid); got != pid {
		t.Fatalf("in front of its terminal is %d, want %d", got, pid)
	}
	syscall.Kill(pid, syscall.SIGSTOP)
	becomes(pid, false, "stopped")
	syscall.Kill(pid, syscall.SIGCONT)
	becomes(pid, true, "continued")

	sh := exec.Command("/bin/sh", "-c", "set -m; sleep 30 & echo $!; wait")
	tty2, err := pty.Start(sh)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sh.Process.Kill(); sh.Wait(); tty2.Close() })
	line, err := bufio.NewReader(tty2).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	job, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(job, syscall.SIGKILL) })
	if !Alive(job) || HasTerminal(job) {
		t.Fatalf("a background job: alive %v, HasTerminal %v", Alive(job), HasTerminal(job))
	}

	none := exec.Command("sleep", "30")
	none.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := none.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { none.Process.Kill(); none.Wait() })
	if HasTerminal(none.Process.Pid) || HasTerminal(0) || HasTerminal(-1) {
		t.Fatal("a process with no terminal, or no process, has one")
	}
	cmd.Process.Kill()
	cmd.Wait()
	if HasTerminal(pid) {
		t.Fatal("a process that has gone has the terminal")
	}
}

func TestStarted(t *testing.T) {
	before := time.Now()
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	// Linux gives it to the second, and its clock ticks can be a second out.
	if at := Started(cmd.Process.Pid); at.Before(before.Add(-3*time.Second)) || at.After(time.Now().Add(2*time.Second)) {
		t.Errorf("started at %v, want about %v", at, before)
	}
	if at := Started(0); !at.IsZero() {
		t.Errorf("no process started at %v", at)
	}
}

func TestProgramHasTheFolderOfOneFoundOnPath(t *testing.T) {
	path, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command(path, "60")
	c.Args[0] = "sleep" // as a shell starts it
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { c.Process.Kill(); c.Wait() }()
	if got := Program(c.Process.Pid); !strings.Contains(got, "/") {
		t.Fatalf("Program = %q, want where it is (%s)", got, path)
	}
	if got := Program(0); got != "" {
		t.Fatalf("Program(0) = %q", got)
	}
}
