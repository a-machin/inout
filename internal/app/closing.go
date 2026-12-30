package app

// This file is what the window shows of a session's closing questions: its
// answers in the Session block, and asking for them by hand.

import (
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
)

// askClosing asks tab's session its closing questions. The server says how that
// went.
func (m *Model) askClosing(tab string) {
	if t, ok := m.tabInfo(tab); !ok || !hasClaude(t) || otherAgent(t) {
		m.notice = "Only a Claude session has closing questions"
		return
	}
	m.send(protocol.Message{Type: protocol.TypeClosing, Tab: tab})
}

// closesSoon reports whether t closes once it has given its closing answers. A
// second press closes it at once, so isn't asked about again.
func closesSoon(t protocol.TabInfo) bool { return t.Closing != nil && t.Closing.Ends }

// closingHeld takes what the server says this window's closing waits for, ""
// for nothing any more.
func (m *Model) closingHeld(text string) {
	was := m.heldLine()
	if text == "" || m.holding == "" {
		m.holdEsc = text != ""
	}
	m.holding = text
	if text != "" || was != "" && m.notice == was {
		m.notice = m.heldLine()
	}
}

// heldLine is what the window says of it.
func (m *Model) heldLine() string {
	if m.holdEsc {
		return m.holding + " · esc closes now"
	}
	return m.holding
}

// closeHeldNow takes key k, and reports whether it closed at once what waits:
// esc does when it's the next key, with nothing open that esc is for. After any
// other the user has moved on, and esc is their program's again.
func (m *Model) closeHeldNow(k string) bool {
	now := m.holdEsc && k == "esc" && m.mode == modeTab && m.shell.float == nil
	m.holdEsc = false
	if now {
		m.holding, m.notice = "", ""
		m.send(protocol.Message{Type: protocol.TypeClosingHold})
	}
	return now
}

// closingAnswers is what t's session answered, "" for a question it had
// nothing for.
func closingAnswers(t protocol.TabInfo) []string {
	if t.Closing == nil {
		return nil
	}
	return t.Closing.Answers
}

// closingLabel names t's answer i: by its question, or as the whole reply when
// the session didn't answer by number.
func closingLabel(t protocol.TabInfo, i int) string {
	if len(t.Closing.Answers) != len(claude.ClosingLabels) {
		return "Closing answers"
	}
	return claude.ClosingLabels[i]
}

// closingRoom is the height of block below which they have one row.
const closingRoom = 10

// closingRow is rows, the answers, as one.
func closingRow(rows []styledLine, muted lipgloss.Style) []styledLine {
	if len(rows) < 2 {
		return rows
	}
	return []styledLine{{{text: plural(len(rows), "closing answer"), style: muted, act: actRecord}}}
}

// closingLines is the block's rows for them, w cells wide: a row for each
// answer, that it's answering, or that low has them off. They give way
// altogether to what the session asks.
func closingLines(f sessionFacts, w int, muted, text lipgloss.Style) []styledLine {
	c := f.Tab.Closing
	switch {
	case c == nil || f.Tab.NeedsYou != "" || f.Tab.State == "needs_you" || f.Tab.Look != "":
		return nil
	case c.Ends:
		return []styledLine{{{text: "Closes once it has answered", style: muted}}}
	case c.Asking:
		return []styledLine{{{text: "Answering closing questions", style: muted}}}
	}
	var out []styledLine
	for i, a := range c.Answers {
		if a = cleanWhole(a); a != "" {
			out = append(out, styledLine{{text: closingLabel(f.Tab, i) + ": ", style: muted, act: actRecord}, {text: a, style: text, act: actRecord}}.fit(w))
		}
	}
	if len(out) == 0 && c.Worked && f.Low {
		out = append(out, styledLine{{text: "Closing questions off: token use is low", style: muted, act: actTokenUse}}.fit(w))
	}
	return out
}
