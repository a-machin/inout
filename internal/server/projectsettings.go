package server

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"reflect"
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
)

// This file is projects' own settings on the server: the project-settings
// call, and telling the windows when one changed. What's in the file and
// what a project can have is internal/settings' (project.go).

// fileStamp is a file's time and size, which say whether to read it again.
type fileStamp struct {
	mod  time.Time
	size int64
}

func stampOf(path string) fileStamp {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{fi.ModTime(), fi.Size()}
}

// projectSet is a project's settings as last read, and the two files' stamps
// when they were.
type projectSet struct {
	main, own fileStamp
	set       settings.Project
}

// projectSettingsAnswer is what project-settings gives.
type projectSettingsAnswer struct {
	Project  string           `json:"project"`
	Settings []settings.Value `json:"settings"`
	Problems []string         `json:"problems,omitempty"`
}

// projectSettings is project id's settings as they are now. While its file
// can't be read they are the last that could, or after a restart the main
// settings' alone, with what is wrong.
func (s *Server) projectSettings(id string) settings.Project {
	s.projectSetMu.Lock()
	defer s.projectSetMu.Unlock()
	if s.readProjectSettings(id) {
		s.tellProjectSettings(s.windows()) // the ticker won't see a change now
	}
	return s.projectSet[id].set
}

// readProjectSettings reads project id's settings again if either file
// changed, and reports whether they are different. The caller holds
// projectSetMu.
func (s *Server) readProjectSettings(id string) bool {
	file := paths.ProjectSettings(id)
	next := projectSet{main: stampOf(s.settingsFile), own: stampOf(file)}
	old, known := s.projectSet[id]
	if known && old.main == next.main && old.own == next.own {
		return false
	}
	set, err := settings.ReadProject(s.settingsFile, file)
	if err != nil {
		if set = old.set; !known {
			set, _ = settings.ReadProject(s.settingsFile, "")
		}
		var p *settings.Problem
		if !errors.As(err, &p) {
			p = &settings.Problem{Path: file, Text: err.Error()}
		}
		set.Problems = []settings.Problem{*p}
		if !errors.Is(err, settings.ErrUnreadable) {
			next.own.size = -1 // couldn't be opened: tried again next time
		}
	}
	next.set = set
	s.projectSet[id] = next
	return !known || !reflect.DeepEqual(problemTexts(old.set), problemTexts(set)) || !reflect.DeepEqual(old.set.Values, set.Values)
}

func problemTexts(p settings.Project) []string {
	var out []string
	for _, problem := range p.Problems {
		out = append(out, problem.Error())
	}
	return out
}

// checkProjectSettings reads the settings of each project whose file changed
// and, if any are different, tells the windows. An archived project's are
// read once, as nothing works in it.
func (s *Server) checkProjectSettings() {
	projects := s.projects()
	s.projectSetMu.Lock()
	defer s.projectSetMu.Unlock()
	changed := false
	for _, p := range projects {
		if _, known := s.projectSet[p.ID]; known && p.Archived {
			continue
		}
		if s.readProjectSettings(p.ID) {
			changed = true
		}
	}
	if changed {
		s.tellProjectSettings(s.windows())
	}
}

// sendProjectSettingsTo sends window c every project's settings as last read.
func (s *Server) sendProjectSettingsTo(c *client) {
	s.projectSetMu.Lock()
	defer s.projectSetMu.Unlock()
	s.tellProjectSettings([]*client{c})
}

// tellProjectSettings sends windows every project's settings as last read, if
// any have been. The caller holds projectSetMu, so the newest goes last.
func (s *Server) tellProjectSettings(windows []*client) {
	var all []protocol.ProjectSettings
	for _, p := range s.projects() {
		if got, ok := s.projectSet[p.ID]; ok {
			all = append(all, protocol.ProjectSettings{ID: p.ID, Name: p.Name, Settings: got.set.Values, Problems: problemTexts(got.set)})
		}
	}
	if len(all) == 0 {
		return
	}
	for _, w := range windows {
		w.sendReplacing(protocol.Message{Type: protocol.TypeProjectSettings, ProjectSettings: all})
	}
}

