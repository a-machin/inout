package app

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/tour"
)

func tourTabs(of *protocol.Tour) []protocol.TabInfo {
	tabs := sessionTabs()
	tabs[4].Tour, tabs[4].ContextUsed, tabs[4].ContextWindow = of, 100_000, 200_000
	return tabs
}

func tourViews() []tour.View {
	return []tour.View{
		{Stop: tour.Stop{Title: "Esc closes the overlay first", Why: "Before, a half-typed answer was lost.", Check: "Does esc still clear an answer?", File: "overlay.go", Line: 88},
			State: tour.Moved, Was: 81, From: 86, Lines: []string{"func (o *overlay) key() {", "    switch k {", "    case \"esc\":"}},
		{Stop: tour.Stop{Title: "The bar says so", Why: "Nobody knew.", File: "bar.go", Line: 12, Code: "hint(\"esc\")"}, State: tour.Changed},
		{Stop: tour.Stop{Title: "A page went", Why: "Unused.", File: "old.go", Line: 1, Code: "package old"}, State: tour.Gone},
	}
}

// openTour is a window with f's tour open and its stops come.
func openTour(t *testing.T) *harness {
	t.Helper()
	h := sessionWindow(t, "f", tourTabs(&protocol.Tour{At: ago(time.Minute), Stops: 3}))
	h.press("ctrl+b", "*")
	f, ok := h.m.shell.float.(*tourFloat)
	if !ok {
		t.Fatal("the key didn't open it")
	}
	h.server(protocol.Message{Type: protocol.TypeTour, ID: f.ask, Tab: "f", Tour: tourViews()})
	return h
}

// askForTour presses the tour's key, and answers as a server does for a session
// that can be asked, or with why it can't.
func askForTour(t *testing.T, h *harness, why string) {
	t.Helper()
	h.press("ctrl+b", "*")
	can := h.srv.last(t, protocol.TypeTour)
	if can.Name != protocol.TourCan || can.Tab != "f" || h.m.confirm != nil {
		t.Fatalf("it didn't find out first: %+v", can)
	}
	h.server(protocol.Message{Type: protocol.TypeTour, ID: can.ID, Tab: "f", Name: can.Name, Text: why})
}

func tourHas(t *testing.T, h *harness, when string, want ...string) {
	t.Helper()
	got := h.plain()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("%s: no %q in\n%s", when, w, got)
		}
	}
}

func TestTourStops(t *testing.T) {
	h := openTour(t)
	tourHas(t, h, "the first", "1 of 3", "Esc closes the overlay first", "Before, a half-typed answer was lost.", "overlay.go:88", "moved from 81", "› 88", "case \"esc\":", "Check: Does esc", "not what it says")
	h.press("n")
	tourHas(t, h, "the second", "2 of 3", "bar.go:12", "has changed since the tour was written", "hint(\"esc\")")
	h.press("n", "n")
	tourHas(t, h, "the last", "3 of 3", "old.go has gone")
	h.press("p", "p", "enter")
	if got := h.plain(); !strings.Contains(got, "› 88") || strings.Contains(got, "half-typed answer was lost") {
		t.Errorf("enter doesn't give the code the pop-up:\n%s", got)
	}
	h.press("n")
	tourHas(t, h, "on to one with no code", "has changed since the tour was written")
	h.press("p")
	tourHas(t, h, "back", "half-typed answer was lost")
}

// Esc goes back a step at a time: from the code to its stop, then out.
func TestEscInATourGoesBackToTheStop(t *testing.T) {
	h := openTour(t)
	h.press("n", "p", "enter")
	if f := h.m.shell.float.(*tourFloat); !f.code {
		t.Fatal("enter didn't give the code the pop-up")
	}
	h.press("esc")
	if h.m.shell.float == nil {
		t.Fatal("esc closed the tour")
	}
	tourHas(t, h, "after esc", "1 of 3", "half-typed answer was lost")
	h.press("esc")
	if h.m.shell.float != nil {
		t.Error("a second esc didn't close it")
	}
}

func TestTourReplyIsLeftUnsent(t *testing.T) {
	h := openTour(t)
	h.srv.take()
	h.press("r")
	var pasted []string
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypePaste {
			pasted = append(pasted, m.Text)
		}
		if m.Type == protocol.TypeKey {
			t.Error("pressed a key in it")
		}
	}
	if len(pasted) != 1 || pasted[0] != "About stop 1 (overlay.go:88): " || h.m.shell.float != nil {
		t.Errorf("typed %q", pasted)
	}
}

