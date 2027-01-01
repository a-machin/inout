package server

// This file is whether a call comes from the tab it says it's from. A caller
// is only what INOUT_TAB_ID said, which any program can set, so the server
// looks at the program that's really calling. One in the tab is taken, and one
// in another tab is refused. Some can't be told: tmux and screen run their
// programs apart from the tab, as does whatever has cut itself off from it.
// What such a program reports is left out. When it wants something the user is
// asked about it once, and the answer holds until that program ends. A plugin's own program is in no tab, and InOut knows it
// (plugincalls.go).

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
)

// peerPID is the program on the other end of a call's connection. Tests set it.
var peerPID = proc.Peer

// apartEvery is how often a program that's being asked about is looked at, to
// take the question away once it has ended.
const apartEvery = 2 * time.Second

// apart is the programs that run apart from every tab and say they're in one,
// by pid, with what the user said of each.
type apart struct {
	mu   sync.Mutex
	said map[int]apartSaid
	// leftOut is the reports that have been logged as left out, each kind once
	// for each program.
	leftOut map[reportLeft]bool
}

type reportLeft struct {
	pid     int
	started int64
	op      string
}

const leftOutKept = 1000

type apartSaid struct {
	Tab     string `json:"tab"`
	Started int64  `json:"started"` // so another program with the same pid isn't it
	Answer  string `json:"answer"`  // askYes or askNo, "" while they're being asked
}

func apartFile() string { return filepath.Join(paths.StateDir(), "programs-apart.json") }

// loadApart is the answers kept, so a restart doesn't ask again.
func loadApart() *apart {
	a := &apart{said: map[int]apartSaid{}, leftOut: map[reportLeft]bool{}}
	data, err := os.ReadFile(apartFile())
	if err == nil {
		err = json.Unmarshal(data, &a.said)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("server: reading the programs apart from their tabs: %v", err)
	}
	if a.said == nil {
		a.said = map[int]apartSaid{}
	}
	return a
}

// saveLocked keeps the answers about programs still running. a.mu must be held.
func (a *apart) saveLocked() {
	kept := map[int]apartSaid{}
	for pid, was := range a.said {
		if startedAt(pid) != was.Started {
			delete(a.said, pid)
		} else if was.Answer != "" {
			kept[pid] = was
		}
	}
	data, err := json.Marshal(kept)
	if err == nil {
		err = os.WriteFile(apartFile()+".new", data, 0o600)
	}
	if err == nil {
		err = os.Rename(apartFile()+".new", apartFile())
	}
	if err != nil {
		log.Printf("server: keeping the programs apart from their tabs: %v", err)
	}
}