// projectSettingsCall is project-settings: with no name it gives a project's
// settings, with a name and a value it sets one, and with a name and clear it
// takes one out so the main settings count again. Any session in the project
// reads them, and a main agent any project's. The harness changes any
// project's, a main agent its own.
func (s *Server) projectSettingsCall(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		Project string  `json:"project"`
		Name    string  `json:"name"`
		Value   *string `json:"value"`
		Clear   bool    `json:"clear"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	r, err := s.callerRecord("project-settings", caller)
	if err != nil {
		return nil, err
	}
	own := s.lookTab(caller) // a float's Claude reads its tab's project
	if t, ok := s.tabs.listedRecord(own); ok && a.Project == "" {
		a.Project = t.ProjectID
	}
	if a.Project == "" {
		return nil, errors.New("this session isn't in a project, so name the project")
	}
	p, err := s.project(a.Project)
	if err != nil {
		return nil, err
	}
	changes := a.Value != nil || a.Clear
	switch {
	case a.Value != nil && a.Clear:
		return nil, errors.New("give a value or clear, not both")
	case changes && a.Name == "":
		return nil, errors.New("project-settings needs the setting's name to change it")
	case changes && r.Role != roles.Harness && !(r.ProjectID == p.ID && mainAgent(r, s.mainOf)):
		return nil, errors.New("only the harness or this project's main agent can change its settings")
	case !changes && !mainAgent(r, s.mainOf):
		if t, ok := s.tabs.listedRecord(own); !ok || t.ProjectID != p.ID {
			return nil, errors.New("only sessions in the project, the harness and main agents can read its settings")
		}
	}
	if changes {
		if err := s.changeProjectSettings(p.ID, a.Name, a.Value); err != nil {
			return nil, err
		}
	}
	set := s.projectSettings(p.ID)
	out := projectSettingsAnswer{Project: p.ID, Settings: []settings.Value{}, Problems: problemTexts(set)}
	for _, v := range set.Values {
		if a.Name == "" || changes || v.Name == a.Name {
			out.Settings = append(out.Settings, v)
		}
	}
	if len(out.Settings) == 0 {
		return nil, errors.New(a.Name + " isn't a setting a project can have")
	}
	return out, nil
}

// setForProject is what a project's settings page asks for: text for name, or
// name cleared. The name and the repo are the project's record's, changed as
// anywhere else, and the rest its own settings.
func (s *Server) setForProject(id, name, text string, clear bool) error {
	p, err := s.project(id)
	if err != nil {
		return err
	}
	switch {
	case name == "name" && clear:
		return errors.New("a project always has a name")
	case name == "name":
		if err := s.work.Rename(p.ID, text); err != nil {
			return err
		}
		s.resendTabs()
		return nil
	case name == "repo":
		if clear {
			text = ""
		}
		_, err := s.setProjectRepo(p, text)
		return err
	case clear:
		return s.changeProjectSettings(p.ID, name, nil)
	}
	return s.changeProjectSettings(p.ID, name, &text)
}

// ownOr is project id's own number for the setting called name, or main when
// it has none.
func (s *Server) ownOr(id, name string, main int) int {
	if id != "" && s.work != nil {
		if n, set := s.projectSettings(id).OwnNumber(name); set {
			return n
		}
	}
	return main
}

// ownUnsure is whether project id's own file has a mistake that may hide its
// own number for the setting called name, such as 0 for never. Then nothing is
// archived or put to sleep on the main one's say.
func (s *Server) ownUnsure(id, name string) bool {
	if id == "" || s.work == nil {
		return false
	}
	set := s.projectSettings(id)
	if _, own := set.OwnNumber(name); own {
		return false
	}
	return slices.ContainsFunc(set.Problems, func(p settings.Problem) bool {
		return p.Key == "" || p.Key == name
	})
}

// notifies is whether news of a session in project id, "" for none, is shown
// on the desktop.
func (s *Server) notifies(id string, set settings.Settings) bool {
	if id != "" && s.work != nil {
		if on, own := s.projectSettings(id).OwnBool("notify"); own {
			return on
		}
	}
	return set.Notify
}

// changeProjectSettings sets name in project id's settings, or takes it out
// when value is nil, and tells the windows.
func (s *Server) changeProjectSettings(id, name string, value *string) error {
	set, clear := map[string]any{}, []string{}
	if value != nil {
		v, err := settings.ParseProject(name, *value)
		if err != nil {
			return err
		}
		set[name] = v
	} else {
		clear = append(clear, name)
	}
	s.projectSetMu.Lock()
	defer s.projectSetMu.Unlock()
	if err := settings.ChangeProject(paths.ProjectSettings(id), set, clear); err != nil {
		return err
	}
	if s.readProjectSettings(id) {
		s.tellProjectSettings(s.windows())
	}
	log.Printf("server: %s changed in the settings of project %s", name, id)
	return nil
}
