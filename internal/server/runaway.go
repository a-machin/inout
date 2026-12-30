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
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/holder"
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
	// sayAgain is the least time between two notifications about one tab, and
	// two posts to its main agent. The red line comes and goes with the count.
	sayAgain = 10 * time.Minute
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

	looking sync.Mutex // held for a whole look, so an older list never comes after a newer

	mu     sync.Mutex
	base   int            // the fewest there have been since the last whole look
	since  int            // looks since that one
	failed bool           // the system won't say, which is logged once
	groups map[int]string // the tab each process group was in
	near   bool           // whether any had half too many at the last look, so the next is soon
	over   map[string]bool
	warned map[string]warning     // by tab, or by folder for a crowd
	told   map[string]time.Time   // when the user was last notified about each
	tell   map[string]stoppedNote // by tab, what its Claude hasn't been told yet
	ending map[string]bool        // the tabs whose programs are being stopped
}

func newProgramWatch() *programWatch {
	return &programWatch{limit: machine.MostPrograms(), count: machine.Count, all: machine.Processes,
		told: map[string]time.Time{}, tell: map[string]stoppedNote{}, ending: map[string]bool{}}
}

// warning is one that's up: n programs, all in one tab, or in a crowd that may
// be from any of several, or from none that can be told.
type warning struct {
	n    int
	tabs []string
	// folder is where a crowd runs, which is all there is to say whose it is.
	// Nothing in one is ever stopped.
	folder string
	// is is the command that started most of a tab's programs, name what it's
	// called and agent the process that ran it. None, when it can't be told.
	is    command
	name  string
	key   string // its claude.CommandKey, "" when a Claude didn't run it
	agent int
}

