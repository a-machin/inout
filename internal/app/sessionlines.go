package app

// This file is what the Session block says about a session, worked out from
// the tab's facts alone: its lines, its links and how each is written. The
// block (sessionblock.go) and Claude's record (recordfloat.go) both draw
// from here, so they never disagree. A fact that isn't known leaves its
// line out: no line is filled with a guess.

import (
	"cmp"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/stage"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/timetext"
)

// sessionFacts is what the block and the record say a session by.
type sessionFacts struct {
	Tab       protocol.TabInfo
	Badge     string  // the decisions plugin's badge on the tab ("◆ 1"), "" for none
	Label     lineSeg // a plugin's word for it (tab.label: "review"), empty for none
	Num       int     // its number in column 2, 0 for none
	Main      bool    // it's its project's main agent, or the top harness
	Home      string  // A's home folder, drawn as ~
	Now       time.Time
	Projects  []protocol.ProjectInfo // what a harness is called goes by its project
	Same      []samePlace            // the sessions with unmerged changes in the same place
	WaitedFor int                    // how many sessions wait for this one
	// SummariesOff is that token use is low, so InOut writes no summaries by itself.
	SummariesOff bool
	CarryAt      int64 // when its project's stopped sessions carry on, 0 for not set
	// Low is that token use is low.
	Low bool
	// AsksClosing is that InOut asks closing questions by itself.
	AsksClosing bool
	// Decides and Tells are how much it decides without the user, "" while nobody
	// says, and how it says it's stuck, each in words and in fewer.
	Decides, Tells [2]string
}

// sessionKind is what sort of session a tab is, for what its block shows.
type sessionKind int

const (
	kindClaudeRecord sessionKind = iota // a Claude that keeps a record
	kindClaudeBare                      // a Claude that doesn't (yet)
	kindShell                           // a shell or another program
	kindHarness                         // a harness: the main agent
)

// kindOf is what sort of session t is; harness says it's a main agent.
func kindOf(t protocol.TabInfo, harness bool) sessionKind {
	switch {
	case harness:
		return kindHarness
	case !hasClaude(t):
		return kindShell
	case t.Record != nil:
		return kindClaudeRecord
	}
	return kindClaudeBare
}

// lineAct is what a click on a piece of a line does.
type lineAct int

const (
	actNone lineAct = iota
	actDecisions
	actClose
	actKeep
	actPoints          // opens the user's points
	actRecord          // the session's record, which has all of the closing answers
	actWaits           // opens what sessions are waiting for
	actLoose           // opens its loose ends
	actTour            // opens the tour of its change
	actTokenUse        // opens Settings on the token use setting
	actDecides         // opens the two sliders
	actProjectDecides  // opens them on the project's
	actProjectSettings // opens the project's settings page
	actStopBack        // puts a slider back on what it follows
	actStops           // the first stop of the sliders (decides.go); the rest follow it
)

// lineSeg is a piece of a line in one style.
type lineSeg struct {
	text  string
	style lipgloss.Style
	act   lineAct
}

// styledLine is one line of the block: its pieces, left to right.
type styledLine []lineSeg

// text is the line without its colours.
func (l styledLine) text() string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.text)
	}
	return b.String()
}

// render is the line as drawn.
func (l styledLine) render() string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.style.Render(s.text))
	}
	return b.String()
}

// actAt is what a click on cell x of the line does.
func (l styledLine) actAt(x int) lineAct {
	at := 0
	for _, s := range l {
		w := ansi.StringWidth(s.text)
		if x >= at && x < at+w {
			return s.act
		}
		at += w
	}
	return actNone
}

// fit is the line cut to w cells, ending "…" when it was cut.
func (l styledLine) fit(w int) styledLine {
	if ansi.StringWidth(l.text()) <= w {
		return l
	}
	var out styledLine
	for _, s := range l {
		sw := ansi.StringWidth(s.text)
		if sw < w {
			out = append(out, s)
			w -= sw
			continue
		}
		// The line is longer than w, so this piece or what's after it goes.
		s.text = ansi.Truncate(s.text, max(w-1, 0), "") + "…"
		if w <= 0 {
			s.text = ""
		}
		return append(out, s)
	}
	return out
}

