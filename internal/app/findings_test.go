package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// From any tab ctrl+shift+g goes to the session the bar names, whatever
// comes after this tab in the queue.
func TestGoThereGoesToTheNamedSession(t *testing.T) {
	h := decisionWindow(t, "a2")
	tabs := slices.Clone(h.m.allTabs)
	for id, since := range map[string]int64{"a2": 10, "b3": 20, "a1": 30} {
		i := tabIndex(tabs, id)
		tabs[i].Since, tabs[i].LookAt = since, since
		if id != "a2" {
			tabs[i].State, tabs[i].Look = "done", "look"
			tabs[i].Attention = []protocol.Attention{{Source: "agent", Mark: "✦", Text: "look"}}
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pb"})
	h.m.SelectTab("b3")
	if row := shellBarText(h); !strings.Contains(row, "alpha two needs you") {
		t.Fatalf("bar %q", row)
	}
	h.press("ctrl+shift+g")
	if got := h.m.Selection().Tab; got != "a2" {
		t.Fatalf("went to %q, the bar named a2", got)
	}
}

// ctrl+b twice in the strip is a ctrl+b for the strip's program, which has
// the keys, never for the session's terminal above it.
func TestPrefixTwiceInTheStripStaysInTheStrip(t *testing.T) {
	h := inStrip(t)
	h.press("ctrl+b", "ctrl+b")
	if got := strings.Join(keysTo(h.srv.take()), ","); got != "dt" {
		t.Fatalf("the literal went to %q, want the strip dt", got)
	}
}

// The strip's bar ends as everywhere, with the keys that work anywhere.
func TestTheStripsBarEndsWithPrefixAndHelp(t *testing.T) {
	h := inStrip(t)
	tabs := slices.Clone(h.m.panelTabs)
	if i := tabIndex(tabs, "dt"); i >= 0 {
		tabs[i].Hints = []protocol.TabHint{{Key: "o", Label: "go to session", Press: "o"}}
		h.m.panelTabs = tabs
	} else {
		h.m.panelTabs = append(tabs, protocol.TabInfo{ID: "dt", Hints: []protocol.TabHint{{Key: "o", Label: "go to session", Press: "o"}}})
	}
	var got []string
	for _, hint := range h.m.barHints() {
		got = append(got, hint.Label)
	}
	if strings.Join(got, ",") != "go to session,more keys,palette,help" {
		t.Fatalf("hints %v", got)
	}
}

// What waits is at the right of the bar, after the hints, in every state.
func TestWaitingCountsAreAtTheRight(t *testing.T) {
	h := stripKeys(t)
	row := strings.TrimRight(ansi.Strip(h.m.stripRow()), " ")
	if !strings.HasSuffix(row, "^⇧d decisions") || ansi.StringWidth(row) != h.m.shellLayout().Bar.W {
		t.Fatalf("not at the right: %q", row)
	}
}

// ◆ is a decision and ✦ an agent's flag, in the Everything block as in the
// lists.
func TestABlockedSessionHasTheDecisionMark(t *testing.T) {
	h := decisionWindow(t, "a2")
	for _, s := range h.m.waitingSessions() {
		if s.tab.ID == "a2" && s.glyph != "◆" {
			t.Fatalf("glyph %q", s.glyph)
		}
	}
}

// What opens over a full-screen page closes back to it.
func TestAPageStaysUnderWhatOpensOverIt(t *testing.T) {
	pages := map[string]func(*testing.T) *harness{"changes": changesWindow, "catch up": catchupWindow}
	for name, open := range pages {
		for over, keys := range map[string][]string{
			"help":          {"ctrl+b", "?"},
			"palette":       {"ctrl+alt+p"},
			"global float":  {"ctrl+|"},
			"notifications": {"ctrl+b", "N"},
			"help, palette": {"ctrl+b", "?", "esc", "ctrl+alt+p"},
		} {
			h := open(t)
			page := h.m.OpenFloatNow()
			h.press(keys...)
			esc := "esc"
			if over == "global float" {
				esc = "ctrl+|" // its shell takes esc
			}
			h.press(esc)
			if _, up := h.m.OpenFloatNow().(paletteFloat); up {
				h.press(esc) // the first left vim's insert mode
			}
			if h.m.OpenFloatNow() != page {
				t.Errorf("%s, %s: left on %T\n%s", name, over, h.m.OpenFloatNow(), h.plain())
			}
		}
	}
}

// A click anywhere on a session row's decision badge goes to its decision,
// the count as much as the mark.
func TestTheWholeDecisionBadgeTakesAClick(t *testing.T) {
	h := decisionWindow(t)
	tabs := slices.Clone(h.m.allTabs)
	tabs[tabIndex(tabs, "b3")].Decorations = []protocol.Decoration{{Plugin: decisionsPlugin, Slot: "tab.badge", Text: "◆ 12"}}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pb"})
	h.srv.take()
	x, y := cellOf(t, h, "◆ 12")
	h.clicked(x+3, y)
	checkDecisionJump(t, h, "b3")
}

// A program's title over the lists starts "Global › ", which the float's top
// edge already says.
func TestTheFloatsTitleSaysGlobalOnce(t *testing.T) {
	h := stripKeys(t)
	h.press("ctrl+b", "D")
	f := h.m.openScope()
	f.tab = "crumbed"
	h.m.floats = append(h.m.floats, protocol.TabInfo{ID: f.tab, Crumb: "Global › Decisions"})
	var title string
	for _, p := range f.title(h.m, 150) {
		title += p.text
	}
	if strings.Count(title, "Global") != 1 || !strings.Contains(title, "Decisions") {
		t.Fatalf("title %q", title)
	}
}

// A short bar keeps InOut's own ◆ and its key, however long the hints are,
// and the way back goes first.
func TestAShortBarKeepsTheDecisionCount(t *testing.T) {
	h := inStrip(t)
	tabs := slices.Clone(h.m.allTabs)
	tabs[tabIndex(tabs, "a1")].Decorations = []protocol.Decoration{{Plugin: decisionsPlugin, Slot: "tab.badge", Text: "◆ 1"}}
	tabs[tabIndex(tabs, "b3")].Name = "release script change report"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: h.m.project})
	h.m.panelTabs = []protocol.TabInfo{{ID: "dt", Kind: "panel", Hints: []protocol.TabHint{
		{Key: "j/k", Label: "options"}, {Key: "1-2", Label: "pick"}, {Key: "t", Label: "talk"}, {Key: "esc", Label: "back to Claude"}}}}
	h.m.reviewFrom = "b3"
	h.update(windowSize(80, 24))
	row := ansi.Strip(h.m.stripRow())
	if !strings.Contains(row, "◆ 1 ^⇧d") || !strings.Contains(row, "esc back to Claude") {
		t.Fatalf("bar %q", row)
	}
}
