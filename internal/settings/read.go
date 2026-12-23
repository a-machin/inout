package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/keyname"
)

// This file reads settings.json over the defaults, one setting at a time, so
// a bad one costs only itself.

// Load reads path over the defaults. A missing file gives the defaults. A
// setting that can't be used takes its default and is named in Problems.
//
// The error, which wraps ErrUnreadable for a file that isn't JSON, comes with
// the defaults, but with the weekly improvement run off: it may be one the
// user switched off. So is a run whose own setting can't be read.
func Load(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	return read(path, data, err, nil)
}

// Reload is Load while InOut runs on was: a setting that can't be used keeps
// what it is in was, and so does every one when the file can't be read.
func Reload(path string, was Settings) (Settings, error) {
	data, err := os.ReadFile(path)
	return read(path, data, err, &was)
}

// placed is a value from the file: its name there, the line its name is on,
// and where in the file the value starts.
type placed struct {
	name  string
	line  int
	value json.RawMessage
	from  int
}

// reader reads one file into s.
type reader struct {
	path  string
	data  []byte
	s     *Settings
	was   *Settings // what is kept for a bad setting; the defaults at a start
	given map[string]string
	// weekly is whether improvements.enabled was read, and slip whether
	// something that may have been meant for it couldn't be.
	weekly, slip bool
}

func read(path string, data []byte, err error, was *Settings) (Settings, error) {
	s := defaults()
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	var entries []entry
	if err == nil {
		if entries, err = parseObject(data); err != nil {
			err = unreadable(path, data, err)
		}
	}
	if was == nil {
		d := defaults()
		d.Improvements.Enabled = false
		was = &d
	}
	if err != nil {
		var p *Problem
		if !errors.As(err, &p) {
			p = &Problem{Path: path, Text: "it can't be opened: " + err.Error()}
		}
		kept := reader{s: &s, was: was}
		for _, set := range list {
			kept.keep(set)
		}
		s.Problems = []Problem{*p}
		return s, err
	}
	r := reader{path: path, data: data, s: &s, was: was, given: map[string]string{}}
	r.object("", entries, 0)
	if r.slip && !r.weekly {
		s.Improvements.Enabled = was.Improvements.Enabled
	}
	return s, nil
}

// problem says what is wrong with the setting or entry called key.
func (r *reader) problem(line int, key string, err error) {
	if key == "" {
		key = `""` // a Problem with no Key is about the whole file
	}
	r.s.Problems = append(r.s.Problems, Problem{Path: r.path, Line: line, Key: shown(key), Text: err.Error()})
}

// place is entry e of the object that starts at from.
func (r *reader) place(under string, e entry, from int) placed {
	return placed{name: under + e.key, line: lineAt(r.data, from+e.at-1), value: e.value, from: from + e.from}
}

// entries is v's own, or false, said, when v isn't an object.
func (r *reader) entries(v placed) ([]entry, bool) {
	entries, err := parseObject(v.value)
	if err != nil {
		r.problem(v.line, v.name, fmt.Errorf("%s has to be an object, { ... }", shown(v.name)))
		return nil, false
	}
	return entries, true
}

// object reads the settings among entries, those of the object called under
// (dotted, "" for the file itself), which starts at from.
func (r *reader) object(under string, entries []entry, from int) {
	seen := map[string]bool{}
	for _, e := range entries {
		v := r.place(under, e, from)
		if string(v.value) == "null" {
			continue // not set
		}
		if name := objectNamed(v.name); name != "" {
			v.name = name
			if seen[name] {
				r.problem(v.line, name, fmt.Errorf("%s is there twice: put what is in both into one", name))
			}
			seen[name] = true
			if inner, ok := r.entries(v); ok {
				r.object(name+".", inner, v.from)
			} else {
				r.keepAll(name)
			}
			continue
		}
		s, ok := Named(v.name)
		if !ok || under == "" && strings.Contains(e.key, ".") {
			r.unknown(v)
			continue
		}
		r.setting(s, v)
	}
}

