package setupfile

import (
	"encoding/json"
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
			if !slices.Contains([]string{"name", "role", "cwd", "home"}, strings.ToLower(key)) && (secretWord().MatchString(text(v)) || LooksSecret("", v)) {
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
// out, with the prompt it has here, and whether it has one.
func keepPrompt(p settings.Part, here []settings.Part) (settings.Part, bool) {
	fields, ok := standingFields(p)
	i := slices.IndexFunc(here, func(h settings.Part) bool { return samePart(h, p) })
	if !ok || i < 0 {
		return p, false
	}
	var mine settings.StandingProject
	_ = json.Unmarshal(here[i].Raw, &mine) // it reads the prompt even when something else is the wrong kind
	if mine.Prompt == "" {
		return p, false
	}
	fields["prompt"], _ = json.Marshal(mine.Prompt)
	with, ok := standingPart(fields)
	if !ok {
		return p, false
	}
	return with, true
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
	return fields, json.Unmarshal(p.Raw, &fields) == nil && fields != nil
}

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
