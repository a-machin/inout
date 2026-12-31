package pane

import (
	"fmt"
	"strings"
	"time"
)

// answerSummaries is the project's and the session's blocks as column 2 draws
// them, side by side where there is room.
func answerSummaries(d Decision, g OverlayGroup, width int) []Line {
	project, harness, counts := projectName(d, g), "", Line{}
	if p := g.Project; p != nil {
		harness = p.Harness
		for _, c := range []struct {
			n      int
			mark   string
			colour string
		}{{p.Working, "◌", "warning"}, {p.NeedsYou, "●", "you"}, {p.Waiting, "◆", "claude"}} {
			if c.n > 0 {
				if len(counts.Segs) > 0 {
					counts.Segs = append(counts.Segs, Seg{Text: " "})
				}
				counts.Segs = append(counts.Segs, Seg{Text: fmt.Sprintf("%s%d", c.mark, c.n), Style: Style{Colour: c.colour}})
			}
		}
	}
	left, right := width, width
	if width >= 76 {
		left = (width - 1) / 2
		right = width - left - 1
	}
	var pl, sl []Line
	if project != "" {
		pl = append(pl, plain(project, Style{Colour: "suggestion", Bold: true}))
		pl = append(pl, twoRows(harness, left-4, Style{})...)
		if len(counts.Segs) > 0 {
			pl = append(pl, counts)
		}
	}

	name := Line{Segs: []Seg{{Text: groupLabel(g), Style: Style{Bold: true}}}}
	if g.Role != "" {
		name.Segs = append(name.Segs, Seg{Text: " · " + g.Role, Style: Style{Dim: true}})
	}
	sl = append(sl, name)
	if state := stateLine(g); state != "" {
		sl = append(sl, plain(state, Style{Colour: "warning"}))
	}
	summary := g.Summary
	if c := d.Context; summary == "" && c != nil {
		summary = c.Summary
	}
	if summary == "" && g.Now == "" {
		summary = "No session record."
	}
	sl = append(sl, twoRows(summary, right-4, Style{})...)
	var now Line
	if g.Now != "" {
		now.Segs = []Seg{{Text: "Now: ", Style: Style{Dim: true}}, {Text: g.Now}}
	}
	if g.PlanTotal > 0 {
		if len(now.Segs) > 0 {
			now.Segs = append(now.Segs, Seg{Text: "   "})
		}
		cells := min(5, g.PlanTotal)
		full := g.PlanDone * cells / g.PlanTotal
		now.Segs = append(now.Segs, Seg{Text: "Plan ", Style: Style{Dim: true}},
			Seg{Text: strings.Repeat("▰", full) + strings.Repeat("▱", cells-full), Style: Style{Colour: "suggestion"}},
			Seg{Text: fmt.Sprintf(" %d of %d", g.PlanDone, g.PlanTotal)})
	}
	if len(now.Segs) > 0 {
		sl = append(sl, now)
	}

	side := ""
	switch {
	case g.Closed:
		side = "closed"
	case g.Tab.Number > 0:
		side = TabLabel(g.Tab.Number, "")
	}
	rows := max(len(pl), len(sl))
	if pl == nil {
		return titledBox("SESSION", side, sl, width, rows)
	}
	p, s := titledBox("PROJECT", "", pl, left, rows), titledBox("SESSION", side, sl, right, rows)
	if left == width {
		return append(p, s...)
	}
	for i := range p {
		p[i] = padLine(p[i], left+1)
		p[i].Segs = append(p[i].Segs, s[i].Segs...)
	}
	return p
}

func projectName(d Decision, g OverlayGroup) string {
	if g.Project != nil {
		return g.Project.Name
	}
	return d.Project
}

// stateLine is what the session's Claude is doing and for how long.
func stateLine(g OverlayGroup) string {
	mark, word := "", ""
	switch g.State {
	case "working":
		mark, word = "◌", "working"
	case "needs_you":
		mark, word = "●", "needs you"
	case "done":
		mark, word = "✓", "done"
	default:
		return ""
	}
	if g.StateSince > 0 {
		if m := int(timeNow().Sub(time.Unix(g.StateSince, 0)).Minutes()); m >= 1 {
			word += fmt.Sprintf(" %dm", m)
		}
	}
	return mark + " " + word
}

func twoRows(text string, width int, st Style) []Line {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	rows := wrapLines(strings.Join(strings.Fields(text), " "), max(1, width))
	if len(rows) > 2 {
		rows = rows[:2]
		rows[1] = CutToWidth(rows[1], max(1, width-1)) + "…"
	}
	var out []Line
	for _, r := range rows {
		out = append(out, plain(r, st))
	}
	return out
}

// titledBox is body in a box width wide and rows tall, with title in its top
// edge and side at that edge's far end.
func titledBox(title, side string, body []Line, width, rows int) []Line {
	edge := Style{Colour: "subtle"}
	top := Line{Segs: []Seg{{Text: "╭ ", Style: edge}, {Text: title, Style: Style{Dim: true}}, {Text: " ", Style: edge}}}
	end := "╮"
	if side != "" {
		end = " " + side + " ╮"
	}
	fill := max(0, width-DisplayWidth(top.Text())-DisplayWidth(end))
	top.Segs = append(top.Segs, Seg{Text: strings.Repeat("─", fill), Style: edge}, Seg{Text: end, Style: Style{Dim: true}})
	out := []Line{cutLine(top, width)}
	for i := range rows {
		var l Line
		if i < len(body) {
			l = body[i]
		}
		l = padLine(l, max(0, width-4))
		l.Segs = append(append([]Seg{{Text: "│ ", Style: edge}}, l.Segs...), Seg{Text: " │", Style: edge})
		out = append(out, l)
	}
	return append(out, plain("╰"+strings.Repeat("─", max(0, width-2))+"╯", edge))
}