// setting reads v as s.
func (r *reader) setting(s Setting, v placed) {
	before, twice := r.given[s.Name]
	old := !strings.EqualFold(v.name, s.Name)
	switch {
	case twice && old:
		return // the new name counts
	case twice && strings.EqualFold(before, s.Name):
		r.problem(v.line, s.Name, fmt.Errorf("%s is there twice, and this one counts", s.Name))
	}
	r.given[s.Name] = v.name
	if s.read != nil {
		s.read(r, s, v)
		return
	}
	field := s.field(r.s)
	err := json.Unmarshal(v.value, field)
	if err != nil {
		err = fmt.Errorf("%s has to be %s", s.Name, s.wants())
	} else {
		err = r.tidy(s, field, v.line)
	}
	if s.Name == "theme" && err == nil {
		r.themeSides(v)
	}
	if err != nil {
		r.keep(s)
		r.problem(v.line, s.Name, err)
	}
	if s.Name == "improvements.enabled" {
		r.weekly, r.slip = err == nil, r.slip || err != nil
	}
}

// themeSides says what in v, the theme, isn't a side of a pair.
func (r *reader) themeSides(v placed) {
	entries, _ := parseObject(v.value) // none when it's one theme's name
	for _, e := range entries {
		if strings.EqualFold(e.key, "light") || strings.EqualFold(e.key, "dark") {
			continue
		}
		at := r.place("theme.", e, v.from)
		text := shown(at.name) + " isn't a setting"
		if near := Nearest(e.key, []string{"light", "dark"}); near != "" {
			text += ": did you mean theme." + near + "?"
		}
		r.problem(at.line, at.name, errors.New(text))
	}
}

// tidy checks what field, s's in r.s, was given on line. A choice in other
// case is put right, a number out of range is brought to the nearest that
// will do, and said, and an empty program is the one there is without nvim.
func (r *reader) tidy(s Setting, field any, line int) error {
	switch f := field.(type) {
	case *string:
		if s.Kind == Pick && s.Choices != nil {
			for _, c := range s.Choices() {
				if w, ok := c.Value.(string); ok && strings.EqualFold(strings.TrimSpace(*f), w) {
					*f = w
				}
			}
		}
	case *int:
		if err := s.Check(*f); err != nil {
			if *f < 0 && s.Min == 0 {
				*f = s.Default().(int)
			}
			*f = min(max(*f, s.Min), s.Max)
			r.problem(line, s.Name, fmt.Errorf("%w, so %d is used", err, *f))
			return nil
		}
	case *[]string:
		if len(*f) == 0 {
			*f = withoutNvim(s.Name == "view")
		}
	}
	return s.Check(deref(field))
}

// keep gives s what it was before the file was read.
func (r *reader) keep(s Setting) {
	switch now := s.field(r.s).(type) { // copies of those that can be written to: was is in use
	case *[]string:
		*now = slices.Clone(*s.field(r.was).(*[]string))
	case *map[string]string:
		*now = maps.Clone(*s.field(r.was).(*map[string]string))
	case *map[string]int:
		*now = maps.Clone(*s.field(r.was).(*map[string]int))
	case *map[string]json.RawMessage:
		*now = maps.Clone(*s.field(r.was).(*map[string]json.RawMessage))
	case *[]StandingProject:
		*now = slices.Clone(*s.field(r.was).(*[]StandingProject))
	default:
		reflect.ValueOf(now).Elem().Set(reflect.ValueOf(s.field(r.was)).Elem())
	}
}

// keepAll is keep for every setting in the object called name.
func (r *reader) keepAll(name string) {
	for _, s := range List() {
		if strings.HasPrefix(s.Name, name+".") {
			r.keep(s)
		}
	}
	r.slip = r.slip || name == "improvements"
}

// objectNamed is the object of settings called name, whatever its case, as
// settings.json has it, or "".
func objectNamed(name string) string {
	for _, s := range list {
		if object, _, ok := strings.Cut(s.Name, "."); ok && strings.EqualFold(object, name) {
			return object
		}
	}
	return ""
}

