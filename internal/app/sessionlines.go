package app

// This file is what the Session block says about a session, worked out from
// the tab's facts alone: its lines, its links and how each is written. The
// block (sessionblock.go) and Claude's record (recordfloat.go) both draw
// from here, so they never disagree. A fact that isn't known leaves its
// line out: no line is filled with a guess.

import (
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// sessionFacts is what the block and the record say a session by.
type sessionFacts struct {
	Tab   protocol.TabInfo
	Badge string  // the decisions plugin's badge on the tab ("◆ 1"), "" for none
	Label lineSeg // a plugin's word for it (tab.label: "review"), empty for none
	Num   int     // its number in column 2, 0 for none
	Pick  int     // the link picked with tab, from 1; 0 for none
	Main  bool    // it's its project's main agent, or the top harness
	Home  string  // A's home folder, drawn as ~
	Now   time.Time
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
	actLink
	actDecisions
	actOpen
	actRecord
	actClose
	actKeep
	actNextLink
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

// wrap2 is s in at most two lines of w cells, the second ending "…" when
// there was more.
func wrap2(s string, w int) []string {
	if s == "" || w <= 0 {
		return nil
	}
	lines := strings.Split(ansi.Wrap(s, w, ""), "\n")
	if len(lines) > 2 {
		lines = []string{lines[0], strings.TrimRight(ansi.Truncate(lines[1], w-1, ""), " ") + "…"}
	}
	return lines
}

// wholeLine is a fact made safe to draw, on one line, not cut.
func wholeLine(s string) string { return claude.OneLineWhole(ansi.Strip(s)) }

// sessionName is what a session is called: its key and title when it's a
// workstream's ("5K1 Text box"), else its title, or its tab's name when it
// has none. A rename changes only the tab's name, so a name that isn't the
// one it was given (its key and title, or its role with no key) is used
// instead of the title, as column 2 does.
func sessionName(t protocol.TabInfo) string {
	key, title, name := wholeLine(t.Key), wholeLine(t.Title), wholeLine(t.Name)
	if key == "main" {
		return name
	}
	given := wholeLine(t.RoleLabel)
	if key != "" {
		given = key + " " + title
	}
	switch {
	case title != "" && (name == "" || name == given):
		name = title
	case key != "":
		name = strings.TrimPrefix(name, key+" ")
	}
	return strings.TrimSpace(key + " " + name)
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
		return t.Format("15:04")
	}
	return t.Format("2 Jan 15:04")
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
	case t.State == "working":
		s := after("◌ working", sinceFor(t, f.Now))
		if tool := wholeLine(t.Tool); tool != "" {
			s += " · " + tool
		}
		l = styledLine{style(s, lipgloss.NewStyle().Foreground(th.Working))}
	case t.State == "done":
		at := ""
		if t.Since != 0 {
			at = clockTime(t.Since, f.Now)
		}
		l = styledLine{style(after("✓ finished", at), lipgloss.NewStyle().Foreground(th.Done))}
	case !t.Running:
		l = styledLine{style("not running", muted)}
	}
	if t.Look != "" {
		l = append(styledLine{style("✦ ", purple)}, l...)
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
}

// sessionLinks is what tab walks on a session: its branch, then its
// record's links in order.
func sessionLinks(t protocol.TabInfo) []sessionLink {
	var out []sessionLink
	if t.Branch != "" {
		out = append(out, sessionLink{Label: "branch " + wholeLine(t.Branch), Path: t.Repo})
	}
	if t.Record == nil {
		return out
	}
	for _, l := range t.Record.Links {
		label := wholeLine(l.Label)
		if label == "" {
			label = linkKind(l)
		}
		out = append(out, sessionLink{Label: label, URL: l.URL, State: wholeLine(l.State)})
	}
	return out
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
		return wholeLine(filepath.Base(u.Path))
	case l.Kind != "":
		return wholeLine(l.Kind)
	case err == nil && u.Host != "":
		return wholeLine(u.Host)
	}
	return wholeLine(l.URL)
}

// linkLabel is l as it's drawn: "PR 412 open".
func linkLabel(l sessionLink) string {
	return strings.TrimRight(l.Label+" "+l.State, " ")
}

