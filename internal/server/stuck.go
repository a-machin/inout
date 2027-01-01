package server

// This file is the card that says a session working by itself can't go on
// without the user: which tabs have one (protocol.Stuck), and what takes it
// away. It comes from the tab's flag (claude.Session.Stuck) and from what a
// plugin says blocks the tab, today a decision. No model is asked and nothing
// is added to a session.

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	// talkingFor is how long after the user's own prompt they're still talking
	// to the session, so it needs no card yet.
	talkingFor = 5 * time.Minute

	stuckDoneKept = 40  // dismissed ids kept for a tab, the oldest going first
	blockedKept   = 10  // things a plugin can say one tab is blocked on
	blockedID     = 100 // characters of the id of one
)

// blockedOn is one thing a plugin says a tab's session can't go on without.
type blockedOn struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// cleanBlocked is about fit to show and keep, each id the plugin's own.
func cleanBlocked(plugin string, about []blockedOn) []blockedOn {
	var out []blockedOn
	for _, b := range about {
		id, title := pluginText(b.ID), pluginText(b.Title)
		if id == "" || title == "" || len(id) > blockedID || len(out) == blockedKept {
			continue
		}
		out = append(out, blockedOn{ID: plugin + "/" + id, Title: title})
	}
	return out
}

// on is what c says the tab is blocked on. A Decisions plugin from before it
// could name them calls only for that, so its call is one with no title.
func (c pluginCall) on() []blockedOn {
	if len(c.about) == 0 && c.plugin == "decisions" {
		return []blockedOn{{ID: c.plugin + "/since " + strconv.FormatInt(c.at.Unix(), 10) + " " + c.text}}
	}
	return c.about
}

// lookStuck is look for a flag that says the tab's session can't go on: one
// the user isn't there to see has a card too.
func (s *Server) lookStuck(id, line string, told bool) (string, error) {
	said, err := s.look(id, line, told)
	if err != nil {
		return said, err
	}
	if !s.isShell(id) {
		id = s.lookTab(id)
	}
	s.tabs.changeClaude(id, func(c *claude.Session) bool {
		own, other := line, ""
		if told {
			own, other = "", line
		}
		// They've read one raised while they were there, which needs no card
		// unless it's what the last one now says.
		if said != "flagged" && (told || c.StuckOwn.Line == "") && (!told || c.StuckTold.Line == "") {
			return false
		}
		c.FlagStuck(own, other, s.clock())
		return true
	})
	return said, nil
}

// boxAnswered is the user answering tab id's Claude in a question box, if that's
// what e is: no prompt follows it.
func (s *Server) boxAnswered(id string, e claude.Event) {
	if e.Name == "PostToolUse" && e.ToolName == "AskUserQuestion" && e.AgentID == "" {
		s.userPrompted(id, s.clock())
	}
}

// enterAnswers is the user pressing enter in tab id. Only Claude tells InOut of a
// prompt, so in another agent's tab, or a shell's, that is the answer. In a tab's
// float with no agent in it, such as a pinned text, it says nothing to that tab's.
func (s *Server) enterAnswers(id string) {
	switch t := s.tabs.Get(id); {
	case t == nil || t.Record.Kind == "claude":
	case t.Record.Kind == agentKind || t.Record.FloatOf == "":
		s.userPrompted(id, s.clock())
	}
}

// userPrompted is the user, and no agent, prompting tab id's session: that
// answers what it flagged, and they're talking to it.
func (s *Server) userPrompted(id string, now time.Time) {
	for _, id := range slices.Compact([]string{id, s.lookTab(id)}) {
		s.tabs.changeClaude(id, func(c *claude.Session) bool {
			c.SeeLook() // answered from elsewhere, nobody has been to it
			c.Unstick()
			c.UserPromptAt = now
			return true
		})
	}
}

