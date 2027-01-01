package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

func askMsg(id string, open bool) protocol.Message {
	return protocol.Message{Type: protocol.TypeAsk, ID: id, Open: open, Name: "Install Tally 0.1.0?",
		Text:    "It may type into any tab.\n\nAsked by \x1b[31mGarden, tab 3",
		Choices: []protocol.Choice{{Key: "y", Label: "install it"}, {Key: "n", Label: "don't"}}}
}

func TestAskShowsAndIsAnswered(t *testing.T) {
	for key, want := range map[string]string{"y": "y", "n": "n", "esc": "n"} {
		h, now := noteHarness(t)
		h.server(askMsg("q1", true))
		h.server(askMsg("q1", true)) // sent twice, shown once
		p := h.plain()
		for _, w := range []string{"Install Tally 0.1.0?", "It may type into any tab.", "Asked by Garden, tab 3", "y install it", "n / esc don't"} {
			if !strings.Contains(p, w) {
				t.Fatalf("the question has no %q:\n%s", w, p)
			}
		}
		h.press("y")
		h.srv.none(t, protocol.TypeAsk) // too soon to be an answer
		*now = now.Add(time.Second)
		h.press(key)
		if a := h.srv.last(t, protocol.TypeAsk); a.ID != "q1" || a.Choice != want {
			t.Errorf("%s sent %+v", key, a)
		}
		if strings.Contains(h.plain(), "Install Tally") {
			t.Errorf("it's still up after %s", key)
		}
	}
}

// Nothing but an answer takes it away: not a click beside it, nor a paste.
func TestAskStaysUntilAnswered(t *testing.T) {
	h, now := noteHarness(t)
	h.server(askMsg("q1", true))
	*now = now.Add(time.Second)
	h.clicked(1, 1)
	h.m.Update(tea.PasteMsg{Content: "y"})
	h.srv.none(t, protocol.TypeAsk)
	if !strings.Contains(h.plain(), "Install Tally") {
		t.Fatal("it has gone")
	}
	h.server(askMsg("q1", false))
	if strings.Contains(h.plain(), "Install Tally") {
		t.Error("it's still up once its command has gone")
	}
}

// One that comes while something else is up waits for that to go.
func TestAskWaitsItsTurn(t *testing.T) {
	h, now := noteHarness(t)
	h.server(offerMsg("o1"))
	h.server(askMsg("q1", true))
	if strings.Contains(h.plain(), "Install Tally") {
		t.Fatal("it took the offer's place")
	}
	*now = now.Add(time.Second)
	h.press("n")
	if !strings.Contains(h.plain(), "Install Tally") {
		t.Error("it didn't show after the offer")
	}
}

// It can't be agreed to while part of what it says is out of sight.
func TestAskHasToBeSeenWhole(t *testing.T) {
	h, now := noteHarness(t)
	q := askMsg("q1", true)
	q.Text = strings.Repeat("It may do another thing.\n", 80)
	h.server(q)
	*now = now.Add(time.Second)
	if !strings.Contains(h.plain(), typingTooBig) {
		t.Fatalf("it doesn't say so:\n%s", h.plain())
	}
	if hints := h.m.confirmHints(); len(hints) != 1 || hints[0].Press != "n" {
		t.Errorf("the bottom bar offers %+v", hints)
	}
	h.press("y")
	h.srv.none(t, protocol.TypeAsk)
	h.press("n")
	if a := h.srv.last(t, protocol.TypeAsk); a.Choice != "n" {
		t.Errorf("n sent %+v", a)
	}
	// One long line is shown to its end.
	q = askMsg("q2", true)
	q.Text = "Its build runs: " + strings.Repeat("echo ok; ", 30) + "the-end"
	h.server(q)
	if !strings.Contains(h.plain(), "the-end") {
		t.Errorf("the end of a long line is left out:\n%s", h.plain())
	}
	*now = now.Add(time.Second)
	h.press("n")
	q = askMsg("q3", true)
	q.Name = "Install " + strings.Repeat("a long name ", 40) + "?"
	h.server(q)
	if !strings.Contains(h.plain(), typingTooBig) {
		t.Errorf("a title that's cut can be agreed to:\n%s", h.plain())
	}
}

// One that comes as the user types shows once they stop, with nothing else
// happening in the window.
func TestAskIsWokenForWhenTypingStops(t *testing.T) {
	h, now := noteHarness(t)
	h.press("x")
	if !h.m.midSentence() {
		t.Fatal("the x isn't typing")
	}
	h.m.typingTicking = false
	h.server(askMsg("q1", true))
	if strings.Contains(h.plain(), "Install Tally") {
		t.Fatal("it came as the user typed")
	}
	if !h.m.typingTicking {
		t.Fatal("nothing wakes the window for it")
	}
	*now = now.Add(time.Minute)
	h.update(typingOverMsg{})
	if !strings.Contains(h.plain(), "Install Tally") {
		t.Error("it didn't come once they'd stopped")
	}
}

