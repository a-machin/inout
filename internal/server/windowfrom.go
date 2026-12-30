package server

// This file is what a window may do, which goes by where it was opened. What's
// typed and answered in one is taken for the user's, and a program in a tab can
// connect as one does. Outside every tab it's the user's. Opened from a session's
// tab, one a session opened or typed into, or a plugin's, it's refused. In a shell
// the user opened it only shows things, as what an agent left running there can't
// be told from what the user typed. As with ask.go this isn't a wall: a program
// that has cut itself off from its tab looks like one outside them.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
)

// windowMay is what a connection that said hello may do.
type windowMay int

const (
	mayAll     windowMay = iota
	mayShow              // look, and nothing an agent would be asked about or refused
	mayRestart           // restart the server, which the user said yes to, and nothing else
)

// onlyShows is what a window that mayShow is told, on hello and for whatever else
// it asks.
const onlyShows = "This window only shows things, as it's in one of InOut's own tabs. Use a window outside them."

// noWindow is why a program gets no window, for good.
type noWindow struct{ error }

// windowFrom is what a window of process pid's may do, or why it can't have one.
func (s *Server) windowFrom(pid int) (windowMay, error) {
	if err := s.notAWindow(pid); err != nil {
		return 0, noWindow{err}
	}
	id := s.tabOf(pid)
	if id == "" {
		// A program in a tab that isn't back yet after a restart, or is only just
		// starting, isn't outside them.
		held := heldTab(pid)
		if held == "" {
			left, ok := s.leftBy(pid)
			switch {
			case !ok:
				return mayAll, nil
			case left.Own:
				return mayShow, nil
			}
			return 0, noWindow{errLeft} // its tab has closed since notAWindow looked
		}
		for until := time.Now().Add(hookReturnWait); id == "" && time.Now().Before(until); id = s.tabOf(pid) {
			time.Sleep(10 * time.Millisecond)
		}
		if id == "" {
			return 0, fmt.Errorf("this was opened in %s, which InOut hasn't got back yet or is closing, so it can't tell whose it is: try again", s.calledTab(held))
		}
	}
	switch {
	case s.usersShell(id, pid):
		return mayShow, nil
	case s.restarts.agreed(pid):
		return mayRestart, nil
	}
	return 0, noWindow{fmt.Errorf("InOut opened no window here, as this is running in %s, where an agent or a plugin can run things, and only the user has a window. The user can open one outside InOut's tabs", s.calledTab(id))}
}

// heldTab is the tab of this InOut whose holder process pid runs under, by the
// holder's own arguments, "" for none. Unlike tabOf it knows one that isn't up.
func heldTab(pid int) string { return heldUnder(pid, os.Getpid()) }

// heldUnder is heldTab with server as this server's process: what it starts isn't
// in a tab, though the server may be, as a window in one can have started it.
func heldUnder(pid, server int) string {
	if id := heldAbove(pid, server); id != "" {
		return id
	}
	return heldAbove(proc.Session(pid), server) // what started it may have gone
}

// heldAbove looks up from pid as far as server.
func heldAbove(pid, server int) string {
	for ; pid > 1 && pid != server; pid = proc.Parent(pid) {
		if args := proc.Args(pid); isHolder(args) && argAfter(args, "--server-socket") == paths.Socket() {
			return argAfter(args, "--id")
		}
	}
	return ""
}

// isHolder is whether a program run with args holds a tab, of whichever InOut.
func isHolder(args []string) bool {
	return len(args) > 1 && args[1] == "hold" && strings.HasPrefix(filepath.Base(args[0]), "inout")
}

// notOutside is why process pid isn't taken for the user's though it's in no tab,
// nil when it is or it's in one.
func (s *Server) notOutside(pid int) error {
	if s.tabOf(pid) != "" || heldTab(pid) != "" {
		return nil
	}
	if startedByInOut(pid) {
		return errors.New("InOut itself started this program, for a session or for something of its own, so it isn't taken for the user's and nothing was done")
	}
	if left, ok := s.leftBy(pid); ok && !left.Own {
		return errLeft
	}
	return nil
}

