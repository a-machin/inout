package server

// This file warns when one tab is starting programs without end, and stops
// what its command started when the user asks. Once the computer has as many
// as it allows nothing more can start, in any tab, so none of this may start a
// program itself: it asks the system for its list and sends signals.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/machine"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

const (
	// mostUsual is how many programs in one tab are too many. Measured on 31
	// December with 11 cores: four packages of scripts/test at once came to 129
	// in the tab that ran them, make -j64 to 177. The one that ran away got to
	// 5,000 in under three minutes, so it would have passed this in about 20 s.
	mostUsual = 500
	// leastTooMany is that number where the system allows few: above any of those.
	leastTooMany = 200
	// moreToLook is how many more programs there are on the whole computer
	// before the server asks which they are, and quietLooks how many looks it
	// goes without asking otherwise.
	moreToLook, quietLooks = 100, 30
	// aCommand is the fewest programs that are clearly one command's doing.
	aCommand = 50
)

// tooMany is how many programs in one tab are too many when the system lets
// the user have limit, 0 when that isn't known.
func tooMany(limit int) int {
	if limit <= 0 {
		return mostUsual
	}
	return min(mostUsual, max(limit/4, leastTooMany))
}

// programWatch is the looks at how many programs each tab has.
type programWatch struct {
	limit int // how many the system lets the user have
	count func() (int, error)
	all   func() ([]machine.Process, error)

	mu     sync.Mutex
	base   int            // the fewest there have been since the last whole look
	since  int            // looks since that one
	failed bool           // the system won't say, which is logged once
	groups map[int]string // the tab each process group was in
	over   map[string]bool
	warned map[string]int // the tabs with a warning up, and how many each has
}

func newProgramWatch() *programWatch {
	return &programWatch{limit: machine.MostPrograms(), count: machine.Count, all: machine.Processes}
}

// of is how many programs tab id has while a warning is up for it, else 0.
func (w *programWatch) of(id string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.warned[id]
}

// due is whether to look at every program now, given how many there are.
func (w *programWatch) due(total int) bool {
	w.since++
	if w.base == 0 || w.since >= quietLooks || total >= w.base+moreToLook || len(w.over)+len(w.warned) > 0 {
		w.base, w.since = total, 0
		return true
	}
	w.base = min(w.base, total)
	return false
}

