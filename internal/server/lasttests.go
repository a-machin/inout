package server

// This file is what's known of the tests that failed in a tab, which
// scripts/test says when a run of it there ends (scripts/testkeep).

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/AaronMachin/inout/internal/store"
)

// testsArgs is what the tests op is sent: the line, "" when none failed.
type testsArgs struct {
	Text string `json:"text"`
}

func (s *Server) registerTests() {
	s.calls["tests"] = func(caller string, raw json.RawMessage) (any, error) {
		var a testsArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if s.tabs.Get(caller) == nil {
			return nil, errors.New("the results of tests have to come from an InOut tab")
		}
		line, at := shownText(a.Text), time.Now().Unix()
		if line == "" {
			at = 0
		}
		s.tabs.update(caller, func(r *store.TabRecord) bool {
			changed := r.Tests != line || r.TestsAt != at
			r.Tests, r.TestsAt = line, at
			return changed
		})
		return "kept", nil
	}
}
