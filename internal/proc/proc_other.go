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

// Started is when pid started, the zero time when it isn't running.
func Started(pid int) time.Time {
	st, err := os.Stat("/proc/" + strconv.Itoa(pid))
	if err != nil || !Alive(pid) {
		return time.Time{}
	}
	return st.ModTime()
}

// Alive reports whether pid is running: it exists and hasn't exited.
func Alive(pid int) bool {
	f := stat(pid)
	return len(f) > 0 && f[0] != "Z" && f[0] != "X"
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
