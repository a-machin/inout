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
	if len(h.m.readAsks) != 1 {
		t.Fatalf("the terminal was asked %d times as the command was coming", len(h.m.readAsks))
	}
	answer(h)
	h.server(protocol.Message{Type: protocol.TypeTyped, Read: true, ID: ask, Tab: "o", Text: "rm -rf cache/old"})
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
	h.server(protocol.Message{Type: protocol.TypeTypedOver, Tab: "o"})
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
	h.m.termAnswers = false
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

// waited is d going by, with the wait for "o" over if there is one, and the
// terminal answering if it does.
func waited(h *harness, clock *time.Time, d time.Duration, answers bool) {
	*clock = clock.Add(d)
	if c := h.m.toRead["o"]; c != nil && c.waiting {
		h.update(readTick{"o", c.tick})
	}
	if answers && len(h.m.readAsks) > 0 {
		answer(h)
	}
}

// late is the terminal not having answered the last question in time.
func late(h *harness, clock *time.Time) {
	*clock = clock.Add(repeatWithin)
	h.update(readLate{h.m.readAsked})
}

// One answer lost, after the terminal has answered before.
func TestALostAnswerDoesntStopEnterForGood(t *testing.T) {
	h, clock := commandEntered(t)
	waited(h, clock, repeatWithin, true)
	if !keySent(h, "enter") {
		t.Fatal("the first command")
	}
	h.server(protocol.Message{Type: protocol.TypeTyping, ID: "new-9", Tab: "o"})
	h.server(protocol.Message{Type: protocol.TypeTyped, Read: true, ID: "new-9", Tab: "o", Text: "make"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "o", Rows: 1, Full: true, Lines: map[int]string{0: "ready> make"}})
	waited(h, clock, repeatWithin, false)
	late(h, clock)
	for range 4 { // whoever waits as they're told gets there
		if keySent(h, "enter") {
			return
		}
		waited(h, clock, repeatWithin, true)
		late(h, clock)
	}
	t.Errorf("enter never works again: %+v, asked %+v", h.m.toRead["o"], h.m.readAsks)
}

// An answer that comes after all isn't one to a newer question.
func TestALateAnswerDoesntCountForTheNextQuestion(t *testing.T) {
	h, clock := commandEntered(t)
	h.m.termAnswers = true
	waited(h, clock, repeatWithin, false)
	late(h, clock)
	waited(h, clock, repeatWithin, false)
	answer(h) // to the first
	if keySent(h, "enter") {
		t.Error("an enter went on it")
	}
}

// An enter in another tab, with the command read and left.
func TestAnEnterElsewhereDoesntStopTheNext(t *testing.T) {
	h, clock := commandEntered(t)
	waited(h, clock, repeatWithin, true)
	show := func(tab string) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: h.m.allTabs, Project: "p", Projects: h.m.projects, Focused: tab})
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: tab, Focused: tab, Rows: 1, Full: true, Lines: map[int]string{0: "ready> rm -rf cache/old"}})
		if h.m.termID() != tab {
			t.Fatalf("the window is on %q", h.m.termID())
		}
	}
	other := ""
	for _, tab := range h.m.allTabs {
		if tab.ID != "o" {
			other = tab.ID
		}
	}
	show(other)
	h.update(key("enter"))
	*clock = clock.Add(time.Minute)
	show("o")
	waited(h, clock, repeatWithin, true)
	if !keySent(h, "enter") {
		t.Errorf("it says %q", h.m.notice)
	}
}

// ctrl+c can always clear the command, and what's typed after goes as usual.
func TestClearingTheCommand(t *testing.T) {
	h, clock := commandEntered(t)
	if !keySent(h, "ctrl+c") {
		t.Error("ctrl+c did nothing before the command was read")
	}
	waited(h, clock, repeatWithin, true)
	if !keySent(h, "ctrl+c") || !keySent(h, "l") || !keySent(h, "enter") {
		t.Errorf("it says %q", h.m.notice)
	}
}

