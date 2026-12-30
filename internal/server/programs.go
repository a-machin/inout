package server

// This file is what runs in no tab and isn't the user's all the same: what InOut
// itself started, such as a git hook as it made a worktree for a session, and what
// a tab left running as it closed.

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// programsKept is how many of the tabs' programs are remembered, newest first.
const programsKept = 2000

// tabProgram is a program a tab ran. What it started is in its terminal session,
// which has its pid, for as long as any of that runs.
type tabProgram struct {
	PID     int   `json:"pid"`
	Started int64 `json:"started"` // so another program with the same pid isn't it, 0 for one that had ended already
	Noted   int64 `json:"noted"`
	// Own is that it was a shell the user opened, as whose a window only shows things.
	Own bool `json:"own,omitempty"`
}

// tabPrograms is those of every tab, open or not, and each server, by pid.
type tabPrograms struct {
	mu   sync.Mutex
	kept map[int]tabProgram
}

func programsFile() string { return filepath.Join(paths.StateDir(), "tab-programs.json") }

func loadPrograms() *tabPrograms {
	p := &tabPrograms{kept: map[int]tabProgram{}}
	var list []tabProgram
	data, err := os.ReadFile(programsFile())
	if err == nil {
		err = json.Unmarshal(data, &list)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("server: reading the tabs' programs: %v", err)
	}
	booted := startedAt(1) / int64(time.Second) // 0 where that can't be read
	for _, one := range list {
		if one.Noted >= booted { // none from before that still runs, and their pids are others' now
			p.kept[one.PID] = one
		}
	}
	return p
}

// note remembers tm's program as tab r's. It writes a file.
func (p *tabPrograms) note(r store.TabRecord, tm *term.Term) {
	pid := termPID(tm)
	p.keep(pid, startedAt(pid), openedByUser(r))
}

// noteEnded is note for a program that has ended, or whose tab has closed, which
// has it remembered for longer.
func (p *tabPrograms) noteEnded(r store.TabRecord, pid int) { p.keep(pid, 0, openedByUser(r)) }

func openedByUser(r store.TabRecord) bool {
	return (r.Kind == "shell" || r.Kind == "command") && r.OpenedBy == nil && !r.Sent && !r.PluginsOwn()
}

func termPID(tm *term.Term) int {
	if tm == nil {
		return 0
	}
	return tm.ProgramPID()
}

// noteServer remembers this server, for what it starts that outlives it. One
// started by hand shares its terminal session with the user's programs, so it isn't.
func (p *tabPrograms) noteServer() {
	if self := os.Getpid(); proc.Session(self) == self {
		p.keep(self, startedAt(self), false)
	}
}

// keep remembers program pid, which started when it says, 0 for one that has ended.
func (p *tabPrograms) keep(pid int, started int64, own bool) {
	if pid <= 1 {
		return
	}
	one := tabProgram{PID: pid, Started: started, Own: own, Noted: time.Now().Unix()}
	p.mu.Lock()
	defer p.mu.Unlock()
	if was, ok := p.kept[pid]; ok {
		if started == 0 {
			one.Started = was.Started
		}
		if sameStart(was.Started, one.Started) && was.Own == own && one.Noted-was.Noted < 60 {
			return
		}
	}
	p.kept[pid] = one
	list := slices.Collect(maps.Values(p.kept))
	if len(list) > programsKept {
		// Those still running go last: an open tab's may leave something yet.
		runs := map[int]bool{}
		for _, k := range list {
			at := startedAt(k.PID)
			runs[k.PID] = at != 0 && sameStart(at, k.Started)
		}
		slices.SortFunc(list, func(a, b tabProgram) int {
			if runs[a.PID] != runs[b.PID] {
				return map[bool]int{true: -1, false: 1}[runs[a.PID]]
			}
			return cmp.Compare(b.Noted, a.Noted)
		})
		for _, old := range list[programsKept:] {
			delete(p.kept, old.PID)
		}
		list = list[:programsKept]
	}
	data, err := json.Marshal(list)
	if err == nil {
		err = os.WriteFile(programsFile()+".new", data, 0o600)
	}
	if err == nil {
		err = os.Rename(programsFile()+".new", programsFile())
	}
	if err != nil {
		log.Printf("server: keeping the tabs' programs: %v", err)
	}
}

// sameStart is whether two readings of when a program started are of the same
// one. On Linux it's worked out from the clock, which can be put right meanwhile.
func sameStart(a, b int64) bool { return max(a, b)-min(a, b) < int64(2*time.Second) }

// session is the tab's program whose terminal session process pid is in.
func (p *tabPrograms) session(pid int) (tabProgram, bool) {
	leader := proc.Session(pid)
	p.mu.Lock()
	one, ok := p.kept[leader]
	p.mu.Unlock()
	if !ok {
		return tabProgram{}, false
	}
	now := startedAt(leader) // 0 once it has ended, when its pid is still its session's
	return one, now == 0 || sameStart(now, one.Started)
}

// leftBy is the closed tab's program, or the earlier server, that left process pid
// running, for one that is in no tab.
func (s *Server) leftBy(pid int) (tabProgram, bool) {
	for p := pid; p > 1 && p != os.Getpid(); p = proc.Parent(p) {
		if one, ok := s.tabs.programs.session(p); ok {
			return one, true
		}
		if apartFrom(p) { // after the session, as a program can call itself what it likes
			break
		}
	}
	return tabProgram{}, false
}

// startedByInOut is whether process pid, which is in no tab, was started by this
// server: it's the server's own, or one of those whose own parent has gone. The
// server has a terminal session to itself, unless it was started by hand.
func startedByInOut(pid int) bool {
	self := os.Getpid()
	for p := proc.Parent(pid); p > 1; p = proc.Parent(p) {
		if p == self {
			return true
		}
	}
	return pid != self && proc.Session(self) == self && proc.Session(pid) == self
}
