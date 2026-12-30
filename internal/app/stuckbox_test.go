package app

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// boxHarness is cardHarness with only the kiln timer stuck, which wants a box.
// step moves the clock.
func boxHarness(t *testing.T) (h *harness, step func(time.Duration)) {
	t.Helper()
	h = cardHarness(t, 80, 24, stuckTabs()[2:])
	step = h.clock()
	return h, step
}

func boxNow(h *harness) {
	tabs := stuckTabs()
	tabs[0].WhenStuck, tabs[1].Stuck = settings.StuckBox, nil
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
}

func boxUp(h *harness) bool { return h.m.mode == modeConfirm && h.m.confirm.stuck != "" }

func TestTheBoxAsksTheUserToGo(t *testing.T) {
	h, step := boxHarness(t)
	boxNow(h)
	if !boxUp(h) {
		t.Fatalf("no box:\n%s", h.plain())
	}
	for _, want := range []string{"Kiln timer · Egg timer", "Which colour the bell should be", "go to the session", "dismiss it"} {
		if !strings.Contains(h.plain(), want) {
			t.Errorf("there's no %q in\n%s", want, h.plain())
		}
	}
	h.press("g") // part of a word, for all anyone knows
	if !boxUp(h) || h.m.Selection().Tab != "d" {
		t.Fatal("it took a key straight away")
	}
	step(2 * time.Second)
	h.press("g")
	if boxUp(h) || h.m.Selection().Tab != "a" {
		t.Fatalf("g went to %q", h.m.Selection().Tab)
	}
	h.m.goTo("d")
	h.update(nil)
	if boxUp(h) || !strings.Contains(cardText(h), "Kiln timer") {
		t.Errorf("come away with nothing answered, there's no card:\n%s", h.plain())
	}
}

// While the user types there's a card, and the box once they've stopped.
func TestTheBoxWaitsForTyping(t *testing.T) {
	h, step := boxHarness(t)
	h.m.Focus(BlockTerminal)
	h.press("h", "e")
	boxNow(h)
	if boxUp(h) || !strings.Contains(cardText(h), "Kiln timer") {
		t.Fatalf("mid word there's a box, or no card:\n%s", h.plain())
	}
	step(typingFor + time.Second)
	h.update(nil)
	if !boxUp(h) {
		t.Fatal("and none once they've stopped")
	}
}

func TestDismissingTheBox(t *testing.T) {
	h, step := boxHarness(t)
	boxNow(h)
	step(2 * time.Second)
	h.press("x")
	if m := h.srv.last(t, protocol.TypeStuckDismiss); m.Tab != "a" || m.Name != "one" {
		t.Fatalf("x sent %+v", m)
	}
	h.update(nil)
	if boxUp(h) {
		t.Error("it came straight back")
	}
}

// Answered elsewhere, it goes, and a question of InOut's own comes first.
func TestTheBoxGoesWhenItIsSettled(t *testing.T) {
	h, _ := boxHarness(t)
	h.server(protocol.Message{Type: protocol.TypeAsk, ID: "q", Open: true, Name: "Install it?", Choices: []protocol.Choice{{Key: "y", Label: "yes"}, {Key: "n", Label: "no"}}})
	boxNow(h)
	if boxUp(h) {
		t.Fatal("it took InOut's question's place")
	}
	h.server(protocol.Message{Type: protocol.TypeAsk, ID: "q"})
	if !boxUp(h) {
		t.Fatal("it didn't come after the question")
	}
	tabs := stuckTabs()
	tabs[0].Stuck, tabs[1].Stuck = nil, nil
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	if boxUp(h) {
		t.Error("settled, and it's still up")
	}
}