// lookAtPrograms counts each tab's programs, and warns of one that has too
// many: on two looks in a row, or at once with twice that. The warning goes
// when it has under half.
func (s *Server) lookAtPrograms() {
	w := s.programs
	total, err := w.count()
	w.mu.Lock()
	if err != nil {
		if !w.failed {
			log.Printf("server: the programs can't be counted, so there will be no warning of a tab that starts too many: %v", err)
		}
		w.failed = true
		w.mu.Unlock()
		return
	}
	if !w.due(total) {
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()
	list, err := w.all()
	if err != nil {
		log.Printf("server: listing what's running: %v", err)
		return
	}
	in := s.programsByTab(list)

	var fresh []string
	changed, number := false, tooMany(w.limit)
	w.mu.Lock()
	over, warned := map[string]bool{}, map[string]int{}
	for id, has := range in {
		n, was := len(has), w.warned[id]
		switch {
		case was > 0 && n >= number/2, n >= 2*number, n >= number && w.over[id]:
			warned[id] = n
			changed = changed || n != was
			if was == 0 {
				fresh = append(fresh, id)
			}
		case n >= number:
			over[id] = true
		}
	}
	changed = changed || len(warned) != len(w.warned)
	w.over, w.warned = over, warned
	w.mu.Unlock()

	for _, id := range fresh {
		s.warnOfPrograms(id, warned[id], total)
	}
	if changed {
		s.resendTabs()
	}
}

// programsByTab is what runs in each tab, by its id.
func (s *Server) programsByTab(list []machine.Process) map[string][]machine.Process {
	parent, tops, programs := parents(list), map[int]string{}, map[int]string{}
	for _, t := range s.tabs.List() {
		if t.Term == nil {
			continue
		}
		if top := topProcess(t, parent); top > 1 {
			tops[top], programs[t.Term.ProgramPID()] = t.Record.ID, t.Record.ID
		}
	}
	w := s.programs
	w.mu.Lock()
	defer w.mu.Unlock()
	in, groups := programsIn(list, tops, programs, w.groups, proc.Session)
	w.groups = groups
	return in
}

// programsIn is what runs in each tab: all that comes under its top process,
// the nearest one when there are several. One whose parent has gone comes
// under nothing, so it's known by its process group, now or at the last look
// (groups), or by its terminal session, which a tab's program leads. It gives
// the groups to pass next time.
func programsIn(list []machine.Process, tops, programs map[int]string, groups map[int]string, session func(int) int) (map[string][]machine.Process, map[int]string) {
	parent := parents(list)
	// Each one's tab, or the first process above it that has no parent left.
	type place struct {
		tab string
		top int
	}
	places := make(map[int]place, len(list))
	var find func(pid int, deep int) place
	find = func(pid, deep int) place {
		if p, ok := places[pid]; ok {
			return p
		}
		p := place{top: pid}
		if tab, ok := tops[pid]; ok {
			p = place{tab: tab}
		} else if up := parent[pid]; up > 1 && up != os.Getpid() && deep < len(list) { // no more, should it go round in a circle
			if _, runs := parent[up]; runs {
				p = find(up, deep+1)
			}
		}
		places[pid] = p
		return p
	}
	now := map[int]string{}
	for _, p := range list {
		if tab := find(p.PID, 0).tab; tab != "" && p.Group > 1 {
			now[p.Group] = tab
		}
	}
	left := map[int]string{} // the tab of each that has no parent left
	for _, p := range list {
		if at := places[p.PID]; at.tab != "" || at.top != p.PID || p.PID <= 1 {
			continue
		}
		tab := now[p.Group]
		if tab == "" {
			tab = groups[p.Group]
		}
		if tab == "" {
			tab = programs[session(p.PID)]
		}
		if tab != "" {
			left[p.PID] = tab
		}
	}
	in := map[string][]machine.Process{}
	for _, p := range list {
		at := places[p.PID]
		if at.tab == "" {
			at.tab = left[at.top]
		}
		if at.tab == "" {
			continue
		}
		in[at.tab] = append(in[at.tab], p)
		if p.Group > 1 {
			now[p.Group] = at.tab
		}
	}
	return in, now
}

// warnOfPrograms tells the user, and the main agent of the tab's project, that
// tab id has n programs, with total on the whole computer. The window's red
// line comes with the tabs.
func (s *Server) warnOfPrograms(id string, n, total int) {
	r, ok := s.tabs.listedRecord(id)
	if !ok {
		return
	}
	set := s.tabs.cfg()
	log.Printf("server: tab %s has %d programs running, of %d on the computer", id, n, total)
	text := fmt.Sprintf("%s has %d programs running", newsWho(r, set.TabIcons != "off"), n)
	s.record(protocol.NotifyInOut, id, fmt.Sprintf("%d programs running. Its command may be starting them without end", n), "InOut")
	text += " and may be starting more without end. InOut can stop them."
	if limit := s.programs.limit; limit > 0 && total >= limit*9/10 {
		// There may be no room for the program that shows a notification, so
		// a window asks its terminal to. One is enough.
		if windows := s.usersWindows(); len(windows) > 0 && s.mayTell("", set) {
			windows[0].send(protocol.Message{Type: protocol.TypeDesktop, Text: text})
		}
	} else {
		s.tellDesktop("", text)
	}
	s.tellMainOfPrograms(r, n)
}

// tellMainOfPrograms posts to the main agent of r's project that it has n
// programs, unless r is that agent.
func (s *Server) tellMainOfPrograms(r store.TabRecord, n int) {
	main := s.mainOf(r.ProjectID)
	if r.ProjectID == "" || main == "" || main == r.ID {
		return
	}
	text := fmt.Sprintf("%s has %d programs running, and its command may be starting them without end. "+
		"The user has been told and can stop them in InOut's window; InOut stops nothing by itself. A message won't reach that session until its command ends, "+
		"so look with read_tab and tell the user what the command is. Don't stop its programs yourself.", claude.OneLine(tabTitle(r)), n)
	if text = s.spend.Text(spend.ManyPrograms, text, ""); text == "" {
		return
	}
	if _, err := s.postToForum(r.ProjectID, work.Post{From: inoutFrom, Kind: "status", Text: text, Affects: []string{"main"}}); err != nil {
		log.Printf("server: couldn't say in %s that tab %s has too many programs: %v", r.ProjectID, r.ID, err)
	}
}

// commandPrograms is the programs of one command that the agent with process
// id agent started, out of has, all its tab's: the command with the most. It's
// what the command's first process started, and what it has left with no
// parent, known by their groups. root is that process, or minus the group when
// it has gone, and given back it finds the same command again. None when no
// command has aCommand of them, as which to stop would be a guess.
func commandPrograms(has []machine.Process, agent, root int) ([]machine.Process, int) {
	parent, group := parents(has), map[int]int{}
	for _, p := range has {
		group[p.PID] = p.Group
	}
	// The agent's own child above pid, 0 for the agent and what's over it, or
	// the topmost when the agent isn't above it.
	branch := func(pid int) (at int, under bool) {
		for range len(has) {
			up, runs := parent[pid]
			if pid == agent || !runs {
				return 0, true
			}
			if up == agent {
				return pid, true
			}
			if _, runs = parent[up]; !runs {
				return pid, false
			}
			pid = up
		}
		return 0, true
	}
	of, owner, above := map[int][]machine.Process{}, map[int]int{}, map[int]bool{}
	for pid := agent; pid != 0 && !above[pid]; pid = parent[pid] {
		above[pid] = true
	}
	var left []machine.Process
	for _, p := range has {
		at, under := branch(p.PID)
		switch {
		case above[p.PID] || at == 0:
		case under:
			of[at] = append(of[at], p)
			if p.Group != group[agent] { // which its tool servers share
				owner[p.Group] = at
			}
		case above[at]: // beside the agent, under the shell it runs in
		default:
			left = append(left, p)
		}
	}
	for _, p := range left {
		top, _ := branch(p.PID)
		at, ok := owner[group[top]]
		if !ok {
			if group[top] == group[agent] {
				continue
			}
			at = -group[top]
		}
		of[at] = append(of[at], p)
	}
	if root == 0 {
		for at, list := range of {
			if len(list) >= aCommand && len(list) > len(of[root]) {
				root = at
			}
		}
	}
	return of[root], root
}

// stopPrograms ends every program find gives, and is how many that was. Each
// is stopped where it is first, until find has no new ones, as one that still
// ran could start another behind this. Nothing else can have a stopped
// program's id, and that it's the same one is checked again before it's ended.
func stopPrograms(find func() []machine.Process) int {
	held := map[int]int64{}
	for quiet, round := 0, 0; quiet < 2 && round < 200; round++ {
		quiet++
		for _, p := range find() {
			if p.PID <= 1 || p.PID == os.Getpid() || held[p.PID] == p.Began && p.Began != 0 {
				continue
			}
			if syscall.Kill(p.PID, syscall.SIGSTOP) == nil {
				held[p.PID], quiet = p.Began, 0
			}
		}
		time.Sleep(5 * time.Millisecond) // for the signals to arrive
	}
	list, err := machine.Processes()
	if err != nil {
		log.Printf("server: listing what's running: %v", err)
	}
	n := 0
	for _, p := range list {
		if began, ok := held[p.PID]; ok && began == p.Began && syscall.Kill(p.PID, syscall.SIGKILL) == nil {
			n++
		}
	}
	return n
}

// stopRunaway stops what tab id's command started, and is how many programs
// that was. An agent in the tab carries on, as does a shell, which is
// interrupted as ctrl+c would. Only a tab with a warning up has it done.
func (s *Server) stopRunaway(id string) (int, error) {
	t := s.tabs.Get(id)
	if t == nil || t.Term == nil || s.programs.of(id) == 0 {
		return 0, errors.New("That session has no more programs than usual now, so nothing was stopped")
	}
	program, agent := t.Term.ProgramPID(), 0
	if t.Record.Kind == "claude" || t.Record.Kind == agentKind {
		agent = program
	}
	if c := t.Record.Claude; c != nil && c.PID > 0 && s.tabOf(c.PID) == id {
		agent = c.PID
	}
	if agent == 0 {
		syscall.Kill(program, syscall.SIGINT)
	}
	root := 0
	n := stopPrograms(func() []machine.Process {
		list, err := s.programs.all()
		if err != nil {
			log.Printf("server: listing what's running: %v", err)
			return nil
		}
		has := s.programsByTab(list)[id]
		if agent != 0 {
			has, root = commandPrograms(has, agent, root)
			return has
		}
		top, under := topProcess(t, parents(list)), has[:0:0]
		for _, p := range has {
			if p.PID != program && p.PID != top {
				under = append(under, p)
			}
		}
		return under
	})
	log.Printf("server: the user stopped %d programs in tab %s", n, id)
	if n == 0 {
		return 0, errors.New("Nothing was stopped: InOut can't tell which of its commands started them")
	}
	s.lookAtPrograms()
	return n, nil
}

// stopPrograms is the user asking for what tab's command started to be stopped.
func (c *client) stopPrograms(tab string) {
	n, err := c.srv.stopRunaway(tab)
	if err != nil {
		c.fail("", err.Error())
		return
	}
	c.send(protocol.Message{Type: protocol.TypeInfo, Text: "Stopped " + plural(n, "program")})
}
