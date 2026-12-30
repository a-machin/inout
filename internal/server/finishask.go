package server

// This file is an agent running Finish up and stop, or letting everyone carry
// on after it, once the user has said yes. What they do is in finishup.go.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

const noneToFinish = "no session is working that hasn't been asked"

// finishAsked is Finish up and stop for an agent, and how that went.
func (s *Server) finishAsked() string {
	n := s.finishUp()
	said := "Nobody was asked: " + noneToFinish
	if n > 0 {
		said = "Asked " + plural(n, "session") + ` to finish up and stop. "Have all sessions finish up and stop" in the palette shows the user how they're getting on`
	}
	s.finish.mu.Lock()
	missed := saidMissed(s.missedNow())
	s.finish.mu.Unlock()
	if missed != "" {
		said += ". " + missed
	}
	return said
}

func askToFinishUp(s *Server, _ store.TabRecord, _ json.RawMessage) (q questionArgs, err error) {
	s.finish.mu.Lock()
	tabs := s.toFinish(s.now(), true)
	s.finish.mu.Unlock()
	missed := saidMissed(s.unaskable())
	if len(tabs) == 0 {
		if missed != "" {
			return q, errors.New(noneToFinish + ". " + missed)
		}
		return q, errors.New(noneToFinish)
	}
	var names []string
	for _, t := range tabs {
		names = append(names, s.whichTab(t.Record))
	}
	now := workingNow(len(tabs)) + someNames(names) + "."
	if missed != "" {
		now += "\n" + missed + "."
	}
	return questionArgs{Title: "Ask every working session to finish up and stop?", Yes: "ask them",
		Body: fmt.Sprintf("Each finishes the step it's on, commits it and says where it got to. Nothing is closed, and you can let them carry on. Being told is about %d tokens each, and finishing takes what's left of the step and a commit.", finishTokens),
		now:  now}, nil
}

// finishTokens is about what finishText comes to, at four characters a token.
const finishTokens = (len(finishText)/4 + 4) / 5 * 5

func workingNow(n int) string {
	if n == 1 {
		return "1 is working now: "
	}
	return fmt.Sprintf("%d are working now: ", n)
}

func askToUndoFinishUp(s *Server, _ store.TabRecord, _ json.RawMessage) (q questionArgs, err error) {
	var names []string
	starts := 0
	s.finish.mu.Lock()
	for _, r := range s.finish.rows {
		if r.waiting() || r.Does == protocol.FinishClosed {
			continue
		}
		names = append(names, r.Name)
		if !r.Told.IsZero() && (r.info().Over() || r.Does == protocol.FinishBackground) {
			starts++
		}
	}
	s.finish.mu.Unlock()
	if len(names) == 0 {
		return q, errors.New("no session has been asked to finish up")
	}
	q = questionArgs{Title: "Let the sessions asked to finish up carry on?", Yes: "carry on",
		Body: "Each that has stopped starts a turn, which uses your plan. Any still finishing are told they can go on.",
		now:  fmt.Sprintf("Stopped now, so would start: %d. Asked: %s.", starts, someNames(names))}
	var lifted []string
	if s.work != nil {
		for _, p := range s.work.List() {
			if s.budgetStopped(p.ID) {
				lifted = append(lifted, s.projectWords(p.ID))
			}
		}
	}
	if len(lifted) > 0 { // not in now, as a yes mustn't lift one it didn't name
		q.Body += " The usage budget that stopped " + strings.Join(lifted, ", ") + " is lifted for this week."
	}
	return q, nil
}

// someNames is the first carryOnNamed of names, and how many more there are.
func someNames(names []string) string {
	if more := len(names) - carryOnNamed; more > 0 {
		names = append(names[:carryOnNamed:carryOnNamed], fmt.Sprintf("and %d more", more))
	}
	return strings.Join(names, ", ")
}
