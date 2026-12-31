package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

func decisionWindow(t *testing.T, ids ...string) *harness {
	t.Helper()
	h := shellWindow(t)
	tabs := slices.Clone(listTabs)
	tabs[tabIndex(tabs, "b3")].State = "working"
	for _, id := range ids {
		i := tabIndex(tabs, id)
		tabs[i].Attention = []protocol.Attention{{Source: decisionsPlugin, Mark: "◆", Text: "blocked on a decision"}}
	}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: blockedCommand, Plugin: decisionsPlugin}},
	}})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pb"})
	h.srv.take()
	return h
}

func checkDecisionJump(t *testing.T, h *harness, id string) {
	t.Helper()
	if got := h.m.Selection().Tab; got != id {
		t.Fatalf("went to %q instead of %q", got, id)
	}
	if got := commands(h); len(got) != 1 || got[0].Name != blockedCommand || got[0].Tab != id {
		t.Fatalf("want one request to open the blocked decision on %q, got %+v", id, got)
	}
}

func TestDecisionJumpFromBarAndKey(t *testing.T) {
	for _, via := range []string{"mouse", "keyboard"} {
		t.Run(via, func(t *testing.T) {
			h := decisionWindow(t, "a2")
			row := shellBarText(h)
			const prompt = "◆ alpha two needs you · ^⇧g go to it"
			if !strings.HasSuffix(row, prompt) || !strings.HasPrefix(row, "^b more keys") {
				t.Fatalf("expected hints and a right-aligned prompt, got %q", row)
			}
			if via == "mouse" {
				h.update(click(ansi.StringWidth(strings.TrimSuffix(row, prompt)), h.m.shellLayout().Bar.Y))
			} else {
				h.press("ctrl+shift+g")
			}
			checkDecisionJump(t, h, "a2")
			if row := shellBarText(h); strings.Contains(row, "needs you") || strings.Contains(row, "^⇧g") {
				t.Fatalf("arrival should clear the prompt: %q", row)
			}
		})
	}
}

func TestDecisionJumpCyclesAndPreservesOrdinaryAttention(t *testing.T) {
	h := decisionWindow(t, "a2", "b3")
	if row := shellBarText(h); !strings.HasSuffix(row, "◆ 2 need you · ^⇧g go to next") {
		t.Fatalf("multiple blocked sessions: %q", row)
	}
	h.press("ctrl+shift+g")
	checkDecisionJump(t, h, "a2")
	h.press("ctrl+shift+g")
	checkDecisionJump(t, h, "b3")

	h = shellWindow(t)
	h.press("ctrl+shift+g")
	if h.m.Selection().Tab != "b3" || len(commands(h)) != 0 {
		t.Fatal("ordinary attention should open only its session")
	}
}

func TestDecisionJumpFromSessionDiamond(t *testing.T) {
	for _, via := range []string{"attention", "badge", "both", "title"} {
		t.Run(via, func(t *testing.T) {
			h := decisionWindow(t, "b3")
			if via == "badge" || via == "both" {
				tabs := slices.Clone(h.m.allTabs)
				i := tabIndex(tabs, "b3")
				if via == "badge" {
					tabs[i].Attention = nil
				}
				tabs[i].Decorations = []protocol.Decoration{{Plugin: decisionsPlugin, Slot: "tab.badge", Text: "◆ 1"}}
				h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pb"})
			}
			rect, _ := h.m.blockRect(BlockList)
			for y, line := range strings.Split(h.plain(), "\n") {
				row := ansi.Cut(line, rect.X, rect.X+rect.W)
				if !strings.Contains(row, "beta three") {
					continue
				}
				prefix, _, found := strings.Cut(row, "◆")
				if !found || strings.Count(row, "◆") != 1 {
					t.Fatalf("want one diamond in %q", row)
				}
				if via == "title" {
					prefix, _, _ = strings.Cut(row, "beta three")
				}
				h.update(click(rect.X+ansi.StringWidth(prefix), y))
				if via == "title" {
					h.update(release(rect.X+ansi.StringWidth(prefix), y))
					if h.m.Selection().Tab != "b3" || len(commands(h)) != 0 {
						t.Fatal("the session title must keep its usual behaviour")
					}
				} else {
					checkDecisionJump(t, h, "b3")
				}
				return
			}
			t.Fatal("session not listed")
		})
	}
}

