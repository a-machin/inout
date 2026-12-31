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
	for _, want := range []string{"Kiln timer · Egg timer", "Which colour the bell", "go to the session", "dismiss it"} {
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

// The esc that closes the sliders mustn't dismiss a question.
func TestTheBoxWaitsForTheSliders(t *testing.T) {
	h, step := boxHarness(t)
	h.m.openDecides("c")
	step(time.Minute)
	boxNow(h)
	if boxUp(h) {
		t.Fatal("it came up over the sliders")
	}
	h.press("esc")
	step(typingFor + time.Second)
	h.update(nil)
	if !boxUp(h) {
		t.Error("it didn't come once they'd closed")
	}
}

// One no longer wanted goes: another way was chosen elsewhere, or the window was
// taken to the session.
func TestABoxNoLongerWantedGoes(t *testing.T) {
	h, _ := boxHarness(t)
	boxNow(h)
	tabs := stuckTabs()
	tabs[0].WhenStuck, tabs[1].Stuck = settings.StuckNotification, nil
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	if boxUp(h) {
		t.Error("it's for notifications now, and the box is up")
	}
	boxNow(h)
	h.m.goTo("a")
	h.update(nil)
	if boxUp(h) {
		t.Error("the user is on the session, and the box is up")
	}
}

// A long name doesn't turn the way there into advice about the window.
func TestALongBoxStillSaysGo(t *testing.T) {
	h, step := boxHarness(t)
	tabs := stuckTabs()
	tabs[0].WhenStuck, tabs[1].Stuck = settings.StuckBox, nil
	tabs[0].Name = strings.Repeat("Kiln timer ", 9)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	if !boxUp(h) || !strings.Contains(h.plain(), "go to the session") {
		t.Fatalf("it says\n%s", h.plain())
	}
	step(2 * time.Second)
	h.press("g")
	if h.m.Selection().Tab != "a" {
		t.Error("g didn't go")
	}
}

// Two that want one come one after the other, longest stuck first.
func TestTwoBoxes(t *testing.T) {
	h, step := boxHarness(t)
	tabs := stuckTabs()
	tabs[0].WhenStuck, tabs[1].WhenStuck = settings.StuckBox, settings.StuckBox
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	if !boxUp(h) || h.m.confirm.stuckTab != "a" {
		t.Fatal("the first isn't up")
	}
	step(2 * time.Second)
	h.press("x")
	step(typingFor + time.Second)
	h.update(nil)
	if !boxUp(h) || h.m.confirm.stuckTab != "b" {
		t.Fatal("the second isn't up")
	}
}

// Only the keys the box shows answer it. The enter that ends a line typed as it
// came up doesn't, however long the user stopped to think first.
func TestTheBoxTakesOnlyItsOwnKeys(t *testing.T) {
	h, step := boxHarness(t)
	boxNow(h)
	for _, k := range []string{"enter", "n", "y", "space"} {
		step(2 * time.Second)
		h.press(k)
		if !boxUp(h) || h.m.Selection().Tab != "d" {
			t.Fatalf("%s answered it", k)
		}
	}
}

// Seen once is enough: taken to the session some other way, the user gets a card
// when they come away, not the box again.
func TestABoxSeenAtTheSessionIsntShownAgain(t *testing.T) {
	h, step := boxHarness(t)
	boxNow(h)
	h.m.goTo("a")
	h.update(nil)
	h.m.goTo("d")
	step(time.Minute)
	h.update(nil)
	if boxUp(h) || !strings.Contains(cardText(h), "Kiln timer") {
		t.Errorf("the box is back, or there's no card:\n%s", h.plain())
	}
}
