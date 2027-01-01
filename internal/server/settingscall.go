package server

// This file is the settings call: agents reading and changing InOut's own
// settings and projects' when the user asks. Every change goes in the same
// list as those made on the settings page, so either can undo the other's. The
// ones settings.AsksFirst names are put to the user in InOut's window first.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/AaronMachin/inout/internal/work"
)

// settingsAsked is what the settings call is sent. Project is an id, a name or
// "this" for the caller's own, and none is InOut's own settings. With no Name
// it lists them.
type settingsAsked struct {
	Project string  `json:"project"`
	Name    string  `json:"name"`
	Value   *string `json:"value"`
	Clear   bool    `json:"clear"`   // take Name out
	Undo    string  `json:"undo"`    // the id of a change to put back
	Changes bool    `json:"changes"` // list the last changes
	IfEmpty bool    `json:"ifEmpty"` // only when the project has none of its own
}

const looksSecret = "something in it looks like a password or key"

// promptText is why an always-there project's prompt isn't shown.
const promptText = "a prompt with a word like password, key or token in it isn't shown, as InOut can't tell which words are the password"

// listedChanges is how many changes the list gives.
const listedChanges = 20

// projectSettingsAnswer is what it gives for a project.
type projectSettingsAnswer struct {
	Project  string           `json:"project"`
	Settings []projectSetting `json:"settings"`
	Problems []string         `json:"problems,omitempty"`
	changeMade
}

// projectSetting is one setting in that answer.
type projectSetting struct {
	settings.Value
	About    string `json:"about,omitempty"`    // what it's for, when they're listed
	NotShown string `json:"notShown,omitempty"` // why there's no value
}

// ownSettingsAnswer is what it gives for InOut's own.
type ownSettingsAnswer struct {
	Settings []ownSetting `json:"settings"`
	Problems []string     `json:"problems,omitempty"`
	changeMade
}

// ownSetting is one setting in that answer. What it's for and what it can be
// are only given for one asked for by name, as there are many.
type ownSetting struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	Value     any    `json:"value,omitempty"`
	Set       bool   `json:"set"` // in the file, and not the default
	About     string `json:"about,omitempty"`
	Choices   []any  `json:"choices,omitempty"`
	Applies   string `json:"applies,omitempty"`
	AsksFirst bool   `json:"asksTheUserFirst,omitempty"`
	NotShown  string `json:"notShown,omitempty"`
}

// changeMade is the change in an answer to one.
type changeMade struct {
	Change string `json:"change,omitempty"` // its id, which undo takes
	Note   string `json:"note,omitempty"`
}

// noted is c, with no ID when it was made and couldn't go in the list.
func noted(c settingslog.Change, err error) (settingslog.Change, error) {
	if errors.Is(err, settingslog.ErrNotNoted) {
		c.ID, err = "", nil
		if c.At.IsZero() {
			c.At = time.Now()
		}
	}
	return c, err
}

func madeOf(c settingslog.Change) changeMade {
	switch {
	case c.Hidden:
		return changeMade{Note: "saved, but it can't be undone, as a value in it could be a password or key and wasn't kept"}
	case c.ID != "":
		return changeMade{Change: c.ID}
	case !c.At.IsZero():
		return changeMade{Note: "saved, but it can't be undone, as it couldn't be noted"}
	}
	return changeMade{Note: "it was that already"}
}

// asker puts a question to the user and gives the ask call's answer.
type asker func(questionArgs) (string, error)

// callSettings is the settings call from c's program, which waits when the user
// has to be asked.
func (c *client) callSettings(m protocol.Message) {
	c.answerLater(m, func() (any, error) {
		if err := c.srv.notItsTab(m, c.conn); err != nil {
			return nil, err
		}
		return c.srv.settingsCall(m.Caller, m.Args, func(q questionArgs) (string, error) {
			raw, err := json.Marshal(q)
			if err != nil {
				return "", err
			}
			return c.srv.ask(protocol.Message{Args: raw}, peerPID(c.conn), c.ended)
		})
	})
}

