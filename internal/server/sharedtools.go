package server

// This file keeps the one program that runs every session's InOut tools
// (internal/toolshost). It's started for the first session that wants it, by this
// server, over a pair of sockets only the two have, and it ends when they close.
// So there's never two, and none is left when the server is killed.

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/fdpass"
	"github.com/AaronMachin/inout/internal/starting"
	"github.com/AaronMachin/inout/internal/toolrelay"
	"github.com/AaronMachin/inout/internal/version"
)

// sharedReady is how long the program has to say it's ready once it has started:
// macOS has been seen to hold a new one for 3 s before any of it runs. sharedWait is
// how long a session waits for it, which leaves time for its small program to be
// told. Tests shorten both.
var sharedReady = 10 * time.Second

var sharedWait = toolrelay.AnswerWait - 8*time.Second

// Every sharedAsk the program is asked whether it's still answering, which it says by
// itself, whatever its sessions are waiting on. When it has said nothing sharedMisses
// times in a row it's taken as hung, and ended. The clock is stopped while the Mac is
// asleep. Tests shorten it.
var sharedAsk = 20 * time.Second

const sharedMisses = 4

// Once the program has ended by itself, or not started, sharedEnds times within
// sharedWithin it isn't started again, and each session runs its own tools.
const (
	sharedEnds   = 3
	sharedWithin = 10 * time.Minute
)

// sharedByTab is how many sessions of one tab the program runs at once, as they all share
// its room for open files. A tab has one, and one for each Claude that its programs start.
// Those over it run their own tools.
const sharedByTab = 16

var errNoShare = errors.New(toolrelay.NoShare)

type sharedTools struct {
	stop chan struct{} // closed as the server stops
	on   func() bool   // whether the user has tools shared (shareTools)

	mu    sync.Mutex
	now   *sharedProgram // nil while there's none
	ended []time.Time    // when each that ended by itself did
	byTab map[string]int // sessions, by their tab
	off   bool           // it isn't tried again
}

// sharedProgram is one run of it, from before it's started until it has gone.
type sharedProgram struct {
	ready chan struct{} // closed once it takes sessions, or won't
	gone  chan struct{} // closed once it has ended, and another can be started
	stop  chan struct{} // closed to end it; under sharedTools.mu
	mixed chan struct{} // has something once it has mixed two sessions up
	err   error         // why it won't, set before ready is closed

	mixedMu   sync.Mutex
	mixedFrom string // the tab of the first call that came with another session's key

	giving  sync.Mutex
	control *net.UnixConn
}

func newSharedTools(on func() bool) *sharedTools {
	return &sharedTools{stop: make(chan struct{}), on: on, byTab: map[string]int{}}
}

// enter counts one more session of tab, until leave. It's false when that would be too
// many.
func (t *sharedTools) enter(tab string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.byTab[tab] >= sharedByTab {
		return false
	}
	t.byTab[tab]++
	return true
}

func (t *sharedTools) leave(tab string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.byTab[tab]--; t.byTab[tab] == 0 {
		delete(t.byTab, tab)
	}
}

// take gives the program a session, whose small program is on the other end of
// small, and is the line its calls come down. It starts the program if there's none.
func (t *sharedTools) take(small net.Conn, s toolrelay.Session) (*net.UnixConn, *sharedProgram, error) {
	late := time.Now().Add(sharedWait)
	for {
		p, err := t.program(late)
		if err != nil {
			return nil, nil, err
		}
		line, err := p.give(small, s, late)
		if err == nil {
			return line, p, nil
		}
		// It may have ended a moment ago, when the next is the one to have.
		select {
		case <-p.gone:
		case <-t.stop:
			return nil, nil, errStopping
		case <-time.After(time.Until(late)):
			log.Printf("server: the shared tools program didn't take a session, so that one runs its own: %v", err)
			return nil, nil, errNoShare
		}
	}
}

// program is the one to give a session to, once it's ready.
func (t *sharedTools) program(late time.Time) (*sharedProgram, error) {
	t.mu.Lock()
	select {
	case <-t.stop:
		t.mu.Unlock()
		return nil, errStopping
	default:
	}
	if t.off || !t.on() {
		t.mu.Unlock()
		return nil, errNoShare
	}
	p := t.now
	if p == nil {
		p = &sharedProgram{ready: make(chan struct{}), gone: make(chan struct{}), stop: make(chan struct{}), mixed: make(chan struct{}, 1)}
		t.now = p
		go t.run(p)
	}
	t.mu.Unlock()
	select {
	case <-p.ready:
		return p, p.err
	case <-t.stop:
		return nil, errStopping
	case <-time.After(time.Until(late)):
		return nil, errNoShare
	}
}

