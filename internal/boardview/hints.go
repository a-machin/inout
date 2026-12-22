package boardview

import "github.com/AaronMachin/inout/internal/protocol"

// Hints are the keys that work in the board now, for InOut's bottom bar: the
// ones for the card under the cursor only while there is one, and while A
// types only those that aren't typing.
func (m *Model) Hints() []protocol.TabHint {
	switch {
	case m.box != nil:
		enter := protocol.TabHint{Key: "⏎", Label: "add", Press: "enter"}
		esc := protocol.TabHint{Key: "esc", Label: "cancel", Press: "esc"}
		switch m.boxKind {
		case boxEdit:
			enter.Label = "save"
		case boxSearch:
			enter.Label, esc.Label = "done", "clear search"
		}
		return []protocol.TabHint{enter, esc}
	case m.confirm != "":
		return []protocol.TabHint{{Key: "y", Label: "delete", Press: "y"}, {Key: "n", Label: "keep", Press: "n"}}
	case m.pick != nil:
		return []protocol.TabHint{{Key: "↑/↓", Label: "project"}, {Key: "⏎", Label: "move", Press: "enter"}, {Key: "esc", Label: "cancel", Press: "esc"}}
	}
	c, card := m.selected()
	lane := m.laneAt()
	hints := []protocol.TabHint{{Key: "a", Label: "add", Press: "a"}}
	if card {
		hints = append(hints, protocol.TabHint{Key: "e", Label: "edit", Press: "e"},
			protocol.TabHint{Key: "s", Label: "send to main", Press: "s"}, protocol.TabHint{Key: "d", Label: "delete", Press: "d"})
	}
	hints = append(hints, protocol.TabHint{Key: "/", Label: "search", Press: "/"})
	if card {
		move := "H/L"
		if m.Vim != nil && !m.Vim() {
			move = "⇧←/→"
		}
		hints = append(hints, protocol.TabHint{Key: move, Label: "move"})
		if len(m.targets(c.lane)) > 0 {
			hints = append(hints, protocol.TabHint{Key: "m", Label: "to project", Press: "m"})
		}
	}
	if m.multi() && m.filter == "" && lane.matches() > 0 {
		label := "fold"
		if lane.Folded {
			label = "unfold"
		}
		hints = append(hints, protocol.TabHint{Key: "z", Label: label, Press: "z"})
	}
	if m.doneTooMany(lane) {
		label := "all done"
		if m.allDone[lane.Project] {
			label = "less done"
		}
		hints = append(hints, protocol.TabHint{Key: "D", Label: label, Press: "D"})
	}
	if m.archived {
		hints = append(hints, protocol.TabHint{Key: "v", Label: "hide archived", Press: "v"})
	} else if m.unfinished > 0 {
		hints = append(hints, protocol.TabHint{Key: "v", Label: "archived", Press: "v"})
	}
	if m.filter != "" {
		hints = append(hints, protocol.TabHint{Key: "esc", Label: "clear search", Press: "esc"})
	}
	return hints
}
