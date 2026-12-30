// Package testprocs finds and stops the processes a test started. It asks the
// kernel, not ps or pgrep: ps takes half a second on a Mac with a lot
// running, several times in a test, and pgrep asks a system service
// (sysmond) that isn't always there.
package testprocs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/AaronMachin/inout/internal/proc"
)

// Proc is one running process.
type Proc struct {
	PID, PPID int
	Command   string // the full command line
	Program   string // the file it was started from
}

// List is every process of this user's running now, by pid. It is empty if
// the kernel can't be asked.
func List() []Proc {
	var procs []Proc
	for pid, ppid := range parents() {
		if args := proc.Args(pid); len(args) > 0 { // none for one that has exited
			procs = append(procs, Proc{PID: pid, PPID: ppid, Command: strings.Join(args, " "), Program: proc.Program(pid)})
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

// StartedFrom is every process whose program is in dir, a folder's full path,
// and every process under one of those. A process that only names dir in its
// arguments isn't one.
func StartedFrom(dir string) ([]Proc, error) {
	if !filepath.IsAbs(dir) || tooBroad(dir+"/") {
		return nil, fmt.Errorf("%q isn't one folder of a throwaway's", dir)
	}
	all := List()
	if len(all) == 0 {
		return nil, errors.New("couldn't list what's running")
	}
	pids := map[int]bool{}
	for _, pid := range startedFrom(strings.TrimPrefix(filepath.Clean(dir), "/private"), all) {
		pids[pid] = true
	}
	return slices.DeleteFunc(all, func(p Proc) bool { return !pids[p.PID] }), nil
}

// tooBroad is whether programs that aren't a test's or a throwaway's could
// have s in their command line: it isn't a holder's with an id, nor a folder
// inside a temporary one, as when the variable it's made from was empty.
func tooBroad(s string) bool {
	if id, isHolder := strings.CutPrefix(s, "hold --id"); isHolder {
		return strings.TrimSpace(id) == ""
	}
	for _, temp := range []string{"/tmp", "/private/tmp", os.TempDir()} {
		if in, err := filepath.Rel(temp, s); err == nil && in != "." && in != ".." && !strings.HasPrefix(in, "../") {
			return false
		}
	}
	return true
}

// KillContaining sends SIGKILL to every process whose command line contains
// s, which should be a test's own temp folder so nothing else matches, and
// first to the process group of each process they started (a holder's
// program leads its own group). It panics when s could be in anyone's: with an
// empty folder that was every program of whoever ran the tests.
func KillContaining(s string) {
	if tooBroad(s) {
		panic(fmt.Sprintf("KillContaining(%q) would end programs that aren't the test's", s))
	}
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
