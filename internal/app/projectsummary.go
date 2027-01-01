package app

// This file is the project's summary, at the top of the sessions list: what
// it's for, how far it has got, the decisions and sessions that wait for the
// user, how many are at work, what finished last and what's next. It's counted from
// the board, the forum, the decisions and the sessions' states. With one agent
// open its plan says how far it has got, as the project's work is then its work.
// A fact nobody has given leaves its row out.
//
// The keys pass over its rows and a click does nothing yet.

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/timetext"
)

// summaryRoom is the most rows, or things, each part of the summary has.
type summaryRoom struct {
	about, asked, needs, doing, finished, next int
	waitsFirst                                 bool // what waits for the user goes over how far it has got
}

// summaryRooms is the summary with all its rows, then in less and less room:
// what has finished goes first, then what's next. What waits for the user stays,
// and goes over the rest as soon as anything goes.
var summaryRooms = []summaryRoom{
	{about: maxAboutRows, asked: 2, needs: 3, doing: 2, finished: 1, next: 1},
	{about: 3, asked: 2, needs: 3, doing: 2, finished: 1, next: 1},
	{about: 3, asked: 2, needs: 3, doing: 1, next: 1, waitsFirst: true},
	{about: 2, asked: 2, needs: 2, doing: 1, waitsFirst: true},
	{about: 2, asked: 1, needs: 1, doing: 1, waitsFirst: true},
	{about: 1, asked: 1, needs: 1, doing: 1, waitsFirst: true},
}

// narrowSummary is the room it starts with beside the narrow projects list.
const narrowSummary = 3

// agentsIn is the open tabs of project with an agent in them, its main one too.
func (m *Model) agentsIn(project string) []protocol.TabInfo {
	var out []protocol.TabInfo
	for _, t := range m.allTabs {
		if project != "" && t.ProjectID == project && (hasClaude(t) || otherAgent(t)) {
			out = append(out, t)
		}
	}
	return out
}

// onlyAgent is the one agent open in project; false for none or several.
func (m *Model) onlyAgent(project string) (protocol.TabInfo, bool) {
	if all := m.agentsIn(project); len(all) == 1 {
		return all[0], true
	}
	return protocol.TabInfo{}, false
}

// summaryRows is the summary of project p, its text wrapped to w cells, in
// summaryRooms[level], a blank row between its parts.
func (m *Model) summaryRows(p protocol.ProjectInfo, w, level int) []listRow {
	room, now := summaryRooms[level], m.now()
	agents := m.agentsIn(p.ID)
	var one *protocol.TabInfo
	if len(agents) == 1 {
		one = &agents[0]
	}
	about, got := aboutRows(m, p, w, room.about), m.gotTo(p, one, w)
	waits := append(m.askedRows(p.ID, agents, w, room.asked), m.needsRows(agents, one, w, room.needs)...)
	var going []listRow
	if one != nil {
		going = m.doingRows(p, *one, w, room.doing)
	} else {
		going = countedRows(p, agents)
	}
	going = append(going, finishedRows(p, one, w, room.finished, now)...)
	if next := nextUp(p, one); next != "" && room.next > 0 {
		going = append(going, summaryRow("", "Next: "+next, w))
	}
	if one != nil && len(got)+len(waits)+len(going) == 0 {
		got = []listRow{{Kind: lrSummary, Left: "No plan yet", Dim: true}}
	}
	parts := [][]listRow{append(about, got...), waits, going}
	if room.waitsFirst {
		parts = [][]listRow{about, waits, got, going}
	}
	var rows []listRow
	for _, part := range parts {
		if len(rows) > 0 && len(part) > 0 {
			rows = append(rows, listRow{Kind: lrText})
		}
		rows = append(rows, part...)
	}
	for i := range rows {
		rows[i].Summary = true
	}
	return rows
}

// summaryRow is text in one row of w cells, after symbol when it has one.
func summaryRow(symbol, text string, w int) listRow {
	if symbol != "" {
		w -= 2
	}
	return listRow{Kind: lrSummary, Symbol: symbol, Left: ansi.Truncate(text, w, "…")}
}

// keeping is name and end in w cells, the name cut when they're longer.
func keeping(name, end string, w int) string {
	return ansi.Truncate(name, max(w-ansi.StringWidth(end), 1), "…") + end
}