func TestDecisionJumpNarrowWindow(t *testing.T) {
	h := decisionWindow(t, "a2")
	h.resize(60, 26)
	row := shellBarText(h)
	if ansi.StringWidth(row) != 60 || !strings.HasSuffix(row, "needs you · ^⇧g go to it") {
		t.Fatalf("prompt did not fit: %q", row)
	}
	h.m.set.KeyHints = false
	if row := shellBarText(h); !strings.HasSuffix(row, "◆ alpha two needs you") || strings.Contains(row, "^⇧g") {
		t.Fatalf("key hints off: %q", row)
	}
}

// A blocked decision is what the prompt names and where the key and the
// click go, ahead of anything else that has waited longer.
func TestDecisionJumpGoesToABlockedSessionFirst(t *testing.T) {
	for _, via := range []string{"mouse", "keyboard"} {
		t.Run(via, func(t *testing.T) {
			h := decisionWindow(t, "b3")
			tabs := slices.Clone(h.m.allTabs)
			tabs[tabIndex(tabs, "a2")].Attention = []protocol.Attention{{Source: "review", Mark: "✦", Text: "needs help"}}
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pb"})
			const prompt = "◆ beta three needs you · ^⇧g go to it"
			row := shellBarText(h)
			if !strings.HasSuffix(row, prompt) || strings.Contains(row, "●") {
				t.Fatalf("mixed waiting: %q", row)
			}
			h.srv.take()
			if via == "mouse" {
				h.update(click(ansi.StringWidth(strings.TrimSuffix(row, prompt)), h.m.shellLayout().Bar.Y))
			} else {
				h.press("ctrl+shift+g")
			}
			checkDecisionJump(t, h, "b3")
			h.press("ctrl+shift+g")
			if h.m.Selection().Tab != "a2" {
				t.Fatalf("the other should be next, not %q", h.m.Selection().Tab)
			}
		})
	}
}

// The way back is said until the user has gone on twice, or for two minutes, and
// its key works after that too.
func TestTheWayBackIsntSaidForEver(t *testing.T) {
	says := func(h *harness) bool { return strings.Contains(shellBarText(h), "back to ") }
	jumped := func() (*harness, func(time.Duration), string) {
		h := shellWindow(t)
		step := h.clock()
		from := h.m.Selection().Tab
		h.press("ctrl+shift+g")
		if !says(h) {
			t.Fatalf("it doesn't say the way back: %q", shellBarText(h))
		}
		return h, step, from
	}
	h, step, from := jumped()
	step(wayBackFor - time.Second)
	if h.update(nil); !says(h) {
		t.Error("it stopped too soon")
	}
	step(time.Second)
	if h.update(nil); says(h) {
		t.Errorf("after two minutes: %q", shellBarText(h))
	}
	if h.press("ctrl+b", "G"); h.m.Selection().Tab != from {
		t.Errorf("the key went to %q, want %q", h.m.Selection().Tab, from)
	}

	h, _, from = jumped()
	var others []string
	for _, tab := range h.m.allTabs {
		if tab.ID != from && tab.ID != h.m.here() {
			others = append(others, tab.ID)
		}
	}
	h.m.SelectTab(others[0])
	if h.update(nil); !says(h) {
		t.Error("gone on once, it still says it")
	}
	h.m.SelectTab(others[1])
	if h.update(nil); says(h) {
		t.Errorf("gone on twice: %q", shellBarText(h))
	}
	if h.press("ctrl+b", "G"); h.m.Selection().Tab != from {
		t.Errorf("the key went to %q, want %q", h.m.Selection().Tab, from)
	}
}

// A float opened and closed over the session isn't going on from it, and a jump
// made long after the last starts from where the user is by then.
func TestTheWayBackIsFromTheLastJump(t *testing.T) {
	h := shellWindow(t)
	step := h.clock()
	h.press("ctrl+shift+g")
	on := h.m.here()
	h.m.openPalette(false)
	h.update(nil)
	h.m.CloseFloat()
	h.press("ctrl+|")
	h.update(nil)
	h.m.CloseFloat()
	if h.update(nil); !strings.Contains(shellBarText(h), "back to ") {
		t.Errorf("a float over it took the way back off: %q", shellBarText(h))
	}
	var last string
	for _, tab := range h.m.allTabs {
		if tab.ID != on && tab.ID != h.m.reviewFrom && !tab.NeedsAttention() {
			last = tab.ID
		}
	}
	step(time.Hour)
	h.m.SelectTab(last)
	h.update(nil)
	h.press("ctrl+shift+g")
	if h.m.here() == last || h.m.reviewFrom != last {
		t.Errorf("on %q the way back is to %q, want %q", h.m.here(), h.m.reviewFrom, last)
	}
}
