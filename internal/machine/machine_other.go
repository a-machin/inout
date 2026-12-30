//go:build !darwin

package machine

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Read is the computer now.
func Read() (Reading, error) {
	r := Reading{At: time.Now(), Cores: runtime.NumCPU(), Pressure: OK}
	load, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return Reading{}, err
	}
	if f := strings.Fields(string(load)); len(f) > 0 {
		r.Load, _ = strconv.ParseFloat(f[0], 64)
	}
	mem, err := figures("/proc/meminfo")
	if err != nil {
		return Reading{}, err
	}
	const kb = 1024
	r.Total, r.SwapTotal = mem["MemTotal"]*kb, mem["SwapTotal"]*kb
	r.SwapUsed = r.SwapTotal - min(r.SwapTotal, mem["SwapFree"]*kb)
	if available := mem["MemAvailable"] * kb; r.Total > 0 {
		r.Free = int(available * 100 / r.Total)
		switch { // as scripts/test has them
		case available*20 < r.Total:
			r.Pressure = Critical
		case available*10 < r.Total:
			r.Pressure = Warning
		}
	}
	if vm, err := figures("/proc/vmstat"); err == nil {
		page := uint64(os.Getpagesize())
		r.SwappedIn, r.SwappedOut = vm["pswpin"]*page, vm["pswpout"]*page
	}
	return r, nil
}

// figures is a file of names and whole numbers, one pair a line.
func figures(path string) (map[string]uint64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]uint64{}
	for line := range strings.Lines(string(b)) {
		if f := strings.Fields(line); len(f) > 1 {
			if n, err := strconv.ParseUint(f[1], 10, 64); err == nil {
				out[strings.TrimSuffix(f[0], ":")] = n
			}
		}
	}
	return out, nil
}

// Processes is every running program.
func Processes() ([]Process, error) {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var list []Process
	for _, d := range dirs {
		if pid, err := strconv.Atoi(d.Name()); err == nil {
			if p, ok := process(pid); ok {
				list = append(list, p)
			}
		}
	}
	return list, nil
}

// process is program pid, and false when it has gone.
func process(pid int) (Process, bool) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return Process{}, false
	}
	// pid (name) state parent group: the name can have anything in it.
	s := string(b)
	open, shut := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || shut < open {
		return Process{}, false
	}
	f := strings.Fields(s[shut+1:])
	if len(f) < 2 {
		return Process{}, false
	}
	p := Process{PID: pid, Name: s[open+1 : shut]}
	p.Parent, _ = strconv.Atoi(f[1])
	if len(f) > 19 {
		p.Group, _ = strconv.Atoi(f[2])
		p.Began, _ = strconv.ParseInt(f[19], 10, 64)
	}
	return p, true
}

// Began is pid's Process.Began now, 0 when it has gone.
func Began(pid int) int64 {
	p, _ := process(pid)
	return p.Began
}

// Count is how many programs run.
func Count() (int, error) {
	dir, err := os.Open("/proc")
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	names, err := dir.Readdirnames(-1)
	n := 0
	for _, name := range names {
		if name[0] >= '1' && name[0] <= '9' {
			n++
		}
	}
	return n, err
}

// MostPrograms is how many programs the system lets the user run at once, 0
// when it won't say or there's no limit.
func MostPrograms() int {
	var r unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NPROC, &r); err != nil || r.Cur > 1<<31 {
		return 0
	}
	return int(r.Cur)
}

// Started is when this process was made.
func Started() (time.Time, error) {
	up, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return time.Time{}, err
	}
	b, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return time.Time{}, err
	}
	now, s := time.Now(), string(b)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	secs := strings.Fields(string(up))
	if len(f) < 20 || len(secs) == 0 {
		return time.Time{}, errors.New("can't tell when this process was made")
	}
	since, err := strconv.ParseFloat(secs[0], 64)
	if err != nil {
		return time.Time{}, err
	}
	ticks, err := strconv.ParseFloat(f[19], 64) // since the computer started, 100 a second
	if err != nil {
		return time.Time{}, err
	}
	return now.Add(-time.Duration((since - ticks/100) * float64(time.Second))), nil
}

// path is where pid's executable is, "" if the system won't say.
func path(pid int) string {
	p, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	return strings.TrimSuffix(p, " (deleted)")
}

// Memory is the memory that is only pid's, with what is swapped out. ok is
// false for one that has gone or belongs to someone else.
func Memory(pid int) (bytes uint64, ok bool) {
	f, err := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", pid))
	if err != nil {
		return 0, false
	}
	for line := range strings.Lines(string(f)) {
		if w := strings.Fields(line); len(w) > 1 && (strings.HasPrefix(w[0], "Private_") || w[0] == "Swap:") {
			kb, _ := strconv.ParseUint(w[1], 10, 64)
			bytes += kb * 1024
		}
	}
	return bytes, true
}
