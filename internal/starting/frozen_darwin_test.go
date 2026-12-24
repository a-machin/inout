package starting

import (
	"bufio"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Of a program's children, only one that is a copy which never became a
// program is killed. One that has started is left alone, and so is any that
// isn't old enough, or is someone else's.
func TestOnlyAFrozenCopyIsKilled(t *testing.T) {
	// perl's fork makes a copy that never becomes a program; its second child
	// becomes sleep.
	cmd := exec.Command("/usr/bin/perl", "-e", `$|=1;
		my $copy = fork; if (!$copy) { sleep 60; exit }
		my $prog = fork; if (!$prog) { exec "/bin/sleep", "60" }
		print "$copy $prog\n"; sleep 60;`)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	var pids []int
	for _, f := range strings.Fields(line) {
		pid, _ := strconv.Atoi(f)
		pids = append(pids, pid)
	}
	t.Cleanup(func() {
		for _, pid := range append(pids, cmd.Process.Pid) {
			syscall.Kill(pid, syscall.SIGKILL)
		}
		cmd.Wait()
	})
	if len(pids) != 2 {
		t.Fatalf("perl said %q", line)
	}
	copied, program := pids[0], pids[1]
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if k, err := unix.SysctlKinfoProc("kern.proc.pid", program); err == nil && unix.ByteSliceToString(k.Proc.P_comm[:]) == "sleep" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("perl's second child never became sleep")
		}
	}
	time.Sleep(150 * time.Millisecond) // to be old enough

	end := func(parent int, age time.Duration) (got, noted []int) {
		return endFrozen(parent, age, func(pid int) { noted = append(noted, pid) }), noted
	}
	if got, _ := end(syscall.Getpid(), 0); len(got) != 0 {
		t.Errorf("killed %v, which are another program's", got)
	}
	if got, _ := end(cmd.Process.Pid, time.Hour); len(got) != 0 {
		t.Errorf("killed %v, which aren't old enough", got)
	}
	got, noted := end(cmd.Process.Pid, 100*time.Millisecond)
	if len(got) != 1 || got[0] != copied || len(noted) != 1 || noted[0] != copied {
		t.Errorf("killed %v, noted %v; want only %d", got, noted, copied)
	}
	if err := syscall.Kill(program, 0); err != nil {
		t.Errorf("the one that had started went too: %v", err)
	}
}
