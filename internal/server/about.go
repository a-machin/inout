package server

import (
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/unseen"
)

// This file is what a project is about: the about in its own settings
// (projectsettings.go), which sessions are told as they start and a main agent
// is asked for once when there is none.

// askAbout asks a main agent for its project's about. It goes with a prompt
// the agent is answering anyway, so it costs these words and one tool call.
const askAbout = `InOut shows what each project is about, and this one doesn't say yet. When you know, set it once with the settings tool, project "this", name "about", ifEmpty true, so that one the user writes first stays: one or two plain sentences, 140 characters or so, on what the project is for, true for its whole life. Not progress or status. Then carry on; no need to mention it.`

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
	return fmt.Sprintf("This session is in the InOut project %q. What the project is about: %q", unseen.Out(s.projectLabel(p.ID)), typedLine(about))
}

// aboutAsk is askAbout for the prompt tab r is given, the first time r is the
// main agent of a project nobody has described, else "". One whose program
// an older InOut started hasn't the tool, so it's asked once it has been
// started again.
func (s *Server) aboutAsk(r store.TabRecord) string {
	if r.InFloat() || r.ProjectID == "" || s.mainOf(r.ProjectID) != r.ID {
		return ""
	}
	p, err := s.project(r.ProjectID)
	if err != nil || p.Archived || p.AboutAsked {
		return ""
	}
	// While its settings have something wrong in them, one may be there that
	// can't be read, and the file may not take another.
	set := s.projectSettings(p.ID)
	if _, said := set.OwnText("about"); said || len(set.Problems) > 0 || !s.hasSettingsTool(r.ID) {
		return ""
	}
	if s.spend.Text(spend.AboutAsk, askAbout, "") == "" {
		return "" // and not noted as asked, so it is once token use is high
	}
	first, err := s.work.SetAboutAsked(p.ID)
	if err != nil {
		log.Printf("server: can't note that %s was asked what it's about: %v", p.ID, err)
	}
	if err != nil || !first {
		return "" // or it would be asked at every prompt
	}
	return askAbout
}

// setAbout keeps about as what project id is about, before its new session
// starts and is told. It never goes over one that's there, and a project isn't
// given up for it: its main agent is asked instead.
func (s *Server) setAbout(id, about string) {
	if about == "" {
		return
	}
	_, err := s.fillProjectSetting(id, "about", about, by{name: "whoever made the project"})
	if err != nil && !errors.Is(err, errSetAlready) && !errors.Is(err, settingslog.ErrNotNoted) {
		log.Printf("server: can't keep what %s is about: %v", id, err)
	}
}

// startedBy is the build that started tab's program. Swapped by the tests.
var startedBy = (*term.Term).StartedBy

// hasSettingsTool is whether the Claude in tab id has the settings tool. Its
// tools are those of the build that started it, whatever its tab was reloaded
// to since, and the first build with the tool is the first to say which.
func (s *Server) hasSettingsTool(id string) bool {
	tab := s.tabs.Get(id)
	return tab != nil && tab.Term != nil && startedBy(tab.Term) != ""
}
