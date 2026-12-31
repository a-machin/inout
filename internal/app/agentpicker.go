package app

// This file is the list of agents to start a new session on, dropped from the
// top centre of the tab area by the prefix then C, or from the palette. The
// one a new session here runs is first, and those that can't start are last,
// grey, with why. The server is asked for them each time, so a file just added
// shows. What the user types before they're here is for the list, once they are.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

const (
	agentsAsk  = "agents-"
	agentsLate = "The list of agents didn't come"
)

// agentPicker is the open list. Until its agents are here, typed is what the user
// has pressed and pasted.
type agentPicker struct {
	list  dropList
	ask   string
	at    time.Time
	came  bool
	rows  []protocol.AgentChoice
	typed []tea.Msg
}

// openAgentPicker drops the list and asks for the agents.
func (m *Model) openAgentPicker() {
	m.agents = &agentPicker{list: newDropList(m.set.Vim)}
	m.mode, m.popupShown = modeAgentPicker, false
	m.askAgents()
}

func (m *Model) askAgents() {
	m.agentsSeq++
	p := m.agents
	p.ask, p.at = agentsAsk+strconv.Itoa(m.agentsSeq), m.now()
	m.send(protocol.Message{Type: protocol.TypeAgents, ID: p.ask, Project: m.viewed(), Global: m.viewed() == ""})
}

// closeAgentPicker takes the list down.
func (m *Model) closeAgentPicker() {
	m.agents = nil
	if m.mode == modeAgentPicker {
		m.mode = modeTab
	}
}

// agentsComing reports whether the list is up and its agents aren't here yet.
func (m *Model) agentsComing() bool { return m.agents != nil && !m.agents.came }

// agentsCame is the server's answer to ask.
func (m *Model) agentsCame(ask string, rows []protocol.AgentChoice) {
	if m.agentsComing() && m.agents.ask == ask {
		m.agents.rows, m.agents.came = rows, true
	}
}

// agentsTyped does what the user typed before the agents were here, now they are.
// Enter on one that can't start ends it: the rest was for a session there
// isn't, and as keys for the list could start another.
func (m *Model) agentsTyped() tea.Cmd {
	typed := m.agents.typed
	m.agents.typed = nil
	var cmds []tea.Cmd
	for i, msg := range typed {
		cmds = append(cmds, m.replay(msg))
		if keyName(msg) == "enter" && m.mode == modeAgentPicker {
			m.stopTyping(m.notice)
			m.lose(typedChars(typed[i+1:]...))
			break
		}
	}
	return tea.Batch(cmds...)
}

// keepForAgents keeps msg, a key or a paste, until the agents are here, and
// reports whether it did. Esc closes the list instead, until the user has picked.
func (m *Model) keepForAgents(msg tea.Msg) bool {
	if m.mode != modeAgentPicker || !m.agentsComing() {
		return false
	}
	p := m.agents
	picked := slices.ContainsFunc(p.typed, func(msg tea.Msg) bool { return keyName(msg) == "enter" })
	if keyName(msg) == "esc" && !picked {
		m.closeAgentPicker()
		return true
	}
	p.typed = append(p.typed, msg)
	return true
}

// keyName is the key msg is, "" for anything else.
func keyName(msg tea.Msg) string {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		return k.String()
	}
	return ""
}

// agentsGiveUp closes a list whose agents never came. What was typed for it
// goes nowhere, and neither does what the user types as it closes.
func (m *Model) agentsGiveUp() {
	m.lose(typedChars(m.agents.typed...))
	m.closeAgentPicker()
	m.stopTyping(agentsLate)
}

// agentsRefused is the server answering ask with an error, as one too old to
// know of agents does. It reports whether that was the list's.
func (m *Model) agentsRefused(ask string) bool {
	if !m.agentsComing() || m.agents.ask != ask {
		return false
	}
	m.agentsGiveUp()
	return true
}

func (m *Model) agentPickerClamp() {
	if p := m.agents; p != nil {
		p.list.clamp(len(p.rows), m.dropShown(len(p.rows)))
	}
}

// agentPickerKey is a key while the list shows.
func (m *Model) agentPickerKey(k string) {
	p := m.agents
	m.dropKey(&p.list, k, len(p.rows), keys.NewAgentTab, m.pickAgent, m.closeAgentPicker)
	m.agentPickerClamp()
}

// agentPickerClick is a click while the list shows.
func (m *Model) agentPickerClick(x, y int) {
	box, bx, by := m.agentPickerBox()
	m.dropClick(&m.agents.list, box, bx, by, x, y, len(m.agents.rows), m.pickAgent, m.closeAgentPicker)
}

// pickAgent starts a session on row i's agent, where a new tab goes. One that
// can't start says why, and the list stays.
func (m *Model) pickAgent(i int) {
	if i < 0 || i >= len(m.agents.rows) {
		return
	}
	a := m.agents.rows[i]
	if a.Why != "" {
		m.notice = a.Why
		if a.Why == notInstalled {
			m.notice = a.Name + " can't start: " + a.Why
		}
		return
	}
	m.closeAgentPicker()
	kind := "agent"
	if a.ID == "claude" {
		kind = "claude"
	}
	m.askNewTab(protocol.Message{Kind: kind, Agent: a.ID})
}

// notInstalled is the one Why that doesn't say which agent it's about.
const notInstalled = "not installed"

// agentPickerBox draws the list, and where its top left goes. Under it is the
// whole of why the highlighted one can't start, when its row has no room for
// it, or how to have more agents when only one can start.
func (m *Model) agentPickerBox() (box string, x, y int) {
	p := m.agents
	if p == nil {
		return "", 0, 0
	}
	t := m.theme
	inner, ok := m.dropInner()
	if !ok {
		return "", 0, 0
	}
	m.agentPickerClamp() // the window may have shrunk
	base := lipgloss.NewStyle().Background(t.Raised)
	shown := m.dropShown(len(p.rows))
	end := min(p.list.top+shown, len(p.rows))
	under, starts := "", 0
	for _, a := range p.rows {
		if a.Why == "" {
			starts++
		}
	}
	var rows []string
	for i := p.list.top; i < end; i++ {
		a := p.rows[i]
		bg := base
		if i == p.list.sel {
			bg = lipgloss.NewStyle().Background(t.Selected)
		}
		fg, after := t.Text, ""
		if a.Default {
			after = "  default"
		}
		if a.Why != "" {
			fg, after = t.Muted, after+"  "+cleanLine(a.Why)
		}
		row := bg.Foreground(fg).Render(" "+cleanLine(a.Name)) + bg.Foreground(t.Muted).Render(after)
		if i == p.list.sel && ansi.StringWidth(row) > inner {
			under = cleanWhole(a.Why)
		}
		rows = append(rows, fitStyled(ansi.Truncate(row, inner, "…"), inner, bg))
	}
	switch {
	case !p.came:
		under = "Looking for your agents…"
	case under == "" && starts <= 1:
		under = "Your own go in " + folder(paths.Agents(), m.home, inner)
	}
	_, tabH := m.tabArea()
	for _, l := range wrapTo(under, inner-1, tabH-2-len(rows)) {
		rows = append(rows, fitStyled(base.Foreground(t.Muted).Render(" "+strings.TrimSpace(l)), inner, base))
	}
	return m.dropBox(" New session on ", inner, rows)
}
