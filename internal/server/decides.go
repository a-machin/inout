package server

// This file is how much sessions decide without the user, and how the user
// hears that one is stuck. The first is the Decisions plugin's: it says every
// step there is (decides/steps), and InOut asks it for a change (decides/set)
// only when the user made one or said yes to it. It alone writes them, so what
// its own key shows and what InOut's slider shows are the same.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

const (
	decisionsPlugin = "decisions"
	decidesName     = "decides" // what the settings call names it
	whenStuckName   = "whenStuck"
)

var errNoSteps = errors.New("the Decisions plugin hasn't said how much sessions decide: it's off, not installed or too old")

// decideWords is each step in the words the slider has, with what it means.
var decideWords = map[int][2]string{
	protocol.DecidesNothing: {"nothing", "It asks you everything."},
	protocol.DecidesEasy:    {"the easy ones", "It asks about what changes the outcome, and takes its own calls on what's easy to undo."},
	protocol.DecidesMost:    {"all but what's hard to undo", "It asks only about what's hard to undo, and takes its own calls on the rest."},
	protocol.DecidesAll:     {"everything it can", "It takes its own calls on everything that stays on this computer. It still asks before a push, a pull request, a deploy or a message to somebody."},
}

func step(n int) bool { return n >= protocol.DecidesNothing && n <= protocol.DecidesAll }

func (s *Server) registerDecides() {
	s.pluginMethods["decides/steps"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		if c.Plugin != decisionsPlugin {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: "only the Decisions plugin says how much sessions decide"}
		}
		var p protocol.Decides
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if !step(p.Default) {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("default %d: want 1 to 4", p.Default)}
		}
		not := func(_ string, n int) bool { return !step(n) }
		maps.DeleteFunc(p.Projects, not)
		maps.DeleteFunc(p.Tabs, not)
		s.plugMu.Lock()
		if !s.running(c.Plugin) {
			s.plugMu.Unlock()
			return nil, notRunning(c.Plugin)
		}
		s.decides = &p
		s.plugMu.Unlock()
		s.sendDecides(s.windows())
		return nil, nil
	}
}

// sendDecides sends windows what the plugin last said, with none for nothing.
func (s *Server) sendDecides(windows []*client) {
	s.decidesMu.Lock() // so the newest goes last
	defer s.decidesMu.Unlock()
	s.plugMu.Lock()
	now := s.decides // never changed once it's set
	s.plugMu.Unlock()
	for _, w := range windows {
		w.sendReplacing(protocol.Message{Type: protocol.TypeDecides, Decides: now})
	}
}

// askSteps asks the plugin for step n for tab, or for project with no tab: 0
// is the project's or the default. Only the user's own change comes here, or
// one they said yes to.
func (s *Server) askSteps(tab, project string, n int) error {
	to := map[string]any{"step": n}
	switch {
	case n != 0 && !step(n):
		return fmt.Errorf("there's no step %d", n)
	case tab != "":
		if _, _, err := s.barTab(tab); err != nil {
			return errors.New("no such session")
		}
		to["tab"] = tab
	default:
		if _, err := s.project(project); err != nil {
			return err
		}
		to["project"] = project
	}
	s.plugMu.Lock()
	known := s.decides != nil
	s.plugMu.Unlock()
	if !known {
		return errNoSteps
	}
	return s.host.Send(decisionsPlugin, "decides/set", to)
}

// setWhenStuck gives tab id's session its own way of saying it's stuck, or with
// "" its project's again.
func (s *Server) setWhenStuck(id, how string) error {
	if how != "" {
		v, err := settings.ParseProject(whenStuckName, how)
		if err != nil {
			return err
		}
		how, _ = v.(string)
	}
	if _, _, err := s.barTab(id); err != nil {
		return errors.New("no such session")
	}
	s.updateListed(id, func(r *store.TabRecord) bool {
		changed := r.WhenStuck != how
		r.WhenStuck = how
		return changed
	})
	return nil
}

// askWhenStuck asks the user about an agent changing how a project's sessions
// say they're stuck, to text, or to raw, or cleared with neither.
func (s *Server) askWhenStuck(ask asker, p work.Project, text *string, raw json.RawMessage) error {
	to := settings.Move{Name: whenStuckName, To: raw}
	if text != nil {
		v, err := settings.ParseProject(whenStuckName, *text)
		if err != nil {
			return err
		}
		if to.To, err = settings.Raw(v); err != nil {
			return err
		}
	}
	_, err := s.askForProject(p, []settings.Move{to}, ask)
	return err
}

// decidesAnswer is what a settings call about decides answers.
type decidesAnswer struct {
	Decides int    `json:"decides"`
	Means   string `json:"means"`
	Own     bool   `json:"own"` // the project's, and not the default
	Note    string `json:"note,omitempty"`
}

// projectSteps is the step project's sessions are on, the default, and whether
// the first is the project's own.
func (s *Server) projectSteps(project string) (is, usual int, own bool, _ error) {
	s.plugMu.Lock()
	now := s.decides
	s.plugMu.Unlock()
	if now == nil {
		return 0, 0, false, errNoSteps
	}
	if is, own = now.Projects[project]; !own {
		is = now.Default
	}
	return is, now.Default, own, nil
}

// askDecides is the settings call reading how much a project's sessions decide,
// or asking for it to change. The user is asked every time, whoever asks and
// whichever way it goes.
func (s *Server) askDecides(r store.TabRecord, a settingsAsked, ask asker) (any, error) {
	if a.Project == "" {
		return nil, errors.New("decides is a project's: name the project, or this")
	}
	if a.IfEmpty {
		return nil, errors.New("ifEmpty isn't for decides")
	}
	p, err := s.settingsProject(r, a.Project)
	if err != nil && !errors.As(err, new(needsYes)) { // which every change here gets
		return nil, err
	}
	was, usual, own, err := s.projectSteps(p.ID)
	if err != nil {
		return nil, err
	}
	answer := decidesAnswer{Decides: was, Means: decideWords[was][0], Own: own}
	if a.Value == nil && !a.Clear {
		return answer, nil
	}
	to, will := 0, usual
	if a.Value != nil {
		if to, err = strconv.Atoi(strings.TrimSpace(*a.Value)); err != nil || !step(to) {
			return nil, errors.New("decides is 1 (nothing), 2 (the easy ones), 3 (all but what's hard to undo) or 4 (everything it can)")
		}
		will = to
	}
	if will == was && own == (to != 0) {
		answer.Note = "it was that already"
		return answer, nil
	}
	q := questionArgs{Title: fmt.Sprintf("Change what sessions in %s decide without you?", claude.OneLine(p.Name)), Yes: "change it",
		Body: fmt.Sprintf("Now: %s\nIt would be: %s. %s", decideWords[was][0], decideWords[will][0], decideWords[will][1])}
	if err := saidYes(ask(q)); err != nil {
		return nil, err
	}
	switch is, still, theirs, err := s.projectSteps(p.ID); {
	case err != nil:
		return nil, err
	case is != was || theirs != own || to == 0 && still != usual:
		return nil, errChangedMeanwhile // so it isn't what they said yes to
	}
	if err := s.askSteps("", p.ID, to); err != nil {
		return nil, err
	}
	return decidesAnswer{Decides: will, Means: decideWords[will][0], Own: to != 0, Note: "the user said yes, and the plugin has been told"}, nil
}
