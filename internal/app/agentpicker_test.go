package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

var someAgents = []protocol.AgentChoice{
	{ID: "claude", Name: "Claude", Default: true},
	{ID: "goose", Name: "Goose"},
	{ID: "codex", Name: "Codex", Why: "not installed"},
	{ID: "broken", Name: "broken", Why: `broken.json line 3: "command" has to be a list of words, such as ["goose", "session"], and this is a number`},
}

// agentsAsked is the id of the window's ask for the agents.
func agentsAsked(t *testing.T, h *harness) protocol.Message {
	t.Helper()
	ask := h.srv.last(t, protocol.TypeAgents)
	if ask.ID == "" {
		t.Fatal("it didn't ask for the agents")
	}
	return ask
}

func answerAgents(t *testing.T, h *harness, list []protocol.AgentChoice) {
	t.Helper()
	h.server(protocol.Message{Type: protocol.TypeAgents, ID: h.m.agents.ask, Agents: list})
}

// agentLines is the list as drawn, edges and trailing space cut.
func agentLines(t *testing.T, h *harness) []string {
	t.Helper()
	box, _, _ := h.m.agentPickerBox()
	if box == "" {
		t.Fatalf("no list in\n%s", h.plain())
	}
	var rows []string
	for _, l := range strings.Split(ansi.Strip(box), "\n") {
		rows = append(rows, strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "│")))
	}
	return rows[1 : len(rows)-1]
}

func TestAgentPickerLists(t *testing.T) {
	h := pickerWindow(t, "1b1")
	h.press("ctrl+b", "C")
	if ask := agentsAsked(t, h); ask.Project != projectOf("1b1") || ask.Global {
		t.Errorf("it asked about project %q, want the one the user is in", ask.Project)
	}
	top := pickerWindow(t, "loose")
	top.press("ctrl+b", "C")
	if ask := agentsAsked(t, top); ask.Project != "" || !ask.Global {
		t.Errorf("at the top level it asked %+v", ask)
	}
	answerAgents(t, h, someAgents)
	rows := agentLines(t, h)
	want := []string{"Claude  default", "Goose", "Codex  not installed", "broken  broken.json line 3"}
	if len(rows) != len(want) {
		t.Fatalf("it shows %q", rows)
	}
	for i, w := range want {
		if !strings.HasPrefix(rows[i], w) {
			t.Errorf("row %d is %q, want %q", i, rows[i], w)
		}
	}
	// The whole of what's wrong shows once it's highlighted.
	h.press("G")
	if all := strings.Join(agentLines(t, h)[4:], " "); all != someAgents[3].Why {
		t.Errorf("under the list: %q", all)
	}
	// Enter there starts nothing and says why.
	h.srv.take()
	h.press("k", "enter")
	h.srv.none(t, protocol.TypeNew)
	if h.m.mode != modeAgentPicker || h.m.notice != "Codex can't start: not installed" {
		t.Errorf("enter on Codex: mode %v, notice %q", h.m.mode, h.m.notice)
	}
	h.press("j", "enter")
	if h.m.notice != someAgents[3].Why {
		t.Errorf("enter on the broken one: notice %q", h.m.notice)
	}
	for _, shut := range [][]string{{"esc"}, {"ctrl+b", "C"}} {
		h.press(shut...)
		if h.m.mode != modeTab || h.m.agents != nil {
			t.Errorf("%q left it open", shut)
		}
		h.press("ctrl+b", "C")
		answerAgents(t, h, someAgents)
	}
	h.srv.none(t, protocol.TypeNew)
}

// With nothing but Claude to pick, it says how to have more.
func TestAgentPickerWithOneAgent(t *testing.T) {
	h := pickerWindow(t, "1b1")
	h.press("ctrl+b", "C")
	answerAgents(t, h, []protocol.AgentChoice{someAgents[0], someAgents[2]})
	if all := strings.Join(agentLines(t, h), " "); !strings.Contains(all, "Your own go in") || !strings.Contains(all, "agents") {
		t.Errorf("it shows %q", all)
	}
	h.press("esc", "ctrl+b", "C")
	answerAgents(t, h, someAgents)
	if all := strings.Join(agentLines(t, h), " "); strings.Contains(all, "Your own go in") {
		t.Errorf("with two that start it shows %q", all)
	}
}

