package settings

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// This file takes settings.json apart into values that can be moved to
// another computer one at a time, and puts them into the file there.

// Part is one value of a settings file: a setting, or one entry of one that
// is a table (one key, one of a plugin's settings, one standing project).
type Part struct {
	Setting Setting
	Entry   []string // the entry's name in the table, nil for a whole setting
	Raw     json.RawMessage
	Wrong   string // why this InOut can't use it, "" when it can
	value   any
}

// Name is the setting's name, with the entry's after it.
func (p Part) Name() string { return strings.Join(append([]string{p.Setting.Name}, p.Entry...), ".") }

// Value is what the part sets: as Setting.Value for a whole setting, and as
// any JSON for a table's entry.
func (p Part) Value() any { return p.value }

// Default is what counts where the file hasn't got the part: nil for a
// table's entry.
func (p Part) Default() any {
	switch {
	case p.Entry != nil:
		return nil
	case p.Setting.field == nil:
		return mainOnly(p.Setting.Name).def
	}
	return p.Setting.Default()
}

// mainOnly is the setting called name that is only in the list of those a
// project can have, though settings.json can have it too.
func mainOnly(name string) projectSetting {
	for _, p := range projectSettings {
		if p.main && p.name == name {
			return p
		}
	}
	return projectSetting{}
}

// Parts is what data, a settings.json, sets, in its order, and the names in
// it that aren't settings. The error is for text that isn't a JSON object.
func Parts(data []byte) (parts []Part, unknown []string, err error) {
	entries, err := parseObject(data)
	if err != nil {
		return nil, nil, unreadable("settings.json", data, err)
	}
	drop := func(of string) { // one that comes again replaces what was there
		parts = slices.DeleteFunc(parts, func(p Part) bool { return p.Setting.Name == of })
	}
	byName := map[string]bool{} // those given by today's name, which counts over an old one
	var in func(under string, entries []entry)
	in = func(under string, entries []entry) {
		for _, e := range entries {
			name := under + e.key
			if string(e.value) == "null" {
				continue // not set
			}
			if object := objectNamed(name); object != "" && under == "" {
				if inner, err := parseObject(e.value); err == nil {
					in(object+".", inner)
				} else {
					unknown = append(unknown, name)
				}
				continue
			}
			s, ok := Named(name)
			if ok && under == "" && strings.Contains(e.key, ".") {
				ok = false
			}
			if !ok && under == "" && mainOnly(name).name != "" {
				s, ok = Setting{Name: name, Label: strings.ToUpper(name[:1]) + name[1:], Kind: Text}, true
			}
			if !ok {
				if !slices.ContainsFunc(retired, func(old string) bool { return strings.EqualFold(old, name) }) {
					unknown = append(unknown, name)
				}
				continue
			}
			now := strings.EqualFold(name, s.Name)
			if byName[s.Name] && !now {
				continue
			}
			byName[s.Name] = byName[s.Name] || now
			drop(s.Name)
			parts = append(parts, split(s, e.value)...)
		}
	}
	in("", entries)
	return parts, unknown, nil
}

// split is raw, a value of s, as parts, each tried.
func split(s Setting, raw json.RawMessage) []Part {
	var out []Part
	add := func(raw json.RawMessage, entry ...string) {
		p := Part{Setting: s, Entry: entry, Raw: raw}
		p.try()
		out = slices.DeleteFunc(out, func(q Part) bool { return q.Name() == p.Name() })
		out = append(out, p)
	}
	if s.Kind != Table {
		add(raw)
		return out
	}
	if s.Name == "standingProjects" {
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			add(raw)
			return out
		}
		for _, item := range items {
			add(item, standingName(item))
		}
		return out
	}
	entries, err := parseObject(raw)
	if err != nil {
		add(raw)
		return out
	}
	for _, e := range entries {
		out = slices.DeleteFunc(out, func(p Part) bool { return p.Entry[0] == e.key }) // the last counts
		inner, err := parseObject(e.value)
		if s.Name != "plugins" || err != nil {
			add(e.value, e.key)
			continue
		}
		for _, i := range inner {
			add(i.value, e.key, i.key)
		}
	}
	return out
}

