package server

// This file holds a project to its budget: once the week's usage reaches what
// the user set, its sessions finish up and stop, or stop at once. The user set
// it, so it counts as asked for, whatever InOut's own token use is set to.
// Checking it costs nothing. The figure is the whole account's (see usage.go).

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/work"
	uv "github.com/charmbracelet/ultraviolet"
)

const (
	budgetName = "weekBudget"
	budgetHow  = "weekBudgetStop"
	// budgetClose is how many points before the budget sessions are asked to
	// finish up, so the step they're on ends near it.
	budgetClose = 2
	// escWait is how long esc is given to stop a Claude before it's sent once
	// more: with vim keys on, the first only leaves insert mode.
	escWait = 2 * time.Second
)

// budgetStop is a project stopped by its budget: in the week that Resets, with
// Week gone. Lifted says the user has let it carry on since.
type budgetStop struct {
	Resets int64   `json:"resets"`
	Week   float64 `json:"week"`
	Budget int     `json:"budget"`
	Lifted bool    `json:"lifted,omitempty"`
	At     int64   `json:"at,omitempty"` // when it was stopped, in unix nanoseconds
}

// budgets is each project's budget, as it was last looked at, and those that
// were stopped, by project id.
type budgets struct {
	ready    atomic.Bool // every tab is back after a start, so none is missed
	checking sync.Mutex  // one look at a time
	mu       sync.Mutex
	set      map[string]int
	stops    map[string]budgetStop
	seen     bool // there was a figure at the last look, for checking to guard
}

// budgetAt is the week's usage at which a project with budget n is stopped.
func budgetAt(n int, finish bool) float64 {
	if finish && n > budgetClose {
		return float64(n - budgetClose)
	}
	return float64(n)
}

// checkBudgets stops each project whose budget the week has reached, and lets
// one carry on whose budget was raised or taken away. It reads files, so never
// call it with a lock held or while a window waits.
func (s *Server) checkBudgets() {
	b := &s.budgets
	if !b.ready.Load() || s.work == nil {
		return
	}
	b.checking.Lock()
	defer b.checking.Unlock()
	u, unseen := s.usageNow()
	changed := b.seen != (unseen == "") // the windows say whether there's one
	b.seen = unseen == ""
	for _, p := range s.work.List() {
		if p.Archived {
			continue
		}
		set := s.projectSettings(p.ID)
		n, _, unsure := ownNumber(set, budgetName)
		if unsure {
			continue // a mistake in its file doesn't lift the budget it had
		}
		how, _ := set.OwnText(budgetHow)
		finish := how != "now"

		b.mu.Lock()
		if b.set == nil {
			b.set, b.stops = map[string]int{}, orEmpty(b.stops)
		}
		changed = changed || b.set[p.ID] != n
		b.set[p.ID] = n
		st, stopped := b.stops[p.ID]
		on, stop := false, false
		switch {
		case n == 0:
			on = stopped && !st.Lifted
			delete(b.stops, p.ID)
		case unseen != "":
		default:
			reached := u.Week >= budgetAt(n, finish)
			switch {
			case stopped && !sameWeek(st.Resets, u.Resets):
				// The sessions stay stopped until the user says, but the new
				// week has a budget of its own.
				delete(b.stops, p.ID)
				changed, stop = true, reached
			case stopped && st.Lifted:
				stop = reached && n != st.Budget // set anew since
			case stopped && !reached && n > st.Budget:
				// Raised. Only that starts them: a change to how it stops
				// doesn't.
				on = true
				delete(b.stops, p.ID)
			default:
				stop = reached && !stopped
			}
			if stop {
				b.stops[p.ID] = budgetStop{Resets: u.Resets, Week: u.Week, Budget: n, At: s.now().UnixNano()}
			} else if stopped && reached && !st.Lifted {
				st.Week, st.Budget = u.Week, n
				changed = changed || b.stops[p.ID] != st
				b.stops[p.ID] = st
			}
		}
		b.mu.Unlock()
		changed = changed || on || stop
		in := func(id string) bool { return id == p.ID }
		switch {
		case stop && finish:
			s.finishAsk(in, false)
		case stop:
			s.stopAtOnce(in)
		case on:
			s.finishLet(in)
		}
		if stop {
			// A turn that ended before its session could be asked was over when
			// the project was stopped.
			b.mu.Lock()
			if st, ok := b.stops[p.ID]; ok {
				st.At = s.now().UnixNano()
				b.stops[p.ID] = st
			}
			b.mu.Unlock()
			does := "has stopped"
			if finish {
				does = "is stopping" // they've been asked, and finish the step they're on
			}
			s.toast(fmt.Sprintf("%s %s: the week is at %d%%, and its budget is %d%%", p.Name, does, int(u.Week), n))
		}
	}
	if changed {
		s.saveUsage()
		s.sendTabsTo(s.windows())
	}
}

func orEmpty(m map[string]budgetStop) map[string]budgetStop {
	if m == nil {
		return map[string]budgetStop{}
	}
	return m
}

