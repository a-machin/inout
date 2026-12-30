package server

// This file is what a dev server's row in the window does, and how a server is
// ended whose tab InOut can't reach.

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// lostKillAfter is how long a server whose tab is out of reach has to end by
// itself once it's told to, as a holder gives any program.
var lostKillAfter = 3 * time.Second

// devServer does what the user asked in window c of a dev server, and is what
// to tell them. What needs their yes is asked in that window alone.
func (c *client) devServer(m protocol.Message) (string, error) {
	do := map[string]func(devAsk) (devReply, error){"dev-stop": c.srv.stopDev, "dev-restart": c.srv.restartDev}[m.Op]
	if do == nil {
		return "", errors.New("a dev server's row can't do that")
	}
	a, err := c.srv.devFromWindow(m)
	if err != nil {
		return "", err
	}
	reply, err := do(a)
	if errors.As(err, new(needsYes)) {
		var q questionArgs
		if q, err = c.srv.devQuestion(a); err != nil {
			return "", err
		}
		q.in = c
		var answer string
		if answer, err = c.srv.put(q, "", 0, c.ended); err != nil || answer != askYes {
			return "", err // they know of a no: it was them
		}
		seen := q.about.(devSeen)
		a.said = &seen
		reply, err = do(a)
	}
	said, _, _ := strings.Cut(reply.Text, "\n") // the rest is on its row
	return said, err
}

// devFromWindow is what m asks. It's about the checkout the server runs from or
// last ran from, whichever session is open, else the project's own.
func (s *Server) devFromWindow(m protocol.Message) (devAsk, error) {
	a := devAsk{op: m.Op, project: m.Project, user: true, by: "the user", window: true}
	list, err := s.devServers(a.project)
	if err != nil {
		return a, err
	}
	r, had := s.dev.run(a.project, m.Name)
	a.Name = m.Name
	if had {
		a.Name = r.Entry.Name
	}
	var on bool
	if a.entry, on = devservers.Find(list, a.Name); !on {
		if !had || !s.devLive(r) {
			return a, fmt.Errorf("the project has no dev server %s any more", devservers.Quote([]string{a.Name}))
		}
		a.entry = r.Entry // off the list, and it runs
	}
	a.Cwd = cmp.Or(itsCheckout(r.Root), s.devRepo(a.project))
	if a.tree = r.Root; a.tree == "" && a.entry.PerWorktree {
		a.tree = itsCheckout(a.Cwd)
	}
	if !a.entry.PerWorktree && itsCheckout(r.Root) == "" {
		a.tree = ""
	}
	a.key = s.devKeyFor(a, a.entry)
	return a, nil
}

// lostProgram is the program of r, whose tab is held aside, once it's sure to be
// the one InOut started there. A process id can be another program's by now, and
// what's kept of r is a file.
func lostProgram(r devRun) (int, error) {
	pid := r.PID
	if pid <= 1 || r.Began == 0 {
		return 0, errors.New("didn't note which program is its own, as it was started by an older InOut")
	}
	not := func(why string) (int, error) { return 0, fmt.Errorf("process %d %s", pid, why) }
	if !proc.Alive(pid) || !sameStart(startedAt(pid), r.Began) {
		return not("isn't the program it started any more")
	}
	holder := proc.Parent(pid)
	if !holds(holder, r.Tab) {
		return not("isn't held by that tab")
	}
	if !killableProgram(pid, holder) {
		return not("doesn't lead its own group, so others could be ended with it")
	}
	if dir := folderOf(strconv.Itoa(pid)); dir == "" || !sameDir(dir, r.Dir) {
		return not("isn't running in the folder it was started in")
	}
	return pid, nil
}

// holds is whether process pid is the holder of tab id.
func holds(pid int, id string) bool {
	args := proc.Args(pid)
	i := slices.Index(args, "--id")
	return pid > 1 && i > 0 && args[i-1] == "hold" && i+1 < len(args) && args[i+1] == id
}

// endLost ends r's program without its tab, which InOut can't reach, and has the
// tab closed. It looks once more that it's the right one before each signal.
func (s *Server) endLost(a devAsk, r devRun, why string) error {
	holder := proc.Parent(r.PID)
	for i, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGKILL} {
		pid, err := lostProgram(r)
		if err != nil {
			if i > 0 && !lostRuns(r) {
				break // it ended just now
			}
			return fmt.Errorf("InOut can't reach %s's tab, and %w, so nothing more was done", a.Name, err)
		}
		log.Printf("server: tab %s can't be reached: %v to its program, process %d", r.Tab, sig, pid)
		if err := syscall.Kill(-pid, sig); err != nil {
			return fmt.Errorf("%s's program, process %d, couldn't be ended: %w", a.Name, pid, err)
		}
		for late := time.Now().Add(lostKillAfter); lostRuns(r) && time.Now().Before(late); time.Sleep(20 * time.Millisecond) {
		}
		if !lostRuns(r) {
			break
		}
	}
	if lostRuns(r) {
		return fmt.Errorf("%s's program, process %d, hasn't ended", a.Name, r.PID)
	}
	// Its holder goes by itself unless it's stuck, and has nothing left to hold.
	for late := time.Now().Add(lostKillAfter); holds(holder, r.Tab); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(late) {
			syscall.Kill(holder, syscall.SIGKILL)
			break
		}
	}
	s.tabs.closeHeldAside(r.Tab, why)
	s.devEnded(r.Tab, "", "", true)
	return nil
}

func lostRuns(r devRun) bool { return proc.Alive(r.PID) && sameStart(startedAt(r.PID), r.Began) }

func (ts *Tabs) heldAsideRecord(id string) (store.TabRecord, bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	r, ok := ts.heldAside[id]
	return r, ok
}

// closeHeldAside closes a tab held aside whose program has ended.
func (ts *Tabs) closeHeldAside(id, why string) {
	ts.mu.Lock()
	rec, ok := ts.heldAside[id]
	if !ok {
		ts.mu.Unlock()
		return
	}
	delete(ts.heldAside, id)
	rec.ClosingWhy = why
	closed := ts.keepClosingLocked(rec, "")
	ts.mu.Unlock()
	ts.recordClosed(closed)
	ts.markDirty()
	ts.tellEnded(id)
}
