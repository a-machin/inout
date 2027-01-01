package app

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/acts"
	"github.com/AaronMachin/inout/internal/protocol"
)

// offers has an agent's last try at a come while the user is typing.
func (h *harness) offers(a protocol.Act) {
	h.t.Helper()
	a.Offer, a.Unsent = true, true
	if got := h.acts(a); !got.Offered || got.Busy || got.Said != "" || got.Why != "" {
		h.t.Fatalf("%s: %+v, want it offered", a.Name, got)
	}
}

func TestWhatAnAgentCantShowNowIsAKeyAway(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.Focus(BlockTerminal)
	h.offers(protocol.Act{Name: protocol.ActMayGo, Tab: "b1"})
	if h.m.focused != "a1" {
		t.Fatalf("the window went to %s by itself", h.m.focused)
	}
	wantBar(t, h, "Builder wants to show you")
	wantBar(t, h, "^⇧g go there")
	h.press("ctrl+shift+g")
	if h.m.focused != "b1" {
		t.Fatalf("the key went to %s, want b1", h.m.focused)
	}
	if h.m.reviewFrom != "a1" {
		t.Errorf("the way back is to %q, want a1", h.m.reviewFrom)
	}
	if got := shellBarText(h); strings.Contains(got, "wants to show you") {
		t.Errorf("once there the bar still says %q", got)
	}
}

// The newest offer is the one kept, and a page is offered as a tab is.
func TestANewerOfferTakesTheOldOnesPlace(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.Focus(BlockTerminal)
	h.offers(protocol.Act{Name: protocol.ActMayGo, Tab: "b1"})
	h.offers(protocol.Act{Name: "project-settings", Project: "pb"})
	wantBar(t, h, possessive(h.m.projectName("pb"))+" settings")
	h.press("ctrl+shift+g")
	if !h.m.placeShowing() || h.m.settingsPage.here != "pb" {
		t.Errorf("the key didn't open pb's settings: on %s", h.m.focused)
	}
}

// What the user has asked for goes before what has waited longest, and the bar
// has the key beside the one it goes to.
func TestAnOfferGoesBeforeWhatWaits(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.Focus(BlockTerminal)
	tabs := h.m.allTabs
	for i := range tabs {
		if tabs[i].ID == "a2" {
			tabs[i].State = "needs_you"
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: h.m.projects, Tabs: tabs})
	if h.m.nextWaiting("a1") != "a2" {
		t.Fatal("a2 isn't waiting, so this tests nothing")
	}
	h.offers(protocol.Act{Name: protocol.ActMayGo, Tab: "b1"})
	h.m.clearToast()
	if got := shellBarText(h); strings.Count(got, "^⇧g") != 1 || !strings.Contains(got, "^⇧g go there") {
		t.Errorf("the bar is %q, want the key once", got)
	}
	h.press("ctrl+shift+g")
	if h.m.focused != "b1" {
		t.Fatalf("the key went to %s, want b1", h.m.focused)
	}
	h.press("ctrl+shift+g")
	if h.m.focused != "a2" {
		t.Errorf("then it went to %s, want a2", h.m.focused)
	}
}

// So it is when what waits is a decision, which has a line of its own.
func TestAnOfferGoesBeforeADecision(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.Focus(BlockTerminal)
	tabs := h.m.allTabs
	for i := range tabs {
		if tabs[i].ID == "a2" {
			tabs[i].Attention = []protocol.Attention{{Source: decisionsPlugin, Text: "Which one?", Mark: "◆"}}
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: h.m.projects, Tabs: tabs})
	h.m.clearToast()
	if h.m.decisionPrompt("a1", 100, true) == "" {
		t.Fatal("the bar has no line for the decision, so this tests nothing")
	}
	h.offers(protocol.Act{Name: protocol.ActMayGo, Tab: "b1"})
	if got := shellBarText(h); strings.Count(got, "^⇧g") != 1 || !strings.Contains(got, "^⇧g go there") {
		t.Errorf("the bar is %q, want the key once", got)
	}
}

func TestAnOfferEnds(t *testing.T) {
	for how, end := range map[string]func(h *harness, step func(time.Duration)){
		"in time": func(h *harness, step func(time.Duration)) { step(showFor) },
		"once they've been there": func(h *harness, step func(time.Duration)) {
			h.m.SelectTab("b1")
			h.m.SelectTab("a1")
		},
		"when an agent takes them somewhere since": func(h *harness, step func(time.Duration)) {
			h.m.Focus(BlockList)
			h.done(protocol.Act{Name: acts.GoToProject, Project: "pa"})
		},
		"when the tab closes": func(h *harness, step func(time.Duration)) {
			var left []protocol.TabInfo
			for _, tab := range h.m.allTabs {
				if tab.ID != "b1" {
					left = append(left, tab)
				}
			}
			h.server(protocol.Message{Type: protocol.TypeTabs, Projects: h.m.projects, Tabs: left})
		},
	} {
		h := stepWindow(t, "a1")
		step := h.clock()
		h.m.Focus(BlockTerminal)
		h.offers(protocol.Act{Name: protocol.ActMayGo, Tab: "b1"})
		step(showFor - time.Second)
		wantBar(t, h, "wants to show you")
		h.offers(protocol.Act{Name: protocol.ActMayGo, Tab: "b1"})
		end(h, step)
		if got := shellBarText(h); strings.Contains(got, "wants to show you") {
			t.Errorf("%s: the bar still says %q", how, got)
		}
	}
}

// "Back to the last session" means another one by the time it's taken up.
func TestWhatHasNoPlaceIsntOffered(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.Focus(BlockTerminal)
	for _, name := range []string{"previous-session", "go-to-needs-you", "go-back", "last-project", "close-float", "leave-focus", "focus-project"} {
		if got := h.acts(protocol.Act{Name: name, Project: "pb", Offer: true, Unsent: true}); got.Offered || !got.Busy {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
