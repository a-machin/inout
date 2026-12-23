package setupfile

import (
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

// shippedBase is the shipped agent that id, whose file holds data, starts
// from through any of the user's own, or no agent.
func shippedBase(dir, id string, data []byte) agent.Definition {
	for range 20 {
		var file struct{ Extends string }
		if json.Unmarshal(data, &file) != nil || file.Extends == "" {
			return agent.Definition{}
		}
		next, err := readFile(filepath.Join(dir, "agents", file.Extends+".json"))
		if file.Extends == id || err != nil {
			d, _, _ := agent.Shipped().Get(file.Extends) // none when there isn't one
			return d
		}
		id, data = file.Extends, next
	}
	return agent.Definition{}
}

// program is the program d starts and the arguments it always has.
func program(d agent.Definition) (command []string) {
	_ = json.Unmarshal(agentFields(d)["command"], &command) // it was read as one
	return command
}

// notHere says that d's program isn't on this computer, "" when it is.
// Claude is looked for in more places than this knows of, so it isn't said.
func (c Computer) notHere(d agent.Definition) string {
	if command := program(d); len(command) > 0 && d.ID() != agent.Default && !c.Program(command[0]) {
		return clean(command[0]) + " isn't on this computer"
	}
	return ""
}

// agentRun is what InOut would start for the agent id: its command, and each
// list of arguments that isn't just what the shipped one it's made from has.
func (c Computer) agentRun(dir, id string, data []byte) Run {
	d, warnings, err := agentsIn(dir).Get(id)
	if err != nil {
		return Run{} // it was checked
	}
	does := "sessions with this agent run " + words(program(d)) + "."
	if _, _, err := agent.Shipped().Get(id); err == nil {
		does += " It takes the place of InOut's own " + id + ", for every session that runs it."
	}
	if why := c.notHere(d); why != "" {
		does += " It can't start yet: " + why + "."
	}
	fields, base := agentFields(d), agentFields(shippedBase(dir, id, data))
	for _, name := range sorted(fields) {
		var args []string
		if name == "command" || name == "state" || json.Unmarshal(fields[name], &args) != nil || len(args) == 0 || sameJSON(fields[name], base[name]) {
			continue
		}
		does += " For " + clean(name) + " it adds " + words(args) + "."
	}
	for _, w := range warnings {
		does += " " + clean(reason(w)) + "."
	}
	return Run{Does: does}
}

// roleNeeds is why a role can't be used with config folder dir: it is for an
// agent that isn't there. It isn't loaded without its agent, as another one
// would then be told to do what was written for the first, and could be
// allowed more.
func roleNeeds(dir, id string, data []byte) error {
	r, err := roles.Parse(id, string(data))
	if err != nil || r.Agent == "" {
		return err
	}
	if _, _, err := agentsIn(dir).Get(r.Agent); err != nil {
		return fmt.Errorf("it's for the agent %s, which can't be used here: %s", r.Agent, agentWhy(err))
	}
	return nil
}

func agentWhy(err error) string {
	if errors.Is(err, agent.ErrUnknown) {
		return "there's no file for it, here or in the setup"
	}
	return reason(err)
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

	why := ""
	if d, _, err := agentsIn(staged).Get(theirs); err != nil {
		why = agentWhy(err)
	} else {
		why = c.notHere(d)
	}
	drop := func(p settings.Part, why string) {
		if p.Setting.Name != "" {
			left = append(left, Left{label(p), clean(why)})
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
	case modelPart.Setting.Name != "" && runs != theirs:
		drop(modelPart, fmt.Sprintf("%s was chosen for %s, and new sessions here run %s", model, theirs, runs))
	case modelPart.Setting.Name == "" && runs != ours && ourModel != "":
		// The one here was chosen for the agent it had.
		none, _, _ := settings.Parts([]byte(`{"model": ""}`))
		given = append(slices.Clone(given), none...)
	}
	return given, left
}

// words is a program and its arguments as they'd be typed, all of them.
func words(ws []string) string {
	return show(settings.Part{}, ws)
}