// settingsCall is settings. Any session reads and changes InOut's own settings
// and its own project's, as the user asks whichever agent is in front of them
// and can undo it, and main agents any project's.
func (s *Server) settingsCall(caller string, raw json.RawMessage, ask asker) (any, error) {
	var a settingsAsked
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	does := 0
	for _, asked := range []bool{a.Value != nil, a.Clear, a.Undo != "", a.Changes} {
		if asked {
			does++
		}
	}
	switch {
	case does > 1:
		return nil, errors.New("give one of a value, clear, undo and changes, not both")
	case (a.Undo != "" || a.Changes) && (a.Name != "" || a.Project != ""):
		return nil, errors.New("undo and changes go by themselves, with no project or name")
	case a.IfEmpty && (a.Value == nil || a.Project == ""):
		return nil, errors.New("ifEmpty goes with a value for a project's setting")
	case (a.Value != nil || a.Clear) && a.Name == "":
		return nil, errors.New("say which setting to change, by its name")
	}
	r, err := s.callerRecord("settings", caller)
	if err != nil {
		return nil, err
	}
	who := by{cmp.Or(r.Name, "an agent"), caller}
	switch {
	case a.Undo != "":
		return s.undoSetting(r, a.Undo, who, ask)
	case a.Changes:
		return s.settingChanges(r)
	case a.Project == "" && a.Clear && a.Name == allSettings:
		return s.clearSettings(who, ask)
	case a.Name == decidesName:
		return s.askDecides(r, a, ask)
	case a.Project == "":
		return s.ownSettings(a, who, ask)
	}
	p, err := s.settingsProject(r, a.Project)
	asked := errors.As(err, new(needsYes))
	if asked {
		if err = nil; a.Value != nil || a.Clear { // any session may see them
			moves, why := s.projectMoves(p, a)
			if why != nil {
				return nil, why
			}
			if own, why := s.projectRaw(p, a.Name); why != nil {
				return nil, why
			} else if a.IfEmpty && own != nil {
				return nil, errSetAlready
			}
			var same bool
			if same, err = s.askForProject(p, moves, ask); same {
				return s.projectAnswer(p.ID, a.Name, madeOf(settingslog.Change{}))
			}
		}
	}
	if err != nil {
		return nil, err
	}
	var made changeMade
	if a.Value != nil || a.Clear {
		var text string
		did := "cleared "
		if a.Value != nil {
			text, did = *a.Value, "set "
		}
		if a.Name == "name" {
			if err := showsAll(text); err != nil {
				return nil, err
			}
		}
		if a.IfEmpty { // before the user is asked about it for nothing
			if own, err := s.projectRaw(p, a.Name); err != nil {
				return nil, err
			} else if own != nil {
				return nil, errSetAlready
			}
		}
		if !asked || !strings.EqualFold(a.Name, whenStuckName) { // they've said yes to that very change
			if err := s.askBudgetChange(ask, p, a.Name, a.Value, nil); err != nil {
				return nil, err
			}
		}
		var c settingslog.Change
		if a.IfEmpty {
			c, err = noted(s.fillProjectSetting(p.ID, a.Name, text, who))
		} else {
			c, err = noted(s.setForProjectAs(p.ID, a.Name, text, a.Clear, who))
		}
		if err != nil {
			return nil, err
		}
		if made, a.Name = madeOf(c), c.Name; mainAgent(r, s.mainOf) {
			s.logAct(r, loggedAct{Did: did + a.Name, Project: p.ID})
		}
	}
	return s.projectAnswer(p.ID, a.Name, made)
}

// settingsProject is the project named, when r may see and change its settings.
func (s *Server) settingsProject(r store.TabRecord, named string) (work.Project, error) {
	var own string // a float's agent has its tab's project
	if t, ok := s.tabs.listedRecord(s.lookTab(r.ID)); ok {
		own = t.ProjectID
	}
	if named == "this" {
		if named = own; own == "" {
			return work.Project{}, errors.New("this session isn't in a project, so name the project")
		}
	}
	p, err := s.projectNamed(named, false)
	if err == nil && p.ID != own && !mainAgent(r, s.mainOf) {
		err = needsYes{error: errors.New("only the harness and main agents see or change the settings of a project they aren't in")}
	}
	return p, err
}

// projectMoves is what a would change in p's settings, or why it can't.
func (s *Server) projectMoves(p work.Project, a settingsAsked) ([]settings.Move, error) {
	to := settings.Move{Name: a.Name}
	switch a.Name {
	case "name", "repo":
		switch {
		case a.IfEmpty:
			return nil, fmt.Errorf("ifEmpty isn't for a project's %s", a.Name)
		case a.Name == "name" && a.Clear:
			return nil, errors.New("a project always has a name")
		case p.Home != "":
			return nil, fmt.Errorf("%q is the home of %s, so its %s stays as it is", p.Name, p.Home, a.Name)
		case a.Clear:
			return []settings.Move{to}, nil
		}
		text := strings.TrimSpace(*a.Value)
		var err error
		if a.Name == "name" {
			if err := showsAll(text); err != nil {
				return nil, err
			}
			if text = unseen.TypedLine(text); text == "" {
				return nil, errors.New("a project always has a name")
			}
			if err := work.NameTooLong(text); err != nil {
				return nil, err
			}
			if other := s.namedSame(p, text); other != "" {
				return nil, fmt.Errorf("another project is called %q (%s)", text, other)
			}
		}
		if a.Name == "repo" && text != "" {
			if text, err = s.resolveRepo(text); err != nil {
				return nil, err
			}
		}
		to.To, err = rawText(text)
		return []settings.Move{to}, err
	}
	if a.Clear {
		if err := settings.ForProject(a.Name); err != nil {
			return nil, err
		}
	} else {
		v, err := settings.ParseProject(a.Name, *a.Value)
		if err != nil {
			return nil, err
		}
		if to.To, err = settings.Raw(v); err != nil {
			return nil, err
		}
	}
	moves := []settings.Move{to}
	if a.Name == "agent" && !s.sameAgent(p.ID, a.Value) {
		moves = append(moves, settings.Move{Name: "model"}) // as settingslog.Make does
	}
	return moves, nil
}

// projectRaw is what p has for its setting name now, nil for nothing of its own.
func (s *Server) projectRaw(p work.Project, name string) (json.RawMessage, error) {
	switch name {
	case "name", "repo":
		p, err := s.project(p.ID)
		if err != nil {
			return nil, err
		}
		if name == "repo" {
			return rawText(p.Repo)
		}
		return rawText(p.Name)
	}
	return settings.RawValue(paths.ProjectSettings(p.ID), name)
}