// What a question leaves out shows with v, only there, and goes with v again.
func TestAskShowsWhatItLeavesOutWithV(t *testing.T) {
	h, now := noteHarness(t)
	q := askMsg("q1", true)
	q.Text, q.Whole = "It would be: not shown · v shows it", "It would be: made-up-word · v hides it"
	h.server(q)
	*now = now.Add(time.Second)
	if p := h.plain(); strings.Contains(p, "made-up-word") || !strings.Contains(p, "v shows it") {
		t.Fatalf("it starts as\n%s", p)
	}
	h.press("v")
	if p := h.plain(); !strings.Contains(p, "made-up-word") || strings.Contains(p, "v shows it") {
		t.Errorf("after v\n%s", p)
	}
	h.press("v")
	if strings.Contains(h.plain(), "made-up-word") {
		t.Error("v again doesn't hide it")
	}
	h.srv.none(t, protocol.TypeAsk) // it's no answer
	h.press("v")
	h.press("y")
	if a := h.srv.last(t, protocol.TypeAsk); a.Choice != "y" || a.Text+a.Whole != "" {
		t.Errorf("sent %+v", a)
	}
	// Nor in the next one, which has nothing left out.
	h.server(askMsg("q2", true))
	*now = now.Add(time.Second)
	h.press("v")
	if p := h.plain(); strings.Contains(p, "made-up-word") || !strings.Contains(p, "It may type into any tab.") {
		t.Errorf("the next one is\n%s", p)
	}
}

// A word with a y or an n in it, typed as an agent's question opens, never
// answers it, however slowly, nor does one that's pasted.
func TestAWordTypedAsAnAsksOpensDoesntAnswerIt(t *testing.T) {
	for _, gap := range []time.Duration{0, 80 * time.Millisecond, 600 * time.Millisecond, 999 * time.Millisecond} {
		for _, word := range []string{"yesterday", "any", "no way"} {
			h, now := noteHarness(t)
			h.server(askMsg("q1", true))
			for _, r := range word {
				*now = now.Add(gap)
				h.press(string(r))
			}
			h.srv.none(t, protocol.TypeAsk)
			h.srv.none(t, protocol.TypeKey)
			if !strings.Contains(h.plain(), "Install Tally") {
				t.Fatalf("%q every %v took it away", word, gap)
			}
			*now = now.Add(typingPause)
			h.press("y")
			if a := h.srv.last(t, protocol.TypeAsk); a.Choice != "y" {
				t.Errorf("%q every %v, then y sent %+v", word, gap, a)
			}
		}
	}
	h, now := noteHarness(t)
	h.server(askMsg("q1", true))
	*now = now.Add(typingPause)
	for range 2 {
		h.update(tea.PasteMsg{Content: "yesterday\ny"})
	}
	h.press("y") // too soon after the paste
	h.srv.none(t, protocol.TypeAsk)
	h.srv.none(t, protocol.TypePaste)
	*now = now.Add(typingPause)
	h.press("esc")
	if a := h.srv.last(t, protocol.TypeAsk); a.Choice != "n" {
		t.Errorf("esc sent %+v", a)
	}
}

// Nor does a word begun once it would take a key, unless it starts with one.
func TestAWordTypedAtAnAskDoesntAnswerIt(t *testing.T) {
	h, now := noteHarness(t)
	h.server(askMsg("q1", true))
	*now = now.Add(time.Minute)
	for _, k := range []string{"e", "v", "e", "r", "y"} {
		h.press(k)
	}
	h.srv.none(t, protocol.TypeAsk)
}

// It says it's waiting, and nothing moves when that goes, which it does by
// itself. The window's own questions keep their short wait and say nothing.
func TestAnAskSaysItsWaiting(t *testing.T) {
	h, now := noteHarness(t)
	h.server(askMsg("q1", true))
	before := h.plain()
	if !strings.Contains(before, pauseToAnswer) || !h.m.pauseTicking {
		t.Fatalf("it doesn't say so, or nothing wakes the window:\n%s", before)
	}
	*now = now.Add(typingPause)
	h.update(pauseOverMsg{})
	after := h.plain()
	if after != strings.Replace(before, pauseToAnswer, strings.Repeat(" ", len(pauseToAnswer)), 1) {
		t.Errorf("more than the words went:\n%s\n%s", before, after)
	}
	h.press("e")
	if !strings.Contains(h.plain(), pauseToAnswer) || !h.m.pauseTicking {
		t.Error("a key doesn't start the wait again")
	}
	own, now := noteHarness(t)
	own.m.ask("Quit?", "Your tabs keep running.", "quit", "stay", func() tea.Cmd { return nil })
	if strings.Contains(own.plain(), pauseToAnswer) {
		t.Error("the window's own question says it")
	}
	*now = now.Add(offerArm)
	own.press("y")
	if own.m.mode == modeConfirm {
		t.Error("the window's own question waits longer")
	}
}

