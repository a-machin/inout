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
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

const (
	pointListsKept = 20  // lists kept for a tab, the oldest going first
	pointStart     = 100 // characters of a point in the tab list
	pointSaid      = 400 // characters kept of what a session says of one
	pointNoted     = 30  // characters of a point said again to the session

	// A longer message isn't split. The hook waits a second for the answer, and
	// taking the secrets out of a very long one could take more than that.
	pointsRead = 16 << 10
)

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
		answering := s.tabs.turn(tab, true)
		his := s.tabs.isHis(tab, e.Prompt)
		s.tabs.messageSent(tab, e.Prompt, his)
		if !his {
			s.tabs.changePoints(tab, func(lists []protocol.PointList) []protocol.PointList { return onlyNamed(lists, false, false) })
			return ""
		}
		now := s.clock()
		s.userPrompted(tab, now)
		var list points.List
		ok := len(e.Prompt) <= pointsRead
		if ok {
			list, ok = points.Split(e.Prompt)
		}
		if !ok {
			s.tabs.changePoints(tab, func(lists []protocol.PointList) []protocol.PointList { return nextMessage(lists, false) })
			return ""
		}
		made := protocol.PointList{ID: strconv.FormatInt(now.UnixNano(), 36), At: now.Unix(),
			Message: s.clean(e.Prompt), Intro: s.clean(list.Intro), Current: true}
		for _, p := range list.Points {
			made.Points = append(made.Points, protocol.Point{Text: s.clean(p)})
		}
		note := ""
		s.tabs.update(tab, func(r *store.TabRecord) bool {
			// The session may still be answering something else by bare
			// numbers, his last list or an agent's, so this one's have to be
			// told from them.
			n := len(r.Points)
			made.Named = answering || n > 0 && !r.Points[n-1].Ended
			for used := true; used; { // there are fewer lists than letters
				made.Tag = string(rune('A' + r.PointsMade%26))
				r.PointsMade++
				used = slices.ContainsFunc(r.Points, func(l protocol.PointList) bool { return l.Tag == made.Tag })
			}
			note = s.spend.Text(spend.PointsNote, pointsNote(list, made.Tag, made.Named), "")
			made.Asked = note != ""
			lists := append(nextMessage(r.Points, true), made)
			r.Points = lists[max(len(lists)-pointListsKept, 0):]
			return true
		})
		return note
	case "StopFailure", "Interrupt":
		s.tabs.turn(tab, false)
		s.tabs.changePoints(tab, func(lists []protocol.PointList) []protocol.PointList { return onlyNamed(lists, true, false) })
	case "SessionStart":
		if e.Source != "compact" { // which happens part way through a turn
			s.tabs.turn(tab, false)
			s.tabs.messageAnswered(tab, 0)
			s.tabs.changePoints(tab, func(lists []protocol.PointList) []protocol.PointList { return onlyNamed(lists, true, true) })
		}
	case "Stop":
		ended := !blocked && e.Running == 0
		s.tabs.turn(tab, !ended)
		if !blocked {
			s.tabs.messageAnswered(tab, e.Running)
		}
		// The answers are worked out with no lock held, so what they are to is
		// read first, and what has changed by the end is left as it is.
		if was := s.tabs.pointsReplied(tab, ended); len(was) > 0 {
			answers := answersTo(was, e.Reply, s.clean)
			s.tabs.changePoints(tab, func(lists []protocol.PointList) []protocol.PointList { return answered(lists, was, answers) })
		}
	}
	return ""
}

// clean is text with its secrets taken out. That can take many milliseconds, so
// it's never called with a lock held, and always given the whole of a text: half
// a password isn't known for one.
func (s *Server) clean(text string) string {
	if s.beforeClean != nil {
		s.beforeClean()
	}
	return record.Redact(text)
}

// nextMessage is lists once the user sends another message, listed when that
// has a list of its own: what is settled goes. A message sent while the session
// is still answering the last list, with none of its own, changes nothing.
func nextMessage(lists []protocol.PointList, listed bool) []protocol.PointList {
	var out []protocol.PointList
	for _, l := range lists {
		if l.Current && (l.Ended || l.Answered || listed) {
			l.Current, l.Named = false, true
		}
		if l.Current || unsettled(l) {
			out = append(out, l)
		}
	}
	return out
}

// onlyNamed is lists once a reply may be about something else than his last
// message: from then on an answer has to name its point. answered is that the turn
// it was sent in has replied or stopped, and ended that no turn is going.
func onlyNamed(lists []protocol.PointList, answered, ended bool) []protocol.PointList {
	out := slices.Clone(lists)
	for i := range out {
		out[i].Named = true
		out[i].Answered = out[i].Answered || answered
		out[i].Ended = out[i].Ended || ended
	}
	return out
}

// unsettled reports whether l has a point that something may still come of.
func unsettled(l protocol.PointList) bool {
	return slices.ContainsFunc(l.Points, func(p protocol.Point) bool { return !p.Gone && !points.State(p.State).Settled() })
}