// projectSettingLabel is what a project's page in Settings calls its setting
// name.
func projectSettingLabel(name string) string {
	switch name {
	case "name":
		return "Name"
	case "repo":
		return "Git repo"
	}
	for _, one := range settings.ProjectList() {
		if one.Name == name {
			return one.Label
		}
	}
	return name
}

// askForProject asks the user about moves, one change to p's settings, from a
// session that isn't in p. same is that it would change nothing, so it wasn't
// asked about and isn't to be made.
func (s *Server) askForProject(p work.Project, moves []settings.Move, ask asker) (same bool, _ error) {
	d := s.declared()
	has := func(m settings.Move) (json.RawMessage, error) {
		if m.Name == "repo" && m.To == nil {
			// Clearing it forgets the one worked out from its tabs too.
			now, err := s.project(p.ID)
			if err != nil {
				return nil, err
			}
			return rawText(cmp.Or(now.Repo, now.LastRepo))
		}
		return s.projectRaw(p, m.Name)
	}
	was := make([]json.RawMessage, len(moves))
	for i, m := range moves {
		var err error
		if was[i], err = has(m); err != nil {
			return false, err
		}
	}
	if settings.SameValue(was[0], moves[0].To) {
		return true, nil
	}
	says := func(whole bool) string {
		var parts []string
		for i, m := range moves {
			if settings.SameValue(was[i], m.To) {
				continue
			}
			part := "Now: " + oldValue(d, m.Name, was[i], "not set") + "\nIt would be: " + newValue(d, m.Name, m.To, "not set", whole)
			if i > 0 {
				part = "This changes with it: " + projectSettingLabel(m.Name) + "\n" + part
			}
			parts = append(parts, part)
		}
		return strings.Join(parts, "\n\n")
	}
	q := questionArgs{Title: fmt.Sprintf("Change %q in the settings of %s?", projectSettingLabel(moves[0].Name), claude.OneLine(p.Name)), Yes: "change it", Body: says(false)}
	if whole := says(true); whole != q.Body {
		q.Whole = whole
	}
	for _, one := range s.settingsOf(p) {
		if one.Name == moves[0].Name && one.About != "" {
			q.Body += "\n\n" + one.About
			if q.Whole != "" {
				q.Whole += "\n\n" + one.About
			}
		}
	}
	if err := saidYes(ask(q)); err != nil {
		return false, err
	}
	for i, m := range moves {
		if now, err := has(m); err != nil {
			return false, err
		} else if !settings.SameValue(now, was[i]) {
			return false, errChangedMeanwhile
		}
	}
	return false, nil
}

// undoMoves is what putting back c, a change to p's settings, would do, or why
// it can't be.
func (s *Server) undoMoves(p work.Project, c settingslog.Change) ([]settings.Move, error) {
	switch {
	case c.Undone:
		return nil, settingslog.ErrUndone
	case c.Hidden:
		return nil, settingslog.ErrHidden
	}
	back := append([]settings.Move{c.Move}, c.With...)
	for i, m := range back {
		now, err := s.projectRaw(p, m.Name)
		if err != nil {
			return nil, err
		}
		if !settings.SameValue(now, m.To) {
			return nil, fmt.Errorf("%s has been changed since, so it's left as it is", m.Name)
		}
		back[i].From, back[i].To = m.To, m.From
	}
	if c.Name == "name" || c.Name == "repo" {
		if p.Home != "" {
			return nil, fmt.Errorf("%q is the home of %s now, so its %s stays as it is", p.Name, p.Home, c.Name)
		}
		var name string
		if c.Name == "name" && json.Unmarshal(c.From, &name) == nil {
			if other := s.namedSame(p, name); other != "" {
				return nil, fmt.Errorf("another project is called %q now (%s)", name, other)
			}
		}
		var repo string
		if c.Name == "repo" && json.Unmarshal(c.From, &repo) == nil && repo != "" {
			if _, err := s.resolveRepo(repo); err != nil {
				return nil, err
			}
		}
	}
	return back, nil
}

// projectAnswer is project id's settings, or the one called name.
func (s *Server) projectAnswer(id, name string, made changeMade) (any, error) {
	p, err := s.project(id)
	if err != nil {
		return nil, err
	}
	out := projectSettingsAnswer{Project: p.ID, Settings: []projectSetting{}, changeMade: made}
	for _, problem := range s.projectSettings(p.ID).Problems {
		out.Problems = append(out.Problems, setupfile.ProblemSaid(problem))
	}
	for _, v := range s.settingsOf(p) {
		if name == "" || v.Name == name {
			if made != (changeMade{}) {
				v.About = ""
			}
			if slices.ContainsFunc([]any{v.Value.Value, v.Main, v.Project}, func(one any) bool { // the main one can be, and not the project's
				raw, err := settings.Raw(one)
				return err == nil && setupfile.LooksSecret(v.Name, raw)
			}) {
				v.Value.Value, v.Main, v.Project, v.NotShown = nil, nil, nil, looksSecret
			}
			out.Settings = append(out.Settings, v)
		}
	}
	if len(out.Settings) == 0 {
		return nil, errors.New(name + " isn't a setting a project can have")
	}
	return out, nil
}

