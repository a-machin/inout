package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/protocol"
)

// commandEntered is a window whose form has just been entered, with the shell
// open and a command about to be typed in it.
func commandEntered(t *testing.T) (h *harness, clock *time.Time) {
	t.Helper()
	h = commandsWindow(t)
	clock = clocked(h)
	h.press("ctrl+alt+p")
	typeText(h, "cache")
	h.press("enter")
	h.plain()
	typeText(h, "old")
	h.srv.take()
	h.press("enter")
	ask := h.m.savedAsk
	h.server(protocol.Message{Type: protocol.TypeNew, ID: ask, Tab: "o"})
	h.server(protocol.Message{Type: protocol.TypeTyping, ID: ask, Tab: "o"})
	if keySent(h, "x") {
		t.Error("a key went in before the command")
	}
	h.server(protocol.Message{Type: protocol.TypeTyped, ID: ask, Tab: "o"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "o", Rows: 1, Full: true, Lines: map[int]string{0: "ready> rm -rf cache/old"}})
	return h, clock
}

// keySent presses a key, and reports whether it went to the shell. It isn't
// harness.press, which has time go by before each key.
func keySent(h *harness, name string) bool {
	h.srv.take()
	h.update(key(name))
	return slices.ContainsFunc(h.srv.take(), func(m protocol.Message) bool { return m.Type == protocol.TypeKey })
}

// tickCame is the wait for "o" being over, and reports whether the terminal was
// asked. Its answer is for the test to give.
func tickCame(h *harness) bool {
	was := len(h.m.readAsks)
	h.update(readTick{"o", h.m.toRead["o"].tick})
	return len(h.m.readAsks) > was
}

func answer(h *harness) { h.update(uv.PrimaryDeviceAttributesEvent{62}) }

// The form's enter, held on a computer that's slow to repeat it.
func TestAHeldEnterNeverRunsACommand(t *testing.T) {
	h, clock := commandEntered(t)
	*clock = clock.Add(readFor)
	if tickCame(h) {
		t.Error("the terminal was asked while the enter may still be held")
	}
	for i, after := range []time.Duration{1300 * time.Millisecond, 90 * time.Millisecond, 1800 * time.Millisecond} {
		if *clock = clock.Add(after); keySent(h, "enter") {
			t.Fatalf("repeat %d went to the shell", i)
		}
	}
	if !strings.Contains(h.m.notice, "holding down") {
		t.Errorf("it says %q", h.m.notice)
	}
	*clock = clock.Add(repeatWithin)
	if !tickCame(h) {
		t.Fatal("the terminal wasn't asked")
	}
	answer(h)
	if !keySent(h, "enter") {
		t.Fatal("a new enter did nothing")
	}
	if !keySent(h, "enter") {
		t.Error("the shell isn't an ordinary one after it")
	}
}

// The window was stuck, with the enter held or pressed again meanwhile. Those
// come long after the last by the clock, but before the terminal's answer.
func TestAnEnterFromWhileTheWindowWasStuck(t *testing.T) {
	h, clock := commandEntered(t)
	*clock = clock.Add(time.Hour)
	if keySent(h, "enter") {
		t.Fatal("one went before the terminal was asked")
	}
	*clock = clock.Add(repeatWithin)
	if !tickCame(h) {
		t.Fatal("the terminal wasn't asked")
	}
	*clock = clock.Add(time.Hour)
	if keySent(h, "enter") {
		t.Fatal("one went before the terminal's answer")
	}
	answer(h)
	if keySent(h, "enter") {
		t.Fatal("one went on an answer from before the last enter")
	}
	*clock = clock.Add(repeatWithin)
	tickCame(h)
	answer(h)
	if !keySent(h, "enter") {
		t.Error("a new one did nothing")
	}
}

// Editing the command first is fine, and takes no wait after.
func TestOtherKeysOnceACommandIsRead(t *testing.T) {
	h, clock := commandEntered(t)
	if keySent(h, "x") {
		t.Fatal("a letter went in as it was typed")
	}
	*clock = clock.Add(repeatWithin)
	tickCame(h)
	answer(h)
	h.srv.take()
	h.update(tea.PasteMsg{Content: "new"})
	if sent := h.srv.take(); len(sent) != 1 || sent[0].Type != protocol.TypePaste {
		t.Errorf("a paste sent %+v", sent)
	}
	if !keySent(h, "x") || !keySent(h, "enter") {
		t.Error("the keys after it did nothing")
	}
}

