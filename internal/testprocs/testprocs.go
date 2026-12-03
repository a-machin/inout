// Package testprocs finds and stops the processes a test started. It reads
// the process list with ps, not pgrep: pgrep asks a system service (sysmond)
// that isn't always there, and a test must not depend on one.
package testprocs

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// Proc is one running process.
type Proc struct {
	PID, PPID int
	Command   string // the full command line
}

// List is every process running now. It is empty if ps fails.
func List() []Proc {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,command=").Output()
	if err != nil {
		return nil
	}
	var procs []Proc
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil {
			continue
		}
		// Keep the command's own spacing: it starts after the two numbers.
		rest := strings.TrimSpace(line)
		rest = strings.TrimSpace(rest[len(f[0]):])
		rest = strings.TrimSpace(rest[len(f[1]):])
		procs = append(procs, Proc{PID: pid, PPID: ppid, Command: rest})
	}
	return procs
}

// Matching is every running process whose command line ok accepts.
func Matching(ok func(command string) bool) []Proc {
	var procs []Proc
	for _, p := range List() {
		if ok(p.Command) {
			procs = append(procs, p)
		}
	}
	return procs
}

// ChildOf is the first process started by one of parents whose command line
// is exactly command, or nil.
func ChildOf(parents []Proc, command string) *Proc {
	all := List()
	for _, parent := range parents {
		for i, p := range all {
			if p.PPID == parent.PID && p.Command == command {
				return &all[i]
			}
		}
	}
	return nil
}

// KillContaining sends SIGKILL to every process whose command line contains
// s, which should be a test's own temp folder so nothing else matches, and
// first to the process group of each process they started (a holder's
// program leads its own group).
func KillContaining(s string) {
	all := List()
	matched := map[int]bool{}
	for _, p := range all {
		if strings.Contains(p.Command, s) {
			matched[p.PID] = true
		}
	}
	for _, p := range all {
		if matched[p.PPID] && !matched[p.PID] {
			syscall.Kill(-p.PID, syscall.SIGKILL)
			syscall.Kill(p.PID, syscall.SIGKILL)
		}
	}
	for pid := range matched {
		syscall.Kill(pid, syscall.SIGKILL)
	}
}
