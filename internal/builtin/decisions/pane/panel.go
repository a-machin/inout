package pane

import (
	"strings"
)

// The floating panel is one decision in full, in place of its list:
// its session's context, why it needs the user, the scenario, every option with
// what it runs, and the talk with Claude. These functions only draw it;
// OverlayModel keeps a panelView and hands its keys to it.

const (
	// panelShortRows is the rows under which the context box is one line.
	panelShortRows = 14
	// panelIndent is how far an option's details sit in.
	panelIndent = 4
	recommended = "Suggested"
)

// panelView is what the panel is showing: the decision by folder and id,
// the option picked (1-based, 0 none), how far it is scrolled, and the box
// open with its draft. Box is "", "condition", "answer" or "ask". Follow
// keeps it scrolled to the end as the talk grows, from asking until the user
// scrolls or opens a box.
type panelView struct {
	Folder, ID string
	Picked     int
	Scroll     int
	Box        string
	Draft      string
	Follow     bool
	// Expanded is tab: every section of a new-shape decision in full.
	Expanded bool
	// Pending is the answer the reason box holds until the user says why it goes
	// against Claude's pick, or skips.
	Pending *Action
	// field is the open box as the list holds it, set only for drawing;
	// nil draws a box holding Draft with the cursor at its end. typed is
	// set only for drawing too: the condition typed for the option picked,
	// "" for one the user emptied, nil when the user hasn't opened its box.
	field *field
	typed *string
	// text is an edit's text while its box is closed, order an order's items as
	// they are, and MoveKeys the keys that move them, all set only for drawing.
	text     *field
	order    []int
	MoveKeys string
	// drag is that the user is holding the item picked, last seen at row dragY.
	drag  bool
	dragY int
	// answer and ask are the drafts of boxes that are closed, set only
	// for drawing.
	answer, ask string
	// Blurred is set while the keys go elsewhere, so none are named.
	// CaseOnCard is that the details card shows the whole problem and scenario,
	// so the question doesn't say them again.
	Blurred, CaseOnCard bool
	// Call is that it's one of Claude's calls, open to agree with or overrule.
	Call bool
	// Own is the option the user has picked themselves, 0 for none: see unpicked.
	Own int
	// Done is that it's settled, so it is there to read and talk about. decided
	// is what was decided, set only for drawing.
	Done    bool
	decided []flowRow
}

// unpicked is whether enter on the highlighted option must do nothing: on a
// decision that is hard to undo or leaves the machine, Claude's
// recommendation is shown selected but the user hasn't picked it, so one enter
// can't push or delete.
func unpicked(d Decision, highlighted, own int) bool {
	risky := d.Impact == "hard-to-undo" || d.Impact == "leaves-machine"
	return risky && d.State != "sent" && highlighted != own && (hasOption(d, highlighted) || isOrder(d))
}

// boxPrompt starts the box's first row.
const boxPrompt = "> "

// openPanel is the panel opening on d: the user's stored answer when it is
// answered and not sent, else the recommendation when the impact is easy to
// undo or changes the outcome, else nothing picked.
func openPanel(d Decision) panelView {
	v := panelView{Folder: d.Folder, ID: d.ID}
	switch {
	case isOrder(d):
		v.Picked = 1
		if ownNumber(d) != 0 {
			v.Own = 1
		}
	case d.State == "ready":
		if d.Answer != nil && d.Answer.Option != nil {
			v.Picked = *d.Answer.Option
			v.Own = v.Picked
		}
	case d.TakenBack != nil:
		if o := d.TakenBack.Option; o != nil && hasOption(d, *o) {
			v.Picked, v.Own = *o, *o
		}
	default:
		if r := d.Recommendation; r != nil && hasOption(d, r.Option) {
			v.Picked = r.Option
		}
	}
	return v
}

// panelImpactWords is an impact as the panel's why line says it, and as
// "Claude said ..." names it.
func panelImpactWords(impact string) (sentence, said string) {
	switch impact {
	case "easy-to-undo":
		return "Easy to undo", "easy to undo"
	case "changes-outcome":
		return "Changes the outcome", "changes outcome"
	case "hard-to-undo":
		return "Hard to undo", "hard to undo"
	case "leaves-machine":
		return "Leaves the machine", "leaves machine"
	}
	return "", impact
}

// wrapped is text wrapped to width with indent spaces before every line,
// each line styled st; the first line gets key.
func wrapped(text string, indent, width int, st Style, key string) []Line {
	pad := strings.Repeat(" ", indent)
	var out []Line
	for _, l := range wrapLines(text, max(1, width-indent)) {
		out = append(out, plain(CutToWidth(pad+l, width), st))
	}
	if len(out) > 0 {
		out[0].Key = key
	}
	return out
}

// fieldLabelWidth is the column the section labels (CHECKED, EXAMPLE,
// IF NOTHING, FOR) take before their text.
const fieldLabelWidth = 12

// hasShape is whether the decision says what Claude checked, what
// happens if nothing is done or who it is for. Older ones don't, and draw as they always did.
func hasShape(d Decision) bool { return d.Checked != "" || d.IfNothing != "" || d.ForWhom != "" }

