package app

// The toast and the notification list as they look over a session, at the
// boards' size (S07, W2) and at one where the terminal has the window to
// itself.

import (
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// attentionWindow is S01's window on 1A1 at w×h, focus on the terminal.
func attentionWindow(t *testing.T, w, h int) *harness {
	t.Helper()
	win := col1Window(t, s01Projects(), s01Tabs(), "1a1")
	// The list's times are local ones, and the golden's mustn't depend on where.
	win.m.now = func() time.Time { return col1Now.UTC() }
	win.update(tea.WindowSizeMsg{Width: w, Height: h})
	win.m.Focus(BlockTerminal)
	return win
}

func TestToastGolden(t *testing.T) {
	for _, s := range [][2]int{{200, 50}, {120, 30}} {
		t.Run(fmt.Sprintf("%dx%d", s[0], s[1]), func(t *testing.T) {
			h := attentionWindow(t, s[0], s[1])
			tabs := s01Tabs()
			for i := range tabs {
				if tabs[i].ID == "5j1" {
					tabs[i].NeedsYou = "Allow Bash(make test)?"
				}
			}
			before, focus := h.m.Selection(), h.m.FocusedBlock()
			h.tabs(s01Projects(), tabs, "1a1")
			if h.m.Selection() != before || h.m.FocusedBlock() != focus {
				t.Errorf("the toast moved the window: %+v, %v", h.m.Selection(), h.m.FocusedBlock())
			}
			golden(t, h, fmt.Sprintf("toast-%dx%d", s[0], s[1]))
		})
	}
}

func TestNotificationsGolden(t *testing.T) {
	for _, s := range [][2]int{{200, 50}, {120, 30}} {
		t.Run(fmt.Sprintf("%dx%d", s[0], s[1]), func(t *testing.T) {
			h := attentionWindow(t, s[0], s[1])
			projects := s01Projects()
			for i := range projects {
				if projects[i].ID == "dec" {
					projects[i].ForumNew = 3
				}
			}
			h.tabs(projects, s01Tabs(), "1a1")
			ago := func(d time.Duration) int64 { return col1Now.Add(-d).UnixMilli() }
			h.m.reads = noteReads{Seen: ago(9 * time.Hour), Visited: map[string]int64{"sd616-1": ago(30 * time.Minute)}}
			h.m.notesAll = []protocol.Notification{
				{At: ago(2 * time.Minute), Kind: protocol.NotifyNeedsYou, Tab: "5j1", Name: "5J1 Esc back to Claude", Text: "Allow?", Project: "dec"},
				{At: ago(4 * time.Minute), Kind: protocol.NotifyForum, Text: "decision: one", Project: "dec"},
				{At: ago(5 * time.Minute), Kind: protocol.NotifyForum, Text: "status: two", Project: "dec"},
				{At: ago(6 * time.Minute), Kind: protocol.NotifyForum, Text: "note: three", Project: "dec"},
				{At: ago(9 * time.Minute), Kind: protocol.NotifyLook, Tab: "r1", Name: "R1 release.sh", Text: "can't find the tag", Project: "paas"},
				{At: ago(12 * time.Minute), Kind: protocol.NotifyDone, Tab: "gen-1", Name: "gen", Text: "Claude has finished", Project: "gen"},
				{At: ago(15 * time.Minute), Kind: protocol.NotifyPlugin, Plugin: "Decisions", Tab: "adr-1", Name: "adr", Text: "added a decision", Project: "adr"},
				{At: ago(40 * time.Minute), Kind: protocol.NotifyDone, Tab: "sd616-1", Name: "sd616", Text: "Claude has finished", Project: "sd616"},
				{At: ago(50 * time.Minute), Kind: protocol.NotifyStarted, Tab: "1a1", Name: "1A1 Sending", Project: "dec"},
			}
			before, focus := h.m.Selection(), h.m.FocusedBlock()
			h.press("ctrl+b", "N")
			if h.m.Selection() != before || h.m.FocusedBlock() != focus {
				t.Errorf("the list moved the window: %+v, %v", h.m.Selection(), h.m.FocusedBlock())
			}
			golden(t, h, fmt.Sprintf("notifications-%dx%d", s[0], s[1]))
		})
	}
}
