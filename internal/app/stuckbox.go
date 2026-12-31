package app

// This file is the box about a session that can't go on without the user, for
// those who want one (the whenStuck setting's box). It's InOut's question box
// with g to go there and x to dismiss it, and it takes no key somebody may have
// been typing (see askKey), and gives way to a question a command waits on. While
// they type, read something esc closes or are on another session that's stuck, and
// once they've gone to the session and come away with nothing answered, it's a card.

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
	here, answering := m.here(), false // the user's keys are at a session that's stuck on them
	for _, t := range tabRefs(m.allTabs, m.openSpaceTabs()) {
		answering = answering || t.Stuck != nil && standsFor(t) == here
		// The user has seen it, here or in another window, so it's a card from then on.
		if s := t.Stuck; s != nil && (m.at(t) || t.LookSeen && s.Decision == "" && s.Waits == "") {
			m.boxedNow(t.ID, s.ID)
		}
	}
	if m.mode == modeConfirm && m.confirm.stuck != "" {
		if !slices.ContainsFunc(m.stuckCards(), func(t *protocol.TabInfo) bool {
			return t.ID == m.confirm.stuckTab && t.Stuck.ID == m.confirm.stuck && m.tellsWith(t) == settings.StuckBox && m.boxed[t.ID] != t.Stuck.ID
		}) {
			m.mode, m.confirm = modeTab, nil
		} else if answering { // taken there by something else, so it comes back after
			m.mode, m.confirm = modeTab, nil
		} else if len(m.asks) > 0 { // it has a time limit, and this comes back after it
			m.mode, m.confirm = modeTab, nil
			m.syncAsk()
		}
		return
	}
	if answering || m.escCloses() {
		return // it's a card till then: it would take the answer, or the esc
	}
	if m.mode != modeTab || m.link != linkUp || len(m.asks) > 0 || m.typing() || m.midNote() || m.midSentence() || m.onTheWay() || m.awaiting {
		return
	}
	if t := m.nextStuckBox(); t != nil {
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
	}
}

// nextStuckBox is the session that's to have a box next, nil for none.
func (m *Model) nextStuckBox() *protocol.TabInfo {
	for _, t := range m.stuckCards() {
		if m.tellsWith(t) == settings.StuckBox && m.boxed[t.ID] != t.Stuck.ID {
			return t
		}
	}
	return nil
}

// escCloses reports whether a page or a float is open that esc closes, so that
// an esc pressed as the box comes up would dismiss it unread. In a float with a
// session or a shell in it esc is the program's.
func (m *Model) escCloses() bool {
	if f := m.openScope(); f != nil {
		return f.page(m) != nil || f.noClaude(m) || f.tab == "" // or its program is still to come
	}
	return m.openSpaceFloat() != nil || m.shell.float != nil && m.openTabFloat() == nil
}

// stuckBoxKey is a key once the box takes them.
func (m *Model) stuckBoxKey(k string) tea.Cmd {
	switch k {
	case "g", "x":
		return m.answerWith(k, func() tea.Cmd { return m.answerStuckBox(k) })
	case "esc":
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
