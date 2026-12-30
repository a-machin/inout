package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"reflect"
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
)

// This file is projects' own settings on the server: the settings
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

// projectSettings is project id's settings as they are now. While its file
// can't be read they are the last that could, or after a restart the main
// settings' alone, with what is wrong.
func (s *Server) projectSettings(id string) settings.Project {
	s.projectSetMu.Lock()
	defer s.projectSetMu.Unlock()
	if s.readProjectSettings(id) {
		s.tellProjectSettings(s.windows()) // the ticker won't see a change now
		go s.checkBudgets()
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
		go s.checkBudgets()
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

// by is who changed a setting: an agent's tab with its name, or neither for the
// person.
type by struct{ name, tab string }

// setForProject is what a project's settings page asks for: text for name, or
// name cleared. The name and the repo are the project's record's, changed as
// anywhere else, and the rest its own settings. It goes in the list of changes.
func (s *Server) setForProject(id, name, text string, clear bool) error {
	_, err := s.setForProjectAs(id, name, text, clear, by{})
	return err
}

// setForProjectAs is setForProject for who, and is the change, with no ID when
// nothing did. The error can be settingslog.ErrNotNoted, with it made.
func (s *Server) setForProjectAs(id, name, text string, clear bool, who by) (settingslog.Change, error) {
	if name != "name" && name != "repo" {
		if clear {
			return s.makeForProject(id, name, nil, who)
		}
		return s.makeForProject(id, name, &text, who)
	}
	s.projectRecordMu.Lock()
	defer s.projectRecordMu.Unlock()
	c, err := s.setRecord(id, name, text, clear)
	if err != nil {
		return c, err
	}
	c.By, c.Tab = who.name, who.tab
	return s.noteRecordAs(c)
}

// noteRecord adds c, a change to a project's record, to the list of changes and
// tells the windows. When it can't it's settingslog.ErrNotNoted.
func (s *Server) noteRecord(c settingslog.Change) error {
	_, err := s.noteRecordAs(c)
	return err
}

// noteRecordAs is noteRecord, and is the change as the list has it.
func (s *Server) noteRecordAs(c settingslog.Change) (settingslog.Change, error) {
	if settings.SameValue(c.From, c.To) {
		return c, nil
	}
	c, err := settingslog.Record(paths.SettingChanges(), c)
	if err != nil {
		return c, fmt.Errorf("%w: %w", settingslog.ErrNotNoted, err)
	}
	s.tellSettingsNoted()
	return c, nil
}

// tellSettingsNoted tells the windows that the list of changes has another.
func (s *Server) tellSettingsNoted() {
	for _, w := range s.windows() {
		w.send(protocol.Message{Type: protocol.TypeSettingsNoted})
	}
}

// setRecord gives project id's record its name or repo, and is the change.
// projectRecordMu must be held.
func (s *Server) setRecord(id, name, text string, clear bool) (settingslog.Change, error) {
	c := settingslog.Change{Project: id, Move: settings.Move{Name: name}}
	p, err := s.project(id)
	if err != nil {
		return c, err
	}
	c.Project = p.ID
	was := p.Name
	if name == "repo" {
		was = p.Repo
		if clear {
			text, was = "", cmp.Or(p.Repo, p.LastRepo) // it forgets the one worked out from its tabs too
		}
		_, err = s.setProjectRepo(p, text)
	} else if clear {
		return c, errors.New("a project always has a name")
	} else if p.Home != "" {
		return c, fmt.Errorf("%q is named after its repo's folder, so it can't be renamed", p.Name)
	} else if err = s.work.Rename(p.ID, text); err == nil {
		s.resendTabs()
	}
	if err != nil {
		return c, err
	}
	if p, err = s.project(id); err != nil {
		return c, err
	}
	now := p.Name
	if name == "repo" {
		now = p.Repo
	}
	if c.From, err = rawText(was); err == nil {
		c.To, err = rawText(now)
	}
	return c, err
}

// rawText is text as the list of changes has it, nil for none.
func rawText(text string) (json.RawMessage, error) {
	if text == "" {
		return nil, nil
	}
	return settings.Raw(text)
}

// undoForProject takes back the change seen, made to project's settings or its
// record, unless it has changed since its time.
func (s *Server) undoForProject(project string, seen settingslog.Change) error {
	_, err := s.undoForProjectAs(project, seen, by{})
	return err
}

// undoForProjectAs is undoForProject for who, and is the change that did it.
func (s *Server) undoForProjectAs(project string, seen settingslog.Change, who by) (settingslog.Change, error) {
	s.projectRecordMu.Lock()
	defer s.projectRecordMu.Unlock()
	id := seen.ID
	p, err := s.project(project)
	if err != nil {
		return settingslog.Change{}, err
	}
	changes, err := settingslog.Changes(paths.SettingChanges(), 0)
	if err != nil {
		return settingslog.Change{}, err
	}
	at := slices.IndexFunc(changes, func(c settingslog.Change) bool { return c.ID == id && c.Project == p.ID })
	if at < 0 {
		return settingslog.Change{}, errors.New("that change isn't in the list any more")
	}
	c := changes[at]
	if !c.Recorded {
		s.projectSetMu.Lock()
		defer s.projectSetMu.Unlock()
		undo := func(file, log string) (settingslog.Change, error) {
			if who == (by{}) {
				return settingslog.UndoSeen(file, log, seen)
			}
			return settingslog.Undo(file, log, settingslog.Change{ID: id, By: who.name, Tab: who.tab})
		}
		back, err := undo(paths.ProjectSettings(p.ID), paths.SettingChanges())
		if err == nil || errors.Is(err, settingslog.ErrNotNoted) {
			s.projectSettingsMoved(p.ID)
		}
		return back, err
	}
	var from, to string
	_ = json.Unmarshal(c.From, &from) // none is ""
	_ = json.Unmarshal(c.To, &to)
	now := p.Name
	if c.Name == "repo" {
		now = p.Repo
	}
	switch {
	case c.Undone:
		return settingslog.Change{}, settingslog.ErrUndone
	case !seen.At.IsZero() && !c.At.Equal(seen.At):
		return settingslog.Change{}, settingslog.ErrStepped
	case c.Hidden:
		return settingslog.Change{}, settingslog.ErrHidden
	case now != to:
		since := &settingslog.Since{Name: c.Name}
		for i := range changes[:at] {
			if later := &changes[i]; later.Project == p.ID && later.Name == c.Name {
				since.Change = later
				break
			}
		}
		if since.Change == nil {
			return settingslog.Change{}, errors.New(c.Name + " has been changed since")
		}
		return settingslog.Change{}, since
	}
	back, err := s.setRecord(p.ID, c.Name, from, c.Name == "repo" && from == "")
	if err != nil {
		return settingslog.Change{}, err
	}
	back.Undoes, back.By, back.Tab = id, who.name, who.tab
	return s.noteRecordAs(back)
}

// ownOr is project id's own number for the setting called name, or main when it
// has none. unsure is ownNumber's: then nothing is archived or put to sleep on
// the main one's say.
func (s *Server) ownOr(id, name string, main int) (n int, unsure bool) {
	if id == "" || s.work == nil {
		return main, false
	}
	n, own, unsure := ownNumber(s.projectSettings(id), name)
	if !own {
		n = main
	}
	return n, unsure
}

// ownNumber is the project's own number in set for the setting called name, and
// own whether it has one. unsure is that it has none but its file has a mistake
// that may hide one, such as 0 for never. All come from one reading of the file,
// as it can change before the next.
func ownNumber(set settings.Project, name string) (n int, own, unsure bool) {
	if n, own = set.OwnNumber(name); own {
		return n, true, false
	}
	return 0, false, slices.ContainsFunc(set.Problems, func(p settings.Problem) bool {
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
// when value is nil, and tells the windows. It goes in the list of changes, as
// who made it.
func (s *Server) changeProjectSettings(id, name string, value *string, who by) error {
	_, err := s.makeForProject(id, name, value, who)
	return err
}

// makeForProject is changeProjectSettings, and is the change, with no ID when
// nothing did. The error can be settingslog.ErrNotNoted, with it made.
func (s *Server) makeForProject(id, name string, value *string, who by) (settingslog.Change, error) {
	return s.putProjectSetting(id, name, value, who, false)
}

// errSetAlready is why fillProjectSetting left a setting as it is.
var errSetAlready = errors.New("there's one already, so it's left as it is")

// fillProjectSetting is makeForProject for a setting the project has none of.
// One set by then stays, even one set to nothing, and it's errSetAlready.
func (s *Server) fillProjectSetting(id, name, text string, who by) (settingslog.Change, error) {
	return s.putProjectSetting(id, name, &text, who, true)
}

func (s *Server) putProjectSetting(id, name string, value *string, who by, ifEmpty bool) (settingslog.Change, error) {
	c := settingslog.Change{Project: id, By: who.name, Tab: who.tab, Move: settings.Move{Name: name}}
	if value != nil {
		v, err := settings.ParseProject(name, *value)
		if err != nil {
			return c, err
		}
		if c.To, err = settings.Raw(v); err != nil {
			return c, err
		}
	} else if err := settings.ForProject(name); err != nil {
		return c, err
	}
	same := name == "agent" && s.sameAgent(id, value)
	s.projectSetMu.Lock()
	defer s.projectSetMu.Unlock()
	if same {
		model, err := settings.RawValue(paths.ProjectSettings(id), "model")
		if err != nil {
			return c, err
		}
		c.With = []settings.Move{{Name: "model", To: model}}
	}
	if ifEmpty { // read now, as every window's change waits for projectSetMu
		if own, err := settings.RawValue(paths.ProjectSettings(id), name); err != nil {
			return c, err
		} else if own != nil {
			return c, errSetAlready
		}
	}
	made, err := settingslog.Make(paths.ProjectSettings(id), paths.SettingChanges(), c)
	if err != nil && !errors.Is(err, settingslog.ErrNotNoted) {
		return c, err
	}
	s.projectSettingsMoved(id)
	log.Printf("server: %s changed in the settings of project %s", name, id)
	return made, err
}

// projectSettingsMoved reads project id's settings again, and tells the windows
// when they aren't as they were. projectSetMu must be held.
func (s *Server) projectSettingsMoved(id string) {
	if s.readProjectSettings(id) {
		s.tellProjectSettings(s.windows())
		go s.checkBudgets()
	}
}

// sameAgent reports whether giving project id the agent value, nil to clear
// its own, leaves its sessions on the one they get now. Its model is still for
// that one, so it stays.
func (s *Server) sameAgent(id string, value *string) bool {
	own, home, err := s.projectPick(id)
	if err != nil {
		return false
	}
	others := cmp.Or(home.Agent, s.tabs.cfg().Agent, agent.Default)
	if value == nil {
		return own.Agent == others
	}
	return own.Agent == "" && *value == others
}