// wrapTo is s in at most n lines of w cells, the last ending "…" when there
// was more.
func wrapTo(s string, w, n int) []string {
	if s == "" || w <= 0 || n <= 0 {
		return nil
	}
	lines := strings.Split(ansi.Wrap(s, w, ""), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	if len(lines) > n {
		lines = lines[:n]
		lines[n-1] = strings.TrimRight(ansi.Truncate(lines[n-1], w-1, ""), " ") + "…"
	}
	return lines
}

// sessionName is what the Session block calls a session: tabLabel uncut, a
// harness by what it is, and a main agent outside a project by its tab's
// name alone.
func sessionName(projects []protocol.ProjectInfo, t protocol.TabInfo) string {
	if h := harnessWord(projects, t); h != "" {
		return h
	}
	if cleanWhole(t.Key) == "main" {
		return cleanWhole(t.Name)
	}
	return strings.TrimSpace(cleanWhole(t.Key) + " " + titleOf(t, cleanWhole))
}

// sinceFor is how long t's Claude has been in its state ("2m"), "" when
// that isn't known.
func sinceFor(t protocol.TabInfo, now time.Time) string {
	if t.Since == 0 {
		return ""
	}
	return workingFor(now.Sub(time.Unix(t.Since, 0)))
}

// clockTime is when at (unix seconds) was: "10:58" today, else "14 Dec 10:58".
func clockTime(at int64, now time.Time) string {
	t := time.Unix(at, 0).In(now.Location())
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return timetext.Time(t)
	}
	return timetext.DayTime(t)
}

// stateLine is what the session's Claude is doing and since when, with the
// tool it's running: "◌ working 2m · Edit text.go". It's empty for a Claude
// whose state isn't known yet. A plugin's word for a session that isn't
// working comes last ("✓ finished 14:54 · review"): while it works, the word
// is from before.
func stateLine(th theme.Theme, f sessionFacts) styledLine {
	t := f.Tab
	style := func(s string, l lipgloss.Style) lineSeg { return lineSeg{text: s, style: l} }
	purple := lipgloss.NewStyle().Foreground(th.NeedsYou)
	muted := lipgloss.NewStyle().Foreground(th.Muted)
	after := func(word, d string) string { return strings.TrimRight(word+" "+d, " ") }
	var l styledLine
	switch {
	case t.State == "needs_you" || t.NeedsYou != "":
		l = styledLine{style(after("● needs you", sinceFor(t, f.Now)), purple)}
	case t.State == "error":
		s := "✗ " + stoppedText(t)
		if d := sinceFor(t, f.Now); d != "" {
			s += " · " + d
		}
		l = styledLine{style(s, lipgloss.NewStyle().Foreground(th.Red))}
	case t.State == "paused":
		l = styledLine{style(after("‖ paused", sinceFor(t, f.Now)), muted)}
	case t.State == "working":
		s := after("◌ working", sinceFor(t, f.Now))
		if t.Background > 0 {
			s += " · " + strconv.Itoa(t.Background) + " in the background"
		}
		if tool := cleanWhole(t.Tool); tool != "" {
			s += " · " + tool
		}
		l = styledLine{style(s, lipgloss.NewStyle().Foreground(th.Working))}
	case waitsNow(t):
		w, _ := openWait(t)
		l = styledLine{style(waitMark+" waiting "+workingFor(f.Now.Sub(time.Unix(w.Since, 0))), muted)}
	case t.State == "done", mostlyDone(t) > 0:
		at := ""
		if t.Since != 0 {
			at = clockTime(t.Since, f.Now)
		}
		if n := mostlyDone(t); n > 0 { // the count first, as the end is what's cut
			warn := lipgloss.NewStyle().Foreground(th.Running)
			l = styledLine{{text: "✓ " + mostlyDoneWords + " · " + plural(n, "loose end"), style: warn, act: actLoose}}
			if at != "" {
				l = append(l, lineSeg{text: " · " + at, style: warn, act: actLoose})
			}
			break
		}
		l = styledLine{style(after("✓ finished", at), lipgloss.NewStyle().Foreground(th.Done))}
	case !t.Running && t.Kind == "shell":
		// Running is a program in the shell, not the shell itself.
		l = styledLine{style("shell at its prompt", muted)}
	case !t.Running:
		l = styledLine{style("not running", muted)}
	}
	if t.Look != "" {
		l = append(styledLine{style("✦ ", purple)}, l...)
	} else if decisionBlocked(t) && t.State == "done" {
		l = append(styledLine{style("◆ ", purple)}, l...)
	}
	if f.Label.text != "" && len(l) > 0 && (t.State != "working" || t.NeedsYou != "") {
		l = append(l, style(" · ", muted), f.Label)
	}
	return l
}

