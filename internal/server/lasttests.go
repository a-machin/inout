package server

// This file is what's known of the tests that failed in a tab, which
// scripts/test says when a run of it there ends (scripts/testkeep).

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/AaronMachin/inout/internal/stage"
	"github.com/AaronMachin/inout/internal/store"
)

// testsArgs is what the tests op is sent: the line, "" when none failed
// and nil to leave the last one, and what the run was of, nil when it says
// nothing of the files.
type testsArgs struct {
	Text *string    `json:"text"`
	Run  *stage.Run `json:"run"`
}

func (s *Server) registerTests() {
	s.calls["tests"] = func(caller string, raw json.RawMessage) (any, error) {
		var a testsArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if a.Run != nil && caller != "" { // it's of the worktree, so also when its tab has closed
			s.keepRun(*a.Run)
		}
		// A failure one of those didn't get would leave its last pass standing.
		if a.Run != nil && (a.Run.Failing > 0 || a.Run.Broke) && s.tabs.anyReturning() {
			return nil, errors.New("InOut is bringing its tabs back: try again") // testkeep looks for the last two words
		}
		if s.tabs.Get(caller) == nil {
			return nil, errors.New("the results of tests have to come from an InOut tab")
		}
		if a.Text != nil {
			line, at := shownText(*a.Text), time.Now().Unix()
			if line == "" {
				at = 0
			}
			s.tabs.update(caller, func(r *store.TabRecord) bool {
				changed := r.Tests != line || r.TestsAt != at
				r.Tests, r.TestsAt = line, at
				return changed
			})
		}
		return "kept", nil
	}
}

// keepRun gives a run of tests to every session in the worktree it ran in, as a
// failure another tab saw there is of the same files.
func (s *Server) keepRun(run stage.Run) {
	for _, t := range s.tabs.List() {
		if !hasStage(t.Record) || run.Root == "" || stage.Worktree(t.Record.Cwd) != run.Root {
			continue
		}
		s.tabs.update(t.Record.ID, func(r *store.TabRecord) bool {
			if r.TestRun != nil && *r.TestRun == run {
				return false
			}
			r.TestRun = &run
			return true
		})
		s.stages.look(t.Record.ID)
	}
}
