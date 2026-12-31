package server

// This file is a project's dev servers (inout dev): the programs on its list,
// such as its site, each started once and shared by its sessions. A session
// asks for one and gets the one that's there, with its address and which folder
// and commit it runs from. Each runs in a command tab. InOut starts one only
// when a session or the user asks, and only as the user agreed to it.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

// Vars so tests can shorten them.
var (
	devLookEvery = time.Second     // while one starts, how often its port is tried
	devLookFor   = 2 * time.Minute // and for how long
	devStopWait  = 6 * time.Second // a holder kills its program after 3
	devDialWait  = 300 * time.Millisecond
	devSlowFor   = 10 * time.Second // how long a port that didn't say is tried again
)

// devGroup is the group the servers' tabs are in.
const devGroup = "Servers"

// devNamesLength is about how long the servers' names can be together in what a
// session is told as it starts, which keeps that under 60 tokens.
const devNamesLength = 70

// devLastLines is how much of what a server wrote is kept once it has ended.
const devLastLines = 8

// devRun is a server as it was last started.
type devRun struct {
	Tab   string           `json:"tab"`
	Entry devservers.Entry `json:"entry"` // as it was started
	// Port is the one it was given, for an entry with PerWorktree.
	Port int `json:"port,omitempty"`
	// Root is the checkout it runs from, "" for one outside git.
	Root   string `json:"root,omitempty"`
	Dir    string `json:"dir"`
	Branch string `json:"branch,omitempty"`
	Commit string `json:"commit,omitempty"`
	By     string `json:"by"` // the tab's name that started it
	At     int64  `json:"at"` // unix seconds
	// Users are the tabs of the sessions that have asked for it since.
	Users []string `json:"users,omitempty"`
	// User is that the user has asked for it, in a shell of theirs.
	User bool `json:"user,omitempty"`
	// Lost is that InOut found it running with nothing noted of it, so others
	// may use it. Again is that it was stopped only to be started again.
	Lost  bool `json:"lost,omitempty"`
	Again bool `json:"again,omitempty"`
	// Up is that its port answered when last tried.
	Up bool `json:"up,omitempty"`
	// Ended is that its program has gone: Stopped when it was closed, else How
	// says what became of it and Last is the end of what it wrote.
	Ended   bool `json:"ended,omitempty"`
	Stopped bool `json:"stopped,omitempty"`
	// PID is its tab's program, which started at Began, to end it by should its
	// tab be out of reach. Both are 0 for one from before they were kept.
	PID   int    `json:"pid,omitempty"`
	Began int64  `json:"began,omitempty"`
	How   string `json:"how,omitempty"`
	Last  string `json:"last,omitempty"`
}

// port is where r answers, 0 for nowhere.
func (r devRun) port() int { return cmp.Or(r.Port, r.Entry.Port) }

// address is r's, "" for one with no port.
func (r devRun) address() string {
	if r.Port != 0 {
		return r.Entry.ForPort(r.Port).Address()
	}
	return r.Entry.Address()
}

// command is what r runs, with its port filled in.
func (r devRun) command() []string {
	if r.Port != 0 {
		return r.Entry.ForPort(r.Port).Command
	}
	return r.Entry.Command
}

// key is what r is kept by in its project.
func (r devRun) key() string {
	if r.Entry.PerWorktree {
		return worktreeKey(r.Entry.Name, r.Root)
	}
	return r.Entry.Name
}

// worktreeKey is what name's server for the checkout root is kept by. No name
// has an @ in it.
func worktreeKey(name, root string) string { return name + "@" + root }

// devSaved is dev-servers.json. Agreed goes by project and then server, and
// Runs by project and then devRun.key.
type devSaved struct {
	Agreed map[string]map[string]devAgreed `json:"agreed"`
	Runs   map[string]map[string]*devRun   `json:"runs"`
}

// devAgreed is a server exactly as it was when the user said yes to it, and the
// real folders they said yes to it in.
type devAgreed struct {
	Entry   devservers.Entry `json:"entry"`
	Folders []string         `json:"folders,omitempty"`
}

// devSeen is what a question about a server showed, which a yes is to: what
// runs and where, and for a stop or a restart which tab closes and who uses it.
type devSeen struct {
	entry    devservers.Entry
	dir, tab string
	using    []string
	lost     int // the program to end by its process id, its tab being out of reach
}

// devKey is what a tab that runs project's server key has as its Server.
func devKey(project, key string) string { return project + "/" + key }

// devList is the server's dev servers. Its mu may be held when Tabs' is taken,
// never the other way round.
type devList struct {
	mu       sync.Mutex
	saved    devSaved
	lists    map[string][]devservers.Entry // each project's, as last read
	watching map[string]bool               // tabs whose port is being tried
	early    map[string]devRun             // tabs that ended before their run was noted
	slow     map[string]bool               // tabs whose port didn't say and is being tried again
	ports    map[int]bool                  // given out to servers that are being started
	turns    sync.Map                      // project/name -> *sync.Mutex: one start or stop at a time
	writing  sync.Mutex
	saves    int // under mu
	written  int // under writing
}

func devStateFile() string { return filepath.Join(paths.StateDir(), "dev-servers.json") }

func devListFile(project string) string {
	return filepath.Join(paths.ProjectDir(project), "servers.json")
}

func (d *devList) load() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lists, d.watching, d.early, d.ports = map[string][]devservers.Entry{}, map[string]bool{}, map[string]devRun{}, map[int]bool{}
	d.slow = map[string]bool{}
	data, err := os.ReadFile(devStateFile())
	if err == nil {
		err = json.Unmarshal(data, &d.saved)
	}
	if err != nil && !os.IsNotExist(err) {
		log.Printf("server: can't read %s, so the user is asked about each dev server again: %v", devStateFile(), err)
		d.saved = devSaved{}
	}
	if d.saved.Agreed == nil {
		d.saved.Agreed = map[string]map[string]devAgreed{}
	}
	for _, agreed := range d.saved.Agreed {
		for name, a := range agreed {
			if a.Entry.Name != name || a.Entry.Check() != nil { // not InOut's writing
				delete(agreed, name)
			}
		}
	}
	if d.saved.Runs == nil {
		d.saved.Runs = map[string]map[string]*devRun{}
	}
	for _, runs := range d.saved.Runs {
		for key, r := range runs {
			if r == nil || r.key() != key {
				delete(runs, key)
			}
		}
	}
}

// saveLocked takes what's kept as it is, and gives what writes it, to be called
// once mu is let go.
func (d *devList) saveLocked() func() {
	data, err := json.Marshal(d.saved)
	d.saves++
	n := d.saves
	return func() {
		d.writing.Lock()
		defer d.writing.Unlock()
		if n <= d.written {
			return
		}
		if err == nil {
			err = store.WriteFile(devStateFile(), data)
		}
		if err != nil {
			log.Printf("server: can't save %s: %v", devStateFile(), err)
			return
		}
		d.written = n
	}
}

// change has f change what's kept, and saves it.
func (d *devList) change(f func(*devSaved)) {
	d.mu.Lock()
	f(&d.saved)
	write := d.saveLocked()
	d.mu.Unlock()
	write()
}

// turn waits for project's server name to be nobody else's to start or stop.
func (d *devList) turn(project, name string) (done func()) {
	one, _ := d.turns.LoadOrStore(project+"/"+name, new(sync.Mutex))
	one.(*sync.Mutex).Lock()
	return one.(*sync.Mutex).Unlock
}

// runsOf is copies of project's runs of the server name, or of all its servers
// with "", by port.
func (d *devList) runsOf(project, name string) []devRun {
	return d.runsWhere(func(of string, r *devRun) bool { return of == project && (name == "" || r.Entry.Name == name) })
}

// runsWhere is copies of the runs that are wanted, by name and port.
func (d *devList) runsWhere(want func(project string, r *devRun) bool) []devRun {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []devRun
	for of, runs := range d.saved.Runs {
		for _, r := range runs {
			if want(of, r) {
				c := *r
				c.Users = slices.Clone(r.Users)
				out = append(out, c)
			}
		}
	}
	slices.SortFunc(out, func(a, b devRun) int {
		return cmp.Or(strings.Compare(a.Entry.Name, b.Entry.Name), cmp.Compare(a.port(), b.port()), strings.Compare(a.key(), b.key()))
	})
	return out
}

// run is a copy of project's server key as it was last started.
func (d *devList) run(project, key string) (devRun, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r := d.saved.Runs[project][key]
	if r == nil {
		return devRun{}, false
	}
	c := *r
	c.Users = slices.Clone(r.Users)
	return c, true
}

// agreed is whether the user has said yes to e as it is, in some folder.
func (d *devList) agreed(project string, e devservers.Entry) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	was, ok := d.saved.Agreed[project][e.Name]
	return ok && was.Entry.Same(e)
}