// answersTo is what reply says of each of lists, by the list's ID and then the
// point's number, with the secrets taken out by clean. Bare numbers are about
// the newest, and count in the first reply after its message and no other.
func answersTo(lists []protocol.PointList, reply string, clean func(string) string) map[string]map[int]points.Answer {
	out := map[string]map[int]points.Answer{}
	for i, l := range lists {
		answers := points.Answers(reply, len(l.Points), l.Tag, l.Named || i < len(lists)-1)
		for n, a := range answers {
			a.Said = cutText(clean(a.Said), pointSaid)
			answers[n] = a
		}
		out[l.ID] = answers
	}
	return out
}

// answered is lists with answers, which were worked out from was: what the
// lists were when the reply came. A list that has gone since was dismissed, or
// was the oldest of too many, so its answers go with it. One that is new since
// has none. A point that has
// been answered again since keeps that, the later of the two.
func answered(lists, was []protocol.PointList, answers map[string]map[int]points.Answer) []protocol.PointList {
	var out []protocol.PointList
	for _, l := range lists {
		i := slices.IndexFunc(was, func(w protocol.PointList) bool { return w.ID == l.ID && len(w.Points) == len(l.Points) })
		if i >= 0 {
			l.Points = slices.Clone(l.Points) // windows are sent the old ones
			for n, a := range answers[l.ID] {
				p, had := &l.Points[n-1], was[i].Points[n-1]
				if p.State == had.State && p.Said == had.Said {
					p.State, p.Said = string(a.State), a.Said
				}
			}
		}
		if l.Current || unsettled(l) {
			out = append(out, l)
		}
	}
	return out
}

// pointsNote is what a session is told with a message that is list. The points
// are only said again when the numbers aren't the message's own. tag is the
// letter the list goes by, and named that it has to be used from the start.
func pointsNote(list points.List, tag string, named bool) string {
	numbers, such := "the message's own numbers", "2. Done - why"
	if !list.Own {
		numbers = "the numbers below"
	}
	if named {
		such = "Point " + tag + "2: done - why"
	}
	note := "InOut ticks off the " + strconv.Itoa(len(list.Points)) + " points here for the user. In your reply give each a line by " + numbers +
		`, such as "` + such + `": done (only if all of it is), answered, doing, not done or disagree.`
	if !named {
		// Without the letter it can't be told from another list's. Worded as
		// "one finished in a later reply", Claude left it out most times.
		note += ` In a later reply call it "Point ` + tag + `2", as in "Point ` + tag + `2: done".`
	}
	if !list.Own {
		for i, p := range list.Points {
			note += "\n" + strconv.Itoa(i+1) + ". " + cutText(strings.Join(strings.Fields(p), " "), pointNoted)
		}
	}
	return note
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

// pointsReplied notes that a reply to tab's lists has come, and gives back what
// they were before it. A message or a reply that comes while this one is read
// then finds them as if it had been. ended is that the turn is over. Its caller
// puts the answers in with changePoints, which tells the windows and saves.
func (ts *Tabs) pointsReplied(tab string, ended bool) (was []protocol.PointList) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e := ts.tabs[tab]; e != nil {
		was = e.tab.Record.Points
		e.tab.Record.Points = onlyNamed(was, true, ended)
	}
	return was
}

// turn notes whether tab's Claude is on a turn, and says whether it was.
func (ts *Tabs) turn(tab string, on bool) (was bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e := ts.tabs[tab]; e != nil {
		was, e.answering = e.answering, on
	}
	return was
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
	text = term.Pasteable(text) // as it arrives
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

// typedByInOut is typedFor for what InOut types by itself: a post or a wait to
// look at, say, which answers nothing the session asked.
func (ts *Tabs) typedByInOut(id, text string) {
	ts.typedFor(id, text)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e := ts.tabs[id]; e != nil {
		e.byInOut = append(e.byInOut, oneSpace(text))
		e.byInOut = e.byInOut[max(len(e.byInOut)-notHisKept, 0):]
	}
}

// ownLocked reports whether prompt, just sent to e's Claude, is what InOut
// typed and nothing more: with something of the user's in it, it's his.
func (e *entry) ownLocked(prompt string) bool {
	text := oneSpace(prompt)
	i := slices.Index(e.byInOut, text)
	if i < 0 || text == "" {
		return false
	}
	e.byInOut = slices.Delete(e.byInOut, i, i+1)
	return true
}

// isHis reports whether prompt, just sent to tab id's Claude, is something the
// user wrote: not what an agent or InOut typed, the brief an agent started the
// session with, a command, or Claude Code's own notices.
func (ts *Tabs) isHis(id, prompt string) bool {
	text := oneSpace(prompt)
	if text == "" || claude.IsClosingAsk(prompt) || claude.IsTourAsk(prompt) || strings.HasPrefix(text, "/") || strings.HasPrefix(text, "<") || strings.HasPrefix(text, "[Request interrupted") ||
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
