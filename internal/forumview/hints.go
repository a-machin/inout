package forumview

import "github.com/AaronMachin/inout/internal/protocol"

// Hints are the keys that work in the forum now, for InOut's bottom bar.
// While A writes they're only those that aren't typing, and @1B, which is
// what to type to say who the post affects.
func (m *Model) Hints() []protocol.TabHint {
	kind := protocol.TabHint{Key: "tab", Label: "kind (" + kinds[m.kind] + ")", Press: "tab"}
	if m.writing {
		back := "back to posts"
		if m.open != "" {
			back = "back to the post"
		}
		return []protocol.TabHint{{Key: "⏎", Label: "post", Press: "enter"}, kind,
			{Key: "@1B", Label: "who it affects"}, {Key: "esc", Label: back, Press: "esc"}}
	}
	if m.open != "" {
		var hints []protocol.TabHint
		reply := protocol.TabHint{Key: "type", Label: "to reply", Press: "enter"}
		if d := m.decision(); d != "" {
			hints = append(hints, protocol.TabHint{Key: "⏎", Label: "open " + d, Press: "enter"})
			reply.Press = ""
		}
		return append(hints, reply, protocol.TabHint{Key: "←/→", Label: "previous/next"},
			protocol.TabHint{Key: "esc", Label: "back", Press: "esc"})
	}
	i := m.cursorRow()
	if i < 0 {
		return []protocol.TabHint{{Key: "type", Label: "to post", Press: "enter"}, kind}
	}
	enter := protocol.TabHint{Key: "⏎", Label: "open", Press: "enter"}
	if r := m.laid().rows[i]; r.kind == rowMore {
		enter.Label = "unfold"
		if m.unfolded[m.posts[r.post].ID] {
			enter.Label = "fold"
		}
	}
	hints := []protocol.TabHint{enter, {Key: "type", Label: "to post"}, kind, {Key: "↑/↓", Label: "move"}}
	if m.top > 0 {
		hints = append(hints, protocol.TabHint{Key: "home", Label: "newest", Press: "home"})
	}
	return hints
}