// fieldRows is one labelled section as rows of segments in room columns:
// the label dim on the first row, the text beside it wrapped. Unless full
// it keeps rows rows, the last cut with "…" when there is more, and cut is
// true.
func fieldRows(label, text string, rows int, full bool, room int) (out [][]Seg, cut bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, false
	}
	body := max(1, room-fieldLabelWidth)
	lines := wrapLines(text, body)
	if !full && len(lines) > rows {
		cut = true
		lines = lines[:rows]
		lines[rows-1] = CutToWidth(lines[rows-1]+"…", body)
	}
	for i, l := range lines {
		lead := strings.Repeat(" ", fieldLabelWidth)
		if i == 0 {
			lead = PadToWidth(label, fieldLabelWidth)
		}
		out = append(out, []Seg{{Text: lead, Style: Style{Dim: true}}, {Text: l}})
	}
	return out, cut
}

// shapeRows is the sections a new-shape decision shows above its options:
// CHECKED, EXAMPLE, IF NOTHING and FOR, whole when full, else a row or two of
// each. cut is whether any has more to show.
func shapeRows(d Decision, full bool, room int) (out [][]Seg, cut bool) {
	type sec struct {
		label, text string
		rows        int
	}
	secs := []sec{{"CHECKED", d.Checked, 1}, {"EXAMPLE", d.Scenario, 2}, {"IF NOTHING", d.IfNothing, 1}, {"FOR", d.ForWhom, 1}}
	for _, c := range secs {
		rows, more := fieldRows(c.label, c.text, c.rows, full, room)
		out, cut = append(out, rows...), cut || more
	}
	return out, cut
}

// storedCondition is the condition on a ready answer, or one taken back, that picked option n,
// "" with none.
func storedCondition(d Decision, n int) string {
	a := d.Answer
	if d.State != "ready" {
		a = d.TakenBack
	}
	if a != nil && a.Option != nil && *a.Option == n {
		return a.Condition
	}
	return ""
}

// boxLabel is what the open box is labelled.
func boxLabel(box string) string {
	switch box {
	case "condition":
		return "Only if:"
	case "answer":
		return "Your answer:"
	case "ask":
		return "Ask Claude:"
	case "reason":
		return reasonPrompt
	case "withdraw":
		return withdrawPrompt
	}
	return ""
}

// panelBox is the open box: its label, then the box's rows after "> ",
// cursor and all, the last keyed "box".
func panelBox(v panelView, indent, width int) []Line {
	label := boxLabel(v.Box)
	if v.Call && v.Box == "answer" {
		label = overruleWith
	}
	out := wrapped(label, indent, width, Style{Dim: true}, "")
	f := newField(v.Draft)
	if v.field != nil {
		f = *v.field
	}
	pad := strings.Repeat(" ", indent)
	for _, row := range f.lines(boxPrompt, max(1, width-indent), false) {
		l := Line{Segs: []Seg{{Text: pad}}}
		for _, s := range row {
			l.Segs = append(l.Segs, Seg{Text: s.Text, Style: Style{Colour: "suggestion"}})
		}
		out = append(out, l)
	}
	out[len(out)-1].Key = "box"
	return out
}

// talkLines is the decision's thread as You and Claude, with the time the user
// asked while a question waits for Claude.
func talkLines(d Decision, width int) []Line {
	var out []Line
	for _, e := range d.Thread {
		if e.Revision != nil {
			continue
		}
		who := ""
		switch {
		case e.Who == "person":
			who = "You: "
		case isReplier(e.Who):
			who = "Claude: "
		default:
			continue
		}
		st := Style{}
		if who == "Claude: " {
			st.Colour = "claude"
		}
		out = append(out, wrapped(who+e.Text, 0, width, st, "")...)
	}
	if asked := conversationFor(d).Asked; asked != nil {
		line := "Asked"
		if t, ok := parseTime(asked.At); ok {
			line += " " + t.Format("15:04")
		}
		out = append(out, wrapped(line+" · waiting for Claude", 0, width, Style{Dim: true}, "")...)
	}
	if len(out) > 0 {
		out[0].Key = "talk"
	}
	return out
}

// panelFrame is the panel as drawn in width by height: the body from
// v.Scroll (clamped to the last page), filling the height, with the last row
// saying how many more lines there are below when there are, and the first
// how many above when an order's items are among them.
func panelFrame(body []Line, v panelView, width, height int) []Line {
	rows := max(1, height)
	start := min(max(0, v.Scroll), max(0, len(body)-rows))
	end := min(len(body), start+rows)
	out := append([]Line(nil), body[start:end]...)
	if saysAbove(body, start, rows) {
		out[0] = plain(CutToWidth("▲ "+plural(start+1, "more line", "more lines"), width), Style{Dim: true})
	}
	if end < len(body) {
		more := len(body) - end + 1
		out[len(out)-1] = plain(CutToWidth("▼ "+plural(more, "more line", "more lines"), width), Style{Dim: true})
	}
	for len(out) < rows {
		out = append(out, plain("", Style{}))
	}
	return out
}
