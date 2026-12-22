package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// improving is a window on session a with the improve float up, w×h, and a
// clock the test moves.
func improving(t *testing.T, w, h int) (*harness, *time.Time, string) {
	t.Helper()
	win := sessionWindowSize(t, w, h, "a", sessionTabs())
	now := sessionNow
	win.m.now = func() time.Time { return now }
	win.press("ctrl+b", "W")
	ask := win.srv.last(t, protocol.TypeImprove)
	if ask.Tab != "a" || ask.ID == "" || ask.Improve == nil || ask.Improve.Do != protocol.ImproveStart {
		t.Fatalf("asked %+v", ask)
	}
	return win, &now, ask.ID
}

func (h *harness) improved(id string, i protocol.Improve) {
	h.server(protocol.Message{Type: protocol.TypeImprove, ID: id, Tab: "a", Improve: &i})
}

const (
	roughDraft = "fix the flaky login test pls"
	fullBrief  = "Fix the flaky login test. It passes on its own and fails in a full run. (Question: which login test?)"
)

// ready is improving with the brief there to take.
func ready(t *testing.T, w, h int) (*harness, *time.Time, string) {
	t.Helper()
	win, now, id := improving(t, w, h)
	win.improved(id, protocol.Improve{State: protocol.ImproveDraft, Draft: roughDraft})
	win.improved(id, protocol.Improve{State: protocol.ImproveBrief, Draft: roughDraft, Brief: fullBrief, Strange: []string{"ABC-9"}})
	win.srv.take()
	return win, now, id
}

// sentToTabs fails if anything was typed or pasted into a tab.
func sentToTabs(t *testing.T, h *harness) {
	t.Helper()
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
			t.Fatalf("sent %+v", m)
		}
	}
}

func TestImproveShowsWhereItIs(t *testing.T) {
	h, _, id := improving(t, 200, 50)
	if got := recordText(h); !strings.Contains(got, "Reading your draft…") {
		t.Fatalf("at first:\n%s", got)
	}
	h.improved(id, protocol.Improve{State: protocol.ImproveDraft, Draft: roughDraft})
	if got := recordText(h); !strings.Contains(got, roughDraft) || !strings.Contains(got, "Writing the brief…") {
		t.Fatalf("with the draft:\n%s", got)
	}
	h.improved("improve-0", protocol.Improve{State: protocol.ImproveBrief, Brief: "an older one"})
	h.improved(id, protocol.Improve{State: protocol.ImproveBrief, Draft: roughDraft, Brief: fullBrief, Strange: []string{"ABC-9"}})
	golden(t, h, "improve-float")
	if got := recordText(h); !strings.Contains(got, "1 question to fill in") || !strings.Contains(got, "Not in your draft or this session: ABC-9") || strings.Contains(got, "older") {
		t.Fatalf("with the brief:\n%s", got)
	}
}

func TestImproveSaysNothingChanged(t *testing.T) {
	h, _, id := improving(t, 200, 50)
	h.improved(id, protocol.Improve{State: protocol.ImproveBrief, Draft: "Say hi.", Brief: "Say hi."})
	if got := recordText(h); !strings.Contains(got, "nothing to change") {
		t.Fatalf("an unchanged draft:\n%s", got)
	}
}

func TestImproveNarrow(t *testing.T) {
	h, _, _ := ready(t, 84, 30)
	golden(t, h, "improve-float-narrow")
}

func TestImproveTakesTheBrief(t *testing.T) {
	h, now, id := ready(t, 200, 50)
	h.press("enter") // already on its way as the brief came
	h.srv.none(t, protocol.TypeImprove)
	*now = now.Add(offerArm)
	h.press("enter")
	take := h.srv.last(t, protocol.TypeImprove)
	if take.ID != id || take.Tab != "a" || take.Improve.Do != protocol.ImproveTake || take.Improve.Draft != roughDraft || take.Improve.Brief != fullBrief {
		t.Fatalf("took %+v %+v", take, take.Improve)
	}
	// Until Claude has it nothing gets through, esc included.
	h.press("enter", "x", "esc")
	if h.m.improveUp() == nil {
		t.Fatal("it closed before Claude had the brief")
	}
	sentToTabs(t, h)
	h.improved(id, protocol.Improve{State: protocol.ImproveTaken})
	if h.m.OpenFloatNow() != nil || h.m.Selection().Tab != "a" {
		t.Fatal("not back at the session")
	}
	// A second press of the enter that took it doesn't send it.
	h.press("enter")
	*now = now.Add(sendGuard / 2)
	h.press("enter")
	sentToTabs(t, h)
	h.press("k")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "k" {
		t.Fatalf("typing doesn't reach Claude: %+v", k)
	}
	*now = now.Add(sendGuard)
	h.press("enter")
	h.srv.last(t, protocol.TypeKey)
}

// Nothing but the brief landing closes the float while it's on its way, and
// if something does, A still hears how it ended.
func TestImproveStaysWhileTaking(t *testing.T) {
	h, now, id := ready(t, 200, 50)
	*now = now.Add(offerArm)
	h.press("enter")
	h.srv.take()
	h.update(tea.MouseClickMsg{X: 150, Y: 1, Button: tea.MouseLeft})
	if h.m.improveUp() == nil {
		t.Fatal("a click outside closed it")
	}
	h.m.closeEveryFloat()
	h.improved(id, protocol.Improve{State: protocol.ImproveTaken})
	h.press("enter")
	sentToTabs(t, h)

	h, now, id = ready(t, 200, 50)
	*now = now.Add(offerArm)
	h.press("enter")
	h.m.closeEveryFloat()
	h.improved(id, protocol.Improve{State: protocol.ImproveFailed, Error: "look at its box"})
	if h.m.notice != "Look at its box" {
		t.Fatalf("the bar says %q", h.m.notice)
	}
}

