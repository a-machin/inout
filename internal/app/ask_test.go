package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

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
