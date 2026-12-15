package app

import (
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A project's forum and board run in the project's own folder, so the
// terminal's title and border go by the project's repo, as column 1 does.
func TestFrameOfForumAndBoard(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "Build", ProjectID: "p", Repo: "/src/inout", Colour: "#4fc1c9"},
		{ID: "f", Kind: "forum", Name: "Forum", ProjectID: "p", Repo: "/state/projects/decisions-revamp", Colour: "#ff0000"},
		{ID: "b", Kind: "board", Name: "Board", ProjectID: "p", Repo: "/state/projects/decisions-revamp", Colour: "#ff0000"},
	}
	for _, c := range []struct {
		name, open, repo, title string
		colour                  string // "" for muted
	}{
		{"a session", "a", "/src/inout", "inout › Decisions revamp › Build", "#4fc1c9"},
		{"the forum", "f", "/src/inout", "inout › Decisions revamp › Forum", "#4fc1c9"},
		{"the board", "b", "/src/inout", "inout › Decisions revamp › Board", "#4fc1c9"},
		{"the board of a repo with no tabs open", "b", "/src/other", "other › Decisions revamp › Board", ""},
		{"the board with no repo", "b", "", "Decisions revamp › Board", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "Decisions revamp", Repo: c.repo}}, "p")
			h.m.focused = c.open
			if got := h.m.frameTitle(); got != c.title {
				t.Errorf("title %q, want %q", got, c.title)
			}
			h.m.shell.focus = BlockList
			want := h.m.theme.Muted
			if c.colour != "" {
				want = lipgloss.Color(c.colour)
			}
			if got := h.m.frameColour(); got != want {
				t.Errorf("border %v, want %v", got, want)
			}
		})
	}
}