// ctrl+c in a shell's history search puts the command back, so an enter that
// may be held still does nothing.
func TestCtrlCDoesntEndTheGuard(t *testing.T) {
	h, clock := commandEntered(t)
	waited(h, clock, repeatWithin, true)
	keySent(h, "ctrl+c")
	h.m.enters, h.m.enterAt = h.m.enters+1, h.m.now() // one held from elsewhere
	if keySent(h, "enter") {
		t.Error("it went")
	}
}

// An enter that only adds a line isn't the one that runs it.
func TestALineAddedToTheCommand(t *testing.T) {
	h, clock := commandEntered(t)
	waited(h, clock, repeatWithin, true)
	if !keySent(h, "alt+enter") {
		t.Fatalf("it says %q", h.m.notice)
	}
	if keySent(h, "enter") {
		t.Error("the one after it went at once")
	}
}

// Told that there's none as it goes to the shell, a window still keeps back what
// would come before one on its way.
func TestACommandOnItsWayIsntOver(t *testing.T) {
	h, _ := commandEntered(t)
	h.server(protocol.Message{Type: protocol.TypeTyping, ID: "new-9", Tab: "o"})
	h.server(protocol.Message{Type: protocol.TypeTypedOver, Tab: "o"})
	if keySent(h, "x") {
		t.Error("a key went in before it")
	}
}

// Entered in another window, there's nothing left to read.
func TestACommandEnteredElsewhere(t *testing.T) {
	h, _ := commandEntered(t)
	h.server(protocol.Message{Type: protocol.TypeTypedOver, Tab: "o"})
	if !keySent(h, "l") || !keySent(h, "enter") {
		t.Errorf("it says %q", h.m.notice)
	}
}

// The user was in another program, where enter was held as this window came
// back.
func TestAWindowBehindAnotherHasntReadIt(t *testing.T) {
	h, clock := commandEntered(t)
	waited(h, clock, repeatWithin, true)
	h.update(tea.BlurMsg{})
	*clock = clock.Add(time.Minute)
	h.update(tea.FocusMsg{})
	if keySent(h, "enter") {
		t.Error("one went as the window came back")
	}
	waited(h, clock, repeatWithin, true)
	if !keySent(h, "enter") {
		t.Errorf("it says %q", h.m.notice)
	}

	h, clock = commandEntered(t)
	h.update(tea.BlurMsg{})
	waited(h, clock, time.Minute, true)
	if h.m.toRead["o"].read {
		t.Error("it's taken to be read behind another window")
	}
}

// A shell that's slow to show what was typed: a bare prompt isn't the command.
func TestAnEnterBeforeTheCommandShows(t *testing.T) {
	h, clock := commandEntered(t)
	h.server(protocol.Message{Type: protocol.TypeTyping, ID: "new-9", Tab: "o"})
	h.server(protocol.Message{Type: protocol.TypeTyped, Read: true, ID: "new-9", Tab: "o", Text: "make demo"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "o", Rows: 1, Full: true, Lines: map[int]string{0: "ready> "}})
	waited(h, clock, repeatWithin, true)
	if keySent(h, "enter") {
		t.Fatal("one went to a bare prompt")
	}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "o", Rows: 2, Full: true, Lines: map[int]string{0: "ready> make \x1b[4mde", 1: "mo"}})
	waited(h, clock, repeatWithin, true)
	if !keySent(h, "enter") {
		t.Error("nor once it showed")
	}
}

// A question or a pop-up over the shell hides the command.
func TestACommandUnderAQuestionIsntRead(t *testing.T) {
	h, clock := commandEntered(t)
	h.m.ask("Remove it?", "", "remove", "keep it", func() tea.Cmd { return nil })
	waited(h, clock, repeatWithin, true)
	if c := h.m.toRead["o"]; c.ready {
		t.Error("it counts as read")
	}
	h.press("esc")
	waited(h, clock, repeatWithin, true)
	if !keySent(h, "enter") {
		t.Errorf("after it, it says %q", h.m.notice)
	}
}

