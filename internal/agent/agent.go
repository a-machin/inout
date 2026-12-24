// Package agent describes the coding agents InOut can run. Each is a JSON
// file (see docs/agents.md) saying what program it is, how a session starts
// and carries on, and where its state comes from. What a file leaves out is
// something InOut can't do with that agent. Claude is one of them, in the
// same format as the rest.
package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// Definition is one agent, with what its file extends merged in. The zero
// value is no agent. It's saved with a session, which keeps the definition
// it started with, and keeps the fields of its file this build doesn't know.
type Definition struct {
	id   string
	file json.RawMessage
	fields
	err error           // why it can't be used: a saved one always loads
	odd json.RawMessage // a saved one in a shape this build can't read, as it was
}

// fields is what this build reads of a file.
type fields struct {
	name         string
	command      []string
	args         map[string][]string // by field, of argFields
	models       []Option
	state        []string
	conversation string
}

// Option is a choice to show: an agent, or a model of one.
type Option struct{ ID, Name string }

// argFields is each field that holds arguments, and the placeholder it has
// to use.
var argFields = map[string][]string{
	"session":      {"session"},
	"resume":       {"session"},
	"role":         {"role"},
	"rolePlugins":  {"pluginsOff"},
	"tools":        {}, // it may have them, and only need a flag to allow them
	"instructions": {"instructions"},
	"folder":       {"folder"},
	"model":        {"model"},
	"sessionName":  {"name"},
	"prompt":       {"prompt"},
}

// also is what else a field can use.
var also = map[string][]string{
	"role":  {"roleName"},
	"tools": {"toolsCommand", "toolsArgs"},
}

// Where an agent's state can come from, and the readers there are for a
// conversation, by the names a file uses.
var (
	stateSources  = []string{"claude-hooks", "signal", "report"}
	conversations = []string{"claude"}
)

// FieldError is a mistake in one field of a file.
type FieldError struct{ Field, Text string }

func (e *FieldError) Error() string { return e.Field + ": " + e.Text }

func wrong(field, format string, args ...any) error {
	return &FieldError{field, fmt.Sprintf(format, args...)}
}

// Parse is the agent id described by data, a file with anything it extends
// already merged in. The warnings are about what this build doesn't know,
// which is kept and does nothing.
func Parse(id string, data []byte) (d Definition, warnings []error, err error) {
	d, warnings = read(id, data)
	if d.err != nil {
		return Definition{}, warnings, d.err
	}
	return d, warnings, nil
}

// read is Parse with the mistake left in the definition.
func read(id string, data []byte) (Definition, []error) {
	d := Definition{id: id}
	d.name = id
	if id == "" {
		d.err = errors.New("an agent needs an id")
	}
	file, err := json.Marshal(json.RawMessage(data)) // in one form, however it was laid out
	if err != nil {
		d.err = err
		return d, nil
	}
	d.file = file
	var m map[string]json.RawMessage
	if err := json.Unmarshal(file, &m); err != nil || m == nil {
		d.err = errors.New("an agent's file has to be one JSON object, in { }")
		return d, nil
	}
	var warnings, errs []error
	d.args = map[string][]string{}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if string(m[k]) == "null" {
			if !known(k) {
				warnings = append(warnings, unknownField(k))
			}
			continue // takes away what it extends had
		}
		unknown, err := d.set(k, m[k])
		warnings = append(warnings, unknown...)
		if err != nil {
			errs = append(errs, err)
		}
	}
	if len(d.command) == 0 && len(errs) == 0 {
		errs = append(errs, wrong("command", "an agent needs the program to run, such as [\"codex\"]"))
	}
	if len(errs) > 0 && d.err == nil {
		d.err = errs[0]
	}
	return d, warnings
}

// known is whether this build reads a field.
func known(key string) bool {
	return argFields[key] != nil || slices.Contains([]string{"name", "command", "models", "state", "conversation", "extends"}, key)
}

func unknownField(key string) error {
	return wrong(key, "InOut doesn't know this field, so it does nothing")
}