// of is what is known of program pid, and whether anything is.
func (a *apart) of(pid int) (apartSaid, bool) {
	if a == nil {
		return apartSaid{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	was, ok := a.said[pid]
	if !ok || startedAt(pid) != was.Started {
		return apartSaid{}, false
	}
	return was, true
}

// tab is the tab the user said program pid is in, "" for none.
func (a *apart) tab(pid int) string {
	if was, ok := a.of(pid); ok && was.Answer == askYes {
		return was.Tab
	}
	return ""
}

func startedAt(pid int) int64 {
	at := proc.Started(pid)
	if at.IsZero() {
		return 0
	}
	return at.UnixNano()
}

// apartFrom is whether process pid is no part of what it started: the system,
// or tmux's or screen's server, which can have programs from several tabs.
func apartFrom(pid int) bool {
	if system(pid) || pid == os.Getpid() {
		return true
	}
	name := proc.Name(pid) // tmux's is "tmux: server" on Linux
	return name == "SCREEN" || name == "tmux" || strings.HasPrefix(name, "tmux:")
}

// system is whether process pid is what takes in programs whose parent has
// ended: the first one, or on Linux the user's systemd.
func system(pid int) bool { return pid <= 1 || proc.Name(pid) == "systemd" }

// apartTop is the program the user is asked about for pid, 0 when it has
// gone: the first one of its terminal session, such as the shell in a tmux
// pane.
func apartTop(pid int) int {
	top, leader := 0, 0
	for ; !apartFrom(pid); pid = proc.Parent(pid) {
		if proc.Session(pid) == pid && !system(proc.Parent(pid)) {
			leader = pid
			if top != 0 && proc.Name(pid) == "login" {
				leader = top // screen has login start the shell
			}
		}
		top = pid
	}
	return cmp.Or(leader, top)
}

// unplaced is why a call was refused when InOut can't tell which tab it's from.
// A hook's Claude is told at the event tell, "" for both a start and a prompt.
type unplaced struct {
	error
	tell string
}

// anyTab are the calls that only list what InOut has, whoever asks. An MCP
// server makes them once, as it starts, so a refusal would leave its Claude
// without the plugins' tools even after a yes.
var anyTab = []string{"plugin-tools", "plugin-instructions", "plugin-status"}

// notItsTab is why call m, which came down conn, isn't taken as from the tab
// it names, nil when it is. One that names a tab that isn't open is left for
// the call itself to refuse, and so is one that names none, unless it's from a
// plugin's program.
func (s *Server) notItsTab(m protocol.Message, conn net.Conn) error {
	if slices.Contains(anyTab, m.Op) {
		return nil
	}
	pid := peerPID(conn)
	if of, ok := s.pluginProgram(pid); ok { // naming no tab doesn't make it the user
		return notForPlugin(of, m.Op)
	}
	if m.Caller == "" {
		if _, reads := pluginReads[m.Op]; reads {
			return nil
		}
		return s.cantKnow(pid)
	}
	// After a restart its program can call before its tab is back.
	for until := time.Now().Add(hookReturnWait); s.tabs.isReturning(m.Caller) && time.Now().Before(until); {
		time.Sleep(10 * time.Millisecond)
	}
	if s.tabs.Get(m.Caller) == nil {
		if s.tabs.isReturning(m.Caller) {
			return fmt.Errorf("no tab has the id %s yet, as InOut is still bringing it back", m.Caller)
		}
		if m.Op == "hook" { // tmux can outlive the tab it was started in
			return unplaced{fmt.Errorf("no open tab has the id %s, which this session says it's in, so its tab may have closed", m.Caller), "UserPromptSubmit"}
		}
		return nil
	}
	// A reload's new program can call before it's known to be the tab's.
	for until := time.Now().Add(hookReturnWait); s.tabs.restarting(m.Caller) && s.tabOf(pid) == "" && time.Now().Before(until); {
		time.Sleep(10 * time.Millisecond)
	}
	if a, ok := conn.(asProgram); ok && a.gone() {
		return errors.New("InOut can't see which program this came from, as it has ended, so nothing was done")
	}
	return s.placeCaller(pid, m.Caller, m.Op)
}

// restarting is whether tab id's program is being ended to start it again.
func (ts *Tabs) restarting(id string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	return e != nil && e.restart != nil
}

// runsIn reports whether process pid runs in tab id (see tabOf).
func (s *Server) runsIn(pid int, id string) bool { return id != "" && s.tabOf(pid) == id }

// placeCaller is why process pid isn't taken as running in tab id, nil when it
// is. When it can't be told the user is asked whether it may do op, and it's
// refused meanwhile. Nobody is asked for a report.
func (s *Server) placeCaller(pid int, id, op string) error {
	in := s.tabHolds(pid)
	// A daemon that one session's command started can run programs for others. So
	// where it was started lets its own session's in, whatever a yes since said, and
	// is no reason to refuse another's.
	if in == id || s.runs.tab(proc.Session(pid)) == id {
		return nil
	}
	elsewhere := func(in string) error {
		return fmt.Errorf("this call says it's from %s, but it came from a program running in %s, so nothing was done", s.calledTab(id), s.calledTab(in))
	}
	if in != "" {
		if slices.Contains(pageCalls, op) && s.pageOver(in, id) {
			return nil
		}
		return elsewhere(in)
	}
	top := apartTop(pid)
	started := startedAt(top)
	if started == 0 {
		return unplaced{errors.New("InOut can't see which program this came from, so it can't tell which tab it's in, and nothing was done"), ""}
	}
	cantTell := fmt.Sprintf("InOut can't tell whether this program is running in %s, as it says", s.calledTab(id))
	if top == pid && ours(proc.Name(pid)) {
		// It's over as soon as it's answered, so a yes would come too late.
		return unplaced{errors.New(cantTell + ", as what started it has gone, so nothing was done"), ""}
	}
	asking := unplaced{errors.New(cantTell + ", so it has asked the user in its window. Nothing was done: try again once they've answered"), ""}
	a := s.tabs.apart
	a.mu.Lock()
	defer a.mu.Unlock()
	if was, ok := a.said[top]; ok && was.Started == started {
		switch {
		case was.Answer == "":
			return asking
		case was.Answer == askYes && was.Tab == id: // said since tabHolds looked
			return nil
		case was.Answer == askYes: // so was this, and asking again would lose it
			return elsewhere(was.Tab)
		case was.Answer == askNo && was.Tab == id:
			return unplaced{errors.New(cantTell + ", and the user said it isn't, so nothing was done"), "SessionStart"}
		}
	}
	if onlyReports(op) {
		if key := (reportLeft{top, started, op}); !a.leftOut[key] {
			if len(a.leftOut) >= leftOutKept {
				clear(a.leftOut)
			}
			a.leftOut[key] = true
			log.Printf("server: a %q report from process %d is left out, as it says it's from tab %s and that can't be told", op, top, id)
		}
		return unplaced{errors.New(cantTell + ", so its reports are left out. The user is only asked about it once it uses one of InOut's tools, such as whoami"), "SessionStart"}
	}
	if !s.canAsk() {
		return unplaced{errors.New(cantTell + ", and no InOut window is open to ask the user in. Nothing was done: try again once one is"), ""}
	}
	if !s.begin() {
		return unplaced{errStopping, ""}
	}
	a.said[top] = apartSaid{Tab: id, Started: started}
	go func() {
		defer s.wg.Done()
		s.askAbout(top, pid, id, op, started)
	}()
	return asking
}

// askAbout asks the user whether program top, which process pid runs under, is
// to be taken as in tab id, for call op, and keeps what they say.
func (s *Server) askAbout(top, pid int, id, op string, started int64) {
	r, _ := s.tabs.listedRecord(id)
	gone, done := make(chan struct{}), make(chan struct{})
	go func() {
		tick := time.NewTicker(apartEvery)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if startedAt(top) != started || s.tabs.Get(id) == nil || s.tabHolds(top) != "" || s.tabOf(top) == id {
					close(gone)
					return
				}
			}
		}
	}()
	answer, err := s.put(s.numbered(questionArgs{
		Title: "Let a program act as " + ansi.Truncate(tabTitle(r), 30, "…") + "?", // the body has all of it
		Yes:   "let it",
		Body: "It wants to " + cmp.Or(callWants[op], "use InOut") + ". It says it's part of " + s.tabWords(r) + ", and InOut can't check that. " +
			"That's usual when a session runs inside tmux or screen, or left something running.\n\n" +
			"Yes: until it ends it can do what that session can, such as read and post in its project and start sessions.\n" +
			"No: InOut refuses it until it ends. The session carries on and nothing is lost.\n\n" +
			"If you don't know, say no, or go to the session and see what it's running.",
		after: "The program: " + programWords(pid) + " (process " + strconv.Itoa(top) + ").",
		stays: true,
	}), id, pid, gone)
	close(done)
	select {
	case <-gone:
		answer = ""
	default:
	}
	a := s.tabs.apart
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil || answer != askYes && answer != askNo {
		delete(a.said, top) // the next call asks again
		return
	}
	a.said[top] = apartSaid{Tab: id, Started: started, Answer: answer}
	a.saveLocked()
}

