package app

// This file is the box about a session that can't go on without the user, for
// those who want one (the whenStuck setting's box). It's InOut's question box
// with g to go there and x to dismiss it, and it takes no key somebody may have
// been typing (see askKey). While they type, and once they've gone to the
// session and come away with nothing answered, it's a card.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// syncStuckBox shows the box of the session stuck longest that is to have one,
// when nothing else is up and the user isn't typing, and takes down one whose
// session is stuck on it no longer, is being looked at or has another way of
// saying so. It runs after every update.
func (m *Model) syncStuckBox() {
	for _, t := range tabRefs(m.allTabs, m.openSpaceTabs()) {
		if t.Stuck != nil && m.at(t) {
			m.boxedNow(t.ID, t.Stuck.ID) // the user has seen it, so it's a card from then on
		}
	}
	if m.mode == modeConfirm && m.confirm.stuck != "" {
		if !slices.ContainsFunc(m.stuckCards(), func(t *protocol.TabInfo) bool {
			return t.ID == m.confirm.stuckTab && t.Stuck.ID == m.confirm.stuck && m.tellsWith(t) == settings.StuckBox
		}) {
			m.mode, m.confirm = modeTab, nil
		}
		return
	}
	if _, reading := m.shell.float.(*decidesFloat); reading {
		return // the esc that closes the sliders mustn't dismiss it
	}
	if m.mode != modeTab || m.link != linkUp || len(m.asks) > 0 || m.typing() || m.midNote() || m.midSentence() || m.onTheWay() || m.awaiting {
		return
	}
	for _, t := range m.stuckCards() {
		if m.tellsWith(t) != settings.StuckBox || m.boxed[t.ID] == t.Stuck.ID {
			continue
		}
		body := []string{stuckReason(t.Stuck)}
		if also := stuckAlso(t.Stuck); also != "" {
			body = append(body, also)
		}
		if a := accountOf(*t); a.Summary != "" {
			body = append(body, "", cleanWhole(a.Summary))
		}
		name := cleanWhole(m.whoOf(*t))
		if t.ProjectID != "" && harnessWord(m.projects, *t) == "" {
			name += " · " + cleanWhole(m.projectName(t.ProjectID))
		}
		m.ask(name, strings.Join(body, "\n"), "go to the session", "dismiss it", nil)
		m.confirm.asked, m.confirm.stuck, m.confirm.stuckTab, m.confirm.opened = "stuck", t.Stuck.ID, t.ID, m.now()
		return
	}
}

// stuckBoxKey is a key once the box takes them.
func (m *Model) stuckBoxKey(k string) tea.Cmd {
	switch k {
	case "g":
		return m.answerStuckBox("g")
	case "x", "esc":
		return m.answerStuckBox("x")
	default:
		m.askTyped() // the start of a word
	}
	return nil
}

// answerStuckBox goes to the box's session or dismisses it.
func (m *Model) answerStuckBox(k string) tea.Cmd {
	c := m.confirm
	m.mode, m.confirm = modeTab, nil
	if k != "g" {
		m.send(protocol.Message{Type: protocol.TypeStuckDismiss, Tab: c.stuckTab, Name: c.stuck})
	}
	m.boxedNow(c.stuckTab, c.stuck) // so it isn't up again before the server has answered
	if k != "g" {
		return nil
	}
	return m.awayFromHere(func() tea.Cmd { return m.goToWaitingTab(c.stuckTab) })
}

// boxedNow notes that tab's question id has had its box.
func (m *Model) boxedNow(tab, id string) {
	if m.boxed == nil {
		m.boxed = map[string]string{}
	}
	m.boxed[tab] = id
}
