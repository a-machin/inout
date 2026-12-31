package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// askFrom is a question the session in tab asked for.
func askFrom(id, tab string) protocol.Message {
	q := askMsg(id, true)
	q.Tab = tab
	return q
}

// does runs what a call of the window's own gave, as a key's would be.
func (h *harness) does(cmd tea.Cmd) {
	h.t.Helper()
	h.update(nil)
	_ = cmd
}

const goLabel = "g go to the session"

// g goes to the session that asked, by key, by click and from the bottom bar,
// and answers nothing.
func TestGGoesToTheSessionThatAsked(t *testing.T) {
	press := map[string]func(h *harness){
		"key":   func(h *harness) { h.press("g") },
		"click": func(h *harness) { x, y := cellOf(t, h, goLabel); h.clicked(x, y) },
		"bar": func(h *harness) {
			for _, hint := range h.m.confirmHints() {
				if hint.Press == "g" {
					h.does(h.m.runHint(hint))
				}
			}
		},
	}
	for name, by := range press {
		h, now := noteHarness(t)
		h.server(askFrom("q1", "a"))
		if !strings.Contains(h.plain(), goLabel) {
			t.Fatalf("there's no g:\n%s", h.plain())
		}
		*now = now.Add(time.Second)
		by(h)
		if a := h.srv.last(t, protocol.TypeAsk); a.ID != "q1" || a.Choice != protocol.AskAside {
			t.Errorf("%s: sent %+v", name, a)
		}
		if got := h.m.here(); got != "a" {
			t.Errorf("%s: it went to %q", name, got)
		}
		if strings.Contains(h.plain(), "It may type into any tab") {
			t.Errorf("%s: the question covers the session", name)
		}
	}
}

// Once set aside it comes up again at the key the bar names, and on coming back
// to its session, and can then be answered.
func TestAQuestionSetAsideComesUpAgainAtItsSession(t *testing.T) {
	h, now := noteHarness(t)
	h.server(askFrom("q1", "a"))
	*now = now.Add(time.Second)
	h.press("g")
	if !strings.Contains(h.plain(), "answer: Install Tally") {
		t.Fatalf("the bar doesn't say how to answer:\n%s", h.plain())
	}
	h.does(h.m.nextNeedsYou())
	if !strings.Contains(h.plain(), "Install Tally 0.1.0?") {
		t.Fatalf("the key doesn't bring it up:\n%s", h.plain())
	}
	*now = now.Add(time.Second)
	h.press("g")
	h.does(h.m.goTo("b"))
	if strings.Contains(h.plain(), "It may type") {
		t.Fatal("it came up in another session")
	}
	*now = now.Add(time.Minute)
	h.does(h.m.goTo("a"))
	if !strings.Contains(h.plain(), "It may type") {
		t.Fatalf("it didn't come up on going back:\n%s", h.plain())
	}
	*now = now.Add(time.Second)
	h.press("y")
	if a := h.srv.last(t, protocol.TypeAsk); a.ID != "q1" || a.Choice != "y" {
		t.Errorf("y sent %+v", a)
	}
}

// Another question doesn't come up over the session she's reading for one.
func TestAnotherQuestionWaitsWhileASessionIsRead(t *testing.T) {
	h, now := noteHarness(t)
	h.server(askFrom("q1", "a"))
	other := askFrom("q2", "b")
	other.Name = "Remove Tally?"
	h.server(other)
	*now = now.Add(time.Second)
	h.press("g")
	if strings.Contains(h.plain(), "Remove Tally?") {
		t.Fatal("the next question came up over the session")
	}
	h.server(askMsg("q1", false))
	if !strings.Contains(h.plain(), "Remove Tally?") {
		t.Error("it didn't come once the first had gone")
	}
}

// One set aside in another window goes from this one too, and one that has been
// answered or withdrawn is asked no more.
func TestAQuestionSetAsideElsewhere(t *testing.T) {
	h, _ := noteHarness(t)
	h.server(askFrom("q1", "a"))
	aside := askFrom("q1", "a")
	aside.Choice = protocol.AskAside
	h.server(aside)
	if strings.Contains(h.plain(), "It may type") {
		t.Fatal("it's still up here")
	}
	h.server(askMsg("q1", false))
	h.does(h.m.goTo("a"))
	h.does(h.m.nextNeedsYou())
	if strings.Contains(h.plain(), "Install Tally") {
		t.Error("one that has gone is asked")
	}
}

