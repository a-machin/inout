package server

// This file is "Carry on at...": the stopped sessions of a project, or every
// one, start again at a time the user picked. They're started as "Carry on
// stopped sessions" and Finish up and stop's page do it. A budget isn't lifted.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/timetext"
)

const (
	// carryLook is how often the clock is looked at while a time is set. A
	// timer would stand still while the Mac sleeps.
	carryLook = 10 * time.Second
	// carrySettle is how long Claudes that have just been brought back are
	// given to draw their prompts, when the time went by meanwhile.
	carrySettle = 30 * time.Second
	// carryLate is how long after its time one is said to be late.
	carryLate = 10 * time.Minute
)

// carrying is when sessions carry on, unix seconds by project, "" for all.
type carrying struct {
	mu      sync.Mutex
	at      map[string]int64
	ready   bool // the tabs are back
	looking bool // a goroutine is at the clock

	running, saving, sending sync.Mutex
}

// savedCarrying is carrying in its file.
type savedCarrying struct {
	At map[string]int64 `json:"at"`
}

func carryFile() string { return filepath.Join(paths.StateDir(), "carry-on.json") }

func (s *Server) loadCarry() {
	b, err := os.ReadFile(carryFile())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var saved savedCarrying
	if err == nil {
		err = json.Unmarshal(b, &saved)
	}
	if err != nil {
		log.Printf("server: when sessions carry on can't be read, so none will by themselves: %v", err)
		return
	}
	s.carry.mu.Lock()
	s.carry.at = saved.At
	s.carry.mu.Unlock()
}

