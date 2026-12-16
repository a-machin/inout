package forumview

import "github.com/AaronMachin/inout/internal/protocol"

// Hints are the keys that work in the forum now, for InOut's bottom bar.
// While A writes they're only those that aren't typing, and @1B, which is
// what to type to say who the post affects.
func (m *Model) Hints() []protocol.TabHint {
	kind := protocol.TabHint{Key: "tab", Label: "kind (" + kinds[m.kind] + ")", Press: "tab"}
	if m.writing {
		return []protocol.TabHint{{Key: "⏎", Label: "post", Press: "enter"}, kind,
			{Key: "@1B", Label: "who it affects"}, {Key: "esc", Label: "back to posts", Press: "esc"}}
	}
	// Enter starts a post too, but on one that names a decision it opens that.
	write := protocol.TabHint{Key: "type", Label: "to post", Press: "enter"}
	var hints []protocol.TabHint
	if m.cursor < len(m.posts) {
		if d := decisionLink(m.posts[m.cursor].Text); d != "" {
			hints = append(hints, protocol.TabHint{Key: "⏎", Label: "open " + d, Press: "enter"})
			write.Press = ""
		}
	}
	hints = append(hints, write, kind)
	if len(m.posts) > 0 {
		hints = append(hints, protocol.TabHint{Key: "↑/↓", Label: "move"})
	}
	if m.scroll > 0 && m.maxScroll() > 0 {
		hints = append(hints, protocol.TabHint{Key: "end", Label: "newest", Press: "end"})
	}
	return hints
}
