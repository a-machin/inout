// Package machine reads how the computer itself is doing, and what its
// programs take of its memory, with system calls: it runs no program.
package machine

import (
	"strings"
	"time"
)

// What macOS calls the pressure on memory.
const (
	OK       = "ok"
	Warning  = "warning"
	Critical = "critical"
)

// Reading is the computer at one moment.
type Reading struct {
	At                  time.Time
	Load                float64 // over the last minute
	Cores               int
	Total               uint64 // memory, in bytes
	Free                int    // the percentage of it that is free to use
	Pressure            string // OK, Warning or Critical
	SwapUsed, SwapTotal uint64 // bytes
	// SwappedIn and SwappedOut are bytes since the computer started.
	SwappedIn, SwappedOut uint64
}

// Swapping is how many bytes a second went in and out of swap since before.
func (r Reading) Swapping(before Reading) (in, out float64) {
	secs := r.At.Sub(before.At).Seconds()
	if secs <= 0 || before.At.IsZero() || r.SwappedIn < before.SwappedIn || r.SwappedOut < before.SwappedOut {
		return 0, 0
	}
	return float64(r.SwappedIn-before.SwappedIn) / secs, float64(r.SwappedOut-before.SwappedOut) / secs
}

// Process is one running program.
type Process struct {
	PID, Parent int
	Name        string // the executable's, cut to what the kernel keeps
	Group       int    // its process group, which it keeps when its parent goes
	Began       int64  // when it started, to tell it from a later one with its pid
}

// Trees is the memory of each of roots together with all it started, by
// root. A process is counted once, for the nearest root above it.
func Trees(list []Process, roots []int, memory func(pid int) (uint64, bool)) map[int]uint64 {
	parent := make(map[int]int, len(list))
	for _, p := range list {
		parent[p.PID] = p.Parent
	}
	out := make(map[int]uint64, len(roots))
	for _, r := range roots {
		if _, ok := parent[r]; ok {
			out[r] = 0
		}
	}
	for _, p := range list {
		at := p.PID
		for range len(list) { // no more, should the list go round in a circle
			if _, ok := out[at]; ok {
				if n, ok := memory(p.PID); ok {
					out[at] += n
				}
				break
			}
			next, ok := parent[at]
			if !ok || next == at {
				break
			}
			at = next
		}
	}
	return out
}

// FullName is what a person would call p: the app it's in, or its
// executable's whole name, which Name may have only the start of.
func (p Process) FullName() string { return nameOf(path(p.PID), p.Name) }

// File is what p's executable is called, whichever app it's in, or Name when that
// can't be told.
func (p Process) File() string {
	if file := path(p.PID); file != "" {
		return file[strings.LastIndexByte(file, '/')+1:]
	}
	return p.Name
}

func nameOf(path, name string) string {
	// Docker and the like have the system run theirs.
	if strings.HasSuffix(path, "/com.apple.Virtualization.VirtualMachine") {
		return "a virtual machine"
	}
	for part := range strings.SplitSeq(path, "/") {
		if app, ok := strings.CutSuffix(part, ".app"); ok && app != "" {
			return app
		}
	}
	if path == "" {
		return name
	}
	return path[strings.LastIndexByte(path, '/')+1:]
}
