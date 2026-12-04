// Package proc answers questions about other processes: their parent, the
// name and command line they were started with, and whether they still run.
package proc

import (
	"bytes"
	"encoding/binary"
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
	if args := Args(pid); len(args) > 0 && args[0] != "" {
		return filepath.Base(args[0])
	}
	k, ok := kinfo(pid)
	if !ok {
		return ""
	}
	return unix.ByteSliceToString(k.Proc.P_comm[:])
}

// Args is pid's command line, argv[0] first, or nil when it can't be read
// (pid isn't running, or belongs to another user).
func Args(pid int) []string {
	if pid <= 0 {
		return nil
	}
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil
	}
	return parseProcargs(raw)
}

// parseProcargs is the arguments in raw, a kern.procargs2 answer: argc (4
// bytes, little endian), the executable's path, NUL padding, then argc
// NUL-ended strings (the environment follows them). It is nil when raw
// doesn't hold them all.
func parseProcargs(raw []byte) []string {
	if len(raw) < 4 {
		return nil
	}
	argc := int(binary.LittleEndian.Uint32(raw[:4]))
	_, rest, ok := bytes.Cut(raw[4:], []byte{0})
	if !ok || argc <= 0 {
		return nil
	}
	rest = bytes.TrimLeft(rest, "\x00")
	args := make([]string, 0, min(argc, len(raw))) // argc is the kernel's word; never more than raw can hold
	for len(args) < argc {
		arg, after, ok := bytes.Cut(rest, []byte{0})
		if !ok {
			return nil
		}
		args = append(args, string(arg))
		rest = after
	}
	return args
}