// The first command a window has typed: whether the terminal answers is found
// out before it's needed, as one that's stuck then would look like one that
// never does.
func TestTheTerminalIsTriedBeforeTheFirstCommand(t *testing.T) {
	h, clock := commandEntered(t)
	waited(h, clock, repeatWithin, false)
	late(h, clock)
	if keySent(h, "enter") {
		t.Error("an enter went while the terminal was stuck")
	}
}

func TestACommandNotDrawnIsntRead(t *testing.T) {
	h, _ := commandEntered(t)
	if !h.m.inView("o") {
		t.Fatal("it isn't in view to begin with")
	}
	h.m.screens["o"] = &screen{}
	if h.m.inView("o") {
		t.Error("a blank tab, as after a new server, counts as in view")
	}
	h, _ = commandEntered(t)
	h.update(tea.WindowSizeMsg{Width: 90, Height: 40})
	h.m.Focus(BlockList)
	if h.m.shellLayout().Over == 0 {
		t.Fatal("no column slid out")
	}
	if h.m.inView("o") {
		t.Error("one under a column that's slid out counts as in view")
	}
}

// besideTheCommand is a window that asked for nothing, on another tab than "o",
// where the server has a command for the user to read.
func besideTheCommand(t *testing.T) (h *harness, clock *time.Time, show func(tab string)) {
	t.Helper()
	h = commandsWindow(t)
	clock = clocked(h)
	answer(h)
	h.m.termAnswers = true
	show = func(tab string) {
		t.Helper()
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: h.m.allTabs, Project: "p", Projects: h.m.projects, Focused: tab})
		if tab == "o" {
			h.server(protocol.Message{Type: protocol.TypeTyped, Read: true, Tab: tab, Text: "rm -rf cache/old"})
		}
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: tab, Focused: tab, Rows: 1, Full: true, Lines: map[int]string{0: "ready> rm -rf cache/old"}})
		if h.m.termID() != tab {
			t.Fatalf("the window is on %q", h.m.termID())
		}
	}
	for _, tab := range h.m.allTabs {
		if tab.ID != "o" {
			show(tab.ID)
			break
		}
	}
	return h, clock, show
}

// markedEnter presses enter, and reports whether it went, marked as read.
func markedEnter(t *testing.T, h *harness) bool {
	t.Helper()
	h.srv.take()
	h.update(key("enter"))
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey {
			if !m.Read {
				t.Error("it went without its mark")
			}
			return true
		}
	}
	return false
}

// Held in the palette, as it takes a second window to the shell.
func TestAHeldEnterInAnotherWindowDoesntRunACommand(t *testing.T) {
	h, clock, _ := besideTheCommand(t)
	h.press("ctrl+alt+p")
	typeText(h, "open one")
	h.update(key("enter"))
	if h.m.termID() != "o" || h.m.shell.float != nil {
		t.Fatalf("the palette took the window to %q", h.m.termID())
	}
	h.server(protocol.Message{Type: protocol.TypeTyped, Read: true, Tab: "o", Text: "rm -rf cache/old"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "o", Focused: "o", Rows: 1, Full: true, Lines: map[int]string{0: "ready> rm -rf cache/old"}})
	for i := range 40 {
		if *clock = clock.Add(40 * time.Millisecond); markedEnter(t, h) {
			t.Fatalf("repeat %d went to the shell", i)
		}
	}
	if !strings.Contains(h.m.notice, "holding down") {
		t.Errorf("it says %q", h.m.notice)
	}
	waited(h, clock, repeatWithin, true)
	if !markedEnter(t, h) {
		t.Errorf("a new one did nothing: %q", h.m.notice)
	}
}

