package app

// This file is A clearing the notes an agent has put in its session's
// summary: the prefix key X, the palette, or a click on the bottom bar's
// hint. It never asks first: they're a few short lines, so the question
// would cost more than it saves.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// noNotesNotice is what the bar says when there's nothing to clear.
const noNotesNotice = "No notes from Claude to clear"

// aboutTab is the session whose notes the key clears: the record's while
// Claude's record is up, else the one the Session block is about while it or
// column 2 has focus, else the open one.
func (m *Model) aboutTab() string {
	if f, up := m.shell.float.(*recordFloat); up {
		return f.tab
	}
	if f := m.shell.focus; f == BlockSession || f == BlockList {
		return m.shell.session.about(m)
	}
	return m.Selection().Tab
}

// clearAgentNotes asks the server to clear tab's notes. With none it only
// says so. A tab that isn't a Claude session shows none, even if it holds some.
func (m *Model) clearAgentNotes(tab string) tea.Cmd {
	if t, ok := m.tabInfo(tab); !ok || kindOf(t, false) == kindShell || len(t.AgentNotes) == 0 {
		m.notice = noNotesNotice
		return nil
	}
	m.send(protocol.Message{Type: protocol.TypeClearAgentNotes, Tab: tab})
	return nil
}

// isRecordUp reports whether Claude's record is the float in front.
func (m *Model) isRecordUp() bool {
	_, up := m.shell.float.(*recordFloat)
	return up
}
