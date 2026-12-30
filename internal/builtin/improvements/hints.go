package improvements

import "github.com/AaronMachin/inout/internal/protocol"

// Hints are the keys that work now, for InOut's bottom bar.
func (m *Model) Hints() []protocol.TabHint {
	if m.confirm {
		return []protocol.TabHint{{Key: "y", Label: "apply", Press: "y"}, {Key: "n", Label: "not yet", Press: "n"}}
	}
	if m.askOn {
		return []protocol.TabHint{{Key: "y", Label: "turn on", Press: "y"}, {Key: "n", Label: "not yet", Press: "n"}}
	}
	session := m.open && m.review.session() != ""
	var hints []protocol.TabHint
	if m.canTurnOn() && !m.busy {
		hints = append(hints, protocol.TabHint{Key: "M", Label: "turn on", Press: "M"})
	}
	if len(m.list) == 0 {
		if session {
			hints = append(hints, protocol.TabHint{Key: "s", Label: "go to the session", Press: "s"})
		}
		return hints
	}
	if len(m.marks) > 0 {
		hints = append(hints, protocol.TabHint{Key: "⏎", Label: "apply what's marked", Press: "enter"})
	}
	if c := m.list[m.cur]; c.cant("") == "" {
		hints = append(hints, protocol.TabHint{Key: "a", Label: "accept", Press: "a"}, protocol.TabHint{Key: "r", Label: "reject", Press: "r"})
	}
	// A narrow window drops them from the right.
	if session {
		hints = append(hints, protocol.TabHint{Key: "s", Label: "ask the session", Press: "s"})
	}
	hints = append(hints, protocol.TabHint{Key: "A/R", Label: "rest of the file"}, protocol.TabHint{Key: "E", Label: "accept all left", Press: "E"})
	change, file := "j/k", "J/K"
	if m.Vim != nil && !m.Vim() {
		change, file = "↑/↓", "⇧↑/↓"
	}
	return append(hints, protocol.TabHint{Key: change, Label: "change"}, protocol.TabHint{Key: file, Label: "file"})
}
