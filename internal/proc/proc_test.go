package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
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