// maxPlanCells is the most cells a plan's bar has; a longer plan is scaled.
const maxPlanCells = 10

// planBar is done of total as a bar, a cell for each step up to
// maxPlanCells: "▰▰▰▱▱".
func planBar(done, total int) string {
	cells := min(total, maxPlanCells)
	full := min(done, total)
	if total > maxPlanCells {
		full = full * maxPlanCells / total
	}
	return strings.Repeat("▰", full) + strings.Repeat("▱", cells-full)
}

// decisionText is the decisions plugin's badge in words: "◆ 1" is "◆ 1
// decision", and "↗" (answers held, none open) "↗ held".
func decisionText(badge string) string {
	badge = cleanLine(badge)
	if n := openDecisions(badge); n > 0 {
		return "◆ " + plural(n, "decision")
	}
	if strings.HasPrefix(badge, "↗") {
		return "↗ held"
	}
	return ""
}

// openDecisions is how many decisions the plugin's badge says are open.
func openDecisions(badge string) int {
	num, ok := strings.CutPrefix(badge, "◆")
	if !ok {
		return 0
	}
	fields := strings.Fields(num)
	if len(fields) == 0 {
		return 0
	}
	n, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0
	}
	return n
}

// sessionLink is one thing a session links to: a URL from its record, or
// its branch, which opens the folder at Path.
type sessionLink struct {
	Label, URL, Path, State string
	Ask                     string // a question to ask the Ask next, which the record walks as a link
}

// sessionLinks is what tab walks on a session: its branch, then its
// record's links in order.
func sessionLinks(t protocol.TabInfo) []sessionLink {
	var out []sessionLink
	if t.Branch != "" {
		out = append(out, sessionLink{Label: "branch " + cleanWhole(t.Branch), Path: t.Repo})
	}
	if t.Record == nil {
		return out
	}
	for _, l := range t.Record.Links {
		out = append(out, linkOf(l))
	}
	return out
}

// linkOf is l as a session's link: its label, else what linkKind calls it.
func linkOf(l protocol.SessionLink) sessionLink {
	label := cleanWhole(l.Label)
	if label == "" {
		label = linkKind(l)
	}
	return sessionLink{Label: label, URL: l.URL, State: cleanWhole(l.State)}
}

// linkKind is what to call a link its record gave no label: what it is
// ("PR", "ticket"), a file's name, else the site it's on.
func linkKind(l protocol.SessionLink) string {
	if l.Kind == "pr" {
		return "PR"
	}
	u, err := url.Parse(l.URL)
	switch {
	case err == nil && u.Host == "" && u.Path != "":
		return cleanWhole(filepath.Base(u.Path))
	case l.Kind != "":
		return cleanWhole(l.Kind)
	case err == nil && u.Host != "":
		return cleanWhole(u.Host)
	}
	return cleanWhole(l.URL)
}

// linkLabel is l as it's drawn: "PR 412 open".
func linkLabel(l sessionLink) string {
	return strings.TrimRight(l.Label+" "+l.State, " ")
}

// contextPercent is how full t's Claude's context is, 0 when not known.
func contextPercent(t protocol.TabInfo) int {
	if t.ContextWindow <= 0 || t.ContextUsed <= 0 {
		return 0
	}
	return t.ContextUsed * 100 / t.ContextWindow
}

// account is what a session says about itself, from its record and the
// built-in summary.
type account struct {
	Summary             string
	Now                 string
	At                  int64 // when Now (or, with none, Summary) was written
	Old                 bool  // At is before A's last prompt
	PlanDone, PlanTotal int
}

// accountOf is what t says about itself. Each field comes from the agent's
// record, and from the summary InOut writes when the record's is empty.
// Now is the exception: one the agent wrote before A's last prompt gives
// way to a newer one from the built-in summary.
func accountOf(t protocol.TabInfo) account {
	rec, auto := t.Record, t.Auto
	if rec == nil {
		rec = &protocol.SessionRecord{}
	}
	if auto == nil {
		auto = &protocol.SessionRecord{}
	}
	var a account
	summaryAt := rec.UpdatedAt
	if a.Summary = cleanWhole(rec.Summary); a.Summary == "" {
		a.Summary, summaryAt = cleanWhole(auto.Summary), auto.UpdatedAt
	}
	a.PlanDone, a.PlanTotal = rec.PlanDone, rec.PlanTotal
	if a.PlanTotal <= 0 {
		a.PlanDone, a.PlanTotal = auto.PlanDone, auto.PlanTotal
	}
	recNow, autoNow := cleanWhole(rec.Now), cleanWhole(auto.Now)
	switch {
	case recNow != "" && (t.PromptAt == 0 || rec.UpdatedAt >= t.PromptAt):
		a.Now, a.At = recNow, rec.UpdatedAt
	case recNow != "" && (autoNow == "" || auto.UpdatedAt <= rec.UpdatedAt):
		a.Now, a.At = recNow, rec.UpdatedAt
	case autoNow != "":
		a.Now, a.At = autoNow, auto.UpdatedAt
	default:
		a.At = summaryAt
	}
	a.Old = a.At > 0 && t.PromptAt > 0 && a.At < t.PromptAt
	return a
}

