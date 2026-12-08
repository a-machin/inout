package view

// This file is the Workstreams section: the tabs under this one, each with
// its state, its name, what it's doing or asking and a small bar from its
// own record, under a bar over all of them. It isn't written by Claude,
// it's drawn from the tabs as they are.

import (
	"fmt"
	"slices"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// smallBar is the cells of a workstream's own bar.
const smallBar = 6

// workstream is a tab under this one, with what its own record says.
type workstream struct {
	Tab
	now     string
	tasks   []record.Task
	planned bool // its record has a plan
}

// workstreamsOf is the tabs in tabs whose parent is owner, in the bar's
// order, each with its record read from beside its notes.
func workstreamsOf(tabs []Tab, owner string) []workstream {
	var out []workstream
	for _, t := range tabs {
		if t.Parent != owner || t.ID == owner {
			continue
		}
		w := workstream{Tab: t}
		if t.Notes != "" {
			if rec, ok := notesfile.ReadRecord(t.Notes); ok {
				if rec.Ask {
					w.now = rec.Card.Now
				} else {
					w.now, w.tasks, w.planned = rec.Dossier.Now, rec.Dossier.Tasks, len(rec.Dossier.Tasks) > 0
				}
			}
		}
		out = append(out, w)
	}
	return out
}

// workstreams is the Workstreams section.
func (c *canvas) workstreams(ws []workstream) {
	if len(ws) == 0 {
		return
	}
	c.heading("Workstreams")
	sum, counted := 0, 0
	isBlocked, asking, working := false, false, false
	for _, w := range ws {
		if w.planned {
			sum += percentOf(w.tasks)
			counted++
			isBlocked = isBlocked || slices.ContainsFunc(w.tasks, func(t record.Task) bool { return t.State == "blocked" })
		}
		asking = asking || w.State == "needs_you"
		working = working || w.State == "working"
	}
	rightWidth := smallBar + 4 // the bar and " 50%" (up to "100%")
	if counted > 0 {
		overall := sum / counted
		colour := "done"
		switch {
		case isBlocked:
			colour = "red"
		case asking:
			colour = "needs_you"
		case working:
			colour = "accent"
		}
		pct := fmt.Sprintf(" %d%%", overall)
		count := fmt.Sprintf("  %d of %d with a plan", counted, len(ws))
		cells := max(6, min(16, c.w/4))
		r := c.row().put("  ", lipgloss.Style{}).put("overall ", c.p.fg("muted")).bar(overall, cells, colour).put(pct, c.p.fg(colour).Bold(true))
		// Narrow: without the count.
		if r.col+ansi.StringWidth(count) <= c.w {
			r.put(count, c.p.fg("muted"))
		}
		r.end()
	}
	widest := 0
	for _, w := range ws {
		widest = max(widest, ansi.StringWidth(w.Name))
	}
	avail := c.w - 4 // the indent, the symbol and its space
	withBar := avail-rightWidth-gap >= 12
	nameCol := min(widest, max(6, avail*35/100))
	for _, w := range ws {
		symbol, colour := "✳", "done"
		if st, ok := states[w.State]; ok {
			symbol, colour = st.symbol, st.colour
		}
		r := c.row().put("  ", lipgloss.Style{}).put(symbol+" ", c.p.fg(colour))
		name := fit(w.Name, nameCol)
		r.target(target{kind: targetTab, tab: w.ID, title: w.Name}, seg{name, c.p.fg("text").Bold(true)})
		room := avail - nameCol - gap
		if withBar {
			room -= rightWidth + gap
		}
		doing, doingSt := w.now, c.p.fg("muted")
		if w.State == "needs_you" {
			doing, doingSt = w.NeedsYou, c.p.fg("needs_you")
			if doing == "" {
				doing = "needs you"
			}
		}
		if doing != "" && room >= 4 {
			r.pad(4+nameCol+gap).put(fit(doing, room), doingSt)
		}
		if withBar && w.planned {
			percent := percentOf(w.tasks)
			r.pad(c.w-rightWidth).bar(percent, smallBar, barColour(w.tasks, w.State)).
				put(fmt.Sprintf("%4s", fmt.Sprintf("%d%%", percent)), c.p.fg("muted"))
		}
		r.end()
	}
}