// settingsOf is everything that can be set for p: its name and repo, and its
// settings.
func (s *Server) settingsOf(p work.Project) []projectSetting {
	record := func(name, value, about string) projectSetting {
		v := settings.Value{Name: name, Value: value, From: settings.FromDefault}
		if value != "" {
			v.Project, v.From = value, settings.FromProject
		}
		return projectSetting{Value: v, About: about}
	}
	out := []projectSetting{
		record("name", p.Name, "The project's name. Its id stays the same."),
		record("repo", p.Repo, "The repo it's about, by name or as a folder in it. Without one InOut works it out."),
	}
	about := map[string]string{}
	for _, set := range settings.ProjectList() {
		about[set.Name] = cmp.Or(set.Own, set.About)
	}
	for _, v := range s.projectSettings(p.ID).Values {
		out = append(out, projectSetting{Value: v, About: about[v.Name]})
	}
	return out
}

// ownSettings is the settings call for InOut's own.
func (s *Server) ownSettings(a settingsAsked, who by, ask asker) (any, error) {
	if a.Value == nil && !a.Clear {
		return s.ownAnswer(a.Name, changeMade{})
	}
	c := settingslog.Change{By: who.name, Tab: who.tab, Move: settings.Move{Name: a.Name}, Declared: s.declared()}
	if a.Clear {
		var err error
		if c.Name, err = ownName(a.Name); err != nil {
			return nil, err
		}
	} else {
		if _, err := ownName(a.Name); err != nil {
			return nil, err
		}
		name, to, err := settings.Parse(a.Name, *a.Value, c.Declared)
		if err != nil {
			return nil, err
		}
		if twice(to) {
			return nil, fmt.Errorf("a name is in that value for %s twice, and only one would count", name)
		}
		if name == "standingProjects" {
			was, err := settings.RawValue(s.settingsFile, name)
			if err != nil {
				return nil, err
			}
			// Their prompts are typed as they are. One that's there already is the user's.
			had := hiddenIn(was)
			for _, v := range hiddenIn(to) {
				if !slices.Contains(had, v) {
					return nil, fmt.Errorf("that value has characters in it that don't show, which the user couldn't see. The first is %s: take them out", unseen.First(v))
				}
			}
			if setupfile.OverHiddenPrompt(was, to) {
				return nil, errors.New("one of those projects has a prompt that wasn't shown to you, and this would write over it: give it a new prompt, or the user can make the change in Settings")
			}
		}
		if name == "theme" {
			if err := s.themesThere(to); err != nil {
				return nil, err
			}
		}
		c.Name, c.To = name, to
	}
	if c.Name == "agent" {
		if err := s.withoutModel(&c); err != nil {
			return nil, err
		}
	}
	if err := s.newMistakes(c); err != nil {
		return nil, err
	}
	if err := s.askSettings(ask, append([]settings.Move{c.Move}, c.With...), false); err != nil {
		return nil, err
	}
	c, err := noted(settingslog.Make(s.settingsFile, paths.SettingChanges(), c))
	if err != nil {
		return nil, err
	}
	s.settingsChanged(nil)
	s.tellSettingsNoted()
	return s.ownAnswer(c.Name, madeOf(c))
}

// allSettings is what clear is given in place of a setting's name to put them
// all back.
const allSettings = "all"

// clearSettings takes every setting of InOut's own out of the file as one
// change, which one undo brings back, as the settings page does. One that undo
// couldn't bring back stays. The user is always asked.
func (s *Server) clearSettings(who by, ask asker) (any, error) {
	d, file := s.declared(), settings.Read(s.settingsFile)
	var names, stay []string
	add := func(name string) {
		had := file.Taken(name)
		now, err := settings.RawValue(s.settingsFile, name)
		switch {
		case len(had) == 0 || err != nil || now == nil:
		case settingslog.Returns(settings.Move{Name: name}, had, d):
			names = append(names, name)
		default:
			stay = append(stay, setupfile.Said(visible(name)))
		}
	}
	for _, v := range settings.List() {
		if v.Name != "plugins" {
			add(v.Name)
		}
	}
	raw, err := settings.RawValue(s.settingsFile, "plugins")
	if err != nil {
		return nil, err
	}
	var plugins map[string]json.RawMessage
	if raw != nil && json.Unmarshal(raw, &plugins) != nil {
		stay = append(stay, "plugins")
	}
	for _, id := range slices.Sorted(maps.Keys(plugins)) {
		var its map[string]json.RawMessage
		if json.Unmarshal(plugins[id], &its) != nil {
			stay = append(stay, setupfile.Said(visible("plugins."+id)))
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(its)) {
			if strings.Contains(id+key, ".") { // a name with one can't be said
				stay = append(stay, setupfile.Said(visible("plugins."+id+"."+key)))
				continue
			}
			add("plugins." + id + "." + key)
		}
	}
	left := ""
	if len(stay) > 0 {
		left = "left as they are, as undo couldn't bring them back: " + strings.Join(stay, ", ")
	}
	if len(names) == 0 {
		return nil, errors.New(cmp.Or(left, "every setting is as InOut comes already"))
	}
	var moves []settings.Move
	for _, name := range names {
		moves = append(moves, settings.Move{Name: name})
	}
	if err := s.askSettings(ask, moves, true); err != nil {
		return nil, err
	}
	c, err := noted(settingslog.Make(s.settingsFile, paths.SettingChanges(),
		settingslog.Change{By: who.name, Tab: who.tab, Move: moves[0], With: moves[1:], Declared: d, Backable: true}))
	if err != nil {
		return nil, err
	}
	s.settingsChanged(nil)
	s.tellSettingsNoted()
	made := madeOf(c)
	for _, more := range []string{fmt.Sprintf("%d put back as InOut comes", len(names)), left} {
		if more != "" {
			made.Note = strings.TrimPrefix(made.Note+"; "+more, "; ")
		}
	}
	return ownSettingsAnswer{Settings: []ownSetting{}, changeMade: made}, nil
}

