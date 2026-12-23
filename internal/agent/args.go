package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// placeholder is {name} or {name:translator} in an argument. Braces round
// anything else are only text.
var placeholder = regexp.MustCompile(`\{([A-Za-z][A-Za-z0-9_-]*)(?::([A-Za-z0-9_-]+))?\}`)

// translators put a value into another format, by the names a file uses.
// Each takes the values it's given a case for.
var translators = map[string]func(value any) (string, bool){
	"toml":           toml,
	"claude-agents":  claudeAgents,
	"claude-plugins": claudePlugins,
}

// samples has a value of each placeholder's kind, to check a file with.
var samples = map[string]any{
	"session": "", "roleName": "", "toolsCommand": "", "instructions": "", "folder": "", "model": "", "name": "", "prompt": "",
	"toolsArgs": []string{}, "pluginsOff": []string{}, "role": Role{},
}

// fill is one placeholder's value as text.
func fill(value any, translator string) (string, bool) {
	if translator == "" {
		s, ok := value.(string)
		return s, ok
	}
	to := translators[translator]
	if to == nil {
		return "", false
	}
	return to(value)
}

// checkArgs is what's wrong with the arguments of a field that has to use
// every one of must, and can use only names.
func checkArgs(field string, args, must, names []string) error {
	used := map[string]bool{}
	for _, a := range args {
		for _, m := range placeholder.FindAllStringSubmatch(a, -1) {
			if !slices.Contains(names, m[1]) {
				return wrong(field, "%s can't be used here", m[0])
			}
			if _, ok := fill(samples[m[1]], m[2]); !ok {
				return wrong(field, "%s can't be written that way", m[0])
			}
			used[m[1]] = true
		}
	}
	for _, m := range must {
		if !used[m] {
			return wrong(field, "this has to say where {%s} goes", m)
		}
	}
	return nil
}

// expand is a field's arguments with its values in place. A value is never
// looked in for placeholders. One that would start an argument with a dash,
// where a program could take it for an option, gets a space before it.
func expand(args []string, values map[string]any) []string {
	out := make([]string, 0, len(args))
	safe := false // after a --, nothing is an option
	for _, a := range args {
		text := placeholder.ReplaceAllStringFunc(a, func(found string) string {
			m := placeholder.FindStringSubmatch(found)
			s, _ := fill(values[m[1]], m[2]) // checked when the file was read
			return s
		})
		if !safe && strings.HasPrefix(text, "-") && !strings.HasPrefix(a, "-") {
			text = " " + text
		}
		safe = safe || a == "--"
		out = append(out, text)
	}
	return out
}

// toml is text or a list as a TOML value.
func toml(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		var b strings.Builder
		b.WriteByte('"')
		for _, r := range v { // a byte that isn't UTF-8 comes out as U+FFFD
			switch {
			case r == '"' || r == '\\':
				b.WriteByte('\\')
				b.WriteRune(r)
			case r == '\n':
				b.WriteString(`\n`)
			case r == '\t':
				b.WriteString(`\t`)
			case r < ' ' || r == 0x7f:
				fmt.Fprintf(&b, `\u%04X`, r)
			default:
				b.WriteRune(r)
			}
		}
		b.WriteByte('"')
		return b.String(), true
	case []string:
		items := make([]string, len(v))
		for i, s := range v {
			items[i], _ = toml(s)
		}
		return "[" + strings.Join(items, ", ") + "]", true
	}
	return "", false
}

// claudeAgents is a role as Claude Code's --agents takes it.
func claudeAgents(value any) (string, bool) {
	r, ok := value.(Role)
	if !ok {
		return "", false
	}
	type agent struct {
		Description string `json:"description"`
		Prompt      string `json:"prompt"`
		Model       string `json:"model,omitempty"`
	}
	return plainJSON(map[string]agent{r.Name: {r.Description, r.Text, r.Model}}), true
}

// claudePlugins is the plugins to turn off as Claude Code's --settings
// takes them.
func claudePlugins(value any) (string, bool) {
	ids, ok := value.([]string)
	if !ok {
		return "", false
	}
	off := map[string]bool{}
	for _, id := range ids {
		off[id] = false
	}
	return plainJSON(map[string]any{"enabledPlugins": off}), true
}

// plainJSON is v with < and & left readable, as it's seen in a command.
func plainJSON(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err) // maps of text always encode
	}
	return strings.TrimSuffix(b.String(), "\n")
}
