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
}

// usageKept is the last figure, in memory and in its file.
type usageKept struct {
	mu     sync.Mutex
	last   weekUsage
	five   int64 // when the five hours that are running reset, 0 for not known
	saving sync.Mutex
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
func (s *Server) usageGiven(_ string, raw json.RawMessage) (any, error) {
	var given struct {
		weekUsage
		Five int64 `json:"fiveResets"`
	}
	if err := json.Unmarshal(raw, &given); err != nil {
		return nil, err
	}
	u, now := given.weekUsage, s.now()
	s.fiveGiven(given.Five, now)
	if given.Five != 0 && u == (weekUsage{}) {
		return "ok", nil // either limit can be missing
	}
	if u.Week < 0 || u.Week > 100 || u.Resets <= now.Unix() || u.Resets > now.Add(8*24*time.Hour).Unix() {
		return nil, errors.New("that isn't a week's usage")
	}
	u.At = now.Unix()
	s.usage.mu.Lock()
	was := s.usage.last
	// An idle session redraws its line with what it heard long ago. A week
	// only goes up, so the most is the newest.
	if same := sameWeek(u.Resets, was.Resets); !same && u.Resets < was.Resets || same && u.Week < was.Week {
		s.usage.mu.Unlock()
		return "ok", nil
	}
	s.usage.last = u
	s.usage.mu.Unlock()
	if u.Week != was.Week || !sameWeek(u.Resets, was.Resets) {
		go func() {
			s.saveUsage()
			s.checkBudgets()
		}()
	}
	return "ok", nil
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
