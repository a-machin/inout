package setupfile

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
)

// This file is the agents in a setup. An agent's file names a program and
// what it's given, so all of that is shown before one is loaded.

// agentsIn is the agents there are with config folder dir.
func agentsIn(dir string) agent.Library { return agent.Open(filepath.Join(dir, "agents")) }

// checkAgent is why the agent id, whose file holds data, won't do in config
// folder dir. The file is already there.
func checkAgent(dir, id string, data []byte) error {
	var v any
	if err := json.Unmarshal(data, &v); err == nil && hidesText(v) {
		return errors.New("it has a character in it that doesn't show on a screen")
	}
	_, _, err := agentsIn(dir).Get(id)
	return err
}

// hidesText reports whether any text in v, names too, has a character that
// wouldn't show.
func hidesText(v any) bool {
	switch v := v.(type) {
	case string:
		return strings.Count(cleanText(v), "<U+") > strings.Count(v, "<U+")
	case []any:
		return slices.ContainsFunc(v, hidesText)
	case map[string]any:
		for key, item := range v {
			if hidesText(key) || hidesText(item) {
				return true
			}
		}
	}
	return false
}

// agentFields is what is in d's file, with what it extends.
func agentFields(d agent.Definition) map[string]json.RawMessage {
	var saved struct{ File map[string]json.RawMessage }
	raw, err := json.Marshal(d)
	if err == nil {
		_ = json.Unmarshal(raw, &saved) // as Definition writes itself
	}
	return saved.File
}

// agentChain is the agent id's file and those it's made from, the nearest first.
// One InOut ships has no file in dir, and ends it.
func agentChain(dir, id string) (ids []string) {
	for len(ids) < 20 {
		ids = append(ids, id)
		data, err := readFile(filepath.Join(dir, "agents", id+".json"))
		if err != nil {
			break
		}
		next := textField(data, "extends")
		if next == "" || next == id {
			break
		}
		id = next
	}
	return ids
}

// chain is what's in the file id of f in config folder dir, and in those it's
// made from.
func chain(dir string, f folder, id string) (files [][]byte) {
	for len(files) < 20 {
		data, err := readFile(filepath.Join(dir, f.name, id+f.ext))
		if err != nil {
			break
		}
		files = append(files, data)
		next := textField(data, "extends")
		if next == "" || next == id {
			break
		}
		id = next
	}
	return files
}

var agentFiles = folder{name: "agents", ext: ".json"}

// shippedBase is the shipped agent that id is made from, or no agent.
func shippedBase(dir, id string) agent.Definition {
	ids := agentChain(dir, id)
	d, _, _ := agent.Shipped().Get(ids[len(ids)-1]) // none when there isn't one
	return d
}

// program is the program d starts and the arguments it always has.
func program(d agent.Definition) (command []string) {
	_ = json.Unmarshal(agentFields(d)["command"], &command) // it was read as one
	return command
}

// notHere says that d's program isn't on this computer, "" when it is.
func (c Computer) notHere(d agent.Definition) string {
	if command := program(d); len(command) > 0 && !c.Program(command[0]) {
		return Said(clean(command[0])) + " isn't on this computer"
	}
	return ""
}

// cantStart is why the agent id can't start with config folder dir.
func (c Computer) cantStart(dir, id string) string {
	d, _, err := agentsIn(dir).Get(id)
	if err != nil {
		return agentWhy(dir, id, err)
	}
	return c.notHere(d)
}

// agentNeeds is why the setup's file for the agent id would stop one that
// starts here now. staged also has the setup's other files, so only the last
// of them that such an agent is made from is to blame.
func (c Computer) agentNeeds(staged, id string, _ []byte, items []Item) error {
	there, _ := agentsIn(c.ConfigDir).Agents()
	// Its own agent first, as that's the plainest thing to say.
	slices.SortStableFunc(there, func(a, b agent.Option) int {
		switch {
		case a.ID == id && b.ID != id:
			return -1
		case b.ID == id && a.ID != id:
			return 1
		}
		return 0
	})
	for _, a := range there {
		if c.cantStart(c.ConfigDir, a.ID) != "" {
			continue
		}
		why := c.cantStart(staged, a.ID)
		if why == "" {
			continue
		}
		blame := ""
		for _, from := range agentChain(staged, a.ID) {
			if slices.ContainsFunc(items, func(i Item) bool { return i.ID == from }) {
				blame = from
			}
			if d, err := readFile(filepath.Join(staged, "agents", from+".json")); err == nil && hasCommand(d) {
				break // what this one is made from has no say in the program
			}
		}
		if blame == id {
			return fmt.Errorf("%s starts here now, and with this it couldn't: %s", a.ID, why)
		}
	}
	return nil
}

