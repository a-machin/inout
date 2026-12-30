package setupfile

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/settings"
)

// An always-there project's prompt is words for an agent, and which of them are
// a password can't be told ("log in with the password X"). So a setup is saved
// without any prompt that has a word like that in it, and says whose it left
// out, and loading it keeps the prompt that computer has.

// withoutPrompts is parts with each always-there project's prompt taken out if
// it may have a password in it, and the projects that was done to.
func withoutPrompts(parts []settings.Part) (out, left []settings.Part) {
	for _, p := range parts {
		fields, ok := standingFields(p)
		if !ok {
			out = append(out, p)
			continue
		}
		cut := false
		for key, v := range fields {
			// One that's misspelt may be a prompt too.
			if !ownField(key) && (secretWord().MatchString(text(v)) || LooksSecret("", v)) {
				delete(fields, key)
				cut = true
			}
		}
		// Written again even when nothing is cut, as a prompt there twice has
		// only the last of them in fields.
		if again, ok := standingPart(fields); ok {
			p = again
			if cut {
				left = append(left, p)
			}
		}
		out = append(out, p)
	}
	return out, left
}

// keepPrompt is p, an always-there project from a setup that left its prompt
// out, with the prompt it has in here, the setting on this computer, and whether
// it has one. What may have a password in it under a name InOut
// doesn't know is kept too, as it may be a prompt misspelt. Of two projects with the name, the first is the one InOut
// starts, and the one that's written over.
func keepPrompt(p settings.Part, here json.RawMessage) (settings.Part, bool) {
	fields, ok := standingFields(p)
	var list []json.RawMessage
	if !ok || json.Unmarshal(here, &list) != nil {
		return p, false
	}
	for _, item := range list {
		var it settings.StandingProject
		_ = json.Unmarshal(item, &it) // one with a value of the wrong kind has its name
		if !strings.EqualFold(strings.TrimSpace(it.Name), p.Entry[0]) {
			continue
		}
		var mine map[string]json.RawMessage
		_ = json.Unmarshal(item, &mine)
		kept := false
		if it.Prompt != "" {
			setPrompt(fields, it.Prompt)
			kept = true
		}
		for key, v := range mine {
			if !ownField(key) && !(isPrompt(key) && it.Prompt != "") && mayHaveSecret(plainJSON(v)) {
				fields[key], kept = v, true
			}
		}
		if with, ok := standingPart(fields); ok && kept {
			return with, true
		}
		return p, false
	}
	return p, false
}

// ownField is whether key is a field of an always-there project that isn't its
// prompt.
func ownField(key string) bool {
	return slices.Contains([]string{"name", "role", "cwd", "home"}, strings.ToLower(key))
}

// promptLeft is whether f says p's prompt was left out, and nobody has written
// one into the file since.
func (f File) promptLeft(p settings.Part) bool {
	var e settings.StandingProject
	return p.Setting.Name == "standingProjects" && p.Entry != nil && json.Unmarshal(p.Raw, &e) == nil && e.Prompt == "" &&
		slices.ContainsFunc(f.PromptsLeft, func(name string) bool { return strings.EqualFold(strings.TrimSpace(name), p.Entry[0]) })
}

// standingFields is what the always-there project p has, by its name in the
// file, and false when p isn't one that can be read.
func standingFields(p settings.Part) (fields map[string]json.RawMessage, ok bool) {
	if p.Setting.Name != "standingProjects" || p.Entry == nil || p.Wrong != "" {
		return nil, false
	}
	if json.Unmarshal(p.Raw, &fields) != nil || fields == nil {
		return nil, false
	}
	var e settings.StandingProject
	if json.Unmarshal(p.Raw, &e) == nil && e.Prompt != "" {
		setPrompt(fields, e.Prompt)
	}
	return fields, true
}

// setPrompt gives fields one prompt. With "Prompt" beside "prompt" the last
// counts, and written again they could change places.
func setPrompt(fields map[string]json.RawMessage, prompt string) {
	maps.DeleteFunc(fields, func(key string, _ json.RawMessage) bool { return isPrompt(key) })
	fields["prompt"], _ = json.Marshal(prompt)
}

// isPrompt is whether InOut reads key as an always-there project's prompt.
func isPrompt(key string) bool { return strings.EqualFold(key, "prompt") }

// standingPart is the always-there project with fields.
func standingPart(fields map[string]json.RawMessage) (settings.Part, bool) {
	data, err := json.Marshal(map[string]any{"standingProjects": []any{fields}})
	if err != nil {
		return settings.Part{}, false
	}
	parts, _, err := settings.Parts(data)
	if err != nil || len(parts) != 1 {
		return settings.Part{}, false
	}
	return parts[0], true
}

// text is raw, a text in JSON, as it reads, or raw when it isn't one.
func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return string(raw)
	}
	return s
}

// promptOf is what p's prompt is called in what's shown.
func promptOf(p settings.Part) string { return label(p) + "'s prompt" }
