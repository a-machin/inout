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
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/devservers"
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
	// Root is the checkout it runs from, "" for one outside git.
	Root   string `json:"root,omitempty"`
	Dir    string `json:"dir"`
	Branch string `json:"branch,omitempty"`
	Commit string `json:"commit,omitempty"`
	By     string `json:"by"` // the tab's name that started it
	At     int64  `json:"at"` // unix seconds
	// Users are the tabs of the sessions that have asked for it since.
	Users []string `json:"users,omitempty"`
	// Up is that its port answered when last tried.
	Up bool `json:"up,omitempty"`
	// Ended is that its program has gone: Stopped when it was closed, else How
	// says what became of it and Last is the end of what it wrote.
	Ended   bool   `json:"ended,omitempty"`
	Stopped bool   `json:"stopped,omitempty"`
	How     string `json:"how,omitempty"`
	Last    string `json:"last,omitempty"`
}

// devSaved is dev-servers.json. Both go by project and then server.
type devSaved struct {
	// Agreed is each server exactly as it was when the user said yes to it.
	Agreed map[string]map[string]devservers.Entry `json:"agreed"`
	Runs   map[string]map[string]*devRun          `json:"runs"`
}

// devList is the server's dev servers. Its mu may be held when Tabs' is taken,
// never the other way round.
type devList struct {
	mu       sync.Mutex
	saved    devSaved
	lists    map[string][]devservers.Entry // each project's, as last read
	watching map[string]bool               // tabs whose port is being tried
	early    map[string]devRun             // tabs that ended before their run was noted
	shown    sync.Map                      // devAsk.asking -> the entry the user was asked about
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
	d.lists, d.watching, d.early = map[string][]devservers.Entry{}, map[string]bool{}, map[string]devRun{}
	data, err := os.ReadFile(devStateFile())
	if err == nil {
		err = json.Unmarshal(data, &d.saved)
	}
	if err != nil && !os.IsNotExist(err) {
		log.Printf("server: can't read %s, so the user is asked about each dev server again: %v", devStateFile(), err)
		d.saved = devSaved{}
	}
	if d.saved.Agreed == nil {
		d.saved.Agreed = map[string]map[string]devservers.Entry{}
	}
	if d.saved.Runs == nil {
		d.saved.Runs = map[string]map[string]*devRun{}
	}
	for _, runs := range d.saved.Runs {
		for name, r := range runs {
			if r == nil {
				delete(runs, name)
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

// run is a copy of project's server name as it was last started.
func (d *devList) run(project, name string) (devRun, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r := d.saved.Runs[project][name]
	if r == nil {
		return devRun{}, false
	}
	c := *r
	c.Users = slices.Clone(r.Users)
	return c, true
}

func (d *devList) agreed(project string, e devservers.Entry) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	was, ok := d.saved.Agreed[project][e.Name]
	return ok && was.Same(e)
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
		for _, e := range list {
			if r, ok := s.dev.run(p.ID, e.Name); ok && s.devLive(r) && !r.Up {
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
	s.dev.lists[project] = list
	s.dev.mu.Unlock()
	return list, nil
}

// withRunning is list with those that run and aren't on it any more, by name.
func (s *Server) withRunning(project string, list []devservers.Entry) []devservers.Entry {
	s.dev.mu.Lock()
	var gone []devRun
	for name, r := range s.dev.saved.Runs[project] {
		if _, on := devservers.Find(list, name); !on {
			gone = append(gone, *r)
		}
	}
	s.dev.mu.Unlock()
	gone = slices.DeleteFunc(gone, func(r devRun) bool { return !s.devLive(r) })
	slices.SortFunc(gone, func(a, b devRun) int { return strings.Compare(a.Entry.Name, b.Entry.Name) })
	out := slices.Clone(list)
	for _, r := range gone {
		out = append(out, r.Entry)
	}
	return out
}

// adoptDev notes the servers of project that run in a tab nothing is noted
// about: InOut restarted just as one was started, or what was kept was lost.
func (s *Server) adoptDev(project string, list []devservers.Entry) {
	for _, t := range s.tabs.Listed() {
		r := t.Record
		if r.Server == "" || r.ProjectID != project || s.dev.knows(r.ID) {
			continue
		}
		e, ok := devservers.Find(list, r.Server)
		if !ok {
			e = devservers.Entry{Name: r.Server, Command: []string{"(not known)"}}
		}
		root := checkoutOf(r.Cwd)
		run := devRun{Tab: r.ID, Entry: e, Root: root, Dir: r.Cwd, Branch: branchOf(root), By: "a session before InOut restarted", At: r.Created}
		s.dev.mu.Lock()
		if s.dev.knowsLocked(r.ID) { // it was being started just now
			s.dev.mu.Unlock()
			continue
		}
		if was := s.dev.saved.Runs[project][e.Name]; was == nil || was.Ended || s.tabs.ended(was.Tab) {
			if s.dev.saved.Runs[project] == nil {
				s.dev.saved.Runs[project] = map[string]*devRun{}
			}
			s.dev.saved.Runs[project][e.Name] = &run
		}
		write := s.dev.saveLocked()
		s.dev.mu.Unlock()
		write()
	}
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

// devAnswers is whether something accepts connections on port on this machine.
func devAnswers(port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("localhost", strconv.Itoa(port)), devDialWait)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// lookAtDev tries r's port, notes the answer and gives it.
func (s *Server) lookAtDev(project string, r devRun) bool {
	if r.Entry.Port == 0 {
		return true
	}
	up := devAnswers(r.Entry.Port)
	s.dev.mu.Lock()
	now := s.dev.saved.Runs[project][r.Entry.Name]
	if now == nil || now.Tab != r.Tab || now.Ended || now.Up == up {
		s.dev.mu.Unlock()
		return up
	}
	now.Up = up
	write := s.dev.saveLocked()
	s.dev.mu.Unlock()
	write()
	s.resendTabs()
	return up
}

// watchDev tries r's port until it answers, it ends or devLookFor is over.
func (s *Server) watchDev(project string, r devRun) {
	if r.Entry.Port == 0 || !s.begin() {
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
		for s.devLive(r) && !s.lookAtDev(project, r) {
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

func (s *Server) devState(project, name string) (string, devRun) {
	r, ok := s.dev.run(project, name)
	switch {
	case !ok || r.Ended && r.Stopped:
		return devOff, r
	case !s.devLive(r):
		r.How = cmp.Or(r.How, "it ended while InOut wasn't running")
		return devStopped, r
	case r.Up || r.Entry.Port == 0:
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
	list = s.withRunning(project, list)
	var out []protocol.ServerInfo
	for _, e := range list {
		state, r := s.devState(project, e.Name)
		info := protocol.ServerInfo{Name: e.Name, State: state, Port: e.Port}
		switch state {
		case devStopped:
			info.Why = r.How
		case devUp, devStarting, devSilent:
			info.Port, info.Commit, info.By = r.Entry.Port, r.Commit, r.By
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
	// Call is this run of inout dev's own, so two at once from one session
	// don't share what the user was shown.
	Call string `json:"call,omitempty"`
}

// devReply is what they answer.
type devReply struct {
	State string `json:"state,omitempty"`
	Text  string `json:"text"`
}

// devAsk is one dev call: who makes it, about which project.
type devAsk struct {
	devArgs
	op, project string
	from        string           // the tab the call came from, which a yes goes by
	caller      string           // the session's: that tab, or the one it's a float of
	by          string           // its name
	user        bool             // the user typed it themselves, in a shell of theirs
	entry       devservers.Entry // Name's on the list, but for dev-add
}

// asking is which question a's is.
func (a devAsk) asking() string { return a.op + " " + a.from + " " + a.Call }

func (s *Server) registerDev() {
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
	a.user = s.usersOwn(pid, caller, nil)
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
	switch r, had := s.dev.run(a.project, a.Name); {
	case op == "dev-list":
		return a, nil // which says it itself
	case (op == "dev-get" || op == "dev-stop") && had && s.devLive(r):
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
		if err := a.Entry.Check(); err != nil {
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

const devAddHint = `"inout dev add web --port 5173 -- npm run dev" puts one on its list, once the user has said yes`

// devNeeds is a refusal that the user's yes takes away, nil when they have said it.
func (s *Server) devNeeds(a devAsk, why string) error {
	if a.user {
		return nil
	}
	return s.devYes(a, why)
}

// devYes is devNeeds for what the user has to have seen, whoever typed the call:
// the yes counts only for the server as the question had it.
func (s *Server) devYes(a devAsk, why string) error {
	if !s.hasYes(a.op, a.from) {
		return needsYes{error: errors.New(why)}
	}
	if shown, ok := s.dev.shown.Load(a.asking()); !ok || !shown.(devservers.Entry).Same(a.entry) {
		return errChangedMeanwhile
	}
	return nil
}

// devAgreed is whether the user has said yes to a's server as it is now, and
// else the refusal their yes takes away.
func (s *Server) devAgreed(a devAsk) error {
	if s.dev.agreed(a.project, a.entry) {
		return nil
	}
	return s.devYes(a, "the user hasn't agreed to it as it is on the list now")
}

// devOthers is the names of the sessions using r besides a's.
func (s *Server) devOthers(r devRun, but string) []string {
	var out []string
	for _, id := range r.Users {
		if id == but {
			continue
		}
		// One still to be brought back after a restart uses it too.
		if r, ok := s.tabs.listedRecord(id); ok {
			out = append(out, tabTitle(r))
		} else if !s.tabs.ended(id) {
			out = append(out, "a session that isn't back yet")
		}
	}
	return out
}

func (s *Server) listDev(a devAsk) (devReply, error) {
	on, err := s.devServers(a.project)
	list := s.withRunning(a.project, on)
	if err != nil && len(list) == 0 {
		return devReply{}, err
	}
	if len(list) == 0 {
		return devReply{Text: "The project has no dev servers yet: " + devAddHint + "."}, nil
	}
	var out []string
	for _, e := range list {
		a.Name, a.entry = e.Name, e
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
	if r, ok := s.dev.run(a.project, a.Name); ok && s.devLive(r) {
		s.lookAtDev(a.project, r)
	}
	state, r := s.devState(a.project, a.Name)
	return devReply{State: state, Text: s.devText(a, state, r)}, nil
}

// devText is how a's server is, in words.
func (s *Server) devText(a devAsk, state string, r devRun) string {
	home, _ := os.UserHomeDir()
	short := func(dir string) string { return tildePath(dir, home) }
	switch state {
	case devOff:
		return fmt.Sprintf("%s isn't running. \"inout dev start %s\" starts it: %s", a.Name, a.Name, devservers.Quote(a.entry.Command))
	case devStopped:
		text := fmt.Sprintf("%s has stopped: %s. It ran from %s.", a.Name, r.How, short(r.Dir))
		if r.Last != "" {
			text += "\nThe last it wrote:\n" + r.Last
		}
		return text
	}
	var b strings.Builder
	at := r.Entry.Address()
	switch {
	case state == devUp && at != "":
		fmt.Fprintf(&b, "%s is up at %s.", a.Name, at)
	case state == devUp:
		fmt.Fprintf(&b, "%s is running.", a.Name)
	case state == devStarting:
		fmt.Fprintf(&b, "%s is starting, and will be at %s.", a.Name, at)
	default:
		fmt.Fprintf(&b, "%s is running, but nothing answers at port %d.", a.Name, r.Entry.Port)
	}
	fmt.Fprintf(&b, " Its output is in tab %s.\nIt runs from %s", cmp.Or(s.numberOf(r.Tab), r.Tab), short(r.Dir))
	if r.Branch != "" {
		fmt.Fprintf(&b, " (branch %s)", r.Branch)
	}
	if r.Commit != "" {
		fmt.Fprintf(&b, ", started at commit %s", r.Commit)
	}
	fmt.Fprintf(&b, " by %s, %s.", r.By, s.clockText(r.At))
	if now := devCommit(r.Root); now != "" && r.Commit != "" && (now != r.Commit || branchOf(r.Root) != r.Branch) {
		fmt.Fprintf(&b, " That folder is now at %s (%s).", now, branchOf(r.Root))
	}
	if !r.Entry.Same(a.entry) {
		b.WriteString("\nIts entry on the list has changed since it started.")
	}
	others := s.devOthers(r, a.caller)
	if root, _ := s.devRoot(a); root != "" && r.Root != "" && root != r.Root {
		fmt.Fprintf(&b, "\nThat isn't your checkout, which is %s (%s), so your changes aren't in it. \"inout dev restart %s\" runs it from yours.", short(root), branchOf(root), a.Name)
		if len(others) > 0 {
			b.WriteString(" The user would be asked first, as others are using it.")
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
	root = checkoutOf(a.Cwd)
	if root == "" {
		return "", true
	}
	if repo := s.devRepo(a.project); repo != "" {
		main, answered := s.tabs.roots.of(root)
		if !answered {
			return "", false
		}
		if !sameDir(main, repo) {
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
// worktree, or "".
func checkoutOf(dir string) string {
	if !filepath.IsAbs(dir) {
		return ""
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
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
	defer s.dev.turn(a.project, a.Name)()
	r, had := s.dev.run(a.project, a.Name)
	if had && s.devLive(r) && s.tabs.closingDown(r.Tab) {
		if err := s.waitDevGone(a.Name, r.Tab); err != nil {
			return devReply{}, err
		}
	} else if had && s.devLive(r) {
		s.useDev(a)
		got, err := s.getDev(a)
		got.Text += "\nIt was running already, so nothing was started."
		return got, err
	}
	if err := s.devAgreed(a); err != nil {
		return devReply{}, err
	}
	return s.launchDev(a, nil)
}

// restartDev stops a's server and starts it from a's checkout.
func (s *Server) restartDev(a devAsk) (devReply, error) {
	defer s.dev.turn(a.project, a.Name)()
	r, had := s.dev.run(a.project, a.Name)
	live := had && s.devLive(r)
	if err := s.devAgreed(a); err != nil {
		return devReply{}, err
	}
	if live && len(s.devOthers(r, a.caller)) > 0 {
		if err := s.devNeeds(a, "other sessions are using it"); err != nil {
			return devReply{}, err
		}
	}
	if _, _, err := s.devPlace(a); err != nil {
		return devReply{}, err // before anything is stopped
	}
	if !live {
		return s.launchDev(a, nil)
	}
	if err := s.endDev(a, r); err != nil {
		return devReply{}, err
	}
	return s.launchDev(a, r.Users) // they still use it, wherever it runs from
}

func (s *Server) stopDev(a devAsk) (devReply, error) {
	defer s.dev.turn(a.project, a.Name)()
	r, had := s.dev.run(a.project, a.Name)
	if !had || !s.devLive(r) {
		return devReply{State: devOff, Text: a.Name + " isn't running."}, nil
	}
	if len(s.devOthers(r, a.caller)) > 0 {
		if err := s.devNeeds(a, "other sessions are using it"); err != nil {
			return devReply{}, err
		}
	}
	if err := s.endDev(a, r); err != nil {
		return devReply{}, err
	}
	return devReply{State: devOff, Text: a.Name + " has stopped."}, nil
}

// endDev closes r's tab and waits for its program to end.
func (s *Server) endDev(a devAsk, r devRun) error {
	s.tabs.CloseFor(r.Tab, "inout "+strings.Replace(a.op, "-", " ", 1)+", by "+a.by)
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

// useDev notes that a's session uses its server.
func (s *Server) useDev(a devAsk) {
	if a.user {
		return
	}
	// Most asks are from a session that's noted already, and a write takes
	// longer than all the rest.
	if r, ok := s.dev.run(a.project, a.Name); !ok || slices.Contains(r.Users, a.caller) {
		return
	}
	s.dev.change(func(d *devSaved) {
		if r := d.Runs[a.project][a.Name]; r != nil {
			r.Users = append(r.Users, a.caller)
		}
	})
}

// devPlace is the checkout a's server runs from, and its folder: the caller's
// checkout, else the project's repo.
func (s *Server) devPlace(a devAsk) (root, dir string, err error) {
	root, known := s.devRoot(a)
	if !known && !filepath.IsAbs(a.entry.Folder) {
		return "", "", errors.New("git was too slow to say which checkout this is, so nothing was changed: try again")
	}
	root = cmp.Or(root, s.devRepo(a.project))
	dir = a.entry.Dir(root)
	if filepath.IsAbs(a.entry.Folder) {
		root = checkoutOf(dir)
	}
	if dir == "" {
		return "", "", fmt.Errorf("%s has no folder to run in: run this from a checkout, or give it a full path with --folder", a.Name)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", "", fmt.Errorf("%s runs in %s, and there's no such folder", a.Name, dir)
	}
	return root, dir, nil
}

// launchDev starts a's server, which users use as well as a's session. Its turn
// must be held, and none running.
func (s *Server) launchDev(a devAsk, users []string) (devReply, error) {
	root, dir, err := s.devPlace(a)
	if err != nil {
		return devReply{}, err
	}
	if port := a.entry.Port; port != 0 && s.devTaken(port) {
		if of := s.devOnPort(port); of != "" {
			return devReply{}, fmt.Errorf("%s has port %d, so %s wasn't started", of, port, a.Name)
		}
		return devReply{}, fmt.Errorf("something else already answers on port %d%s, so %s wasn't started. Use that one if it runs the code you need, or ask whoever started it to stop it",
			port, portHolder(port), a.Name)
	}
	// What the user agreed to is kept only now, as this is what they said yes to.
	s.dev.change(func(d *devSaved) { agreeTo(d, a.project, a.entry) })
	run := devRun{Entry: a.entry, Root: root, Dir: dir, Branch: branchOf(root), Commit: devCommit(root), By: a.by, At: time.Now().Unix(), Users: slices.Clone(users)}
	if !a.user && !slices.Contains(run.Users, a.caller) {
		run.Users = append(run.Users, a.caller)
	}
	tab, err := s.tabs.Open("", Opening{Kind: "command", Project: a.project, Group: devGroup, Server: a.Name, Cwd: dir,
		Name: a.Name, Argv: devArgv(s.tabs.cfg().Shell, a.entry.Command)})
	if err != nil {
		return devReply{}, fmt.Errorf("%s couldn't be started: %w", a.Name, err)
	}
	run.Tab = tab.Record.ID
	s.dev.mu.Lock()
	if end, ok := s.dev.early[run.Tab]; ok { // it has ended already
		run.Ended, run.Stopped, run.How, run.Last = true, end.Stopped, end.How, end.Last
		delete(s.dev.early, run.Tab)
	} else if was := s.dev.saved.Runs[a.project][a.Name]; was != nil && was.Tab == run.Tab && was.Ended {
		// Another call noted it first (adoptDev), and then it ended.
		run.Ended, run.Stopped, run.How, run.Last = true, was.Stopped, was.How, was.Last
	}
	if s.dev.saved.Runs[a.project] == nil {
		s.dev.saved.Runs[a.project] = map[string]*devRun{}
	}
	s.dev.saved.Runs[a.project][a.Name] = &run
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
			if r.Entry.Port == port {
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

// devTaken is whether port still answers after the moment one that has just
// been stopped may take to let go of it.
func (s *Server) devTaken(port int) bool {
	for range 10 {
		if !devAnswers(port) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
	return true
}

// devArgv is command run by the user's shell as a login one with its rc file
// read, so it finds what they'd find. The shell becomes the command.
func devArgv(shell string, command []string) []string {
	if !slices.Contains([]string{"sh", "bash", "zsh", "fish", "dash", "ksh"}, filepath.Base(shell)) {
		shell = "/bin/sh"
	}
	return []string{shell, "-l", "-i", "-c", "exec " + devservers.Quote(command)}
}

// portHolder says which program has port, " (node, process 123, in ~/recipe)",
// or "" when that can't be told.
func portHolder(port int) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	field := func(letter byte, args ...string) string {
		out, _ := exec.CommandContext(ctx, "lsof", args...).Output()
		for _, line := range strings.Split(string(out), "\n") {
			if line != "" && line[0] == letter {
				return claude.OneLine(line[1:])
			}
		}
		return ""
	}
	on := []string{"-nP", "-iTCP:" + strconv.Itoa(port), "-sTCP:LISTEN"}
	pid := field('p', append(on, "-Fp")...)
	if pid == "" {
		return ""
	}
	text := " (" + cmp.Or(field('c', append(on, "-Fc")...), "a program") + ", process " + pid
	if dir := field('n', "-a", "-p", pid, "-d", "cwd", "-Fn"); dir != "" {
		home, _ := os.UserHomeDir()
		text += ", in " + tildePath(dir, home)
	}
	return text + ")"
}

func agreeTo(d *devSaved, project string, e devservers.Entry) {
	if d.Agreed[project] == nil {
		d.Agreed[project] = map[string]devservers.Entry{}
	}
	d.Agreed[project][e.Name] = e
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
	if err := s.devNeeds(a, "only the user can agree to a program InOut starts"); err != nil {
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
	s.dev.change(func(d *devSaved) { agreeTo(d, a.project, a.entry) })
	if _, err := s.devServers(a.project); err != nil {
		return devReply{}, err
	}
	s.resendTabs()
	return devReply{Text: fmt.Sprintf("%s is on the list. \"inout dev start %s\" starts it.", a.Name, a.Name)}, nil
}

// removeDev takes a's server off the list.
func (s *Server) removeDev(a devAsk) (devReply, error) {
	defer s.dev.turn(a.project, a.Name)()
	if r, ok := s.dev.run(a.project, a.Name); ok && s.devLive(r) {
		return devReply{}, fmt.Errorf("%s is running: stop it first, with \"inout dev stop %s\"", a.Name, a.Name)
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
		delete(d.Runs[a.project], a.Name)
	})
	if _, err := s.devServers(a.project); err != nil {
		return devReply{}, err
	}
	s.resendTabs()
	return devReply{Text: a.Name + " is off the list."}, nil
}

// askAboutDev is the question for a dev call that needs the user's yes.
func askAboutDev(op string) func(*Server, store.TabRecord, json.RawMessage) (questionArgs, error) {
	return func(s *Server, r store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
		a, err := s.devAsk(op, r.ID, 0, raw)
		if err != nil {
			return q, err
		}
		s.dev.shown.Store(a.asking(), a.entry)
		in := s.projectWords(a.project)
		run, had := s.dev.run(a.project, a.Name)
		var using []string
		if had && s.devLive(run) {
			using = s.devOthers(run, a.caller)
		}
		var body []string
		if len(using) > 0 && op != "dev-add" {
			body = append(body, "Using it now: "+strings.Join(using, ", ")+".")
		}
		if op == "dev-restart" && len(using) > 0 {
			_, dir, err := s.devPlace(a)
			if err != nil {
				return q, err
			}
			home, _ := os.UserHomeDir()
			body = append(body, fmt.Sprintf("It runs from %s, and would run from %s.", tildePath(run.Dir, home), tildePath(dir, home)))
		}
		if op == "dev-add" || op != "dev-stop" && !s.dev.agreed(a.project, a.entry) {
			body = append(body, devWords(a.entry))
		}
		q.Body = strings.Join(body, "\n\n")
		switch op {
		case "dev-stop":
			q.Title, q.Yes = fmt.Sprintf("Stop %s's dev server %s?", in, a.Name), "stop it"
		case "dev-restart":
			q.Title, q.Yes = fmt.Sprintf("Restart %s's dev server %s?", in, a.Name), "restart it"
		case "dev-start":
			q.Title, q.Yes = fmt.Sprintf("Start %s's dev server %s? It isn't as you agreed to it", in, a.Name), "start it"
		default:
			q.Title, q.Yes = fmt.Sprintf("Let InOut run a dev server, %s, for %s?", a.Name, in), "let it"
			q.Body += "\n\nAny session in the project can then start it. InOut never starts it by itself."
		}
		return q, nil
	}
}

// devWords is what e runs, for the user to say yes to.
func devWords(e devservers.Entry) string {
	where := "the checkout of whoever starts it"
	switch {
	case filepath.IsAbs(e.Folder):
		where = e.Folder
	case e.Folder != "":
		where = e.Folder + " in " + where
	}
	text := "It runs: " + devservers.Quote(e.Command) + "\nIn: " + where
	if at := e.Address(); at != "" {
		text += "\nAt: " + at
		if e.URL != "" {
			text += fmt.Sprintf(", port %d", e.Port)
		}
	}
	return text
}