func standingName(item json.RawMessage) string {
	var p StandingProject
	_ = json.Unmarshal(item, &p) // one that can't be read has no name, and is said to be wrong
	return strings.TrimSpace(p.Name)
}

// try reads the part as the only thing in a settings.json, for its value and
// what is wrong with it.
func (p *Part) try() {
	if p.Setting.field == nil {
		text, err := "", json.Unmarshal(p.Raw, &p.value)
		if err == nil {
			text, err = mainOnly(p.Setting.Name).text(p.value)
		}
		if p.value = text; err != nil {
			p.Wrong = err.Error()
		}
		return
	}
	data, err := Join(nil, []Part{*p})
	if err != nil {
		p.Wrong = err.Error()
		return
	}
	s, _ := read("settings.json", data, nil, nil)
	if len(s.Problems) > 0 {
		p.Wrong, _, _ = strings.Cut(s.Problems[0].Text, ", so ")
	}
	if p.value = p.Setting.Value(s); p.Entry != nil {
		p.value = nil
		_ = json.Unmarshal(p.Raw, &p.value)
	}
}

// Join is data, a settings.json or nothing, with parts put in. The rest stays
// as it was, in its order.
func Join(data []byte, parts []Part) ([]byte, error) {
	var entries []entry
	if len(data) > 0 {
		var err error
		if entries, err = parseObject(data); err != nil {
			return nil, unreadable("settings.json", data, err)
		}
	}
	for _, p := range parts {
		path := strings.Split(p.Setting.Name, ".")
		entries = oneOf(entries, path[0], p.Setting.Kind == Table)
		raw := p.Raw
		if p.Setting.Name == "standingProjects" && p.Entry != nil {
			var err error
			if raw, err = joinStanding(entries, p); err != nil {
				return nil, err
			}
		} else {
			path = append(path, p.Entry...)
		}
		var err error
		if entries, err = putPath(entries, path, raw); err != nil {
			return nil, fmt.Errorf("settings.json: %w", err)
		}
		if p.Entry == nil {
			entries = without(entries, func(name string) bool { return name != p.Setting.Name && p.Setting.called(name) })
		}
	}
	return fileText(entries)
}

// oneOf is entries with one called key, where those called that whatever
// their case are read as one: a table's last, and what is in all of any other
// object. A value for it can then be put there and count.
func oneOf(entries []entry, key string, table bool) []entry {
	called := func(e entry) bool { return strings.EqualFold(e.key, key) }
	entries = slices.DeleteFunc(slices.Clone(entries), func(e entry) bool { return called(e) && string(e.value) == "null" }) // not set
	var all []entry
	last := -1
	for i, e := range entries {
		if called(e) {
			all, last = append(all, e), i
		}
	}
	if last < 0 || len(all) == 1 && all[0].key == key {
		return entries
	}
	one := all[len(all)-1]
	one.key = key
	if len(all) > 1 && !table {
		var merged []entry
		for _, e := range all {
			inner, err := parseObject(e.value)
			if err != nil {
				continue // not an object, so not read either
			}
			for _, i := range inner {
				merged = slices.DeleteFunc(merged, func(m entry) bool { return strings.EqualFold(m.key, i.key) })
				merged = append(merged, i)
			}
		}
		if merged != nil {
			one.value, _ = encodeObject(merged) // names and values that were read encode
		}
	}
	var out []entry
	for i, e := range entries {
		switch {
		case i == last:
			out = append(out, one)
		case !called(e):
			out = append(out, e)
		}
	}
	return out
}

// joinStanding is the standing projects among entries with p's in place of
// the one with its name, or last.
func joinStanding(entries []entry, p Part) (json.RawMessage, error) {
	var items []json.RawMessage
	for _, e := range entries {
		if e.key == p.Setting.Name {
			if err := json.Unmarshal(e.value, &items); err != nil {
				return nil, fmt.Errorf("settings.json: %s has to be a list, [ ... ]", p.Setting.Name)
			}
		}
	}
	i := slices.IndexFunc(items, func(item json.RawMessage) bool { return strings.EqualFold(standingName(item), p.Entry[0]) })
	if i < 0 {
		items = append(items, p.Raw)
	} else {
		items[i] = p.Raw
	}
	return marshal(items)
}
