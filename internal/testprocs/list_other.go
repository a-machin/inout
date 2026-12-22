//go:build !darwin

package testprocs

import (
	"os"
	"strconv"

	"github.com/AaronMachin/inout/internal/proc"
)

// parents is the parent of each process, by pid.
func parents() map[int]int {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	of := map[int]int{}
	for _, d := range dirs {
		if pid, err := strconv.Atoi(d.Name()); err == nil {
			of[pid] = proc.Parent(pid)
		}
	}
	return of
}