// gotTo is how far project p has got: by the plan of the one agent in it, else
// by its cards.
func (m *Model) gotTo(p protocol.ProjectInfo, one *protocol.TabInfo, w int) []listRow {
	if one != nil {
		if a := accountOf(*one); a.PlanTotal > 0 {
			of := strconv.Itoa(min(a.PlanDone, a.PlanTotal)) + " of " + strconv.Itoa(a.PlanTotal)
			words := []string{of + " steps done", of}
			if planNotUpdated(*one, m.summariesOff) {
				words = []string{of + " steps done, not updated", of + ", not updated", "not updated"}
			}
			return []listRow{{Kind: lrSummary, Left: planBar(a.PlanDone, a.PlanTotal) + " " + firstWhole(w-min(a.PlanTotal, maxPlanCells)-1, words...)}}
		}
	}
	all := p.CardsDone + p.CardsDoing + p.CardsTodo
	if p.CardsDone+p.CardsDoing == 0 {
		return nil // cards nobody has begun are ideas, and no measure of it
	}
	done := strconv.Itoa(p.CardsDone) + " of " + strconv.Itoa(all) + " done"
	words := []string{done}
	if p.CardsDoing > 0 {
		words = []string{done + ", " + strconv.Itoa(p.CardsDoing) + " going", done}
	}
	return []listRow{{Kind: lrSummary, Left: planBar(p.CardsDone, all) + " " + firstWhole(w-min(all, maxPlanCells)-1, words...)}}
}

// askedRows is how many decisions wait in the project, whichever session asked,
// and the one that has held a session up longest, its title in lines rows at most.
// With none held up it's left out when one session has them all and its row below
// says how many.
func (m *Model) askedRows(project string, agents []protocol.TabInfo, w, lines int) []listRow {
	var tabs []protocol.TabInfo
	for _, t := range m.allTabs {
		if t.ProjectID == project {
			tabs = append(tabs, t)
		}
	}
	var held *protocol.TabInfo
	for i, t := range agents {
		if t.HeldUp != nil && t.HeldUp.Decision != "" && (held == nil || t.HeldUp.At < held.HeldUp.At) {
			held = &agents[i]
		}
	}
	n := decisionCount(m, tabs)
	if held != nil {
		n = max(n, 1+held.HeldUp.More) // its badge can come later
	}
	if n == 0 {
		return nil
	}
	head := plural(n, "decision") + " wait"
	if n == 1 {
		head += "s"
	}
	if held == nil && m.countedBelow(project, tabs) {
		return nil
	}
	if held == nil {
		return []listRow{summaryRow("◆", firstWhole(w-2, head+" for you", head), w)}
	}
	who := m.shortName(*held)
	words := []string{head + ". Holding up " + who + ":", head + ". Holding up " + who, head + ". " + who + " held up:", head + ":"}
	if len(agents) == 1 {
		words = []string{head + ". Holding it up:", head + ":"}
	}
	rows := []listRow{summaryRow("◆", firstWhole(w-2, words...), w)}
	for _, r := range wrapTo(cleanWhole(held.HeldUp.Decision), w-2, lines) {
		rows = append(rows, listRow{Kind: lrSummary, Left: "  " + r})
	}
	return rows
}

// countedBelow reports whether all the decisions that wait in the project are one
// session's, of tabs, whose row in the list has the count. It goes by what's folded
// and not by what's scrolled, so that the summary stays put as the list moves.
func (m *Model) countedBelow(project string, tabs []protocol.TabInfo) bool {
	tabs = slices.DeleteFunc(tabs, func(t protocol.TabInfo) bool { return decisionCount(m, []protocol.TabInfo{t}) == 0 })
	if len(tabs) != 1 {
		return false
	}
	if p := m.projectInfo(project); tabs[0].ID == p.Main {
		return !isHome(p) // a repo's main agent has no count on its row
	}
	b, list := m.shell.list, listSessionTabs(m, barorder.Rows(m.allTabs, m.projects, project))
	rows := []listRow{{Kind: lrHeading, Group: "sessions"}}
	if sessions := listSessionRows(m, list, m.now()); m.grouped() {
		rows = append(rows, m.bayRows(sessions, list)...)
	} else {
		rows = append(rows, sessions...)
	}
	return slices.ContainsFunc(b.foldRows(m, rows), func(r listRow) bool { return r.Tab == tabs[0].ID })
}

