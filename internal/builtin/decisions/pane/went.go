package pane

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/kinds"
)

// A decision open in the docked pane can be withdrawn by its session, or answered from
// the strip, the decisions tab or the chat. The page says so at once, and what
// the user had half written stays on it to copy.

// wentKey is the ring stop on the line that says so, and halfKey those on the
// lines of what was half written, so the keys that move can reach all of it.
const wentKey = "went"

func halfKey(i int) string { return "half:" + strconv.Itoa(i) }

// onWent is whether the keys are on those lines, where enter answers nothing.
func (v decisionView) onWent() bool { return v.ring == wentKey || strings.HasPrefix(v.ring, "half:") }

// words is something the user had typed for a decision and not sent, and what it was for.
type words struct {
	For, Text string
	ask       bool // a question for the session
}

// halfWritten is everything the user has typed for the open decision and not sent, in its
// open box or one they left.
func (m Model) halfWritten() []words {
	if m.screen != screenDecision {
		return nil
	}
	d := m.dv.dec
	path, _, ok := draftFile(answerKey(d))
	if !ok {
		return nil
	}
	var out []words
	for _, key := range slices.Sorted(maps.Keys(m.drafts)) { // the answer comes first
		p, kind, ok := draftFile(key)
		text := m.drafts[key]
		if !ok || p != path || isBlank(text) {
			continue
		}
		w := words{For: "What you'd written", Text: text}
		name, n, _ := strings.Cut(kind, ":")
		switch name {
		case "answer":
		case "ask":
			w.For, w.ask = "Your question, not sent", true
		case "condition":
			w.For = "Your condition on option " + n
		case "reason":
			w.For = "Your reason"
		case orderBox:
			w.For = "The order you'd made"
			var items []string
			for i, at := range kinds.OrderFrom(text, len(d.Items)) {
				items = append(items, strconv.Itoa(i+1)+". "+d.Items[at-1])
			}
			if w.Text = strings.Join(items, "\n"); w.Text == "" {
				continue
			}
		}
		out = append(out, w)
	}
	return out
}

// wentElsewhere is m with its open decision, which was was, no longer waiting and not
// by a key pressed here. Its box closes, and what's typed next waits for a pause, as
// the same letters are commands without the box. half is what the user had typed then, as
// where it was answered may have cleared the drafts.
func (m Model) wentElsewhere(was Decision, half []words) Model {
	d := m.dv.dec
	if m.cfg.Strip || m.dv.call {
		return m
	}
	if isWaiting(d) {
		if m.dv.went != "" && m.status == m.unseen.text {
			m.status = ""
		}
		m.dv.went, m.dv.half = "", nil
		return m
	}
	// An answer being sent takes nothing from the user unless they were changing it.
	gone := isWaiting(was) || d.State != was.State && (isHidden(d) || m.dv.box != nil && settled(d))
	if !gone {
		return m
	}
	if m.canAsk(d) { // its box still shows, with the question in it
		half = slices.DeleteFunc(half, func(w words) bool { return w.ask })
	}
	m.dv.went, m.dv.half = whyGone(was, []Decision{d}), half
	asking := m.dv.box == nil && isAskKey(m.dv.ring)
	if asking && m.canAsk(d) {
		return m // a question can still be put to the session
	}
	typing := asking || m.dv.box != nil
	m = m.cancelHeld()
	m.dv.box, m.dv.ring = nil, wentKey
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
	n := 0
	for _, w := range v.half {
		out = append(out, plain("  "+w.For+", to copy:", Style{Dim: true}))
		for _, typed := range strings.Split(w.Text, "\n") {
			for _, l := range asTyped(typed, width) {
				key := halfKey(n)
				out = append(out, Line{Key: key, Name: "half", Segs: []Seg{{Text: l, Style: Style{Selected: v.ring == key}}}})
				stops = append(stops, key)
				n++
			}
		}
	}
	return append(out, Line{}), stops
}
