package app

// This file is the line that says it's a good moment to get up. The server says
// when (internal/server/goodmoment.go). It takes only the empty part of the
// bottom bar, so nothing gives way to it, and goes at the next key or click. It
// has no timer: how long it has been moves on with the working tick.

import (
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
// a button that stops it for today. The window knows sooner than the server when something needs the user.
func (m *Model) momentLine(room int) string {
	if m.moment == nil || m.barToItself() || m.waiting() > 0 || m.waitingOutside().n > 0 {
		return ""
	}
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	quiet := m.now().Sub(time.Unix(m.moment.Since, 0))
	whole := "Nothing has needed you for " + plural(int(quiet/time.Minute), "minute") + ". " + momentShort + hintSep + momentStop
	for _, text := range []string{whole, momentShort} {
		if ansi.StringWidth(text) <= room {
			return muted.Render(text)
		}
	}
	return ""
}
