package app

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/layout"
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

// With nothing else happening in the window, something still brings it.
func TestTheBoxIsWokenForWhenTypingStops(t *testing.T) {
	h, step := boxHarness(t)
	h.m.Focus(BlockTerminal)
	h.press("h", "e")
	h.m.typingTicking = false
	boxNow(h)
	if boxUp(h) || !h.m.typingTicking {
		t.Fatalf("a box %v, and on its way to wake the window %v", boxUp(h), h.m.typingTicking)
	}
	step(typingFor + time.Second)
	h.update(typingOverMsg{})
	if !boxUp(h) {
		t.Error("it didn't come")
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

// Nor the one that closes a tour or a session's loose ends.
func TestTheBoxWaitsForATour(t *testing.T) {
	for name, f := range map[string]Float{"tour": &tourFloat{tab: "c", stops: tourViews()}, "loose ends": &looseFloat{tab: "c"}} {
		h, step := boxHarness(t)
		h.m.OpenFloat(f)
		step(time.Minute)
		boxNow(h)
		if boxUp(h) {
			t.Fatalf("it came up over the %s", name)
		}
		h.m.CloseFloat()
		step(typingFor + time.Second)
		h.update(nil)
		if !boxUp(h) {
			t.Errorf("it didn't come once the %s had closed", name)
		}
	}
}

// Esc is a session's or a shell's own, and closes the rest.
func TestWhichFloatsEscCloses(t *testing.T) {
	h, _ := boxHarness(t)
	for _, c := range []struct {
		name string
		f    Float
		want bool
	}{
		{"the notes", &scopeFloat{scope: ProjectFloat, project: "p1", on: protocol.TypeNotes, tab: "x"}, true},
		{"the forum", &scopeFloat{scope: ProjectFloat, project: "p1", on: protocol.TypeForum, tab: "x"}, true},
		{"the board", &scopeFloat{scope: ProjectFloat, project: "p1", on: protocol.TypeBoard, tab: "x"}, true},
		{"Settings", &scopeFloat{scope: GlobalFloat, on: settingsTab}, true},
		{"a main agent", &scopeFloat{scope: ProjectFloat, project: "p1", on: "harness", tab: "x"}, false},
		{"one still starting", &scopeFloat{scope: GlobalFloat, on: "harness", ask: "h1"}, true},
		{"a plugin's space", &spaceFloat{}, true},
		{"no float", nil, false},
	} {
		h.m.shell.float = c.f
		if got := h.m.escCloses(); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// Only the session the keys are in is being answered, not one seen beside it.
func TestAStuckSessionInAnotherPaneDoesntHoldTheBox(t *testing.T) {
	tabs := stuckTabs()
	tabs[0].Stuck, tabs[1].Stuck = nil, nil
	h := cardHarness(t, 200, 50, tabs)
	h.clock()
	if why := h.m.SplitBeside("c", "d", layout.SideRight); why != "" {
		t.Fatal(why)
	}
	tabs = stuckTabs()
	tabs[0].WhenStuck, tabs[1].Stuck = settings.StuckBox, nil
	tabs[2].Stuck = &protocol.Stuck{ID: "three", At: 50, Flag: "Plug in the kiln"}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	if !boxUp(h) || h.m.confirm.stuckTab != "a" {
		t.Errorf("no box about a:\n%s", h.plain())
	}
}

// Nor the one that closes a page.
func TestTheBoxWaitsForAPageToClose(t *testing.T) {
	for _, page := range []string{"y", "w"} {
		h, step := boxHarness(t)
		h.press("ctrl+b", page)
		step(time.Minute)
		boxNow(h)
		if boxUp(h) {
			t.Fatalf("it came up over ctrl+b %s", page)
		}
		h.press("esc")
		step(typingFor + time.Second)
		h.update(nil)
		if !boxUp(h) {
			t.Errorf("it didn't come once ctrl+b %s had closed", page)
		}
	}
}

// Gone to answer one, the user isn't stopped by the next till they've left it.
func TestTheNextBoxWaitsForTheAnswer(t *testing.T) {
	h, step := boxHarness(t)
	tabs := stuckTabs()
	tabs[0].WhenStuck, tabs[1].WhenStuck = settings.StuckBox, settings.StuckBox
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	step(2 * time.Second)
	h.press("g")
	step(typingFor + time.Second)
	h.update(nil)
	if h.m.Selection().Tab != "a" || boxUp(h) || !strings.Contains(cardText(h), "Glaze list") {
		t.Fatalf("on a, there's a box about b or no card:\n%s", h.plain())
	}
	h.m.goTo("d")
	h.update(nil)
	if !boxUp(h) || h.m.confirm.stuckTab != "b" {
		t.Fatal("away from a, there's no box about b")
	}
	h.m.goTo("a") // by an agent's goto, as the box has the keys
	h.update(nil)
	if boxUp(h) {
		t.Error("back on a, the box about b is over it")
	}
	h.m.goTo("d")
	h.update(nil)
	if !boxUp(h) {
		t.Error("and it hasn't come back since")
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

// Nor is it answered by the start of a word.
func TestAWordDoesntAnswerTheBox(t *testing.T) {
	for _, word := range [][]string{{"g", "i", "t"}, {"x", "a"}} {
		h, step := boxHarness(t)
		boxNow(h)
		step(time.Minute)
		h.typing = true
		h.press(word...)
		h.update(answerOverMsg{h.m.answering.seq})
		if !boxUp(h) || h.m.Selection().Tab != "d" {
			t.Errorf("%v answered it", word)
		}
		h.srv.none(t, protocol.TypeStuckDismiss)
	}
}

// Once the user has been to the session in another window it's a card in this one.
func TestTheBoxGoesOnceSeenInAnotherWindow(t *testing.T) {
	h, _ := boxHarness(t)
	boxNow(h)
	tabs := stuckTabs()
	tabs[0].WhenStuck, tabs[1].Stuck = settings.StuckBox, nil
	flag := protocol.Stuck{ID: "flag 1", Flag: "Which colour?"}
	tabs[0].Look, tabs[0].Stuck = flag.Flag, &flag
	for range 2 { // the one up goes, then the flag's comes
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	}
	if !boxUp(h) {
		t.Fatal("no box for the flag")
	}
	tabs = append([]protocol.TabInfo(nil), tabs...)
	tabs[0].LookSeen = true
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	if boxUp(h) || cardText(h) == "" {
		t.Errorf("seen elsewhere, it's still a box here:\n%s", h.plain())
	}
}

// A question a command waits on has a time limit, so it goes first.
func TestTheBoxGivesWayToAQuestion(t *testing.T) {
	h, step := boxHarness(t)
	boxNow(h)
	h.server(askMsg("q1", true))
	if boxUp(h) || h.m.mode != modeConfirm || h.m.confirm.asked != "q1" {
		t.Fatalf("the question isn't up:\n%s", h.plain())
	}
	step(2 * time.Second)
	h.press("n")
	if !boxUp(h) {
		t.Errorf("answered, the box doesn't come back:\n%s", h.plain())
	}
}

// A session that's still stuck counts as needing the user after they've been to it,
// and nothing calls out about it again.
func TestAVisitedStuckSessionStillCounts(t *testing.T) {
	h, _ := boxHarness(t)
	tabs := stuckTabs()
	for i := range tabs {
		tabs[i].Stuck, tabs[i].Look, tabs[i].LookSeen = nil, "", false
	}
	send := func(seen bool) {
		tabs := append([]protocol.TabInfo(nil), tabs...)
		tabs[0].Look, tabs[0].LookAt, tabs[0].LookSeen = "Which colour?", 5, seen
		tabs[0].Stuck = &protocol.Stuck{ID: "flag 1", Flag: "Which colour?"}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	}
	send(true)
	if n := h.m.waiting(); n != 1 {
		t.Errorf("visited, %d need the user", n)
	}
	if h.m.toast != nil {
		t.Errorf("it calls out: %+v", h.m.toast)
	}
	send(false)
	if h.m.toast == nil {
		t.Error("asked again in the same words, it doesn't call out")
	}
}

// Once it's dismissed or answered, the Session block says no more of it.
func TestTheBlockForgetsASettledFlag(t *testing.T) {
	h, _ := boxHarness(t)
	tabs := stuckTabs()
	send := func(look string, seen bool) {
		tabs := append([]protocol.TabInfo(nil), tabs...)
		tabs[0].Stuck, tabs[0].Look, tabs[0].LookAt, tabs[0].LookSeen = nil, look, 5, seen
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	}
	send("Which colour?", false)
	send("Which colour?", true)
	send("", false)
	if f := h.m.factsOf(h.m.allTabs[0]); f.Tab.Look != "" {
		t.Errorf("the block still says %q", f.Tab.Look)
	}
}
