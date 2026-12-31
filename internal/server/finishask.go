package server

// This file is an agent running Finish up and stop, or letting everyone carry
// on after it, once the user has said yes. What they do is in finishup.go.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
	now := s.now()
	s.finish.mu.Lock()
	// Without the rows finishAsk would sweep away, or it would ask some this
	// leaves out. They're put back, as a no changes nothing.
	rows := slices.Clone(s.finish.rows)
	s.finish.sweep(now)
	tabs := s.toFinish(now, true)
	s.finish.rows = rows
	s.finish.mu.Unlock()
	missed := strings.Replace(saidMissed(s.unaskable()), "InOut couldn't", "InOut can't", 1)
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
	working := workingNow(len(tabs)) + someNames(names) + "."
	if missed != "" {
		working += "\n" + missed + "."
	}
	return questionArgs{Title: "Ask every working session to finish up and stop?", Yes: "ask them",
		Body: fmt.Sprintf("Each finishes the step it's on, commits it and says where it got to. Nothing is closed, and you can let them carry on. Being told is about %d tokens each, %d more for a main agent, and finishing takes what's left of the step and a commit. An idle main agent is only told if something wakes it in the next %d minutes.", finishTokens, finishMainTokens, int(finishTime.Minutes())),
		now:  working}, nil
}

// finishTokens is about what finishText comes to, at four characters a token,
// and finishMainTokens what a main agent is told besides, with a folder's path of
// about 100. An agent other than Claude is told less.
const (
	finishTokens     = (len(finishText)/4 + 4) / 5 * 5
	finishMainTokens = ((len(finishMainText)+100)/4 + 4) / 5 * 5
)

func workingNow(n int) string {
	if n == 1 {
		return "1 is working and hasn't been asked: "
	}
	return fmt.Sprintf("%d are working and haven't been asked: ", n)
}

func askToUndoFinishUp(s *Server, _ store.TabRecord, _ json.RawMessage) (q questionArgs, err error) {
	var names []string
	var recs []store.TabRecord
	starts := 0
	s.finish.mu.Lock()
	for _, r := range s.finish.rows {
		if r.waiting() || r.Does == protocol.FinishClosed {
			continue
		}
		rec, ok := s.tabs.listedRecord(r.Tab)
		if !ok {
			continue
		}
		recs = append(recs, rec)
		if !r.Told.IsZero() && (r.Session == "" || currentSession(rec) == r.Session) && r.starts(rec) {
			starts++
		}
	}
	s.finish.mu.Unlock()
	for _, rec := range recs {
		names = append(names, s.whichTab(rec))
	}
	if len(names) == 0 {
		return q, errors.New("no session has been asked to finish up")
	}
	q = questionArgs{Title: "Let the sessions that were told to finish up carry on?", Yes: "carry on",
		Body: "They were asked to finish up and stop. Those that have stopped start working again, which uses your plan. Any still finishing are told they can go on.",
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
