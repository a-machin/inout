// Package testprocs finds and stops the processes a test started. It asks the
// kernel, not ps or pgrep: ps takes half a second on a Mac with a lot
// running, several times in a test, and pgrep asks a system service
// (sysmond) that isn't always there.
package testprocs

import (
	"slices"
	"strings"
	"syscall"

	"github.com/AaronMachin/inout/internal/proc"
)

// Proc is one running process.
type Proc struct {
	PID, PPID int
	Command   string // the full command line
}

// List is every process of this user's running now, by pid. It is empty if
// the kernel can't be asked.
func List() []Proc {
	var procs []Proc
	for pid, ppid := range parents() {
		if args := proc.Args(pid); len(args) > 0 { // none for one that has exited
			procs = append(procs, Proc{PID: pid, PPID: ppid, Command: strings.Join(args, " ")})
		}
	}
	slices.SortFunc(procs, func(a, b Proc) int { return a.PID - b.PID })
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