// longestList is how many settings a question gives some lines each. More are
// run together.
const longestList = 3

// shortly is an old value cut short, for a question about many. The new one
// never is, as it's what the user says yes to.
func shortly(value string) string {
	if r := []rune(value); len(r) > 30 {
		return string(r[:30]) + "…"
	}
	return value
}

// ownName is name as the list of InOut's own settings has it, or why it isn't
// one of them.
func ownName(name string) (string, error) {
	if set, ok := settings.Named(name); ok {
		return set.Name, nil
	}
	if name == "name" || name == "repo" || settings.ForProject(name) == nil {
		return "", fmt.Errorf("%s is one of a project's settings: say which project, or \"this\" for the one you're in", name)
	}
	any := "0"
	if strings.Count(name, ".") == 1 { // a whole plugin's
		any = "{}"
	}
	name, _, err := settings.Parse(name, any, nil) // one inside plugins
	return name, err
}

// withoutModel checks that c's agent is one there is, and takes out the model
// chosen for the one before it, as changing a project's does.
func (s *Server) withoutModel(c *settingslog.Change) error {
	if c.To != nil {
		var id string
		if err := json.Unmarshal(c.To, &id); err != nil {
			return err
		}
		if _, _, err := agent.Open(paths.Agents()).Get(id); id != "" && err != nil {
			return errors.New(setupfile.FileWhy(paths.ConfigDir(), "agent", id, err))
		}
	}
	was, err := settings.RawValue(s.settingsFile, "agent")
	if err == nil && !settings.SameValue(was, c.To) {
		c.With = []settings.Move{{Name: "model"}}
	}
	return err
}

// themesThere is why to, a theme setting, can't be had: a theme it names isn't
// there or won't read.
func (s *Server) themesThere(to json.RawMessage) error {
	var c settings.ThemeChoice
	if err := json.Unmarshal(to, &c); err != nil {
		return err
	}
	for _, light := range []bool{true, false} {
		if _, err := theme.Load(s.themeDir(), c.For(light)); err != nil {
			return errors.New(setupfile.FileWhy(s.themeDir(), "theme", c.For(light), err))
		}
	}
	return nil
}

// askSettings puts moves, one change, to the user when any is of a setting only
// they may change, or always. The error is why it isn't to go ahead.
func (s *Server) askSettings(ask asker, moves []settings.Move, always bool) error {
	d := s.declared()
	was := make([]json.RawMessage, len(moves))
	var parts, wholes, shorts []string
	var one settings.Setting
	costs := ""                                // what those that spend the user's plan say of it
	asks, text, secret := always, false, false // the last two are why it can't be undone
	var prompts []string                       // whose, that aren't shown, would go
	for i, m := range moves {
		var err error
		if was[i], err = settings.RawValue(s.settingsFile, m.Name); err != nil {
			return err
		}
		if settings.SameValue(was[i], m.To) {
			continue
		}
		asks = asks || settings.AsksFirst(m.Name, m.To)
		if m.Name == "standingProjects" {
			prompts = setupfile.HiddenPromptsGone(was[i], m.To)
		}
		set, known := settings.Named(m.Name)
		label := setupfile.Said(visible(m.Name)) // a name in the file can be one too
		if known {
			label = fmt.Sprintf("%s (%s)", set.Label, m.Name)
		}
		one = set
		if known && set.Costs && settings.SameValue(m.To, json.RawMessage("true")) {
			costs += "\n\n" + set.Label + ": " + set.About
		}
		part, whole := label+"\n"+wasAndWouldBe(d, m.Name, was[i], m.To, false), label+"\n"+wasAndWouldBe(d, m.Name, was[i], m.To, true)
		if !settingslog.Keeps(settings.Move{Name: m.Name, From: was[i], To: m.To}, d) {
			text, secret = text || aPluginsSetting(m.Name), secret || !aPluginsSetting(m.Name)
		}
		parts, wholes = append(parts, part), append(wholes, whole)
		if m.To == nil {
			shorts = append(shorts, label+", now "+shortly(oldValue(d, m.Name, was[i], "InOut's default")))
		} else {
			shorts = append(shorts, label+" to "+newValue(d, m.Name, m.To, "InOut's default", false))
		}
	}
	if !asks {
		return nil
	}
	q := questionArgs{Title: fmt.Sprintf("Change %d of your settings?", len(parts)), Yes: "change them",
		Body: strings.Join(parts, "\n\n"), Whole: strings.Join(wholes, "\n\n")}
	if len(parts) > longestList {
		// The window doesn't take a yes to more than it has room for.
		q.Body = strings.Join(shorts, "; ") + "."
		if !slices.ContainsFunc(moves, func(m settings.Move) bool { return m.To != nil }) {
			q.Body = "They'd all go back to InOut's defaults: " + q.Body
		}
		q.Body += " v shows each in full."
	}
	if len(parts) == 1 {
		q.Title, q.Yes = fmt.Sprintf("Change %q in your settings?", cmp.Or(one.Label, "a plugin's setting")), "change it"
		if one.About != "" {
			q.Body, q.Whole = q.Body+"\n\n"+one.About, q.Whole+"\n\n"+one.About
		}
	}
	if len(parts) > 1 {
		q.Body, q.Whole = q.Body+costs, q.Whole+costs
	}
	kept := ""
	if len(prompts) > 0 {
		kept = "\n\nThis takes away the prompt " + strings.Join(prompts, " and the one ") + " has now, which isn't shown as it may have a password in it."
	}
	switch {
	case secret:
		kept += "\n\nThis can't be undone, as something in it looks like a password or key, and InOut doesn't keep those."
	case text:
		kept += "\n\nThis can't be undone, as InOut doesn't keep a plugin's text."
	}
	q.Body, q.Whole = q.Body+kept, q.Whole+kept
	if q.Whole == q.Body {
		q.Whole = ""
	}
	if err := saidYes(ask(q)); err != nil {
		return err
	}
	// The answer can take minutes, and was to what the question said.
	for i, m := range moves {
		if now, err := settings.RawValue(s.settingsFile, m.Name); err != nil {
			return err
		} else if !settings.SameValue(now, was[i]) {
			return fmt.Errorf("%s changed while the user was being asked, so nothing was done: read it again", m.Name)
		}
	}
	return nil
}

