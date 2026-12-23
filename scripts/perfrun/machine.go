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
)

// used is what one process has used: processor time so far, and the memory
// it has now (resident, so without what is compressed or swapped out).
type used struct {
	cpu  time.Duration
	kb   int
	part string
}

// processes is every process of the throwaway in dir, by pid.
func processes(dir string) (map[int]used, error) {
	out, err := exec.Command("ps", "-axww", "-o", "pid=,time=,rss=,command=").Output()
	if err != nil {
		return nil, err
	}
	return parsePS(string(out), dir), nil
}

func parsePS(out, dir string) map[int]used {
	all := map[int]used{}
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		part := partOf(f[3:], dir)
		if part == "" {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		kb, _ := strconv.Atoi(f[2])
		all[pid] = used{cpu: cpuTime(f[1]), kb: kb, part: part}
	}
	return all
}

// partOf is which part of the InOut in dir a command line is, or "".
func partOf(argv []string, dir string) string {
	if strings.TrimPrefix(argv[0], "/private") == dir+"/b/claude" || argv[0] == "claude" && len(argv) > 1 && strings.Contains(strings.Join(argv, " "), dir) {
		return "stand-ins"
	}
	if strings.TrimPrefix(argv[0], "/private") != dir+"/b/inout" {
		return ""
	}
	if len(argv) == 1 {
		return "window"
	}
	switch argv[1] {
	case "hold":
		return "holders"
	case "builtin":
		if len(argv) > 2 {
			return "plugin " + argv[2]
		}
	}
	return argv[1]
}

// cpuTime reads ps's time: [[dd-]hh:]mm:ss.cc.
func cpuTime(s string) time.Duration {
	days, rest, ok := strings.Cut(s, "-")
	if !ok {
		days, rest = "0", s
	}
	d, _ := strconv.Atoi(days)
	secs := 0.0
	for part := range strings.SplitSeq(rest, ":") {
		f, _ := strconv.ParseFloat(part, 64)
		secs = secs*60 + f
	}
	return time.Duration(d)*24*time.Hour + time.Duration(secs*float64(time.Second))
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
