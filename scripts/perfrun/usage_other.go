//go:build !darwin

package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// usage reads /proc: hundredths of a second, and the memory that is only
// this process's own.
func usage(pid int) (used, bool) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return used{}, false
	}
	_, rest, _ := strings.Cut(string(b), ") ")
	f := strings.Fields(rest)
	if len(f) < 15 {
		return used{}, false
	}
	took := func(a, b string) time.Duration {
		x, _ := strconv.Atoi(a)
		y, _ := strconv.Atoi(b)
		return time.Duration(x+y) * 10 * time.Millisecond
	}
	u := used{cpu: took(f[11], f[12]), kids: took(f[13], f[14])}
	m, _ := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", pid))
	for line := range strings.Lines(string(m)) {
		if w := strings.Fields(line); len(w) > 1 && (strings.HasPrefix(w[0], "Private_") || w[0] == "Swap:") {
			kb, _ := strconv.Atoi(w[1])
			u.kb += kb
		}
	}
	return u, true
}