// budgetSays is what a project's budget has done, "" for nothing: for its
// sessions and the project itself. It reads no file.
func (s *Server) budgetSays(project string) string {
	u, unseen := s.usageNow()
	b := &s.budgets
	b.mu.Lock()
	defer b.mu.Unlock()
	st, stopped := b.stops[project]
	switch {
	case b.set[project] == 0:
		return ""
	case unseen != "":
		return fmt.Sprintf("Budget of %d%% of account usage: InOut can't see your usage yet", b.set[project])
	case !stopped || st.Lifted || !sameWeek(st.Resets, u.Resets):
		return ""
	case u.Week < float64(st.Budget):
		return fmt.Sprintf("The week is at %d%%. Stopping for your budget of %d%%.", int(u.Week), st.Budget)
	}
	return fmt.Sprintf("The week is at %d%%. Stopped by your budget.", int(u.Week))
}

// liftBudgets notes that the user has let the sessions in projects carry on, so
// this week's budget doesn't stop them again.
func (s *Server) liftBudgets(in func(project string) bool) {
	b := &s.budgets
	b.mu.Lock()
	any := false
	for id, st := range b.stops {
		if !st.Lifted && (in == nil || in(id)) {
			st.Lifted, any = true, true
			b.stops[id] = st
		}
	}
	b.mu.Unlock()
	if any {
		go func() {
			s.saveUsage()
			s.sendTabsTo(s.windows())
		}()
	}
}

// stopAtOnce pauses the working sessions of the projects that in is true of, as
// esc does. One with a question up is left, as esc would answer it.
func (s *Server) stopAtOnce(in func(project string) bool) {
	for _, id := range s.finishAsk(in, true) {
		go s.pressEsc(id)
	}
}

func (s *Server) pressEsc(id string) {
	for range 2 {
		working := func() bool {
			t := s.tabs.Get(id)
			return t != nil && s.up(id) && finishDoes(t.Record, false) == protocol.FinishWorking && !asking(t)
		}
		if !working() {
			return
		}
		s.input(id, "esc", func(in *tabInput) {
			if working() {
				in.withTerm(s, func(tm *term.Term) { tm.SendKey(uv.Key{Code: uv.KeyEscape}) })
			}
		})
		select {
		case <-s.done:
			return
		case <-time.After(escWait):
		}
	}
}

// budgetWould is what checkBudgets would do in project once its budget is to, 0
// for none, and finish that sessions finish up first: stop those working now, or
// let those it has stopped carry on. unsure is that there's no usage to tell by,
// so it may stop them.
func (s *Server) budgetWould(project string, to int, finish bool) (stops, starts, unsure bool) {
	u, unseen := s.usageNow()
	now := s.now().Unix()
	s.budgets.mu.Lock()
	defer s.budgets.mu.Unlock()
	st, stopped := s.budgets.stops[project]
	if to == 0 {
		return false, stopped && !st.Lifted, false
	}
	if unseen != "" {
		return false, false, !stopped || st.Lifted || now >= st.Resets
	}
	reached := u.Week >= budgetAt(to, finish)
	switch {
	case !stopped || !sameWeek(st.Resets, u.Resets):
		return reached, false, false
	case st.Lifted:
		return reached && to != st.Budget, false, false
	}
	return false, !reached && to > st.Budget, false
}

