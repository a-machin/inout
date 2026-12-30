package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/configfile"
)

// This file is a project's own settings: a settings.json in the project's
// folder with only what differs from the main one. Agents can write there,
// so it never holds a command.

// Level is where a value came from.
type Level string

const (
	FromProject Level = "project" // the project's own settings.json
	FromMain    Level = "main"    // the person's settings.json
	FromDefault Level = "default"
)

// Value is one setting as a project sees it.
type Value struct {
	Name  string `json:"name"`
	Value any    `json:"value"` // the one that counts
	From  Level  `json:"from"`
	// Project and Main are what each file has. nil is not set, which isn't
	// the same as set to "".
	Project any `json:"project,omitempty"`
	Main    any `json:"main,omitempty"`
}

// Project is a project's settings: every one a project can have, and what is
// wrong in its file.
type Project struct {
	Values   []Value
	Problems []Problem
}

// Own is what the project set itself for name, and whether it did.
func (p Project) Own(name string) (any, bool) {
	for _, v := range p.Values {
		if v.Name == name {
			return v.Project, v.Project != nil
		}
	}
	return nil, false
}

// OwnText is Own for a setting that is text.
func (p Project) OwnText(name string) (string, bool) {
	v, _ := p.Own(name)
	text, ok := v.(string)
	return text, ok
}

// OwnBool is Own for a switch.
func (p Project) OwnBool(name string) (value, set bool) {
	v, _ := p.Own(name)
	value, set = v.(bool)
	return value, set
}

// OwnNumber is Own for a number.
func (p Project) OwnNumber(name string) (value int, set bool) {
	v, _ := p.Own(name)
	value, set = v.(int)
	return value, set
}

// Problem is one mistake in a settings file, the same as in any other of
// InOut's JSON files. Key is the setting's name, "" when it's the whole file.
type Problem = configfile.Problem

// MaxAbout is the most characters of a project's about.
const MaxAbout = 500

// maxFile is the biggest project's file read, in bytes.
const maxFile = 1 << 20

// projectOnly is the settings that aren't in the list of the main ones: what
// only a project has, and the agent and model, which have no row there yet.
var projectOnly = []Setting{
	{Name: "about", Label: "What it's for", Unset: "nothing written yet", Kind: Text, Applies: Now, def: "", check: checkAbout,
		About: "A sentence or two, shown under the project's name. Each new session in the project is given it too, so it knows what the work is.",
		Find:  "about description summary purpose"},
	{Name: "colour", Label: "Colour", Kind: Text, Applies: Now, def: "", check: checkColour,
		About: "Colours the project's name over its sessions, and puts a small mark beside it in the list on the left. For the project a repo gets when you add a main agent to it, the repo's heading is coloured instead.",
		Find:  "mark label tag"},
	{Name: "weekBudget", Label: "Stop project at % of account usage", Kind: Number, Max: 100, Step: 5, Unit: "%", Zero: "never", Applies: Now, def: 0,
		About: "This project's usage budget: once this much of your weekly Claude usage is gone, its sessions stop. It counts your whole account's usage, not only this project's.",
		Find:  "usage budget limit share of the week weekly tokens cost spend cap"},
	{Name: "weekBudgetStop", Label: "How to stop at that usage", Kind: Pick, Choices: said("finish", "finish up first", "now", "at once"), Applies: Now, def: "finish",
		About: "Finish up first: from 2% before, each session finishes its step, commits and leaves a file to carry on from. At once: each is paused where it is, with nothing committed.",
		Find:  "how it stops usage budget graceful pause wrap up"},
}

// OnlyAProjects reports whether only a project has the setting called name.
func OnlyAProjects(name string) bool {
	return slices.ContainsFunc(projectOnly, func(s Setting) bool { return s.Name == name }) && !slices.ContainsFunc(List(), func(s Setting) bool { return s.Name == name })
}

// ProjectList is every setting a project can have, in the order its page
// shows them: those only a project has, and those of the main ones it can
// have its own of.
func ProjectList() []Setting {
	var out []Setting
	for _, s := range List() {
		if s.Project {
			s.main = true
			if s.Own != "" {
				s.About = s.Own
			}
			out = append(out, s)
		}
	}
	at := 0
	for _, s := range projectOnly {
		if slices.ContainsFunc(out, func(o Setting) bool { return o.Name == s.Name }) {
			continue // the main list has it now
		}
		elsewhereMu.Lock()
		if f := elsewhere[s.Name]; f != nil {
			s.Kind, s.Choices = Pick, f
		}
		elsewhereMu.Unlock()
		out = slices.Insert(out, at, s)
		at++
	}
	return out
}

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func checkColour(value any) error {
	if text, _ := value.(string); !hexColour.MatchString(text) {
		return errors.New("has to be a colour as #rrggbb, such as #88c0d0")
	}
	return nil
}

// CheckAbout says why about won't do as a project's about, nil when it will.
func CheckAbout(about string) error {
	if err := checkAbout(about); err != nil {
		return fmt.Errorf("about %w", err)
	}
	return nil
}