// agreedIn is whether they have for the real folder dir.
func (d *devList) agreedIn(project string, e devservers.Entry, dir string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	was, ok := d.saved.Agreed[project][e.Name]
	return ok && dir != "" && was.Entry.Same(e) && slices.Contains(was.Folders, dir)
}

// loadDev reads what's kept and each project's list, as the server starts.
func (s *Server) loadDev() {
	s.dev.load()
	s.tabs.onServerEnded(s.devEnded)
}

// readDevLists has the window's rows for the projects there are, and goes on
// trying the port of any that was still starting.
func (s *Server) readDevLists() {
	if s.work == nil {
		return
	}
	for _, p := range s.work.List() {
		list, err := s.devServers(p.ID) // an archived one's too, as it can come back
		if err != nil {
			log.Printf("server: %s's dev servers: %v", p.ID, err)
		}
		s.adoptDev(p.ID, list)
		s.forgetGoneTrees(p.ID)
		for _, r := range s.dev.runsOf(p.ID, "") {
			if _, on := devservers.Find(list, r.Entry.Name); on && s.devLive(r) && !r.Up {
				s.watchDev(p.ID, r)
			}
		}
	}
}

// devServers is project's list, read again, as anyone can change the file.
func (s *Server) devServers(project string) ([]devservers.Entry, error) {
	list, err := devservers.Read(devListFile(project))
	if err != nil {
		return nil, err
	}
	s.dev.mu.Lock()
	s.dev.lists[project] = slices.Clone(list) // the caller may change its own
	s.dev.mu.Unlock()
	return list, nil
}

// forgetGoneTrees drops what's kept of servers that have ended in checkouts
// that have been deleted.
func (s *Server) forgetGoneTrees(project string) {
	var gone []string
	for _, r := range s.dev.runsOf(project, "") {
		if _, err := os.Stat(r.Root); r.Entry.PerWorktree && os.IsNotExist(err) && !s.devLive(r) {
			gone = append(gone, r.key())
		}
	}
	if len(gone) > 0 {
		s.dev.change(func(d *devSaved) {
			for _, key := range gone {
				delete(d.Runs[project], key)
			}
		})
	}
}

// devShown is a server as it's listed: an entry by its run's key, or by its
// name when there's no run to show.
type devShown struct {
	key   string
	entry devservers.Entry
}

// shownDev is list as it's shown: a server with one for each worktree once for
// each that runs or ended by itself, and those that run and aren't on the list
// any more after the rest.
func (s *Server) shownDev(project string, list []devservers.Entry) []devShown {
	runs := s.dev.runsOf(project, "")
	var out []devShown
	for _, e := range list {
		shown := len(out)
		if !e.PerWorktree {
			out = append(out, devShown{e.Name, e})
		}
		for _, r := range runs {
			if r.Entry.Name == e.Name && r.key() != e.Name && (s.devLive(r) || e.PerWorktree && !r.Stopped) || r.key() == e.Name && e.PerWorktree && s.devLive(r) {
				out = append(out, devShown{r.key(), e})
			}
		}
		if len(out) == shown {
			out = append(out, devShown{e.Name, e})
		}
	}
	for _, r := range runs {
		if _, on := devservers.Find(list, r.Entry.Name); !on && s.devLive(r) {
			out = append(out, devShown{r.key(), r.Entry})
		}
	}
	return out
}

// adoptDev notes the servers of project that run in a tab nothing is noted
// about: InOut restarted just as one was started, or what was kept was lost.
func (s *Server) adoptDev(project string, list []devservers.Entry) {
	for _, t := range s.tabs.Listed() {
		r := t.Record
		key, ours := strings.CutPrefix(r.Server, devKey(project, ""))
		if !ours || s.dev.knows(r.ID) {
			continue
		}
		name, tree, own := strings.Cut(key, "@")
		e, ok := devservers.Find(list, name)
		if !ok {
			e = devservers.Entry{Name: name, Command: []string{"(not known)"}}
		}
		root := checkoutOf(r.Cwd)
		if e.PerWorktree = own; own { // as it was started, whatever the list says
			root = tree
		}
		run := devRun{Tab: r.ID, Entry: e, Root: root, Dir: r.Cwd, Branch: branchOf(root), By: "a session before InOut restarted", At: r.Created, Lost: true}
		if own {
			run.Port = portGiven(r.Argv)
		}
		s.dev.mu.Lock()
		if s.dev.knowsLocked(r.ID) { // it was being started just now
			s.dev.mu.Unlock()
			continue
		}
		if was := s.dev.saved.Runs[project][key]; was == nil || was.Ended || s.tabs.ended(was.Tab) {
			if s.dev.saved.Runs[project] == nil {
				s.dev.saved.Runs[project] = map[string]*devRun{}
			}
			s.dev.saved.Runs[project][key] = &run
		}
		write := s.dev.saveLocked()
		s.dev.mu.Unlock()
		write()
	}
}

// portGiven is the port that argv, a server's, was given, or 0.
func portGiven(argv []string) int {
	for i, w := range argv {
		if port, ok := strings.CutPrefix(w, "PORT="); ok && i > 0 && argv[i-1] == "env" {
			n, _ := strconv.Atoi(port)
			return n
		}
	}
	return 0
}

// knows is whether some run is in tab.
func (d *devList) knows(tab string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.knowsLocked(tab)
}

func (d *devList) knowsLocked(tab string) bool {
	for _, runs := range d.saved.Runs {
		for _, r := range runs {
			if r.Tab == tab {
				return true
			}
		}
	}
	return false
}

// devLive is whether r's program is running, or its tab is still to be brought
// back after a restart.
func (s *Server) devLive(r devRun) bool { return r.Tab != "" && !r.Ended && !s.tabs.ended(r.Tab) }

// devEnded notes that the server in tab has ended: how, and the end of what it
// wrote. closed is that InOut ended it because it was asked to.
func (s *Server) devEnded(tab, how, last string, closed bool) {
	d := &s.dev
	d.mu.Lock()
	delete(d.slow, tab)
	var r *devRun
	for _, runs := range d.saved.Runs {
		for _, x := range runs {
			if x.Tab == tab {
				r = x
			}
		}
	}
	if r == nil { // it ended before startDev noted it
		d.early[tab] = devRun{Ended: true, Stopped: closed, How: how, Last: last}
		d.mu.Unlock()
		return
	}
	r.Ended, r.Up, r.Stopped, r.How, r.Last = true, false, closed, how, last
	write := d.saveLocked()
	d.mu.Unlock()
	write()
	s.resendTabs()
}

// portSaid is what trying a port on this machine showed.
type portSaid int

const (
	portUnsure  portSaid = iota // it didn't say in time, as on a busy computer
	portFree                    // nothing has it: every connection was refused
	portAnswers                 // something accepts connections there
)

// tryPort is whether something accepts connections on port on this machine. Its
// two addresses are tried apart, as for "localhost" only one's error is given.
func tryPort(port int) portSaid {
	other := make(chan portSaid, 1)
	go func() { other <- tryAddress("::1", port) }()
	return bothSaid(tryAddress("127.0.0.1", port), <-other)
}

// bothSaid is what a port says whose two addresses say a and b.
func bothSaid(a, b portSaid) portSaid {
	switch {
	case a == portAnswers || b == portAnswers:
		return portAnswers
	case a == portFree && b == portFree:
		return portFree
	}
	return portUnsure
}

func tryAddress(ip string, port int) portSaid {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, strconv.Itoa(port)), devDialWait)
	switch {
	case err == nil:
		c.Close()
		return portAnswers
	case errors.Is(err, syscall.ECONNREFUSED) || !hasAddress(ip):
		return portFree
	}
	return portUnsure
}

// hasAddress is whether this machine has ip, as one with IPv6 turned off has no
// ::1. It's true when that can't be told.
func hasAddress(ip string) bool {
	all, err := net.InterfaceAddrs()
	return err != nil || slices.ContainsFunc(all, func(a net.Addr) bool {
		n, ok := a.(*net.IPNet)
		return ok && n.IP.Equal(net.ParseIP(ip))
	})
}

// lookAtDev tries r's port, notes the answer and gives it. When the port didn't
// say, what was noted stands while it's tried again.
func (s *Server) lookAtDev(project string, r devRun) portSaid {
	if r.port() == 0 {
		return portAnswers
	}
	said := tryPort(r.port())
	if said == portUnsure {
		s.lookAgain(project, r)
	} else {
		s.noteDevUp(project, r, said == portAnswers)
	}
	return said
}