// ours is whether a program's name is what InOut's are called: inout, or the small
// one that holds a tab or passes on its Claude's tools. Any program can be called
// that, so it never lets one do more.
func ours(name string) bool { return name == "inout" || strings.HasPrefix(name, "inout-hold") }

// programWords is process pid and what started it, for the user to know it by.
func programWords(pid int) string {
	var names []string
	for ; pid > 1 && pid != os.Getpid() && len(names) < 8; pid = proc.Parent(pid) {
		name := visible(filepath.Base(proc.Name(pid)))
		if ours(name) && len(names) == 0 {
			continue // the command that made the call
		}
		names = append(names, name)
	}
	return cmp.Or(strings.Join(names, ", started by "), "inout")
}

// canAsk is whether there's a window that can show a question.
func (s *Server) canAsk() bool {
	for _, w := range s.windows() {
		if w.showsAsks() {
			return true
		}
	}
	return false
}

// hookRefused is what a hook is answered when its Claude can't be placed: it's
// told as it starts or at a prompt, as nothing else would say so.
func hookRefused(raw json.RawMessage, why unplaced) hookAnswer {
	var a hookArgs
	if json.Unmarshal(raw, &a) != nil {
		return hookAnswer{}
	}
	at := a.Event.Name
	if at != "SessionStart" && at != "UserPromptSubmit" || why.tell != "" && at != why.tell {
		return hookAnswer{}
	}
	return hookAnswer{Context: "From InOut: " + why.Error() + ". InOut's tools refuse this session, and the user's answers and forum posts don't reach it, unless InOut knows which tab it's in. Tell the user so if they're waiting on any of those."}
}

// pageCalls are the calls a plugin's page may make as the tab it's shown over:
// to open a page there, and to learn what that tab is.
var pageCalls = []string{"space-open", "whoami"}

// pageOver is whether tab page is a plugin's page or panel that's shown over tab
// id: the tab it belongs to, or the one a window with the page up is on.
func (s *Server) pageOver(page, id string) bool {
	r, ok := s.tabs.listedRecord(page)
	switch {
	case !ok || !r.PluginsOwn():
		return false
	case r.FloatOf != "":
		return r.FloatOf == id
	}
	return slices.ContainsFunc(s.usersWindows(), func(c *client) bool {
		return (c.focusedNow() == page || r.PanelOf != "" && s.docks(c, page)) && c.onNow() == id
	})
}

// docks is whether window c has the panel that runs in tab page up.
func (s *Server) docks(c *client, page string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range s.docked[c] {
		if st.open && st.tab == page {
			return true
		}
	}
	return false
}
