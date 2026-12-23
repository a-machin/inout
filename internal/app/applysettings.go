package app

// This file is the window taking its settings: at the start, and again
// after a save or "Reload settings", without a restart.

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/timetext"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// unreadableSettings starts the strip's notice when settings.json won't read.
const unreadableSettings = "settings.json can't be read: "

// applySettings makes s the window's settings. The keymap is built again
// with the plugins' keys, the moves that depend on vim are made again (in
// the lists open now too; a text field picks vim up the next time one
// opens), and the tab is resized when line numbers changed the room it
// has. Everything else reads m.set as it draws, or the clock and the wheel,
// which the window's code asks wherever it is.
func (m *Model) applySettings(s settings.Settings) {
	m.set = s
	timetext.Use(s.Clock)
	wheelstep.Use(func() int { return s.WheelLines })
	m.takeTheme(s.Theme)
	m.rebuildKeymap()
	m.nav = keys.NewNav(s.Vim)
	if m.help != nil {
		m.help.nav = keys.NewNav(s.Vim)
		m.help.lines = nil // the keys in it may have changed
	}
	if m.pins != nil {
		m.pins.nav = keys.NewNav(s.Vim)
	}
	if m.tabHist != nil {
		m.tabHist.nav = keys.NewNav(s.Vim)
	}
	if m.plist != nil {
		m.plist.nav = keys.NewNav(s.Vim)
	}
	if m.settingsPage != nil {
		m.settingsPage.nav = keys.NewNav(s.Vim)
	}
	if m.themes != nil {
		m.themes.nav = keys.NewNav(s.Vim)
	}
	if m.h > 0 {
		m.hideFloatIfTooSmall()
	}
	m.syncShow()
}

// reloadSettings reads settings.json again and applies it, then, when
// tellServer, tells the server, which reloads too and tells the other
// windows. A file that won't read keeps what the window has and says so in
// the strip; the server isn't told, as it would only fail the same way.
func (m *Model) reloadSettings(tellServer bool) error {
	if m.settingsFile == "" {
		return nil
	}
	s, err := settings.Reload(m.settingsFile, m.set)
	if err != nil {
		m.notice = settingsUnreadable(err)
		if m.settingsPage == nil {
			// e only opens the file from the settings page.
			m.notice = strings.TrimSuffix(m.notice, ". e to fix it") + ". Settings then e to fix it"
		}
		m.takeTheme(m.set.Theme) // the computer may have turned light or dark
		return err
	}
	if tellServer && s.Theme.Pair() && !m.set.Theme.Pair() {
		// From one theme: the side that's like it, until the computer says.
		m.light = theme.IsLight(m.theme)
		if m.themes != nil {
			m.light = theme.IsLight(m.themes.base)
		}
	}
	if strings.HasPrefix(m.notice, unreadableSettings) {
		m.notice = ""
	}
	m.applySettings(s)
	m.saySettingsProblems()
	if tellServer {
		m.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	}
	return nil
}

// settingsAgain is reloadSettings for a change the server knows of, with an
// open settings page read again too, so it steps from the file's values.
func (m *Model) settingsAgain() {
	_ = m.reloadSettings(false) // which says it when the file won't read
	if m.settingsPage != nil {
		m.settingsRead()
	}
}

// motionRead reads Reduce motion when motion is "auto" and it hasn't been
// read yet, as when a reload turned motion to "auto".
func (m *Model) motionRead() tea.Cmd {
	if (m.set.Motion == "auto" || m.set.Motion == "") && !m.reduceRead {
		return m.readReduceMotion()
	}
	return nil
}
