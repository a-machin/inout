package proc

import "golang.org/x/sys/unix"

// peer is the pid of the process that connected to the Unix socket fd.
func peer(fd int) int {
	c, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return 0
	}
	return int(c.Pid)
}
