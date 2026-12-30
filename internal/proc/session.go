package proc

import "golang.org/x/sys/unix"

// Session is the pid of the leader of pid's terminal session, which is a
// tab's program for what was started there, even once its parent has gone. It
// is 0 when there is none.
func Session(pid int) int {
	if pid <= 0 {
		return 0
	}
	sid, err := unix.Getsid(pid)
	if err != nil {
		return 0
	}
	return sid
}
