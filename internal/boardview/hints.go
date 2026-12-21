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
	}
	_, card := m.selected()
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
	}
	if m.filter != "" {
		hints = append(hints, protocol.TabHint{Key: "esc", Label: "clear search", Press: "esc"})
	}
	return hints
}