// nowLabel is what starts the Now row: "Now: ", or "At 14:02: " when it was
// written before A's last prompt.
func nowLabel(a account, now time.Time) string {
	if a.Old {
		return "At " + clockTime(a.At, now) + ": "
	}
	return "Now: "
}

// How many rows the block gives each part of what a session says.
const (
	summaryRows  = 3
	nowRows      = 2
	questionRows = 3
	noteTextRows = 2
	testRows     = 3
	waitRows     = 2
)

// actedName is the fewest cells of whose main agent it was worth showing.
const actedName = 4

// withActed adds the last thing a main agent did to the session ("InOut
// typed 14:02") to the end of the first of rows with room for it, its name
// cut when that's what it takes. With no room it's left out: it never gets a
// row of its own.
func withActed(f sessionFacts, w int, muted lipgloss.Style, rows ...*styledLine) {
	a := f.Tab.Acted
	if a == nil {
		return
	}
	by, rest := cleanWhole(a.By), " "+cleanWhole(a.Did)+" "+clockTime(a.At, f.Now)
	need := min(ansi.StringWidth(by), actedName)
	for _, l := range rows {
		room := w - ansi.StringWidth(l.text()+" · "+rest)
		if len(*l) > 0 && room >= need {
			*l = append(*l, lineSeg{text: " · " + ansi.Truncate(by, room, "…") + rest, style: muted})
			return
		}
	}
}

// stageNames is each stage as the Session block says it.
var stageNames = map[string]string{stage.Plan: "Planning", stage.Build: "Building", stage.Test: "Testing", stage.Passed: "Passed", stage.Batch: "In a batch", stage.In: "In main"}

// stageLines is how far along a session is and why, "Building: 3 files not
// committed, no test run seen", over at most rows rows, nil when it has no stage.
func stageLines(th theme.Theme, f sessionFacts, w, rows int) []styledLine {
	name := stageNames[f.Tab.Stage]
	if name == "" {
		return nil
	}
	label, why := name, cleanWhole(f.Tab.StageWhy)
	if f.Tab.StageAt > 0 {
		label += " at " + clockTime(f.Tab.StageAt, f.Now)
	}
	label += ": "
	muted := lipgloss.NewStyle().Foreground(th.Muted)
	var out []styledLine
	for i, r := range wrapTo(label+why, w, rows) {
		if rest, ok := strings.CutPrefix(r, label); ok && i == 0 {
			out = append(out, styledLine{{text: label, style: lipgloss.NewStyle().Foreground(th.Text)}, {text: rest, style: muted}})
			continue
		}
		out = append(out, styledLine{{text: r, style: muted}})
	}
	return out
}

