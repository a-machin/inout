package settings

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Schema is a JSON schema for settings.json, for an editor to complete and
// check it with. It's kept in docs/settings.schema.json.
func Schema() []byte {
	top := map[string]any{"$schema": map[string]any{"type": "string"}}
	for _, s := range list {
		object, name, dotted := strings.Cut(s.Name, ".")
		if !dotted {
			top[s.Name] = s.schema()
			continue
		}
		o, ok := top[object].(map[string]any)
		if !ok {
			o = map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}
			top[object] = o
		}
		o["properties"].(map[string]any)[name] = s.schema()
	}
	out, err := json.MarshalIndent(map[string]any{
		"$schema": "http://json-schema.org/draft-07/schema#", "title": "InOut's settings.json",
		"type": "object", "properties": top, "additionalProperties": false,
	}, "", "  ")
	if err != nil {
		panic(err) // it's made of maps and text
	}
	return append(out, '\n')
}

// shownAs is what the values that aren't said as they are in the file are
// called on the settings page, which About uses.
func (s Setting) shownAs() string {
	if s.Choices == nil {
		return ""
	}
	var out []string
	for _, c := range s.Choices() {
		value := fmt.Sprint(c.Value)
		switch {
		case strings.EqualFold(strings.ReplaceAll(value, "-", " "), c.Label), c.Value == true && (c.Label == "on" || c.Label == "yes"),
			c.Value == false && (c.Label == "off" || c.Label == "no"):
		default:
			out = append(out, fmt.Sprintf("%s is %q", value, c.Label))
		}
	}
	if out == nil {
		return ""
	}
	return "On the settings page, " + strings.Join(out, ", ") + "."
}

// zeroIs is what 0 means in the file, when it isn't just the least.
func (s Setting) zeroIs() string {
	if s.Zero == "" || strings.Contains(s.About, " 0 for "+s.Zero) || strings.Contains(s.About, "At 0 ") {
		return ""
	}
	return fmt.Sprintf("0 is %q.", s.Zero)
}

func (s Setting) schema() map[string]any {
	out := map[string]any{"title": s.Label, "description": strings.Join(strings.Fields(s.About+" "+s.shownAs()+" "+s.zeroIs()), " ")}
	if s.DefaultIs == "" {
		out["default"] = s.Default()
	}
	switch s.Kind {
	case Pick:
		if s.Name == "theme" {
			text := map[string]any{"type": "string"}
			out["anyOf"] = []any{text, map[string]any{"type": "object", "additionalProperties": false,
				"properties": map[string]any{"light": text, "dark": text}}}
			break
		}
		out["type"] = "string"
		var values []any
		for _, c := range s.Choices() {
			values = append(values, c.Value)
		}
		out["enum"] = values
	case Switch:
		out["type"] = "boolean"
	case Number:
		out["type"], out["minimum"], out["maximum"] = "integer", s.Min, s.Max
	case Words:
		out["type"], out["items"] = "array", map[string]any{"type": "string"}
	case Table:
		switch s.Name {
		case "standingProjects":
			text := map[string]any{"type": "string"}
			out["type"], out["items"] = "array", map[string]any{"type": "object", "required": []string{"name"}, "additionalProperties": false,
				"properties": map[string]any{"name": text, "role": text, "cwd": text, "prompt": text, "home": map[string]any{"type": "boolean"}}}
		case "keys":
			out["type"], out["additionalProperties"] = "object", map[string]any{"type": "string"}
		case "contextWindows":
			out["type"], out["additionalProperties"] = "object", map[string]any{"type": "integer", "minimum": 1}
		default:
			out["type"], out["additionalProperties"] = "object", map[string]any{"type": "object"}
		}
	default:
		out["type"] = "string"
	}
	return out
}