// wasAndWouldBe is a setting's old and new value for the question. Of a table
// it's only the entries that differ. The new one is whole, as it's what the user
// says yes to, but a plugin's text is only that with whole. An old one that
// mayn't be shown never is.
func wasAndWouldBe(d settings.PluginSettings, name string, was, to json.RawMessage, whole bool) string {
	before, after := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	table := func(raw json.RawMessage, into *map[string]json.RawMessage) bool {
		return raw == nil || !twice(raw) && json.Unmarshal(raw, into) == nil
	}
	if !insideAPlugin(name) && (was != nil || to != nil) && table(was, &before) && table(to, &after) && len(before)+len(after) > 0 {
		all := maps.Clone(before)
		maps.Copy(all, after)
		var lines []string
		for _, key := range slices.Sorted(maps.Keys(all)) {
			if settings.SameValue(before[key], after[key]) {
				continue
			}
			lines = append(lines, fmt.Sprintf("%s: %s, and would be %s", setupfile.Said(visible(key)), oldValue(d, name+"."+key, before[key], "not there now"),
				newValue(d, name+"."+key, after[key], "taken out", whole)))
		}
		return strings.Join(lines, "\n")
	}
	return "Now: " + oldValue(d, name, was, "InOut's default") + "\nIt would be: " + newValue(d, name, to, "InOut's default", whole)
}

func oldValue(d settings.PluginSettings, name string, v json.RawMessage, none string) string {
	safe, why := showable(d, name, v)
	if v != nil && safe == nil {
		if why == looksSecret {
			return "something that looks like a password or key"
		}
		return notShown
	}
	return oneLine(safe, none)
}

// newValue is v for the question. A plugin's text says how long it is until the
// user has pressed the key that shows it, which is whole.
func newValue(d settings.PluginSettings, name string, v json.RawMessage, none string, whole bool) string {
	if v == nil || !aPluginsSetting(name) {
		return oneLine(v, none)
	}
	safe, why := showable(d, name, v)
	switch {
	case why == "":
		return oneLine(safe, none)
	case whole:
		return oneLine(v, none) + " · v hides it"
	case safe != nil:
		return oneLine(safe, none) + " · v shows it"
	}
	var text string
	if json.Unmarshal(v, &text) != nil {
		return "a new value, not shown · v shows it"
	}
	return fmt.Sprintf("a new text of %s, not shown · v shows it", plural(utf8.RuneCountInString(text), "character"))
}

// inQuotes is each text in JSON, names included.
var inQuotes = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// oneLine is v on one line, with nothing in it that can't be seen. A letter it
// has as a number, as JSON may, is the letter.
func oneLine(v json.RawMessage, none string) string {
	var line bytes.Buffer
	if v == nil || json.Compact(&line, v) != nil {
		return none
	}
	return visible(inQuotes.ReplaceAllStringFunc(line.String(), func(quoted string) string {
		var text string
		var out bytes.Buffer
		plain := json.NewEncoder(&out)
		plain.SetEscapeHTML(false)
		if json.Unmarshal([]byte(quoted), &text) != nil || plain.Encode(text) != nil {
			return quoted
		}
		return strings.TrimSuffix(out.String(), "\n")
	}))
}

// visible is text with each character that has no mark of its own, or turns
// others round, as its number: a line break, an escape, a zero-width space, or
// a letter or mark that is blank.
func visible(text string) string {
	var out strings.Builder
	for _, r := range text {
		if unicode.IsPrint(r) && r != '\u2800' && !unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) {
			out.WriteRune(r)
		} else {
			out.WriteString(strings.Trim(strconv.QuoteRuneToASCII(r), "'"))
		}
	}
	return out.String()
}

// newMistakes is why c would put a mistake in the settings file that isn't
// there now, or nil.
func (s *Server) newMistakes(c settingslog.Change) error {
	next := settings.Read(s.settingsFile)
	mistakes := func(f settings.File) (out []string) {
		set, _ := f.Settings(settings.Settings{})
		for _, p := range set.Problems {
			out = append(out, p.Text)
		}
		for _, p := range keys.OwnProblems(set) {
			out = append(out, p.Text)
		}
		return out
	}
	before := mistakes(next)
	for _, m := range append([]settings.Move{c.Move}, c.With...) {
		var err error
		if m.To == nil {
			next, err = next.Without(m.Name)
		} else {
			next, err = next.With(m.Name, m.To)
		}
		if err != nil {
			return err
		}
	}
	for _, text := range mistakes(next) {
		if !slices.Contains(before, text) {
			return errors.New(setupfile.Said(text))
		}
	}
	return nil
}

