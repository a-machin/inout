package app

import (
	"slices"
	"strings"
	"testing"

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
