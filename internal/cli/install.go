package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// claudeHookEvents are the Claude Code events inout hook is installed for,
// the same as the floatterm's.
var claudeHookEvents = []string{"SessionStart", "UserPromptSubmit", "Notification", "PostToolUse", "Stop", "SessionEnd"}

const installUsage = `usage: inout install-claude [--uninstall]

Adds inout hook to Claude Code's user settings for each event the
floatterm's hook is on, and registers inout mcp as the inout MCP server.
--uninstall takes both out again. The settings file is
~/.claude/settings.json unless CLAUDE_SETTINGS_FILE is set.
`

// InstallClaude is `inout install-claude [--uninstall]`: it puts inout hook
// into Claude Code's user settings beside the floatterm's hook, and
// registers inout mcp with `claude mcp add`, or takes both out. Everything
// else in the settings is left byte for byte as it was.
func InstallClaude(args []string, stdout, stderr io.Writer, env func(string) string) int {
	uninstall := false
	for _, a := range args {
		switch a {
		case "--uninstall":
			uninstall = true
		case "-h", "--help":
			fmt.Fprint(stdout, installUsage)
			return 0
		default:
			fmt.Fprint(stderr, installUsage)
			return 2
		}
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "inout install-claude:", err)
		return 1
	}
	inout := inoutPath()
	settings := env("CLAUDE_SETTINGS_FILE")
	if settings == "" {
		settings = filepath.Join(env("HOME"), ".claude", "settings.json")
	}

	changed, err := updateClaudeSettings(settings, `"`+inout+`" hook`, uninstall)
	if err != nil {
		return fail(err)
	}
	verb := "Added"
	if uninstall {
		verb = "Removed"
	}
	for _, e := range changed {
		fmt.Fprintf(stdout, "%s inout hook for %s.\n", verb, e)
	}

	claude, err := lookPath("claude", env("PATH"))
	if err != nil {
		if uninstall {
			return fail(errors.New("couldn't find claude on PATH, so the inout MCP server is still registered. Run: claude mcp remove --scope user inout"))
		}
		return fail(fmt.Errorf("couldn't find claude on PATH, so the inout MCP server isn't registered. Run: claude mcp add --scope user inout -- %s mcp", shellQuote(inout)))
	}
	registered := exec.Command(claude, "mcp", "get", "inout").Run() == nil
	mcpChanged := false
	switch {
	case uninstall && registered:
		if out, err := exec.Command(claude, "mcp", "remove", "--scope", "user", "inout").CombinedOutput(); err != nil {
			return fail(fmt.Errorf("claude mcp remove failed: %v\n%s", err, out))
		}
		fmt.Fprintln(stdout, "Removed the inout MCP server.")
		mcpChanged = true
	case !uninstall && !registered:
		if out, err := exec.Command(claude, "mcp", "add", "--scope", "user", "inout", "--", inout, "mcp").CombinedOutput(); err != nil {
			return fail(fmt.Errorf("claude mcp add failed: %v\n%s", err, out))
		}
		fmt.Fprintln(stdout, "Registered the inout MCP server.")
		mcpChanged = true
	}

	if len(changed) == 0 && !mcpChanged {
		if uninstall {
			fmt.Fprintln(stdout, "inout isn't set up in Claude Code, so nothing changed.")
		} else {
			fmt.Fprintln(stdout, "inout is already set up in Claude Code, so nothing changed.")
		}
	}
	return 0
}

// lookPath finds name in the folders of path, as a shell would.
func lookPath(name, path string) (string, error) {
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

// updateClaudeSettings adds command to the settings file for each of
// claudeHookEvents it isn't already on, or with uninstall takes out every
// hook whose command ends in inout" hook. It returns the events it changed,
// and writes the file only when there are some. A link is written through
// to the file it points at.
func updateClaudeSettings(path, command string, uninstall bool) ([]string, error) {
	target := path
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
	}
	data, err := os.ReadFile(target)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		if uninstall {
			return nil, nil
		}
		data = []byte("{}\n")
	}
	updated, changed, err := editHooks(data, func(hooks *jsonObject) ([]string, error) {
		if uninstall {
			return removeInoutHooks(hooks)
		}
		return addHook(hooks, command)
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(changed) == 0 {
		return nil, nil
	}
	mode := fs.FileMode(0o644)
	if exists {
		if info, err := os.Stat(target); err == nil {
			mode = info.Mode().Perm()
		}
	} else if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return nil, err
	}
	return changed, writeFileAtomically(target, updated, mode)
}