// set reads one field, and gives what in it this build doesn't know.
func (d *Definition) set(key string, raw json.RawMessage) (unknown []error, err error) {
	list := func() ([]string, error) {
		var items []*string
		if json.Unmarshal(raw, &items) != nil || slices.Contains(items, nil) {
			return nil, wrong(key, "this has to be a list of pieces of text, such as [\"--flag\", \"value\"]")
		}
		out := make([]string, len(items))
		for i, s := range items {
			out[i] = *s
		}
		return out, nil
	}
	if own, ok := argFields[key]; ok {
		args, err := list()
		if err != nil {
			return nil, err
		}
		if err := checkArgs(key, args, own, append(slices.Clone(own), also[key]...)); err != nil {
			return nil, err
		}
		if key == "tools" {
			// A command without its arguments would run the wrong thing.
			all := strings.Join(args, " ")
			command, rest := strings.Contains(all, "{toolsCommand"), strings.Contains(all, "{toolsArgs")
			if command != rest {
				return nil, wrong(key, "this has to use both {toolsCommand} and {toolsArgs}, or neither")
			}
		}
		d.args[key] = args
		return nil, nil
	}
	switch key {
	case "name":
		var name string
		if json.Unmarshal(raw, &name) != nil || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }) {
			return nil, wrong(key, "this has to be text on one line")
		}
		if name != "" {
			d.name = name
		}
	case "command":
		args, err := list()
		if err != nil {
			return nil, err
		}
		if len(args) == 0 || args[0] == "" {
			return nil, wrong(key, "this has to start with the program to run")
		}
		// Shell or awk text in it can have braces of its own. A placeholder of
		// InOut's in it is a mistake, as the command has no values to put in.
		for _, a := range args {
			for _, m := range placeholder.FindAllStringSubmatch(a, -1) {
				if samples[m[1]] != nil {
					return nil, wrong(key, "%s can't be used here", m[0])
				}
			}
		}
		d.command = args
	case "models":
		var models []struct{ ID, Name string }
		if json.Unmarshal(raw, &models) != nil {
			return nil, wrong(key, "this has to be a list such as [{\"id\": \"opus\", \"name\": \"Opus\"}]")
		}
		var keys []map[string]json.RawMessage
		_ = json.Unmarshal(raw, &keys) // objects, as they've just been read
		for _, m := range keys {
			for k := range m {
				if k != "id" && k != "name" {
					unknown = append(unknown, wrong(key, "InOut doesn't know %q in a model, so it does nothing", k))
				}
			}
		}
		var out []Option
		for _, m := range models {
			if m.ID == "" || !plain(m.ID) {
				return nil, wrong(key, "%q can't be a model's id", m.ID)
			}
			if m.Name == "" {
				m.Name = m.ID
			}
			out = append(out, Option(m))
		}
		d.models = out
	case "state":
		names, err := list()
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			if !slices.Contains(stateSources, n) {
				unknown = append(unknown, wrong(key, "InOut doesn't know %q, so it does nothing", n))
				continue
			}
			d.state = append(d.state, n)
		}
	case "conversation":
		var name string
		if json.Unmarshal(raw, &name) != nil {
			return nil, wrong(key, "this has to be the name of a reader, such as \"claude\"")
		}
		if !slices.Contains(conversations, name) {
			return []error{wrong(key, "InOut has no reader called %q, so it does nothing", name)}, nil
		}
		d.conversation = name
	case "extends":
		return nil, wrong(key, "what it extends hasn't been merged in")
	default:
		return []error{unknownField(key)}, nil
	}
	return unknown, nil
}

// plain is whether a model or a session's id can be an argument of its own.
func plain(s string) bool {
	return !strings.HasPrefix(s, "-") && !strings.ContainsAny(s, "\r\n\x00")
}

func (d Definition) ID() string   { return d.id }
func (d Definition) Name() string { return d.name }

// Program is the name of the program it runs, without its folder.
func (d Definition) Program() string {
	if len(d.command) == 0 {
		return ""
	}
	return filepath.Base(d.command[0])
}

func (d Definition) IsZero() bool { return d.id == "" && d.odd == nil }

// ModelChoices is the models to offer. Any other name still works.
func (d Definition) ModelChoices() []Option { return slices.Clone(d.models) }

// StateSources is where its state comes from, the most trusted first:
// "claude-hooks", "signal" (OSC 7501) and "report" (inout report). None is
// an agent whose state is never known.
func (d Definition) StateSources() []string {
	if d.err != nil {
		return nil
	}
	return slices.Clone(d.state)
}

// Conversation is the name of the reader for its conversations, "" for none.
func (d Definition) Conversation() string {
	if d.err != nil {
		return ""
	}
	return d.conversation
}

// saved is a definition in a session's record.
type saved struct {
	ID   string          `json:"id"`
	File json.RawMessage `json:"file"`
}

func (d Definition) MarshalJSON() ([]byte, error) {
	if d.odd != nil {
		return d.odd, nil
	}
	if d.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(saved{d.id, d.file})
}

// UnmarshalJSON takes a definition this build can't use too, so one session
// can't stop the rest from loading. Command then says what's wrong.
func (d *Definition) UnmarshalJSON(b []byte) error {
	*d = Definition{}
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		return nil
	}
	var s saved
	if err := json.Unmarshal(b, &s); err != nil || s.ID == "" || s.File == nil {
		*d = unreadable(bytes.Clone(b))
		return nil
	}
	*d, _ = read(s.ID, s.File)
	return nil
}