// With its session closed there's nowhere to go, and it says so.
func TestAQuestionWhoseSessionHasClosed(t *testing.T) {
	h, now := noteHarness(t)
	h.server(askFrom("q1", "gone"))
	p := h.plain()
	if strings.Contains(p, goLabel) || !strings.Contains(p, askerGone) {
		t.Fatalf("it shows:\n%s", p)
	}
	*now = now.Add(time.Second)
	h.press("g")
	h.srv.none(t, protocol.TypeAsk)
	// A question from no session has neither.
	*now = now.Add(time.Second)
	h.press("n")
	h.server(askMsg("q2", true))
	if p := h.plain(); strings.Contains(p, goLabel) || strings.Contains(p, askerGone) {
		t.Errorf("one from no session shows:\n%s", p)
	}
}

// The user's own questions about another tab have g too.
func TestGFromAQuestionAboutAnotherTab(t *testing.T) {
	h, now := noteHarness(t)
	tab, _ := h.m.tabInfo("a")
	h.m.askClose(tab, nil)
	if !strings.Contains(h.plain(), goLabel) {
		t.Fatalf("there's no g:\n%s", h.plain())
	}
	*now = now.Add(time.Second)
	h.press("g")
	if h.m.here() != "a" || h.m.confirm != nil {
		t.Errorf("g is at %q with %+v", h.m.here(), h.m.confirm)
	}
	h.m.askClose(tab, nil) // it's on screen now
	if strings.Contains(h.plain(), goLabel) {
		t.Error("it offers to go where it is")
	}
}

// Another question waits only while she starts to read, or it could run out with
// nobody having seen it.
func TestAnotherQuestionDoesntWaitForEver(t *testing.T) {
	h, now := noteHarness(t)
	h.server(askFrom("q1", "a"))
	other := askFrom("q2", "b")
	other.Name = "Remove Tally?"
	h.server(other)
	*now = now.Add(time.Second)
	h.press("g")
	*now = now.Add(asideAlone + time.Second)
	h.update(nil)
	if !strings.Contains(h.plain(), "Remove Tally?") {
		t.Fatal("the other never came up")
	}
	*now = now.Add(time.Second)
	h.press("n")
	if !strings.Contains(h.plain(), "answer: Install Tally") {
		t.Errorf("the first can't be answered now:\n%s", h.plain())
	}
}

// x on another session's row asks with g too.
func TestClosingFromTheListHasG(t *testing.T) {
	h, _ := noteHarness(t)
	h.m.shell.session.AskClose(h.m, "d")
	if h.m.confirm == nil || h.m.confirm.goes != "d" {
		t.Errorf("asked %+v", h.m.confirm)
	}
}

// Two questions of one session: going there for the second leaves both waiting,
// or the first would come straight up over what she went to read.
func TestGoingThereForASecondQuestionLeavesTheFirstWaiting(t *testing.T) {
	h, now := noteHarness(t)
	h.server(askFrom("q1", "a"))
	*now = now.Add(time.Second)
	h.press("g")
	*now = now.Add(asideAlone + time.Second)
	other := askFrom("q2", "a")
	other.Name = "Remove Tally?"
	h.server(other)
	h.m.askAside[0].left = true // as when she has been to another session since
	*now = now.Add(time.Second)
	h.press("g")
	h.update(nil)
	if h.m.confirm != nil {
		t.Fatalf("%q came up over the session", h.m.confirm.title)
	}
	if len(h.m.askAside) != 2 {
		t.Errorf("%d are waiting", len(h.m.askAside))
	}
}

// On the session that asked, g has nowhere to go: it takes the question away so
// the session can be read.
func TestGSaysItReadsTheSessionOnScreen(t *testing.T) {
	h, now := noteHarness(t)
	h.does(h.m.goTo("a"))
	h.server(askFrom("q1", "a"))
	if said := h.plain(); !strings.Contains(said, "g read the session first") || strings.Contains(said, goLabel) {
		t.Fatalf("it says\n%s", said)
	}
	*now = now.Add(time.Second)
	h.press("g")
	if !strings.Contains(h.plain(), "answer: Install Tally") {
		t.Errorf("g didn't set it aside:\n%s", h.plain())
	}
}
