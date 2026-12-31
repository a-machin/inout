package server

// This file is a session's loose ends: what it says it left undone in work it
// calls finished. It records them itself (the loose_ends tool), and what it
// says it didn't test, asked with the closing questions, counts as one too.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/unseen"
)

// maxLooseEnds is the most a session has, and looseEndLength the most
// characters one holds.
const maxLooseEnds, looseEndLength = 8, 160

// looseEndsNote has a session say so when it leaves something. It goes with the
// plugins' instructions, so that low can leave it out.
const looseEndsNote = "\n\nIf you finish work but leave something undone (debug code, a missing or skipped test, a case not handled), record it with InOut's loose_ends tool, in the same step as another call."

// startInstructions is what tab id's session is told as it starts, besides how
// to use InOut's tools.
func (s *Server) startInstructions(id string) string {
	note := ""
	if t := s.tabs.Get(id); t != nil && t.Record.Kind != agentKind && t.Record.InBar() {
		note = s.spend.Text(spend.LooseEnds, looseEndsNote, "")
	}
	return note + s.pluginInstructions()
}

func (s *Server) registerLooseEndsCalls() {
	s.calls["loose-ends"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Ends []string `json:"ends"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		return s.setLooseEnds(caller, a.Ends)
	}
}

// looseHold is why r isn't finished when it has loose ends, else "".
func looseHold(r store.TabRecord) string {
	l := looseEndsOf(r)
	if l == nil {
		return ""
	}
	first := "\"" + clip(allLoose(*l)[0], 60) + "\""
	if l.Count() > 1 {
		first = "the first " + first
	}
	return counted(l.Count(), "loose end") + " it says it left, " + first
}

// looseHeld is r's loose ends when they're from the conversation it's in, else nil.
func looseHeld(r store.TabRecord) *store.LooseEnds {
	if l := r.LooseEnds; l != nil && l.Session == currentSession(r) {
		return l
	}
	return nil
}

// allTested is an answer to what it didn't test that says nothing, and why:
// "Nothing - I ran them all". "Nothing on Windows" and "Nothing, except the
// refund" have something in them.
var allTested = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?is)^\W*(nothing|none|n/a)\W*( -|[.,;:!(\x{2013}\x{2014}])`)
})

