package testprocs

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestListHasThisProcessAndItsChild(t *testing.T) {
	child := exec.Command("sleep", "60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { child.Process.Kill(); child.Wait() }()
	var self, found bool
	for _, p := range List() {
		self = self || p.PID == os.Getpid() && p.PPID == os.Getppid() && strings.HasPrefix(p.Command, os.Args[0])
		found = found || p.PID == child.Process.Pid && p.PPID == os.Getpid() && p.Command == "sleep 60"
	}
	if !self || !found {
		t.Fatalf("listed this process: %v, its child: %v", self, found)
	}
}

func BenchmarkList(b *testing.B) {
	for b.Loop() {
		List()
	}
}
