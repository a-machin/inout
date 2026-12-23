package proc

import "golang.org/x/sys/unix"

// peer is the pid of the process that connected to the Unix socket fd.
func peer(fd int) int {
	pid, err := unix.GetsockoptInt(fd, unix.SOL_LOCAL, unix.LOCAL_PEERPID)
	if err != nil {
		return 0
	}
	return pid
}
