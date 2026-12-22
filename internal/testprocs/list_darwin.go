package testprocs

import (
	"os"

	"golang.org/x/sys/unix"
)

// parents is the parent of each of this user's processes, by pid.
func parents() map[int]int {
	all, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil
	}
	of := map[int]int{}
	for _, p := range all {
		of[int(p.Proc.P_pid)] = int(p.Eproc.Ppid)
	}
	return of
}
