package app

// This file is the bottom bar's red line for a session with a command that's
// starting programs without end, its keys, and stopping what it started. The
// server does the counting (TabInfo.Runaway), and nothing here starts a
// program: by then the computer may not be able to.

import (
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// runaway is what to warn of: the tabs the programs are in, or may be in, none
// when that can't be told.
type runaway struct {
	protocol.Runaway
	tabs []protocol.TabInfo
}

// runaway is the warning that's up, the one with the most programs of several.
// It's looked for in every project, with focus mode on too, as it can stop all
// of them from starting anything.
func (m *Model) runaway() (runaway, bool) {
	var most runaway
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.floats, m.panelTabs} {
		for _, t := range list {
			switch r := t.Runaway; {
			case r == nil:
			case r.Folder != "" && r.Folder == most.Folder:
				most.tabs = append(most.tabs, t)
			case r.Programs > most.Programs:
				most = runaway{*r, []protocol.TabInfo{t}}
			}
		}
	}
	if m.stray != nil && most.Programs == 0 { // one in a session can be seen to
		most = runaway{Runaway: *m.stray}
	}
	return most, most.Programs > 0
}

// next is the tab the key goes to: the first of its tabs that the user isn't
// on, "" for none. A plugin's panel is beside its tab, not a place of its own.
func (r runaway) next(here string) string {
	for _, t := range r.tabs {
		if t.PanelOf == "" && standsFor(&t) != here {
			return standsFor(&t)
		}
	}
	return ""
}

// names is its tabs, for a line: both of two, and how many more there are.
func (r runaway) names(m *Model) string {
	name := func(i, width int) string {
		return ansi.Truncate(cleanWhole(sessionName(m.projects, r.tabs[i])), width, "…")
	}
	switch n := len(r.tabs); n {
	case 1:
		return name(0, 32)
	case 2:
		return name(0, 20) + " or " + name(1, 20)
	default:
		return name(0, 20) + ", " + name(1, 20) + " or " + strconv.Itoa(n-2) + " more"
	}
}

// runawayLine is the red line, "" for none.
func (m *Model) runawayLine() string {
	r, ok := m.runaway()
	if !ok {
		return ""
	}
	// The names last, as that's what goes when there's little room.
	text := "✗ " + strconv.Itoa(r.Programs) + " programs running in "
	switch {
	case len(r.tabs) == 0:
		text += filepath.Base(cleanWhole(r.Folder))
		if c := cleanWhole(r.Command); c != "" {
			text += ": " + c
		}
		return lipgloss.NewStyle().Foreground(m.theme.Red).Bold(true).Render(text)
	case r.Folder != "":
		text += filepath.Base(cleanWhole(r.Folder)) + ", maybe from "
	}
	return lipgloss.NewStyle().Foreground(m.theme.Red).Bold(true).Render(text + r.names(m))
}

// runawayHints are the red line's keys: to go there, unless the user is, and
// to stop them when it's known which command they're from.
func (m *Model) runawayHints() []Hint {
	r, ok := m.runaway()
	if !ok {
		return nil
	}
	var hs []Hint
	if k := m.rowKey(keys.GoToNeedsYou); k != "" && r.next(m.here()) != "" {
		hs = append(hs, Hint{Key: k, Label: "go there", Action: keys.GoToNeedsYou})
	}
	if k := m.rowKey(keys.StopPrograms); k != "" && r.Stop != "" {
		hs = append(hs, Hint{Key: k, Label: "stop them", Action: keys.StopPrograms})
	}
	return hs
}

// askStopPrograms asks whether to stop the runaway's command, by its name. The
// yes is for that one: the server stops no other for it.
func (m *Model) askStopPrograms() {
	r, ok := m.runaway()
	switch {
	case !ok:
		m.notice = "No session has too many programs running"
		return
	case r.Folder != "":
		m.notice = "InOut can't tell which session they're from, so it can't stop them"
		return
	case r.Stop == "":
		m.notice = "InOut can't tell which command they're from. Go there and press ctrl+c"
		return
	}
	t := r.tabs[0]
	what := "The command, whose name can't be told as its first program has gone,"
	if c := cleanWhole(r.Command); c != "" {
		what = "\"" + c + "\""
	}
	stays := "The shell"
	if hasClaude(t) {
		stays = "Its Claude"
	} else if startedAgent(t) {
		stays = "Its agent"
	}
	name := cleanWhole(sessionName(m.projects, t))
	m.ask("Stop what "+name+" is running?", what+" ends, with everything it started. "+strconv.Itoa(r.Programs)+" programs are running there. "+stays+" carries on.", "stop them", "not now", func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeStopPrograms, Tab: t.ID, Text: r.Stop})
		return nil
	})
}

// terminalNotice asks the terminal to show text as a desktop notification.
// One that can't ignores it.
func terminalNotice(text string) string {
	return ansi.Notify(strings.TrimSpace(cleanWhole(text)))
}
