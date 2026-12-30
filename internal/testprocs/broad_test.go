package testprocs

import (
	"os/exec"
	"syscall"
	"testing"
)

// TestKillContainingRefusesWhatFitsAnything: a test whose folder came out empty
// would otherwise end every program of whoever runs it. It's asked of tooBroad,
// as finding out from KillContaining would.
func TestKillContainingRefusesWhatFitsAnything(t *testing.T) {
	for _, s := range []string{"", "/", " ", "//", "/tmp/", "/tmp/..", "/private/tmp/", "/Users/", "/Users/bob/", "/home/bob/work/", "sleep", "hold --id  ", "hold --id "} {
		if !tooBroad(s) {
			t.Errorf("%q isn't refused", s)
		}
	}
	for _, s := range []string{"/tmp/io12345/io678/", "hold --id b1 ", "hold --id 9485cdcf553bd766 "} {
		if tooBroad(s) {
			t.Errorf("%q is refused", s)
		}
	}
}

func TestKillContainingStopsWhatItsFor(t *testing.T) {
	c := exec.Command("sh", "-c", "sleep 60; : "+t.TempDir()+"/")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	KillContaining(c.Args[2][len("sleep 60; : "):])
	c.Wait()
	if ws := c.ProcessState.Sys().(syscall.WaitStatus); ws.Signal() != syscall.SIGKILL {
		t.Fatalf("ended with %v", c.ProcessState)
	}
}