// unknown says v is no setting, with the one it may be a slip for.
func (r *reader) unknown(v placed) {
	if in := goesInside(v.name); in != "" {
		r.slip = r.slip || strings.EqualFold(v.name, "improvements.enabled")
		r.problem(v.line, v.name, fmt.Errorf("%s goes inside %s", shown(v.name), shown(in)))
		return
	}
	for _, p := range projectSettings {
		if p.main && p.name == v.name { // used by ReadProject, which leaves saying what's wrong to this
			var value any
			err := json.Unmarshal(v.value, &value)
			if err == nil {
				_, err = p.text(value)
			}
			if err != nil {
				r.problem(v.line, v.name, err)
			}
			return
		}
	}
	if slices.ContainsFunc(retired, func(old string) bool { return strings.EqualFold(old, v.name) }) {
		return
	}
	object, _, inside := strings.Cut(v.name, ".")
	inside = inside && objectNamed(object) != ""
	var names []string
	for _, s := range list {
		top, _, dotted := strings.Cut(s.Name, ".")
		switch {
		case !inside:
			names = append(names, top)
		case dotted && top == object:
			names = append(names, s.Name)
		}
	}
	for _, p := range projectSettings {
		if p.main && !inside {
			names = append(names, p.name)
		}
	}
	text := shown(v.name) + " isn't a setting"
	near := Nearest(v.name, names)
	if near != "" {
		text += ": did you mean " + near + "?"
	}
	r.slip = r.slip || near == "improvements" || near == "improvements.enabled"
	r.problem(v.line, v.name, errors.New(text))
}

// goesInside is where name, dotted at the top of the file, belongs, such as
// "keyPopup": {"corner": ...}, or "" when that isn't known.
func goesInside(name string) string {
	top, rest, dotted := strings.Cut(name, ".")
	if !dotted || rest == "" {
		return ""
	}
	if object := objectNamed(top); object != "" {
		if _, ok := Named(name); !ok {
			return ""
		}
		return fmt.Sprintf(`"%s": {"%s": ...}`, object, rest)
	}
	s, ok := Named(top)
	if !ok || s.Name != "theme" && s.Kind != Table || s.Name == "standingProjects" {
		return ""
	}
	if id, key, ok := strings.Cut(rest, "."); ok && s.Name == "plugins" {
		return fmt.Sprintf(`"plugins": {"%s": {"%s": ...}}`, id, key)
	}
	return fmt.Sprintf(`"%s": {"%s": ...}`, s.Name, rest) // a key's name can have a dot of its own
}

// wants is what a value of s's kind is, for when it's another.
func (s Setting) wants() string {
	switch s.Kind {
	case Pick:
		if s.Name == "theme" {
			return `a theme's name, or {"light": "a name", "dark": "a name"}`
		}
	case Switch:
		return "true or false"
	case Number:
		return "a whole number"
	case Words:
		return `a list of words, such as ["nvim", "-R"]`
	}
	return `text, in "quotes"`
}

func validKey(k string) bool { return keyname.Valid(k) }

// each reads v, a map, giving use each of its entries. One that use refuses is
// said, and kept puts back what it was.
func (r *reader) each(v placed, s Setting, use func(name string, raw json.RawMessage) error, kept func(name string)) {
	entries, ok := r.entries(v)
	if !ok {
		r.keep(s)
		return
	}
	empty := reflect.ValueOf(s.field(r.s)).Elem() // of the same name earlier in the file
	empty.Set(reflect.MakeMap(empty.Type()))
	seen := map[string]bool{}
	for _, e := range entries {
		at := r.place(s.Name+".", e, v.from)
		if err := use(e.key, e.value); err != nil {
			r.problem(at.line, at.name, fmt.Errorf("%s %w", shown(at.name), err))
			empty.SetMapIndex(reflect.ValueOf(e.key), reflect.Value{}) // one before it, too
			kept(e.key)
		} else if seen[e.key] {
			r.problem(at.line, at.name, fmt.Errorf("%s is there twice, and this one counts", shown(at.name)))
		}
		seen[e.key] = true
	}
}

