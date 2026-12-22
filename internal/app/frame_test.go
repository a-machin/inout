package app

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A project's forum, board and notes run in the project's own folder, so the
// terminal's title goes by the project's repo, as column 1 does.
func TestFrameOfForumAndBoard(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "Build", ProjectID: "p", Repo: "/src/inout", Colour: "#4fc1c9"},
		{ID: "f", Kind: "forum", Name: "Forum", ProjectID: "p", Repo: "/state/projects/decisions-revamp", Colour: "#ff0000"},
		{ID: "b", Kind: "board", Name: "Board", ProjectID: "p", Repo: "/state/projects/decisions-revamp", Colour: "#ff0000"},
		{ID: "n", Kind: "notes", Name: "Notes", ProjectID: "p", Repo: "/state/projects/decisions-revamp", Colour: "#ff0000"},
	}
	for _, c := range []struct {
		name, open, repo, title string
	}{
		{"a session", "a", "/src/inout", "inout › Decisions revamp › Build"},
		{"the forum", "f", "/src/inout", "inout › Decisions revamp › Forum"},
		{"the board", "b", "/src/inout", "inout › Decisions revamp › Board"},
		{"the notes", "n", "/src/inout", "inout › Decisions revamp › Notes"},
		{"the board of a repo with no tabs open", "b", "/src/other", "other › Decisions revamp › Board"},
		{"the board with no repo", "b", "", "Decisions revamp › Board"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "Decisions revamp", Repo: c.repo}}, "p")
			h.m.focused = c.open
			if got := h.m.frameTitle(); got != c.title {
				t.Errorf("title %q, want %q", got, c.title)
			}
		})
	}
}

// Only the block the keys go to is lit: with them in a list, the session's
// border is the same grey as the other blocks', whatever its repo's colour.
func TestSessionBorderIsGreyWithoutTheKeys(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	if got := h.m.frameColour(); got != h.m.theme.Focus {
		t.Errorf("with the keys the border is %v, want the focus colour", got)
	}
	for _, tab := range []string{"1", "2"} { // in two repos
		h.press("ctrl+b", tab)
		h.m.shell.focus = BlockList // no key can move it here, terminal-only
		if got := h.m.frameColour(); got != h.m.theme.Border {
			t.Errorf("tab %s without the keys has a border of %v, want the other blocks' colour", tab, got)
		}
	}
}

func TestKeysStillGoToTheTabWhenZoomed(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "z")
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a" || k.Key.Text != "x" {
		t.Errorf("sent %+v", k)
	}
}

// In a window too small for the columns zoom changes nothing, so the server
// isn't told.
func TestZoomSendsNothingWhenTheSizeIsTheSame(t *testing.T) {
	h := start(t, testSettings(t), 50, 20, threeTabs)
	h.srv.take()
	for range 2 {
		h.press("ctrl+b", "z")
		h.srv.none(t, protocol.TypeShow)
	}
}

// At full width zoom gives the tab the columns' room, and gives it back.
func TestZoomResizesTheTab(t *testing.T) {
	h := shellHarness(t)
	h.m.zoomed = false
	h.resize(200, 50)
	before := h.m.sentShown[0].Cols
	h.srv.take()
	h.press("ctrl+b", "z")
	if s := h.srv.last(t, protocol.TypeShow); s.Shown[0].Cols != 198 || before >= 198 {
		t.Fatalf("zoomed from %d columns to %+v, want 198", before, s.Shown)
	}
	h.press("ctrl+b", "z")
	if s := h.srv.last(t, protocol.TypeShow); s.Shown[0].Cols != before {
		t.Fatalf("back at %+v, want %d columns", s.Shown, before)
	}
}

// A folder outside git isn't a repo, so the title doesn't name it. A harness
// runs in such a folder and goes by its project's repo, as column 1 does.
func TestFrameOfSessionOutsideGit(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "Build", ProjectID: "p", Repo: "/work/book-clue-dev-catch-up", NotGit: true},
		{ID: "m", Key: "main", Name: "Billing exports", ProjectID: "p", Repo: "/state/projects/billing-exports", NotGit: true},
	}
	for _, c := range []struct{ name, open, repo, title string }{
		{"a session", "a", "/src/kitchen-timer", "Billing exports › Build"},
		{"the harness", "m", "/src/kitchen-timer", "kitchen-timer › Billing exports › Project harness"},
		{"the harness with no repo", "m", "", "Billing exports › Project harness"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "Billing exports", Repo: c.repo, Main: "m"}}, "p")
			h.m.focused = c.open
			if got := h.m.frameTitle(); got != c.title {
				t.Errorf("title %q, want %q", got, c.title)
			}
		})
	}
}

// S01 and S13 draw the key in the Everything block's title purple.
func TestEverythingTitleKeyIsPurple(t *testing.T) {
	h := colWindow(t, nil, nil, "")
	r, ok := h.m.blockRect(BlockEverything)
	if !ok {
		t.Fatal("no Everything block")
	}
	top := h.m.drawBlock(h.m.shell.everything, r, false)
	top, _, _ = strings.Cut(top, "\n")
	purple := lipgloss.NewStyle().Foreground(h.m.theme.NeedsYou).Render("^⇧g")
	if !strings.Contains(top, purple) {
		t.Errorf("title %q has no purple key", top)
	}
}

// The server names a session with no key after its role, so the title goes by
// what column 2 shows: the title it was started with, or its new name.
func TestFrameOfSessionWithNoKey(t *testing.T) {
	for _, c := range []struct{ name, title string }{
		{"Builder", "Decisions revamp › Home by repo"},
		{"Home page", "Decisions revamp › Home page"},
	} {
		tabs := []protocol.TabInfo{{ID: "a", Name: c.name, Title: "Home by repo", RoleLabel: "Builder", Kind: "claude", ProjectID: "p"}}
		h := colWindow(t, tabs, []protocol.ProjectInfo{{ID: "p", Name: "Decisions revamp"}}, "p")
		h.m.focused = "a"
		if got := h.m.frameTitle(); got != c.title {
			t.Errorf("named %q: title %q, want %q", c.name, got, c.title)
		}
	}
}
