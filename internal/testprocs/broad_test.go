package testprocs

import (
	"os/exec"
	"slices"
	"syscall"
	"testing"
)

// TestWhatFitsAnythingIsRefused: a test whose folder came out empty would
// otherwise end every program of whoever runs it. Only the choosing is tried
// here, with made-up programs, and never the stopping.
func TestWhatFitsAnythingIsRefused(t *testing.T) {
	all := []Proc{
		{PID: 11, PPID: 1, Command: "/usr/bin/editor /tmp/io1/plan.md"},
		{PID: 12, PPID: 1, Command: "inout hold --id 9485cdcf553bd766 --cols 80"},
		{PID: 13, PPID: 12, Command: "-zsh"},
		{PID: 14, PPID: 1, Command: "/tmp/io12/b/inout server"},
	}
	for _, s := range []string{"", "/", " ", "//", "/tmp/", "/tmp/..", "/tmp/../", "/private/tmp/", "/Users/", "/Users/bob/", "/home/bob/work/", "sleep",
		"/tmp/io", "/tmp/io1", "hold --id", "hold --id ", "hold --id  ", "hold --id 9", "hold --id 9485cdcf553bd766"} {
		if matched, started, err := containing(s, all); err == nil || len(matched)+len(started) != 0 {
			t.Errorf("%q chose %v and %v (%v)", s, matched, started, err)
		}
	}
	for s, want := range map[string][2][]int{
		"/tmp/io12/":                  {{14}, nil},
		"hold --id 9485cdcf553bd766 ": {{12}, {13}},
		"hold --id 9 ":                {nil, nil},
	} {
		if matched, started, err := containing(s, all); err != nil || !slices.Equal(matched, want[0]) || !slices.Equal(started, want[1]) {
			t.Errorf("%q chose %v and %v (%v), want %v", s, matched, started, err, want)
		}
	}
}

func TestStartedFromRefusesWhatIsNoThrowaways(t *testing.T) {
	for _, dir := range []string{"", "/", ".", "/tmp", "/private/tmp", "/Users", "tmp/io1"} {
		if procs, err := StartedFrom(dir); err == nil || len(procs) != 0 {
			t.Errorf("%q gave %d programs (%v)", dir, len(procs), err)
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
