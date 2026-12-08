package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// inputHarness is a window on tab a, with vim as given.
func inputHarness(t *testing.T, vim bool) *harness {
	t.Helper()
	set := testSettings(t)
	set.Vim = vim
	h := start(t, set, 120, 30, threeTabs)
	h.focusTab("a")
	return h
}

// inputMessage asks for text on tab, starting with text.
func inputMessage(tab, id, text string) protocol.Message {
	return protocol.Message{Type: protocol.TypeInput, ID: id, Tab: tab, Title: "Add a line to this tab's notes", Text: text}
}

// inputAnswers is every input-answer the window sent since the last take.
func inputAnswers(h *harness) []protocol.Message {
	var out []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeInputAnswer {
			out = append(out, m)
		}
	}
	return out
}

// typeIn types s a key at a time.
func typeIn(h *harness, s string) {
	for _, r := range s {
		h.press(string(r))
	}
}

func TestPluginInputVimEditing(t *testing.T) {
	h := inputHarness(t, true)
	h.server(inputMessage("a", "i1", "one two"))
	if h.m.mode != modePluginInput {
		t.Fatalf("mode %v", h.m.mode)
	}
	plain := h.plain()
	for _, want := range []string{" Add a line to this tab's notes ", "one two", " enter ok   esc cancel "} {
		if !strings.Contains(plain, want) {
			t.Fatalf("no %q in\n%s", want, plain)
		}
	}
	// As in the rename: Esc is normal mode, 0 the start, dw deletes a word
	// and i inserts.
	h.press("esc")
	if !h.m.plugInput.input.Normal() || !strings.Contains(h.plain(), "normal") {
		t.Fatalf("esc didn't go to normal mode:\n%s", h.plain())
	}
	h.press("0", "d", "w", "i")
	typeIn(h, "three ")
	if got := h.m.plugInput.input.Value(); got != "three two" {
		t.Fatalf("text %q", got)
	}
	if got := inputAnswers(h); len(got) != 0 {
		t.Fatalf("editing sent %+v", got)
	}
	// The cursor is in the box, on the text.
	box, bx, by := h.m.pluginInputBox()
	c := h.m.cursor()
	if box == "" || c == nil || c.Y != by+1 || c.X != bx+2+len("three ") {
		t.Fatalf("cursor %+v, box at %d,%d", c, bx, by)
	}
}

func TestPluginInputEnterSends(t *testing.T) {
	h := inputHarness(t, false)
	h.server(inputMessage("a", "i1", ""))
	typeIn(h, "remember")
	h.update(tea.PasteMsg{Content: " the milk"})
	h.press("enter")
	got := inputAnswers(h)
	if len(got) != 1 || got[0].ID != "i1" || got[0].Text != "remember the milk" || got[0].Cancelled {
		t.Fatalf("answers %+v", got)
	}
	if h.m.mode != modeTab || h.m.plugInput != nil {
		t.Fatalf("still showing: mode %v", h.m.mode)
	}

	// Closed from the server (answered elsewhere) takes it down unsent.
	h.server(inputMessage("a", "i2", ""))
	h.server(protocol.Message{Type: protocol.TypeInputClose, ID: "i2"})
	if h.m.mode != modeTab || len(inputAnswers(h)) != 0 {
		t.Fatalf("mode %v", h.m.mode)
	}

	// One for another tab waits; the prefix gets past one showing, and it
	// comes back, text kept, on coming back.
	h.server(inputMessage("b", "i3", ""))
	if h.m.mode != modeTab {
		t.Fatal("shown for another tab")
	}
	h.press("ctrl+b", "2")
	if h.m.mode != modePluginInput || h.m.plugInput.id != "i3" {
		t.Fatalf("mode %v after going to the tab", h.m.mode)
	}
	typeIn(h, "half")
	h.press("ctrl+b", "1")
	if h.m.mode != modeTab || h.m.focused != "a" {
		t.Fatalf("mode %v on %q after the prefix then 1", h.m.mode, h.m.focused)
	}
	h.press("ctrl+b", "2")
	if h.m.mode != modePluginInput || h.m.plugInput.input.Value() != "half" {
		t.Fatalf("mode %v on coming back", h.m.mode)
	}
	h.press("enter")
	if got := inputAnswers(h); len(got) != 1 || got[0].ID != "i3" || got[0].Text != "half" {
		t.Fatalf("answers %+v", got)
	}
}