// writeFileAtomically writes data beside path then moves it over path in
// one step, so Claude never reads a half-written file.
func writeFileAtomically(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// addHook adds a group running command to each event that doesn't
// already run it.
func addHook(hooks *jsonObject, command string) ([]string, error) {
	var changed []string
	for _, e := range claudeHookEvents {
		groups, err := hookGroups(hooks, e)
		if err != nil {
			return nil, err
		}
		found := false
		for _, g := range groups {
			for _, h := range groupHooks(g) {
				if hookCommandOf(h) == command {
					found = true
				}
			}
		}
		if found {
			continue
		}
		entry := &jsonObject{}
		entry.set("type", rawJSON("command"))
		entry.set("command", rawJSON(command))
		entry.set("timeout", json.RawMessage("5"))
		group := &jsonObject{}
		group.set("hooks", []any{entry})
		hooks.set(e, append(groups, group))
		changed = append(changed, e)
	}
	return changed, nil
}

// removeInoutHooks takes out every hook whose command ends in inout" hook,
// dropping groups and events left empty.
func removeInoutHooks(hooks *jsonObject) ([]string, error) {
	var changed []string
	for _, e := range claudeHookEvents {
		groups, err := hookGroups(hooks, e)
		if err != nil {
			return nil, err
		}
		removed := false
		var kept []any
		for _, g := range groups {
			obj, ok := g.(*jsonObject)
			if !ok {
				kept = append(kept, g)
				continue
			}
			list := groupHooks(g)
			var left []any
			for _, h := range list {
				if strings.HasSuffix(hookCommandOf(h), `inout" hook`) {
					removed = true
				} else {
					left = append(left, h)
				}
			}
			if len(left) == len(list) {
				kept = append(kept, g)
			} else if len(left) > 0 {
				obj.set("hooks", left)
				kept = append(kept, g)
			}
		}
		if !removed {
			continue
		}
		if len(kept) == 0 {
			hooks.remove(e)
		} else {
			hooks.set(e, kept)
		}
		changed = append(changed, e)
	}
	return changed, nil
}

// hookGroups is event's list of hook groups.
func hookGroups(hooks *jsonObject, event string) ([]any, error) {
	v, ok := hooks.get(event)
	if !ok {
		return nil, nil
	}
	groups, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("hooks.%s isn't a list", event)
	}
	return groups, nil
}

// groupHooks is a hook group's hooks, or nil when it has none.
func groupHooks(group any) []any {
	obj, ok := group.(*jsonObject)
	if !ok {
		return nil
	}
	v, _ := obj.get("hooks")
	list, _ := v.([]any)
	return list
}

// hookCommandOf is a hook's command, or "" when it has none.
func hookCommandOf(hook any) string {
	obj, ok := hook.(*jsonObject)
	if !ok {
		return ""
	}
	v, _ := obj.get("command")
	raw, ok := v.(json.RawMessage)
	if !ok {
		return ""
	}
	var s string
	json.Unmarshal(raw, &s)
	return s
}

// jsonObject is a JSON object that keeps its keys in order. Values are
// *jsonObject, []any or, for anything else, the value's own bytes as a
// json.RawMessage.
type jsonObject struct {
	keys   []string
	values map[string]any
}

func (o *jsonObject) get(key string) (any, bool) {
	v, ok := o.values[key]
	return v, ok
}

// set replaces key's value, or adds key at the end.
func (o *jsonObject) set(key string, v any) {
	if o.values == nil {
		o.values = map[string]any{}
	}
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = v
}

func (o *jsonObject) remove(key string) {
	if _, ok := o.values[key]; !ok {
		return
	}
	delete(o.values, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			break
		}
	}
}

// rawJSON is v encoded, with <, > and & left as they are.
func rawJSON(v any) json.RawMessage {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	return json.RawMessage(bytes.TrimRight(b.Bytes(), "\n"))
}

