package pane

import (
	"fmt"
	"strings"
)

// The dashboard's flow: one box per decision, what waits for the user first, then what
// is settled, then a line that unfolds the withdrawn and replaced ones. In each
// part a decision is drawn under the one it came after.

// Filters are the three toggles under the flow. All start on.
type Filters struct{ Answers, Calls, Superseded bool }

func AllFilters() Filters { return Filters{Answers: true, Calls: true, Superseded: true} }

// Shows is whether a decision is drawn. Open, live, withdrawn, being
// checked and parked decisions always are; the rest follow a filter.
func (f Filters) Shows(d DashDecision) bool {
	switch d.State {
	case "open", "live", "withdrawn", "clarity-check", "parked":
		return true
	case "superseded":
		return f.Superseded
	}
	if d.ClaudesCall() && !d.Yours() {
		return f.Calls
	}
	return f.Answers
}

// FlowItem is one decision in the flow. Also lists the other decisions of
// this work it names, Parent the one it came after when it isn't drawn under
// that, After the one in another work. With Fold it is no decision but the line
// over that many folded ones, Open when they show.
type FlowItem struct {
	D      DashDecision
	Depth  int
	Parent string
	Also   []string
	After  string
	Fold   int
	Open   bool
}

// foldKey is the fold's Key, which no decision has.
const foldKey = "fold"

// Key is what the item is selected by.
func (it FlowItem) Key() string {
	if it.Fold > 0 {
		return foldKey
	}
	return it.D.Key()
}

// The parts of the flow, in the order they are drawn.
const (
	partWaiting = iota
	partSettled
	partFolded
	partCount
)

func partOf(d DashDecision) int {
	switch {
	case d.Waits():
		return partWaiting
	case isHidden(d.Decision):
		return partFolded
	}
	return partSettled
}

// foldRest puts the line that unfolds them over the withdrawn and replaced items,
// which are last, and leaves them out unless open.
func foldRest(items []FlowItem, open bool) []FlowItem {
	at := len(items)
	for at > 0 && partOf(items[at-1].D) == partFolded {
		at--
	}
	n := len(items) - at
	if n == 0 {
		return items
	}
	out := append(append([]FlowItem{}, items[:at]...), FlowItem{Fold: n, Open: open})
	if open {
		out = append(out, items[at:]...)
	}
	return out
}