// Nothing was held, so the first enter there runs it.
func TestACalmEnterInAnotherWindowRunsACommand(t *testing.T) {
	h, clock, show := besideTheCommand(t)
	*clock = clock.Add(time.Minute)
	show("o")
	waited(h, clock, readFor, true)
	if !markedEnter(t, h) {
		t.Errorf("it says %q", h.m.notice)
	}
}

// The server dropped an enter and has restarted, so it can't say what the
// command is. It's on the screen by then.
func TestACommandTheServerCantSayAnyMore(t *testing.T) {
	h, clock, show := besideTheCommand(t)
	show("o")
	delete(h.m.toRead, "o")
	h.server(protocol.Message{Type: protocol.TypeTyped, Read: true, Tab: "o"})
	if markedEnter(t, h) {
		t.Fatal("one went at once")
	}
	waited(h, clock, repeatWithin, true)
	if !markedEnter(t, h) {
		t.Errorf("it says %q", h.m.notice)
	}
}

// Told again, a window doesn't start again.
func TestTellingAWindowTwiceChangesNothing(t *testing.T) {
	h, clock := commandEntered(t)
	waited(h, clock, repeatWithin, true)
	h.server(protocol.Message{Type: protocol.TypeTyped, Read: true, Tab: "o", Text: "rm -rf cache/old"})
	if !markedEnter(t, h) {
		t.Errorf("it says %q", h.m.notice)
	}
}

// The server says when the command has been entered: an enter may have done
// something else in the shell. Until then what's typed is marked, and an enter
// may be held.
func TestAnEnterIsntTakenToHaveRunTheCommand(t *testing.T) {
	h, clock := commandEntered(t)
	waited(h, clock, repeatWithin, true)
	if !markedEnter(t, h) {
		t.Fatalf("it says %q", h.m.notice)
	}
	h.update(key("l"))
	if sent := h.srv.last(t, protocol.TypeKey); !sent.Read {
		t.Error("a letter after it went without its mark")
	}
	if markedEnter(t, h) {
		t.Error("another enter went at once")
	}
	waited(h, clock, repeatWithin, true)
	if !markedEnter(t, h) {
		t.Errorf("a new one did nothing: %q", h.m.notice)
	}
}

// An older server never says, so there the enter that goes ends it.
func TestAnOlderServersCommandEndsWithItsEnter(t *testing.T) {
	h, clock := commandEntered(t)
	h.m.toRead["o"].told = false
	waited(h, clock, repeatWithin, true)
	if !keySent(h, "enter") || !keySent(h, "enter") {
		t.Errorf("it says %q", h.m.notice)
	}
}

// With another window's size, the command can be below what this one draws. A
// key has the server give the shell this window's size, and does no more.
func TestACommandOutOfThisWindowsSightIsntRead(t *testing.T) {
	h, clock := commandEntered(t)
	rows := h.m.sentShown[0].Rows
	if h.m.sentShown[0].Tab != "o" {
		t.Fatalf("it shows %+v", h.m.sentShown)
	}
	screen := func(rows int) {
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "o", Rows: rows, Full: true, Lines: map[int]string{rows - 1: "ready> rm -rf cache/old"}})
	}
	screen(rows + 5)
	waited(h, clock, time.Minute, true)
	h.srv.take()
	h.update(key("enter"))
	if sent := h.srv.last(t, protocol.TypeKey); sent.Read {
		t.Error("an enter went marked as read")
	}
	screen(rows)
	waited(h, clock, repeatWithin, true)
	if !markedEnter(t, h) {
		t.Errorf("at its own size it says %q", h.m.notice)
	}
}

// ctrl+c on its way before the command keeps it from being typed.
func TestCtrlCBeforeTheCommandComes(t *testing.T) {
	h, _ := commandEntered(t)
	h.server(protocol.Message{Type: protocol.TypeTyping, ID: "new-9", Tab: "o"})
	if !keySent(h, "ctrl+c") {
		t.Errorf("it says %q", h.m.notice)
	}
}
