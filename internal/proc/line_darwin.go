package proc

import (
	"fmt"

	"golang.org/x/sys/unix"
)

const readTermios = unix.TIOCGETA

// terminalOf is the file of pid's terminal, and whether what was opened there is
// it. The path is "" for none.
func terminalOf(pid int) (path string, is func(*unix.Stat_t) bool) {
	k, ok := kinfo(pid)
	if !ok || k.Eproc.Tdev == -1 {
		return "", nil
	}
	dev := k.Eproc.Tdev
	return fmt.Sprintf("/dev/ttys%03d", unix.Minor(uint64(uint32(dev)))),
		func(st *unix.Stat_t) bool { return st.Rdev == dev }
}
