package server

// This file says so in the window when the computer is very short of memory,
// with what would free the most. Rarely: it's no use to be told all day.

import (
	"fmt"
	"log"
	"os"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/machine"
	"github.com/AaronMachin/inout/internal/protocol"
)

const (
	memoryEvery = 10 * time.Second
	// Memory is very short once it has been critical for criticalFor, or
	// swapHard bytes a second have gone in and out of swap for swapFor.
	criticalFor = 30 * time.Second
	swapFor     = time.Minute
	swapHard    = 50e6
	// memoryAgain is the least time between two notices.
	memoryAgain = 4 * time.Hour
	// idleFor is how long a session has sat idle to be offered as one to close.
	idleFor = 2 * time.Hour
)

// shortage watches the readings for memory being very short.
type shortage struct {
	last               machine.Reading
	critical, swapping time.Time // since when it has been, zero when it isn't
	told               time.Time
}

// look takes the next reading and reports whether it's time to say so.
func (w *shortage) look(r machine.Reading) bool {
	in, out := r.Swapping(w.last)
	w.last = r
	since := func(from *time.Time, is bool) time.Duration {
		switch {
		case !is:
			*from = time.Time{}
		case from.IsZero():
			*from = r.At
		default:
			return r.At.Sub(*from)
		}
		return 0
	}
	critical := since(&w.critical, r.Pressure == machine.Critical)
	swapping := since(&w.swapping, in+out >= swapHard)
	if critical < criticalFor && swapping < swapFor || !w.told.IsZero() && r.At.Sub(w.told) < memoryAgain {
		return false
	}
	w.told = r.At
	return true
}

// watchMemory says when memory is very short, until the server stops.
func (s *Server) watchMemory() {
	defer s.wg.Done()
	var w shortage
	tick := time.NewTicker(memoryEvery)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
		}
		if !s.tabs.cfg().MemoryNotice || len(s.windows()) == 0 {
			w = shortage{told: w.told}
			continue
		}
		r, err := machine.Read()
		if err != nil {
			log.Printf("server: the computer's memory can't be read, so there will be no notice when it's short: %v", err)
			return
		}
		if w.look(r) {
			s.sayMemoryShort()
		}
	}
}

// sayMemoryShort shows the notice in every window, with a longer one in the
// notifications.
func (s *Server) sayMemoryShort() {
	list, err := machine.Processes()
	if err != nil {
		log.Printf("server: listing what's running: %v", err)
	}
	brief, whole := memoryText(s.wouldFree(list, machine.Memory))
	s.record(protocol.NotifyInOut, "", whole, "InOut")
	for _, w := range s.windows() {
		w.send(protocol.Message{Type: protocol.TypeToast, Name: "InOut", Text: brief})
	}
}

// freeable is what could be closed to free memory.
type freeable struct {
	idle      int    // sessions idle for idleFor
	idleBytes uint64 // and what they take together
	other     string // the program outside InOut that takes the most
	otherSize uint64
}

// wouldFree works out what could be closed from list, what's running.
func (s *Server) wouldFree(list []machine.Process, memory func(int) (uint64, bool)) freeable {
	parent := map[int]int{}
	for _, p := range list {
		parent[p.PID] = p.Parent
	}
	now := s.clock()
	idle := map[int]bool{} // by root: its holder
	var roots []int
	for _, t := range s.tabs.List() {
		pid := t.Term.ProgramPID()
		root := pid
		if up := parent[pid]; up > 1 && up != os.Getpid() {
			root = up
		}
		if pid == 0 || root == 0 {
			continue
		}
		roots = append(roots, root)
		id := t.Record.ID
		idle[root] = sleepable(t, now, idleFor) && s.mainOf(t.Record.ProjectID) != id && !s.shownInWindow(id)
	}
	inTabs := len(roots)
	// Everything else goes by what the system itself started.
	names := map[int]machine.Process{}
	for _, p := range list {
		if _, ours := idle[p.PID]; p.Parent <= 1 && !ours && p.PID != os.Getpid() && p.PID > 1 {
			roots, names[p.PID] = append(roots, p.PID), p
		}
	}
	sizes := machine.Trees(list, append(roots, os.Getpid()), memory)
	var f freeable
	for i, root := range roots {
		switch size := sizes[root]; {
		case i < inTabs && idle[root]:
			f.idle++
			f.idleBytes += size
		case i >= inTabs && size > f.otherSize:
			f.other, f.otherSize = names[root].FullName(), size
		}
	}
	return f
}

// memoryText is the notice, short enough for a toast's 44 columns, and for the list of
// notifications, where a narrow window shows only the start.
func memoryText(f freeable) (brief, whole string) {
	gb := func(n uint64) string { return fmt.Sprintf("%.1f GB", float64(n)/1e9) }
	switch {
	case f.idle > 0 && f.idleBytes >= f.otherSize:
		tabs, sessions, them := "tabs", fmt.Sprintf("%d sessions idle for two hours or more take", f.idle), "them"
		if f.idle == 1 {
			tabs, sessions, them = "tab", "A session idle for two hours or more takes", "it"
		}
		return fmt.Sprintf("Memory short. %d idle %s: %s", f.idle, tabs, gb(f.idleBytes)),
			fmt.Sprintf("Memory is very short. %s %s. Closing %s would free the most.", sessions, gb(f.idleBytes), them)
	case f.other != "":
		return fmt.Sprintf("Memory short. %s: %s", upperFirst(ansi.Truncate(f.other, 20, "…")), gb(f.otherSize)),
			fmt.Sprintf("Memory is very short. %s takes %s, the most of anything outside InOut.", upperFirst(f.other), gb(f.otherSize))
	}
	return "Memory is very short", "Memory is very short, which can make everything slow."
}

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