// Nothing is kept back for good: not by a terminal that never answers, nor in a
// tab the user had left, nor by a server that went before it said more.
func TestKeysArentKeptBackForGood(t *testing.T) {
	h, clock := commandEntered(t)
	*clock = clock.Add(repeatWithin)
	tickCame(h)
	h.update(readLate{h.m.readAsked})
	if !keySent(h, "enter") {
		t.Error("with a terminal that doesn't answer")
	}

	h, clock = commandEntered(t)
	h.press("ctrl+alt+p")
	*clock = clock.Add(repeatWithin)
	if tickCame(h) {
		t.Error("the terminal was asked with the command covered")
	}
	h.press("esc", "esc")
	if keySent(h, "enter") {
		t.Error("an enter went as it was uncovered")
	}
	*clock = clock.Add(repeatWithin)
	tickCame(h)
	answer(h)
	if !keySent(h, "enter") {
		t.Error("after it was covered")
	}

	h, clock = commandEntered(t)
	h.server(protocol.Message{Type: protocol.TypeTyping, ID: "new-9", Tab: "o"})
	h.update(reconnectedMsg{srv: h.srv})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: h.m.allTabs, Project: "p", Projects: h.m.projects, Focused: "o"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "o", Focused: "o", Rows: 1, Full: true, Lines: map[int]string{0: "ready> make"}})
	if keySent(h, "enter") {
		t.Error("an enter went with the command perhaps typed")
	}
	*clock = clock.Add(repeatWithin)
	tickCame(h)
	answer(h)
	if !keySent(h, "enter") {
		t.Error("after a new server")
	}
	h.server(protocol.Message{Type: protocol.TypeTyping, ID: "new-9", Tab: "o"})
	h.server(protocol.Message{Type: protocol.TypeInfo, ID: "new-9", Tab: "o", Text: "This wasn't typed"})
	if !keySent(h, "enter") {
		t.Error("with nothing typed")
	}
}

func TestAHeldEnterDoesntUseAnAgentsCommand(t *testing.T) {
	h := commandsWindow(t)
	clock := clocked(h)
	h.press("ctrl+alt+p")
	typeText(h, "feed")
	h.press("enter")
	h.plain()
	h.srv.take()
	for range 3 {
		*clock = clock.Add(1800 * time.Millisecond)
		if h.update(key("enter")); h.m.shell.float == nil || len(h.srv.take()) != 0 {
			t.Fatal("a held enter had it typed")
		}
	}
	*clock = clock.Add(repeatWithin)
	if h.update(key("enter")); h.m.shell.float != nil {
		t.Error("a new enter didn't")
	}
}

func TestARestartWhileSavingLetsGo(t *testing.T) {
	h := commandsWindow(t)
	h.showRows("o", "  npm test -- src/login", "")
	h.press("ctrl+b", "h")
	h.press("+")
	h.copyKeys("a")
	h.plain()
	typeText(h, "Test one part")
	h.press("enter")
	f, ok := h.m.shell.float.(*saveForm)
	if !ok || f.asked == "" {
		t.Fatal("it isn't saving")
	}
	h.update(reconnectedMsg{srv: h.srv})
	if f.asked != "" || !strings.Contains(h.plain(), "InOut restarted") {
		t.Errorf("the form:\n%s", h.plain())
	}
}

func TestARestartKeepsWhatWasFilledIn(t *testing.T) {
	h := commandsWindow(t)
	h.press("ctrl+alt+p")
	typeText(h, "cache")
	h.press("enter")
	h.plain()
	typeText(h, "old")
	h.press("enter")
	h.update(reconnectedMsg{srv: h.srv})
	h.press("ctrl+alt+p")
	typeText(h, "cache")
	h.press("enter")
	if out := h.plain(); !strings.Contains(out, "rm -rf cache/old") {
		t.Errorf("the form:\n%s", out)
	}
}
