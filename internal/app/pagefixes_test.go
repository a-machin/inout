package app

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A float over a page leaves the session under them hidden, so the server
// still isn't told A is looking at it.
func TestAFloatOverAPageStillCoversTheSession(t *testing.T) {
	for _, keys := range [][]string{
		{"ctrl+b", "y", "space"}, // peek over Catch me up
		{"ctrl+b", "y", "t"},     // the timeline over it
		{"ctrl+b", "w", "space"}, // peek over the overview
		{"ctrl+b", "V", "t"},     // the timeline over Changes
	} {
		h := activityWindow(t)
		tabs := slices.Clone(h.m.allTabs)
		tabs[tabIndex(tabs, "f")].State, tabs[tabIndex(tabs, "f")].NeedsYou = "needs_you", "Well?"
		h.server(sessionMsg(tabs))
		h.srv.take()
		for i := 0; i < len(keys)-1; i++ {
			switch keys[i] {
			case "y", "w", "V":
				loadActivity(h, h.press(keys[i]))
			default:
				h.press(keys[i])
			}
		}
		page := h.m.shell.float
		h.press(keys[len(keys)-1])
		if h.m.shell.float == page {
			t.Fatalf("%v put nothing over the page", keys)
		}
		if !h.m.covered() || !h.m.sentCovered {
			t.Errorf("%v: covered %v, sent %v", keys, h.m.covered(), h.m.sentCovered)
		}
	}
}

// A session blocked on a decision is waiting, though its Claude works on.
func TestABlockedSessionIsWaiting(t *testing.T) {
	blocked := protocol.TabInfo{ID: "x", State: "working", Attention: []protocol.Attention{{Source: decisionsPlugin, Mark: "◆", Text: "blocked"}}}
	h := col1Window(t, nil, []protocol.TabInfo{blocked}, "x")
	if got := h.m.overviewCounts(); got[1] != 1 || got[overviewWorking] != 1 {
		t.Errorf("the overview's filters have %v, want it under Waiting and Working", got)
	}
	for _, q := range []string{"waiting", "working"} {
		if sessionScore(q, blocked, nil) < 0 {
			t.Errorf("typing %q doesn't find it", q)
		}
	}
}

// The bar and ^⇧g leave out the same session: the float's, not the one
// under it.
func TestBarAndKeyAgreeUnderAFloat(t *testing.T) {
	h := decisionWindow(t, "b2")
	openHarness(t, h, "h", "ctrl+space")
	if row := shellBarText(h); !strings.Contains(row, "beta two needs you") {
		t.Errorf("the bar doesn't name the session under the float: %q", row)
	}
	h.press("ctrl+shift+g")
	checkDecisionJump(t, h, "b2")
}

// A session blocked on a decision has its mark in the decisions' colour.
func TestCatchUpColoursTheDecisionMark(t *testing.T) {
	h := decisionWindow(t, "a2")
	tabs := slices.Clone(h.m.allTabs)
	tabs[tabIndex(tabs, "b3")].State = "working"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pb"})
	h.press("ctrl+b", "y")
	want := lipgloss.NewStyle().Foreground(h.m.theme.NeedsYou).Background(h.m.theme.Selected).Render("◆")
	p := h.m.shell.float.(*catchupPage)
	r := h.m.slotRect(p)
	if out := p.View(h.m, r.W, r.H); !strings.Contains(out, want) {
		t.Fatalf("the mark isn't coloured:\n%q", out)
	}
}

// A card stays where it is, and the highlight on its session, when another
// card stops matching the filter or its session closes.
func TestOverviewCardsStayAsSessionsChange(t *testing.T) {
	tabs := overviewTabs(9)
	for i := range tabs {
		tabs[i].State, tabs[i].NeedsYou = "done", ""
	}
	h := col1Window(t, overviewProjects, tabs, "s0")
	h.update(windowSize(160, 50))
	h.press("ctrl+b", "w", "f", "f", "f")
	o := overview(h)
	before := slices.Clone(o.cards(h.m))
	h.press("l", "l")
	on := o.selected(h.m)

	tabs = slices.Clone(tabs)
	tabs[tabIndex(tabs, before[0])].State = "working"
	h.tabs(overviewProjects, tabs, "s0")
	if got := o.cards(h.m); !slices.Equal(got, before) {
		t.Errorf("cards moved when one stopped matching: %v then %v", before, got)
	}
	if got := o.selected(h.m); got != on {
		t.Errorf("the highlight went from %s to %s", on, got)
	}

	h.tabs(overviewProjects, slices.DeleteFunc(tabs, func(x protocol.TabInfo) bool { return x.ID == before[1] }), "s0")
	if got := o.selected(h.m); got != on {
		t.Errorf("a closed card moved the highlight from %s to %s", on, got)
	}

	h.press("f") // back to All, and round to Done: the filter has changed
	h.press("f", "f", "f")
	if got := o.cards(h.m); slices.Contains(got, before[0]) {
		t.Errorf("a changed filter keeps %s, which no longer matches: %v", before[0], got)
	}
}