// run starts p and stays until it has ended, before which no other is started.
func (t *sharedTools) run(p *sharedProgram) {
	defer close(p.gone)
	running, err := p.start(p.stop)
	if err != nil {
		p.err = errNoShare
	} else {
		t.mu.Lock()
		again := len(t.ended) > 0
		t.mu.Unlock()
		if again {
			log.Printf("server: the shared tools program was started again (process %d)", running.Pid)
		}
	}
	close(p.ready)
	if err == nil {
		if p.watch(running, p.stop) {
			syscall.Kill(running.Pid, syscall.SIGKILL)
			<-running.Exited
		}
		p.control.Close()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.now = nil
	select {
	case <-p.stop:
		return
	default:
	}
	if noRoom(err) {
		log.Printf("server: the shared tools program couldn't be started, as the machine had no room for another program. The next session to connect tries again: %v", err)
		return
	}
	now := time.Now()
	t.ended = append(t.ended, now)
	for now.Sub(t.ended[0]) > sharedWithin {
		t.ended = t.ended[1:]
	}
	if err != nil {
		log.Printf("server: the shared tools program didn't start, so each session that was waiting for it runs its own: %v", err)
	} else {
		log.Printf("server: the shared tools program (process %d) ended by itself. The next session to connect starts it again.", running.Pid)
	}
	if len(t.ended) >= sharedEnds {
		t.off = true
		log.Printf("server: that's %d times in %v, so it isn't started again and each session runs its own", len(t.ended), sharedWithin)
	}
}

// noRoom is whether err is the machine being out of programs, files or memory, which
// says nothing about the program that was to be started.
func noRoom(err error) bool {
	return errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) || errors.Is(err, syscall.ENOMEM)
}

// watch stays until p has ended, or has to be, which it reports.
func (p *sharedProgram) watch(running *starting.Running, stop <-chan struct{}) (end bool) {
	said, let := make(chan struct{}, 1), make(chan struct{})
	go func() {
		defer close(let) // it has let go of its end
		for b := make([]byte, 64); ; {
			if _, err := p.control.Read(b); err != nil {
				return
			}
			select {
			case said <- struct{}{}:
			default:
			}
		}
	}()
	tick := time.NewTicker(sharedAsk)
	defer tick.Stop()
	for asked := 0; ; {
		select {
		case <-running.Exited:
			return false
		case <-let:
			return true
		case <-stop:
			return true
		case <-p.mixed:
			log.Printf("server: the shared tools program (process %d) mixed two sessions up, so it's ended", running.Pid)
			return true
		case <-said:
			asked = 0
		case <-tick.C:
			if asked == sharedMisses {
				log.Printf("server: the shared tools program (process %d) stopped answering, so it's ended", running.Pid)
				return true
			}
			asked++
			p.giving.Lock()
			p.control.SetWriteDeadline(time.Now().Add(time.Second))
			fdpass.Send(p.control) // if it can't be, it has ended or isn't reading
			p.giving.Unlock()
		}
	}
}

// endNow has the program end, if there is one. t.mu must be held.
func (t *sharedTools) endNow() {
	if t.now == nil {
		return
	}
	select {
	case <-t.now.stop:
	default:
		close(t.now.stop)
	}
}

// mixedUp is that a call came down the line of a session in tab with another session's
// key. The program is ended as one that went wrong once that has come from two tabs, as
// it does when two are mixed up. From one alone it could be a key that leaked, and no
// session is to end the tools of the rest.
func (p *sharedProgram) mixedUp(tab string) {
	p.mixedMu.Lock()
	defer p.mixedMu.Unlock()
	if p.mixedFrom == "" {
		p.mixedFrom = tab
	}
	if p.mixedFrom == tab {
		return
	}
	select {
	case p.mixed <- struct{}{}:
	default:
	}
}

// changed is the user having turned shareTools on or off. Off, the program ends, and
// on, one that was given up on is tried again.
func (t *sharedTools) changed(on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if on {
		t.ended, t.off = nil, false
	} else {
		t.endNow()
	}
}

// end ends the program with the server.
func (t *sharedTools) end() {
	t.mu.Lock()
	select {
	case <-t.stop:
	default:
		close(t.stop)
	}
	p := t.now
	t.endNow()
	t.mu.Unlock()
	if p != nil {
		select {
		case <-p.gone:
		case <-time.After(2 * time.Second): // it ends itself when this process goes
			log.Print("server: the shared tools program is slow to end")
		}
	}
}