func hasCommand(file []byte) bool {
	return fileFields(file)["command"] != nil
}

// agentRun is what InOut would start for the agent id: its command, and how
// it differs from the shipped one it's made from. What comes from an agent's
// file on this computer isn't said when it looks like a password.
func (c Computer) agentRun(dir, id string, _ []byte) Run {
	d, _, err := agentsIn(dir).Get(id)
	if err != nil {
		return Run{} // it was checked
	}
	fields, from := agentFields(d), shippedBase(dir, id)
	given := map[string]json.RawMessage{} // what the setup's files have
	for _, of := range agentChain(dir, id) {
		data, err := readFile(filepath.Join(dir, "agents", of+".json"))
		if here, _ := readFile(filepath.Join(c.ConfigDir, "agents", of+".json")); err != nil || bytes.Equal(data, here) {
			continue
		}
		for name, v := range fileFields(data) {
			if given[name] == nil { // the nearest counts
				given[name] = v
			}
		}
	}
	hidden := func(name string) bool {
		return !sameJSON(given[name], fields[name]) && LooksSecret(name, fields[name])
	}
	does := "sessions with this agent run " + words(program(d)) + "."
	if hidden("command") {
		does = "sessions with this agent run a command that's " + NotSaid + "."
	}
	if _, _, err := agent.Shipped().Get(id); err == nil {
		does += " It takes the place of InOut's own " + id + ", for every session that runs it."
	}
	if why := c.notHere(d); why != "" && !hidden("command") {
		does += " It can't start yet: " + why + "."
	}
	base := agentFields(from)

	// A name InOut doesn't know is the file's own words, so it's quoted.
	whole, _ := json.Marshal(fields)
	_, warnings, _ := agent.Parse(id, whole)
	unknown, odd := map[string]bool{}, ""
	for _, w := range warnings {
		var field *agent.FieldError
		if !errors.As(w, &field) {
			continue
		}
		switch field.Field {
		case "state", "models", "conversation":
			if hidden(field.Field) {
				continue
			}
			odd += " In " + field.Field + ", " + clean(field.Text) + "."
		default:
			unknown[field.Field] = true
			name := quoted(field.Field)
			if given[field.Field] == nil {
				name = Said(name)
			}
			odd += " InOut doesn't know its field " + name + ", so that does nothing."
		}
	}
	for _, name := range sorted(fields) {
		var args []string
		if name == "command" || name == "state" || unknown[name] || json.Unmarshal(fields[name], &args) != nil || len(args) == 0 || sameJSON(fields[name], base[name]) {
			continue
		}
		if hidden(name) {
			does += " What it adds for " + clean(name) + " is " + NotSaid + "."
			continue
		}
		does += " For " + clean(name) + " it adds " + words(args) + "."
	}
	if models := d.ModelChoices(); len(models) > 0 && !hidden("models") && !sameJSON(fields["models"], base["models"]) {
		var list []string
		for _, m := range models {
			list = append(list, quoted(m.ID)+" as "+quoted(m.Name))
		}
		does += " It offers the models " + strings.Join(list, ", ") + "."
	}
	var gone []string
	for _, name := range sorted(base) {
		if v := fields[name]; v == nil || string(v) == "null" {
			gone = append(gone, name)
		}
	}
	if len(gone) > 0 {
		does += " It takes away what InOut's own " + from.ID() + " has for: " + strings.Join(gone, ", ") + "."
	}
	return Run{Does: does + odd}
}

