package server

import (
	"fmt"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// This file is what a project is about: the about in its own settings
// (projectsettings.go), which sessions are told as they start and a main agent
// is asked for once when there is none.

// askAbout asks a main agent for its project's about. It goes with a prompt
// the agent is answering anyway, so it costs these words and one tool call.
const askAbout = `InOut shows what each project is about, and this one doesn't say yet. When you know, set it once with project_settings, name "about": one or two plain sentences, 140 characters or so, on what the project is for, true for its whole life. Not progress or status. Then carry on; no need to mention it.`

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
	return fmt.Sprintf("This session is in the InOut project %q. What the project is about: %s", p.Name, claude.OneLineWhole(about))
}

// aboutAsk is askAbout for the prompt tab r is given, the first time r is the
// main agent of a project nobody has described, else "". One whose program is
// from an older InOut is asked once it has been reloaded: until then it hasn't
// the tool.
func (s *Server) aboutAsk(r store.TabRecord) string {
	if r.InFloat() || r.ProjectID == "" || s.mainOf(r.ProjectID) != r.ID {
		return ""
	}
	p, err := s.project(r.ProjectID)
	if err != nil || p.Archived || p.AboutAsked {
		return ""
	}
	if _, set := s.projectAbout(p.ID); set || s.olderBuild(r.ID) {
		return ""
	}
	if err := s.work.SetAboutAsked(p.ID); err != nil {
		log.Printf("server: can't note that %s was asked what it's about: %v", p.ID, err)
		return "" // or it would be asked at every prompt
	}
	return askAbout
}

// checkAbout says why about won't do for a project, before one is made.
func checkAbout(about string) error {
	if utf8.RuneCountInString(about) > settings.MaxAbout {
		return fmt.Errorf("about can't be longer than %d characters", settings.MaxAbout)
	}
	return nil
}

// setAbout keeps about, unless it's empty, as what project id is about, before
// its first session starts and is told. A project isn't given up for it.
func (s *Server) setAbout(id, about string) {
	if about == "" {
		return
	}
	if err := s.changeProjectSettings(id, "about", &about); err != nil {
		log.Printf("server: can't keep what %s is about: %v", id, err)
	}
}

// olderBuild reports whether tab id's program was started by another build of
// InOut than this one, so its tools may not be this one's.
func (s *Server) olderBuild(id string) bool {
	tab := s.tabs.Get(id)
	return tab != nil && tab.Term != nil && tab.Term.HasHolder() && tab.Term.Build() != s.build
}
