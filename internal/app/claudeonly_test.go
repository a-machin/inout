package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// withCodex is the three tabs with the first a Codex session.
func withCodex(change func(*protocol.TabInfo)) []protocol.TabInfo {
	tabs := withRunning()
	tabs[0].Kind, tabs[0].Agent, tabs[0].Name = "agent", "Codex", "Codex"
	if change != nil {
		change(&tabs[0])
	}
	return tabs
}

func codexWindow(t *testing.T, change func(*protocol.TabInfo)) *harness {
	t.Helper()
	h := start(t, testSettings(t), 120, 40, withCodex(change))
	h.press("ctrl+b", "1")
	return h
}

// What only a Claude has says so for a session on another agent, naming that
// one. It doesn't open an empty page or do nothing.
func TestWhatOnlyClaudeHasSaysSo(t *testing.T) {
	for _, tt := range []struct {
		key  keys.Action
		want string
	}{
		{keys.Timeline, "No timeline: InOut can't read Codex's conversations"},
		{keys.RecordFloat, "No record: InOut can't read Codex's conversations"},
		{keys.ImprovePrompt, "Only a Claude session has a prompt to improve"},
	} {
		h := codexWindow(t, nil)
		loadActivity(h, h.m.do(tt.key))
		if h.m.notice != tt.want || h.m.shell.float != nil {
			t.Errorf("%s: %q, with %T up", tt.key, h.m.notice, h.m.shell.float)
		}
	}
}

// Changes still shows what git has, and says why there are no edits.
func TestChangesWithOnlyOtherAgents(t *testing.T) {
	h := codexWindow(t, nil)
	loadActivity(h, h.m.openChanges(""))
	if p := h.plain(); !strings.Contains(p, "Edits are listed for Claude sessions only") || strings.Contains(p, "connected") {
		t.Errorf("Changes shows\n%s", p)
	}
}

// With a Claude open too its edits are there, so the page says whose aren't.
func TestChangesWithAClaudeAndAnotherAgent(t *testing.T) {
	h := activityWindow(t)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(h.m.allTabs),
		protocol.TabInfo{ID: "cx", Name: "Codex", Kind: "agent", Agent: "Codex", ProjectID: "p", Running: true})})
	loadActivity(h, h.m.openChanges("p"))
	if p := h.plain(); !strings.Contains(p, "alpha.go") || !strings.Contains(p, "Claude sessions only") {
		t.Errorf("Changes shows\n%s", p)
	}
}

// The record key on the Session block says why too, and Catch me up doesn't
// promise a summary.
func TestOtherPlacesForASummary(t *testing.T) {
	h := codexWindow(t, nil)
	h.m.shell.session.Do(h.m, keys.Record, 1)
	if want := "No record: InOut can't read Codex's conversations"; h.m.notice != want {
		t.Errorf("the block's key says %q", h.m.notice)
	}
	if got := h.m.catchupLine(h.m.allTabs[0]); got != "No summary: InOut can't read Codex's conversations" {
		t.Errorf("Catch me up says %q", got)
	}
}

// Codex typed in a shell, once it has said what it's doing, is no different.
func TestAnotherAgentInAShell(t *testing.T) {
	inShell := func(t *protocol.TabInfo) {
		t.Kind, t.Name, t.Agent, t.OtherAgent, t.State = "shell", "zsh", "", "Codex", "done"
	}
	for key, want := range map[keys.Action]string{
		keys.Timeline:    "No timeline: InOut can't read Codex's conversations",
		keys.RecordFloat: "No record: InOut can't read Codex's conversations",
	} {
		h := codexWindow(t, inShell)
		loadActivity(h, h.m.do(key))
		if h.m.notice != want || h.m.shell.float != nil {
			t.Errorf("%s: %q, with %T up", key, h.m.notice, h.m.shell.float)
		}
	}
	h := codexWindow(t, inShell)
	loadActivity(h, h.m.openChanges(""))
	if p := h.plain(); !strings.Contains(p, "Edits are listed for Claude sessions only") {
		t.Errorf("Changes shows\n%s", p)
	}
	h = codexWindow(t, inShell)
	h.press("ctrl+b", "x")
	if got := boxText(h); !strings.Contains(got, "This can't be undone.") {
		t.Errorf("closing it asks %q", got)
	}
}

// The Session block's own question says it too, whether or not the agent has
// said what it's doing.
func TestTheBlocksQuestionAboutAnotherAgent(t *testing.T) {
	for state, want := range map[string]string{
		"":     "Its program stops. " + agentCarriesOn,
		"done": "Its program stops. " + agentCarriesOn,
	} {
		tab := protocol.TabInfo{Kind: "agent", Agent: "Codex", State: state}
		if state != "" {
			tab.OtherAgent = "Codex"
		}
		if got := closeBody(sessionFacts{Tab: tab}); got != want {
			t.Errorf("state %q asks %q", state, got)
		}
	}
}

func TestQuestionsAboutAnotherAgentsTab(t *testing.T) {
	old := func(t *protocol.TabInfo) { t.OldHolder = true }
	for _, tt := range []struct {
		change func(*protocol.TabInfo)
		key    string
		want   string
	}{
		{nil, "x", "Its program stops. Reopening the tab carries on the conversation if InOut can."},
		{nil, "L", "It moves onto the newer InOut build and keeps running."},
		{old, "L", "Its program is from an older InOut and has to restart. It carries on the conversation if InOut can, else the tab is a shell."},
	} {
		h := codexWindow(t, tt.change)
		h.press("ctrl+b", tt.key)
		if got := boxText(h); !strings.Contains(got, tt.want) || strings.Contains(got, "Claude") {
			t.Errorf("%s asks %q", tt.key, got)
		}
	}
}