// named is the ids a decision says it came after.
func named(d DashDecision) []string {
	var ids []string
	seen := map[string]bool{d.ID: true}
	for _, id := range append(append([]string{}, d.DependsOn...), d.Supersedes) {
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// FlowItems is a work's decisions in drawing order: a part at a time, each part
// a tree, oldest first, with each decision under the latest one it names. One
// whose own is in another part starts at the left and says which it is after. A reference that
// would make a loop, or to an id that isn't there, is ignored, so every
// decision appears once. Hidden decisions are dropped and their children
// take their depth.
func FlowItems(w Work, all []DashDecision, f Filters) []FlowItem {
	ds := w.Decisions
	index := map[string]int{}
	for i, d := range ds {
		index[d.ID] = i
	}
	parent := make([]int, len(ds))
	for i := range parent {
		parent[i] = -1 // not yet decided, so the loop check below stops at it
	}
	items := make([]FlowItem, len(ds))
	for i, d := range ds {
		items[i].D = d
		best := -1
		for _, id := range named(d) {
			j, ok := index[id]
			if !ok {
				if items[i].After == "" {
					for _, o := range all {
						if o.ID == id && o.StoreFolder() == w.Folder && o.Group != w.Group {
							items[i].After = fmt.Sprintf("%s (%s)", id, o.Group)
							break
						}
					}
				}
				continue
			}
			if best == -1 || j > best { // ds is oldest first
				if best != -1 {
					items[i].Also = append(items[i].Also, ds[best].ID)
				}
				best = j
			} else {
				items[i].Also = append(items[i].Also, id)
			}
		}
		// Ignore a parent that already leads back to this decision.
		for p := best; p != -1; p = parent[p] {
			if p == i {
				best = -1
				items[i].Also = nil
				break
			}
		}
		parent[i] = best
		if best != -1 {
			items[i].Parent = ds[best].ID
		}
	}
	children := make([][]int, len(ds))
	var roots []int
	for i, p := range parent {
		if p == -1 {
			roots = append(roots, i)
		} else {
			children[p] = append(children[p], i)
		}
	}
	var out []FlowItem
	var walk func(i, depth, part int, under string)
	walk = func(i, depth, part int, under string) {
		if f.Shows(ds[i]) && partOf(ds[i]) == part {
			it := items[i]
			it.Depth = depth
			if it.Parent == under {
				it.Parent = ""
			}
			out = append(out, it)
			depth++
			under = ds[i].ID
		}
		for _, c := range children[i] {
			walk(c, depth, part, under)
		}
	}
	for part := range partCount {
		for _, r := range roots {
			walk(r, 0, part, "")
		}
	}
	return out
}

// FlowBox is the rows a decision's box takes in the lines.
type FlowBox struct {
	Key         string
	Top, Height int
}

var impactWords = map[string]string{
	"easy-to-undo": "easy to undo", "changes-outcome": "changes outcome",
	"hard-to-undo": "hard to undo", "leaves-machine": "leaves machine",
}

var stateWords = map[string]string{
	"ready": "answered", "clarity-check": "being checked", "parked": "parked", "withdrawn": "withdrawn",
}

// dashMarker is what sits right-aligned on a box's first row.
func dashMarker(d DashDecision) Seg {
	switch d.State {
	case "open", "live":
		w := impactWords[d.Impact]
		if d.Impact == "hard-to-undo" || d.Impact == "leaves-machine" {
			return Seg{Text: w, Style: Style{Colour: "warning"}}
		}
		return Seg{Text: w, Style: Style{Dim: true}}
	}
	return Seg{Text: stateWords[d.State], Style: Style{Dim: true}}
}

func answerLabel(d DashDecision) string {
	if d.Answer == nil {
		return ""
	}
	if d.Answer.Option != nil {
		if l := optionLabel(d.Decision, *d.Answer.Option); l != "" {
			return l
		}
	}
	return d.Answer.inBrief()
}

type flowRow struct {
	text  string
	style Style
}

func withReason(what, reason string) string {
	if reason == "" {
		return what
	}
	return what + ": " + reason
}

// answerRows is the rows saying where a decision stands: withdrawn, Claude's
// call and whether the user agreed, the user's answer, or waiting. Shared with the record.
func answerRows(d DashDecision) []flowRow {
	var rows []flowRow
	add := func(s string, st Style) { rows = append(rows, flowRow{s, st}) }
	dim := Style{Dim: true}
	unanswered := func() {
		switch tag := offTag(d.Off); {
		case d.Waits():
			add("Waiting for you", Style{Colour: "suggestion", Bold: true})
		case d.State == "clarity-check":
			add("Being checked before it comes to you", dim)
		case tag != "":
			add("Not answered · "+tag, dim)
		default:
			add("Not answered", dim)
		}
	}
	switch {
	case d.Going != "":
		add(d.Going, dim)
	case d.State == "withdrawn":
		switch {
		case d.WithdrawnBy == "check":
			add("Withdrawn by the check: "+d.WithdrawnReason, dim)
		case d.WithdrawnBy == "person":
			add(withReason("Withdrawn by you", d.WithdrawnReason), dim)
		case d.WithdrawnBy == "claude":
			add(withReason("Withdrawn by Claude", d.WithdrawnReason), dim)
		default:
			add("Withdrawn", dim)
		}
	case d.ClaudesCall():
		rec := ""
		if d.Recommendation != nil {
			rec = optionLabel(d.Decision, d.Recommendation.Option)
		}
		if rec == "" && !d.Overruled {
			rec = answerLabel(d)
		}
		switch {
		case rec != "":
			add("Claude's call: "+rec, Style{Colour: "claude"})
		case d.Answer == nil:
			unanswered()
		}
		if d.Overruled {
			add("You overruled: "+answerLabel(d), Style{Colour: "warning"})
		} else if d.AgreedAt != "" {
			add("You agreed", Style{Colour: "success"})
		}
	case d.Answer != nil:
		s := "You: " + answerLabel(d)
		if d.Answer.Condition != "" {
			s += " · if " + d.Answer.Condition
		}
		add(s, Style{})
	case d.State == "open" || d.State == "live" || d.State == "clarity-check" || d.State == "ready":
		unanswered()
	}
	return rows
}

// flowRows is the rows under a box's first, as text to wrap.
func flowRows(it FlowItem, all []DashDecision) []flowRow {
	d := it.D
	var rows []flowRow
	add := func(s string, st Style) { rows = append(rows, flowRow{s, st}) }
	rows = append(rows, answerRows(d)...)
	if d.State == "ready" && d.Answer != nil && d.ToldAt == "" && d.Going == "" {
		// Saved and not sent, or sent and waiting for its tab's next message.
		add("Claude doesn't have it yet", Style{Dim: true})
	} else if len(d.Outcomes) == 0 && !d.Waits() {
		add("Nothing recorded yet", Style{Dim: true})
	}
	for _, o := range d.Outcomes {
		s := o.Did
		for _, c := range o.Commits {
			s += " · " + c[:min(7, len(c))]
		}
		switch len(o.Files) {
		case 0:
		case 1:
			s += " · 1 file"
		default:
			s += fmt.Sprintf(" · %d files", len(o.Files))
		}
		add(s, Style{})
	}
	if it.Parent != "" {
		add("after "+strings.Join(append([]string{it.Parent}, it.Also...), ", "), Style{Dim: true})
	} else if len(it.Also) > 0 {
		add("also after "+strings.Join(it.Also, ", "), Style{Dim: true})
	}
	if it.After != "" {
		add("after "+it.After, Style{Dim: true})
	}
	if d.State == "superseded" {
		rows = append(rows, supersededRow(d, all))
	}
	return rows
}

// supersededRow is what replaced d, found among all when d doesn't say.
func supersededRow(d DashDecision, all []DashDecision) flowRow {
	by := d.SupersededBy
	for _, o := range all {
		if by == "" && o.StoreFolder() == d.StoreFolder() && o.Supersedes == d.ID {
			by = o.ID
		}
	}
	if by == "" {
		return flowRow{"Superseded", Style{Dim: true}}
	}
	return flowRow{"Superseded by " + by, Style{Dim: true}}
}

// FlowLines draws the items as boxes, one under the other, each indented
// four columns a level, never wider than width.
func FlowLines(items []FlowItem, width int) ([]Line, []FlowBox) {
	var lines []Line
	var boxes []FlowBox
	all := make([]DashDecision, len(items))
	for i, it := range items {
		all[i] = it.D
	}
	for _, it := range items {
		if it.Fold > 0 {
			mark := "▸"
			if it.Open {
				mark = "▾"
			}
			text := fmt.Sprintf("%s %d withdrawn or replaced", mark, it.Fold)
			boxes = append(boxes, FlowBox{Key: foldKey, Top: len(lines), Height: 1})
			lines = append(lines, plain(PadToWidth(CutToWidth(text, width), width), Style{Dim: true}))
			continue
		}
		d := it.D
		dim := d.State == "superseded"
		boxW := max(width-4*it.Depth, min(24, width))
		boxW = max(boxW, 5)
		indent := max(0, min(4*it.Depth, width-boxW))
		inner := boxW - 4
		left, right, h, v := "╭", "╮", "─", "│"
		bl, br := "╰", "╯"
		if d.ClaudesCall() {
			h, v = "┄", "┆"
		}
		style := func(s Style) Style {
			if dim {
				s.Dim, s.Colour = true, ""
			}
			return s
		}
		border := func(text string) Seg { return Seg{Text: text, Style: style(Style{Colour: "subtle"})} }
		pad := strings.Repeat(" ", indent)
		top := len(lines)
		lines = append(lines, Line{Segs: []Seg{{Text: pad}, border(left + strings.Repeat(h, boxW-2) + right)}})
		row := func(segs []Seg) {
			w := 0
			for _, s := range segs {
				w += DisplayWidth(s.Text)
			}
			segs = append(segs, Seg{Text: strings.Repeat(" ", max(0, inner-w))})
			lines = append(lines, Line{Segs: append(append([]Seg{{Text: pad}, border(v + " ")}, segs...), border(" "+v))})
		}
		// First row: id and title, the marker right-aligned beside the first line.
		m := dashMarker(d)
		room := inner
		if m.Text != "" {
			room = max(1, inner-DisplayWidth(m.Text)-1)
			for _, word := range strings.Fields(d.Title) {
				if w := DisplayWidth(word); w > room && w <= inner {
					// The title keeps its words whole.
					m, room = Seg{}, inner
					break
				}
			}
		}
		title := wrapLines(d.ID+" "+d.Title, room)
		for i, t := range title {
			segs := []Seg{{Text: t, Style: style(Style{Bold: true})}}
			if i == 0 && m.Text != "" {
				gap := max(1, inner-DisplayWidth(t)-DisplayWidth(m.Text))
				segs = append(segs, Seg{Text: strings.Repeat(" ", gap)}, Seg{Text: m.Text, Style: style(m.Style)})
			}
			row(segs)
		}
		for _, r := range flowRows(it, all) {
			for _, t := range wrapLines(r.text, inner) {
				row([]Seg{{Text: t, Style: style(r.style)}})
			}
		}
		lines = append(lines, Line{Segs: []Seg{{Text: pad}, border(bl + strings.Repeat(h, boxW-2) + br)}})
		boxes = append(boxes, FlowBox{Key: d.Key(), Top: top, Height: len(lines) - top})
	}
	return lines, boxes
}
