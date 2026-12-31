package decisions

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// peerPID is the process at the other end of the Unix socket fd, 0 when it
// can't be told.
func peerPID(fd int) int {
	c, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return 0
	}
	return int(c.Pid)
}

func procOf(pid int) (process, bool) {
	if pid <= 0 {
		return process{}, false
	}
	at := fmt.Sprintf("/proc/%d/", pid)
	line, err := os.ReadFile(at + "cmdline")
	stat, err2 := os.ReadFile(at + "stat")
	file, err3 := os.Readlink(at + "exe")
	if err != nil || err2 != nil || err3 != nil {
		return process{}, false
	}
	// The parent is the second field after the name, which is in brackets
	// and can have anything in it.
	fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
	if len(fields) < 2 {
		return process{}, false
	}
	parent, err := strconv.Atoi(fields[1])
	return process{file, strings.Split(strings.TrimSuffix(string(line), "\x00"), "\x00"), parent}, err == nil
}