// All of a stop can be read in a small window, by scrolling.
func TestTourScrollsInASmallWindow(t *testing.T) {
	h := sessionWindowSize(t, 80, 24, "f", tourTabs(&protocol.Tour{At: ago(time.Minute), Stops: 1}))
	h.press("ctrl+b", "*")
	v := tourViews()[0]
	v.Why = strings.Repeat("why it changed at all ", 60)
	h.server(protocol.Message{Type: protocol.TypeTour, ID: h.m.shell.float.(*tourFloat).ask, Tab: "f", Tour: []tour.View{v}})
	if strings.Contains(h.plain(), "Check: Does") {
		t.Fatal("it all fits, so this tries nothing")
	}
	tourHas(t, h, "cut short", "↓ more")
	h.press("pgdown", "pgdown")
	if strings.Contains(h.plain(), "↓ more") {
		t.Error("says there's more at the end")
	}
	tourHas(t, h, "scrolled", "Check: Does", "overlay.go:88")
}

// After /clear the old conversation's stops go, and nothing is typed about them.
func TestTourGoesWithItsConversation(t *testing.T) {
	h := openTour(t)
	h.server(sessionMsg(tourTabs(nil)))
	f := h.m.shell.float.(*tourFloat)
	h.server(protocol.Message{Type: protocol.TypeTour, ID: f.ask, Tab: "f"})
	tourHas(t, h, "cleared", "has gone")
	h.srv.take()
	h.press("r")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypePaste {
			t.Errorf("typed %q", m.Text)
		}
	}
}

func TestTourIsAskedForWithItsCost(t *testing.T) {
	asked := func(h *harness) int {
		n := 0
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeTour && m.Name == protocol.TourAsk && m.Tab == "f" {
				n++
			}
		}
		return n
	}
	h := sessionWindow(t, "f", tourTabs(nil))
	askForTour(t, h, "")
	tourHas(t, h, "just finished", "Ask for a tour", "18,000 tokens")
	if asked(h) != 0 {
		t.Fatal("asked before a yes")
	}
	h.m.now = func() time.Time { return sessionNow.Add(offerArm) }
	h.press("y")
	if asked(h) != 1 {
		t.Fatal("yes didn't ask")
	}
	// Then it's written, and the bar says so once.
	h.server(sessionMsg(tourTabs(&protocol.Tour{Writing: true})))
	h.press("ctrl+b", "*")
	if h.m.notice != tourWriting {
		t.Errorf("while it's written: %q", h.m.notice)
	}
	h.server(sessionMsg(tourTabs(&protocol.Tour{At: sessionNow.Unix(), Stops: 4})))
	if !strings.Contains(h.m.notice, "tour is ready") || h.m.shell.float != nil {
		t.Errorf("written: %q", h.m.notice)
	}

	tabs := tourTabs(nil)
	tabs[4].Since = ago(3 * time.Hour)
	h = sessionWindow(t, "f", tabs)
	askForTour(t, h, "")
	tourHas(t, h, "hours later", "210,000 tokens", "whole conversation")

	tabs = tourTabs(nil)
	tabs[4].Since = ago(20 * time.Minute)
	h = sessionWindow(t, "f", tabs)
	askForTour(t, h, "")
	tourHas(t, h, "20 minutes later", "18,000 tokens", "210,000")

	tabs = tourTabs(nil)
	tabs[4].State = "paused"
	h = sessionWindow(t, "f", tabs)
	h.press("ctrl+b", "*")
	if h.m.notice != tourNotYet || h.m.confirm != nil {
		t.Errorf("stopped part way: %q", h.m.notice)
	}

	tabs = tourTabs(nil)
	tabs[4].State = "working"
	h = sessionWindow(t, "f", tabs)
	h.press("ctrl+b", "*")
	if h.m.notice != tourNotYet || h.m.confirm != nil {
		t.Errorf("while it works: %q", h.m.notice)
	}
}

func TestBlockSaysThereIsATour(t *testing.T) {
	tab := tourTabs(&protocol.Tour{At: 1, Stops: 3})[4]
	text := func() string { return strings.Join(lineTexts(sessionFacts{Tab: tab, Now: sessionNow}, 60), "\n") }
	if !strings.Contains(text(), "See: tour") {
		t.Errorf("%s", text())
	}
	tab.State = "working"
	if strings.Contains(text(), "See:") {
		t.Errorf("while it works:\n%s", text())
	}
}

