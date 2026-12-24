package server

// This file keeps what the user said in messages that had several things in
// them, and what their session says of each (internal/points splits a message
// and reads a reply). It asks no model. The one thing it costs is the note a
// session is given with such a message.

import (
	"slices"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/points"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	pointListsKept = 20  // lists kept for a tab, the oldest going first
	pointStart     = 100 // characters of a point in the tab list
	pointSaid      = 400 // characters kept of what a session says of one
	pointNoted     = 60  // characters of a point said again to the session
)

// pointsLow is whether token use is low, when no session is given the note.
// TOKEN USE: ask the token-use branch's spend.Gate here once this is built on
// it. Until then it's always low, so nothing is spent that shouldn't be.
func pointsLow() bool { return true }

// points takes a hook event from tab's Claude. For a message with several
// things in it from the user the answer is the note for its session, "" on low.
// blocked is that this Stop is being answered with something that keeps Claude
// going, so its turn isn't over.
func (s *Server) points(tab string, e claude.Event, blocked bool) string {
	if e.AgentID != "" {
		return ""
	}
	switch e.Name {
	case "UserPromptSubmit":
		if !s.tabs.isHis(tab, e.Prompt) {
			s.tabs.changePoints(tab, func(lists []protocol.PointList) []protocol.PointList { return onlyNamed(lists, false) })
			return ""
		}
		now := s.clock()
		list, ok := points.Split(e.Prompt)
		if !ok {
			s.tabs.changePoints(tab, func(lists []protocol.PointList) []protocol.PointList { return nextMessage(lists, false) })
			return ""
		}
		asked := !s.pointsLow()
		made := protocol.PointList{ID: strconv.FormatInt(now.UnixNano(), 36), At: now.Unix(),
			Message: record.Redact(e.Prompt), Intro: record.Redact(list.Intro), Asked: asked, Current: true}
		for _, p := range list.Points {
			made.Points = append(made.Points, protocol.Point{Text: record.Redact(p)})
		}
		s.tabs.changePoints(tab, func(lists []protocol.PointList) []protocol.PointList {
			// The session may still be answering the list before by its
			// numbers, so this one's have to be told from them.
			if n := len(lists); n > 0 {
				made.Named = lists[n-1].Current && !lists[n-1].Named
			}
			lists = append(nextMessage(lists, true), made)
			return lists[max(len(lists)-pointListsKept, 0):]
		})
		if asked {
			return pointsNote(list, made.Named)
		}
	case "StopFailure", "Interrupt":
		s.tabs.changePoints(tab, func(lists []protocol.PointList) []protocol.PointList { return onlyNamed(lists, false) })
	case "SessionStart":
		if e.Source != "compact" { // which happens part way through a turn
			s.tabs.changePoints(tab, func(lists []protocol.PointList) []protocol.PointList { return onlyNamed(lists, true) })
		}
	case "Stop":
		ended := !blocked && e.Running == 0
		s.tabs.changePoints(tab, func(lists []protocol.PointList) []protocol.PointList { return replied(lists, e.Reply, ended) })
	}
	return ""
}

// nextMessage is lists once the user sends another message, listed when that
// has a list of its own: what is settled goes. A message sent while the session
// is still answering the last list, with none of its own, changes nothing.
func nextMessage(lists []protocol.PointList, listed bool) []protocol.PointList {
	var out []protocol.PointList
	for _, l := range lists {
		if l.Current && (l.Ended || l.Named || listed) {
			l.Current, l.Named = false, true
		}
		if l.Current || unsettled(l) {
			out = append(out, l)
		}
	}
	return out
}

// onlyNamed is lists once a reply may be about something else than his last
// message: from then on an answer has to name its point. ended is that no turn
// is going either.
func onlyNamed(lists []protocol.PointList, ended bool) []protocol.PointList {
	out := slices.Clone(lists)
	for i := range out {
		out[i].Named, out[i].Ended = true, out[i].Ended || ended
	}
	return out
}

// unsettled reports whether l has a point that something may still come of.
func unsettled(l protocol.PointList) bool {
	return slices.ContainsFunc(l.Points, func(p protocol.Point) bool { return !p.Gone && !points.State(p.State).Settled() })
}

// replied is lists with what reply says of the newest. Its bare numbers count
// in the first reply after the message and no other. ended is that the turn is
// over.
func replied(lists []protocol.PointList, reply string, ended bool) []protocol.PointList {
	if len(lists) == 0 {
		return nil
	}
	l := lists[len(lists)-1]
	l.Points = slices.Clone(l.Points) // windows are sent the old ones
	for n, a := range points.Answers(reply, len(l.Points), l.Named) {
		p := &l.Points[n-1]
		p.State, p.Said = string(a.State), cutText(record.Redact(a.Said), pointSaid)
	}
	out := onlyNamed(append(slices.Clone(lists[:len(lists)-1]), l), ended)
	if !l.Current && !unsettled(l) {
		out = out[:len(out)-1]
	}
	return out
}

