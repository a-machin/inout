package pane

import "strings"

// The board keeps its project order. Waiting starts with the session under
// the float, then keeps serve's order (blocked sessions before the rest).
func waitingGroups(ov Overlay) []OverlayGroup {
	if ov.Here != "" {
		for i, g := range ov.Groups {
			if g.Tab.ID == ov.Here && i > 0 {
				groups := make([]OverlayGroup, 0, len(ov.Groups))
				groups = append(groups, g)
				groups = append(groups, ov.Groups[:i]...)
				return append(groups, ov.Groups[i+1:]...)
			}
		}
	}
	return ov.Groups
}

// Give the session its own heading. Keep the on-screen marker when
// space runs short, cutting the summary and project before the name.
func waitingHeading(g OverlayGroup, here string, width int) Line {
	name := groupLabel(g)
	where := joinPlace(g.Tab.ProjectName, TabLabel(g.Tab.Number, ""))
	if g.Closed {
		where = "closed"
	}
	mark := ""
	if here != "" && g.Tab.ID == here {
		mark = " · on screen"
	}
	room := max(1, width-DisplayWidth(mark))
	name = CutToWidth(name, room)
	if where != "" {
		where = " · " + where
	}
	head := CutToWidth(name+where, room) + mark
	line := sessionHeading(g.Session, head, "", g.Since, width)
	// sessionHeading fits the text and right-aligned activity as one
	// line. Give only the session name the heavy weight on Waiting.
	if rest, ok := strings.CutPrefix(line.Segs[0].Text, name); ok && rest != "" {
		line.Segs = append([]Seg{{Text: name, Style: Style{Bold: true}}, {Text: rest, Style: Style{Dim: true}}}, line.Segs[1:]...)
	}
	return line
}

// rowColumns are the widths the rows of the list share: of the ids, and of
// the longest title and state.
type rowColumns struct{ id, title, mark int }

// rowParts is a row's symbol and state.
func rowParts(d Decision, mark string, markStyle Style) (string, string, Style) {
	diamond := "◇"
	switch {
	case holdsUpWork(d):
		diamond = "◆"
		mark = joinPlace("waits", mark)
		markStyle = Style{Colour: "claude", Bold: true}
	case d.State == "ready":
		diamond = "✓"
	case BeingChecked(d):
		diamond = "◌"
	case mark == "Claude's call":
		diamond = "✦"
	case markStyle.Colour == "":
		markStyle.Dim = true
	}
	return diamond, mark, markStyle
}

// add widens the columns to take d's row.
func (c *rowColumns) add(d Decision, mark string) {
	_, mark, _ = rowParts(d, mark, Style{})
	// One with its repository's name doesn't push the others across.
	c.id = max(c.id, DisplayWidth(d.ID))
	c.title = max(c.title, DisplayWidth(d.Title+clarityNote(d)))
	c.mark = max(c.mark, DisplayWidth(mark))
}

// Line the states up after the longest title, close to the questions even on
// a wide terminal. In a narrow float the states give way first (fitRow).
func overlayRow(key, ring string, focused bool, d Decision, mark string, markStyle Style, width int, columns ...rowColumns) Line {
	var c rowColumns
	if len(columns) > 0 {
		c = columns[0]
	} else {
		c.add(d, mark)
	}
	selected := focused && key == ring
	look := Style{}
	if selected {
		look = Style{Colour: "suggestion", Bold: true}
	}
	diamond, mark, markStyle := rowParts(d, mark, markStyle)
	head := func(id string) string {
		id += strings.Repeat(" ", max(0, c.id-DisplayWidth(id)))
		return ringMark(key, ring, focused) + " " + diamond + " " + id + " "
	}
	lead, note := head(d.listID()), clarityNote(d)
	full := DisplayWidth(lead + d.Title + note)
	if mark != "" {
		full += tagGap + DisplayWidth(mark)
	}
	if full > width {
		lead = head(d.shortID())
	}
	// What a repository's name takes beyond the other rows' ids.
	extra := DisplayWidth(lead) - DisplayWidth(head(d.ID))
	room := width - DisplayWidth(lead)
	marks := []string{mark}
	if holdsUpWork(d) {
		marks = append(marks, "waits")
	}
	gap := strings.Repeat(" ", tagGap)
	tags := make([]string, len(marks))
	for i, t := range marks {
		if t != "" {
			tags[i] = gap + t
		}
	}
	label, at := fitRow(d.Title, note, tags, max(1, room))
	line := Line{Key: key, Name: "row:" + d.ID, Segs: []Seg{{Text: lead + label, Style: look}}}
	if at < len(marks) && marks[at] != "" {
		// In line with the other rows' states, as far as this title allows.
		column := min(c.title-extra, room-tagGap-max(c.mark, DisplayWidth(marks[at])))
		line.Segs = append(line.Segs, Seg{Text: strings.Repeat(" ", max(0, column-DisplayWidth(label))) + gap}, Seg{Text: marks[at], Style: markStyle})
	}
	line = cutLine(line, width)
	if selected {
		line = band(line, width)
	}
	return zone(line, key, width)
}

// waitingHints is Waiting's keys. The bar drops the last ones when it's short
// of room, so those a click has no other way to do come first.
func (m OverlayModel) waitingHints() []Hint {
	var hints []Hint
	at, on := m.body().At[m.ring]
	if on && at.Fold != "" {
		hints, on = append(hints, m.foldHint(at.Fold)), false
	}
	d, answers := at.Dec, on && !at.Call
	switch {
	case !on:
	case at.Call:
		hints = append(hints, enterHint("open"))
	case d.State != "clarity-check":
		hints = append(hints, enterHint("open here"))
	}
	if answers && at.Group.Session != "" && len(readyOf(at.Group.Decisions)) > 0 {
		hints = append(hints, letter("s", "send"))
	}
	if answers && at.Group.Off != "" {
		hints = append(hints, letter("x", "not needed"))
	}
	if len(m.running()) > 0 {
		hints = append(hints, letter("u", "undo"))
	}
	hints = append(hints, letter("p", "pane"))
	if answers && at.Group.Session != "" && !at.Group.Closed {
		hints = append(hints, letter("o", "answer in its session"))
	}
	if answers && d.State != "clarity-check" && d.Kind != "question" && len(d.Options) > 0 {
		hints = append(hints, pickHint(min(9, len(d.Options))))
	}
	return append(hints, nextView)
}
