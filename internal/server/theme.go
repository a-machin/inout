package server

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// This file is the theme the server has, and everything that runs being told
// when it changes: windows (which read the files themselves), the forum,
// board and improvements, plugins, and programs in tabs that asked their
// terminal. A plugin's panel and a tab's program started later are given it
// as they start.

// computerEvery is how many looks of the ticker there are between asking the
// computer whether it's light when none of the files that say so has changed: a
// minute, as asking can run a program.
const computerEvery = 30

// themeState is what the server knows of the theme besides theme.Current. All
// of it is under settingsMu.
type themeState struct {
	files string // the themes folder's files when last read (see themeStamps)
	doubt string // and when the theme was then found broken, "" for not
	bad   bool   // the theme the settings name, or a pair's other one, couldn't be read
	light bool   // the side of a pair that shows
	// computer is whether the computer was light when last asked, which it's
	// been once asked is set. stamps is the files its settings are in as they
	// were then (see computerStamps), and looks how many looks ago that was.
	computer, asked bool
	stamps          string
	looks           int
}

// themeDir is the folder the person's themes folder is in, "" for none.
func (s *Server) themeDir() string {
	if s.settingsFile == "" {
		return ""
	}
	return filepath.Dir(s.settingsFile)
}

// themeStamps is the name, time and size of each file in the themes folder. All
// of them, as a theme can extend others, and a new one can hide a shipped one.
func (s *Server) themeStamps() string {
	if s.settingsFile == "" {
		return ""
	}
	dir := theme.Files(s.themeDir()).Own
	files, _ := os.ReadDir(dir) // no folder is no files
	var b strings.Builder
	for _, f := range files {
		if at := stampOf(filepath.Join(dir, f.Name())); filepath.Ext(f.Name()) == ".json" {
			fmt.Fprintf(&b, "%s %d %d\n", f.Name(), at.mod.UnixNano(), at.size)
		}
	}
	return b.String()
}

// themeError is why the theme c names can't be read, or either of a pair.
func (s *Server) themeError(c settings.ThemeChoice) error {
	_, err := theme.Load(s.themeDir(), c.For(s.themed.light))
	if err == nil && c.Pair() {
		_, err = theme.Load(s.themeDir(), c.For(!s.themed.light))
	}
	return err
}

// startTheme takes the theme at the start. The window says what's wrong with
// one that can't be read.
func (s *Server) startTheme(c settings.ThemeChoice) {
	s.themed.files = s.themeStamps()
	if c.Pair() {
		s.askComputer()
	}
	r, err := theme.Start(s.themeDir(), c.For(s.themed.light))
	if err != nil {
		log.Printf("server: reading the theme: %v", err)
	}
	s.themed.bad = s.themeError(c) != nil
	theme.Use(r.Theme)
}

// changeTheme takes the theme again, keeping the one it has when that can't
// be read, and reports whether it's another now, in any colour.
func (s *Server) changeTheme(c settings.ThemeChoice) bool {
	if c.Pair() && !s.themed.asked {
		s.askComputer()
	}
	r, err := theme.Load(s.themeDir(), c.For(s.themed.light))
	if s.themed.bad = s.themeError(c) != nil; err != nil {
		log.Printf("server: reading the theme again: %v", err)
		return false
	}
	was := theme.Current()
	theme.Use(r.Theme)
	return r.Theme != was
}

// computerStamps is the time and size of the files the computer's light or dark
// is kept in: one of them changes when that does.
func (s *Server) computerStamps() string {
	var b strings.Builder
	for _, file := range s.computerFiles {
		at := stampOf(file)
		fmt.Fprintf(&b, "%d %d\n", at.mod.UnixNano(), at.size)
	}
	return b.String()
}

// askComputer asks whether the computer is light, and has the pair's side
// follow when that has changed. One that can't say leaves it as it is. The
// caller holds settingsMu, or nothing else is running yet.
func (s *Server) askComputer() {
	s.themed.stamps, s.themed.looks = s.computerStamps(), 0
	light, ok := s.computerLight()
	if !ok || s.themed.asked && light == s.themed.computer {
		return
	}
	s.themed.asked, s.themed.computer, s.themed.light = true, light, light
}

// checkComputer has a light and dark pair follow the computer.
func (s *Server) checkComputer() {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	set := s.tabs.cfg()
	if !set.Theme.Pair() {
		s.themed.asked = false // asked afresh when there's a pair again
		return
	}
	if s.themed.looks++; s.themed.looks < computerEvery && s.computerStamps() == s.themed.stamps {
		return
	}
	was := s.themed.light
	if s.askComputer(); s.themed.light != was {
		s.useSettings(set, nil, true)
	}
}

// showSide has a pair show its light side, or its dark one, until the computer
// next changes: window from's "Toggle light and dark".
func (s *Server) showSide(light bool, from *client) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	set := s.tabs.cfg()
	if !set.Theme.Pair() || s.themed.light == light {
		return
	}
	s.themed.light = light
	s.useSettings(set, from, true)
}

// checkThemes takes the theme again when a file in the themes folder changed.
// One that can't be read may be half saved, so the windows are only told of
// it once it's been the same twice.
func (s *Server) checkThemes() {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	now := s.themeStamps()
	if now == s.themed.files {
		return
	}
	set, wasBad := s.tabs.cfg(), s.themed.bad
	err := s.themeError(set.Theme)
	if s.themeStamps() != now {
		return // being saved: read at the next look
	}
	if err != nil && s.themed.doubt != now {
		s.themed.doubt = now
		return
	}
	s.themed.files, s.themed.doubt = now, ""
	s.useSettings(set, nil, wasBad || err != nil)
}

// themeNow is the theme as programs are told it.
func themeNow() protocol.Theme {
	t := theme.Current()
	return protocol.Theme{Light: theme.IsLight(t), Colours: theme.Names(t)}
}

func themeMessage(t protocol.Theme) protocol.Message {
	data, _ := json.Marshal(t)
	return protocol.Message{Type: protocol.TypeTheme, Data: data}
}

// watchTheme serves a theme-watch call: its connection is told the theme now
// and each time it changes. Colours are no secret, and a tab's program can ask
// before its tab is listed, so who calls isn't checked.
func (c *client) watchTheme() {
	c.srv.themeMu.Lock()
	defer c.srv.themeMu.Unlock()
	c.mu.Lock()
	c.watching, c.themed = true, true
	c.mu.Unlock()
	c.send(themeMessage(themeNow()))
}

// tellTheme tells every program that follows the theme what it is now. Windows
// are told by useSettings.
func (s *Server) tellTheme(wasLight bool) {
	t := themeNow()
	s.host.SetTheme(t.Colours, t.Light)
	s.themeMu.Lock()
	m := themeMessage(t)
	for _, c := range s.clientsNow() {
		c.mu.Lock()
		themed := c.themed
		c.mu.Unlock()
		if themed {
			c.send(m)
		}
	}
	s.themeMu.Unlock()
	if t.Light == wasLight {
		return
	}
	for _, tab := range s.tabs.Listed() {
		if tab.Term != nil {
			tab.Term.ThemeTurned()
		}
	}
}

// lightSide is whether a pair of themes shows its light side.
func (s *Server) lightSide() bool {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	return s.themed.light
}
