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
// told. Tests shorten the first.
var sharedReady = 10 * time.Second

const sharedWait = toolrelay.AnswerWait - 8*time.Second

// Once the program has ended by itself, or not started, sharedEnds times within
// sharedWithin it isn't started again, and each session runs its own tools.
const (
	sharedEnds   = 3
	sharedWithin = 10 * time.Minute
)

var errNoShare = errors.New(toolrelay.NoShare)

type sharedTools struct {
	stop chan struct{} // closed as the server stops

	mu    sync.Mutex
	now   *sharedProgram // nil while there's none
	ended []time.Time    // when each that ended by itself did
	off   bool           // it isn't tried again
}

// sharedProgram is one run of it, from before it's started until it has gone.
type sharedProgram struct {
	ready chan struct{} // closed once it takes sessions, or won't
	gone  chan struct{} // closed once it has ended, and another can be started
	err   error         // why it won't, set before ready is closed

	giving  sync.Mutex
	control *net.UnixConn
}

func newSharedTools() *sharedTools { return &sharedTools{stop: make(chan struct{})} }

// take gives the program a session, whose small program is on the other end of
// small, and is the line its calls come down. It starts the program if there's none.
func (t *sharedTools) take(small net.Conn, s toolrelay.Session) (*net.UnixConn, error) {
	late := time.Now().Add(sharedWait)
	for {
		p, err := t.program(late)
		if err != nil {
			return nil, err
		}
		line, err := p.give(small, s, late)
		if err == nil {
			return line, nil
		}
		// It may have ended a moment ago, when the next is the one to have.
		select {
		case <-p.gone:
		case <-t.stop:
			return nil, errStopping
		case <-time.After(time.Until(late)):
			log.Printf("server: the shared tools program didn't take a session, so that one runs its own: %v", err)
			return nil, errNoShare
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
	if t.off {
		t.mu.Unlock()
		return nil, errNoShare
	}
	p := t.now
	if p == nil {
		p = &sharedProgram{ready: make(chan struct{}), gone: make(chan struct{})}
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
	running, err := p.start(t.stop)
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
		// It says nothing more, so a read ends when it lets go of its end.
		let := make(chan struct{})
		go func() { io.Copy(io.Discard, p.control); close(let) }()
		select {
		case <-running.Exited:
		case <-let:
		case <-t.stop:
		}
		syscall.Kill(running.Pid, syscall.SIGKILL) // still this server's child
		<-running.Exited
		p.control.Close()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.now = nil
	select {
	case <-t.stop:
		return
	default:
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

// end ends the program with the server.
func (t *sharedTools) end() {
	t.mu.Lock()
	select {
	case <-t.stop:
	default:
		close(t.stop)
	}
	p := t.now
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
		says := strings.HasPrefix(line, "panic: ")
		switch {
		case says && !strings.HasPrefix(line, "panic: runtime error: "):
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
