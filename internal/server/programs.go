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
	for _, one := range list {
		p.kept[one.PID] = one
	}
	return p
}

// note remembers tm's program as tab r's. It writes a file.
func (p *tabPrograms) note(r store.TabRecord, tm *term.Term) {
	if tm == nil {
		return
	}
	p.keep(tm.ProgramPID(), (r.Kind == "shell" || r.Kind == "command") && r.OpenedBy == nil && !r.Sent && !r.PluginsOwn())
}

// noteServer remembers this server, for what it starts that outlives it. One
// started by hand shares its terminal session with the user's programs, so it isn't.
func (p *tabPrograms) noteServer() {
	if self := os.Getpid(); proc.Session(self) == self {
		p.keep(self, false)
	}
}

func (p *tabPrograms) keep(pid int, own bool) {
	if pid <= 1 {
		return
	}
	one := tabProgram{PID: pid, Started: startedAt(pid), Own: own, Noted: time.Now().Unix()}
	p.mu.Lock()
	defer p.mu.Unlock()
	if was, ok := p.kept[pid]; ok && was.Started == one.Started && was.Own == own {
		return
	}
	p.kept[one.PID] = one
	list := make([]tabProgram, 0, len(p.kept))
	for _, k := range p.kept {
		list = append(list, k)
	}
	slices.SortFunc(list, func(a, b tabProgram) int { return cmp.Compare(b.Noted, a.Noted) })
	for _, old := range list[min(len(list), programsKept):] {
		delete(p.kept, old.PID)
	}
	data, err := json.Marshal(list[:min(len(list), programsKept)])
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
	return one, now == 0 || now == one.Started
}

// leftBy is the closed tab's program, or the earlier server, that left process pid
// running, for one that is in no tab.
func (s *Server) leftBy(pid int) (tabProgram, bool) {
	for p := pid; !apartFrom(p); p = proc.Parent(p) {
		if one, ok := s.tabs.programs.session(p); ok {
			return one, true
		}
	}
	return tabProgram{}, false
}

// startedByInOut is whether process pid was started by this server, and not in a
// tab: it's the server's own, or one of those whose own parent has gone. The
// server has a terminal session to itself, unless it was started by hand.
func startedByInOut(pid int) bool {
	self := os.Getpid()
	for p := proc.Parent(pid); p > 1; p = proc.Parent(p) {
		if p == self {
			return true
		}
		if isHolder(proc.Args(p)) {
			return false
		}
	}
	return pid != self && proc.Session(self) == self && proc.Session(pid) == self
}
