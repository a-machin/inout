package server

import (
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/store"
)

// This file is what a project is about: the about in its own settings
// (projectsettings.go), which sessions are told as they start.

// projectAbout is what project id is about, "" when nobody has said. set is
// whether it was set at all: one set to nothing is meant to be empty.
func (s *Server) projectAbout(id string) (about string, set bool) {
	about, set = s.projectSettings(id).OwnText("about")
	return strings.TrimSpace(about), set
}

// aboutNote is what a session starting in a project is told it is about, ""
// at the top level or when nobody has said.
func (s *Server) aboutNote(r store.TabRecord) string {
	p, err := s.project(r.ProjectID)
	if err != nil {
		return ""
	}
	about, _ := s.projectAbout(p.ID)
	if about == "" {
		return ""
	}
	return fmt.Sprintf("This session is in the InOut project %q. What the project is about: %q", s.projectLabel(p.ID), claude.OneLineWhole(about))
}

// setAbout keeps about as what project id is about, before its new session
// starts and is told. It never goes over one that's there, and a project isn't
// given up for it.
func (s *Server) setAbout(id, about string) {
	if _, set := s.projectAbout(id); set || about == "" {
		return
	}
	if err := s.changeProjectSettings(id, "about", &about, by{name: "whoever made the project"}); err != nil && !errors.Is(err, settingslog.ErrNotNoted) {
		log.Printf("server: can't keep what %s is about: %v", id, err)
	}
}