// Enter asks for the tab, and what's typed from then on is for it.
func TestPickingAnAgent(t *testing.T) {
	for _, b := range []BlockID{BlockList, BlockTerminal} {
		for id, keys := range map[string][]string{"claude": {"enter"}, "goose": {"j", "enter"}} {
			h := columnWindow(t, b)
			h.srv.take()
			h.press("ctrl+b", "C")
			answerAgents(t, h, someAgents)
			h.press(keys...)
			asked := h.srv.last(t, protocol.TypeNew)
			kind := "agent"
			if id == "claude" {
				kind = "claude"
			}
			if asked.Agent != id || asked.Kind != kind || asked.ID == "" {
				t.Fatalf("%s asked for %+v", id, asked)
			}
			h.press("h", "i")
			h.update(tea.PasteMsg{Content: "pasted"})
			h.srv.none(t, protocol.TypeKey)
			wantTypedFor(t, h, asked, 3)
		}
	}
}

// wantTypedFor has the server open the tab asked for, and checks that the n
// things typed meanwhile all go to it.
func wantTypedFor(t *testing.T, h *harness, asked protocol.Message, n int) {
	t.Helper()
	tabs := append(slices.Clone(h.m.allTabs), protocol.TabInfo{ID: "made", Name: "Goose", Kind: asked.Kind, ProjectID: h.m.project, Running: true})
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: h.m.projects, Project: h.m.project})
	h.server(protocol.Message{Type: protocol.TypeNew, ID: asked.ID, Tab: "made"})
	got := 0
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
			if got++; m.Tab != "made" {
				t.Errorf("%+v went to %q", m, m.Tab)
			}
		}
	}
	if got != n {
		t.Errorf("%d things typed reached the new tab, want %d", got, n)
	}
	if h.m.focused != "made" || h.m.shell.focus != BlockTerminal {
		t.Errorf("the window is on %q with the keys in %v", h.m.focused, h.m.shell.focus)
	}
}

// The user types the whole thing before the server has said which agents there are.
func TestTypingBeforeTheAgentsCome(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.srv.take()
	h.press("ctrl+b", "C", "j", "enter", "h", "i")
	h.update(tea.PasteMsg{Content: "pasted"})
	sent := h.srv.take()
	if len(sent) != 1 || sent[0].Type != protocol.TypeAgents {
		t.Fatalf("it sent %+v", sent)
	}
	h.server(protocol.Message{Type: protocol.TypeAgents, ID: "someone-elses", Agents: someAgents[:1]})
	h.server(protocol.Message{Type: protocol.TypeAgents, ID: sent[0].ID, Agents: someAgents})
	asked := h.srv.last(t, protocol.TypeNew)
	if asked.Agent != "goose" {
		t.Fatalf("it asked for %+v", asked)
	}
	wantTypedFor(t, h, asked, 3)
}

// Esc closes it while it waits, and the answer then opens nothing. One that
// never comes ends the wait, and what was typed for it isn't sent anywhere.
func TestTheAgentsDontCome(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	step := h.clock()
	h.srv.take()
	h.press("ctrl+b", "C")
	ask := agentsAsked(t, h)
	h.press("esc")
	h.server(protocol.Message{Type: protocol.TypeAgents, ID: ask.ID, Agents: someAgents})
	if h.m.mode != modeTab || h.m.agents != nil {
		t.Fatal("it's open after esc")
	}
	h.press("ctrl+b", "C", "j", "enter", "x")
	step(awaitFor)
	h.update(tabLateMsg{})
	if h.m.mode != modeTab || h.m.agents != nil || !strings.Contains(h.m.notice, agentsLate) {
		t.Errorf("late: mode %v, notice %q", h.m.mode, h.m.notice)
	}
	h.srv.none(t, protocol.TypeKey)
	h.srv.none(t, protocol.TypeNew)
}

// A click picks a row, and one outside closes it.
func TestClickingAnAgent(t *testing.T) {
	h := pickerWindow(t, "1b1")
	open := func() (x, y int) {
		h.press("ctrl+b", "C")
		answerAgents(t, h, someAgents)
		_, x, y = h.m.agentPickerBox()
		return x, y
	}
	x, y := open()
	h.clicked(x+3, y+2)
	if asked := h.srv.last(t, protocol.TypeNew); asked.Agent != "goose" {
		t.Errorf("a click on Goose asked for %+v", asked)
	}
	h = pickerWindow(t, "1b1")
	_, y = open()
	h.clicked(h.m.w-2, y+12)
	if h.m.mode != modeTab {
		t.Error("a click outside left it open")
	}
	h.srv.none(t, protocol.TypeNew)
}

