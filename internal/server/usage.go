package server

// This file is how much of the week's usage is gone, which Claude Code gives
// its status line and a status line script passes on with inout usage. It's the
// whole account's, not a project's.

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// weekUsage is the last figure InOut was given: Week in percent, when the week
// Resets (unix seconds), and when it came.
type weekUsage struct {
	Week   float64 `json:"week"`
	Resets int64   `json:"resets"`
	At     int64   `json:"at"`
	Rose   int64   `json:"rose,omitempty"` // when Week last went up
}

// usageKept is the last figure, in memory and in its file.
type usageKept struct {
	mu     sync.Mutex
	last   weekUsage
	five   int64 // when the five hours that are running reset, 0 for not known
	saving sync.Mutex
	// gave is what each tab last gave, to tell a session that has gone over to
	// another account from an idle one still giving what it heard before.
	gave map[string]weekUsage
}

// savedUsage is the file: the last figure, and the projects it stopped.
type savedUsage struct {
	weekUsage
	Five  int64                 `json:"five,omitempty"`
	Stops map[string]budgetStop `json:"stops,omitempty"`
}

// sameWeek reports whether two times a week resets at are one week's: they can
// be some seconds apart.
func sameWeek(a, b int64) bool { return max(a, b)-min(a, b) < int64(time.Hour/time.Second) }

func usageFile() string { return filepath.Join(paths.StateDir(), "usage.json") }

// loadUsage reads what the last server kept.
func (s *Server) loadUsage() {
	b, err := os.ReadFile(usageFile())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var u savedUsage
	if err == nil {
		err = json.Unmarshal(b, &u)
	}
	if err != nil {
		log.Printf("server: the week's usage can't be read, so it's unknown until it's next given: %v", err)
		return
	}
	s.usage.mu.Lock()
	s.usage.last, s.usage.five = u.weekUsage, u.Five
	s.usage.mu.Unlock()
	s.budgets.mu.Lock()
	s.budgets.stops = u.Stops
	s.budgets.mu.Unlock()
}

// usageNow is the figure for the week it is now. Without one, why says what's
// missing, to follow "InOut can't see your usage yet: ".
func (s *Server) usageNow() (u weekUsage, why string) {
	now := s.now()
	s.usage.mu.Lock()
	u = s.usage.last
	s.usage.mu.Unlock()
	switch {
	case u.At == 0:
		return u, "your status line script doesn't run inout usage, or no session has replied since it did"
	case now.Unix() >= u.Resets:
		return weekUsage{}, "the last figure is from a week that has ended, and no session has replied since"
	}
	return u, ""
}

// usageGiven is the usage call: a figure from a session's status line.
func (s *Server) usageGiven(tab string, raw json.RawMessage) (any, error) {
	var given struct {
		weekUsage
		Five int64 `json:"fiveResets"`
	}
	if err := json.Unmarshal(raw, &given); err != nil {
		return nil, err
	}
	u, now := given.weekUsage, s.now()
	if given.Five != 0 && u == (weekUsage{}) {
		s.fiveGiven(given.Five, now)
		return "ok", nil // either limit can be missing
	}
	if u.Week < 0 || u.Week > 100 || u.Resets <= now.Unix() || u.Resets > now.Add(8*24*time.Hour).Unix() {
		return nil, errors.New("that isn't a week's usage")
	}
	u.At, u.Rose = now.Unix(), now.Unix()
	s.usage.mu.Lock()
	was := s.usage.last
	before := s.usage.gave[tab]
	if tab != "" {
		if s.usage.gave == nil {
			s.usage.gave = map[string]weekUsage{}
		}
		s.usage.gave[tab] = u
	}
	same, over := sameWeek(u.Resets, was.Resets), now.Unix() >= was.Resets
	switch {
	case same && u.Week < was.Week:
		// An idle session redraws its line with what it heard long ago. A week
		// only goes up, so the most is the newest.
		s.usage.mu.Unlock()
		s.fiveGiven(given.Five, now)
		return "ok", nil
	case same && u.Week == was.Week:
		u.Rose = was.Rose
	case !same && !over && !otherAccount(tab, u, before, was, now):
		s.usage.mu.Unlock()
		return "ok", nil
	}
	if !same && !over {
		s.usage.five = 0 // the other account's
	}
	s.usage.last = u
	s.usage.mu.Unlock()
	s.fiveGiven(given.Five, now)
	if u.Week != was.Week || !sameWeek(u.Resets, was.Resets) {
		go func() {
			s.saveUsage()
			s.checkBudgets()
		}()
	}
	return "ok", nil
}

// accountQuiet is how long the week's figure has to stay the same before
// another account's that's going up takes its place.
const accountQuiet = time.Hour

// otherAccount reports whether u, for another week than was, which is still
// running, is to count from now on: the user has signed in to another account.
// before is what tab gave last. Either tab gave was's week and has changed, or
// its figure is going up while was hasn't for an hour, which one that was
// opened since needs. An idle one's stays the same, and two accounts at work at
// once don't take turns.
func otherAccount(tab string, u, before, was weekUsage, now time.Time) bool {
	if tab == "" {
		return u.Resets > was.Resets // there's no telling whose it is
	}
	if before.At == 0 {
		return false
	}
	if sameWeek(before.Resets, u.Resets) {
		return u.Week > before.Week && now.Sub(time.Unix(was.Rose, 0)) >= accountQuiet
	}
	return now.Unix() < before.Resets && sameWeek(before.Resets, was.Resets)
}

// fiveGiven is told when the five hours reset, 0 for not known. An idle session
// may give one that's over, or from before.
func (s *Server) fiveGiven(resets int64, now time.Time) {
	if resets <= now.Unix() || resets > now.Add(6*time.Hour).Unix() {
		return
	}
	s.usage.mu.Lock()
	later := resets > s.usage.five
	if later {
		s.usage.five = resets
	}
	s.usage.mu.Unlock()
	if later {
		go s.saveUsage()
	}
}

func (s *Server) saveUsage() {
	s.usage.saving.Lock()
	defer s.usage.saving.Unlock()
	s.usage.mu.Lock()
	kept := savedUsage{weekUsage: s.usage.last, Five: s.usage.five}
	s.usage.mu.Unlock()
	s.budgets.mu.Lock()
	kept.Stops = s.budgets.stops
	b, err := json.Marshal(kept)
	s.budgets.mu.Unlock()
	if err == nil {
		err = store.WriteFile(usageFile(), b)
	}
	if err != nil {
		log.Printf("server: can't save the week's usage: %v", err)
	}
}