// lookAgain tries the port of r, noted as up, until it says or devSlowFor is
// over. Then r isn't up any more, as a hung program's port never says.
func (s *Server) lookAgain(project string, r devRun) {
	s.dev.mu.Lock()
	now := s.dev.saved.Runs[project][r.key()]
	if now == nil || now.Tab != r.Tab || !now.Up || s.dev.slow[r.Tab] {
		s.dev.mu.Unlock()
		return
	}
	s.dev.slow[r.Tab] = true
	s.dev.mu.Unlock()
	if !s.begin() {
		return
	}
	go func() {
		defer s.wg.Done()
		tick, late := time.NewTicker(devLookEvery), time.NewTimer(devSlowFor)
		defer tick.Stop()
		defer late.Stop()
		for {
			select {
			case <-s.done:
				return
			case <-late.C:
				s.dev.mu.Lock()
				still := s.dev.slow[r.Tab]
				s.dev.mu.Unlock()
				if still {
					s.noteDevUp(project, r, false)
				}
				return
			case <-tick.C:
			}
			s.dev.mu.Lock()
			still := s.dev.slow[r.Tab] // another look may have had an answer
			s.dev.mu.Unlock()
			if !still {
				return
			}
			if said := tryPort(r.port()); said != portUnsure {
				s.noteDevUp(project, r, said == portAnswers)
				return
			}
		}
	}()
}

// noteDevUp notes whether r's port answers.
func (s *Server) noteDevUp(project string, r devRun, up bool) {
	s.dev.mu.Lock()
	delete(s.dev.slow, r.Tab)
	now := s.dev.saved.Runs[project][r.key()]
	if now == nil || now.Tab != r.Tab || now.Ended || now.Up == up {
		s.dev.mu.Unlock()
		return
	}
	now.Up = up
	write := s.dev.saveLocked()
	s.dev.mu.Unlock()
	write()
	s.resendTabs()
}

// inAnother is whether a's caller may be in another checkout than the one the
// shared server r runs from, for when git couldn't say.
func (r devRun) inAnother(a devAsk) bool {
	return !r.Entry.PerWorktree && r.Root != "" && checkoutOf(a.Cwd) != r.Root
}

// watchDev tries r's port until it answers, it ends or devLookFor is over.
func (s *Server) watchDev(project string, r devRun) {
	if r.port() == 0 || !s.begin() {
		return
	}
	s.dev.mu.Lock()
	s.dev.watching[r.Tab] = true
	s.dev.mu.Unlock()
	go func() {
		defer s.wg.Done()
		defer func() {
			s.dev.mu.Lock()
			delete(s.dev.watching, r.Tab)
			s.dev.mu.Unlock()
			s.resendTabs()
		}()
		tick, late := time.NewTicker(devLookEvery), time.NewTimer(devLookFor)
		defer tick.Stop()
		defer late.Stop()
		for s.devLive(r) && s.lookAtDev(project, r) != portAnswers {
			select {
			case <-s.done:
				return
			case <-late.C:
				return
			case <-tick.C:
			}
		}
	}()
}

// What a server's state is called to the window and to inout dev.
const (
	devOff      = "off"      // it isn't running, and nothing went wrong
	devStarting = "starting" // its port doesn't answer yet
	devUp       = "up"
	devSilent   = "silent"  // it runs and its port doesn't answer
	devStopped  = "stopped" // it ended by itself
)

func (s *Server) devState(project, key string) (string, devRun) {
	r, ok := s.dev.run(project, key)
	switch {
	case !ok || r.Ended && r.Stopped:
		return devOff, r
	case !s.devLive(r):
		r.How = cmp.Or(r.How, "it ended while InOut wasn't running")
		return devStopped, r
	case s.tabs.isReturning(r.Tab):
		return devStarting, r // it may have ended while InOut wasn't running
	case r.Up || r.port() == 0:
		return devUp, r
	}
	s.dev.mu.Lock()
	defer s.dev.mu.Unlock()
	if s.dev.watching[r.Tab] {
		return devStarting, r
	}
	return devSilent, r
}

// serverInfos is project's servers for the window, from memory.
func (s *Server) serverInfos(project string) []protocol.ServerInfo {
	s.dev.mu.Lock()
	list := s.dev.lists[project]
	s.dev.mu.Unlock()
	var out []protocol.ServerInfo
	for _, d := range s.shownDev(project, list) {
		state, r := s.devState(project, d.key)
		info := protocol.ServerInfo{Name: d.entry.Name, Key: d.key, State: state, Port: d.entry.Port, PerWorktree: d.entry.PerWorktree}
		switch state {
		case devStopped:
			info.Why, info.Port = r.How, r.port()
		case devUp, devStarting, devSilent:
			info.Tab, info.Port, info.Commit, info.By = r.Tab, r.port(), r.Commit, r.By
			info.Where = cmp.Or(r.Branch, filepath.Base(r.Dir))
		}
		out = append(out, info)
	}
	return out
}

