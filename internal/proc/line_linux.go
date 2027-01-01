package proc

import (
	"fmt"
	"strconv"

	"golang.org/x/sys/unix"
)

const readTermios = unix.TCGETS

// terminalOf is the file of pid's terminal, and whether what was opened there is
// it. The path is "" for none.
func terminalOf(pid int) (path string, is func(*unix.Stat_t) bool) {
	f := stat(pid) // state, ppid, pgrp, session, tty_nr
	if len(f) < 5 {
		return "", nil
	}
	n, err := strconv.ParseUint(f[4], 10, 32)
	if err != nil || n == 0 {
		return "", nil
	}
	major, minor := uint32(n>>8&0xfff), uint32(n&0xff|n>>12&0xfff00)
	return fmt.Sprintf("/dev/pts/%d", minor), func(st *unix.Stat_t) bool {
		return unix.Major(uint64(st.Rdev)) == major && unix.Minor(uint64(st.Rdev)) == minor
	}
}