// saveCarry writes the file, or takes it away with nothing set.
func (s *Server) saveCarry() error {
	c := &s.carry
	c.saving.Lock()
	defer c.saving.Unlock()
	c.mu.Lock()
	n := len(c.at)
	b, err := json.Marshal(savedCarrying{c.at})
	c.mu.Unlock()
	if n == 0 {
		if err := os.Remove(carryFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err != nil {
		return err
	}
	return store.WriteFile(carryFile(), b)
}

// startCarry has the clock looked at from now on: the tabs are back.
func (s *Server) startCarry() {
	c := &s.carry
	now := s.now().Unix()
	c.mu.Lock()
	over := false
	for _, at := range c.at {
		over = over || at <= now
	}
	c.mu.Unlock()
	if over {
		select {
		case <-s.done:
			return
		case <-time.After(carrySettle):
		}
	}
	c.mu.Lock()
	c.ready = true
	c.mu.Unlock()
	s.lookCarry()
}

// lookCarry has a goroutine look at the clock while a time is set.
func (s *Server) lookCarry() {
	c := &s.carry
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.looking || !c.ready || len(c.at) == 0 {
		return
	}
	c.looking = true
	go func() {
		tick := time.NewTicker(carryLook)
		defer tick.Stop()
		for {
			s.checkCarry()
			c.mu.Lock()
			if len(c.at) == 0 {
				c.looking = false
				c.mu.Unlock()
				return
			}
			c.mu.Unlock()
			select {
			case <-s.done:
				return
			case <-tick.C:
			}
		}
	}()
}

// checkCarry starts the sessions whose time has come.
func (s *Server) checkCarry() {
	c := &s.carry
	c.running.Lock()
	defer c.running.Unlock()
	now := s.now()
	c.mu.Lock()
	var due []string
	for project, at := range c.at {
		if at <= now.Unix() {
			due = append(due, project)
		}
	}
	c.mu.Unlock()
	slices.Sort(due)
	slices.Reverse(due) // "" last, so a project due with it is started for itself
	ran := map[string]bool{}
	for _, project := range due {
		if !s.spend.MayWake(spend.CarryOnAt, false) {
			return // stays set, and is looked at again
		}
		in := s.carryScope(project, ran)
		if s.liftsSoon(in, now) {
			continue
		}
		c.mu.Lock()
		at, still := c.at[project]
		if still = still && at <= now.Unix(); still {
			delete(c.at, project)
		}
		c.mu.Unlock()
		if !still {
			continue // changed meanwhile
		}
		if err := s.saveCarry(); err != nil {
			// Left in the file it could run again, so say it and run it now.
			log.Printf("server: can't note that sessions have carried on: %v", err)
		}
		ran[project] = true
		s.sendCarry()
		if text := s.runCarry(project, at, now, in); text != "" {
			s.toastWhenSeen(text)
			s.tellDesktop(project, text)
		}
	}
}

// carryProject is the project r is in: a float's is that of the tab under it.
func (s *Server) carryProject(r store.TabRecord) string {
	if r.FloatOf != "" && r.ProjectID == "" {
		if owner, ok := s.tabs.listedRecord(r.FloatOf); ok {
			return owner.ProjectID
		}
	}
	return r.ProjectID
}

// carryScope is the projects that a time for project is about: itself, or for
// "" the top level and every one with no time of its own, that isn't in ran,
// which have just been started.
func (s *Server) carryScope(project string, ran map[string]bool) func(string) bool {
	if project != "" {
		return func(id string) bool { return id == project }
	}
	s.carry.mu.Lock()
	own := maps.Clone(s.carry.at)
	s.carry.mu.Unlock()
	return func(id string) bool {
		_, has := own[id]
		return id == "" || !has && !ran[id]
	}
}

// liftsSoon reports whether a session of the projects in in is stopped at a
// limit that has just lifted, so Claude may still start it by itself.
func (s *Server) liftsSoon(in func(string) bool, now time.Time) bool {
	return len(s.tabsWhere(func(r store.TabRecord) bool {
		return atLimit(r) && !r.Claude.Lifts.IsZero() && !r.Claude.Lifts.After(now) && !leftAtLimit(r, now) && in(s.carryProject(r))
	})) > 0
}

// budgetHolds is when the week ends whose budget has project stopped, 0 when
// none does at at: a budget from a week that has ended holds nothing.
func (s *Server) budgetHolds(project string, at int64) int64 {
	b := &s.budgets
	b.mu.Lock()
	defer b.mu.Unlock()
	if st, stopped := b.stops[project]; stopped && !st.Lifted && at < st.Resets {
		return st.Resets
	}
	return 0
}

// carryRow reports whether a time for project's sessions starts r: not one the
// user has started, or paused, himself since. f.mu is held.
func (s *Server) carryRow(r *finishRow, in func(string) bool) bool {
	project := r.Project
	if rec, ok := s.tabs.listedRecord(r.Tab); ok {
		project = s.carryProject(rec)
	}
	return !r.His && in(project)
}

// freeWaits has what waits in the projects that in is true of go on, though
// others were asked to stop with them and haven't been let carry on.
func (s *Server) freeWaits(in func(string) bool) {
	ids := []string{""}
	if s.work != nil {
		for _, p := range s.work.List() {
			ids = append(ids, p.ID)
		}
	}
	f := &s.finish
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.rows) == 0 {
		return
	}
	if f.free == nil {
		f.free = map[string]bool{}
	}
	for _, id := range ids {
		if in(id) {
			f.free[id] = true
		}
	}
}

// runCarry starts the sessions of the projects in in, and says how it went, ""
// for a project that's gone. at is when it was for.
func (s *Server) runCarry(project string, at int64, now time.Time, in func(string) bool) string {
	name, held := "", []string{}
	if s.work != nil {
		for _, p := range s.work.List() {
			if p.ID == project {
				if p.Archived {
					return ""
				}
				name = claude.OneLine(p.Name) + ": "
			}
			if !p.Archived && in(p.ID) && s.budgetHolds(p.ID, now.Unix()) != 0 {
				held = append(held, claude.OneLine(p.Name))
			}
		}
	}
	if project != "" && name == "" {
		return ""
	}
	when := time.Unix(at, 0).In(now.Location())
	if project != "" && len(held) > 0 {
		return name + "nothing was started at " + timetext.Time(when) + ", as its budget still has it stopped"
	}
	free := func(id string) bool { return in(id) && s.budgetHolds(id, now.Unix()) == 0 }
	s.freeWaits(free)
	went := s.finishStart(func(r *finishRow) bool { return s.carryRow(r, free) })
	tabs, errs := s.carryOnLeft(func(r store.TabRecord) bool {
		return free(s.carryProject(r)) && !slices.ContainsFunc(went.tabs, func(t *Tab) bool { return t.Record.ID == r.ID })
	})
	went.tabs, went.errs = append(went.tabs, tabs...), append(went.errs, errs...)
	said := ""
	if len(went.tabs) == 0 && went.going == 0 {
		said = "No session was stopped, so none was started"
	} else {
		said = s.saidStarted(went)
	}
	if len(held) > 0 {
		said += ". Left for their budgets: " + strings.Join(held[:min(len(held), namedAtMost)], ", ")
		if n := len(held) - namedAtMost; n > 0 {
			said += fmt.Sprintf(" and %d more", n)
		}
	}
	if now.Sub(when) > carryLate {
		said += ". Late: it was set for " + timetext.Soon(when, now) + ", when InOut was closed or the Mac asleep"
	}
	return name + said
}

// carryTime is the next time that text names after now: 18:00, 6pm, 6:30pm.
func carryTime(text string, now time.Time) (time.Time, bool) {
	text = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(text)), "at ")
	text = strings.ReplaceAll(text, " ", "")
	for _, form := range []string{"15:04", "15.04", "3pm", "3:04pm", "3.04pm"} {
		t, err := time.Parse(form, text)
		if err != nil {
			continue
		}
		at := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		if !at.After(now) {
			at = time.Date(now.Year(), now.Month(), now.Day()+1, t.Hour(), t.Minute(), 0, 0, now.Location())
		}
		return at, true
	}
	return time.Time{}, false
}