// devNote is what a session starting in r's project is told of its servers: ""
// with none the user has agreed to, or on low.
func (s *Server) devNote(r store.TabRecord) string {
	if r.ProjectID == "" {
		return ""
	}
	list, err := s.devServers(r.ProjectID)
	if err != nil {
		return ""
	}
	var names []string
	for _, e := range list {
		if s.dev.agreed(r.ProjectID, e) {
			names = append(names, e.Name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	said := names[0]
	for i, name := range names[1:] {
		if len(said)+len(name) > devNamesLength {
			said += fmt.Sprintf(" and %d more", len(names)-1-i)
			break
		}
		said += ", " + name
	}
	return s.spend.Text(spend.DevServers, "This project's dev servers: "+said+
		". Don't start your own copy: `inout dev start <name>` gives you the one that's running, or starts it.", "")
}

// devArgs is what the dev calls are sent, as inout dev has it.
type devArgs struct {
	Name  string            `json:"name,omitempty"`
	Cwd   string            `json:"cwd,omitempty"`
	Entry *devservers.Entry `json:"entry,omitempty"` // for dev-add
	Root  string            `json:"root,omitempty"`  // for dev-copy: the checkout whose server it is
}

// devReply is what they answer.
type devReply struct {
	State string `json:"state,omitempty"`
	Text  string `json:"text"`
	// unsure is that its port didn't say in time whether it answers.
	unsure bool
}

// devAsk is one dev call: who makes it, about which project.
type devAsk struct {
	devArgs
	op, project string
	from        string           // the tab the call came from, which a yes goes by
	caller      string           // the session's: that tab, or the one it's a float of
	by          string           // its name
	agent       string           // the tab of the agent whose doing it is, "" for the user
	user        bool             // the user typed it themselves, in a shell of theirs
	entry       devservers.Entry // Name's on the list, but for dev-add
	key         string           // what the server's run is kept by
	tree        string           // for a server with one for each worktree: the checkout whose it is
	away        bool             // the caller isn't in one, so tree is the project's own
	window      bool             // from its row in the window, where one key does it
	said        *devSeen         // what the user has said yes to there
	unsure      bool             // its server's port didn't say in time whether it answers
	noTree      bool             // there's none at all, as the project's repo isn't one any more
}

func (s *Server) registerDev() {
	s.registerDevCopies()
	for op, do := range map[string]func(devAsk) (devReply, error){
		"dev-list": s.listDev, "dev-get": s.getDev, "dev-start": s.startDev, "dev-restart": s.restartDev,
		"dev-stop": s.stopDev, "dev-add": s.addDev, "dev-remove": s.removeDev,
	} {
		s.callsBy[op] = func(caller string, pid int, raw json.RawMessage) (any, error) {
			a, err := s.devAsk(op, caller, pid, raw)
			if err != nil {
				return nil, err
			}
			reply, err := do(a)
			if err != nil {
				return nil, err
			}
			return reply, nil
		}
	}
}

func (s *Server) devAsk(op, caller string, pid int, raw json.RawMessage) (devAsk, error) {
	a := devAsk{op: op, from: caller}
	if err := json.Unmarshal(raw, &a.devArgs); err != nil {
		return a, err
	}
	r, err := s.callerRecord(op, caller)
	if err != nil {
		return a, err
	}
	a.agent = s.whoseDoing(caller, pid)
	a.user = s.usersOwn(pid, caller, nil) && s.cantKnow(pid) == nil // looked at after, as it may go meanwhile
	if of := s.tabs.Get(r.FloatOf); r.FloatOf != "" && of != nil {
		r = of.Record
	}
	a.caller, a.by, a.project = r.ID, tabTitle(r), r.ProjectID
	if a.user {
		a.by = "the user"
	}
	if a.project == "" {
		return a, errors.New("this tab isn't in a project, and dev servers are a project's")
	}
	list, err := s.devServers(a.project)
	s.adoptDev(a.project, list)
	s.forgetDeadLost(a.project)
	if op == "dev-list" {
		return a, nil // which says it itself
	}
	a.key = a.Name
	if op != "dev-add" {
		e, on := devservers.Find(list, a.Name)
		if !on {
			e.Name = a.Name
			for _, r := range s.dev.runsOf(a.project, a.Name) {
				if s.devLive(r) {
					e = r.Entry // off the list, and it runs
				}
			}
		}
		if e.PerWorktree || slices.ContainsFunc(s.dev.runsOf(a.project, a.Name), func(r devRun) bool { return r.Entry.PerWorktree && s.devLive(r) }) {
			known := true
			if a.tree = cmp.Or(a.Root, s.devLeftIn(a)); a.tree == "" {
				a.tree, a.away, known = s.devTree(a)
				a.noTree = known && a.tree == ""
			}
			switch {
			case !known:
				return a, errSlowGit
			case a.away && e.PerWorktree && (op == "dev-stop" || op == "dev-restart"):
				return a, fmt.Errorf("each worktree has its own %s, and this folder isn't in one of the project's: run this from the worktree it's for", a.Name)
			}
		}
		a.key = s.devKeyFor(a, e)
	}
	switch r, had := s.dev.run(a.project, a.key); {
	case (op == "dev-get" || op == "dev-stop" || op == "dev-copy") && had && s.devLive(r):
		if e, on := devservers.Find(list, a.Name); on {
			a.entry = e
		} else {
			a.entry = r.Entry // it runs, whatever has become of the list
		}
		return a, nil
	case err != nil:
		return a, err
	}
	switch op {
	case "dev-add":
		if a.Entry == nil {
			return a, errors.New("dev-add needs a server")
		}
		if err := a.Entry.CheckNew(); err != nil {
			return a, err
		}
		a.entry, a.Name = *a.Entry, a.Entry.Name
	default:
		var ok bool
		if a.entry, ok = devservers.Find(list, a.Name); !ok {
			var names []string
			for _, e := range list {
				names = append(names, e.Name)
			}
			if len(names) == 0 {
				return a, fmt.Errorf("the project has no dev servers yet: %s", devAddHint)
			}
			return a, fmt.Errorf("the project has no dev server %q. It has: %s", claude.OneLine(a.Name), strings.Join(names, ", "))
		}
	}
	return a, nil
}

// devKeyFor is what the run of e that's a's is kept by: the one its checkout
// has, or the one all share. A server that was started before e was changed from
// one kind to the other is still the one to find while it runs.
func (s *Server) devKeyFor(a devAsk, e devservers.Entry) string {
	own := e.Name
	if e.PerWorktree {
		own = worktreeKey(e.Name, a.tree)
	}
	if r, ok := s.dev.run(a.project, own); ok && s.devLive(r) {
		return own
	}
	other := ""
	for _, r := range s.dev.runsOf(a.project, e.Name) {
		if s.devLive(r) && (r.Root == a.tree || !e.PerWorktree && other == "") {
			other = r.key()
		}
	}
	return cmp.Or(other, own)
}

// devTree is the checkout a's caller is in, else the project's repo's, which
// away says. known is false when git couldn't say.
func (s *Server) devTree(a devAsk) (root string, away, known bool) {
	if root, known = s.devRoot(a); root != "" || !known {
		return root, false, known
	}
	return itsCheckout(s.devRepo(a.project)), true, true
}

// devLeftIn is where a's server runs when a's caller is in there and it isn't a
// checkout any more. The one that git finds from there is another's.
func (s *Server) devLeftIn(a devAsk) string {
	cwd, err := holder.RealPath(a.Cwd)
	if err != nil {
		return ""
	}
	for _, r := range s.dev.runsOf(a.project, a.Name) {
		in, err := filepath.Rel(r.Root, cwd)
		if err == nil && filepath.IsLocal(in) && r.Entry.PerWorktree && s.devLive(r) && itsCheckout(r.Root) == "" {
			return r.Root
		}
	}
	return ""
}

// itsCheckout is repo as checkoutOf has it, "" when it isn't one any more, and
// not one it's inside.
func itsCheckout(repo string) string {
	if root := checkoutOf(repo); root != "" && sameDir(root, repo) {
		return root
	}
	return ""
}

// devTurn is turn for a's server, whose key may have changed while it waited.
func (s *Server) devTurn(a *devAsk) (done func()) {
	done = s.dev.turn(a.project, a.Name)
	a.key = s.devKeyFor(*a, a.entry)
	return done
}

var errSlowGit = errors.New("git was too slow to say which checkout this is, so nothing was changed: try again")

const devAddHint = `"inout dev add web --port 5173 -- npm run dev" puts one on its list, once the user has said yes`

// devYes is a refusal that the user's yes takes away, nil when they have said
// it to just what seen has.
func (s *Server) devYes(a devAsk, seen devSeen, why string) error {
	about, yes := s.saidYesTo(a.op, a.from)
	if a.said != nil {
		about, yes = *a.said, true
	}
	if !yes {
		return needsYes{error: errors.New(why)}
	}
	if shown, ok := about.(devSeen); !ok || !reflect.DeepEqual(shown, seen) {
		return errChangedMeanwhile
	}
	return nil
}

// devSees is what a's call would do as things are now, and the checkout it
// would run from.
func (s *Server) devSees(a devAsk) (seen devSeen, root string, err error) {
	seen.entry = a.entry
	if r, ok := s.dev.run(a.project, a.key); ok && (a.op == "dev-stop" || a.op == "dev-restart") && s.devLive(r) {
		seen.tab, seen.using = r.Tab, s.devOthers(r, a.caller, a.user)
		if s.tabs.isHeldAside(r.Tab) {
			if seen.lost, err = lostProgram(r); errors.Is(err, errCantTell) {
				return seen, "", fmt.Errorf("InOut can't reach %s's tab, and %w, so nothing was stopped. Try again in a moment", a.Name, err)
			} else if err != nil {
				return seen, "", fmt.Errorf("InOut can't reach %s's tab, and %w, so nothing was stopped. It tries again when InOut restarts", a.Name, err)
			}
		}
	}
	if a.op == "dev-stop" {
		return seen, "", nil
	}
	root, seen.dir, err = s.devPlace(a)
	if a.op == "dev-add" && errors.Is(err, errNoDevFolder) {
		err = nil // the user is asked about its folder once it's started
	}
	return seen, root, err
}

// devMayRun is nil when the user has said yes to seen's command in its folder,
// whoever typed the call, and keeps that. Else it's the refusal their yes takes
// away.
func (s *Server) devMayRun(a devAsk, seen devSeen) error {
	if s.dev.agreedIn(a.project, seen.entry, seen.dir) {
		return nil
	}
	if err := s.devYes(a, seen, "the user hasn't agreed to it, as it is on the list now and in that folder"); err != nil {
		return err
	}
	s.dev.change(func(d *devSaved) { agreeTo(d, a.project, seen) })
	return nil
}

// theUser is them among the names of those using a server, and lostUsers is for
// one that others may use.
const (
	theUser   = "the user"
	lostUsers = "maybe others, as InOut lost track of who does"
)

// devOthers is the names of those using r besides the session in tab but, or
// the user when user.
func (s *Server) devOthers(r devRun, but string, user bool) []string {
	var out []string
	if r.User && !user {
		out = append(out, theUser)
	}
	if r.Lost {
		out = append(out, lostUsers)
	}
	seen := map[string]bool{but: true}
	for _, id := range r.Users {
		id = s.tabs.record.Now(id) // it may have closed and been reopened
		if seen[id] {
			continue
		}
		seen[id] = true
		// One still to be brought back after a restart uses it too.
		if r, ok := s.tabs.listedRecord(id); ok {
			out = append(out, tabTitle(r))
		} else if !s.tabs.ended(id) {
			out = append(out, "a session that isn't back yet")
		}
	}
	return out
}

// usingWords is using in a question.
func usingWords(using []string) string {
	using = slices.Clone(using)
	if len(using) > 0 && using[0] == theUser {
		using[0] = "you"
	}
	return "Using it now: " + strings.Join(using, ", ") + "."
}

// devTabUsers is who uses the dev server that tab r runs, besides the session
// in tab but.
func (s *Server) devTabUsers(r store.TabRecord, but string) []string {
	project, key, ok := strings.Cut(r.Server, "/")
	if !ok {
		return nil
	}
	if !s.dev.knows(r.ID) {
		list, _ := s.devServers(project)
		s.adoptDev(project, list)
	}
	if run, ok := s.dev.run(project, key); ok && run.Tab == r.ID {
		return s.devOthers(run, but, false)
	}
	return []string{lostUsers}
}

// devUsedOutside is who uses the dev servers whose tabs are in project besides
// its own sessions, which close with it, and the one in tab but: sessions in
// other projects, and the user when user. all is every tab's record.
func (s *Server) devUsedOutside(all []store.TabRecord, project, but string, user bool) []string {
	var out []string
	for _, r := range all {
		of, name, ok := strings.Cut(r.Server, "/")
		if !ok || r.ProjectID != project || r.Closing || s.tabs.isHeldAside(r.ID) { // which archiving leaves
			continue
		}
		run, ok := s.dev.run(of, name)
		if !ok || run.Tab != r.ID {
			if user { // for a window it would come and go as one starts
				out = append(out, lostUsers)
			}
			continue
		}
		if !s.devLive(run) {
			continue
		}
		run.User = run.User && user
		run.Users = slices.DeleteFunc(run.Users, func(id string) bool {
			id = s.tabs.record.Now(id)
			return slices.ContainsFunc(all, func(u store.TabRecord) bool { return u.ID == id && s.devProject(u) == project })
		})
		out = append(out, s.devOthers(run, but, false)...)
	}
	// Always in one order, as a yes is to these words. The user first, as
	// usingWords has them.
	slices.SortFunc(out, func(a, b string) int {
		if (a == theUser) != (b == theUser) {
			return map[bool]int{true: -1, false: 1}[a == theUser]
		}
		return strings.Compare(a, b)
	})
	return slices.Compact(out)
}

func (s *Server) listDev(a devAsk) (devReply, error) {
	on, err := s.devServers(a.project)
	s.forgetGoneTrees(a.project)
	list := s.shownDev(a.project, on)
	tree, _, known := s.devTree(a)
	a.noTree = known && tree == ""
	for _, e := range on { // the caller's own too, when it isn't there
		own := worktreeKey(e.Name, tree)
		if e.PerWorktree && tree != "" && !slices.ContainsFunc(list, func(d devShown) bool { return d.entry.Name == e.Name && (d.key == own || d.key == e.Name) }) {
			list = append(list, devShown{own, e})
		}
	}
	if err != nil && len(list) == 0 {
		return devReply{}, err
	}
	if len(list) == 0 {
		return devReply{Text: "The project has no dev servers yet: " + devAddHint + "."}, nil
	}
	var out []string
	for _, d := range list {
		e := d.entry
		a.Name, a.entry, a.key = e.Name, e, d.key
		got, failed := s.getDev(a)
		if failed != nil {
			return devReply{}, failed
		}
		if _, listed := devservers.Find(on, e.Name); !listed && err == nil {
			got.Text += "\nIt isn't on the list any more."
		}
		out = append(out, got.Text)
	}
	if err != nil {
		out = append(out, "The list can't be read: "+err.Error())
	}
	return devReply{Text: strings.Join(out, "\n\n")}, nil
}

// getDev is how a's server is now, having looked.
func (s *Server) getDev(a devAsk) (devReply, error) {
	if r, ok := s.dev.run(a.project, a.key); ok && s.devLive(r) {
		a.unsure = s.lookAtDev(a.project, r) == portUnsure
	}
	state, r := s.devState(a.project, a.key)
	return devReply{State: state, Text: s.devText(a, state, r), unsure: a.unsure}, nil
}

// devText is how a's server is, in words.
func (s *Server) devText(a devAsk, state string, r devRun) string {
	home, _ := os.UserHomeDir()
	short := func(dir string) string { return tildePath(dir, home) }
	switch state {
	case devOff:
		if a.entry.PerWorktree && a.noTree {
			return a.Name + " isn't running, and the project's repo isn't a checkout any more, so it has nowhere to run."
		}
		if a.entry.PerWorktree {
			return fmt.Sprintf("%s isn't running for your checkout. Each worktree has its own, and \"inout dev start %s\" starts yours: %s", a.Name, a.Name, devservers.Quote(a.entry.Command))
		}
		return fmt.Sprintf("%s isn't running. \"inout dev start %s\" starts it: %s", a.Name, a.Name, devservers.Quote(a.entry.Command))
	case devStopped:
		text := fmt.Sprintf("%s has stopped: %s. It ran from %s.", a.Name, r.How, short(r.Dir))
		if r.Last != "" {
			text += "\nThe last it wrote:\n" + r.Last
		}
		return text
	}
	if s.tabs.isReturning(r.Tab) {
		return a.Name + " was running before InOut restarted, and InOut is still bringing it back."
	}
	var b strings.Builder
	at := r.address()
	switch {
	case a.unsure && state == devUp:
		fmt.Fprintf(&b, "%s was up at %s when last tried, but InOut couldn't tell just now whether it still answers, as trying it didn't finish.", a.Name, at)
	case state == devUp && at != "":
		fmt.Fprintf(&b, "%s is up at %s.", a.Name, at)
	case state == devUp:
		fmt.Fprintf(&b, "%s is running.", a.Name)
	case state == devStarting:
		fmt.Fprintf(&b, "%s is starting, and will be at %s.", a.Name, at)
	case a.unsure:
		fmt.Fprintf(&b, "%s is running, but InOut couldn't tell whether it answers at port %d, as trying it didn't finish.", a.Name, r.port())
	default:
		fmt.Fprintf(&b, "%s is running, but nothing answers at port %d.", a.Name, r.port())
		if r.Port != 0 && !r.Entry.SaysPort() {
			fmt.Fprintf(&b, " If its program doesn't read PORT, put %s where its command says the port: inout dev add %s again.", devservers.PortMark, a.Name)
		}
	}
	fmt.Fprintf(&b, " Its output is in tab %s.\nIt runs from %s", cmp.Or(s.numberOf(r.Tab), r.Tab), short(r.Dir))
	if r.Branch != "" {
		fmt.Fprintf(&b, " (branch %s)", r.Branch)
	}
	if r.Commit != "" {
		fmt.Fprintf(&b, ", started at commit %s", r.Commit)
	}
	fmt.Fprintf(&b, " by %s, %s.", r.By, s.clockText(r.At))
	if s.tabs.isHeldAside(r.Tab) {
		b.WriteString("\nInOut can't reach its tab, so to stop or restart it InOut has to end its program itself.")
	}
	now := ""
	if state != devStarting { // inout dev start asks again and again until it's up
		now = devCommit(r.Root)
	}
	if now != "" && r.Commit != "" && (now != r.Commit || branchOf(r.Root) != r.Branch) {
		fmt.Fprintf(&b, " That folder is now at %s (%s).", now, branchOf(r.Root))
	}
	if !r.Entry.Same(a.entry) {
		b.WriteString("\nIts entry on the list has changed since it started.")
	}
	others := s.devOthers(r, a.caller, a.user)
	if root, known := s.devRoot(a); !known && r.inAnother(a) {
		b.WriteString("\nInOut couldn't tell which checkout you're in, as git was too slow, so your changes may not be in it.")
	} else if root != "" && r.Root != "" && root != r.Root && a.entry.PerWorktree {
		fmt.Fprintf(&b, "\nThat's another worktree's. \"inout dev start %s\" gives you your own.", a.Name)
	} else if a.away && r.Root == a.tree {
		b.WriteString("\nThis folder isn't in one of the project's worktrees, so that's its main checkout's.")
	} else if root != "" && r.Root != "" && root != r.Root {
		fmt.Fprintf(&b, "\nThat isn't your checkout, which is %s (%s), so your changes aren't in it. \"inout dev restart %s\" runs it from yours.", short(root), branchOf(root), a.Name)
		_, dir, err := s.devPlace(a)
		switch {
		case len(others) > 0:
			b.WriteString(" The user would be asked first, as others are using it.")
		case err == nil && !s.dev.agreedIn(a.project, a.entry, dir):
			b.WriteString(" The user would be asked first, as it hasn't run there.")
		}
	}
	if len(others) > 0 {
		fmt.Fprintf(&b, "\nAlso using it: %s.", strings.Join(others, ", "))
	}
	return b.String()
}

func devCommit(root string) string {
	if root == "" {
		return ""
	}
	out, err := gitSays(context.Background(), root, "rev-parse", "--short=7", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// devRoot is the checkout a's caller is in, when it's one of the project's
// repo, or of any while the project has none. Else it's "". known is false when
// git couldn't say.
func (s *Server) devRoot(a devAsk) (root string, known bool) {
	return s.devRootIn(a, s.devRepo(a.project))
}

// devRootIn is devRoot with repo the project's, for one who needs that too: the
// project may have it from a tab that's closing, so asked again it can differ.
func (s *Server) devRootIn(a devAsk, repo string) (root string, known bool) {
	for root = checkoutOf(a.Cwd); root != "" && repo != ""; root = checkoutOf(filepath.Dir(root)) {
		main, answered := s.tabs.roots.of(root)
		if !answered {
			return "", false
		}
		if sameDir(main, repo) {
			break
		}
		if filepath.Dir(root) == root { // else another repo inside one of its checkouts
			return "", true
		}
	}
	return root, true
}

func (s *Server) devRepo(project string) string {
	p, err := s.project(project)
	if err != nil {
		return ""
	}
	return repoOfProject(p, s.tabs.List())
}

func sameDir(a, b string) bool {
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

// checkoutOf is the root of the checkout dir is in, a worktree's own for a
// worktree, or "". It's the path on the disk, so one checkout has one.
func checkoutOf(dir string) string {
	if !filepath.IsAbs(dir) {
		return ""
	}
	if real, err := holder.RealPath(dir); err == nil {
		dir = real
	} else if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return ""
		}
		dir = up
	}
}

// startDev gives a's server: the one that's running, else one it starts.
func (s *Server) startDev(a devAsk) (devReply, error) {
	defer s.devTurn(&a)()
	r, had := s.dev.run(a.project, a.key)
	if had && s.devLive(r) && s.tabs.closingDown(r.Tab) {
		if err := s.waitDevGone(a.Name, r.Tab); err != nil {
			return devReply{}, err
		}
	} else if had && s.devLive(r) {
		s.useDev(a)
		got, err := s.getDev(a)
		if !s.tabs.isReturning(r.Tab) {
			got.Text += "\nIt was running already, so nothing was started."
		}
		return got, err
	}
	seen, root, err := s.devSees(a)
	if err != nil {
		return devReply{}, err
	}
	if err := s.devMayRun(a, seen); err != nil {
		return devReply{}, err
	}
	return s.launchDev(a, seen, root, stillUsed(r))
}

// stillUsed is r for its users, who still use a server that ended by itself,
// or that a restart stopped and couldn't start, and don't one that was stopped.
func stillUsed(r devRun) devRun {
	if r.Stopped && !r.Again {
		return devRun{}
	}
	return r
}

// restartDev stops a's server and starts it from a's checkout.
func (s *Server) restartDev(a devAsk) (devReply, error) {
	defer s.devTurn(&a)()
	r, had := s.dev.run(a.project, a.key)
	live := had && s.devLive(r)
	seen, root, err := s.devSees(a)
	if err != nil {
		return devReply{}, err // before anything is stopped
	}
	if err := s.devMayClose(a, seen); err != nil {
		return devReply{}, err
	}
	if err := s.devMayRun(a, seen); err != nil {
		return devReply{}, err
	}
	if !live {
		return s.launchDev(a, seen, root, stillUsed(r))
	}
	if !a.entry.PerWorktree && a.entry.Port != r.port() {
		if err := s.devPortTaken(a); err != nil {
			return devReply{}, fmt.Errorf("nothing was stopped: %w", err)
		}
	}
	if err := s.endDev(a, r, seen.lost, true); err != nil {
		return devReply{}, err
	}
	got, err := s.launchDev(a, seen, root, r) // they still use it, wherever it runs from
	if err != nil {
		return got, fmt.Errorf("%s was stopped, and hasn't started again: %w", a.Name, err)
	}
	return got, nil
}

// devMayClose is nil when seen's server is nobody else's to lose, or the user
// has said yes to it. One who types the call may not know who uses it. One key
// in the window stops it, so that's always asked about, and so is an agent
// having a program ended whose tab InOut can't reach.
func (s *Server) devMayClose(a devAsk, seen devSeen) error {
	switch {
	case len(seen.using) > 0:
		return s.devYes(a, seen, "others are using it")
	case a.window && a.op == "dev-stop":
		return s.devYes(a, seen, "it's asked first")
	case !a.user && seen.lost != 0:
		return s.devYes(a, seen, "its tab can't be reached")
	}
	return nil
}

func (s *Server) stopDev(a devAsk) (devReply, error) {
	defer s.devTurn(&a)()
	r, had := s.dev.run(a.project, a.key)
	if !had || !s.devLive(r) {
		return devReply{State: devOff, Text: a.Name + " isn't running."}, nil
	}
	seen, _, err := s.devSees(a)
	if err != nil {
		return devReply{}, err
	}
	if err := s.devMayClose(a, seen); err != nil {
		return devReply{}, err
	}
	if err := s.endDev(a, r, seen.lost, false); err != nil {
		return devReply{}, err
	}
	text := a.Name + " has stopped."
	if port := r.port(); port != 0 {
		switch s.devTaken(port) {
		case portAnswers:
			text = fmt.Sprintf("%s's program has ended, but something still answers on port %d%s. It may be one it started.", a.Name, port, portHolder(port))
		case portUnsure:
			text = fmt.Sprintf("%s has stopped. InOut couldn't tell whether something it started still answers on port %d, as trying it didn't finish.", a.Name, port)
		}
	}
	return devReply{State: devOff, Text: text}, nil
}

// endDev closes r's tab and waits for its program to end. The tab must say
// itself that it runs a's server, as what's kept of runs is a file. again is
// that it's to be started again. lost is its program when its tab was found out of
// reach.
func (s *Server) endDev(a devAsk, r devRun, lost int, again bool) error {
	tab, ok := s.tabs.listedRecord(r.Tab)
	if lost != 0 {
		tab, ok = s.tabs.heldAsideRecord(r.Tab)
	}
	if !ok || tab.Server != devKey(a.project, a.key) {
		return fmt.Errorf("the tab noted for %s isn't its own, so nothing was closed", a.Name)
	}
	s.dev.change(func(d *devSaved) {
		if now := d.Runs[a.project][a.key]; now != nil && now.Tab == r.Tab {
			now.Again = again
		}
	})
	why := "inout " + strings.Replace(a.op, "-", " ", 1) + ", by " + a.by
	if a.window {
		why = "its row in the sessions list"
	}
	if lost != 0 {
		return s.endLost(a, r, why)
	}
	s.tabs.CloseFor(r.Tab, why)
	return s.waitDevGone(a.Name, r.Tab)
}

func (s *Server) waitDevGone(name, tab string) error {
	for late := time.Now().Add(devStopWait); !s.tabs.ended(tab); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(late) {
			return fmt.Errorf("%s hasn't stopped yet, so nothing was started: try again in a moment", name)
		}
	}
	return nil
}

// useDev notes that a's session, or the user, uses its server.
func (s *Server) useDev(a devAsk) {
	// Most asks are from a session that's noted already, and a write takes
	// longer than all the rest.
	r, ok := s.dev.run(a.project, a.key)
	if !ok || a.user && r.User || !a.user && slices.Contains(r.Users, a.caller) {
		return
	}
	s.dev.change(func(d *devSaved) {
		if r := d.Runs[a.project][a.key]; r != nil {
			r.usedBy(a)
		}
	})
}

func (r *devRun) usedBy(a devAsk) {
	if a.user {
		r.User = true
	} else if !slices.Contains(r.Users, a.caller) {
		r.Users = append(r.Users, a.caller)
	}
}

// errNoDevFolder is a server with no folder it can run in.
var errNoDevFolder = errors.New("no folder to run in")

func errServerFolder(dir string) error {
	return fmt.Errorf("its folder %s has gone or is another one now, so nothing was started", devservers.Quote([]string{dir}))
}

// isRealFolder is whether dir is a folder, and the one its path says: no part
// of it is a link.
func isRealFolder(dir string) bool {
	real, err := holder.RealPath(dir)
	return err == nil && real == dir
}

// devPlace is the checkout a's server runs from, and its real folder: the
// caller's checkout, else the project's repo.
func (s *Server) devPlace(a devAsk) (root, dir string, err error) {
	root, known, repo := a.tree, true, s.devRepo(a.project)
	if root == "" {
		root, known = s.devRootIn(a, repo)
	}
	if !known && !filepath.IsAbs(a.entry.Folder) {
		return "", "", errSlowGit
	}
	if root = cmp.Or(root, repo); a.entry.PerWorktree {
		root = itsCheckout(root)
	}
	dir = a.entry.Dir(root)
	if dir == "" && a.window {
		return "", "", fmt.Errorf("%s has %w, as the project has no repo InOut can find: ask a session to start it from where its code is", a.Name, errNoDevFolder)
	}
	if dir == "" && a.entry.PerWorktree {
		return "", "", fmt.Errorf("%s has %w: run this from one of the project's checkouts", a.Name, errNoDevFolder)
	}
	if dir == "" {
		return "", "", fmt.Errorf("%s has %w: run this from a checkout, or give it a full path with --folder", a.Name, errNoDevFolder)
	}
	real, err := holder.RealPath(dir)
	if err != nil {
		return "", "", fmt.Errorf("%s has %w: there's no folder %s", a.Name, errNoDevFolder, devservers.Quote([]string{dir}))
	}
	if filepath.IsAbs(a.entry.Folder) {
		root = checkoutOf(real)
	}
	return root, real, nil
}

// devPortTaken is why a's server can't have its port, nil when it can.
func (s *Server) devPortTaken(a devAsk) error {
	port := a.entry.Port
	if port == 0 {
		return nil
	}
	s.dev.mu.Lock()
	given := s.dev.ports[port]
	s.dev.mu.Unlock()
	// One that's starting doesn't answer yet, and one given its port has it
	// from then on. Any other that's silent may not use the port it's listed with.
	given = given || slices.ContainsFunc(s.dev.runsWhere(func(_ string, r *devRun) bool {
		return r.Port == port || r.port() == port && s.dev.watching[r.Tab]
	}), s.devLive)
	said := portAnswers
	if !given {
		said = s.devTaken(port)
	}
	if said == portFree {
		return nil
	}
	if of := s.devOnPort(port); of != "" {
		return fmt.Errorf("%s has port %d, so %s wasn't started", of, port, a.Name)
	}
	holder := portHolder(port)
	if said == portUnsure && holder == "" {
		return fmt.Errorf("InOut couldn't tell whether port %d is free, as trying it didn't finish, so %s wasn't started: try again in a moment. If it goes on, a firewall may be holding up connections to this computer's own addresses, 127.0.0.1 and ::1", port, a.Name)
	}
	does := map[bool]string{true: "has", false: "answers on"}[said == portUnsure]
	return fmt.Errorf("something else already %s port %d%s, so %s wasn't started. Use that one if it runs the code you need, or ask whoever started it to stop it",
		does, port, holder, a.Name)
}

// devPortKnown is whether a server that runs has port, or another than a's is
// listed with it.
func (s *Server) devPortKnown(a devAsk, port int) bool {
	s.dev.mu.Lock()
	for project, list := range s.dev.lists {
		if slices.ContainsFunc(list, func(e devservers.Entry) bool { return e.Port == port && (project != a.project || e.Name != a.Name) }) {
			s.dev.mu.Unlock()
			return true
		}
	}
	s.dev.mu.Unlock()
	return slices.ContainsFunc(s.dev.runsWhere(func(_ string, r *devRun) bool { return r.port() == port }), s.devLive)
}

// devGivePort is the port a's server is to run on, in the checkout root: its
// own, or for an entry with PerWorktree the first that's free of those it may
// have, the one it had last coming first. One is passed over when anything
// answers there or that can't be told, and when another server has it or is
// listed with it. done lets go of it, once its run is noted.
func (s *Server) devGivePort(a devAsk, root string) (port int, done func(), err error) {
	if !a.entry.PerWorktree {
		return 0, func() {}, s.devPortTaken(a)
	}
	var try []int
	if last, ok := s.dev.run(a.project, worktreeKey(a.Name, root)); ok && a.entry.InRange(last.port()) {
		try = append(try, last.port())
	}
	for i := range devservers.Ports {
		try = append(try, a.entry.Port+i)
	}
	unsure := false
	for i, port := range try {
		s.dev.mu.Lock()
		free := !s.dev.ports[port]
		if free {
			s.dev.ports[port] = true
		}
		s.dev.mu.Unlock()
		if !free {
			continue
		}
		done := func() {
			s.dev.mu.Lock()
			delete(s.dev.ports, port)
			s.dev.mu.Unlock()
		}
		// Whose it is is looked at once it's kept for a, as a start that has let
		// go of it has noted its run by then. The one a had may take a moment to
		// be let go of.
		first := i == 0 && len(try) > devservers.Ports
		if !s.devPortKnown(a, port) {
			look := tryPort
			if first {
				look = s.devTaken
			}
			said := look(port)
			if said == portFree {
				return port, done, nil
			}
			unsure = unsure || said == portUnsure
		}
		done()
	}
	if unsure {
		return 0, func() {}, fmt.Errorf("InOut couldn't find a free port from %d to %d, as trying some of them didn't finish, so %s wasn't started: try again in a moment",
			a.entry.Port, a.entry.Port+devservers.Ports-1, a.Name)
	}
	return 0, func() {}, fmt.Errorf("all %d ports it may have are taken, %d to %d, so %s wasn't started: stop another worktree's, or add it again with another --port",
		devservers.Ports, a.entry.Port, a.entry.Port+devservers.Ports-1, a.Name)
}

// launchDev starts a's server in seen's folder, which devMayRun has let through,
// for those that used was as well as a's session. Its turn must be held, and none running.
func (s *Server) launchDev(a devAsk, seen devSeen, root string, was devRun) (devReply, error) {
	port, done, err := s.devGivePort(a, root)
	if err != nil {
		return devReply{}, err
	}
	defer done()
	run := devRun{Entry: seen.entry, Port: port, Root: root, Dir: seen.dir, Branch: branchOf(root), Commit: devCommit(root), By: a.by, At: time.Now().Unix(), Users: slices.Clone(was.Users), User: was.User, Lost: was.Lost}
	run.usedBy(a)
	a.key = run.key()
	name := a.Name
	if run.Entry.PerWorktree {
		name += " " + cmp.Or(run.Branch, filepath.Base(root))
	}
	tab, err := s.tabs.Open("", Opening{Kind: "command", Project: a.project, Group: devGroup, Server: devKey(a.project, a.key), Cwd: seen.dir,
		Name: name, Argv: devArgv(s.tabs.cfg().Shell, run.command()), PlacedBy: a.agent, ByUser: a.user})
	if err != nil {
		return devReply{}, fmt.Errorf("%s couldn't be started: %w", a.Name, err)
	}
	run.Tab, run.PID = tab.Record.ID, termPID(tab.Term)
	run.Began = startedAt(run.PID)
	s.dev.mu.Lock()
	if end, ok := s.dev.early[run.Tab]; ok { // it has ended already
		run.Ended, run.Stopped, run.How, run.Last = true, end.Stopped, end.How, end.Last
		delete(s.dev.early, run.Tab)
	} else if was := s.dev.saved.Runs[a.project][a.key]; was != nil && was.Tab == run.Tab && was.Ended {
		// Another call noted it first (adoptDev), and then it ended.
		run.Ended, run.Stopped, run.How, run.Last = true, was.Stopped, was.How, was.Last
	}
	if s.dev.saved.Runs[a.project] == nil {
		s.dev.saved.Runs[a.project] = map[string]*devRun{}
	}
	s.dev.saved.Runs[a.project][a.key] = &run
	write := s.dev.saveLocked()
	s.dev.mu.Unlock()
	write()
	s.watchDev(a.project, run)
	s.resendTabs()
	return s.getDev(a)
}

// devOnPort is the dev server InOut runs on port, in words, or "".
func (s *Server) devOnPort(port int) string {
	type found struct {
		project string
		run     devRun
	}
	var on []found
	s.dev.mu.Lock()
	for project, runs := range s.dev.saved.Runs {
		for _, r := range runs {
			if r.port() == port {
				on = append(on, found{project, *r})
			}
		}
	}
	s.dev.mu.Unlock()
	for _, f := range on {
		if s.devLive(f.run) {
			return fmt.Sprintf("%s's dev server %s", s.projectWords(f.project), f.run.Entry.Name)
		}
	}
	return ""
}

// devTaken is what port says, tried again for the moment one that has just been
// stopped may take to let go of it, or a busy computer to answer.
func (s *Server) devTaken(port int) portSaid {
	said := portUnsure
	for range 10 {
		if said = tryPort(port); said == portFree {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return said
}

// devArgv is command run by the user's shell as a login one with its rc file
// read, so it finds what they'd find. The shell becomes the command. The words
// go to it as arguments and never as text it reads, as each shell has its own
// quoting.
func devArgv(shell string, command []string) []string {
	name := filepath.Base(shell)
	if name == "fish" {
		return append([]string{shell, "-l", "-i", "-c", "exec $argv"}, command...)
	}
	if !slices.Contains([]string{"sh", "bash", "zsh", "dash", "ksh"}, name) {
		shell, name = "/bin/sh", "sh"
	}
	return append([]string{shell, "-l", "-i", "-c", `exec "$@"`, name}, command...)
}

// portHolder says which program has port, " (node, process 123, in ~/recipe)",
// or "" when that can't be told.
func portHolder(port int) string {
	has := lsof("-nP", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-Fpc")
	pid := has['p']
	if pid == "" {
		return ""
	}
	text := " (" + cmp.Or(has['c'], "a program") + ", process " + pid
	if n, err := strconv.Atoi(pid); err == nil {
		if dir := folderOf(n); dir != "" {
			home, _ := os.UserHomeDir()
			text += ", in " + claude.OneLine(tildePath(dir, home))
		}
	}
	return text + ")"
}

// folderOf is the folder process pid is in, "" when that can't be told. It asks
// the system, as lsof takes seconds on a busy computer, and a server that InOut
// can't reach is only stopped once this is known.
func folderOf(pid int) string {
	dir, err := holder.ProcessCwd(pid)
	if err != nil {
		return ""
	}
	return dir
}

// lsofWait is how long lsof gets, as the user waits for what it's asked for.
var lsofWait = 3 * time.Second

// lsof is what lsof prints for args, each field by its letter, the first of each.
func lsof(args ...string) map[byte]string {
	ctx, cancel := context.WithTimeout(context.Background(), lsofWait)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "lsof", args...).Output()
	has := map[byte]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if line != "" && has[line[0]] == "" {
			has[line[0]] = claude.OneLine(line[1:])
		}
	}
	return has
}

// agreeTo keeps the user's yes to seen. One to a changed entry starts its
// folders again.
func agreeTo(d *devSaved, project string, seen devSeen) {
	if d.Agreed[project] == nil {
		d.Agreed[project] = map[string]devAgreed{}
	}
	was := d.Agreed[project][seen.entry.Name]
	if !was.Entry.Same(seen.entry) {
		was = devAgreed{Entry: seen.entry}
	}
	if seen.dir != "" && !slices.Contains(was.Folders, seen.dir) {
		was.Folders = append(slices.Clone(was.Folders), seen.dir)
	}
	d.Agreed[project][seen.entry.Name] = was
}

// addDev puts a's server on the project's list, in place of any with its name.
func (s *Server) addDev(a devAsk) (devReply, error) {
	list, err := s.devServers(a.project)
	if err != nil {
		return devReply{}, err
	}
	was, on := devservers.Find(list, a.Name)
	if on && was.Same(a.entry) && s.dev.agreed(a.project, a.entry) {
		return devReply{Text: a.Name + " is on the list already, just so."}, nil
	}
	seen, _, err := s.devSees(a)
	if err != nil {
		return devReply{}, err
	}
	// Also from the user's own shell, where a Makefile or a hook may run this.
	if err := s.devYes(a, seen, "only the user can agree to a program InOut starts"); err != nil {
		return devReply{}, err
	}
	defer s.dev.turn(a.project, "")() // one change to the list at a time
	if list, err = s.devServers(a.project); err != nil {
		return devReply{}, err
	}
	if i := slices.IndexFunc(list, func(e devservers.Entry) bool { return e.Name == a.Name }); i >= 0 {
		list[i] = a.entry
	} else {
		list = append(list, a.entry)
	}
	if err := devservers.Write(devListFile(a.project), list); err != nil {
		return devReply{}, err
	}
	s.dev.change(func(d *devSaved) { agreeTo(d, a.project, seen) })
	if _, err := s.devServers(a.project); err != nil {
		return devReply{}, err
	}
	s.resendTabs()
	if a.entry.PerWorktree {
		text := fmt.Sprintf("%s is on the list. Each worktree has its own: \"inout dev start %s\" starts yours, on the first free port from %d.", a.Name, a.Name, a.entry.Port)
		if !a.entry.SaysPort() {
			text += fmt.Sprintf(" Its command has no %s, so its program has to read the variable PORT.", devservers.PortMark)
		}
		return devReply{Text: text}, nil
	}
	return devReply{Text: fmt.Sprintf("%s is on the list. \"inout dev start %s\" starts it.", a.Name, a.Name)}, nil
}

// removeDev takes a's server off the list.
func (s *Server) removeDev(a devAsk) (devReply, error) {
	defer s.devTurn(&a)()
	runs := s.dev.runsOf(a.project, a.Name)
	for _, r := range runs {
		if s.devLive(r) {
			in := ""
			if r.Entry.PerWorktree {
				in = " for " + devservers.Quote([]string{r.Root})
				if _, err := os.Stat(r.Root); os.IsNotExist(err) {
					return devReply{}, fmt.Errorf("%s is running%s, which has gone: close tab %s first, which stops it", a.Name, in, cmp.Or(s.numberOf(r.Tab), r.Tab))
				}
			}
			return devReply{}, fmt.Errorf("%s is running%s: stop it first, with \"inout dev stop %s\" there", a.Name, in, a.Name)
		}
	}
	defer s.dev.turn(a.project, "")()
	list, err := s.devServers(a.project)
	if err != nil {
		return devReply{}, err
	}
	list = slices.DeleteFunc(list, func(e devservers.Entry) bool { return e.Name == a.Name })
	if err := devservers.Write(devListFile(a.project), list); err != nil {
		return devReply{}, err
	}
	s.dev.change(func(d *devSaved) {
		delete(d.Agreed[a.project], a.Name)
		for _, r := range runs {
			delete(d.Runs[a.project], r.key())
		}
	})
	if _, err := s.devServers(a.project); err != nil {
		return devReply{}, err
	}
	s.resendTabs()
	return devReply{Text: a.Name + " is off the list."}, nil
}

// askAboutDev is the question for a dev call that needs the user's yes.
func askAboutDev(op string) func(*Server, store.TabRecord, int, json.RawMessage) (questionArgs, error) {
	return func(s *Server, r store.TabRecord, pid int, raw json.RawMessage) (q questionArgs, err error) {
		a, err := s.devAsk(op, r.ID, pid, raw)
		if err != nil {
			return q, err
		}
		return s.devQuestion(a)
	}
}

func (s *Server) devQuestion(a devAsk) (q questionArgs, err error) {
	op := a.op
	seen, _, err := s.devSees(a)
	if err != nil {
		return q, err
	}
	q.about = seen
	in := s.projectWords(a.project)
	run, _ := s.dev.run(a.project, a.key)
	var body []string
	if len(seen.using) > 0 {
		body = append(body, usingWords(seen.using))
	}
	// What runs is shown even when it's agreed by now, but for one that only
	// moves or is out of reach.
	agreed := s.dev.agreedIn(a.project, a.entry, seen.dir)
	runs := op != "dev-stop" && (len(seen.using) == 0 && seen.lost == 0 || !agreed)
	if op == "dev-restart" && seen.tab != "" && !runs {
		if run.Dir == seen.dir {
			body = append(body, fmt.Sprintf("It stops, then starts again from %s.", devservers.Quote([]string{run.Dir})))
		} else {
			body = append(body, fmt.Sprintf("It runs from %s, and would run from %s.", devservers.Quote([]string{run.Dir}), devservers.Quote([]string{seen.dir})))
		}
	}
	switch {
	case op == "dev-stop" && run.Port != 0:
		body = append(body, fmt.Sprintf("It's the one on port %d, which runs from %s.", run.Port, devservers.Quote([]string{run.Dir})))
	case op == "dev-stop" && a.window:
		body = append(body, fmt.Sprintf("It runs from %s.", devservers.Quote([]string{run.Dir})))
	}
	if seen.lost != 0 {
		body = append(body, fmt.Sprintf("InOut can't reach its tab, so it ends the program itself: process %d.", seen.lost))
	}
	if op == "dev-add" || runs {
		body = append(body, devWords(seen))
	}
	if (op == "dev-start" || op == "dev-restart") && !agreed { // why it's asked, before what runs
		why := "You haven't said yes to it as it is now: it's new or has changed."
		if s.dev.agreed(a.project, a.entry) {
			why = "You've said yes to it before, but not in this folder."
		}
		body = append([]string{why}, append(body, "After a yes you aren't asked again for this folder, unless it changes.")...)
	}
	q.Body = strings.Join(body, "\n\n")
	switch op {
	case "dev-stop":
		q.Title, q.Yes = fmt.Sprintf("Stop %s's dev server %s?", in, a.Name), "stop it"
	case "dev-restart":
		q.Title, q.Yes = fmt.Sprintf("Restart %s's dev server %s?", in, a.Name), "restart it"
		if seen.tab == "" {
			q.Title, q.Yes = fmt.Sprintf("Start %s's dev server %s?", in, a.Name), "start it"
		}
	case "dev-start":
		q.Title, q.Yes = fmt.Sprintf("Start %s's dev server %s?", in, a.Name), "start it"
	default:
		q.Title, q.Yes = fmt.Sprintf("Let InOut run a dev server, %s, for %s?", a.Name, in), "let it"
		q.Body += "\n\nAny session in the project can then start it there. InOut asks you about any other folder, and never starts it by itself."
	}
	return q, nil
}

// devWords is what seen runs, for the user to say yes to.
func devWords(seen devSeen) string {
	e := seen.entry
	text := "It runs: " + devservers.Quote(e.Command) + "\nIn: "
	if seen.dir != "" {
		text += devservers.Quote([]string{seen.dir})
	} else {
		text += "no folder yet, so you're asked again when it's started"
	}
	if e.PerWorktree {
		return text + fmt.Sprintf("\nEach worktree has its own, on a port InOut picks from %d to %d, which goes in place of %s and in the variable PORT.", e.Port, e.Port+devservers.Ports-1, devservers.PortMark)
	}
	if at := e.Address(); at != "" {
		text += "\nAt: " + devservers.Quote([]string{at})
		if e.URL != "" {
			text += fmt.Sprintf(", port %d", e.Port)
		}
	}
	return text
}