// pointsNote is what a session is told with a message that is list. The points
// are only said again when the numbers aren't the message's own. named is that
// it has to name each point.
func pointsNote(list points.List, named bool) string {
	var b strings.Builder
	b.WriteString("InOut ticks off the " + strconv.Itoa(len(list.Points)) + " points in this message for the user. ")
	if list.Own {
		b.WriteString("Use the message's own numbers.")
	} else {
		b.WriteString("Use these numbers:")
		for i, p := range list.Points {
			b.WriteString("\n" + strconv.Itoa(i+1) + ". " + cutText(strings.Join(strings.Fields(p), " "), pointNoted))
		}
		b.WriteString("\n")
	}
	if named {
		b.WriteString(` In your reply give each a line such as "Point 2: done - why", with done, answered, doing, not done or disagree. Say done only when all of it is.`)
		return b.String()
	}
	b.WriteString(` In your reply give each a line that starts with its number and done, answered, doing, not done or disagree, such as "2. Done - why". Say done only when all of it is. For one you finish in a later reply, write "Point 2: done".`)
	return b.String()
}

// cutText is s in at most n characters, "…" included.
func cutText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// pointStarts is lists as the tab list has them: the start of each text.
func pointStarts(lists []protocol.PointList) []protocol.PointList {
	if len(lists) == 0 {
		return nil
	}
	out := slices.Clone(lists)
	for i := range out {
		out[i].Message, out[i].Intro = "", ""
		out[i].Points = slices.Clone(out[i].Points)
		for j := range out[i].Points {
			p := &out[i].Points[j]
			p.Text, p.Said = cutText(p.Text, pointStart), cutText(p.Said, pointStart)
		}
	}
	return out
}

// changePoints puts change's answer in tab's record. change must leave what it
// is given alone.
func (ts *Tabs) changePoints(tab string, change func([]protocol.PointList) []protocol.PointList) {
	ts.update(tab, func(r *store.TabRecord) bool {
		if len(r.Points) == 0 {
			r.Points = change(nil)
			return len(r.Points) > 0
		}
		r.Points = change(r.Points)
		return true
	})
}

// dismissPoint takes point n, from 1, of the list called id off tab, or with 0
// all of it.
func (ts *Tabs) dismissPoint(tab, id string, n int) {
	ts.update(tab, func(r *store.TabRecord) bool {
		i := slices.IndexFunc(r.Points, func(l protocol.PointList) bool { return l.ID == id })
		if i < 0 || n < 0 || n > len(r.Points[i].Points) {
			return false
		}
		l := r.Points[i]
		l.Points = slices.Clone(l.Points)
		for j := range l.Points {
			if n == 0 || j == n-1 {
				l.Points[j].Gone = true
			}
		}
		lists := slices.Clone(r.Points)
		lists[i] = l
		left := func(p protocol.Point) bool { return !p.Gone }
		if !slices.ContainsFunc(l.Points, left) || !l.Current && !unsettled(l) {
			lists = slices.Delete(lists, i, i+1)
		}
		r.Points = lists
		return true
	})
}

// points answers a window's ask for a tab's lists in full.
func (c *client) points(m protocol.Message) {
	reply := protocol.Message{Type: protocol.TypePoints, ID: m.ID, Tab: m.Tab}
	if r, ok := c.srv.tabs.listedRecord(m.Tab); ok { // one still to come back after a restart included
		reply.Points = r.Points
	}
	c.send(reply)
}

// notHisKept is how many things typed for a tab are remembered until its Claude
// is sent them.
const notHisKept = 8

// wholeTyped is how long something typed for a tab has to be to be looked for
// inside a message. Anything shorter ("yes") has to be the whole of it.
const wholeTyped = 20

// typedFor notes that InOut or an agent typed text in tab id, so a message with
// it isn't the user's.
func (ts *Tabs) typedFor(id, text string) {
	text = oneSpace(text)
	if text == "" {
		return
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e := ts.tabs[id]; e != nil {
		e.notHis = append(e.notHis, text)
		e.notHis = e.notHis[max(len(e.notHis)-notHisKept, 0):]
	}
}

// isHis reports whether prompt, just sent to tab id's Claude, is something the
// user wrote: not what an agent or InOut typed, the brief an agent started the
// session with, a command, or Claude Code's own notices.
func (ts *Tabs) isHis(id, prompt string) bool {
	text := oneSpace(prompt)
	if text == "" || strings.HasPrefix(text, "/") || strings.HasPrefix(text, "<") || strings.HasPrefix(text, "[Request interrupted") ||
		strings.HasPrefix(text, "This session is being continued from a previous conversation") {
		return false
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	if e == nil {
		return false
	}
	n := len(e.notHis)
	e.notHis = slices.DeleteFunc(e.notHis, func(s string) bool { return s == text || len(s) >= wholeTyped && strings.Contains(text, s) })
	if len(e.notHis) < n {
		return false
	}
	return e.tab.Record.OpenedBy == nil || !slices.ContainsFunc(e.tab.Record.Argv, func(a string) bool { return oneSpace(a) == text })
}

// oneSpace is s with each run of spaces and line ends as one space.
func oneSpace(s string) string { return strings.Join(strings.Fields(s), " ") }