func checkAbout(v any) error {
	value, _ := v.(string)
	if strings.ContainsFunc(value, func(r rune) bool { return r != '\n' && r != '\t' && unicode.IsControl(r) }) {
		return errors.New("has characters in it that aren't text")
	}
	if utf8.RuneCountInString(value) > MaxAbout {
		return fmt.Errorf("can't be longer than %d characters", MaxAbout)
	}
	return nil
}

// ForProject is nil when a project can have the setting called name, or why not.
func ForProject(name string) error {
	_, err := projectSettingNamed(name)
	return err
}

// projectSettingNamed is the setting a project can have called name, or why
// it can't have it.
func projectSettingNamed(name string) (Setting, error) {
	for _, p := range ProjectList() {
		if p.Name == name {
			return p, nil
		}
	}
	if _, ok := Named(name); ok || objectNamed(name) != "" {
		return Setting{}, fmt.Errorf("%s can't be set for one project", name)
	}
	return Setting{}, fmt.Errorf("%s isn't a setting a project can have", shown(name))
}

// ProblemOf reports whether p is about the entry called name. Its Key may be a
// long name cut short.
func ProblemOf(p Problem, name string) bool { return p.Key == shown(name) }

// Shown is a name from the user's settings.json as it can be said and logged:
// one that looks like a password, pasted where a name goes, isn't.
func Shown(name string) string {
	if text, err := json.Marshal(name); err != nil || looksSecret != nil && looksSecret("", text) {
		return "a name that looks like a password"
	}
	return shown(name)
}

// shown is a name from a file made safe to put in a line on the screen.
func shown(name string) string {
	name = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40]) + "…"
	}
	return name
}

// taken is a value from a project's file, or on its way there, as s holds it:
// a string, a bool or an int. The error is why it won't do.
func (s Setting) taken(raw json.RawMessage) (any, error) {
	wrong := fmt.Errorf("%s has to be %s", s.Name, s.wants())
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	switch s.Kind {
	case Switch:
		if _, ok := v.(bool); !ok {
			return nil, wrong
		}
	case Number:
		n, ok := v.(float64)
		if !ok || n != float64(int(n)) {
			return nil, wrong
		}
		v = int(n)
	default:
		if _, ok := v.(string); !ok {
			return nil, wrong
		}
		if s.Name == "agent" || s.Name == "model" {
			s.Choices = nil // one that isn't installed is said when a session starts
		}
	}
	return v, s.Check(v)
}

// ParseProject is text, as typed or given by an agent, as the project setting
// called name holds it: "off" for a switch, "24" for a number.
func ParseProject(name, text string) (any, error) {
	s, err := projectSettingNamed(name)
	if err != nil {
		return nil, err
	}
	var v any = text
	switch word := strings.ToLower(strings.TrimSpace(text)); s.Kind {
	case Switch:
		switch word {
		case "true", "on", "yes":
			v = true
		case "false", "off", "no":
			v = false
		}
	case Number:
		if n, err := strconv.Atoi(word); err == nil {
			v = n
		}
	}
	raw, err := marshal(v)
	if err != nil {
		return nil, err
	}
	return s.taken(raw)
}

// ReadProject is what the settings are for the project whose own file is
// projectFile, over the main settings.json. A value that won't do, or that a
// project can't have, is a Problem and counts as not set. The error, which
// wraps ErrUnreadable and a Problem, is for a project's file that isn't a JSON
// object; a missing one is a project with nothing of its own. A main file
// that can't be read counts as empty: its own reader says what's wrong.
func ReadProject(mainFile, projectFile string) (Project, error) {
	var out Project
	own, err := readValues(projectFile, func(p Problem) { out.Problems = append(out.Problems, p) })
	if err != nil {
		return Project{}, err
	}
	main := mainValues(mainFile)
	ownAgent := own["agent"] != nil && own["agent"] != ""
	for _, p := range ProjectList() {
		v := Value{Name: p.Name, Value: p.Default(), From: FromDefault}
		if p.Name == "agent" {
			v.Value = "claude" // what an empty one means
		}
		if got, ok := main[p.Name]; ok && p.main {
			v.Main = got
			// An empty agent is the next level out, and a model goes with
			// the agent it was chosen for.
			if !(p.Name == "agent" && got == "") && !(p.Name == "model" && ownAgent) {
				v.Value, v.From = got, FromMain
			}
		}
		if got, ok := own[p.Name]; ok {
			v.Project = got
			if !(p.Name == "agent" && got == "") {
				v.Value, v.From = got, FromProject
			}
		}
		out.Values = append(out.Values, v)
	}
	return out, nil
}

