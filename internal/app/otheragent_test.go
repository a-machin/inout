package app

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// A tab whose state is another agent's shows it, but isn't taken for a Claude's.
func TestAnotherAgentIsNoClaude(t *testing.T) {
	for _, kind := range []string{"agent", "shell"} {
		tab := protocol.TabInfo{Kind: kind, State: "working", OtherAgent: "Codex"}
		if hasClaude(tab) || kindOf(tab, false) != kindShell {
			t.Errorf("%s: taken for a Claude's", kind)
		}
		h := start(t, testSettings(t), 120, 30, threeTabs)
		if h.m.holdsOn(tab, "", []string{"tab.claude"}) {
			t.Errorf("%s: tab.claude holds", kind)
		}
	}
}

func TestAnotherAgentsSessionBlock(t *testing.T) {
	now := time.Now()
	f := sessionFacts{Now: now, Tab: protocol.TabInfo{ID: "a", Name: "Fix it", Kind: "agent", Agent: "Codex", OtherAgent: "Codex", Running: true,
		State: "needs_you", NeedsYou: "Run the tests?", Since: now.Add(-2 * time.Minute).Unix(), Cwd: "/tmp"}}
	block := func() string {
		var rows []string
		for _, l := range blockLines(theme.Default(), f, 60, 12) {
			rows = append(rows, l.text())
		}
		return strings.Join(rows, "\n")
	}
	if got := block(); !strings.Contains(got, "● needs you") || !strings.Contains(got, "Run the tests?") {
		t.Errorf("the block says\n%s", got)
	}
	if got := closeBody(f); got != "It has a question you haven't answered (2m). Its program stops. "+agentCarriesOn {
		t.Errorf("closing it says %q", got)
	}
	f.Tab.State, f.Tab.NeedsYou = "", ""
	if got := block(); strings.Contains(got, "needs you") || strings.Contains(got, "not running") {
		t.Errorf("with nothing said the block says\n%s", got)
	}
	if got := closeBody(f); got != "Its program stops. "+agentCarriesOn {
		t.Errorf("closing it says %q", got)
	}
}

func TestAnotherAgentsToast(t *testing.T) {
	h, _ := toastHarness(t)
	tabs := change(h, waitTabs(), "b", func(tab *protocol.TabInfo) {
		tab.State, tab.OtherAgent, tab.Replayed = "done", "Codex", true
	})
	if h.m.toast != nil {
		t.Fatal("what was said before a restart has a toast")
	}
	tabs = change(h, tabs, "b", func(tab *protocol.TabInfo) { tab.State, tab.Replayed = "working", false })
	change(h, tabs, "b", func(tab *protocol.TabInfo) { tab.State = "done" })
	if _, _, rows := toastRows(t, h); !strings.HasPrefix(rows[1], "Codex has finished") {
		t.Errorf("the toast says %q", rows)
	}
}

// What the server says when an agent can't carry on (its sayNotResumed) shows
// whole, however wide the window: a toast is never wider than this.
func TestANoticeOfAFailedResumeFits(t *testing.T) {
	for _, text := range []string{"Codex didn't resume in Basket total wrong", "Codex didn't resume: its tab is a shell"} {
		h, _ := toastHarness(t)
		h.resize(200, 50)
		toastWith(h, protocol.Message{Name: "InOut", Text: text})
		if _, _, rows := toastRows(t, h); strings.TrimSpace(rows[1]) != text {
			t.Errorf("it shows %q", rows)
		}
	}
}