// A click on an answer, in the box or the bottom bar, can't be typing.
func TestAClickAnswersAnAskAtOnce(t *testing.T) {
	for where, label := range map[string]string{"the box": "y install it", "the bar": "n/esc don't"} {
		h, _ := noteHarness(t)
		h.server(askMsg("q1", true))
		h.press("y") // and right after a key
		x, y := -1, -1
		for i, row := range strings.Split(h.plain(), "\n") {
			if at := strings.Index(row, label); at >= 0 {
				x, y = ansi.StringWidth(row[:at]), i
				break // the bar says it too, lower down
			}
		}
		if x < 0 {
			t.Fatalf("%s has no %q:\n%s", where, label, h.plain())
		}
		h.clicked(x, y)
		if a := h.srv.last(t, protocol.TypeAsk); a.Choice != label[:1] {
			t.Errorf("a click in %s sent %+v", where, a)
		}
	}
}

// The second press of a double-click that it opened in the middle of isn't.
func TestADoubleClickAsAnAskOpensDoesntAnswerIt(t *testing.T) {
	h, now := noteHarness(t)
	h.server(askMsg("q1", true))
	x, y := -1, -1
	for i, row := range strings.Split(h.plain(), "\n") {
		if at := strings.Index(row, "y install it"); at >= 0 {
			x, y = ansi.StringWidth(row[:at]), i
			break
		}
	}
	h.server(askMsg("q1", false))
	*now = now.Add(time.Minute)
	h.clicked(x, y)
	h.server(askMsg("q2", true))
	*now = now.Add(200 * time.Millisecond)
	h.clickedAgain(x+pressSlip+2, y) // the hand slips along the answer
	*now = now.Add(200 * time.Millisecond)
	h.clickedAgain(x+pressSlip+2, y) // a third, as on a line in a terminal
	h.srv.none(t, protocol.TypeAsk)
	*now = now.Add(doubleClick)
	h.clicked(x, y)
	if a := h.srv.last(t, protocol.TypeAsk); a.ID != "q2" || a.Choice != "y" {
		t.Errorf("a click after it sent %+v", a)
	}
}

// Its answers look faded until a key can give one, and nothing else changes.
func TestAnAsksAnswersAreFadedUntilTheyWork(t *testing.T) {
	h, now := noteHarness(t)
	h.server(askMsg("q1", true))
	row := func() string {
		t.Helper()
		lines := strings.Split(h.m.confirmBox(), "\n")
		return lines[len(lines)-2]
	}
	waiting := row()
	*now = now.Add(typingPause)
	ready := row()
	if ansi.Strip(waiting) != ansi.Strip(ready) {
		t.Fatalf("the words changed: %q, %q", ansi.Strip(waiting), ansi.Strip(ready))
	}
	if waiting == ready {
		t.Error("the answers look the same before they work")
	}
	h.press("e")
	if row() != waiting {
		t.Error("a key that starts the wait again doesn't fade them")
	}
}

// A question with a word of its own for what v shows has it on that key, and v
// back from there.
func TestAskNamesWhatVShows(t *testing.T) {
	h, now := noteHarness(t)
	q := askMsg("q1", true)
	q.Name, q.Text, q.Whole = "InOut v0.2.0 is out. Install it?", "You have v0.1.0.", "Faster.\n\nAll of it is at https://till.example/v0.2.0"
	q.Choices = []protocol.Choice{{Key: "y", Label: "install it"}, {Key: "n", Label: "not now"}, {Key: "v", Label: "what's new"}}
	h.server(q)
	*now = now.Add(time.Second)
	if got := h.plain(); !strings.Contains(got, "v what's new") || strings.Contains(got, "Faster.") {
		t.Errorf("asked:\n%s", got)
	}
	h.press("v")
	if got := h.plain(); !strings.Contains(got, "Faster.") || !strings.Contains(got, "v back") {
		t.Errorf("after v:\n%s", got)
	}
}
