package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/testprocs"
)

// used is what one process has used.
type used struct {
	part string
	cpu  time.Duration // so far
	kids time.Duration // by programs it ran that have ended
	// kb is its own memory as macOS counts it (its footprint): what is
	// compressed or swapped out is in it, and what it shares isn't.
	kb int
}

// processes is every process of the throwaway in dir, by pid.
func processes(dir string) map[int]used {
	all := map[int]used{}
	for _, p := range testprocs.List() {
		if part := partOf(strings.Fields(p.Command), dir); part != "" {
			if u, ok := usage(p.PID); ok {
				u.part = part
				all[p.PID] = u
			}
		}
	}
	return all
}

// partOf is which part of the InOut in dir a command line is, or "".
func partOf(argv []string, dir string) string {
	if len(argv) == 0 {
		return ""
	}
	switch program := strings.TrimPrefix(argv[0], "/private"); {
	case program == dir+"/b/claude":
		return "stand-ins"
	case strings.HasPrefix(program, dir+"/s/bin/inout-hold-"):
		return "holders"
	case program != dir+"/b/inout":
		return ""
	case len(argv) == 1:
		return "window"
	case argv[1] == "hold":
		return "holders"
	case argv[1] == "builtin" && len(argv) > 2:
		return "plugin " + argv[2]
	}
	return argv[1]
}

// stopAll stops the throwaway in dir, again until nothing is left, as a server
// may start a holder while it's being stopped.
func stopAll(dir string) error {
	return wait("everything to stop", 30*time.Second, func() bool {
		left := 0
		for _, p := range testprocs.List() {
			if partOf(strings.Fields(p.Command), dir) != "" {
				left++
				syscall.Kill(p.PID, syscall.SIGKILL)
			}
		}
		return left == 0
	})
}

// machine is how busy the Mac is.
type machine struct {
	Load float64 `json:"load"`
	// SwapMB is the swap in use, in megabytes.
	SwapMB float64 `json:"swapMB"`
}

func (m machine) String() string {
	return fmt.Sprintf("load %.0f, swap %.1f GB", m.Load, m.SwapMB/1024)
}

func machineNow() machine {
	var m machine
	if out, err := exec.Command("sysctl", "-n", "vm.loadavg", "vm.swapusage").Output(); err == nil {
		f := strings.Fields(string(out)) // { 1 5 15 } total = 1M used = 1M ...
		if len(f) > 1 {
			m.Load, _ = strconv.ParseFloat(f[1], 64)
		}
		for i, w := range f {
			if w == "used" && i+2 < len(f) {
				m.SwapMB, _ = strconv.ParseFloat(strings.TrimSuffix(f[i+2], "M"), 64)
			}
		}
	}
	return m
}

// fullRun is the full test run going now, from scripts/test's queue, or "".
func fullRun(queue string) string {
	files, _ := filepath.Glob(filepath.Join(queue, "*"))
	for _, f := range files {
		pid, err := strconv.Atoi(filepath.Base(f))
		if err != nil || syscall.Kill(pid, 0) != nil {
			continue
		}
		b, _ := os.ReadFile(f)
		// when|lock|state|what|since
		if p := strings.Split(strings.TrimSpace(string(b)), "|"); len(p) == 5 && p[2] == "running" && strings.Contains(p[1], "full") {
			return p[3] + ", since " + p[4]
		}
	}
	return ""
}
