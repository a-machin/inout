package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/unseen"
)

// maxAgentNotes is the most notes a session has, and agentNoteLength the most
// characters one holds.
const maxAgentNotes, agentNoteLength = 5, 160

// maxClearedNotes is how many of the notes A cleared in a session are kept,
// so the agent can't put them back.
const maxClearedNotes = 20

// maxNotesSent is the longest list looked through at all: finding the repeats
// takes time that grows with its square, under the lock every tab shares.
const maxNotesSent = 100

func (s *Server) registerSessionNotesCalls() {
	s.calls["session-notes"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Notes []string `json:"notes"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		return s.setAgentNotes(caller, a.Notes)
	}
}

// currentSession is the Claude session r is in: the one running, else the
// one it will resume (ClaudeSession, or Resume for a Claude that was lost).
// It is "" when there is none, or a Claude is running whose id isn't known yet.
func currentSession(r store.TabRecord) string {
	switch {
	case r.Claude != nil && r.Claude.ID != "":
		return r.Claude.ID
	case r.ClaudeSession != "":
		return r.ClaudeSession
	}
	return r.Resume
}

// agentNotesOf is the notes r shows and when they were set. They show only
// in the session they're from: with a Claude running whose id isn't known
// yet, or notes with no session, a running Claude has them; with no Claude to
// run or resume there are none.
func agentNotesOf(r store.TabRecord) (notes []string, at int64) {
	n := r.AgentNotes
	if n == nil || len(n.Notes) == 0 {
		return nil, 0
	}
	cur, live := currentSession(r), r.Claude != nil
	if !(cur != "" && cur == n.Session || live && (cur == "" || n.Session == "")) {
		return nil, 0
	}
	return slices.Clone(n.Notes), n.At
}

// saidBefore is whether said has n in it, whatever was hidden in either. One stored
// before InOut took that out still has it.
func saidBefore(said []string, n string) bool {
	words := func(s string) string { return claude.OneLineWhole(unseen.Unnoted(unseen.Out(s))) }
	n = words(n)
	return slices.ContainsFunc(said, func(s string) bool { return words(s) == n })
}

// applyAgentNotes is what setting notes on r does, and the answer to the
// agent: each note made safe to show, blank ones, repeats and ones A cleared
// left out, and what's left within the limits. It changes nothing in r.
func applyAgentNotes(r store.TabRecord, notes []string, at int64) (*store.AgentNotes, string, error) {
	cur := currentSession(r)
	if r.Kind == agentKind {
		return nil, "", fmt.Errorf("InOut doesn't show notes for %s sessions yet", agentName(r))
	}
	if !r.InBar() || r.Claude == nil && cur == "" {
		return nil, "", errors.New("only a session with its own row in InOut has notes")
	}
	if len(notes) > maxNotesSent {
		return nil, "", fmt.Errorf("at most %d notes: keep the ones the user most needs; nothing changed", maxAgentNotes)
	}
	session, old := cur, r.AgentNotes
	var cleared []string
	if old != nil && (old.Session == "" || cur == "" || old.Session == cur) {
		cleared = old.Cleared
		if session == "" {
			session = old.Session
		}
	}
	var kept []string
	var length, position []int
	left := 0
	for i, n := range notes {
		own := claude.OneLineWhole(unseen.Out(n)) // what InOut says of it isn't too long
		n = claude.OneLineWhole(unseen.Said(n))
		switch {
		case own == "", saidBefore(kept, n):
		case saidBefore(cleared, n):
			left++
		default:
			kept = append(kept, n)
			length = append(length, utf8.RuneCountInString(own))
			position = append(position, i+1)
		}
	}
	if len(kept) > maxAgentNotes {
		return nil, "", fmt.Errorf("at most %d notes: keep the ones the user most needs; nothing changed", maxAgentNotes)
	}
	for i, n := range length {
		if n > agentNoteLength {
			return nil, "", fmt.Errorf("note %d is %d characters, and the most is %d: shorten it; nothing changed", position[i], n, agentNoteLength)
		}
	}
	next := &store.AgentNotes{Session: session, Notes: kept, At: at, Cleared: cleared}
	if len(kept) == 0 {
		next.At = 0
		if len(cleared) == 0 {
			next = nil
		}
	}
	// Notes that were showing and aren't in the new list: an agent that lost
	// its list (after /compact) hears which went.
	var dropped string
	shown, _ := agentNotesOf(r)
	for _, n := range shown {
		if !slices.Contains(kept, n) {
			if dropped != "" {
				dropped += ", "
			}
			dropped += fmt.Sprintf("%q", n)
		}
	}
	if dropped != "" {
		dropped = " No longer shown: " + dropped + "."
	}
	again := ""
	if left > 0 {
		pronoun := "it"
		if left > 1 {
			pronoun = "them"
		}
		again = fmt.Sprintf(" Left out %d the user cleared. Don't send %s again in other words.", left, pronoun)
	}
	switch {
	case len(kept) == 0 && left == 0:
		return next, "Your notes are cleared.", nil
	case len(kept) == 0:
		return next, "No notes to show." + again + dropped, nil
	}
	return next, "The user can see " + noteCount(len(kept)) + "." + again + dropped, nil
}

// setAgentNotes replaces the notes in tab caller's summary with notes, and
// says what the user can see. The checks and the change are made together
// under the tab's lock, so a clear can't come between them. Nothing changes
// when it's refused.
func (s *Server) setAgentNotes(caller string, notes []string) (string, error) {
	if _, err := s.callerRecord("session-notes", caller); err != nil {
		return "", err
	}
	at := s.clock().Unix()
	var answer string
	var failed error
	found := false
	s.tabs.update(caller, func(r *store.TabRecord) bool {
		found = true
		var next *store.AgentNotes
		next, answer, failed = applyAgentNotes(*r, notes, at)
		if failed != nil || next == nil && r.AgentNotes == nil {
			return false
		}
		r.AgentNotes = next
		return true
	})
	switch {
	case !found:
		return "", fmt.Errorf("no tab has the id %s", caller)
	case failed != nil:
		return "", failed
	}
	return answer, nil
}

// noteCount is "1 note" or "2 notes".
func noteCount(n int) string {
	if n == 1 {
		return "1 note"
	}
	return fmt.Sprintf("%d notes", n)
}

// ClearAgentNotes clears the notes showing in tab's summary, remembering them
// (the latest 20) so the agent can't put the same words back. It does
// nothing when there are none showing.
func (ts *Tabs) ClearAgentNotes(tab string) {
	ts.update(tab, func(r *store.TabRecord) bool {
		shown, _ := agentNotesOf(*r)
		if len(shown) == 0 {
			return false
		}
		cleared := append(slices.Clone(r.AgentNotes.Cleared), shown...)
		if len(cleared) > maxClearedNotes {
			cleared = cleared[len(cleared)-maxClearedNotes:]
		}
		session := currentSession(*r)
		if session == "" {
			session = r.AgentNotes.Session
		}
		r.AgentNotes = &store.AgentNotes{Session: session, Cleared: cleared}
		return true
	})
}
