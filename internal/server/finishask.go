package server

// This file is an agent running Finish up and stop, or letting everyone carry
// on after it, once the user has said yes. What they do is in finishup.go.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/AaronMachin/inout/internal/store"
)

// finishAsked is Finish up and stop for an agent, and how that went.
func (s *Server) finishAsked() string {
	n := s.finishUp()
	if n == 0 {
		return "No session is working that hasn't been asked"
	}
	return "Asked " + plural(n, "session") + ` to finish up and stop. "Finish up and stop" in the palette shows how they're getting on`
}

func askToFinishUp(s *Server, _ store.TabRecord, _ json.RawMessage) (q questionArgs, err error) {
	now := s.now()
	s.finish.mu.Lock()
	tabs := s.toFinish(now)
	s.finish.mu.Unlock()
	if len(tabs) == 0 {
		return q, errors.New("no session is working that hasn't been asked")
	}
	var names []string
	for _, t := range tabs {
		names = append(names, s.whichTab(t.Record))
	}
	return questionArgs{Title: "Ask every working session to finish up and stop?", Yes: "ask them",
		Body: "Each finishes the step it's on, commits it and says where it got to. Nothing is closed, and you can let them carry on. The session that's asking is one of them.",
		now:  "Working now: " + someNames(names) + "."}, nil
}

func askToUndoFinishUp(s *Server, _ store.TabRecord, _ json.RawMessage) (q questionArgs, err error) {
	var names []string
	if m := s.finishMessage(); m.Finish != nil {
		for _, r := range m.Finish.Rows {
			names = append(names, r.Name)
		}
	}
	if len(names) == 0 {
		return q, errors.New("no session has been asked to finish up")
	}
	return questionArgs{Title: "Let the sessions asked to finish up carry on?", Yes: "carry on",
		Body: fmt.Sprintf("InOut types %q and Enter into those that have stopped, and tells those still going.", carryOnText),
		now:  "Asked: " + someNames(names) + "."}, nil
}

// someNames is the first carryOnNamed of names, and how many more there are.
func someNames(names []string) string {
	if more := len(names) - carryOnNamed; more > 0 {
		names = append(names[:carryOnNamed:carryOnNamed], fmt.Sprintf("and %d more", more))
	}
	return strings.Join(names, ", ")
}
