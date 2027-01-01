//go:build !darwin

// Package proc answers questions about other processes: their parent, the
// name and command line they were started with, and whether they still run.
package proc

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// stat is pid's /proc stat line after the command (which may hold spaces
// and brackets): state, ppid, and so on.
func stat(pid int) []string {
	if pid <= 0 {
		return nil
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return nil
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return nil
	}
	return strings.Fields(s[i+1:])
}

// Parent is pid's parent's pid, or 0 when pid isn't running.
func Parent(pid int) int {
	f := stat(pid)
	if len(f) < 2 {
		return 0
	}
	ppid, _ := strconv.Atoi(f[1])
	return ppid
}

// Started is when pid started, to the second, the zero time when it isn't
// running. /proc/<pid>'s own time isn't it: that can be made again later.
func Started(pid int) time.Time {
	const startTime = 19 // the field in stat, in ticks since the computer started
	const ticksASecond = 100
	f := stat(pid)
	if len(f) <= startTime || !Alive(pid) {
		return time.Time{}
	}
	ticks, err := strconv.ParseInt(f[startTime], 10, 64)
	if err != nil {
		return time.Time{}
	}
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}
	}
	for line := range strings.Lines(string(b)) {
		if at, ok := strings.CutPrefix(line, "btime "); ok {
			boot, err := strconv.ParseInt(strings.TrimSpace(at), 10, 64)
			if err != nil {
				return time.Time{}
			}
			return time.Unix(boot+ticks/ticksASecond, 0)
		}
	}
	return time.Time{}
}

// Stopped reports whether pid is stopped, as a program is by ctrl+z.
func Stopped(pid int) bool {
	f := stat(pid)
	return len(f) > 0 && f[0] == "T"
}

// Alive reports whether pid is running: it exists and hasn't exited.
func Alive(pid int) bool {
	f := stat(pid)
	return len(f) > 0 && f[0] != "Z" && f[0] != "X"
}

// exited reports whether pid has exited and not been reaped yet.
func exited(pid int) bool {
	f := stat(pid)
	return len(f) > 0 && strings.Contains("ZX", f[0])
}

// HasTerminal reports whether pid would get what is typed into its terminal
// now: its process group is the terminal's foreground group, and it is
// running, not stopped.
func HasTerminal(pid int) bool {
	f := stat(pid) // state, ppid, pgrp, session, tty_nr, tpgid
	if len(f) < 6 || strings.Contains("TtZX", f[0]) {
		return false
	}
	return f[2] != "0" && f[2] == f[5]
}

// Front is the process group that gets what is typed into pid's terminal now,
// which is its leader's pid. It is 0 when there is none.
func Front(pid int) int {
	f := stat(pid) // state, ppid, pgrp, session, tty_nr, tpgid
	if len(f) < 6 {
		return 0
	}
	front, _ := strconv.Atoi(f[5])
	return max(front, 0)
}

// Name is the name pid was started as (its argv[0], without the folder),
// as on macOS: a shell started as sh is named sh, and a login shell's
// "-zsh" is returned as it is. When the arguments are empty (kernel
// threads, zombies) it is /proc's comm, which the kernel cuts at 15
// characters. It is empty when pid isn't running.
func Name(pid int) string {
	if pid <= 0 {
		return ""
	}
	dir := "/proc/" + strconv.Itoa(pid)
	if b, err := os.ReadFile(dir + "/cmdline"); err == nil {
		argv0, _, _ := strings.Cut(string(b), "\x00")
		if argv0 != "" {
			return filepath.Base(argv0)
		}
	}
	b, err := os.ReadFile(dir + "/comm")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Args is pid's command line, argv[0] first, from /proc, or nil when it
// can't be read.
func Args(pid int) []string {
	if pid <= 0 {
		return nil
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil || len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
}

// Program is the file pid runs, or "" when it can't be read. Unlike its argv[0]
// it has the folder even when a shell found it on PATH.
func Program(pid int) string {
	if pid <= 0 {
		return ""
	}
	path, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return ""
	}
	return path
}