// shortName is what the summary calls a session: its key, as its row under
// SESSIONS starts with it, else its title, and the main agent what its own row
// calls it.
func (m *Model) shortName(t protocol.TabInfo) string {
	if t.Key == "main" || t.Role == "harness" {
		return cmp.Or(harnessWord(m.projects, t), projectHarnessName)
	}
	return ansi.Truncate(cmp.Or(cleanWhole(t.Key), tabTitle(t)), 16, "…")
}

// needsNow reports whether t has a question or a flag up, at work or not.
func needsNow(t protocol.TabInfo) bool { return asksUser(t) || t.NeedsYou != "" || t.Look != "" }

// needsRows is the sessions that need the user for something other than a
// decision, each with what for: most at most, the last saying how many more. The
// one agent is left out while the Session block says it.
func (m *Model) needsRows(agents []protocol.TabInfo, one *protocol.TabInfo, w, most int) []listRow {
	if one != nil && m.Selection().Tab == one.ID && m.shell.session.shows(m) {
		return nil
	}
	type need struct{ symbol, name, what string }
	var all []need
	for _, t := range agents {
		n := need{symbol: "●", name: m.shortName(t) + " needs you"}
		switch {
		case needsNow(t):
			if ask := cmp.Or(cleanWhole(t.NeedsYou), cleanWhole(t.Look)); ask != "" {
				n.what = ": " + ask
			}
		case t.State == "error":
			n = need{"✗", m.shortName(t), " " + stoppedText(t)}
		default:
			continue
		}
		all = append(all, n)
	}
	var rows []listRow
	for i, n := range all {
		if left := len(all) - i - 1; i == most-1 && left > 0 {
			return append(rows, summaryRow(n.symbol, keeping(n.name+n.what, ", and "+strconv.Itoa(left)+" more", w-2), w))
		}
		rows = append(rows, summaryRow(n.symbol, n.name+n.what, w))
	}
	return rows
}

// countedRows is how many sessions are at work and how many have finished, those
// that wait for the user left out, as they have rows of their own. The main agent
// counts as neither.
func countedRows(p protocol.ProjectInfo, agents []protocol.TabInfo) []listRow {
	building, finished := 0, 0
	for _, t := range agents {
		switch {
		case t.ID == p.Main || needsNow(t) || t.Stuck != nil || t.HeldUp != nil || decisionBlocked(t):
		case t.State == "working":
			building++
		case t.State == "done" && !waitsNow(t):
			finished++
		}
	}
	symbol, words := "◌", ""
	switch {
	case building > 0 && finished > 0:
		words = strconv.Itoa(building) + " building, " + strconv.Itoa(finished) + " finished"
	case building > 0:
		words = strconv.Itoa(building) + " building"
	case finished > 0:
		symbol, words = "✓", plural(finished, "session")+" finished"
	default:
		return nil
	}
	return []listRow{{Kind: lrSummary, Symbol: symbol, Left: words}}
}

// activeStep is the plan step of t that is under way, and its number from 1, 0
// for none.
func activeStep(t protocol.TabInfo) (protocol.PlanStep, int) {
	if t.Record == nil {
		return protocol.PlanStep{}, 0
	}
	i := slices.IndexFunc(t.Record.Plan, func(s protocol.PlanStep) bool { return s.Status == "active" })
	if i < 0 {
		return protocol.PlanStep{}, 0
	}
	return t.Record.Plan[i], i + 1
}