// askBudget puts an agent's change to p's budget to the user when it spends more
// of their usage, which raising it or taking it away does, or can stop their
// sessions: a first one, one that stops them now, and any change to how it
// stops. to is the new budget, 0 for none, and finish that sessions finish up
// first. The error is why it isn't to go ahead.
func (s *Server) askBudget(ask asker, p work.Project, to int, finish bool) error {
	was, wasFinish := s.budgetSet(p.ID)
	u, unseen := s.usageNow()
	stops, starts, unsure := s.budgetWould(p.ID, to, finish)
	stay := !stops && !starts && to != 0 && unseen == "" && u.Week >= budgetAt(to, finish)
	var q questionArgs
	switch {
	case was == to && !starts && (finish == wasFinish || to == 0):
		return nil
	case was == 0 && to == 0: // one the user wrote that can't be read
		q = questionArgs{Title: fmt.Sprintf("Take away the budget of %s?", claude.OneLine(p.Name)), Yes: "take it away",
			Body: "Its budget isn't a number, so InOut can't follow it. This clears it, and no budget would stop its sessions."}
	case was == 0:
		q = questionArgs{Title: fmt.Sprintf("Give %s a budget of %d%% of weekly usage?", claude.OneLine(p.Name), to), Yes: "set it",
			Body: fmt.Sprintf("Its sessions stop once %d%% of your weekly Claude usage is gone.", to)}
	case to == 0:
		q = questionArgs{Title: fmt.Sprintf("Take away the budget of %s?", claude.OneLine(p.Name)), Yes: "take it away",
			Body: fmt.Sprintf("Its sessions stop at %d%% of weekly usage now. They would go on until your usage runs out.", was)}
	case to > was:
		q = questionArgs{Title: fmt.Sprintf("Raise the budget of %s to %d%%?", claude.OneLine(p.Name), to), Yes: "raise it",
			Body: fmt.Sprintf("Its sessions stop at %d%% of weekly usage now. They would go on until %d%%.", was, to)}
		if stops || stay {
			q.Body = fmt.Sprintf("Its sessions stop at %d%% of weekly usage now. They would stop at %d%%.", was, to)
		}
	case to == was:
		q = questionArgs{Title: fmt.Sprintf("Change how the budget of %s stops its sessions?", claude.OneLine(p.Name)), Yes: "change it",
			Body: fmt.Sprintf("They stop at %d%% of weekly usage", to) + map[bool]string{true: ".", false: map[bool]string{
				true:  " now, each finishing its step and committing first. After a yes:",
				false: " now, each paused where it is. After a yes:"}[wasFinish]}[finish == wasFinish]}
	case !stops && !unsure:
		return nil // lower, and it stops nothing now
	default:
		q = questionArgs{Title: fmt.Sprintf("Lower the budget of %s to %d%%?", claude.OneLine(p.Name), to), Yes: "lower it",
			Body: fmt.Sprintf("Its sessions stop at %d%% of weekly usage now. They would stop at %d%%.", was, to)}
	}
	switch {
	case to == 0:
	case finish && to > budgetClose:
		q.Body += fmt.Sprintf(" From %d%% each finishes its step, commits and leaves a file saying where it got to.", to-budgetClose)
	case finish:
		q.Body += " Each finishes its step, commits and leaves a file saying where it got to."
	default:
		q.Body += " Each is paused where it is, as esc does."
	}
	switch {
	case starts:
		q.Body += " Those it has stopped carry on, but not any you stopped yourself."
	case stops:
		q.Body += fmt.Sprintf(" The week is at %d%%, so those working now stop straight away.", int(u.Week))
	case unsure:
		q.Body += " InOut can't see your usage yet, so that may be straight away."
	case stay && to > was:
		q.Body += fmt.Sprintf(" The week is at %d%%, so those it has stopped stay stopped.", int(u.Week))
	}
	switch answer, err := ask(q); {
	case err != nil:
		return err
	case answer == askNobody:
		return errors.New("InOut's window has to be open, as only the user can say yes to this, there")
	case answer == askLate:
		return errors.New("nobody answered in InOut's window, so nothing was changed")
	case answer != askYes:
		return errors.New("the user said no, so nothing was changed")
	}
	// The answer can take minutes, and was to what the question said.
	if now, nowFinish := s.budgetSet(p.ID); now != was || nowFinish != wasFinish {
		return errors.New("the budget changed while the user was being asked, so nothing was done: read it again")
	}
	return nil
}

// budgetSet is project's budget, 0 for none, and whether its sessions finish up
// first.
func (s *Server) budgetSet(project string) (n int, finish bool) {
	set := s.projectSettings(project)
	n, _ = set.OwnNumber(budgetName)
	how, _ := set.OwnText(budgetHow)
	return n, how != "now"
}

// askBudgetChange is askBudget for a change to p's setting called name, to text
// or for an undo raw. Any other setting, and a value that setting it refuses,
// isn't asked about.
func (s *Server) askBudgetChange(ask asker, p work.Project, name string, text *string, raw json.RawMessage) error {
	to, finish := s.budgetSet(p.ID)
	switch {
	case strings.EqualFold(name, budgetName):
		n, ok := budgetTo(text, raw)
		if !ok || n < 0 || n > 100 {
			return nil
		}
		to = n
	case strings.EqualFold(name, budgetHow):
		how := ""
		if text != nil {
			v, err := settings.ParseProject(name, *text)
			if err != nil {
				return nil
			}
			how, _ = v.(string)
		} else if len(raw) > 0 && json.Unmarshal(raw, &how) != nil {
			return nil
		}
		finish = how != "now"
	case strings.EqualFold(name, whenStuckName):
		return s.askWhenStuck(ask, p, text, raw)
	default:
		return nil
	}
	return s.askBudget(ask, p, to, finish)
}

func (s *Server) budgetStopped(project string) bool {
	_, stopped := s.budgetStoppedAt(project)
	return stopped
}

// budgetStoppedAt is budgetStopped, and when that was.
func (s *Server) budgetStoppedAt(project string) (at time.Time, stopped bool) {
	now := s.now().Unix()
	s.budgets.mu.Lock()
	defer s.budgets.mu.Unlock()
	st, stopped := s.budgets.stops[project]
	// With every session stopped nothing gives the new week's first figure, so
	// the old week's end is what ends it.
	return time.Unix(0, st.At), stopped && !st.Lifted && now < st.Resets
}

// budgetTo is the budget that text, or for an undo raw, asks for. ok is false
// for one that isn't a number, which setting it refuses.
func budgetTo(text *string, raw json.RawMessage) (n int, ok bool) {
	if text != nil {
		n, err := strconv.Atoi(strings.TrimSpace(*text))
		return n, err == nil
	}
	if len(raw) == 0 || string(raw) == "null" {
		return 0, true
	}
	err := json.Unmarshal(raw, &n)
	return n, err == nil
}

// ofProject is in for a tab's record, every one when in is nil.
func ofProject(in func(project string) bool, r store.TabRecord) bool {
	return in == nil || r.ProjectID != "" && in(r.ProjectID)
}