// blockLines is what the Session block says about a session, at most h
// lines of at most w cells: what it is, what it's doing, who else has changed
// the same place, what it's for,
// what it's doing now or asking, how far through its plan, the agent's
// notes, and its context and open decisions. When they don't all fit, the
// notes give way first (the last row says how many are left out), then the
// summary, then Now or the question, then rows from just above the context.
// With no room for a note, one row says how many there are.
func blockLines(th theme.Theme, f sessionFacts, w, h int) []styledLine {
	t := f.Tab
	muted := lipgloss.NewStyle().Foreground(th.Muted)
	text := lipgloss.NewStyle().Foreground(th.Text)
	purple := lipgloss.NewStyle().Foreground(th.NeedsYou)
	fit := func(rows []styledLine) []styledLine {
		for i := range rows {
			rows[i] = rows[i].fit(w)
		}
		return rows
	}
	// plain is s over at most n rows in style st.
	plain := func(s string, n int, st lipgloss.Style) []styledLine {
		var out []styledLine
		for _, r := range wrapTo(s, w, n) {
			out = append(out, styledLine{{text: r, style: st}})
		}
		return out
	}

	kind := kindOf(t, f.Main)
	name := styledLine{{text: sessionName(f.Projects, t), style: text.Bold(true)}}
	role := cleanWhole(t.RoleLabel)
	if kind == kindShell {
		if t.Kind != "agent" { // whose role, or name, says more
			role = cleanWhole(t.Kind)
		}
		if f.Num > 0 {
			name = append(styledLine{{text: strconv.Itoa(f.Num) + " ", style: muted}}, name...)
		}
	}
	if role != "" && !strings.EqualFold(role, sessionName(f.Projects, t)) {
		name = append(name, lineSeg{text: " · " + role, style: muted})
	}
	if a := cleanWhole(t.Agent); a != "" && !strings.EqualFold(a, sessionName(f.Projects, t)) {
		name = append(name, lineSeg{text: " · " + a, style: muted})
	}
	head := []styledLine{name}

	if kind == kindShell {
		if state := stateLine(th, f); t.OtherAgent != "" && len(state) > 0 {
			head = append(head, state)
			if ask := cmp.Or(cleanWhole(t.NeedsYou), cleanWhole(t.Look)); ask != "" {
				head = append(head, plain(ask, questionRows, purple)...)
			}
		}
		run := shellRun(t)
		if c := runningCommand(t); c != "" && (run == nil || !run.Ended) {
			head = append(head, styledLine{{text: "$ " + c, style: text}})
		}
		if run != nil {
			head = append(head, shellRunLine(th, run, f.Now))
		} else if ran := cleanWhole(t.RanBefore); ran != "" {
			head = append(head, styledLine{{text: "Last ran: ", style: muted}, {text: ran, style: text}})
		}
		if t.Cwd != "" {
			where := styledLine{{text: cleanWhole(folder(t.Cwd, f.Home, w)), style: text}}
			withActed(f, w, muted, &where)
			head = append(head, where)
		}
		return cutTo(fit(head), h)
	}

	state := stateLine(th, f)
	if mostlyDone(t) > 0 && len(state) > 1 && ansi.StringWidth(state.text()) > w {
		state = slices.Delete(state, 1, 2) // its time, which would be cut
	}
	if len(state) > 0 {
		const older = " · older build"
		if t.Stale && ansi.StringWidth(state.text())+ansi.StringWidth(older) <= w {
			state = append(state, lineSeg{text: older, style: muted})
		}
	}

	a := accountOf(t)
	var tail []styledLine
	var last styledLine
	if n := contextPercent(t); n > 0 {
		full := text
		if n >= 80 {
			full = lipgloss.NewStyle().Foreground(th.Running)
		}
		last = styledLine{{text: "Context ", style: muted}, {text: strconv.Itoa(n) + "%", style: full}}
	}
	if d := decisionText(f.Badge); d != "" {
		if len(last) > 0 {
			last = append(last, lineSeg{text: " · ", style: muted})
		}
		style := muted
		if openDecisions(f.Badge) > 0 {
			style = purple
		}
		last = append(last, lineSeg{text: d, style: style, act: actDecisions})
	}
	withActed(f, w, muted, &state, &last)
	if len(state) > 0 {
		head = append(head, state)
	}
	asks := t.NeedsYou != "" || t.Look != ""
	// under is what stands under the state line, in order, and last when its
	// stopped sessions carry on, which goes over the context. They share the
	// room the rest leaves (see shareRows), and with short they have a row each.
	under := func(short bool) [][]styledLine {
		if h < sameRoom && asks {
			return nil // what it asks comes first
		}
		most := func(n int) int {
			if short {
				return 1
			}
			return n
		}
		stageRows := most(2)
		if asks {
			stageRows = 1
		}
		var tests, budget, waits, carry []styledLine
		if ran := cleanWhole(t.Tests); ran != "" && t.State != "working" {
			label := "Tests at " + clockTime(t.TestsAt, f.Now) + ": "
			for i, r := range wrapTo(label+ran, w, most(testRows)) {
				if rest, ok := strings.CutPrefix(r, label); ok && i == 0 {
					tests = append(tests, styledLine{{text: label, style: muted}, {text: rest, style: text}})
					continue
				}
				tests = append(tests, styledLine{{text: r, style: text}})
			}
		}
		if b := budgetOf(f.Projects, t.ProjectID); b != "" {
			budget = plain(b, most(2), text)
		}
		waiting := waitLines(t, f.Now)
		for _, line := range waiting[:min(len(waiting), most(len(waiting)))] {
			for _, l := range plain(line, most(waitRows), text) {
				l[0].act = actWaits
				waits = append(waits, l)
			}
		}
		loose := looseLines(t, w, text)
		if short {
			loose = nil // the state line has the count
		}
		var see []seeWord
		if hasTour(t) {
			see = append(see, seeWord{"tour", actTour})
		}
		same := sameLines(th, f.Same, t.SameUntold)
		if f.CarryAt != 0 {
			carry = plain("Carrying on at "+timetext.Soon(time.Unix(f.CarryAt, 0), f.Now), 1, text)
		}
		return [][]styledLine{stageLines(th, f, w, stageRows), loose, seeLine(see, muted, text), tests, budget, waits, same[:min(len(same), most(len(same)))], carry}
	}
	if len(last) > 0 {
		tail = append(tail, last)
	}
	if row := decidesRow(f, w, muted); row != nil && (h >= sameRoom || !asks) {
		tail = append(tail, row)
	}

	// What it's for: its summary, else what A last asked.
	var summary []styledLine
	if a.Summary != "" {
		summary = plain(a.Summary, summaryRows, text)
	} else if a.Now == "" {
		if p := cleanWhole(t.LastPrompt); p != "" {
			summary = plain("\""+p+"\"", 2, muted)
		} else {
			summary = plain("No summary yet", 1, muted)
		}
	}
	var offRows []styledLine // under the summary, whose rows it doesn't take
	if off := summaryOff(f); off != "" {
		offRows = plain(off, 2, muted)
		for i := range offRows {
			offRows[i][0].act = actTokenUse
		}
		if a.Summary == "" && a.Now == "" && cleanWhole(t.LastPrompt) == "" {
			summary = nil // which would say there's none yet
		}
	}
	// What it's doing, or what it asks.
	var doing []styledLine
	switch ask := cleanWhole(t.NeedsYou); {
	case ask != "" || t.Look != "":
		if ask == "" {
			ask = cleanWhole(t.Look)
		}
		doing = plain(ask, questionRows, purple)
	case a.Now != "":
		label := nowLabel(a, f.Now)
		if summaryOff(f) == "" { // else the line above says it
			label = cmp.Or(notUpdated(t, a.Now, f.SummariesOff, f.Now), label)
		}
		for i, r := range wrapTo(label+a.Now, w, nowRows) {
			if rest, ok := strings.CutPrefix(r, label); ok && i == 0 {
				doing = append(doing, styledLine{{text: label, style: muted}, {text: rest, style: text}})
				continue
			}
			doing = append(doing, styledLine{{text: r, style: text}})
		}
	case a.Old && a.Summary != "" && summaryOff(f) == "":
		doing = plain("As of "+clockTime(a.At, f.Now), 1, muted)
	}
	var plan []styledLine
	if a.PlanTotal > 0 {
		plan = []styledLine{{
			{text: "Plan ", style: muted},
			{text: planBar(a.PlanDone, a.PlanTotal), style: lipgloss.NewStyle().Foreground(th.Plan)},
			{text: " " + strconv.Itoa(min(a.PlanDone, a.PlanTotal)) + " of " + strconv.Itoa(a.PlanTotal), style: text},
		}}
	}
	// The agent's notes, each in its own rows: whole, and cut to noteTextRows.
	// notes is the one in use.
	noteRows := func(n int) [][]styledLine {
		var out [][]styledLine
		for _, note := range t.AgentNotes {
			if note = cleanWhole(note); note == "" {
				continue
			}
			var rows []styledLine
			for i, r := range wrapTo(note, max(w-2, 1), n) {
				lead := "  "
				if i == 0 {
					lead = "- "
				}
				rows = append(rows, styledLine{{text: lead + r, style: text}})
			}
			out = append(out, rows)
		}
		return out
	}
	notes := noteRows(unbounded)
	notesAt := func(keep int) []styledLine {
		if keep <= 0 {
			return nil
		}
		heading := "Claude's notes"
		if t.AgentNotesAt > 0 {
			heading += " · " + clockTime(t.AgentNotesAt, f.Now)
		}
		out := []styledLine{{{text: heading, style: muted}}}
		for _, rows := range notes[:keep] {
			out = append(out, rows...)
		}
		if left := len(notes) - keep; left == 1 {
			out = append(out, styledLine{{text: "+1 more note", style: muted}})
		} else if left > 1 {
			out = append(out, styledLine{{text: "+" + strconv.Itoa(left) + " more notes", style: muted}})
		}
		return out
	}

	// countRow is the one row that says there are notes when none fit.
	countRow := func() []styledLine {
		if len(notes) == 0 {
			return nil
		}
		word := "notes"
		if len(notes) == 1 {
			word = "note"
		}
		return []styledLine{{{text: strconv.Itoa(len(notes)) + " " + word + " from Claude", style: muted}}}
	}

	// stepRows is the plan's steps in at most n rows: round the one being
	// done, the rest counted.
	var steps []protocol.PlanStep
	if t.Record != nil && len(t.Record.Plan) > 0 && a.PlanTotal > 0 {
		steps = t.Record.Plan
	}
	stepRows := func(n int) []styledLine {
		if len(steps) == 0 || n < 1 {
			return nil
		}
		total := max(a.PlanTotal, len(steps))
		if n >= total {
			n = total
		}
		shown, from := n, 0
		if n < total {
			shown = min(n-1, len(steps)) // the last row counts the rest
		}
		if shown < 1 {
			return nil
		}
		active := max(slices.IndexFunc(steps, func(s protocol.PlanStep) bool { return s.Status == "active" }), 0)
		from = max(min(active-(shown-1)/2, len(steps)-shown), 0)
		var out []styledLine
		for i := from; i < from+shown && i < len(steps); i++ {
			s := steps[i]
			mark, style := lineSeg{text: "  "}, muted
			switch s.Status {
			case "done":
				mark, style = lineSeg{text: "✓ ", style: lipgloss.NewStyle().Foreground(th.Done)}, text
			case "active":
				mark, style = lineSeg{text: "◌ ", style: lipgloss.NewStyle().Foreground(th.Working)}, text
			case "blocked":
				mark, style = lineSeg{text: "! ", style: lipgloss.NewStyle().Foreground(th.Running)}, text
			}
			line := styledLine{mark, {text: strconv.Itoa(i+1) + " " + cleanWhole(s.Text), style: style}}
			if note := cleanWhole(s.Note); note != "" && s.Status == "blocked" {
				line = append(line, lineSeg{text: " · " + note, style: muted})
			}
			out = append(out, line)
		}
		if more := total - len(out); more > 0 {
			out = append(out, styledLine{{text: "  +" + strconv.Itoa(more) + " more", style: muted}})
		}
		return out
	}
	// The user's points: what they come to, then as many rows of them as fit.
	pointsHead, points := pointLines(th, t, w)
	if h < sameRoom {
		if pointsHead, points = firstCounts(pointsHead), nil; asks {
			pointsHead = nil // what it asks comes first
		}
	}
	pointCount := len(points)
	closing := closingLines(f, w, muted, text)
	var cost []styledLine
	if len(closing) > 0 && len(closingAnswers(t)) > 0 && !t.Closing.Asking && !t.Closing.Ends {
		cost = closingCostLine(f, w, muted)
	}
	if h < sameRoom {
		cost = nil
		closing = closingRow(closing, muted)
	}
	stepCount := 0 // rows of steps build puts under the plan's bar

	// The lines under the state line take more than a row each only once a row
	// each of the summary, Now, the points, the plan, the notes' count and the
	// closing answers have theirs. A row each they have before those, but never
	// before all of what it asks.
	tight := h - len(head) - len(tail) - 1
	roomy := h - len(head) - len(tail) - min(len(summary)+len(offRows), 1) - min(len(doing), 1) - len(plan) - len(countRow())
	if asks {
		roomy -= max(len(doing)-1, 0)
		tight = roomy
	}
	roomy -= min(len(pointsHead), 1)
	if len(closing) > 0 { // which give way before the rest of these do
		roomy -= 1 + max(len(summary)-1, 0) + max(len(pointsHead)-1, 0)
		if !asks {
			roomy -= max(len(doing)-1, 0)
		}
		if whole := notes; len(whole) > 0 {
			notes = noteRows(noteTextRows)
			roomy -= len(notesAt(1)) - len(countRow())
			notes = whole
		}
	}
	if lines := shareRows(under(h < sameRoom), under(true), roomy, tight); len(lines) > 0 {
		end := len(lines) - 1
		head = append(head, slices.Concat(lines[:end]...)...)
		tail = append(slices.Clone(lines[end]), tail...)
	}

	// build is the block with sum rows of summary, now of Now or the
	// question, and keep notes, or with none the row that counts them;
	// body, when not negative, cuts what's between the head and the context.
	build := func(sum, now, keep int, count bool, body int) []styledLine {
		var mid []styledLine
		mid = append(mid, summary[:min(sum, len(summary))]...)
		if len(summary) == 0 {
			mid = append(mid, offRows[:min(sum, len(offRows))]...)
		} else if sum > 1 {
			mid = append(mid, offRows...)
		}
		mid = append(mid, doing[:min(now, len(doing))]...)
		mid = append(mid, pointsHead...)
		mid = append(mid, points[:pointCount]...)
		mid = append(mid, plan...)
		mid = append(mid, stepRows(stepCount)...)
		mid = append(mid, notesAt(keep)...)
		if keep <= 0 && count {
			mid = append(mid, countRow()...)
		}
		mid = append(mid, closing...)
		mid = append(mid, cost...)
		if body >= 0 && body < len(mid) {
			mid = mid[:body]
		}
		return append(append(slices.Clone(head), mid...), tail...)
	}
	// With room for everything the notes show whole. The plan's steps give way
	// first, from the ends; then the closing answers go down to one row; then their
	// points, down to what they come to; then each note is cut to noteTextRows.
	stepCount = max(a.PlanTotal, len(steps))
	if len(build(summaryRows, len(doing), len(notes), false, -1)) > h {
		cost = nil // the first thing to go
	}
	for ; stepCount >= 0; stepCount-- {
		if out := build(summaryRows, len(doing), len(notes), false, -1); len(out) <= h {
			return fit(out)
		}
	}
	stepCount = 0
	closing = closingRow(closing, muted)
	for ; pointCount > 0; pointCount-- {
		if out := build(summaryRows, len(doing), len(notes), false, -1); len(out) <= h {
			return fit(out)
		}
	}
	if out := build(summaryRows, len(doing), len(notes), false, -1); len(out) <= h {
		return fit(out)
	}
	notes = noteRows(noteTextRows)
	// The block gives rows up in this order until it fits: notes from the
	// end down to the row that counts them, the closing answers, the summary, Now or the question,
	// that row, then rows from just above the context.
	for keep := len(notes); keep >= 1; keep-- {
		if out := build(summaryRows, len(doing), keep, false, -1); len(out) <= h {
			return fit(out)
		}
	}
	closing = nil
	for _, c := range []struct{ sum, now int }{{summaryRows, len(doing)}, {2, len(doing)}, {1, len(doing)}, {1, 1}} {
		if asks && c.now < len(doing) && len(pointsHead) > 0 {
			pointsHead = nil // before any of what it asks
			if out := build(1, len(doing), 0, true, -1); len(out) <= h {
				return fit(out)
			}
		}
		if out := build(c.sum, c.now, 0, true, -1); len(out) <= h {
			return fit(out)
		}
	}
	pointsHead = firstCounts(pointsHead)
	mid := len(build(1, 1, 0, false, -1)) - len(head) - len(tail)
	for body := mid; body >= 0; body-- {
		if out := build(1, 1, 0, false, body); len(out) <= h {
			return fit(out)
		}
	}
	return cutTo(fit(append(slices.Clone(head), tail...)), h)
}

// shareRows is groups cut to the room there is. When they take more than roomy
// rows each goes down to its row in short, the last group first, and when that's
// still more than tight they go altogether, the last first again.
func shareRows(groups, short [][]styledLine, roomy, tight int) [][]styledLine {
	groups = slices.Clone(groups)
	total := 0
	for _, g := range groups {
		total += len(g)
	}
	for i := len(groups) - 1; i >= 0 && total > roomy; i-- {
		total -= len(groups[i]) - len(short[i])
		groups[i] = short[i]
	}
	for i := len(groups) - 1; i >= 0 && total > tight; i-- {
		total -= len(groups[i])
		groups[i] = nil
	}
	return groups
}

// cutTo is rows cut to h, from the end.
func cutTo(rows []styledLine, h int) []styledLine {
	return rows[:max(min(len(rows), h), 0)]
}

// planCount is how far through its plan a record says the session is: "3 of 5".
func planCount(r *protocol.SessionRecord) string {
	return strconv.Itoa(min(r.PlanDone, r.PlanTotal)) + " of " + strconv.Itoa(r.PlanTotal)
}
