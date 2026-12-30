package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/setupfile"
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

// sideWait is how long the server's start waits for the computer's answer.
const sideWait = time.Second

// themeState is what the server knows of the theme besides theme.Current. All
// of it is under settingsMu.
type themeState struct {
	files string // the themes folder's files when last read (see themeStamps)
	doubt string // and when the theme was then found broken, "" for not
	wrong string // what's wrong with the theme, or a pair's other one, "" for nothing
	light bool   // the side of a pair that shows
	// computer is whether the computer was light when last asked, which it's
	// been once asked is set. stamps is the files its settings are in as they
	// were then (see computerStamps), and looks how many looks ago that was.
	computer, asked bool
	asking          bool // an answer is still to come
	// kept is the side the last server showed, and what the computer was then,
	// until the computer's first answer. turned is a side picked since then.
	kept   *savedSide
	turned bool
	stamps string
	looks  int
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

// themeWrong is what's wrong with the theme c names, or either of a pair, what
// didn't stop it included, and the error when one can't be read.
func (s *Server) themeWrong(c settings.ThemeChoice) (wrong string, err error) {
	ids := []string{c.For(s.themed.light)}
	if c.Pair() {
		ids = append(ids, c.For(!s.themed.light))
	}
	for _, id := range ids {
		r, bad := theme.Load(s.themeDir(), id)
		if bad != nil {
			wrong += bad.Error() + "\n"
			err = errors.Join(err, bad)
		}
		for _, w := range r.Warnings {
			wrong += w.Error() + "\n"
		}
	}
	return wrong, err
}

// startTheme takes the theme at the start. The window says what's wrong with
// one that can't be read.
func (s *Server) startTheme(c settings.ThemeChoice) {
	s.themed.files = s.themeStamps()
	if c.Pair() {
		s.startSide()
	}
	r, err := theme.Start(s.themeDir(), c.For(s.themed.light))
	if err != nil {
		log.Printf("server: reading the theme: %s", setupfile.FileWhy(s.themeDir(), "theme", c.For(s.themed.light), err))
	}
	s.themed.wrong, _ = s.themeWrong(c)
	theme.Use(r.Theme)
}

// changeTheme takes the theme again, keeping the one it has when that can't
// be read, and reports whether it's another now, in any colour.
func (s *Server) changeTheme(c settings.ThemeChoice) bool {
	if c.Pair() && !s.tabs.cfg().Theme.Pair() {
		// From one theme: the side that's like it, until the computer says.
		s.themed.light = theme.IsLight(theme.Current())
		s.saveSide()
	}
	switch {
	case !c.Pair():
		// Asked afresh when there's a pair again.
		s.themed.asked, s.themed.kept, s.themed.turned = false, nil, false
	case !s.themed.asked && !s.themed.asking:
		s.themed.stamps, s.themed.looks, s.themed.asking = s.computerStamps(), 0, true
		s.goAskComputer()
	}
	r, err := theme.Load(s.themeDir(), c.For(s.themed.light))
	if s.themed.wrong, _ = s.themeWrong(c); err != nil {
		log.Printf("server: reading the theme again: %s", setupfile.FileWhy(s.themeDir(), "theme", c.For(s.themed.light), err))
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

// sideFile is where the side of a pair that shows is kept over a restart, with
// what the computer was then: "Toggle light and dark" lasts until that changes.
func sideFile() string { return filepath.Join(paths.StateDir(), "theme-side.json") }

type savedSide struct {
	Computer *bool `json:"computer,omitempty"` // nil when it had never answered
	Light    bool  `json:"light"`
	Turned   bool  `json:"turned,omitempty"` // by a toggle, before it had
}

func (s *Server) saveSide() {
	side := savedSide{Light: s.themed.light, Turned: s.themed.turned}
	if s.themed.asked {
		side.Computer = &s.themed.computer
	}
	data, _ := json.Marshal(side)
	if err := os.WriteFile(sideFile(), data, 0o600); err != nil {
		log.Printf("server: keeping which theme of the pair shows: %v", err)
	}
}

// computerSaid takes the computer's answer, and reports whether it's another
// than it was. "Toggle light and dark" stands when the computer is what it was
// then, also when this is its first answer since the start. The caller holds settingsMu, or nothing else is running yet.
func (s *Server) computerSaid(light bool) bool {
	if s.themed.asked && light == s.themed.computer {
		return false
	}
	switch kept := s.themed.kept; {
	case s.themed.asked:
		s.themed.light = light
	case s.themed.turned: // while waiting for this answer
	case kept != nil && kept.Computer != nil && *kept.Computer == light:
		s.themed.light = kept.Light
	default:
		s.themed.light = light
	}
	s.themed.asked, s.themed.computer = true, light
	s.themed.kept, s.themed.turned = nil, false
	return true
}

// startSide finds which side of a pair to start with. A computer slow to
// answer isn't waited for: the side is the last one shown, or dark, until the
// ticker has asked.
func (s *Server) startSide() {
	s.themed.stamps = s.computerStamps()
	var was savedSide
	if data, err := os.ReadFile(sideFile()); err == nil && json.Unmarshal(data, &was) == nil {
		s.themed.kept, s.themed.turned, s.themed.light = &was, was.Turned, was.Light
	}
	type answer struct{ light, ok bool }
	said := make(chan answer, 1)
	go func() {
		light, ok := s.computerLight()
		said <- answer{light, ok}
	}()
	select {
	case a := <-said:
		if a.ok {
			s.computerSaid(a.light)
			s.saveSide() // a toggle from before the computer changed is over for good
		} else {
			s.themed.looks = computerEvery // it may only be starting: at the first look
		}
	case <-time.After(sideWait):
		s.themed.looks = computerEvery // at its first look
	}
}

// computerDue reports whether to ask the computer again, for a light and dark
// pair to follow it, and if so has askComputer to be called.
func (s *Server) computerDue() bool {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	if !s.tabs.cfg().Theme.Pair() || s.themed.asking {
		return false
	}
	now := s.computerStamps()
	if s.themed.looks++; s.themed.looks < computerEvery && now == s.themed.stamps {
		return false
	}
	s.themed.stamps, s.themed.looks, s.themed.asking = now, 0, true
	return true
}

// askComputer has a pair follow the computer. Asking can take seconds, so
// nothing is held meanwhile.
func (s *Server) askComputer() {
	light, ok := s.computerLight()
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	s.themed.asking = false
	set, was := s.tabs.cfg(), s.themed.light
	if !ok || !set.Theme.Pair() || !s.computerSaid(light) {
		return
	}
	s.saveSide()
	if s.themed.light != was {
		s.useSettings(set, nil, true)
	}
}

// goAskComputer is askComputer on its own, ending with the server.
func (s *Server) goAskComputer() {
	if !s.begin() {
		return
	}
	go func() {
		defer s.wg.Done()
		s.askComputer()
	}()
}

// showSide has a pair show its light side, or its dark one, until the computer
// next changes: window from's "Toggle light and dark", its message id. That
// window is answered with the side that shows, as another may be turning it
// over at the same moment.
func (s *Server) showSide(light bool, id string, from *client) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	s.sideTo(light, from)
	from.send(protocol.Message{Type: protocol.TypeThemeSide, ID: id, Light: s.themed.light})
}

// sideTo is showSide for window from, or none. The caller holds settingsMu.
func (s *Server) sideTo(light bool, from *client) {
	if set := s.tabs.cfg(); set.Theme.Pair() && s.themed.light != light {
		s.themed.light, s.themed.turned = light, !s.themed.asked
		s.saveSide()
		s.useSettings(set, from, true)
	}
}

// turnSide shows the other side of a pair in every window, for an agent, and
// says which that is.
func (s *Server) turnSide() (string, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	set := s.tabs.cfg().Theme
	if !set.Pair() {
		return "", errors.New("the theme isn't one for light and one for dark, so there's no other side: the settings tool's theme setting changes it")
	}
	if _, err := theme.Load(s.themeDir(), set.For(!s.themed.light)); err != nil {
		return "", errors.New("the other one can't be shown: " + setupfile.FileWhy(s.themeDir(), "theme", set.For(!s.themed.light), err))
	}
	s.sideTo(!s.themed.light, nil)
	side := "dark"
	if s.themed.light {
		side = "light"
	}
	return "showing the " + side + " theme, " + set.For(s.themed.light) + ", until the computer next changes", nil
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
	set := s.tabs.cfg()
	_, err := s.themeWrong(set.Theme)
	if s.themeStamps() != now {
		return // being saved: read at the next look
	}
	if err != nil && s.themed.doubt != now {
		s.themed.doubt = now
		return
	}
	s.themed.files, s.themed.doubt = now, ""
	s.useSettings(set, nil, false)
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
			s.tabs.redrawing(tab.Record.ID)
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