var errLeft = errors.New("this program was left running by a tab that has closed, or by InOut before it restarted, where an agent or a plugin could run things, so it isn't taken for the user's and nothing was done")

func argAfter(args []string, flag string) string {
	if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

// shows is whether a window that mayShow may send m. What isn't here is refused,
// a message added later too.
func shows(m protocol.Message) bool {
	switch m.Type {
	case protocol.TypeHello, protocol.TypeShow, protocol.TypeActive, protocol.TypeHistory, protocol.TypeNotifications,
		protocol.TypeClosedTabs, protocol.TypeFind, protocol.TypeAgents, protocol.TypePoints, protocol.TypeRecord,
		protocol.TypeForumAll, protocol.TypeProject, protocol.TypeNext, protocol.TypePrevious, protocol.TypeGoToNumber:
		return true
	case protocol.TypeFinished:
		return len(m.Finished) == 0 // else it closes them
	}
	return false
}

// unasked is whether a window sends m without the user having done anything, so
// there's nobody to tell that it was refused.
func unasked(m protocol.Message) bool {
	return m.Type == protocol.TypeForumSeen ||
		m.Type == protocol.TypeMouse && m.Mouse != nil && m.Mouse.Kind == protocol.MouseMotion && m.Mouse.Button == 0
}

// agreedRestarts is the programs the user said may restart InOut: inout restart
// and inout update ask, and then connect as a window does to have it done.
type agreedRestarts struct {
	mu   sync.Mutex
	pids map[int]int64 // when each started, so another with the same pid isn't it
}

func (a *agreedRestarts) agree(pid int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pids == nil {
		a.pids = map[int]int64{}
	}
	for old, started := range a.pids {
		if startedAt(old) != started {
			delete(a.pids, old)
		}
	}
	if started := startedAt(pid); started != 0 {
		a.pids[pid] = started
	}
}

func (a *agreedRestarts) agreed(pid int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	started, ok := a.pids[pid]
	return ok && started == startedAt(pid)
}

// noteRestart remembers that the user agreed to a restart, when that's what
// process pid asked in a and they did. A program can say what it likes of the
// folders it changes, or that it's in a plugin's page where they pressed the
// key, so neither of those counts.
func (s *Server) noteRestart(pid int, claimed string, a questionArgs, answer string) {
	if !slices.Contains(protocol.RestartQuestions, a.Title) || a.Page != "" {
		return
	}
	if answer == askYes || answer == askOwn && s.usersOwn(pid, claimed, nil) {
		s.restarts.agree(pid)
	}
}

// usersWindows is the windows the user does things in: not one that only shows
// things, which makes nothing count as seen, in use or somewhere to ask.
func (s *Server) usersWindows() []*client {
	return slices.DeleteFunc(s.windows(), func(c *client) bool { return c.may() != mayAll })
}

// may is what the connection may do as a window.
func (c *client) may() windowMay {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mayDo
}

// refusedAsWindow answers m when the connection may not have it done, and is
// whether it did.
func (c *client) refusedAsWindow(m protocol.Message) bool {
	may := c.may()
	if may == mayAll || m.Type == protocol.TypeHello || may == mayShow && shows(m) {
		return false
	}
	if m.Type == protocol.TypeRestart && c.srv.restarts.agreed(peerPID(c.conn)) {
		return false
	}
	if !unasked(m) {
		c.fail(m.ID, onlyShows)
	}
	return true
}

// refuseHello tells a program why it gets no window. Written here rather than
// queued: the client is dropped next, and this is the only way it learns why.
func (c *client) refuseHello(id string, err error) {
	c.conn.SetWriteDeadline(time.Now().Add(time.Second))
	c.enc.Send(protocol.Message{Type: protocol.TypeError, ID: id, Text: err.Error(), NoWindow: errors.As(err, new(noWindow))})
}