func TestAgentPickerFitsNarrow(t *testing.T) {
	h := pickerWindow(t, "1b1")
	for _, size := range [][2]int{{120, 30}, {60, 20}, {40, 12}} {
		h.resize(size[0], size[1])
		h.press("ctrl+b", "C")
		answerAgents(t, h, someAgents)
		h.press("G")
		lines := h.view()
		if len(lines) > size[1] {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%v: a line %d wide: %q", size, w, ansi.Strip(l))
			}
		}
		h.press("esc")
	}
}

// Enter typed ahead on an agent that can't start stops there: the words after
// it don't move the highlight and start another.
func TestTypedAheadOnAnAgentThatCantStart(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.srv.take()
	h.press("ctrl+b", "C", "j", "j", "enter")
	typeText(h, "check the fix")
	h.press("enter")
	answerAgents(t, h, someAgents)
	h.press("k", "enter") // the rest of it, still being typed
	h.srv.none(t, protocol.TypeNew)
	if h.m.mode != modeAgentPicker || h.m.agents.list.sel != 2 || !strings.Contains(h.m.notice, "Codex can't start") {
		t.Errorf("mode %v, on row %d, notice %q", h.m.mode, h.m.agents.list.sel, h.m.notice)
	}
}

// As the list closes by itself, a key pressed just then isn't for the session
// under it. A server too old to know of agents ends the wait at once.
func TestKeysAsTheAgentsDontCome(t *testing.T) {
	for name, end := range map[string]func(h *harness, step func(time.Duration)){
		"late": func(h *harness, step func(time.Duration)) { step(awaitFor); h.update(tabLateMsg{}) },
		"refused": func(h *harness, _ func(time.Duration)) {
			h.server(protocol.Message{Type: protocol.TypeError, ID: h.m.agents.ask, Text: `unknown message type "agents"`})
		},
	} {
		h := columnWindow(t, BlockTerminal)
		step := h.clock()
		h.srv.take()
		h.press("ctrl+b", "C")
		end(h, step)
		if h.m.agents != nil || !strings.Contains(h.m.notice, agentsLate) {
			t.Errorf("%s: notice %q", name, h.m.notice)
		}
		h.press("j", "enter")
		h.srv.none(t, protocol.TypeKey)
	}
}

// Keys pressed while the window reaches the server again are kept in place.
func TestTheAgentsAcrossAReconnect(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+b", "C")
	h.m.link = linkReconnecting
	h.press("j")
	srv := &fakeServer{}
	h.srv = srv
	h.update(reconnectedMsg{srv: srv})
	if ask := h.srv.last(t, protocol.TypeAgents); ask.ID != h.m.agents.ask {
		t.Fatalf("it asked again with %+v", ask)
	}
	h.press("enter")
	answerAgents(t, h, someAgents)
	if asked := h.srv.last(t, protocol.TypeNew); asked.Agent != "goose" {
		t.Errorf("it asked for %+v", asked)
	}
}

func TestTheWholeOfALongReason(t *testing.T) {
	h := pickerWindow(t, "1b1")
	why := strings.TrimSpace(strings.Repeat("goose.json is wrong here. ", 14)) + " END"
	h.press("ctrl+b", "C")
	answerAgents(t, h, []protocol.AgentChoice{someAgents[0], {ID: "goose", Name: "Goose", Why: why}})
	h.press("j")
	if all := strings.Join(agentLines(t, h), " "); !strings.Contains(all, "END") {
		t.Errorf("it shows %q", all)
	}
	// The highlight stays in view as the window shrinks.
	answerless := h.m.agents
	answerless.rows = append(slices.Clone(someAgents), someAgents...)
	h.press("G")
	h.resize(90, 12)
	h.m.agentPickerBox()
	if l := h.m.agents.list; l.sel >= l.top+h.m.dropShown(8) {
		t.Errorf("row %d is highlighted, showing %d from %d", l.sel, h.m.dropShown(8), l.top)
	}
}
