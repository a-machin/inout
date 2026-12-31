package pane

import (
	"fmt"
	"strings"
)

// What the dashboard has on record of a settled decision, for its answer view.

func recordTime(s string) string {
	if s == "" {
		return ""
	}
	t := dashTime(s)
	if t.IsZero() {
		return s
	}
	return t.Local().Format("2 Jan 15:04")
}

// decidedRows is what was decided, and why the user went against Claude's pick.
func decidedRows(d DashDecision) []flowRow {
	rows := answerRows(d)
	if a := d.Answer; a != nil && a.OverruleReason != "" {
		rows = append(rows, flowRow{"Went against Claude's pick: " + a.OverruleReason, Style{}})
	}
	return rows
}

// RecordLines draws what the question doesn't say of a decision, none wider
// than width: what came of it, when, what it led to, and the session at the
// time. all resolves the titles of the decisions it leads to and finds those
// that name it.
func RecordLines(d DashDecision, all []DashDecision, width int) []Line {
	width = max(1, width)
	var out []Line
	heading := func(s string) {
		if len(out) > 0 {
			out = append(out, Line{})
		}
		out = append(out, plain(CutToWidth(s, width), Style{Colour: "suggestion", Bold: true, Label: true}))
	}
	// text adds wrapped text, indented, with lead on its first row only.
	text := func(lead, s string, indent int, st Style) {
		if s == "" && lead == "" {
			return
		}
		pad := strings.Repeat(" ", indent)
		room := max(1, width-indent-DisplayWidth(lead))
		for i, l := range wrapLines(s, room) {
			if i == 0 {
				out = append(out, plain(pad+lead+l, st))
			} else {
				out = append(out, plain(pad+strings.Repeat(" ", DisplayWidth(lead))+l, st))
			}
		}
	}
	dim := Style{Dim: true}

	heading("What came of it")
	if len(d.Outcomes) == 0 {
		text("", "Nothing recorded yet", 0, dim)
	}
	for i, o := range d.Outcomes {
		if i > 0 {
			out = append(out, Line{})
		}
		if at := recordTime(o.At); at != "" {
			text("", at, 0, dim)
		}
		text("", o.Did, 0, Style{})
		for _, c := range o.Commits {
			text("commit ", c, 2, Style{})
		}
		for _, f := range o.Files {
			text("file ", f, 2, Style{})
		}
	}

	var when [][2]string
	if d.Answer != nil {
		when = append(when, [2]string{"Answered", recordTime(d.Answer.AnsweredAt)})
	}
	when = append([][2]string{{"Asked", recordTime(d.CreatedAt)}}, when...)
	when = append(when, [2]string{"Handed to Claude", recordTime(d.ToldAt)}, [2]string{"Read by Claude", recordTime(d.SentAt)})
	var rows []string
	for _, w := range when {
		if w[1] != "" {
			rows = append(rows, fmt.Sprintf("%-17s%s", w[0], w[1]))
		}
	}
	if len(rows) > 0 {
		heading("When")
		for _, r := range rows {
			text("", r, 0, Style{})
		}
	}

	title := func(id string) string {
		for _, o := range all {
			if o.ID == id && o.StoreFolder() == d.StoreFolder() {
				return id + " " + o.Title
			}
		}
		return id
	}
	var led []string
	if d.FollowsUp != "" {
		led = append(led, "Follows up "+title(d.FollowsUp))
	}
	for _, id := range named(d) {
		led = append(led, "After "+title(id))
	}
	seen := map[string]bool{}
	var by []string
	for _, o := range all {
		if o.StoreFolder() != d.StoreFolder() || o.ID == d.ID {
			continue
		}
		for _, id := range named(o) {
			if id == d.ID {
				by = append(by, o.ID)
				seen[o.ID] = true
				break
			}
		}
	}
	if d.SupersededBy != "" && !seen[d.SupersededBy] {
		by = append(by, d.SupersededBy)
	}
	for _, id := range by {
		led = append(led, "Then "+title(id))
	}
	if len(led) > 0 {
		heading("Led to")
		for _, l := range led {
			text("", l, 0, Style{})
		}
	}

	heading("Session at the time")
	if c := d.Context; c == nil {
		text("", "No session record when this was asked", 0, dim)
	} else {
		text("", c.Title, 0, Style{Bold: true})
		text("", c.Summary, 0, Style{})
		text("Now: ", c.Now, 0, Style{})
		text("Step: ", c.Step, 0, Style{})
	}
	switch d.Waiting {
	case "blocked":
		if d.Blocks != "" {
			text("Blocked: ", d.Blocks, 0, Style{Colour: "warning"})
		} else {
			text("", "Blocked", 0, Style{Colour: "warning"})
		}
	case "carrying-on":
		text("", "Carrying on", 0, Style{})
	}
	return out
}
