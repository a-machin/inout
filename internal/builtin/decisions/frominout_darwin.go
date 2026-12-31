package decisions

import (
	"bytes"
	"encoding/binary"

	"golang.org/x/sys/unix"
)

// peerPID is the process at the other end of the Unix socket fd, 0 when it
// can't be told.
func peerPID(fd int) int {
	pid, err := unix.GetsockoptInt(fd, unix.SOL_LOCAL, unix.LOCAL_PEERPID)
	if err != nil {
		return 0
	}
	return pid
}

func procOf(pid int) (process, bool) {
	if pid <= 0 {
		return process{}, false
	}
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || int(k.Proc.P_pid) != pid {
		return process{}, false
	}
	// The number of arguments, the file, padding, then the arguments, each
	// ended by a NUL, with the environment after them.
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(raw) < 4 {
		return process{}, false
	}
	n := int(binary.LittleEndian.Uint32(raw))
	file, rest, _ := bytes.Cut(raw[4:], []byte{0})
	p := process{file: string(file), parent: int(k.Eproc.Ppid)}
	rest = bytes.TrimLeft(rest, "\x00")
	for range n {
		arg, after, ok := bytes.Cut(rest, []byte{0})
		if !ok {
			return process{}, false
		}
		p.args, rest = append(p.args, string(arg)), after
	}
	return p, true
}
