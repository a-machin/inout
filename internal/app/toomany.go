package app

// This file is the bottom bar's red line for a session with a command that's
// starting programs without end, its keys, and stopping what it started. The
// server does the counting (TabInfo.Programs), and nothing here starts a
// program: by then the computer may not be able to.

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// runaway is the tab with too many programs, the one with the most of several.
// It's looked for in every project, with focus mode on too, as it can stop all
// of them from starting anything.
func (m *Model) runaway() (protocol.TabInfo, bool) {
	var most protocol.TabInfo
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.floats, m.panelTabs} {
		for _, t := range list {
			if t.Programs > most.Programs {
				most = t
			}
		}
	}
	return most, most.Programs > 0
}

// runawayTab is the tab the user goes to for t: a plugin's panel is beside its
// tab, not a place of its own.
func runawayTab(t *protocol.TabInfo) string {
	if t.PanelOf != "" {
		return ""
	}
	return standsFor(t)
}

// runawayLine is the red line, "" for none.
func (m *Model) runawayLine() string {
	t, ok := m.runaway()
	if !ok {
		return ""
	}
	name := ansi.Truncate(cleanWhole(sessionName(m.projects, t)), 32, "…")
	// The name last, as that's what goes when there's little room.
	return lipgloss.NewStyle().Foreground(m.theme.Red).Bold(true).Render("✗ " + strconv.Itoa(t.Programs) + " programs running in " + name)
}

// runawayHints are the red line's keys: to go there, unless the user is, and
// to stop them.
func (m *Model) runawayHints() []Hint {
	t, ok := m.runaway()
	if !ok {
		return nil
	}
	var hs []Hint
	if k := m.rowKey(keys.GoToNeedsYou); k != "" && runawayTab(&t) != "" && m.here() != runawayTab(&t) {
		hs = append(hs, Hint{Key: k, Label: "go there", Action: keys.GoToNeedsYou})
	}
	if k := m.rowKey(keys.StopPrograms); k != "" {
		hs = append(hs, Hint{Key: k, Label: "stop them", Action: keys.StopPrograms})
	}
	return hs
}

// askStopPrograms asks whether to stop what the runaway's command started.
func (m *Model) askStopPrograms() {
	t, ok := m.runaway()
	if !ok {
		m.notice = "No session has too many programs running"
		return
	}
	stays := "Everything started in its shell ends, as with ctrl+c. The shell carries on."
	if hasClaude(t) {
		stays = "The command ends with everything it started. Its Claude carries on."
	} else if startedAgent(t) {
		stays = "The command ends with everything it started. Its agent carries on."
	}
	name := cleanWhole(sessionName(m.projects, t))
	m.ask("Stop what "+name+" is running?", "It has "+strconv.Itoa(t.Programs)+" programs running. "+stays, "stop them", "not now", func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeStopPrograms, Tab: t.ID})
		return nil
	})
}

// terminalNotice asks the terminal to show text as a desktop notification.
// One that can't ignores it.
func terminalNotice(text string) string {
	return ansi.Notify(strings.TrimSpace(cleanWhole(text)))
}
