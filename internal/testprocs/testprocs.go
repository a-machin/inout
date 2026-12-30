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
// have s in their command line. It's only safe when it's a folder inside a
// temporary one, with the / after it, or a holder's id with the space after it:
// an empty variable gives neither, and without its end one name is the start of
// others.
func tooBroad(s string) bool {
	if id, isHolder := strings.CutPrefix(s, "hold --id "); isHolder {
		id, ended := strings.CutSuffix(id, " ")
		return !ended || id == "" || strings.Contains(id, " ")
	}
	if !strings.HasSuffix(s, "/") {
		return true
	}
	for _, temp := range []string{"/tmp", "/private/tmp", os.TempDir()} {
		if in, err := filepath.Rel(temp, s); err == nil && in != "." && in != ".." && !strings.HasPrefix(in, "../") {
			return false
		}
	}
	return true
}

// containing is the processes of all whose command line contains s, and those
// they started that don't, or an error when s could be in anyone's.
func containing(s string, all []Proc) (matched, started []int, err error) {
	if tooBroad(s) {
		return nil, nil, fmt.Errorf("%q could be in the command line of a program that isn't the test's", s)
	}
	is := map[int]bool{}
	for _, p := range all {
		if strings.Contains(p.Command, s) {
			is[p.PID] = true
			matched = append(matched, p.PID)
		}
	}
	for _, p := range all {
		if is[p.PPID] && !is[p.PID] {
			started = append(started, p.PID)
		}
	}
	return matched, started, nil
}

// KillContaining sends SIGKILL to every process whose command line contains
// s, which should be a test's own temp folder so nothing else matches, and
// first to the process group of each process they started (a holder's
// program leads its own group). It panics when s could be in anyone's: with an
// empty folder that was every program of whoever ran the tests.
func KillContaining(s string) {
	matched, started, err := containing(s, List())
	if err != nil {
		panic(err)
	}
	for _, pid := range started {
		syscall.Kill(-pid, syscall.SIGKILL)
		syscall.Kill(pid, syscall.SIGKILL)
	}
	for _, pid := range matched {
		syscall.Kill(pid, syscall.SIGKILL)
	}
}