// usageBack is when the user's usage comes back for project, and what resets
// then, with no At when InOut doesn't know.
func (s *Server) usageBack(project string) protocol.CarryOffer {
	now := s.now()
	o := protocol.CarryOffer{Project: project}
	if at := s.budgetHolds(project, now.Unix()); project != "" && at != 0 {
		o.At, o.What = at, protocol.CarryWeek
		return o
	}
	in := s.carryScope(project, nil)
	for _, t := range s.tabsWhere(func(r store.TabRecord) bool { return atLimit(r) && in(s.carryProject(r)) }) {
		if lifts := t.Record.Claude.Lifts; lifts.After(now) && lifts.Unix() > o.At {
			o.At, o.What = lifts.Unix(), protocol.CarryLimit
		}
	}
	if o.At != 0 {
		return o
	}
	s.usage.mu.Lock()
	five := s.usage.five
	s.usage.mu.Unlock()
	u, unseen := s.usageNow()
	switch week := unseen == ""; {
	case five > now.Unix() && !(week && u.Week >= 100):
		o.At, o.What = five, protocol.CarryFive
	case week:
		o.At, o.What = u.Resets, protocol.CarryWeek
	}
	return o
}

// carryCount is how many sessions would start if project's time were now.
func (s *Server) carryCount(project string) int {
	in := s.carryScope(project, nil)
	count := map[string]bool{}
	f := &s.finish
	f.mu.Lock()
	for _, r := range f.rows {
		if s.carryRow(r, in) && !r.Quiet && !r.Told.IsZero() && r.Does != protocol.FinishClosed {
			count[r.Tab] = true
		}
	}
	f.mu.Unlock()
	for _, t := range s.tabsWhere(func(r store.TabRecord) bool {
		return (signedOut(r) || atLimit(r) && !r.Claude.Lifts.IsZero()) && in(s.carryProject(r))
	}) {
		count[t.Record.ID] = true
	}
	return len(count)
}

// setCarry does what text asks for project, and says how that went.
func (s *Server) setCarry(project, text string) string {
	name := ""
	if project != "" {
		if name = s.projectName(project); name == "" {
			return "That project is gone"
		}
	}
	c, now := &s.carry, s.now()
	var at time.Time
	switch word := strings.ToLower(strings.TrimSpace(text)); word {
	case "off", "none", "no", "never", "0":
		c.mu.Lock()
		_, was := c.at[project]
		delete(c.at, project)
		c.mu.Unlock()
		if !was {
			return "No time was set"
		}
		said := "Not carrying on by itself any more"
		if err := s.saveCarry(); err != nil {
			said = "It's off, but that couldn't be saved, so it may come back when InOut restarts: " + err.Error()
		}
		s.sendCarry()
		return said
	case "usage", "reset", "when my usage comes back":
		o := s.usageBack(project)
		if o.At == 0 {
			return "InOut can't see when your usage comes back, so give it a time: 18:00 or 6pm"
		}
		at = time.Unix(o.At, 0)
	default:
		t, ok := carryTime(text, now)
		if !ok {
			return "That isn't a time: type 18:00 or 6pm, or off"
		}
		at = t
	}
	c.mu.Lock()
	was, had := c.at[project]
	if c.at == nil {
		c.at = map[string]int64{}
	}
	c.at[project] = at.Unix()
	c.mu.Unlock()
	if err := s.saveCarry(); err != nil {
		c.mu.Lock()
		if delete(c.at, project); had {
			c.at[project] = was
		}
		c.mu.Unlock()
		return "It couldn't be saved, so it isn't set: " + err.Error()
	}
	s.sendCarry()
	s.lookCarry()
	said := "Carrying on at " + timetext.Soon(at, now) + " · "
	if n := s.carryCount(project); n > 0 {
		said += plural(n, "session")
	} else {
		said += "none has stopped yet, and those that have by then start"
	}
	if holds := s.budgetHolds(project, at.Unix()); project != "" && holds != 0 {
		return said + ". But its budget has it stopped until " + timetext.Soon(time.Unix(holds, 0), now) + ", so none starts unless you raise it"
	}
	return said + ". A Mac that's asleep won't wake for it: they start once it's awake"
}

// carryMessage is what the windows are sent.
func (s *Server) carryMessage() protocol.Message {
	s.carry.mu.Lock()
	defer s.carry.mu.Unlock()
	return protocol.Message{Type: protocol.TypeCarryAt, Carry: &protocol.Carry{Set: maps.Clone(s.carry.at)}}
}

func (s *Server) sendCarry() {
	s.carry.sending.Lock()
	defer s.carry.sending.Unlock()
	m := s.carryMessage()
	for _, w := range s.windows() {
		w.send(m)
	}
}

// sendCarryTo sends window c, which has just connected, what is set: with
// nothing set too, as it may have some from before.
func (s *Server) sendCarryTo(c *client) {
	s.carry.sending.Lock()
	defer s.carry.sending.Unlock()
	c.send(s.carryMessage())
}

// carryAt does what a window asks: with no text it's what's offered.
func (c *client) carryAt(project, text string) {
	if strings.TrimSpace(text) != "" {
		c.send(protocol.Message{Type: protocol.TypeInfo, Text: c.srv.setCarry(project, text)})
		return
	}
	o := c.srv.usageBack(project)
	c.srv.carry.sending.Lock()
	defer c.srv.carry.sending.Unlock()
	m := c.srv.carryMessage()
	m.Carry.Offer = &o
	c.send(m)
}