// stuckNow is what tab r is stuck on, with blocked what plugins say, less what
// the user dismissed. nil for nothing.
func stuckNow(r store.TabRecord, blocked []pluginCall) *protocol.Stuck {
	var out protocol.Stuck
	var ids []string
	since := func(at time.Time) {
		if at := at.Unix(); out.At == 0 || at < out.At {
			out.At = at
		}
	}
	if r.Claude != nil {
		var lines []string
		for _, f := range r.Claude.StuckFlags() {
			lines = append(lines, f.Line)
			ids = append(ids, "flag "+strconv.FormatInt(f.At.UnixNano(), 36))
			since(f.At)
		}
		out.Flag = strings.Join(lines, " · ")
	}
	for _, call := range blocked {
		for _, b := range call.on() {
			if slices.Contains(r.StuckDone, b.ID) {
				continue
			}
			ids = append(ids, b.ID)
			since(call.at)
			switch {
			case b.Title == "":
				out.Waits = call.text
			case out.Decision == "":
				out.Decision = b.Title
			default:
				out.More++
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	out.ID = strings.Join(ids, "\n")
	return &out
}

// blocked is what plugins call for the user about on each tab.
func (s *Server) blocked() map[string][]pluginCall {
	s.plugMu.Lock()
	defer s.plugMu.Unlock()
	out := map[string][]pluginCall{}
	for tab, by := range s.attention {
		for plugin, call := range by {
			call.plugin = plugin
			if len(call.on()) > 0 {
				out[tab] = append(out[tab], call)
			}
		}
		slices.SortFunc(out[tab], func(a, b pluginCall) int { return a.at.Compare(b.at) })
	}
	return out
}

// stuckTabs is the card of each tab in list that has one, with blocked what plugins
// call about. One about a session
// the user is still talking to waits, and the windows are told once it's due.
func (s *Server) stuckTabs(list []*Tab, blocked map[string][]pluginCall) map[string]*protocol.Stuck {
	now := s.now()
	out := map[string]*protocol.Stuck{}
	var next time.Time
	for _, t := range list {
		on := stuckNow(t.Record, blocked[t.Record.ID])
		if on == nil {
			continue
		}
		if c := t.Record.Claude; c != nil {
			// One in the future is from a clock that has been put back.
			if due := c.UserPromptAt.Add(talkingFor); due.After(now) && !c.UserPromptAt.After(now) {
				if next.IsZero() || due.Before(next) {
					next = due
				}
				continue
			}
		}
		out[t.Record.ID] = on
	}
	s.stuckAgain.set(next, now, s.resendTabs)
	return out
}

// dismissStuck takes down tab id's card for good, if it's still the one called
// card: anything new since has a card of its own.
func (s *Server) dismissStuck(id, card string) {
	r, ok := s.tabs.listedRecord(id)
	if !ok {
		return
	}
	blocked := s.blocked()[id]
	s.tabs.update(r.ID, func(r *store.TabRecord) bool {
		on := stuckNow(*r, blocked)
		if on == nil || on.ID != card {
			return false
		}
		if on.Flag != "" {
			next := *r.Claude
			next.Prompts = slices.Clone(next.Prompts)
			next.DismissStuck()
			r.Claude = &next
		}
		done := slices.Clone(r.StuckDone)
		for _, call := range blocked {
			for _, b := range call.on() {
				if !slices.Contains(done, b.ID) {
					done = append(done, b.ID)
				}
			}
		}
		r.StuckDone = done[max(len(done)-stuckDoneKept, 0):]
		return true
	})
}

// stuckAgain wakes the server once, when the first card that waits is due.
type stuckAgain struct {
	mu    sync.Mutex
	at    time.Time
	timer *time.Timer
}

// set has do called at at, or never for the zero time, in place of the time
// set before.
func (a *stuckAgain) set(at, now time.Time, do func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.at.Equal(at) {
		return
	}
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	if a.at = at; at.IsZero() {
		return
	}
	a.timer = time.AfterFunc(at.Sub(now), func() {
		a.mu.Lock()
		if a.at.Equal(at) {
			a.at, a.timer = time.Time{}, nil
		}
		a.mu.Unlock()
		do()
	})
}

// due is when it's set for.
func (a *stuckAgain) due() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.at
}
