package app

// This file is the window taking its settings: at the start, and again
// after a save or "Reload settings", without a restart.

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// unreadableSettings starts the strip's notice when settings.json won't read.
const unreadableSettings = "settings.json can't be read: "

// applySettings makes s the window's settings. The keymap is built again
// with the plugins' keys, the moves that depend on vim are made again (in
// the lists open now too; a text field picks vim up the next time one
// opens), and the tab is resized when the top bar or the bar's width
// changed the room it has. Everything else reads m.set as it draws.
func (m *Model) applySettings(s settings.Settings) {
	barW := m.fullBarWidth()
	m.set = s
	m.rebuildKeymap()
	m.nav = keys.NewNav(s.Vim)
	if m.help != nil {
		m.help.nav = keys.NewNav(s.Vim)
	}
	if m.pins != nil {
		m.pins.nav = keys.NewNav(s.Vim)
	}
	if m.notes != nil {
		m.notes.nav = keys.NewNav(s.Vim)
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
	if m.winH > 0 {
		m.h = m.winH - m.topRows()
		m.hideFloatIfTooSmall()
		m.hideHarnessIfTooSmall()
	}
	if m.fullBarWidth() != barW {
		m.stopSlide() // the slide was to the old width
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
	s, err := settings.Load(m.settingsFile)
	if err != nil {
		m.notice = settingsUnreadable(err)
		if m.settingsPage == nil {
			// e only opens the file from the settings page.
			m.notice = strings.TrimSuffix(m.notice, ". e to fix it") + ". Settings then e to fix it"
		}
		return err
	}
	if strings.HasPrefix(m.notice, unreadableSettings) {
		m.notice = ""
	}
	m.applySettings(s)
	if tellServer {
		m.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	}
	return nil
}

// motionRead reads Reduce motion when motion is "auto" and it hasn't been
// read yet, as when a reload turned motion to "auto".
func (m *Model) motionRead() tea.Cmd {
	if (m.set.Motion == "auto" || m.set.Motion == "") && !m.reduceRead {
		return m.readReduceMotion()
	}
	return nil
}