// linkLine is the block's line for the session's links: the one picked
// ("› PR open  2 of 3", its name cut to fit w), else its branch and how many links its record has.
func linkLine(th theme.Theme, f sessionFacts, w int) styledLine {
	links := sessionLinks(f.Tab)
	if len(links) == 0 {
		return nil
	}
	muted := lipgloss.NewStyle().Foreground(th.Muted)
	text := lipgloss.NewStyle().Foreground(th.Text)
	if f.Pick > 0 && f.Pick <= len(links) {
		blue := lipgloss.NewStyle().Foreground(focusBorder)
		count := "  " + strconv.Itoa(f.Pick) + " of " + strconv.Itoa(len(links))
		return styledLine{
			{text: ansi.Truncate("› "+linkLabel(links[f.Pick-1]), max(w-ansi.StringWidth(count), 0), "…"), style: blue, act: actLink},
			{text: count, style: muted},
		}
	}
	if f.Tab.Branch == "" {
		return styledLine{{text: plural(len(links), "link"), style: muted, act: actLink}}
	}
	l := styledLine{{text: "Branch ", style: muted, act: actLink}, {text: wholeLine(f.Tab.Branch), style: text, act: actLink}}
	if n := len(links) - 1; n > 0 {
		l = append(l, lineSeg{text: " · " + plural(n, "link"), style: muted, act: actLink})
	}
	return l
}

// contextPercent is how full t's Claude's context is, 0 when not known.
func contextPercent(t protocol.TabInfo) int {
	if t.ContextWindow <= 0 || t.ContextUsed <= 0 {
		return 0
	}
	return t.ContextUsed * 100 / t.ContextWindow
}

// blockLines is what the Session block says about a session, each line at
// most w cells: what it is, what it's doing, what it's for, how far through
// its plan, its branch and links, its context and open decisions.
func blockLines(th theme.Theme, f sessionFacts, w int) []styledLine {
	t := f.Tab
	muted := lipgloss.NewStyle().Foreground(th.Muted)
	text := lipgloss.NewStyle().Foreground(th.Text)
	var lines []styledLine
	add := func(l styledLine) {
		if len(l) > 0 {
			lines = append(lines, l.fit(w))
		}
	}
	// labelled is s after a muted label, over at most n lines.
	labelled := func(label, s string, n int) {
		if s = wholeLine(s); s == "" {
			return
		}
		rows := []string{label + s}
		if n > 1 {
			rows = wrap2(label+s, w)
		}
		for i, r := range rows {
			if rest, ok := strings.CutPrefix(r, label); ok && i == 0 {
				add(styledLine{{text: label, style: muted}, {text: rest, style: text}})
				continue
			}
			add(styledLine{{text: r, style: text}})
		}
	}

	kind := kindOf(t, f.Main)
	name := styledLine{{text: sessionName(t), style: text.Bold(true)}}
	role := wholeLine(t.RoleLabel)
	if kind == kindShell {
		role = wholeLine(t.Kind)
		if f.Num > 0 {
			name = append(styledLine{{text: strconv.Itoa(f.Num) + " ", style: muted}}, name...)
		}
	}
	if role != "" {
		name = append(name, lineSeg{text: " · " + role, style: muted})
	}
	add(name)

	if kind == kindShell {
		if t.Cwd != "" {
			add(styledLine{{text: wholeLine(folder(t.Cwd, f.Home, w)), style: text}})
		}
		add(linkLine(th, f, w))
		return lines
	}

	add(stateLine(th, f))
	if r := t.Record; r != nil {
		labelled("", r.Summary, 2)
		labelled("Now: ", r.Now, 1)
		if r.PlanTotal > 0 {
			add(styledLine{
				{text: "Plan ", style: muted},
				{text: planBar(r.PlanDone, r.PlanTotal), style: lipgloss.NewStyle().Foreground(planColour)},
				{text: " " + planCount(r), style: text},
			})
		}
	} else {
		labelled("Asked: ", t.LastPrompt, 2)
	}
	add(linkLine(th, f, w))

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
			style = lipgloss.NewStyle().Foreground(th.NeedsYou)
		}
		last = append(last, lineSeg{text: d, style: style, act: actDecisions})
	}
	add(last)
	return lines
}

// planColour is the canvas's cyan for a plan's bar.
var planColour = lipgloss.Color("#4fc1c9")

// planCount is how far through its plan a record says the session is: "3 of 5".
func planCount(r *protocol.SessionRecord) string {
	return strconv.Itoa(min(r.PlanDone, r.PlanTotal)) + " of " + strconv.Itoa(r.PlanTotal)
}
