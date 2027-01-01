package pane

import (
	"strconv"
	"strings"
)

// A decision open in the docked pane can be withdrawn by its session, or answered from
// the strip, the decisions tab or the chat. The page says so at once, and what
// the user had half written stays on it to copy.

// wentKey is the ring stop on the line that says so, and halfKey those on the
// lines of what was half written, so the keys that move can reach all of it.
const wentKey = "went"

func halfKey(i int) string { return "half:" + strconv.Itoa(i) }

// halfWritten is what the user has typed in the box open on a decision, "" for none.
// A box asking why comes after the answer it's for, so that's with it.
func (m Model) halfWritten() string {
	if m.screen != screenDecision || m.dv.box == nil {
		return ""
	}
	text := m.openField(decisionBoxKey(m.dv.dec, *m.dv.box)).draft()
	if p := m.dv.box.pending; p != nil && p.Text != "" {
		text = strings.TrimRight(p.Text+"\n"+text, "\n")
	}
	if isBlank(text) {
		return ""
	}
	return text
}

// wentElsewhere is m with its open decision, which was was, no longer waiting and not
// by a key pressed here. Its box closes, and what's typed next waits for a pause, as
// the same letters are commands without the box. half is what was typed in it.
func (m Model) wentElsewhere(was Decision, half string) Model {
	d := m.dv.dec
	if m.cfg.Strip || m.dv.call {
		return m
	}
	if isWaiting(d) {
		m.dv.went, m.dv.half = "", ""
		return m
	}
	// An answer being sent takes nothing from the user unless they were changing it.
	gone := isWaiting(was) || d.State != was.State && (isHidden(d) || m.dv.box != nil && settled(d))
	if !gone {
		return m
	}
	m.dv.went = whyGone(was, []Decision{d})
	asking := m.dv.box == nil && isAskKey(m.dv.ring)
	if asking && !isHidden(d) {
		return m // a question can still be put to the session
	}
	if asking {
		half = m.drafts[m.dv.ring]
	}
	typing := asking || m.dv.box != nil
	m = m.cancelHeld()
	m.dv.half, m.dv.box, m.dv.ring = half, nil, wentKey
	again := m.unseen.again && m.unseen.waits()
	m.unseen = unseenAfter(m.dv.went, typing)
	m.unseen.again = again
	m.unseen.text = m.unseen.why + "." + pauseAtAll
	if !m.blurred {
		m.status = m.unseen.text
	}
	return m
}

// asTyped is a line in rows of width columns with every space kept, broken after a
// space where there's one.
func asTyped(line string, width int) []string {
	var rows []string
	for DisplayWidth(line) > width {
		head, rest := SplitAtColumns(line, width)
		if i := strings.LastIndex(head, " ") + 1; i > 0 {
			head, rest = line[:i], line[i:]
		}
		if head == "" {
			break
		}
		rows, line = append(rows, head), rest
	}
	return append(rows, line)
}

// wentLines is the page's line saying what became of the decision, then what was half
// written, as it was typed and with nothing beside it that a copy would pick up.
func wentLines(v decisionView, c decisionCtx, width int) (out []Line, stops []string) {
	if v.went == "" {
		return nil, nil
	}
	for i, l := range wrapLines(v.went, width-2) {
		line := Line{Name: "went", Segs: []Seg{{Text: "  ", Style: Style{}}, {Text: l, Style: Style{Colour: "warning", Bold: true}}}}
		if i == 0 {
			line.Key = wentKey
			line.Segs[0].Text = ringMark(wentKey, v.ring, c.focused) + " "
		}
		out = append(out, line)
	}
	stops = []string{wentKey}
	if v.half == "" {
		return append(out, Line{}), stops
	}
	out = append(out, plain("  What you'd written, to copy:", Style{Dim: true}))
	n := 0
	for _, typed := range strings.Split(v.half, "\n") {
		for _, l := range asTyped(typed, width) {
			key := halfKey(n)
			out = append(out, Line{Key: key, Name: "half", Segs: []Seg{{Text: l, Style: Style{Selected: v.ring == key}}}})
			stops = append(stops, key)
			n++
		}
	}
	return append(out, Line{}), stops
}
