package server

import (
	"log"
	"reflect"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/spend"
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
	now, files := stampOf(s.settingsFile), s.themeStamps()
	set, err := settings.Reload(s.settingsFile, s.tabs.cfg())
	if err != nil {
		log.Printf("server: reading the settings again: %v", err)
		s.settingsDoubt = &now // half saved, maybe: the ticker reads it again, and tells every window
		return
	}
	broken := s.settingsDoubt != nil // as in checkSettings
	s.settingsRead, s.settingsDoubt = now, nil
	s.themed.files, s.themed.doubt = files, "" // read again below
	s.useSettings(set, from, broken)
}

// useSettings makes set the settings of the tabs and the plugins, and tells
// every window but from, so each reads the file too. Nothing is done when
// they're what it has and so is the theme they name, whose own file may have
// changed, and what's wrong with it, which the windows say, unless always. The caller holds settingsMu.
func (s *Server) useSettings(set settings.Settings, from *client, always bool) {
	light, wasLight := s.themed.light, theme.IsLight(theme.Current())
	wrong, paired := s.themed.wrong, set.Theme.Pair() && !s.tabs.cfg().Theme.Pair()
	recoloured := s.changeTheme(set.Theme)
	if !recoloured && !always && s.themed.wrong == wrong && reflect.DeepEqual(s.tabs.cfg(), set) {
		// Two windows can save at once: the first one's message then found
		// what the second wrote, and the first wasn't told, as it was its own.
		// Which of the two messages comes first isn't known, so both are told.
		if w := s.notTold; w != nil && from != nil && w != from && time.Since(s.notToldAt) < infoEvery {
			for _, w := range []*client{w, from} {
				w.send(protocol.Message{Type: protocol.TypeSettingsChanged, Light: s.themed.light})
			}
		}
		if from != nil {
			s.notTold, s.notToldAt = from, time.Now()
		}
		return
	}
	if s.themed.light != light || paired {
		from = nil // it doesn't know which side of the pair it's on
	}
	s.notTold, s.notToldAt = from, time.Now()
	clicksOn := set.Notifications.Click && !s.tabs.cfg().Notifications.Click
	shared := s.tabs.cfg().ShareTools
	s.tabs.setSettings(set)
	if clicksOn {
		s.tryClick(set)
	}
	if set.ShareTools != shared {
		s.shareToolsChanged(set.ShareTools)
	}
	s.tabs.giveEmoji()
	s.spend.Set(spend.Level(set.TokenUse))
	s.host.SetSettings(set)
	for _, w := range s.windows() {
		if w != from {
			w.send(protocol.Message{Type: protocol.TypeSettingsChanged, Light: s.themed.light})
		}
	}
	if recoloured {
		s.tellTheme(wasLight)
	}
}