func TestImproveKeepsMine(t *testing.T) {
	for _, step := range []protocol.Improve{{}, {State: protocol.ImproveDraft, Draft: roughDraft}} {
		h, _, id := improving(t, 200, 50)
		if step.State != "" {
			h.improved(id, step)
		}
		h.press("esc")
		if stop := h.srv.last(t, protocol.TypeImprove); stop.ID != id || stop.Improve.Do != protocol.ImproveStop {
			t.Fatalf("not stopped: %+v", stop)
		}
		h.improved(id, protocol.Improve{State: protocol.ImproveBrief, Brief: fullBrief})
		if h.m.OpenFloatNow() != nil {
			t.Fatal("it came back")
		}
	}
	h, _, _ := ready(t, 200, 50)
	h.press("a", "x", "q", "2")
	h.update(tea.PasteMsg{Content: "pasted"})
	h.press("esc")
	sentToTabs(t, h)
	if h.m.OpenFloatNow() != nil {
		t.Fatal("esc didn't close it")
	}
}

func TestImproveThatCannotGoOn(t *testing.T) {
	h, now, id := improving(t, 200, 50)
	h.improved(id, protocol.Improve{State: protocol.ImproveFailed, Error: "there's no draft to improve"})
	if got := recordText(h); !strings.Contains(got, "There's no draft to improve") || strings.Contains(got, "Reading") {
		t.Fatalf("failed:\n%s", got)
	}
	h.press("r")
	again := h.srv.last(t, protocol.TypeImprove)
	if again.ID == id || again.Improve.Do != protocol.ImproveStart {
		t.Fatalf("again: %+v", again)
	}
	h.server(protocol.Message{Type: protocol.TypeError, ID: again.ID, Text: `unknown message type "improve"`})
	if got := recordText(h); !strings.Contains(got, "older than this window") {
		t.Fatalf("an old server:\n%s", got)
	}

	// A brief that couldn't be put in the box is still there.
	h, now, id = ready(t, 200, 50)
	*now = now.Add(offerArm)
	h.press("enter")
	h.improved(id, protocol.Improve{State: protocol.ImproveFailed, Error: "the draft changed"})
	if got := recordText(h); !strings.Contains(got, "The draft changed") || !strings.Contains(got, "It passes on its own") {
		t.Fatalf("not taken:\n%s", got)
	}
	h.srv.take()
	h.press("enter")
	if take := h.srv.last(t, protocol.TypeImprove); take.Improve.Do != protocol.ImproveTake {
		t.Fatalf("enter again: %+v", take)
	}
}

func TestImproveWithTheServerOrSessionGone(t *testing.T) {
	h, _, _ := improving(t, 200, 50)
	h.update(reconnectedMsg{h.srv})
	if got := recordText(h); !strings.Contains(got, improveLost) {
		t.Fatalf("a new server:\n%s", got)
	}
	h, now, _ := ready(t, 200, 50)
	h.server(sessionMsg(append(sessionTabs()[:2:2], sessionTabs()[3:]...)))
	*now = now.Add(time.Minute)
	h.srv.take()
	h.press("enter")
	h.srv.none(t, protocol.TypeImprove)
	if got := recordText(h); !strings.Contains(got, "That session has ended") || !strings.Contains(got, "It passes on its own") {
		t.Fatalf("its session ended:\n%s", got)
	}
}

func TestImproveOnlyForClaude(t *testing.T) {
	h := sessionWindow(t, "z", sessionTabs())
	h.press("ctrl+b", "W")
	h.srv.none(t, protocol.TypeImprove)
	if h.m.OpenFloatNow() != nil || !strings.Contains(h.m.notice, "Only a Claude") {
		t.Fatalf("notice %q", h.m.notice)
	}
}

func TestImproveScrolls(t *testing.T) {
	h, _, id := improving(t, 200, 30)
	h.improved(id, protocol.Improve{State: protocol.ImproveBrief, Draft: "x", Brief: "first\n" + strings.Repeat("line\n", 60) + "last"})
	if got := recordText(h); !strings.Contains(got, "first") || !strings.Contains(got, "more") {
		t.Fatalf("top:\n%s", got)
	}
	for range 80 {
		h.press("down")
	}
	if got := recordText(h); !strings.Contains(got, "last") || strings.Contains(got, "more") {
		t.Fatalf("bottom:\n%s", got)
	}
}

// An agent moving the window doesn't take the brief away from A, and what A
// types once it's taken isn't sent to the session the window went to.
func TestImproveStaysAsTheWindowMoves(t *testing.T) {
	h, now, id := ready(t, 200, 50)
	*now = now.Add(time.Minute)
	land(h, "k")
	if h.m.improveUp() == nil {
		t.Fatal("a goto closed it")
	}
	h.press("enter")
	if take := h.srv.last(t, protocol.TypeImprove); take.Tab != "a" {
		t.Fatalf("took it to %q", take.Tab)
	}
	h.improved(id, protocol.Improve{State: protocol.ImproveTaken})
	h.press("enter", "x")
	sentToTabs(t, h)
	if !strings.Contains(h.m.notice, "Pause to type again") && !strings.Contains(h.m.notice, "character") {
		t.Errorf("the bar says %q", h.m.notice)
	}
}
