package proc

import (
	"net"
	"syscall"
)

// Peer is the pid of the process on the other end of conn, a Unix socket's,
// or 0 when the system doesn't say.
func Peer(conn net.Conn) int {
	c, ok := conn.(syscall.Conn)
	if !ok {
		return 0
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return 0
	}
	pid := 0
	raw.Control(func(fd uintptr) { pid = peer(int(fd)) })
	return pid
}