// changedAgents is the user's own agents that the setup has no file for, and
// that would still change, as they're made from one it has.
func (c Computer) changedAgents(staged string, here []string, items []Item) (runs []Run) {
	for _, id := range here {
		if slices.ContainsFunc(items, func(i Item) bool { return i.ID == id }) {
			continue
		}
		was, _, _ := agentsIn(c.ConfigDir).Get(id) // none when it wouldn't do
		now, _, err := agentsIn(staged).Get(id)
		if err != nil {
			continue
		}
		a, _ := json.Marshal(agentFields(was))
		b, _ := json.Marshal(agentFields(now))
		if !sameJSON(a, b) {
			run := c.agentRun(staged, id, nil)
			runs = append(runs, Run{What: "agent " + id, Does: "this one is yours, and changes with the one it extends. Now " + run.Does})
		}
	}
	return runs
}

// roleNeeds is why a role can't be used with config folder dir: it is for an
// agent that isn't there. It isn't loaded without its agent, as another one
// would then be told to do what was written for the first, and could be
// allowed more.
func (c Computer) roleNeeds(dir, id string, data []byte, _ []Item) error {
	r, err := roles.Parse(id, string(data))
	if err != nil || r.Agent == "" {
		return err
	}
	if _, _, err := agentsIn(dir).Get(r.Agent); err != nil {
		return fmt.Errorf("it's for the agent %s, which can't be used here: %s", r.Agent, agentWhy(dir, r.Agent, err))
	}
	return nil
}

// agentWhy is err, about the agent id in config folder dir.
func agentWhy(dir, id string, err error) string {
	if errors.Is(err, agent.ErrUnknown) {
		return "there's no file for it, here or in the setup"
	}
	return whyNot(err, chain(dir, agentFiles, id)...)
}

// agentAndModel settles the agent and model settings of given, which go
// together: a model is some agent's. It gives the parts to look at and those
// that don't fit, with here being what this computer has.
func (c Computer) agentAndModel(given, here []settings.Part, staged string) (use []settings.Part, left []Left) {
	find := func(in []settings.Part, name string) (settings.Part, string) {
		for _, p := range in {
			if p.Setting.Name == name && p.Wrong == "" {
				text, _ := p.Value().(string)
				return p, text
			}
		}
		return settings.Part{}, ""
	}
	theirPart, theirs := find(given, "agent")
	_, ours := find(here, "agent")
	theirs, ours = cmp.Or(theirs, agent.Default), cmp.Or(ours, agent.Default)
	modelPart, model := find(given, "model")
	_, ourModel := find(here, "model")

	// One that isn't a name at all is left out on its own.
	wrong := slices.ContainsFunc(given, func(p settings.Part) bool { return p.Setting.Name == "agent" && p.Wrong != "" })
	why := c.cantStart(staged, theirs)
	drop := func(p settings.Part, why string) {
		if p.Setting.Name != "" {
			left = append(left, Left{label(p), Said(clean(why))})
		}
		given = slices.DeleteFunc(slices.Clone(given), func(q settings.Part) bool { return q.Setting.Name == p.Setting.Name && q.Wrong == "" })
	}
	runs := theirs // what new sessions run afterwards
	switch {
	case theirPart.Setting.Name == "":
		runs = ours
	case why != "" && theirs != ours:
		drop(theirPart, fmt.Sprintf("new sessions couldn't start with %s: %s", theirs, why))
		runs = ours
	}
	switch {
	case modelPart.Setting.Name != "" && wrong:
		drop(modelPart, "it was chosen for an agent that can't be used here")
	case modelPart.Setting.Name != "" && runs != theirs:
		drop(modelPart, fmt.Sprintf("%s was chosen for %s, and new sessions here run %s", cmp.Or(model, "its own"), theirs, runs))
	case modelPart.Setting.Name == "" && runs != ours && ourModel != "":
		// The one here was chosen for the agent it had.
		none, _, _ := settings.Parts([]byte(`{"model": ""}`))
		given = append(slices.Clone(given), none...)
	}
	return given, left
}

// words is a program and its arguments as they'd be typed, all of them.
func words(ws []string) string {
	return show(settings.Part{}, ws, nil)
}