// A reply goes nowhere when the session has closed or is asking something.
func TestTourReplyHeld(t *testing.T) {
	for want, change := range map[string]func([]protocol.TabInfo) []protocol.TabInfo{
		"That session has closed": func(tabs []protocol.TabInfo) []protocol.TabInfo { return tabs[:4] },
		"answer that first":       func(tabs []protocol.TabInfo) []protocol.TabInfo { tabs[4].State = "needs_you"; return tabs },
	} {
		h := openTour(t)
		h.server(sessionMsg(change(tourTabs(&protocol.Tour{At: h.m.shell.float.(*tourFloat).of, Stops: 3}))))
		h.srv.take()
		h.press("r")
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypePaste {
				t.Errorf("%s: typed %q", want, m.Text)
			}
		}
		if !strings.Contains(h.m.notice, want) {
			t.Errorf("says %q, not %q", h.m.notice, want)
		}
	}
}

// One sent something else as it writes may still write it.
func TestTourStillComesAfterAnotherMessage(t *testing.T) {
	h := sessionWindow(t, "f", tourTabs(nil))
	askForTour(t, h, "")
	h.m.now = func() time.Time { return sessionNow.Add(offerArm) }
	h.press("y")
	is := func(state string, of *protocol.Tour) {
		tabs := tourTabs(of)
		tabs[4].State = state
		h.server(sessionMsg(tabs))
	}
	is("working", &protocol.Tour{Writing: true})
	is("working", nil)
	if strings.Contains(h.m.notice, "stopped without") {
		t.Fatalf("gave up on it: %q", h.m.notice)
	}
	is("done", &protocol.Tour{At: ago(0), Stops: 1})
	if !strings.Contains(h.m.notice, "its tour is ready") {
		t.Errorf("says %q", h.m.notice)
	}
}

func TestTourSaysAnotherIsBeingWritten(t *testing.T) {
	tabs := tourTabs(&protocol.Tour{At: ago(time.Minute), Stops: 3, Writing: true})
	h := sessionWindow(t, "f", tabs)
	h.press("ctrl+b", "*")
	tourHas(t, h, "with another on its way", "Tour · another is being written · ")
	tabs = tourTabs(nil)
	tabs[4].Since = 0
	h = sessionWindow(t, "f", tabs)
	askForTour(t, h, "")
	tourHas(t, h, "not known when it stopped", "18,000 tokens", "210,000")
}

// A session that can't be asked says so in place of the question, and an answer
// that comes once the user has gone on to something else is in nobody's way.
func TestTourSaysFirstThatItCantBeAsked(t *testing.T) {
	const why = "It can't be asked for a tour now: it isn't at a prompt"
	h := sessionWindow(t, "f", tourTabs(nil))
	askForTour(t, h, why)
	if h.m.notice != why || h.m.confirm != nil {
		t.Errorf("says %q, and asks %v", h.m.notice, h.m.confirm != nil)
	}
	h.press("ctrl+b", "*")
	can := h.srv.last(t, protocol.TypeTour)
	h.m.Focus(BlockTerminal)
	h.press("h", "i")
	h.server(protocol.Message{Type: protocol.TypeTour, ID: can.ID, Tab: "f", Name: can.Name})
	if h.m.confirm != nil || !strings.Contains(h.m.notice, "ask again") {
		t.Errorf("in the middle of a word it asked %v, and says %q", h.m.confirm != nil, h.m.notice)
	}
	// Nor over a page opened meanwhile.
	h = sessionWindow(t, "f", tourTabs(nil))
	h.press("ctrl+b", "*")
	can = h.srv.last(t, protocol.TypeTour)
	h.press("ctrl+b", "w")
	h.server(protocol.Message{Type: protocol.TypeTour, ID: can.ID, Tab: "f", Name: can.Name})
	if h.m.confirm != nil {
		t.Error("it asked over the overview")
	}
}

// Keys about the session a page covers say why they do nothing.
func TestKeysAboutTheSessionUnderAPage(t *testing.T) {
	for _, page := range []string{"w", "y"} {
		for _, k := range []string{"q", "*", "&"} {
			h := sessionWindow(t, "f", tourTabs(&protocol.Tour{At: ago(time.Minute), Stops: 3}))
			h.press("ctrl+b", page)
			up := h.m.shell.float
			if !isPage(up) {
				t.Fatalf("ctrl+b %s opened no page", page)
			}
			h.press("ctrl+b", k)
			if h.m.notice != closePageFirst || h.m.shell.float != up || h.m.mode != modeTab {
				t.Errorf("ctrl+b %s over ctrl+b %s: %q", k, page, h.m.notice)
			}
		}
	}
}
