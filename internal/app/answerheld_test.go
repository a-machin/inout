package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// opensItself is the boxes nobody pressed anything for: each with what brings it,
// its keys, and the message that answers it.
var opensItself = map[string]struct {
	msg    protocol.Message
	keys   string
	answer string
}{
	"a question": {protocol.Message{Type: protocol.TypeAsk, ID: "q1", Open: true, Tab: "a", Name: "Archive the project Kitchen timer?",
		Choices: []protocol.Choice{{Key: "y", Label: "archive it"}, {Key: "n", Label: "don't"}}}, "yng", protocol.TypeAsk},
	"a file": {offerMsg("o1"), "veyn", protocol.TypePick},
	"a plugin's pop-up": {protocol.Message{Type: protocol.TypePopup, Tab: "b", ID: "p1", Open: true, Name: "Deploy?", Text: "Go on?",
		Choices: []protocol.Choice{{Key: "y", Label: "yes"}, {Key: "l", Label: "later"}}}, "yl", protocol.TypePopupAnswer},
}

// boxWaits is a window on tab b with that box, which has been up for a minute, and
// what is typed taken as it comes.
func boxWaits(t *testing.T, msg protocol.Message) (*harness, *time.Time) {
	t.Helper()
	h, now := noteHarness(t)
	h.typing = true
	h.server(msg)
	*now = now.Add(time.Minute)
	if !h.m.popupMode() {
		t.Fatal("the box isn't up")
	}
	return h, now
}

func (h *harness) keyWait() { h.t.Helper(); h.update(answerOverMsg{h.m.answering.seq}) }

// A word that starts with one of its keys, typed without looking at a box that has
// been up a while, answers nothing and goes nowhere.
func TestAWordDoesntAnswerABoxByItsFirstLetter(t *testing.T) {
	for what, box := range opensItself {
		for _, k := range strings.Split(box.keys, "") {
			for _, rest := range []string{"it status", "y", "\n"} {
				h, now := boxWaits(t, box.msg)
				at := h.m.here()
				for _, r := range k + rest {
					name := string(r)
					switch r {
					case ' ':
						name = "space"
					case '\n':
						name = "enter"
					}
					h.press(name)
					*now = now.Add(200 * time.Millisecond)
				}
				h.keyWait() // the first key's wait ends
				h.srv.none(t, box.answer)
				h.srv.none(t, protocol.TypeKey)
				if !h.m.popupMode() || h.m.here() != at {
					t.Errorf("%s: %q took it away", what, k+rest)
				}
			}
		}
	}
}

// One key by itself answers, a moment later, and it shows which meanwhile.
func TestAKeyByItselfAnswersABox(t *testing.T) {
	for what, box := range opensItself {
		h, _ := boxWaits(t, box.msg)
		before := h.m.View().Content
		h.press("y")
		h.srv.none(t, box.answer)
		if h.m.View().Content == before {
			t.Errorf("%s: nothing shows that y was taken", what)
		}
		h.keyWait()
		if a := h.srv.last(t, box.answer); a.Choice != "y" && a.Choice != "copy" {
			t.Errorf("%s: y sent %+v", what, a)
		}
		h.keyWait() // one that comes late does nothing
		if h.m.popupMode() {
			t.Errorf("%s: it's still up", what)
		}
	}
}

// After a word a key answers again once the typing has stopped.
func TestABoxTakesAKeyAfterAWord(t *testing.T) {
	for what, box := range opensItself {
		h, now := boxWaits(t, box.msg)
		h.press("y", "e", "s")
		h.press("y") // too soon
		h.keyWait()
		h.srv.none(t, box.answer)
		*now = now.Add(typingPause)
		h.press("y")
		h.keyWait()
		if a := h.srv.last(t, box.answer); a.ID != box.msg.ID {
			t.Errorf("%s: y sent %+v", what, a)
		}
	}
}

// Esc starts no word: it says no at once, also just after a y.
func TestEscTakesBackAnAnswer(t *testing.T) {
	for what, box := range opensItself {
		h, _ := boxWaits(t, box.msg)
		h.press("y", "esc")
		if a := h.srv.last(t, box.answer); a.Choice == "y" || a.Choice == "copy" {
			t.Errorf("%s: it sent %+v", what, a)
		}
		if h.m.popupMode() {
			t.Errorf("%s: it's still up", what)
		}
	}
}

// A box that has gone, or a paste, ends the wait.
func TestAnAnswerIsForTheBoxItWasGivenTo(t *testing.T) {
	for what, box := range opensItself {
		h, _ := boxWaits(t, box.msg)
		h.press("y")
		h.update(tea.PasteMsg{Content: "es, and more"})
		h.keyWait()
		h.srv.none(t, box.answer)
		if !h.m.popupMode() {
			t.Errorf("%s: a paste after y answered it", what)
		}
	}
	h, _ := boxWaits(t, askMsg("q1", true))
	h.press("y")
	seq := h.m.answering.seq
	h.server(askMsg("q1", false))
	h.server(askMsg("q2", true))
	h.update(answerOverMsg{seq})
	h.srv.none(t, protocol.TypeAsk)
}

// A click can't be the start of a word, in the box or on the bottom bar.
func TestAClickAnswersABoxAtOnce(t *testing.T) {
	h, _ := boxWaits(t, offerMsg("o1"))
	h.m.pressHint("y")
	if a := h.srv.last(t, protocol.TypePick); a.Choice != "copy" {
		t.Errorf("it sent %+v", a)
	}
}
