package app

// This file is the project's summary, at the top of the sessions list: what
// it's for, how far it has got, the decisions and sessions that wait for the
// user, what's being built, what finished last and what's next. It's counted from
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

	"github.com/AaronMachin/inout/internal/protocol"
)

// summaryRoom is the most rows, or things, each part of the summary has.
type summaryRoom struct {
	about, asked, needs, building, doing, finished, next int
	askedFirst                                           bool // the decisions go over how far it has got
}

// summaryRooms is the summary with all its rows, then in less and less room:
// what has finished goes first, and what waits for the user stays.
var summaryRooms = []summaryRoom{
	{about: maxAboutRows, asked: 2, needs: 3, building: 3, doing: 2, finished: 3, next: 1},
	{about: maxAboutRows, asked: 2, needs: 3, building: 3, doing: 2, finished: 1, next: 1},
	{about: 3, asked: 2, needs: 3, building: 1, doing: 1, finished: 1, next: 1},
	{about: 2, asked: 2, needs: 2, building: 1, doing: 1, finished: 1, next: 1},
	{about: 2, asked: 1, needs: 1, building: 1, doing: 1, next: 1, askedFirst: true},
	{about: 1, asked: 1, needs: 1, building: 1, doing: 1, askedFirst: true},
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
// summaryRooms[level].
func (m *Model) summaryRows(p protocol.ProjectInfo, w, level int) []listRow {
	room, now := summaryRooms[level], m.now()
	agents := m.agentsIn(p.ID)
	var one *protocol.TabInfo
	if len(agents) == 1 {
		one = &agents[0]
	}
	rows := aboutRows(m, p, w, room.about)
	got, asked := gotTo(p, one, w), m.askedRows(p.ID, agents, w, room.asked)
	if room.askedFirst {
		got, asked = asked, got
	}
	rest := slices.Concat(got, asked, m.needsRows(agents, one, w, room.needs))
	if one != nil {
		rest = append(rest, doingRows(p, *one, w, room.doing, now)...)
	} else {
		rest = append(rest, buildingRows(p, agents, w, room.building)...)
	}
	rest = append(rest, finishedRows(p, one, w, room.finished, now)...)
	if next := nextUp(p, one); next != "" && room.next > 0 {
		rest = append(rest, summaryRow("", "Next: "+next, w))
	}
	if len(rest) == 0 && one != nil {
		rest = append(rest, listRow{Kind: lrSummary, Left: "No plan yet", Dim: true})
	}
	rows = append(rows, rest...)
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
func gotTo(p protocol.ProjectInfo, one *protocol.TabInfo, w int) []listRow {
	if one != nil {
		if a := accountOf(*one); a.PlanTotal > 0 {
			of := strconv.Itoa(min(a.PlanDone, a.PlanTotal)) + " of " + strconv.Itoa(a.PlanTotal)
			return []listRow{{Kind: lrSummary, Left: planBar(a.PlanDone, a.PlanTotal) + " " + firstWhole(w-min(a.PlanTotal, maxPlanCells)-1, of+" steps done", of)}}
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
func (m *Model) askedRows(project string, agents []protocol.TabInfo, w, lines int) []listRow {
	var tabs []protocol.TabInfo
	for _, t := range m.allTabs {
		if t.ProjectID == project {
			tabs = append(tabs, t)
		}
	}
	var held *protocol.TabInfo
	for i, t := range agents {
		if t.Stuck != nil && t.Stuck.Decision != "" && (held == nil || t.Stuck.At < held.Stuck.At) {
			held = &agents[i]
		}
	}
	n := decisionCount(m, tabs)
	if held != nil {
		n = max(n, 1+held.Stuck.More) // its badge can come later
	}
	if n == 0 {
		return nil
	}
	head := plural(n, "decision") + " wait"
	if n == 1 {
		head += "s"
	}
	if held == nil {
		return []listRow{summaryRow("◆", firstWhole(w-2, head+" for you", head), w)}
	}
	who := shortName(*held)
	words := []string{head + ". Holding up " + who + ":", head + ". Holding up " + who, head + ". " + who + " held up:", head + ":"}
	if len(agents) == 1 {
		words = []string{head + ". Holding it up:", head + ":"}
	}
	rows := []listRow{summaryRow("◆", firstWhole(w-2, words...), w)}
	for _, r := range wrapTo(cleanWhole(held.Stuck.Decision), w-2, lines) {
		rows = append(rows, listRow{Kind: lrSummary, Left: "  " + r})
	}
	return rows
}

// shortName is what the summary calls a session: its key, as its row under
// SESSIONS starts with it, else its title.
func shortName(t protocol.TabInfo) string {
	if t.Key == "main" {
		return "main agent"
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
		n := need{symbol: "●", name: shortName(t) + " needs you"}
		switch {
		case needsNow(t):
			if ask := cmp.Or(cleanWhole(t.NeedsYou), cleanWhole(t.Look)); ask != "" {
				n.what = ": " + ask
			}
		case t.State == "error":
			n = need{"✗", shortName(t), " " + stoppedText(t)}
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

// buildingRows is the sessions at work, most at most, the last saying how many
// more. The main agent is only among them when no other is.
func buildingRows(p protocol.ProjectInfo, agents []protocol.TabInfo, w, most int) []listRow {
	var names []string
	main := false
	for _, t := range agents {
		if t.State != "working" || needsNow(t) {
			continue
		}
		if t.ID == p.Main {
			main = true
			continue
		}
		names = append(names, tabLabel(t))
	}
	if len(names) == 0 && main {
		names = []string{"The main agent is working"}
	}
	var rows []listRow
	for i, name := range names {
		if left := len(names) - i - 1; i == most-1 && left > 0 {
			return append(rows, summaryRow("◌", keeping(name, ", and "+strconv.Itoa(left)+" more", w-2), w))
		}
		rows = append(rows, summaryRow("◌", name, w))
	}
	return rows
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
// finished since.
func doingRows(p protocol.ProjectInfo, t protocol.TabInfo, w, lines int, now time.Time) []listRow {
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
	label := "Now"
	if a.At > 0 {
		if ago := now.Sub(time.Unix(a.At, 0)); ago >= time.Minute {
			label += ", " + workingFor(ago) + " ago"
		}
		since := 0
		for _, f := range p.Finished {
			if f.At > a.At {
				since++
			}
		}
		if since > 0 {
			label += ", " + strconv.Itoa(since) + " finished since"
		}
	}
	return wrapped("", label+": "+a.Now)
}

// finishedRows is what finished last, newest first, most at most: cards and
// status posts, else the last step done of the one agent's plan.
func finishedRows(p protocol.ProjectInfo, one *protocol.TabInfo, w, most int, now time.Time) []listRow {
	var rows []listRow
	for _, f := range p.Finished[:min(most, len(p.Finished))] {
		rows = append(rows, summaryRow("✓", keeping(cleanWhole(f.Text), " · "+clockTime(f.At, now), w-2), w))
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
		s := m.summaryRows(p, w, level)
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
