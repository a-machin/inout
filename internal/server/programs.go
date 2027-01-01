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
}

// tabPrograms is those of every tab, open or not, and each server, by pid.
type tabPrograms struct {
	mu   sync.Mutex
	kept map[int]tabProgram
}

// savedPrograms is their file, for as long as the computer stays on.
type savedPrograms struct {
	Boot     string       `json:"boot"`
	Programs []tabProgram `json:"programs"`
}

func programsFile() string { return filepath.Join(paths.StateDir(), "tab-programs.json") }

func loadPrograms() *tabPrograms {
	p := &tabPrograms{kept: map[int]tabProgram{}}
	var saved savedPrograms
	data, err := os.ReadFile(programsFile())
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("server: reading the tabs' programs: %v", err)
	}
	if saved.Boot != proc.Boot() {
		return p // none of them still runs, and their pids are others' now
	}
	for _, one := range saved.Programs {
		p.kept[one.PID] = one
	}
	return p
}

// note remembers tm's program. It writes a file.
func (p *tabPrograms) note(tm *term.Term) {
	pid := termPID(tm)
	p.keep(pid, startedAt(pid))
}

// noteEnded is note for a program that has ended, or whose tab has closed, which
// has it remembered for longer.
func (p *tabPrograms) noteEnded(pid int) { p.keep(pid, 0) }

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
		p.keep(self, startedAt(self))
	}
}

// keep remembers program pid, which started when it says, 0 for one that has ended.
func (p *tabPrograms) keep(pid int, started int64) {
	if pid <= 1 {
		return
	}
	one := tabProgram{PID: pid, Started: started, Noted: time.Now().Unix()}
	p.mu.Lock()
	defer p.mu.Unlock()
	if was, ok := p.kept[pid]; ok {
		if started == 0 {
			one.Started = was.Started
		}
		if sameStart(was.Started, one.Started) && one.Noted-was.Noted < 60 {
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
	data, err := json.Marshal(savedPrograms{proc.Boot(), list})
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

// stillRuns is whether process pid is the program that started at started.
func stillRuns(pid int, started int64) bool {
	at := startedAt(pid)
	return at != 0 && sameStart(at, started)
}

// session is whether process pid is in the terminal session of one of them.
func (p *tabPrograms) session(pid int) bool {
	leader := proc.Session(pid)
	p.mu.Lock()
	one, ok := p.kept[leader]
	p.mu.Unlock()
	if !ok {
		return false
	}
	now := startedAt(leader) // 0 once it has ended, when its pid is still its session's
	return now == 0 || sameStart(now, one.Started)
}

// leftBy is whether process pid, which is in no tab, was left running by a tab that
// has closed or by an earlier server. One of the user's own tabs counts too: a
// session may have run it there, and with its terminal gone it has no window to open.
func (s *Server) leftBy(pid int) bool {
	for p := pid; p > 1 && p != os.Getpid(); p = proc.Parent(p) {
		if s.tabs.programs.session(p) {
			return true
		}
		if in := s.runs.tab(proc.Session(p)); in != "" && s.tabs.Get(in) == nil {
			return true
		}
		if apartFrom(p) { // after the session, as a program can call itself what it likes
			break
		}
	}
	return false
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
