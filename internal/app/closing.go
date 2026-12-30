package app

// This file is what the window shows of a session's closing questions: its
// answers in the Session block, and asking for them by hand.

import (
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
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
		out = append(out, styledLine{{text: "Closing questions · " + spend.Off, style: muted, act: actTokenUse}}.fit(w))
	}
	return out
}