// readValues is the settings in path that a project can have, by name. Each
// other name, and each value that won't do, is given to problem.
func readValues(path string, problem func(Problem)) (map[string]any, error) {
	// Agents can write there, so it may be anything: a pipe would never end.
	fi, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	case !fi.Mode().IsRegular():
		return nil, &Problem{Path: path, Text: "it isn't an ordinary file"}
	case fi.Size() > maxFile:
		return nil, &Problem{Path: path, Text: "it's over 1 MB, too big for settings"}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	entries, err := parseObject(data)
	if err != nil {
		return nil, unreadable(path, data, err)
	}
	out := map[string]any{}
	refused := "" // the last agent, if it won't do
	for _, e := range entries {
		p, err := projectSettingNamed(e.key)
		if err == nil {
			if string(e.value) == "null" {
				continue // not set
			}
			var v any
			if v, err = p.taken(e.value); err == nil {
				out[p.Name] = v
				if p.Name == "agent" {
					refused = ""
				}
				continue
			}
		}
		if e.key == "agent" {
			refused = e.key
		}
		problem(Problem{Path: path, Line: lineAt(data, e.at), Key: shown(e.key), Text: err.Error()})
	}
	if refused != "" {
		delete(out, "agent")
		delete(out, "model") // it was chosen for that agent
	}
	return out, nil
}

// NotJSON starts the Problem of a file that isn't JSON.
const NotJSON = "it isn't JSON InOut can read: "

// unreadable is err, from parsing data, as an error that wraps ErrUnreadable
// and the Problem with its line. It has none of the file's own text, not even
// the character Go names, as what's there may be a password or key.
func unreadable(path string, data []byte, err error) error {
	p := &Problem{Path: path, Text: NotJSON + err.Error()}
	cut := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(err.Error(), "unexpected end")
	var syntax *json.SyntaxError
	var v any
	if whole := json.Unmarshal(data, &v); errors.As(whole, &syntax) || errors.As(err, &syntax) { // read in parts, where it is can be a line out
		p.Text = NotJSON + "there's a mistake in it"
		p.Line = lineAt(data, int(syntax.Offset)-1)
	} else if len(bytes.TrimSpace(data)) > 0 {
		p.Line = lineAt(data, len(bytes.TrimRight(data, " \t\r\n"))-1)
	}
	if cut {
		p.Text = NotJSON + "it stops before its end"
	}
	return fmt.Errorf("%w: %w", ErrUnreadable, p)
}

// lineAt is the line, from 1, that byte at of data is on.
func lineAt(data []byte, at int) int {
	return 1 + bytes.Count(data[:min(max(at, 0), len(data))], []byte("\n"))
}

// ChangeProject sets what is in set in the project's settings file and takes
// the names in clear out of it, so they follow the main settings again, in
// one write. Nothing is written when any of it won't do. Changing or clearing
// the agent clears the model, which was chosen for it, unless set has one.
func ChangeProject(projectFile string, set map[string]any, clear []string) error {
	values := map[string]json.RawMessage{}
	for name, value := range set {
		p, err := projectSettingNamed(name)
		if err != nil {
			return err
		}
		if slices.Contains(clear, name) {
			return fmt.Errorf("%s is both set and cleared", name)
		}
		raw, err := marshal(value)
		if err != nil {
			return err
		}
		if _, err := p.taken(raw); err != nil {
			return err
		}
		values[name] = raw
	}
	for _, name := range clear {
		if _, err := projectSettingNamed(name); err != nil {
			return err
		}
	}
	return change(projectFile, func(entries []entry) ([]entry, error) {
		was := agentIn(entries)
		for _, p := range ProjectList() {
			if raw, ok := values[p.Name]; ok {
				entries = put(entries, p.Name, raw)
			}
		}
		drop := func(names ...string) {
			entries = slices.DeleteFunc(entries, func(e entry) bool { return slices.Contains(names, e.key) })
		}
		drop(clear...)
		if _, given := values["model"]; !given && agentIn(entries) != was {
			drop("model")
		}
		return entries, nil
	})
}

// agentIn is the agent entries set, "" for none.
func agentIn(entries []entry) (agent string) {
	for _, e := range entries {
		if e.key == "agent" {
			_ = json.Unmarshal(e.value, &agent) // one that isn't text is none
		}
	}
	return agent
}

// mainValues is what the main settings.json at path has set of what a project
// can have, as InOut itself reads it: a name in any case, a number brought
// into range. What won't do counts as not set.
func mainValues(path string) map[string]any {
	out, err := readValues(path, func(Problem) {})
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	entries, err := parseObject(data)
	if err != nil {
		return nil
	}
	s, was := defaults(), defaults()
	r := reader{path: path, data: data, s: &s, was: &was, given: map[string]string{}}
	r.object("", entries, 0)
	for _, set := range list {
		if !set.Project {
			continue
		}
		delete(out, set.Name)
		_, given := r.given[set.Name]
		wrong := slices.ContainsFunc(s.Problems, func(p Problem) bool { return p.Key == set.Name })
		if v := set.Value(s); given && !(wrong && v == set.Default()) {
			out[set.Name] = v
		}
	}
	return out
}