func TestPluginInputEscCancels(t *testing.T) {
	for _, vim := range []bool{false, true} {
		h := inputHarness(t, vim)
		h.server(inputMessage("a", "i1", "draft"))
		h.press("esc")
		if vim {
			h.press("esc") // the first is normal mode, as in the rename
		}
		got := inputAnswers(h)
		if len(got) != 1 || got[0].ID != "i1" || !got[0].Cancelled || got[0].Text != "" {
			t.Fatalf("vim %v: answers %+v", vim, got)
		}
		if h.m.mode != modeTab {
			t.Fatalf("vim %v: still showing", vim)
		}
	}
}

func TestPluginInputBlankIsCancelled(t *testing.T) {
	h := inputHarness(t, false)
	h.server(inputMessage("a", "i1", ""))
	typeIn(h, "   ")
	h.press("enter")
	got := inputAnswers(h)
	if len(got) != 1 || got[0].ID != "i1" || !got[0].Cancelled || got[0].Text != "" {
		t.Fatalf("answers %+v", got)
	}
}

// lineInfo is a plugin x whose command x.line, on prefix E, asks for a
// line, and x.other, on prefix W, does something else.
var lineInfo = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "x.line", Title: "Add a line to this tab's notes", Plugin: "x", PluginName: "X"},
		{ID: "x.other", Title: "Something else", Plugin: "x", PluginName: "X"}},
	Keys: []protocol.PluginKey{{Key: "prefix E", Command: "x.line"}, {Key: "prefix W", Command: "x.other"}},
}

// commandsRun is every command the window sent since the last take.
func commandsRun(msgs []protocol.Message) []string {
	var out []string
	for _, m := range msgs {
		if m.Type == protocol.TypeCommand {
			out = append(out, m.Name)
		}
	}
	return out
}

// The prefix then the key that opened the box closes it, as the prefix
// then a list's key closes the list: answered cancelled, the command not
// run again, and what was typed gone with it.
func TestPluginInputSameKeyCloses(t *testing.T) {
	h := startTally(t, lineInfo)
	h.focusTab("a")
	h.srv.take()
	msg := inputMessage("a", "i1", "")
	msg.Name = "x.line"
	h.server(msg)
	typeIn(h, "half")
	h.press("ctrl+b", "E")
	if h.m.mode != modeTab || h.m.plugInput != nil || len(h.m.plugInputs) != 0 {
		t.Fatalf("prefix E left mode %v", h.m.mode)
	}
	sent := h.srv.take()
	if run := commandsRun(sent); len(run) != 0 {
		t.Fatalf("prefix E ran %v", run)
	}
	var answers []protocol.Message
	for _, m := range sent {
		if m.Type == protocol.TypeInputAnswer {
			answers = append(answers, m)
		}
	}
	if len(answers) != 1 || answers[0].ID != "i1" || !answers[0].Cancelled || answers[0].Text != "" {
		t.Fatalf("answers %+v", answers)
	}

	// Another command's key leaves it waiting, text kept, and runs.
	msg.ID = "i2"
	h.server(msg)
	typeIn(h, "kept")
	h.press("ctrl+b", "W")
	if run := commandsRun(h.srv.take()); len(run) != 1 || run[0] != "x.other" {
		t.Fatalf("prefix W ran %v", run)
	}
	if h.m.plugInput == nil || h.m.plugInput.input.Value() != "kept" {
		t.Fatalf("the box after another key %+v", h.m.plugInput)
	}
}
