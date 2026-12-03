// Package proc answers questions about other processes: their parent, the
// name they were started as, and whether they still run.
package proc

import (
	"bytes"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// sZomb is the kernel's p_stat for a process that has exited but not yet
// been reaped.
const sZomb = 5

func kinfo(pid int) (*unix.KinfoProc, bool) {
	if pid <= 0 {
		return nil, false
	}
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || int(k.Proc.P_pid) != pid {
		return nil, false
	}
	return k, true
}

// Parent is pid's parent's pid, or 0 when pid isn't running.
func Parent(pid int) int {
	k, ok := kinfo(pid)
	if !ok {
		return 0
	}
	return int(k.Eproc.Ppid)
}

// Alive reports whether pid is running: it exists and hasn't exited.
func Alive(pid int) bool {
	k, ok := kinfo(pid)
	return ok && k.Proc.P_stat != sZomb
}

// Name is the name pid was started as (its argv[0], without the folder),
// as ps shows it: /bin/sh runs bash, but a shell started as sh is named sh.
// When the arguments can't be read it is the executable's name, of which
// the kernel keeps the first 16 bytes. It is empty when pid isn't running.
func Name(pid int) string {
	if pid <= 0 {
		return ""
	}
	// kern.procargs2 is argc (4 bytes), the executable's path, NUL padding,
	// then argv.
	if args, err := unix.SysctlRaw("kern.procargs2", pid); err == nil && len(args) > 4 {
		if _, rest, ok := bytes.Cut(args[4:], []byte{0}); ok {
			rest = bytes.TrimLeft(rest, "\x00")
			if argv0, _, ok := bytes.Cut(rest, []byte{0}); ok && len(argv0) > 0 {
				return filepath.Base(string(argv0))
			}
		}
	}
	k, ok := kinfo(pid)
	if !ok {
		return ""
	}
	return unix.ByteSliceToString(k.Proc.P_comm[:])
}
