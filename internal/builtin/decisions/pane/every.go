package pane

import (
	"cmp"
	"fmt"
	"strings"
)

// Every session: what waits for the user in every session,
// by project, then by tab, with sessions that have no tab open under
// "closed". Serve does the grouping; this draws it.

// target is what a stop in the every-session view is about: its project
// (and the project's step, 0 for a repository's name) and the tab to go
// to, unless the session's tab is closed, when it is the session s sends
// to.
type target struct {
	Project string
	// ProjectID is the InOut project of the session it is in.
	ProjectID string
	Step      int
	Tab       string
	Closed    bool
	Session   string
}

// everyKey is a decision's stop: decisions from two repositories can share
// an id, so the store folder is part of it.
func everyKey(d Decision) string { return "row:" + d.Folder + "/" + d.ID }

func everyWaiting(every []Project) int {
	n := 0
	for _, p := range every {
		for _, t := range p.Tabs {
			n += len(t.Decisions)
		}
	}
	return n
}

// everyTabName is a tab's number and name. A harness, the forum, the board and
// the notes are numbered 0, which isn't shown, as in InOut's own lists.
func everyTabName(t EveryTab) string {
	switch {
	case t.Number <= 0:
		return joinPlace(t.ProjectName, t.Name)
	case t.ProjectName != "":
		return tabNumberIn(t.Number, t.ProjectName) + " · " + t.Name
	}
	return fmt.Sprintf("%d %s", t.Number, t.Name)
}

// everyLines draws the every-session view in width columns, with the ring on
// ring.
func everyLines(every []Project, ring string, width int, focused bool) listOut {
	out := listOut{Targets: map[string]target{}}
	add := func(l Line, at target) {
		if l.Key != "" {
			out.Stops = append(out.Stops, l.Key)
			out.Targets[l.Key] = at
			if out.First == "" && strings.HasPrefix(l.Key, "row:") {
				out.First = l.Key
			}
		}
		out.Lines = append(out.Lines, l)
	}
	mark := func(key string) Seg { return Seg{Text: ringMark(key, ring, focused) + " "} }
	for _, p := range every {
		heading := "■ " + cmp.Or(p.Label, p.Name)
		if p.Step > 0 {
			heading += fmt.Sprintf(" · step %d, %s", p.Step, p.StepName)
		}
		add(plain(CutToWidth(heading, width), Style{Bold: true}), target{})
		for _, t := range p.Tabs {
			at := target{Project: p.Name, ProjectID: t.ProjectID, Step: p.Step, Tab: t.ID, Closed: t.Closed, Session: t.Session}
			key, name := "tab:"+t.ID, everyTabName(t)
			if t.Closed {
				key, name, at.Tab, at.Session = "closed:"+t.Session, "closed "+t.Name, "", t.Session
			}
			rest := "nothing waiting"
			if n := len(t.Decisions); n > 0 {
				rest = fmt.Sprintf("%d waiting", n)
			}
			if t.Calls > 0 {
				rest += " · " + plural(t.Calls, "call", "calls")
			}
			if t.Ready > 0 {
				rest += fmt.Sprintf(" · %d ready, s sends", t.Ready)
			}
			if t.Step > 0 {
				rest += fmt.Sprintf(" · step %d", t.Step)
			}
			look := Style{Selected: focused && ring == key}
			add(Line{Key: key, Segs: []Seg{mark(key), {Text: CutToWidth(name+" · "+rest, width-2), Style: look}}}, at)
			for _, d := range t.Decisions {
				k := everyKey(d)
				look := Style{Selected: focused && ring == k}
				add(Line{Key: k, Segs: []Seg{bar(d), mark(k), {Text: CutToWidth("  "+d.listID()+"  "+shownTitle(d), width-3), Style: look}}}, at)
			}
		}
	}
	if len(every) == 0 {
		add(plain("Nothing waits for you in any session.", Style{Dim: true}), target{})
	}
	out.Foot = []Line{rule(width), plain(CutToWidth("enter open · g go to tab · t step · h hide · tab this tab", width), Style{Dim: true})}
	if out.First == "" && len(out.Stops) > 0 {
		out.First = out.Stops[0]
	}
	return out
}
