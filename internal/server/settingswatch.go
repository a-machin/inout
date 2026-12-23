package server

import (
	"log"
	"reflect"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// This file is the server taking settings.json again: when a window says it
// saved it, and when the file changed under it, as an edit by hand does.

// checkSettings reads the settings file again if its time or size changed,
// and uses it. A file that isn't JSON or has gone may be one still being
// saved, so nothing is done until it is found the same twice.
func (s *Server) checkSettings() {
	if s.settingsFile == "" {
		return
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	now := stampOf(s.settingsFile)
	if now == s.settingsRead && s.settingsDoubt == nil {
		return
	}
	set, err := settings.Reload(s.settingsFile, s.tabs.cfg())
	if stampOf(s.settingsFile) != now {
		return // being saved: read at the next look
	}
	if gone := now == (fileStamp{}); gone || err != nil {
		if s.settingsDoubt == nil || *s.settingsDoubt != now {
			s.settingsDoubt = &now
			return
		}
	}
	if err != nil {
		log.Printf("server: reading the settings again: %v", err)
	}
	// A window opened while the file was broken has the defaults, so the
	// windows are told even if the server has what the file now says.
	broken := s.settingsDoubt != nil
	s.settingsRead, s.settingsDoubt = now, nil
	s.useSettings(set, nil, broken)
}

// settingsChanged reads the settings file again, after window from said it
// changed it. A file that won't read leaves the settings as they were: the
// window says so itself.
func (s *Server) settingsChanged(from *client) {
	if s.settingsFile == "" {
		return
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	now := stampOf(s.settingsFile)
	set, err := settings.Reload(s.settingsFile, s.tabs.cfg())
	if err != nil {
		log.Printf("server: reading the settings again: %v", err)
		return
	}
	broken := s.settingsDoubt != nil // as in checkSettings
	s.settingsRead, s.settingsDoubt = now, nil
	s.useSettings(set, from, broken)
}

// useSettings makes set the settings of the tabs and the plugins, and tells
// every window but from, so each reads the file too. Nothing is done when
// they're what it has and so is the theme they name, whose own file may have
// changed, unless always. The caller holds settingsMu.
func (s *Server) useSettings(set settings.Settings, from *client, always bool) {
	if !s.changeTheme(set.Theme) && !always && reflect.DeepEqual(s.tabs.cfg(), set) {
		return
	}
	s.tabs.setSettings(set)
	s.tabs.giveEmoji()
	s.host.SetSettings(set)
	for _, w := range s.windows() {
		if w != from {
			w.send(protocol.Message{Type: protocol.TypeSettingsChanged})
		}
	}
}