// doingRows is what the one agent t of project p is on: its plan's step, else
// what it last said it was doing, with how long ago that was and how much has
// finished since. What InOut wrote says when it's no longer kept up.
func (m *Model) doingRows(p protocol.ProjectInfo, t protocol.TabInfo, w, lines int) []listRow {
	wrapped := func(symbol, text string) (rows []listRow) {
		lead := ""
		if symbol != "" {
			lead = "  "
		}
		for i, r := range wrapTo(text, w-len(lead), lines) {
			if i == 0 {
				rows = append(rows, listRow{Kind: lrSummary, Symbol: symbol, Left: r})
				continue
			}
			rows = append(rows, listRow{Kind: lrSummary, Left: lead + r})
		}
		return rows
	}
	if s, n := activeStep(t); n > 0 {
		if t.State == "working" && !needsNow(t) {
			return wrapped("◌", cleanWhole(s.Text))
		}
		return wrapped("", "Step "+strconv.Itoa(n)+": "+cleanWhole(s.Text))
	}
	a := accountOf(t)
	if a.Now == "" {
		return nil
	}
	if off := notUpdated(t, a.Now, m.summariesOff, m.now()); off != "" {
		return wrapped("", off+a.Now)
	}
	label := "Now"
	if a.At > 0 {
		if ago := m.now().Sub(time.Unix(a.At, 0)); ago >= time.Minute {
			label += ", " + workingFor(ago) + " ago"
		}
		if since := finishedSince(p, a.At); since != "" {
			label += ", " + since + " finished since"
		}
	}
	return wrapped("", label+": "+a.Now)
}

// finishedSince is how many things finished in p after at, "" for none. Only the
// last few are known here, so when they all did it's "3 or more".
func finishedSince(p protocol.ProjectInfo, at int64) string {
	n := 0
	for _, f := range p.Finished {
		if f.At > at {
			n++
		}
	}
	switch {
	case n == 0:
		return ""
	case n == len(p.Finished) && n > 2:
		return strconv.Itoa(n) + " or more"
	}
	return strconv.Itoa(n)
}

// finishedRows is what finished last, most at most: a card or a status post, with
// its time today or else its day, or the last step done of the one agent's plan.
func finishedRows(p protocol.ProjectInfo, one *protocol.TabInfo, w, most int, now time.Time) []listRow {
	var rows []listRow
	for _, f := range p.Finished[:min(most, len(p.Finished))] {
		at := time.Unix(f.At, 0).In(now.Location())
		when := timetext.Day(at)
		if when == timetext.Day(now) && at.Year() == now.Year() {
			when = timetext.Time(at)
		}
		rows = append(rows, summaryRow("✓", keeping(cleanWhole(f.Text), " · "+when, w-2), w))
	}
	if len(rows) > 0 || most == 0 || one == nil || one.Record == nil {
		return rows
	}
	for _, s := range slices.Backward(one.Record.Plan) {
		if s.Status == "done" {
			return []listRow{summaryRow("✓", cleanWhole(s.Text), w)}
		}
	}
	return nil
}

// nextUp is what's next: the one agent's next step, else the first card to do.
func nextUp(p protocol.ProjectInfo, one *protocol.TabInfo) string {
	if one != nil && one.Record != nil {
		_, at := activeStep(*one)
		for _, s := range one.Record.Plan[at:] {
			if s.Status != "done" && s.Status != "active" {
				return cleanWhole(s.Text)
			}
		}
	}
	return cleanWhole(p.NextCard)
}

// squeezed is rows, which are more than the h there are, with the project's
// summary in less room: in as much as fits, or, when the list scrolls whatever
// it has, in no more than three eighths of the list.
func (m *Model) squeezed(rows []listRow, w, h int) []listRow {
	at := slices.IndexFunc(rows, func(r listRow) bool { return r.Summary })
	if at < 0 {
		return rows
	}
	n := 0
	for at+n < len(rows) && rows[at+n].Summary {
		n++
	}
	p := m.projectInfo(m.viewed())
	var capped []listRow
	for level := range summaryRooms {
		s := slices.DeleteFunc(m.summaryRows(p, w, level), listRow.spacer)
		if len(rows)-n+len(s) <= h {
			return slices.Concat(rows[:at], s, rows[at+n:])
		}
		if capped == nil && (len(s) <= max(h*3/8, sessionMinRows) || level == len(summaryRooms)-1) {
			capped = s
		}
	}
	return slices.Concat(rows[:at], capped, rows[at+n:])
}

// summaryText is such a row's text, its bar in the plan's colour.
func (m *Model) summaryText(s string) (bar, rest string) {
	rest = strings.TrimLeft(s, "▰▱")
	return s[:len(s)-len(rest)], rest
}