// ownAnswer is InOut's own settings in short, or the one called name in full.
func (s *Server) ownAnswer(name string, made changeMade) (any, error) {
	if name != "" {
		var err error
		if name, err = ownName(name); err != nil {
			return nil, err
		}
	}
	d := s.declared()
	set, err := settings.Load(s.settingsFile)
	out := ownSettingsAnswer{Settings: []ownSetting{}, changeMade: made}
	for _, p := range set.Problems {
		out.Problems = append(out.Problems, setupfile.ProblemSaid(p))
	}
	if err != nil && len(out.Problems) == 0 {
		return nil, err
	}
	for _, v := range settings.List() {
		if name != "" && v.Name != name {
			continue
		}
		raw, _ := settings.RawValue(s.settingsFile, v.Name)
		row := ownSetting{Name: v.Name, Label: v.Label, Value: v.Value(set), Set: raw != nil, AsksFirst: settings.AsksFirst(v.Name, nil)}
		row.hide(d, raw)
		if name != "" && made == (changeMade{}) {
			row.About, row.Applies = v.About, string(v.Applies)
			if v.Choices != nil {
				for _, c := range v.Choices() {
					row.Choices = append(row.Choices, c.Value)
				}
			}
			if v.Name == "theme" {
				for _, t := range theme.Files(s.themeDir()).List() {
					row.Choices = append(row.Choices, t.ID)
				}
			}
		}
		out.Settings = append(out.Settings, row)
	}
	if len(out.Settings) == 0 { // one inside plugins, which the list doesn't have
		raw, err := settings.RawValue(s.settingsFile, name)
		if err != nil {
			return nil, err
		}
		row := ownSetting{Name: name, Label: name, Set: raw != nil, AsksFirst: true}
		if raw != nil {
			row.Value = raw
		}
		row.hide(d, raw)
		out.Settings = append(out.Settings, row)
	}
	return out, nil
}

// hide leaves out of the value what isn't to be shown: raw is what the file has,
// and an answer goes to a model.
func (o *ownSetting) hide(d settings.PluginSettings, raw json.RawMessage) {
	safe, left := showable(d, o.Name, raw)
	switch {
	case left == "":
		return
	case safe == nil:
		o.Value = nil
	default:
		o.Value = safe
	}
	o.NotShown = left
}

// notShown stands for a value that isn't shown.
const notShown = "set, not shown"

// showable is raw, the value of the setting called name, with notShown for each
// part that mayn't be shown, and why, "" when all of it may. It's nil when none
// of it may.
func showable(d settings.PluginSettings, name string, raw json.RawMessage) (safe json.RawMessage, why string) {
	if raw == nil {
		return nil, ""
	}
	if !aPluginsSetting(name) {
		hidden := false
		if name == "standingProjects" { // first, so one prompt doesn't hide the other projects
			raw, hidden = setupfile.StandingSaid(raw)
		}
		switch {
		case raw != nil && setupfile.LooksSecret(name, raw):
			return nil, looksSecret
		case hidden:
			return raw, promptText
		}
		return raw, ""
	}
	const pluginText = "only a switch, a number or a choice of a plugin's is shown, and changing any other can't be undone"
	var table map[string]json.RawMessage
	if !insideAPlugin(name) && !twice(raw) && json.Unmarshal(raw, &table) == nil && table != nil {
		hidden := 0 // how many names are
		for key, v := range maps.Clone(table) {
			part, left := showable(d, name+"."+key, v)
			if left != "" {
				why = pluginText
			}
			if part == nil {
				part, _ = settings.Raw(notShown)
			}
			delete(table, key)
			if setupfile.Said(key) != key {
				why, hidden = pluginText, hidden+1
				key = fmt.Sprintf("name %d, %s", hidden, setupfile.NotSaid)
			}
			table[key] = part
		}
		safe, _ = settings.Raw(table)
		return safe, why
	}
	if d.Shows(name, raw) {
		return raw, ""
	}
	return nil, pluginText
}

func aPluginsSetting(name string) bool {
	return name == "plugins" || strings.HasPrefix(name, "plugins.")
}

// insideAPlugin is whether name is something in a plugin's table, and not the
// table: plugins.<id>.<key>.
func insideAPlugin(name string) bool {
	return aPluginsSetting(name) && strings.Count(name, ".") > 1
}

// twice is whether raw has a table anywhere in it with a name there twice, of
// which reading it as a map would only give the last.
func twice(raw json.RawMessage) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	found := false
	var read func() error
	read = func() error {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		open, ok := t.(json.Delim)
		if !ok {
			return nil
		}
		names := map[any]bool{}
		for dec.More() {
			if open == '{' {
				name, err := dec.Token()
				if err != nil {
					return err
				}
				found = found || names[name]
				names[name] = true
			}
			if err := read(); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	}
	return read() == nil && found
}

