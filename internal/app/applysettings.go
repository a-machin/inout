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
// opens), and the tab is resized when line numbers changed the room it
// has. Everything else reads m.set as it draws.
func (m *Model) applySettings(s settings.Settings) {
	m.set = s
	m.takeTheme(s.Theme)
	m.rebuildKeymap()
	m.nav = keys.NewNav(s.Vim)
	if m.help != nil {
		m.help.nav = keys.NewNav(s.Vim)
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
// tellServer, tells the server, which reloads too and tells the other windows.
func (m *Model) reloadSettings(tellServer bool) error {
	m.files, m.filesTaken = readFiles(m.settingsFile, m.themeDir()), true
	if err := m.settingsFromFiles(m.set); err != nil {
		return err
	}
	if tellServer {
		m.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	}
	return nil
}

// settingsFromFiles applies what the copy of settings.json has. A file that
// won't read leaves was, and that's said in the strip; the server isn't told,
// as it would only fail the same way.
func (m *Model) settingsFromFiles(was settings.Settings) error {
	s, err := m.files.settings.Settings(was)
	if err != nil {
		m.applySettings(was) // not a change that couldn't be saved
		m.setOnDisk = was
		m.sayUnreadable(err)
		return err
	}
	m.takeSettings(s)
	m.setOnDisk = s
	return nil
}

// takeSettings applies s, read from a file with nothing wrong as a whole.
func (m *Model) takeSettings(s settings.Settings) {
	if strings.HasPrefix(m.notice, unreadableSettings) {
		m.notice = ""
	}
	m.applySettings(s)
	m.saySettingsProblems()
}

// sayUnreadable says in the strip why settings.json won't read.
func (m *Model) sayUnreadable(err error) {
	m.notice = settingsUnreadable(err)
	if m.settingsPage == nil {
		// e only opens the file from the settings page.
		m.notice = strings.TrimSuffix(m.notice, ". e to fix it") + ". Settings then e to fix it"
	}
}

// sideIs is the server saying whether the computer is light.
func (m *Model) sideIs(light bool) {
	if light == m.light {
		return
	}
	if m.light = light; m.set.Theme.Pair() {
		m.takeTheme(m.set.Theme)
		m.saySettingsProblems()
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