func readKeys(r *reader, s Setting, v placed) {
	r.each(v, s, func(name string, raw json.RawMessage) error {
		var key string
		if json.Unmarshal(raw, &key) != nil {
			return errors.New("has to be text, such as \"ctrl+n\"")
		}
		// "bar x" is from the tab bar InOut used to have, and does nothing.
		if key != "" && !strings.HasPrefix(key, "bar ") && !validKey(key) {
			return fmt.Errorf("can't be %q, which isn't a key InOut knows", shown(key))
		}
		r.s.Keys[name] = key
		return nil
	}, func(name string) {
		if key, ok := r.was.Keys[name]; ok {
			r.s.Keys[name] = key
		}
	})
}

func readContextWindows(r *reader, s Setting, v placed) {
	r.each(v, s, func(model string, raw json.RawMessage) error {
		var tokens int
		if json.Unmarshal(raw, &tokens) != nil || tokens <= 0 {
			return errors.New("has to be a whole number of tokens, above 0")
		}
		r.s.ContextWindows[model] = tokens
		return nil
	}, func(model string) {
		if tokens, ok := r.was.ContextWindows[model]; ok {
			r.s.ContextWindows[model] = tokens
		}
	})
}

func readPlugins(r *reader, s Setting, v placed) {
	r.each(v, s, func(id string, raw json.RawMessage) error {
		if _, err := parseObject(raw); err != nil {
			return errors.New("has to be an object, { ... }")
		}
		r.s.Plugins[id] = raw
		return nil
	}, func(id string) {
		if raw, ok := r.was.Plugins[id]; ok {
			r.s.Plugins[id] = raw
		}
	})
}

// readStanding reads the list one project at a time. One that can't be used
// is left out.
func readStanding(r *reader, s Setting, v placed) {
	var items []json.RawMessage
	if json.Unmarshal(v.value, &items) != nil {
		r.keep(s)
		r.problem(v.line, s.Name, fmt.Errorf("%s has to be a list, [ ... ]", s.Name))
		return
	}
	r.s.StandingProjects = []StandingProject{}
	at := 0 // where in v.value to look for the next one
	for _, raw := range items {
		at += bytes.Index(v.value[at:], raw)
		line := lineAt(r.data, v.from+at)
		at += len(raw)
		var p StandingProject
		err := json.Unmarshal(raw, &p)
		var wrong *json.UnmarshalTypeError
		switch {
		case errors.As(err, &wrong) && wrong.Field != "":
			err = fmt.Errorf("%s: %s in one of them is the wrong kind of value", s.Name, wrong.Field)
		case err != nil:
			err = fmt.Errorf("%s has to be a list of objects, { ... }", s.Name)
		case strings.TrimSpace(p.Name) == "":
			err = fmt.Errorf("%s: one of them needs a name", s.Name)
		}
		if err != nil {
			r.problem(line, s.Name, err)
			continue
		}
		r.s.StandingProjects = append(r.s.StandingProjects, p)
	}
}

// LineOf is the line in the file at path of what is called name, each name
// but the last an object holding the next, or 0 when it isn't there.
func LineOf(path string, name ...string) int {
	return Read(path).LineOf(name...)
}

// LineOf is LineOf in f.
func (f File) LineOf(name ...string) int {
	if f.err != nil {
		return 0
	}
	data := f.data
	line, value, from := 0, json.RawMessage(data), 0
	for _, n := range name {
		entries, err := parseObject(value)
		i := slices.IndexFunc(entries, func(e entry) bool { return strings.EqualFold(e.key, n) })
		if err != nil || i < 0 {
			return 0
		}
		line = lineAt(data, from+entries[i].at-1)
		value, from = entries[i].value, from+entries[i].from
	}
	return line
}

// WeeklyWrong is the mistake that leaves the weekly run going by what InOut
// had before the file was last changed, or nil. Only the server knows what
// that was.
func (s Settings) WeeklyWrong() *Problem {
	for i, p := range s.Problems {
		if strings.Contains(p.Text, "improvements") && !strings.Contains(p.Text, "is there twice") {
			return &s.Problems[i]
		}
	}
	return nil
}
