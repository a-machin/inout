package server

import (
	"log"
	"path/filepath"

	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// This file is the theme the programs the server starts are told: the
// forum, the board, notes and plugins.

// themeDir is the folder the person's themes folder is in, "" for none.
func (s *Server) themeDir() string {
	if s.settingsFile == "" {
		return ""
	}
	return filepath.Dir(s.settingsFile)
}

// startTheme takes the theme at the start. The window says what's wrong with
// one that can't be read.
func (s *Server) startTheme(c settings.ThemeChoice) {
	r, err := theme.Start(s.themeDir(), c.For(false))
	if err != nil {
		log.Printf("server: reading the theme: %v", err)
	}
	theme.Use(r.Theme)
}

// changeTheme takes the theme again, keeping the one it has when that can't
// be read, and reports whether it's another now, in any colour.
func (s *Server) changeTheme(c settings.ThemeChoice) bool {
	r, err := theme.Load(s.themeDir(), c.For(false))
	if err != nil {
		log.Printf("server: reading the theme again: %v", err)
		return false
	}
	was := theme.Current()
	theme.Use(r.Theme)
	return theme.Current() != was
}
