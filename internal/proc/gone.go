package proc

import (
	"errors"
	"syscall"
)

// Gone reports whether pid is known not to be running. Alive is false too when
// the system couldn't say, and Gone isn't true then.
func Gone(pid int) bool {
	return pid > 0 && (errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) || exited(pid))
}