// parseJSON reads raw into jsonObjects, lists and raw values.
func parseJSON(raw json.RawMessage) (any, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || (raw[0] != '{' && raw[0] != '[') {
		return raw, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	var obj *jsonObject
	var list []any
	if raw[0] == '{' {
		obj = &jsonObject{}
	} else {
		list = []any{}
	}
	for dec.More() {
		key := ""
		if obj != nil {
			t, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, _ = t.(string)
		}
		var r json.RawMessage
		if err := dec.Decode(&r); err != nil {
			return nil, err
		}
		v, err := parseJSON(r)
		if err != nil {
			return nil, err
		}
		if obj != nil {
			obj.set(key, v)
		} else {
			list = append(list, v)
		}
	}
	if obj != nil {
		return obj, nil
	}
	return list, nil
}

// writeCompact writes v as compact JSON, keeping each raw value's bytes.
func writeCompact(b *bytes.Buffer, v any) {
	switch v := v.(type) {
	case *jsonObject:
		b.WriteByte('{')
		for i, k := range v.keys {
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(rawJSON(k))
			b.WriteByte(':')
			writeCompact(b, v.values[k])
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, e := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCompact(b, e)
		}
		b.WriteByte(']')
	case json.RawMessage:
		b.Write(v)
	}
}

// indented is v as JSON with 2-space indents, for a value one level into
// the settings object.
func indented(v any) ([]byte, error) {
	var compact, out bytes.Buffer
	writeCompact(&compact, v)
	if err := json.Indent(&out, compact.Bytes(), "  ", "  "); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// editHooks runs edit on the "hooks" object of the settings in data and
// puts the result back in place of the old one, leaving every byte
// outside it as it was. A file without hooks gets them as its last key;
// hooks left empty by edit are taken out. It returns what edit changed.
func editHooks(data []byte, edit func(*jsonObject) ([]string, error)) ([]byte, []string, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, nil, errors.New("the settings aren't a JSON object")
	}
	afterOpen := int(dec.InputOffset())
	open := afterOpen - 1
	prevEnd := -1 // end of the value before hooks, -1 when hooks is first
	lastEnd := -1 // end of the last value
	hooksStart, hooksEnd := -1, -1
	var hooksRaw json.RawMessage
	members := 0
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, fmt.Errorf("the settings aren't valid JSON: %w", err)
		}
		var r json.RawMessage
		if err := dec.Decode(&r); err != nil {
			return nil, nil, fmt.Errorf("the settings aren't valid JSON: %w", err)
		}
		end := int(dec.InputOffset())
		if t == "hooks" {
			prevEnd = lastEnd
			hooksStart, hooksEnd, hooksRaw = end-len(r), end, r
		}
		lastEnd = end
		members++
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return nil, nil, errors.New("the settings aren't valid JSON")
	}
	closeAt := int(dec.InputOffset()) - 1
	if len(bytes.TrimSpace(data[closeAt+1:])) > 0 {
		return nil, nil, errors.New("the settings have something after the JSON object")
	}

	hooks := &jsonObject{}
	if hooksRaw != nil {
		v, err := parseJSON(hooksRaw)
		if err != nil {
			return nil, nil, err
		}
		obj, ok := v.(*jsonObject)
		if !ok {
			return nil, nil, errors.New("hooks isn't an object")
		}
		hooks = obj
	}
	changed, err := edit(hooks)
	if err != nil || len(changed) == 0 {
		return data, nil, err
	}

	var out []byte
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	switch {
	case len(hooks.keys) > 0:
		value, err := indented(hooks)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case hooksRaw != nil:
			out = join(data[:hooksStart], value, data[hooksEnd:])
		case members == 0:
			out = join(data[:open], []byte("{\n  \"hooks\": "), value, []byte("\n}"), data[closeAt+1:])
		default:
			out = join(data[:lastEnd], []byte(",\n  \"hooks\": "), value, data[lastEnd:])
		}
	case hooksRaw == nil:
		return data, nil, nil
	case members == 1:
		out = join(data[:open], []byte("{}"), data[closeAt+1:])
	case prevEnd >= 0:
		out = join(data[:prevEnd], data[hooksEnd:])
	default:
		// hooks is first: take it from its key up to the next key.
		keyStart := afterOpen + bytes.IndexByte(data[afterOpen:], '"')
		next := hooksEnd + bytes.IndexByte(data[hooksEnd:], ',') + 1
		for next < len(data) && strings.ContainsRune(" \t\r\n", rune(data[next])) {
			next++
		}
		out = join(data[:keyStart], data[next:])
	}
	return out, changed, nil
}