// butSome is what keeps an answer from being that.
var butSome = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?i)\b(except|but|apart|besides|other than|only|not|n't)\b|n't\b`)
})

// testedAll reports whether answer says everything was tested.
func testedAll(answer string) bool {
	return allTested().MatchString(answer) && !butSome().MatchString(answer)
}

// looseEndsOf is what the windows show of r's loose ends, nil for none.
func looseEndsOf(r store.TabRecord) *protocol.LooseEnds {
	var out protocol.LooseEnds
	var fine int64
	if l := looseHeld(r); l != nil {
		out.Ends, out.At, fine = slices.Clone(l.Ends), l.At, l.FineAt
	}
	// What it didn't test is about the work it had done when it was asked.
	if c := r.ClosingAnswers; c != nil && len(c.Answers) == len(claude.ClosingLabels) && c.At > fine &&
		(c.Session == "" || c.Session == currentSession(r)) && (r.Claude == nil || r.Claude.WorkFrom.IsZero()) {
		if !testedAll(c.Answers[0]) {
			out.NotTested = c.Answers[0]
		}
	}
	if out.Count() == 0 {
		return nil
	}
	return &out
}

// applyLooseEnds is what recording ends on r does, and the answer to the agent.
// It changes nothing in r.
func applyLooseEnds(r store.TabRecord, ends []string, at int64) (*store.LooseEnds, string, error) {
	cur := currentSession(r)
	switch {
	case r.Kind == agentKind:
		return nil, "", fmt.Errorf("InOut doesn't show loose ends for %s sessions yet", agentName(r))
	case !r.InBar() || cur == "":
		return nil, "", errors.New("only a session with its own row in InOut has loose ends")
	}
	next := store.LooseEnds{Session: cur, At: at}
	if old := looseHeld(r); old != nil {
		next.Fine, next.FineAt = old.Fine, old.FineAt
	}
	left := 0
	for i, e := range ends[:min(len(ends), maxNotesSent)] {
		e = claude.OneLineWhole(cleanSecrets(unseen.Said(e)))
		own := unseen.Unnoted(e) // what InOut says of it isn't a new one, nor too long
		switch n := utf8.RuneCountInString(own); {
		case e == "", slices.Contains(next.Ends, e):
		case slices.Contains(next.Fine, e), slices.Contains(next.Fine, own):
			left++
		case n > looseEndLength:
			return nil, "", fmt.Errorf("loose end %d is %d characters, and the most is %d: shorten it; nothing changed", i+1, n, looseEndLength)
		default:
			next.Ends = append(next.Ends, e)
		}
	}
	if len(next.Ends) > maxLooseEnds || len(ends) > maxNotesSent {
		return nil, "", fmt.Errorf("at most %d loose ends: put the ones that go together in one; nothing changed", maxLooseEnds)
	}
	said := "No loose ends."
	if n := len(next.Ends); n > 0 {
		said = "Recorded " + counted(n, "loose end") + "."
	}
	if left > 0 {
		it := "it"
		if left > 1 {
			it = "them"
		}
		said += fmt.Sprintf(" Left out %d the user said is fine as it is. Don't send %s again in other words.", left, it)
	}
	return &next, said, nil
}

// setLooseEnds replaces the loose ends of tab caller's session with ends.
// Nothing changes when it's refused.
func (s *Server) setLooseEnds(caller string, ends []string) (answer string, err error) {
	if _, err := s.callerRecord("loose-ends", caller); err != nil {
		return "", err
	}
	at := s.now().Unix()
	s.tabs.update(caller, func(r *store.TabRecord) bool {
		var next *store.LooseEnds
		if next, answer, err = applyLooseEnds(*r, ends, at); err != nil {
			return false
		}
		r.LooseEnds = next
		return true
	})
	return answer, err
}

// looseEndsFine is the user saying that tab's loose ends are fine as they are:
// they go, and its agent can't put the same words back.
func (ts *Tabs) looseEndsFine(tab string, now time.Time) {
	ts.update(tab, func(r *store.TabRecord) bool {
		if looseEndsOf(*r) == nil {
			return false
		}
		next := store.LooseEnds{Session: currentSession(*r), FineAt: now.Unix()}
		if old := looseHeld(*r); old != nil {
			next.Fine = append(slices.Clone(old.Fine), old.Ends...)
			next.Fine = next.Fine[max(len(next.Fine)-maxClearedNotes, 0):]
		}
		r.LooseEnds = &next
		return true
	})
}

// looseEndsText is what a session sent back to finish ends is told. It's one
// line, as Claude Code passes one with line ends on as a pasted file. It says the
// user has asked, or a session told earlier to leave something keeps to that.
func looseEndsText(ends []string) string {
	var list strings.Builder
	for i, e := range ends {
		fmt.Fprintf(&list, " %d. %s", i+1, strings.TrimRight(typedLine(e), ". ")+".")
	}
	return "The user now wants the loose ends you left in this work finished, even any you were told to leave before:" + list.String() +
		" Then call loose_ends with what's still left, or an empty list."
}

// allLoose is l's as they're recorded: what it didn't test with the rest.
func allLoose(l protocol.LooseEnds) []string {
	ends := slices.Clone(l.Ends)
	if l.NotTested != "" {
		ends = append(ends, clip("not tested: "+strings.Join(strings.Fields(l.NotTested), " "), looseEndLength))
	}
	return ends
}

// finishLooseEnds sends tab's session back to finish its loose ends, as the
// user asked. An error is why not, to follow "it".
func (s *Server) finishLooseEnds(tab string) error {
	t := s.tabs.Get(tab)
	if t == nil {
		return errors.New("has closed")
	}
	l := looseEndsOf(t.Record)
	if l == nil {
		return errors.New("has no loose ends")
	}
	if err := s.closingRefused(t, byUser); err != nil {
		return err
	}
	permit, err := s.spend.Asked(context.Background(), spend.FinishLooseEnds)
	if err != nil {
		return err
	}
	defer permit.Done()
	ends := allLoose(*l)
	if err := s.typeResting(t, looseEndsText(ends), func(r store.TabRecord) bool { return !s.isClosing(tab) && closingRests(r) }); err != nil {
		return err
	}
	if l.NotTested == "" {
		return nil
	}
	// What it didn't test stops counting once it has more to do, and it's still
	// left until the session says it isn't.
	s.tabs.update(tab, func(r *store.TabRecord) bool {
		if old := looseHeld(*r); old != nil && !slices.Equal(old.Ends, l.Ends) || currentSession(*r) != currentSession(t.Record) {
			return false // it has said already
		}
		next := store.LooseEnds{Session: currentSession(*r)}
		if old := looseHeld(*r); old != nil {
			next = *old
		}
		next.Ends, next.At = ends, s.now().Unix()
		r.LooseEnds = &next
		return true
	})
	return nil
}

// looseEnds does for a window what its user picked, and tells it how that went.
func (c *client) looseEnds(m protocol.Message) {
	if m.Name == protocol.LooseEndsFine {
		c.srv.tabs.looseEndsFine(m.Tab, c.srv.now())
		return
	}
	said := "Sent back to finish its loose ends"
	if err := c.srv.finishLooseEnds(m.Tab); err != nil {
		said = "Not sent back: it " + strings.TrimSuffix(err.Error(), ".")
		if t := c.srv.tabs.Get(m.Tab); t != nil && t.Record.Asleep {
			said = "Not sent back: it's asleep. Open it, then send it back"
		}
	}
	c.send(protocol.Message{Type: protocol.TypeInfo, Text: said})
}
