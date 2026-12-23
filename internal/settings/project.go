package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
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

// Problem is one mistake in a settings file.
type Problem struct {
	Path string
	Line int    // from 1, or 0 when it isn't known
	Key  string // the setting's name, "" when the whole file won't read
	Text string // what is wrong, naming the setting
}

func (p Problem) Error() string {
	name := filepath.Base(p.Path)
	if p.Line > 0 {
		name = fmt.Sprintf("%s line %d", name, p.Line)
	}
	return name + ": " + p.Text
}

// MaxAbout is the most characters of a project's about.
const MaxAbout = 500

// maxFile is the biggest project's file read, in bytes.
const maxFile = 1 << 20

// projectSetting is a setting a project can have. main is whether the main
// settings.json can have it too, for every project that doesn't.
type projectSetting struct {
	name  string
	main  bool
	def   string
	check func(name, value string) error
}

var projectSettings = []projectSetting{
	{name: "colour", check: checkColour},
	{name: "about", check: checkAbout},
	{name: "agent", main: true, def: "claude", check: checkArgument},
	{name: "model", main: true, check: checkArgument},
}

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func checkColour(name, value string) error {
	if !hexColour.MatchString(value) {
		return fmt.Errorf("%s has to be a colour as #rrggbb, such as #88c0d0", name)
	}
	return nil
}

func checkAbout(name, value string) error {
	if strings.ContainsFunc(value, func(r rune) bool { return r != '\n' && r != '\t' && unicode.IsControl(r) }) {
		return fmt.Errorf("%s has characters in it that aren't text", name)
	}
	if utf8.RuneCountInString(value) > MaxAbout {
		return fmt.Errorf("%s can't be longer than %d characters", name, MaxAbout)
	}
	return nil
}

// checkArgument is for text that ends up in a command: it can't be taken for
// an option.
func checkArgument(name, value string) error {
	switch {
	case strings.HasPrefix(strings.TrimSpace(value), "-"):
		return fmt.Errorf("%s can't start with -", name)
	case strings.ContainsFunc(value, unicode.IsControl):
		return fmt.Errorf("%s has to be one line of text", name)
	}
	return nil
}

// projectSettingNamed is the setting a project can have called name, or why
// it can't have it.
func projectSettingNamed(name string) (projectSetting, error) {
	for _, p := range projectSettings {
		if p.name == name {
			return p, nil
		}
	}
	if _, ok := Named(name); ok || objectNamed(name) != "" {
		return projectSetting{}, fmt.Errorf("%s can't be set for one project", name)
	}
	return projectSetting{}, fmt.Errorf("%s isn't a setting a project can have", shown(name))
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

// text is value as p takes it, or why it won't do.
func (p projectSetting) text(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%s has to be text", p.name)
	}
	return text, p.check(p.name, text)
}

// ReadProject is what the settings are for the project whose own file is
// projectFile, over the main settings.json. A value that won't do, or that a
// project can't have, is a Problem and counts as not set. The error, which
// wraps ErrUnreadable and a Problem, is for a project's file that isn't a JSON
// object; a missing one is a project with nothing of its own. A main file
// that can't be read counts as empty: its own reader says what's wrong.
func ReadProject(mainFile, projectFile string) (Project, error) {
	var out Project
	own, err := readTexts(projectFile, func(p Problem) { out.Problems = append(out.Problems, p) })
	if err != nil {
		return Project{}, err
	}
	main, _ := readTexts(mainFile, func(Problem) {})
	for _, p := range projectSettings {
		v := Value{Name: p.name, Value: p.def, From: FromDefault}
		if text, ok := main[p.name]; ok && p.main {
			v.Main = text
			// An empty agent is the next level out, and a model goes with
			// the agent it was chosen for.
			if !(p.name == "agent" && text == "") && !(p.name == "model" && own["agent"] != "") {
				v.Value, v.From = text, FromMain
			}
		}
		if text, ok := own[p.name]; ok {
			v.Project = text
			if !(p.name == "agent" && text == "") {
				v.Value, v.From = text, FromProject
			}
		}
		out.Values = append(out.Values, v)
	}
	return out, nil
}

// readTexts is the settings in path that a project can have, by name. Each
// other name, and each value that won't do, is given to problem.
func readTexts(path string, problem func(Problem)) (map[string]string, error) {
	// Agents can write there, so it may be anything: a pipe would never end.
	fi, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	case !fi.Mode().IsRegular():
		return nil, Problem{Path: path, Text: "it isn't an ordinary file"}
	case fi.Size() > maxFile:
		return nil, Problem{Path: path, Text: "it's over 1 MB, too big for settings"}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	entries, err := parseObject(data)
	if err != nil {
		return nil, unreadable(path, data, err)
	}
	out := map[string]string{}
	refused := "" // the last agent, if it won't do
	for _, e := range entries {
		p, err := projectSettingNamed(e.key)
		if err == nil {
			var v any
			if err = json.Unmarshal(e.value, &v); err == nil {
				if v == nil {
					continue // null is not set
				}
				var text string
				if text, err = p.text(v); err == nil {
					out[p.name] = text
					if p.name == "agent" {
						refused = ""
					}
					continue
				}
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
// and the Problem with its line.
func unreadable(path string, data []byte, err error) error {
	p := Problem{Path: path, Text: NotJSON + err.Error()}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		p.Text = NotJSON + "it stops before its end"
	}
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		p.Line = lineAt(data, int(syntax.Offset)-1)
	} else if len(bytes.TrimSpace(data)) > 0 {
		p.Line = lineAt(data, len(bytes.TrimRight(data, " \t\r\n"))-1)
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
		text, err := p.text(value)
		if err != nil {
			return err
		}
		if values[name], err = marshal(text); err != nil {
			return err
		}
	}
	for _, name := range clear {
		if _, err := projectSettingNamed(name); err != nil {
			return err
		}
	}
	return change(projectFile, func(entries []entry) ([]entry, error) {
		was := agentIn(entries)
		for _, p := range projectSettings {
			if raw, ok := values[p.name]; ok {
				entries = put(entries, p.name, raw)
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
