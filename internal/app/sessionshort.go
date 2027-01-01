package app

// This file is the Session block while it's short: one or two lines on what the
// session is doing, its step of how many and its context. What it asks shows
// whole, and a project its budget stopped says so. The rest is a key or a click away (sessionlines.go).

import (
	"cmp"
	"strconv"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/theme"
)

// shortLines is the block's lines on a session, w cells wide. only is that it's
// the one agent of its project, whose summary already says what it's on.
func shortLines(th theme.Theme, f sessionFacts, w int, only bool) []styledLine {
	t := f.Tab
	muted, text := lipgloss.NewStyle().Foreground(th.Muted), lipgloss.NewStyle().Foreground(th.Text)
	ask := cmp.Or(cleanWhole(t.NeedsYou), cleanWhole(t.Look))
	plain := func(s string, n int, st lipgloss.Style) (out []styledLine) {
		for _, r := range wrapTo(s, w, n) {
			out = append(out, styledLine{{text: r, style: st}})
		}
		return out
	}
	if kindOf(t, f.Main) == kindShell {
		most := 2
		if ask != "" {
			most = 1 + questionRows
		}
		if all := blockLines(th, f, w, unbounded); len(all) > 1 {
			return cutTo(all[1:], most) // its row in the list has the name
		} else {
			return all
		}
	}

	// said is words of its account in a row, after label, or in two when they start
	// with when InOut wrote them and that they're not updated.
	said := func(words, label string) []styledLine {
		if off := notUpdated(t, words, f.SummariesOff, f.Now); off != "" {
			return plain(off+words, 2, text)
		}
		return plain(label+words, 1, text)
	}
	a := accountOf(t)
	brief := f
	brief.Tab.Tool, brief.Tab.Background, brief.Label = "", 0, lineSeg{}
	state := stateLine(th, brief)
	var out []styledLine
	_, step := activeStep(t)
	switch {
	case ask != "":
		out = plain(ask, questionRows, lipgloss.NewStyle().Foreground(th.NeedsYou))
	case t.State == "error", mostlyDone(t) > 0:
		out, state = []styledLine{state.fit(w)}, nil // which needs the row to itself
	case only:
	case a.Now != "":
		label := ""
		if a.Old {
			label = nowLabel(a, f.Now)
		}
		out = said(a.Now, label)
	case step > 0:
		out = plain(cleanWhole(t.Record.Plan[step-1].Text), 1, text)
	case a.Summary != "":
		out = said(a.Summary, "")
	case cleanWhole(t.LastPrompt) != "":
		out = plain("\""+cleanWhole(t.LastPrompt)+"\"", 1, muted)
	default:
		out = plain("No summary yet", 1, muted)
	}

	var at styledLine
	if a.PlanTotal > 0 && !only {
		words := "step " + strconv.Itoa(a.PlanDone+1) + " of " + strconv.Itoa(a.PlanTotal)
		if a.PlanDone >= a.PlanTotal {
			words = "all " + plural(a.PlanTotal, "step") + " done"
		}
		if planNotUpdated(t, f.SummariesOff) {
			words += ", not updated"
		}
		at = styledLine{{text: words, style: text}}
	}
	var asked styledLine
	if d := decisionText(f.Badge); d != "" && !(only && openDecisions(f.Badge) > 0) {
		style := muted
		if openDecisions(f.Badge) > 0 {
			style = lipgloss.NewStyle().Foreground(th.NeedsYou)
		}
		asked = styledLine{{text: d, style: style, act: actDecisions}}
	}
	var context styledLine
	if n := contextPercent(t); n > 0 {
		full := text
		if n >= 80 {
			full = lipgloss.NewStyle().Foreground(th.Running)
		}
		context = styledLine{{text: "context ", style: muted}, {text: strconv.Itoa(n) + "%", style: full}}
	}
	join := func(parts ...styledLine) (l styledLine) {
		for _, p := range parts {
			if len(p) == 0 {
				continue
			}
			if len(l) > 0 {
				l = append(l, lineSeg{text: " · ", style: muted})
			}
			l = append(l, p...)
		}
		return l
	}
	var facts styledLine
	for _, facts = range []styledLine{
		join(state, at, context, asked),
		join(state, at, asked), // its row in the list has the context
		join(at, asked),        // and the state
	} {
		if ansi.StringWidth(facts.text()) <= w {
			break
		}
	}
	if len(facts) > 0 {
		out = append(out, facts.fit(w))
	}
	// Why nothing in its project moves, which is the same for all its sessions.
	if ask == "" {
		if b := budgetOf(f.Projects, t.ProjectID); b != "" {
			out = append(out, plain(b, 1, text)...)
		}
		if f.CarryAt != 0 {
			out = append(out, plain(carryLine(f), 1, text)...)
		}
	}
	return out
}
