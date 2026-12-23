package server

import (
	"log"
	"reflect"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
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
	if now == s.settingsRead {
		return
	}
	set, err := settings.Reload(s.settingsFile, s.tabs.cfg())
	if gone := now == (fileStamp{}); gone || err != nil {
		if s.settingsDoubt == nil || *s.settingsDoubt != now {
			s.settingsDoubt = &now
			return
		}
	}
	if err != nil {
		log.Printf("server: reading the settings again: %v", err)
	}
	s.settingsRead, s.settingsDoubt = now, nil
	s.useSettings(set, nil)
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
	s.settingsRead, s.settingsDoubt = now, nil
	s.useSettings(set, from)
}

// useSettings makes set the settings of the tabs and the plugins, and tells
// every window but from, so each reads the file too. Nothing is done when
// they're what it has. The caller holds settingsMu.
func (s *Server) useSettings(set settings.Settings, from *client) {
	if reflect.DeepEqual(s.tabs.cfg(), set) {
		return
	}
	s.tabs.setSettings(set)
	s.tabs.giveEmoji()
	theme.Use(set.Theme)
	s.host.SetSettings(set)
	for _, w := range s.windows() {
		if w != from {
			w.send(protocol.Message{Type: protocol.TypeSettingsChanged})
		}
	}
}