// id names the one command that the user is asked about, "" for none. The
// window gives it back with the yes, so no other can be stopped for it.
func (w warning) id() string {
	if w.folder != "" || w.is == (command{}) {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d.%d", w.agent, w.is.pid, w.is.group, w.is.began)
}

func (w warning) same(o warning) bool {
	return w.n == o.n && w.id() == o.id() && w.name == o.name && slices.Equal(w.tabs, o.tabs)
}

// stray is the biggest warning up that's for no tab, or nil.
func (w *programWatch) stray() *protocol.Runaway {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var most *protocol.Runaway
	for _, up := range w.warned {
		if len(up.tabs) == 0 && (most == nil || up.n > most.Programs) {
			most = &protocol.Runaway{Programs: up.n, Command: up.name, Folder: up.folder}
		}
	}
	return most
}

// of is the warning up for tab id, for its row, or nil.
func (w *programWatch) of(id string) *protocol.Runaway {
	if w == nil { // a server that watches none
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	up, ok := w.warned[id]
	for _, o := range w.warned {
		if !ok && o.folder != "" && slices.Contains(o.tabs, id) {
			up, ok = o, true
		}
	}
	if !ok {
		return nil
	}
	return &protocol.Runaway{Programs: up.n, Command: up.name, Stop: up.id(), Folder: up.folder}
}

// due is whether to look at every program now, given how many there are.
func (w *programWatch) due(total int) bool {
	w.since++
	if w.base == 0 || w.since >= quietLooks || total >= w.base+moreToLook || w.near || len(w.over)+len(w.warned) > 0 {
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
	w.looking.Lock()
	defer w.looking.Unlock()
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
	found := s.warningsIn(list)

	var fresh []string
	changed, near, number := false, false, tooMany(w.limit)
	w.mu.Lock()
	over, warned := map[string]bool{}, map[string]warning{}
	for key, now := range found {
		was, up := w.warned[key]
		near = near || now.n >= number/2
		switch {
		case up && now.n >= number/2, now.n >= 2*number, now.n >= number && w.over[key]:
			warned[key] = now
			changed = changed || !now.same(was)
			if !up && time.Since(w.told[key]) >= sayAgain {
				w.told[key] = time.Now()
				fresh = append(fresh, key)
			}
		case now.n >= number:
			over[key] = true
		}
	}
	changed = changed || len(warned) != len(w.warned)
	w.over, w.warned, w.near = over, warned, near
	w.mu.Unlock()

	for _, key := range fresh {
		s.warnOfPrograms(warned[key], total)
	}
	if changed {
		s.resendTabs()
	}
}

// warningsIn is what there would be to warn of in list, however few they are:
// by tab, and by folder for what may be from any of several tabs.
func (s *Server) warningsIn(list []machine.Process) map[string]warning {
	in, crowds := s.programsByTab(list)
	out := map[string]warning{}
	for id, has := range in {
		now := warning{n: len(has), tabs: []string{id}}
		if now.n >= aCommand {
			s.programs.mu.Lock()
			was := s.programs.warned[id]
			s.programs.mu.Unlock()
			if now.agent = s.agentOf(id, has); now.agent == was.agent && was.is != (command{}) {
				// The same command as long as there is anything much of it, so
				// the question isn't about another by the time it's answered.
				if left, _ := commandPrograms(has, now.agent, was.is); len(left) >= aCommand {
					now.is, now.name, now.key = was.is, was.name, was.key
				}
			}
			if now.is == (command{}) {
				if _, now.is = commandPrograms(has, now.agent, command{}); now.is.pid != 0 {
					args := proc.Args(now.is.pid)
					now.name = programName(args)
					if text, ok := claudesCommand(args); ok {
						now.key = claude.CommandKey(text)
					}
				}
			}
		}
		out[id] = now
	}
	for _, c := range crowds {
		dir, err := holder.ProcessCwd(c.first)
		if err != nil || proc.Front(c.first) != 0 {
			continue // an agent's commands have no terminal, and another app's shell does
		}
		now, near := out["in "+dir], agentsNear(dir, s.tabs.List())
		if len(near) == 0 {
			// By itself, as two apps' programs in one folder are no runaway.
			if args := proc.Args(c.first); !ofAnApp(args) {
				out[fmt.Sprintf("group %d", c.group)] = warning{n: c.n, folder: dir, name: programName(args)}
			}
			continue
		}
		now.tabs, now.folder = near, dir
		now.n += c.n
		out["in "+dir] = now
	}
	return out
}

// programName is what args start, for a line that others may see and that may
// be kept: the program, and the script's name when that's a shell or the like.
// Everything else could hold a secret, so it's left out, and "" is given when
// where the name is can't be told.
func programName(args []string) string {
	text, evaled := claudesCommand(args)
	words := args
	if evaled {
		// The first part that does more than set up for the next. With a quote
		// or the like in there the parts can't be told apart.
		parts := []string{text}
		if !strings.ContainsAny(text, "\"'`\\$(){}") {
			parts = strings.FieldsFunc(text, func(r rune) bool { return r == ';' || r == '&' || r == '|' || r == '\n' })
		}
		words = nil
		for _, part := range parts {
			words = strings.Fields(part)
			for len(words) > 0 && setsVariable.MatchString(words[0]) {
				if _, value, _ := strings.Cut(words[0], "="); strings.ContainsAny(value, "\"'`\\$(){}") {
					return "" // where the value ends can't be told
				}
				words = words[1:]
			}
			if len(words) > 0 && !setsUp[words[0]] {
				break
			}
			words = nil
		}
	}
	if len(words) == 0 {
		return ""
	}
	name := filepath.Base(words[0])
	if !plainName.MatchString(name) || strings.Contains(words[0], "://") {
		return ""
	}
	if runs := strings.TrimRight(strings.ToLower(name), "0123456789."); runsScripts[runs] && len(words) > 1 {
		if script := filepath.Base(words[1]); plainName.MatchString(script) && !strings.HasPrefix(words[1], "-") {
			name += " " + script
		}
	}
	return ansi.Truncate(name, 40, "…")
}

var (
	setsVariable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	plainName    = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	setsUp       = map[string]bool{"cd": true, "export": true, "set": true, "unset": true, "source": true, ".": true}
	runsScripts  = map[string]bool{"sh": true, "bash": true, "zsh": true, "fish": true, "dash": true, "ksh": true,
		"python": true, "node": true, "ruby": true, "perl": true}
)

// ofAnApp reports whether args start an app's own program, as a browser may
// have hundreds. A Mac's Python is in an app too, and runs anything.
func ofAnApp(args []string) bool {
	return len(args) > 0 && strings.Contains(args[0], ".app/Contents/") && !strings.Contains(args[0], "/Python.app/Contents/")
}

// claudesCommand is the command that Claude Code was running with args, and
// false when they aren't its. It runs each in a shell that sets itself up first
// and then evals it, quoted.
func claudesCommand(args []string) (string, bool) {
	if len(args) != 3 || args[1] != "-c" || !strings.Contains(args[2], "/shell-snapshots/") {
		return "", false
	}
	_, rest, ok := strings.Cut(args[2], " && eval '")
	if !ok {
		return "", false
	}
	const quote = `'"'"'`
	var b strings.Builder
	for {
		part, after, _ := strings.Cut(rest, "'")
		b.WriteString(part)
		if !strings.HasPrefix("'"+after, quote) {
			return b.String(), true
		}
		b.WriteByte('\'')
		rest = after[len(quote)-1:]
	}
}

// programsByTab is what runs in each tab, by its id, and the crowds in none.
func (s *Server) programsByTab(list []machine.Process) (map[string][]machine.Process, []crowd) {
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
	known := w.groups
	w.mu.Unlock()
	in, groups, crowds := programsIn(list, tops, programs, known, proc.Session)
	w.mu.Lock()
	w.groups = groups
	w.mu.Unlock()
	return in, crowds
}

// agentsNear is the tabs with an agent working in dir, or in the nearest folder
// above it that has any, those with a turn going first.
func agentsNear(dir string, list []*Tab) []string {
	var busy, rest []string
	near := 0
	for _, t := range list {
		r := t.Record
		if r.Kind != "claude" && r.Kind != agentKind && (r.Claude == nil || r.Claude.PID == 0) {
			continue
		}
		at, err := holder.RealPath(r.Cwd)
		if err != nil || dir != at && !strings.HasPrefix(dir, at+"/") || len(at) < near {
			continue
		}
		if len(at) > near {
			busy, rest, near = nil, nil, len(at)
		}
		if c := doing(r); c != nil && c.State == claude.Working {
			busy = append(busy, r.ID)
		} else {
			rest = append(rest, r.ID)
		}
	}
	return append(busy, rest...)
}

// crowd is n programs in one process group that no tab can be told to have
// started, whose first has lost its parent.
type crowd struct{ first, n, group int }

// programsIn is what runs in each tab: all that comes under its top process,
// the nearest one when there are several. One whose parent has gone comes
// under nothing, so it's known by its process group, now or at the last look
// (groups), or by its terminal session, which a tab's program leads. An agent
// gives each command a session of its own, so what's left of one that ended at
// once may be in none of those, and is given as a crowd. It gives the groups
// to pass next time too.
func programsIn(list []machine.Process, tops, programs map[int]string, groups map[int]string, session func(int) int) (in map[string][]machine.Process, now map[int]string, crowds []crowd) {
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
	now = map[int]string{}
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
	first := map[int]int{} // by group, a process of it with no parent and no tab
	size := map[int]int{}
	for _, p := range list {
		at := places[p.PID]
		if at.tab != "" || left[at.top] != "" || p.PID <= 1 || p.Group <= 1 {
			continue
		}
		size[p.Group]++
		if at.top == p.PID && (first[p.Group] == 0 || p.PID < first[p.Group]) {
			first[p.Group] = p.PID
		}
	}
	for group, pid := range first {
		if size[group] >= aCommand {
			crowds = append(crowds, crowd{pid, size[group], group})
		}
	}
	in = map[string][]machine.Process{}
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
	return in, now, crowds
}

// warnOfPrograms tells the user of now, and the main agents of its tabs'
// projects, with total programs on the whole computer. The window's red line
// comes with the tabs.
func (s *Server) warnOfPrograms(now warning, total int) {
	var records []store.TabRecord
	for _, id := range now.tabs {
		if r, ok := s.tabs.listedRecord(id); ok {
			records = append(records, r)
		}
	}
	if len(records) == 0 && len(now.tabs) > 0 {
		return // they've closed
	}
	set, windows := s.tabs.cfg(), s.usersWindows()
	icons := set.TabIcons != "off"
	log.Printf("server: %d programs running for tabs %v, of %d on the computer", now.n, now.tabs, total)
	text, tab := "", ""
	if len(records) == 1 {
		tab = records[0].ID
	}
	switch {
	case len(records) == 0:
		text = fmt.Sprintf("%d programs running in %s, ", now.n, now.folder)
		if now.name != "" {
			text += "started by " + now.name + ", "
		}
		text += "and there may be more without end. InOut can't tell what they're from, so it can't stop them."
	case now.folder == "":
		text = fmt.Sprintf("%s has %d programs running and may be starting more without end. ", newsWho(records[0], icons), now.n)
		if now.id() != "" {
			text += "InOut can stop them."
		} else {
			text += "Go there and press ctrl+c."
		}
	default:
		var names []string
		for _, r := range records {
			names = append(names, newsWho(r, icons))
		}
		text = fmt.Sprintf("%d programs running in %s, and there may be more without end. They could be from %s: InOut can't tell, so it can't stop them.", now.n, now.folder, orList(names))
	}
	s.record(protocol.NotifyInOut, tab, text, "InOut")
	if limit := s.programs.limit; limit > 0 && total >= limit*9/10 && len(windows) > 0 {
		// There may be no room for the program that shows a notification, so
		// a window asks its terminal to. One is enough.
		if s.mayTell("", set) {
			windows[0].send(protocol.Message{Type: protocol.TypeDesktop, Text: text})
		}
	} else {
		s.tellDesktop("", text)
	}
	if len(records) > 0 {
		s.tellMainOfPrograms(now, records)
	}
}

// orList is names as "a", "a or b", or "a, b or 3 more".
func orList(names []string) string {
	switch n := len(names); {
	case n > 3:
		return fmt.Sprintf("%s, %s or %d more", names[0], names[1], n-2)
	case n > 1:
		return strings.Join(names[:n-1], ", ") + " or " + names[n-1]
	}
	return strings.Join(names, "")
}

// tellMainOfPrograms posts to the main agent of each project that records are
// in about now, but for one that's among them.
func (s *Server) tellMainOfPrograms(now warning, records []store.TabRecord) {
	var names, told []string
	for _, r := range records {
		names = append(names, claude.OneLine(tabTitle(r)))
	}
	text := fmt.Sprintf("%s has %d programs running, and its command may be starting them without end. ", names[0], now.n)
	if now.folder != "" {
		text = fmt.Sprintf("%d programs are running in %s, and there may be more without end. They could be from %s: InOut can't tell which, so it can't stop them. ", now.n, now.folder, orList(names))
	}
	text += "The user has been told, and InOut stops nothing by itself. A message won't reach a session until its command ends, " +
		"so look with read_tab and tell the user what the command is. Don't stop its programs yourself."
	for _, r := range records {
		main := s.mainOf(r.ProjectID)
		if r.ProjectID == "" || main == "" || slices.Contains(now.tabs, main) || slices.Contains(told, r.ProjectID) {
			continue
		}
		told = append(told, r.ProjectID)
		say := s.spend.Text(spend.ManyPrograms, text, "")
		if say == "" {
			return
		}
		if _, err := s.postToForum(r.ProjectID, work.Post{From: inoutFrom, Kind: "status", Text: say, Affects: []string{"main"}}); err != nil {
			log.Printf("server: couldn't say in %s that tab %s has too many programs: %v", r.ProjectID, r.ID, err)
		}
	}
}

// command is one an agent or a shell ran, by the first process of it, 0 when
// that has gone, when that began, and the process group of it, 0 when it's the
// agent's own.
type command struct {
	pid, group int
	began      int64
}

// commandPrograms is the programs of one command that the agent with process
// id agent started, out of has, all its tab's. It's what the command's first
// process started, and what that left with no parent, known by its group. With
// no command given it's the one with the most, and it gives that back to find
// the same one again. None when no command has aCommand of them and half of
// all there are, as which to stop would be a guess, or when the agent isn't
// one of them.
func commandPrograms(has []machine.Process, agent int, is command) ([]machine.Process, command) {
	parent, group, began := parents(has), map[int]int{}, map[int]int64{}
	for _, p := range has {
		group[p.PID], began[p.PID] = p.Group, p.Began
	}
	if _, there := group[agent]; !there {
		return nil, is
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
	if is == (command{}) {
		all, most := 0, 0
		for at, list := range of {
			all += len(list)
			if len(list) <= most {
				continue
			}
			if most = len(list); at < 0 {
				is = command{group: -at}
			} else if is = (command{pid: at, group: group[at], began: began[at]}); group[at] == group[agent] {
				is.group = 0
			}
		}
		if most < aCommand || 2*most < all {
			return nil, command{}
		}
	}
	var list []machine.Process
	if is.pid != 0 && began[is.pid] == is.began { // else another has its id by now
		list = of[is.pid]
	}
	if is.group != 0 {
		list = append(slices.Clip(list), of[-is.group]...)
	}
	return list, is
}

// behindLauncher is the agent that a tab's program runs, which is that program
// unless it's only a launcher, as npm makes: then it has one child, in its own
// process group.
func behindLauncher(has []machine.Process, program int) int {
	for range has {
		var under []machine.Process
		group := 0
		for _, p := range has {
			if p.Parent == program {
				under = append(under, p)
			} else if p.PID == program {
				group = p.Group
			}
		}
		if len(under) != 1 || under[0].Group != group {
			break
		}
		program = under[0].PID
	}
	return program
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
			if machine.Began(p.PID) == p.Began && syscall.Kill(p.PID, syscall.SIGSTOP) == nil {
				held[p.PID], quiet = p.Began, 0
			}
		}
		time.Sleep(5 * time.Millisecond) // for the signals to arrive
	}
	var list []machine.Process
	for range 3 {
		var err error
		if list, err = machine.Processes(); err == nil {
			break
		}
		log.Printf("server: listing what's running: %v", err)
	}
	n := 0
	for _, p := range list {
		if began, ok := held[p.PID]; ok && began == p.Began && syscall.Kill(p.PID, syscall.SIGKILL) == nil {
			delete(held, p.PID)
			n++
		}
	}
	for pid := range held { // not the one it was, or it can't be told: it carries on
		syscall.Kill(pid, syscall.SIGCONT)
	}
	return n
}

// agentOf is the process in tab id that commands are started by, out of has,
// all that runs in it: its Claude or other agent, or else its shell. 0 when
// the tab has gone, or its agent can't be found.
func (s *Server) agentOf(id string, has []machine.Process) int {
	t := s.tabs.Get(id)
	if t == nil || t.Term == nil {
		return 0
	}
	program := t.Term.ProgramPID()
	if c := t.Record.Claude; c != nil && c.PID > 0 && slices.ContainsFunc(has, func(p machine.Process) bool { return p.PID == c.PID }) {
		return c.PID
	}
	if t.Record.Kind == "claude" || t.Record.Kind == agentKind || t.Record.Claude != nil {
		at := behindLauncher(has, program)
		for _, p := range has {
			// The agent may be what this shell runs, so which is its command
			// can't be told.
			if p.PID == at && slices.Contains([]string{"sh", "bash", "zsh", "fish", "dash", "ksh", "tcsh"}, strings.TrimPrefix(p.Name, "-")) {
				return 0
			}
		}
		return at
	}
	return program
}

// stopRunaway stops the command that the user was asked about in tab id, as
// its warning's id had it, and is how many programs that was. The agent or
// shell that ran it carries on, with whatever else it started. Nothing is
// stopped when it isn't still that command, run by the same agent.
func (s *Server) stopRunaway(id, asked string) (int, error) {
	if !s.begin() { // closing waits for this, as what's held must not be left so
		return 0, errNotThatCommand
	}
	defer s.wg.Done()
	w := s.programs
	w.mu.Lock()
	up, ending := w.warned[id], w.ending[id]
	if !ending {
		w.ending[id] = true
	}
	w.mu.Unlock()
	if ending {
		return 0, errors.New("Its programs are already being stopped")
	}
	defer func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.ending, id)
	}()
	if asked == "" || up.id() != asked {
		return 0, errNotThatCommand
	}
	n, began := 0, false
	n = stopPrograms(func() []machine.Process {
		list, err := w.all()
		if err != nil {
			log.Printf("server: listing what's running: %v", err)
			return nil
		}
		in, _ := s.programsByTab(list)
		has := in[id]
		if s.agentOf(id, has) != up.agent || up.agent <= 1 {
			return nil
		}
		set, _ := commandPrograms(has, up.agent, up.is)
		if !began && len(set) < aCommand {
			return nil
		}
		if t := s.tabs.Get(id); t != nil && !began {
			// Before any is stopped, as the command's own hook can come before
			// this has finished.
			s.keepStopped(t.Record, up)
		}
		began = true
		return set
	})
	log.Printf("server: the user stopped %d programs in tab %s", n, id)
	if n == 0 {
		s.stoppedGiven(id)
		return 0, errNotThatCommand
	}
	s.lookAtPrograms()
	return n, nil
}