// sharedCommand is the program and its arguments. Tests set it.
var sharedCommand = func() ([]string, error) {
	self, err := os.Executable()
	bin := cmp.Or(os.Getenv("INOUT_BIN"), self)
	if bin == "" {
		return nil, err
	}
	return []string{bin, "shared-tools"}, nil
}

// start starts it and waits for it to be ready. When that fails it has gone, or
// never ran.
func (p *sharedProgram) start(stop <-chan struct{}) (*starting.Running, error) {
	argv, err := sharedCommand()
	if err != nil {
		return nil, err
	}
	running, err := starting.Program(func() (*exec.Cmd, error) {
		if p.control != nil {
			p.control.Close() // an earlier try's
		}
		mine, its, err := fdpass.Pair()
		if err != nil {
			return nil, err
		}
		p.control = mine
		in, err := its.File()
		its.Close()
		if err != nil {
			return nil, err
		}
		out, says, err := os.Pipe()
		if err != nil {
			in.Close()
			return nil, err
		}
		go func() { defer out.Close(); logShared(out) }()
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdin, cmd.Stderr = in, says
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		return cmd, nil
	}, starting.Watch{Stop: stop})
	if err == nil {
		if err = p.greeted(stop); err != nil {
			syscall.Kill(running.Pid, syscall.SIGKILL)
			<-running.Exited
		}
	}
	if err != nil {
		if p.control != nil {
			p.control.Close()
		}
		return nil, err
	}
	return running, nil
}

// greeted waits for the program to say it's ready, which it does by saying which
// build it is: an install can have put another one where this server's was.
func (p *sharedProgram) greeted(stop <-chan struct{}) error {
	p.control.SetReadDeadline(time.Now().Add(sharedReady))
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-stop:
			p.control.SetReadDeadline(time.Now())
		case <-done:
		}
	}()
	build, err := bufio.NewReader(io.LimitReader(p.control, 1<<10)).ReadString('\n')
	switch {
	case errors.Is(err, os.ErrDeadlineExceeded):
		return fmt.Errorf("it wasn't ready after %v", sharedReady)
	case err != nil:
		return errors.New("it ended before it was ready")
	case strings.TrimSpace(build) != version.Version:
		return errors.New("it's another build")
	}
	p.control.SetReadDeadline(time.Time{})
	return nil
}

// give passes p a session, and is the line its calls come down.
func (p *sharedProgram) give(small net.Conn, s toolrelay.Session, late time.Time) (*net.UnixConn, error) {
	line, its, err := fdpass.Pair()
	if err != nil {
		return nil, err
	}
	defer its.Close() // not before p has it (see fdpass)
	p.giving.Lock()
	p.control.SetWriteDeadline(late)
	err = fdpass.Send(p.control, small, its)
	p.giving.Unlock()
	line.SetDeadline(late)
	// This end's copy of its keeps line open, so the program ending doesn't show on it.
	taken := make(chan struct{})
	defer close(taken)
	go func() {
		select {
		case <-p.gone:
			line.Close()
		case <-taken:
		}
	}()
	if err == nil {
		err = json.NewEncoder(line).Encode(s)
	}
	if err == nil {
		_, err = io.ReadFull(line, make([]byte, 1))
	}
	if err != nil {
		line.Close()
		return nil, err
	}
	line.SetDeadline(time.Time{})
	return line, nil
}

// crashLines is how much of what the program says as it crashes is logged.
const crashLines = 100

// logShared puts what the program says in the log until it ends. A crash's own words
// are left out, as they can have some of a call in them, except Go's.
func logShared(from io.Reader) {
	in := bufio.NewReader(from)
	skipping, left := false, -1 // no limit until it crashes
	for {
		line, err := in.ReadString('\n')
		line = strings.TrimRight(line, "\n")
		said := strings.TrimLeft(line, "\t") // one during another is set in
		says := strings.HasPrefix(said, "panic: ")
		switch {
		case says && !strings.HasPrefix(said, "panic: runtime error: "):
			line, skipping, left = "panic (what it said is left out)", true, crashLines
		case says || strings.HasPrefix(line, "fatal error: "):
			left = crashLines
		case strings.HasPrefix(line, "goroutine "):
			skipping = false
		case skipping:
			line = ""
		}
		if line != "" && left != 0 {
			log.Printf("server: shared tools: %s", line)
			left--
		}
		if err != nil {
			return
		}
	}
}