// declared is what the plugins here say their settings can be, which is what
// decides whether one's value may be shown and kept to put back.
func (s *Server) declared() settings.PluginSettings {
	out := settings.PluginSettings{}
	for _, p := range s.host.Catalogue().Plugins {
		for _, set := range p.Manifest.Settings {
			out["plugins."+p.Manifest.ID+"."+set.Key] = settings.PluginSetting{Type: set.Type, Choices: set.Choices, Min: set.Min, Max: set.Max}
		}
	}
	return out
}

// settingChange is one line of the list of changes.
type settingChange struct {
	ID      string          `json:"id"`
	At      string          `json:"at"`
	By      string          `json:"by"`
	Project string          `json:"project,omitempty"`
	Name    string          `json:"name"`
	From    json.RawMessage `json:"from,omitempty"`
	To      json.RawMessage `json:"to,omitempty"`
	With    []settings.Move `json:"with,omitempty"`
	Undone  bool            `json:"undone,omitempty"`
	Undoes  string          `json:"undoes,omitempty"`
}

// settingChanges is the last changes r may undo, newest first.
func (s *Server) settingChanges(r store.TabRecord) (any, error) {
	all, err := settingslog.Changes(paths.SettingChanges(), 0)
	if err != nil {
		return nil, err
	}
	d := s.declared()
	out := []settingChange{}
	for _, c := range all {
		if len(out) == listedChanges {
			break
		}
		if c.Project != "" {
			if _, err := s.settingsProject(r, c.Project); err != nil && !errors.As(err, new(needsYes)) {
				continue
			}
		}
		with := slices.Clone(c.With)
		for i, m := range with {
			with[i].From, with[i].To = listed(d, m.Name, m.From), listed(d, m.Name, m.To)
		}
		out = append(out, settingChange{ID: c.ID, At: c.At.Format("2006-01-02 15:04:05"), By: cmp.Or(c.By, "the user"), Project: c.Project,
			Name: c.Name, From: listed(d, c.Name, c.From), To: listed(d, c.Name, c.To), With: with, Undone: c.Undone, Undoes: c.Undoes})
	}
	return out, nil
}

// listed is a value as the list of changes gives it.
func listed(d settings.PluginSettings, name string, v json.RawMessage) json.RawMessage {
	safe, _ := showable(d, name, v)
	if v != nil && safe == nil {
		safe, _ = settings.Raw(notShown)
	}
	return safe
}

// undoSetting puts back the change id, whoever made it, asking first when the
// setting is one only the user may change.
func (s *Server) undoSetting(r store.TabRecord, id string, who by, ask asker) (any, error) {
	all, err := settingslog.Changes(paths.SettingChanges(), 0)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(all, func(c settingslog.Change) bool { return c.ID == id })
	if at < 0 {
		return nil, errors.New("that change isn't in the list: changes gives the last ones with their ids")
	}
	c := all[at]
	if c.Project != "" {
		p, err := s.settingsProject(r, c.Project)
		asked := errors.As(err, new(needsYes))
		if asked {
			moves, why := s.undoMoves(p, c)
			if why != nil {
				return nil, why
			}
			_, err = s.askForProject(p, moves, ask)
		} else if err == nil {
			_, err = s.undoMoves(p, c) // before the user is asked for nothing
		}
		if err != nil {
			return nil, err
		}
		if !c.Undone && !(asked && strings.EqualFold(c.Name, whenStuckName)) {
			if err := s.askBudgetChange(ask, p, c.Name, nil, c.From); err != nil {
				return nil, err
			}
		}
		back, err := noted(s.undoForProjectAs(p.ID, c, who))
		if err != nil {
			return nil, err
		}
		if mainAgent(r, s.mainOf) {
			s.logAct(r, loggedAct{Did: "put back " + c.Name, Project: p.ID})
		}
		return s.projectAnswer(p.ID, c.Name, madeOf(back))
	}
	if !c.Undone && !c.Hidden { // else Undo says why not
		back := append([]settings.Move{c.Move}, c.With...)
		for i, m := range back {
			if !aPluginsSetting(m.Name) && !settingslog.Keeps(m, s.declared()) {
				return nil, errors.New("that change can't be undone, as what was there looks like it has a password in it, and InOut doesn't keep those now")
			}
			back[i].From, back[i].To = m.To, m.From
			now, err := settings.RawValue(s.settingsFile, m.Name)
			if err != nil {
				return nil, err
			}
			if !settings.SameValue(now, m.To) {
				return nil, fmt.Errorf("%s has been changed since, so it's left as it is", m.Name)
			}
			if m.Name == "theme" && m.From != nil {
				if err := s.themesThere(m.From); err != nil {
					return nil, err
				}
			}
		}
		if err := s.askSettings(ask, back, false); err != nil {
			return nil, err
		}
	}
	undo, err := noted(settingslog.Undo(s.settingsFile, paths.SettingChanges(), settingslog.Change{ID: id, By: who.name, Tab: who.tab, Declared: s.declared()}))
	if err != nil {
		return nil, err
	}
	s.settingsChanged(nil)
	s.tellSettingsNoted()
	made := madeOf(undo)
	if n := len(undo.With); n > 0 {
		with := fmt.Sprintf("%d other settings that changed with it were put back too", n)
		if n == 1 {
			with = undo.With[0].Name + " changed with it, and was put back too"
		}
		if made.Note != "" {
			with = made.Note + "; " + with
		}
		made.Note = with
	}
	return s.ownAnswer(c.Name, made)
}