// stoppedNote is what a Claude is to be told of its command that the user
// stopped, at at, in its conversation session.
type stoppedNote struct {
	session, text string
	key           string // the command's claude.CommandKey, "" when that can't be told
	at            time.Time
	tries         int // how often a hook has been given it
}

// stoppedTries is how often it's given with no hook saying it got through, as
// one of an older InOut never does.
const stoppedTries = 3

// ownResult is how long the stopped command's own hook has to come before any
// other may tell its Claude.
const ownResult = 10 * time.Second

// keepStopped keeps what r's Claude is to be told once the user has stopped
// the command that up is about, if it was that Claude's. Otherwise all it sees
// is that the command failed, and it may well run it again.
func (s *Server) keepStopped(r store.TabRecord, up warning) {
	if r.Claude == nil || r.Claude.PID != up.agent {
		return
	}
	what := "a command of this session's"
	if up.name != "" {
		what = `"` + up.name + `"`
	}
	text := fmt.Sprintf("The user stopped %s in InOut, as it was starting programs without end (%d were running). Don't run it again as it is.", what, up.n)
	w := s.programs
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tell[r.ID] = stoppedNote{session: r.Claude.ID, text: text, key: up.key, at: time.Now()}
}

// stoppedFor is what hook e of tab's Claude is to say of a command that was
// stopped, "" for nothing. It goes with the command's own result, to the
// subagent if one ran it, or else with whatever the Claude is next sent, but
// never on a Stop, as that would start it off again.
func (s *Server) stoppedFor(tab string, e claude.Event) string {
	w := s.programs
	if w == nil {
		return ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	x, ok := w.tell[tab]
	if !ok {
		return ""
	}
	if e.SessionID != "" && x.session != "" && e.SessionID != x.session {
		delete(w.tell, tab) // another conversation, which never ran it
		return ""
	}
	switch {
	case e.Name == "PostToolUseFailure" && x.key != "" && e.Failed == x.key:
	case e.AgentID != "":
		return ""
	case e.Name == "PostToolUseFailure" && e.ToolName == "Bash": // Claude Code may have reworded it, as it does a pipe
	case e.Name == "UserPromptSubmit" && !claude.IsClosingAsk(e.Prompt):
	case (e.Name == "PostToolUse" || e.Name == "PostToolUseFailure") && time.Since(x.at) >= ownResult:
	default:
		return ""
	}
	if x.tries++; x.tries < stoppedTries {
		w.tell[tab] = x
	} else {
		delete(w.tell, tab)
	}
	return s.spend.Text(spend.StoppedCommand, x.text, x.text)
}

// stoppedGiven is that tab's Claude has been told, or has nothing to be told.
func (s *Server) stoppedGiven(tab string) {
	s.programs.mu.Lock()
	defer s.programs.mu.Unlock()
	delete(s.programs.tell, tab)
}

var errNotThatCommand = errors.New("That command isn't running any more, so nothing was stopped")

// stopPrograms is the user saying yes to stopping command in tab.
func (c *client) stopPrograms(tab, command string) {
	n, err := c.srv.stopRunaway(tab, command)
	if err != nil {
		c.fail("", err.Error())
		return
	}
	c.send(protocol.Message{Type: protocol.TypeInfo, Text: "Stopped " + plural(n, "program")})
}
