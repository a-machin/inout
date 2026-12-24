package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// clearsSent is how many clear-agent-notes messages were sent, and for
// which tabs.
func clearsSent(sent []protocol.Message) []string {
	var tabs []string
	for _, m := range sent {
		if m.Type == protocol.TypeClearAgentNotes {
			tabs = append(tabs, m.Tab)
		}
	}
	return tabs
}

func TestClearAgentNotes(t *testing.T) {
	t.Run("prefix X clears the open session's notes", func(t *testing.T) {
		h := sessionWindow(t, "k", notesTabs())
		h.press("ctrl+b", "X")
		if got := clearsSent(h.srv.take()); len(got) != 1 || got[0] != "k" {
			t.Errorf("clears sent for %v, want one for k", got)
		}
	})
	t.Run("with none it sends nothing and says so", func(t *testing.T) {
		h := sessionWindow(t, "k", sessionTabs())
		h.press("ctrl+b", "X")
		if got := clearsSent(h.srv.take()); len(got) != 0 {
			t.Errorf("clears sent for %v, want none", got)
		}
		if h.m.notice != "No notes from Claude to clear" {
			t.Errorf("notice is %q", h.m.notice)
		}
	})
	t.Run("from the block on a harness row it is the harness's", func(t *testing.T) {
		tabs := notesTabs()
		tabs[0].AgentNotes = []string{"The harness's note"}
		h := sessionWindow(t, "k", tabs)
		highlight(t, "main", true)
		h.m.Focus(BlockSession)
		h.press("ctrl+b", "X")
		if got := clearsSent(h.srv.take()); len(got) != 1 || got[0] != "main" {
			t.Errorf("clears sent for %v, want one for main", got)
		}
	})
	t.Run("from the list it is the open session's", func(t *testing.T) {
		h := sessionWindow(t, "k", notesTabs())
		highlight(t, "a", false)
		h.m.Focus(BlockList)
		h.press("ctrl+b", "X")
		if got := clearsSent(h.srv.take()); len(got) != 1 || got[0] != "k" {
			t.Errorf("clears sent for %v, want one for k", got)
		}
	})
	t.Run("the hint shows only with notes", func(t *testing.T) {
		h := sessionWindow(t, "k", sessionTabs())
		h.m.Focus(BlockSession)
		if got := shellBarText(h); strings.Contains(got, "clear Claude's notes") {
			t.Errorf("the bar has the hint with no notes: %q", got)
		}
		h = sessionWindow(t, "k", notesTabs())
		h.m.Focus(BlockSession)
		got := shellBarText(h)
		if !strings.Contains(got, "^b X clear Claude's notes") || strings.Index(got, "x close") > strings.Index(got, "clear Claude's notes") {
			t.Errorf("the bar is %q, want ^b X clear Claude's notes after x close", got)
		}
	})
	t.Run("a click on the hint does what the key does", func(t *testing.T) {
		h := sessionWindow(t, "k", notesTabs())
		h.m.Focus(BlockSession)
		h.clicked(barX(t, h, "clear Claude's notes"), h.m.shellLayout().Bar.Y)
		if got := clearsSent(h.srv.take()); len(got) != 1 || got[0] != "k" {
			t.Errorf("clears sent for %v, want one for k", got)
		}
	})
	t.Run("it never asks first", func(t *testing.T) {
		h := sessionWindow(t, "k", notesTabs())
		h.press("ctrl+b", "X")
		if h.m.confirm != nil {
			t.Error("a question came up")
		}
	})
	t.Run("with a float up it does what rename does", func(t *testing.T) {
		h := sessionWindow(t, "k", notesTabs())
		h.m.OpenFloat(&testFloat{name: "f"})
		h.m.do(keys.RenameTab)
		renamed := h.m.mode == modeRename
		h.srv.take()
		h.m.do(keys.ClearAgentNotes)
		if got := clearsSent(h.srv.take()); (len(got) != 0) != renamed {
			t.Errorf("with a float up rename acted: %v, clear sent %v", renamed, got)
		}
	})
}

// A tab that draws as a shell (its Claude was lost) can still hold notes: no
// hint offers to clear them and the key does nothing.
func TestClearAgentNotesNeedsAClaude(t *testing.T) {
	tabs := notesTabs()
	tabs[5].AgentNotes = []string{"left from a lost Claude"}
	h := sessionWindow(t, "z", tabs)
	h.m.Focus(BlockSession)
	if got := shellBarText(h); strings.Contains(got, "clear Claude's notes") {
		t.Errorf("the bar offers to clear Claude's notes on a shell: %q", got)
	}
	h.srv.take()
	h.press("ctrl+b", "X")
	if got := clearsSent(h.srv.take()); len(got) != 0 {
		t.Errorf("clears sent for %v, want none", got)
	}
	if h.m.notice != noNotesNotice {
		t.Errorf("notice is %q", h.m.notice)
	}
}

// With the record up, prefix X is about the record's session, whatever is
// highlighted behind it.
func TestClearAgentNotesFromTheRecord(t *testing.T) {
	tabs := notesTabs()
	tabs[0].AgentNotes = []string{"The harness's note"}
	h := sessionWindow(t, "k", tabs)
	highlight(t, "main", true)
	h.m.Focus(BlockList)
	h.m.OpenRecord("k")
	h.srv.take()
	h.press("ctrl+b", "X")
	if got := clearsSent(h.srv.take()); len(got) != 1 || got[0] != "k" {
		t.Errorf("clears sent for %v, want one for k", got)
	}
}
