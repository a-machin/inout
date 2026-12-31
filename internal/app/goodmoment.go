package app

// This file is the line that says it's a good moment to get up. The server says
// when (internal/server/goodmoment.go). It takes the empty part of the
// bottom bar, and only keys give way to it (momentHints), and goes at the next key or click. It
// has no timer: how long it has been moves on with the working tick.

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// momentsStopped is what the bottom bar says once it's stopped for today.
const momentsStopped = "It won't say when to get up again today"

// momentShort is the line where there's no room for all of it.
const momentShort = "A good moment to get up"

// momentStop is what a click on it does.
const momentStop = "stop for today"

const momentShortest = momentShort + hintSep + momentStop

// momentShows is whether the line is up, where there's room for it. The window
// knows sooner than the server when something needs the user.
func (m *Model) momentShows() bool {
	return m.moment != nil && !m.barToItself() && m.waiting() == 0 && m.waitingOutside().n == 0
}

// momentHints is hs as they are beside the line: where the two don't fit, only the
// key that lists all the others. They're back at the next key, when the line goes.
func (m *Model) momentHints(hs []Hint) []Hint {
	if m.shell.float != nil || m.mode != modeTab || fromProgram(hs) || !m.momentShows() {
		return hs
	}
	lead, _ := m.barLead()
	at := slices.IndexFunc(hs, func(h Hint) bool { return h.Press == m.keymap.Prefix() })
	if at < 0 || lead != "" {
		return hs
	}
	sh := m.shellLayout()
	fits := func(hs []Hint) bool {
		used := hintsWidth(hs)
		if c := m.barCounts(sh.Bar.W - used - 2); c.text != "" {
			used += ansi.StringWidth(c.text) + 2
		}
		label := 0
		if !sh.Columns() && sh.Top.H == 0 {
			label = ansi.StringWidth(appLabel)
		}
		if badges, _ := m.badgesFitting(sh.Bar.W - used - 4 - label); badges != "" {
			label += ansi.StringWidth(badges) + 2
		}
		return ansi.StringWidth(momentShortest) <= sh.Bar.W-used-label-4
	}
	if few := hs[at : at+1]; !fits(hs) && fits(few) {
		return few
	}
	return hs
}

// momentTouched takes the line away after a key, a click, a paste or the wheel.
func (m *Model) momentTouched(msg tea.Msg) {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseWheelMsg, tea.PasteMsg:
		m.moment = nil
	}
}

// stopMoments has it say nothing more today, in any window.
func (m *Model) stopMoments() {
	if m.link != linkUp {
		m.notice = focusNoServer
		return
	}
	m.moment, m.notice = nil, momentsStopped
	m.send(protocol.Message{Type: protocol.TypeGoodMoment})
}

// momentLine is the line as it fits in room columns, "" for none. All of it is
// a button that stops it for today.
func (m *Model) momentLine(room int) string {
	if !m.momentShows() {
		return ""
	}
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	quiet := m.now().Sub(time.Unix(m.moment.Since, 0))
	short := momentShortest
	for _, text := range []string{"Nothing has needed you for " + plural(int(quiet/time.Minute), "minute") + ". " + short, short} {
		if ansi.StringWidth(text) <= room {
			return muted.Render(text)
		}
	}
	return ""
}
