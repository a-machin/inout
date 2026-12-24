package boardview

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// Hints are the keys that work in the board now, for InOut's bottom bar: the
// ones for the card under the cursor only while there is one, and while A
// types only those that aren't typing.
func (m *Model) Hints() []protocol.TabHint {
	switch {
	case m.box != nil:
		return []protocol.TabHint{{Key: "⏎", Label: "done", Press: "enter"}, {Key: "esc", Label: "clear search", Press: "esc"}}
	case m.discard:
		return []protocol.TabHint{{Key: "y", Label: "throw away", Press: "y"}, {Key: "n", Label: "go on typing", Press: "n"}}
	case m.edit != nil:
		return m.editHints()
	case m.confirm != "":
		return []protocol.TabHint{{Key: "y", Label: "delete", Press: "y"}, {Key: "n", Label: "keep it", Press: "n"}}
	case m.pick != nil:
		return []protocol.TabHint{{Key: "↑/↓", Label: "project"}, {Key: "⏎", Label: "move", Press: "enter"}, {Key: "esc", Label: "cancel", Press: "esc"}}
	}
	if m.reading != "" {
		return m.pageHints()
	}
	_, card := m.selected()
	lane := m.laneAt()
	add := protocol.TabHint{Key: "a", Label: "add", Press: "a"}
	if m.draftLine() != "" {
		add.Label = "go on with draft"
	}
	// The rest of a card's keys (delete, to project, take) are with it open.
	search := protocol.TabHint{Key: "/", Label: "search", Press: "/"}
	hints := []protocol.TabHint{add, search}
	if card {
		hints = []protocol.TabHint{{Key: "⏎", Label: "open", Press: "enter"}, add, {Key: "e", Label: "edit", Press: "e"},
			{Key: "s", Label: "send to main", Press: "s"}, m.moveHint(), search}
	}
	if m.multi() && m.filter == "" && lane.matches() > 0 {
		label := "fold"
		if lane.Folded {
			label = "unfold"
		}
		hints = append(hints, protocol.TabHint{Key: "z", Label: label, Press: "z"})
	}
	if m.doneTooMany(lane) {
		label := "show all done"
		if m.allDone[lane.Project] {
			label = "show fewer done"
		}
		hints = append(hints, protocol.TabHint{Key: "D", Label: label, Press: "D"})
	}
	if m.archived {
		hints = append(hints, protocol.TabHint{Key: "v", Label: "hide archived", Press: "v"})
	} else if m.unfinished > 0 {
		hints = append(hints, protocol.TabHint{Key: "v", Label: "show archived", Press: "v"})
	}
	if m.filter != "" {
		hints = append(hints, protocol.TabHint{Key: "esc", Label: "clear search", Press: "esc"})
	}
	if len(hints) > mostHints { // folding has its arrow to click too
		hints = slices.DeleteFunc(hints, func(h protocol.TabHint) bool { return h.Key == "z" })
	}
	return hints
}

// mostHints is how many the server takes: any more would be cut from the end.
const mostHints = 8

// moveHint is the keys that move a card between columns.
func (m *Model) moveHint() protocol.TabHint {
	if m.vim() {
		return protocol.TabHint{Key: "H/L", Label: "move"}
	}
	return protocol.TabHint{Key: "⇧←/→", Label: "move"}
}

// pageHints are the keys with a card open.
func (m *Model) pageHints() []protocol.TabHint {
	c, _ := m.current()
	take := "put me on it"
	if c.On == "A" {
		take = "take me off"
	}
	hints := []protocol.TabHint{{Key: "e", Label: "edit", Press: "e"}, m.moveHint()}
	if len(m.targets(c.lane)) > 0 {
		hints = append(hints, protocol.TabHint{Key: "m", Label: "to project", Press: "m"})
	}
	return append(hints, protocol.TabHint{Key: "s", Label: "send to main", Press: "s"}, protocol.TabHint{Key: "t", Label: take, Press: "t"},
		protocol.TabHint{Key: "d", Label: "delete", Press: "d"}, protocol.TabHint{Key: "←/→", Label: "next card"},
		protocol.TabHint{Key: "esc", Label: "back", Press: "esc"})
}

// editHints are the keys in the editor that aren't typing.
func (m *Model) editHints() []protocol.TabHint {
	save, esc := protocol.TabHint{Key: "^s", Label: "save", Press: "ctrl+s"}, "save and go back"
	if m.edit.ref == "" {
		if save.Label, esc = "add", "back"; m.edit.changed() {
			esc = "keep as draft"
		}
	}
	other := "notes"
	if m.edit.inNotes {
		other = "title"
	} else {
		save.Key, save.Press = "⏎", "enter"
	}
	return []protocol.TabHint{save, {Key: "tab", Label: other, Press: "tab"}, {Key: "^c", Label: "throw away", Press: "ctrl+c"},
		{Key: "esc", Label: esc, Press: "esc"}}
}
