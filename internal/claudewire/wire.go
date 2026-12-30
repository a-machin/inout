// Package claudewire is how InOut wires itself into Claude Code: the hooks in
// Claude's user settings, the inout MCP server, and finding the claude
// binary. The cli commands (install-claude, setup) and the server (repairing
// a moved InOut on start) share it.
package claudewire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/plugin"
)

// HookEvents are the Claude Code events inout hook is installed for: the
// floatterm's, and PreToolUse for the tool running now.
var HookEvents = []string{"SessionStart", "UserPromptSubmit", "Notification", "PreToolUse", "PostToolUse", "Stop", "SessionEnd"}

// StopHookEvents are the other events inout hook is installed for: that a turn
// stopped without finishing, on an error (StopFailure) or by esc (Interrupt),
// and that a tool failed, as one that the user stops does. They're only for a Claude Code that knows them (KnowsStops): one
// that doesn't asks about its settings each time it starts, and waits there.
var StopHookEvents = []string{"StopFailure", "Interrupt", "PostToolUseFailure"}

// stopsSince is the first Claude Code with all StopHookEvents.
var stopsSince = [3]int{2, 1, 335}

// KnowsStops reports whether the claude at the given path knows
// StopHookEvents. One that doesn't say its version in wait doesn't.
func KnowsStops(claude string, wait time.Duration) bool {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	cmd := exec.CommandContext(ctx, claude, "--version")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	var v [3]int
	if _, err := fmt.Sscanf(string(out), "%d.%d.%d", &v[0], &v[1], &v[2]); err != nil {
		return false
	}
	return slices.Compare(v[:], stopsSince[:]) >= 0
}

// PluginHookEvents are the events inout plugin-hook is installed for: the
// ones a plugin's claudeHooks can name.
var PluginHookEvents = []string{"PreToolUse", "Stop", "SessionStart"}

// pluginHookTimeout is the seconds Claude Code gives inout plugin-hook: the
// longest a plugin's hook may run, and a little over.
const pluginHookTimeout = plugin.MaxHookTimeout + 5

// SettingsPath is Claude Code's user settings file: CLAUDE_SETTINGS_FILE
// when set, else ~/.claude/settings.json.
func SettingsPath(getenv func(string) string, home string) string {
	if s := getenv("CLAUDE_SETTINGS_FILE"); s != "" {
		return s
	}
	return filepath.Join(home, ".claude", "settings.json")
}

// RegisterMCP makes the claude at the given path register inout mcp as the
// inout MCP server, pointing at inout (or with uninstall removes it). It
// prints a line for what it did and says whether it changed anything.
func RegisterMCP(claude, inout string, uninstall bool, stdout io.Writer, wait time.Duration) (bool, error) {
	if err := KeptIn(claudeHome()); err != nil {
		return false, err
	}
	runClaude := func(args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		cmd := exec.CommandContext(ctx, claude, args...)
		cmd.WaitDelay = time.Second // a child still holding the output once claude is killed
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			err = fmt.Errorf("claude %s %w in %v", strings.Join(args, " "), ErrClaudeStuck, wait)
		}
		return out, err
	}
	remove := func() error {
		if out, err := runClaude("mcp", "remove", "--scope", "user", "inout"); err != nil {
			return fmt.Errorf("claude mcp remove failed: %v\n%s", err, out)
		}
		return nil
	}
	add := func() error {
		if out, err := runClaude("mcp", "add", "--scope", "user", "inout", "--", inout, "mcp"); err != nil {
			return fmt.Errorf("claude mcp add failed: %v\n%s", err, out)
		}
		return nil
	}
	got, getErr := runClaude("mcp", "get", "inout")
	if errors.Is(getErr, ErrClaudeStuck) {
		return false, getErr
	}
	registered := getErr == nil
	switch {
	case uninstall && registered:
		if err := remove(); err != nil {
			return false, err
		}
		fmt.Fprintln(stdout, "Removed the inout MCP server.")
	case !uninstall && !registered:
		if err := add(); err != nil {
			return false, err
		}
		fmt.Fprintln(stdout, "Registered the inout MCP server.")
	case !uninstall && !RunsPath(got, inout):
		// Registered for an inout somewhere else: point it at this one.
		// claude mcp add refuses a name already there, so the old one goes
		// first, and comes back if the new one can't be added.
		if err := remove(); err != nil {
			return false, err
		}
		if err := add(); err != nil {
			if argv := MCPArgv(got); len(argv) > 0 {
				restore := append([]string{"mcp", "add", "--scope", "user", "inout", "--"}, argv...)
				if out, rerr := runClaude(restore...); rerr != nil {
					return false, fmt.Errorf("%v\nand putting the old inout MCP server back failed too: %v\n%s", err, rerr, out)
				}
				return false, fmt.Errorf("%v\nThe old inout MCP server (%s) is put back.", err, strings.Join(argv, " "))
			}
			return false, err
		}
		fmt.Fprintln(stdout, "Updated the inout MCP server.")
	default:
		return false, nil
	}
	return true, nil
}

// ErrClaudeStuck is a claude command that ran out of wait.
var ErrClaudeStuck = errors.New("gave no answer")

// RunsPath says whether `claude mcp get` output shows the server run by
// path: a word of it is the path itself.
func RunsPath(out []byte, path string) bool {
	for _, field := range strings.Fields(string(out)) {
		if field == path {
			return true
		}
	}
	return false
}

// MCPArgv is the command and arguments `claude mcp get` output shows the
// server run with, from its Command: and Args: lines, or nil when it shows
// no command.
func MCPArgv(out []byte) []string {
	var command string
	var args []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "Command:"); ok {
			command = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "Args:"); ok {
			args = strings.Fields(v)
		}
	}
	if command == "" {
		return nil
	}
	return append([]string{command}, args...)
}

// FindClaude is the claude Claude Code installs as: on PATH, else where the
// native installer, a local install, npm or Homebrew put it. Only
// executable files count. Not found is exec.ErrNotFound.
func FindClaude(getenv func(string) string, home string, systemDirs []string) (string, error) {
	dirs := filepath.SplitList(getenv("PATH"))
	dirs = append(dirs,
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".claude", "local"),
		filepath.Join(home, ".npm-global", "bin"))
	dirs = append(dirs, systemDirs...)
	for _, dir := range dirs {
		if dir == "" {
			dir = "."
		}
		p := filepath.Join(dir, "claude")
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

// hasHook reports whether event e has a hook of kind.
func hasHook(hooks *JSONObject, kind hookKind, e string) (bool, error) {
	groups, err := hookGroups(hooks, e)
	if err != nil {
		return false, err
	}
	for _, g := range groups {
		for _, h := range groupHooks(g) {
			if kind.is(hookCommandOf(h)) {
				return true, nil
			}
		}
	}
	return false, nil
}

// TellsAtStart reports whether the Claude settings at path run inout hook
// each time a session starts, cleared and compacted ones included. It's false
// when they can't be read or have every hook turned off.
func TellsAtStart(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	v, err := ParseJSON(data)
	root, ok := v.(*JSONObject)
	if err != nil || !ok {
		return false
	}
	if off, _ := root.Get("disableAllHooks"); isJSON(off, "true") {
		return false
	}
	h, _ := root.Get("hooks")
	hooks, ok := h.(*JSONObject)
	if !ok {
		return false
	}
	groups, err := hookGroups(hooks, "SessionStart")
	if err != nil {
		return false
	}
	return slices.ContainsFunc(groups, func(g any) bool {
		// One with a matcher runs for only some of the ways a session starts.
		if obj, ok := g.(*JSONObject); ok {
			if m, there := obj.Get("matcher"); there && !isJSON(m, `""`) && !isJSON(m, `"*"`) {
				return false
			}
		}
		return slices.ContainsFunc(groupHooks(g), func(h any) bool { return hookKinds[0].is(hookCommandOf(h)) })
	})
}

// isJSON reports whether v, from ParseJSON, is the plain value written as text.
func isJSON(v any, text string) bool {
	raw, ok := v.(json.RawMessage)
	return ok && string(bytes.TrimSpace(raw)) == text
}

// UpdateSettings makes each of HookEvents, and with stops each of
// StopHookEvents, run command (see addHook) and
// each of PluginHookEvents run command's plugin-hook form, or with uninstall
// takes out every hook whose command ends in inout" hook or inout"
// plugin-hook. command is the quoted path to inout and " hook". It returns a
// line for each event it changed, and writes the file only when there are
// some. A link is written through to the file it points at.
func UpdateSettings(path, command string, uninstall, stops bool) ([]string, error) {
	target, err := FollowLinks(path)
	if err != nil {
		return nil, err
	}
	if err := KeptIn(target); err != nil {
		return nil, err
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
	updated, changed, err := editHooks(data, func(hooks *JSONObject) ([]string, error) {
		hookKind, pluginKind := hookKinds[0], hookKinds[1]
		hookKind.events = slices.Clone(HookEvents)
		for _, e := range StopHookEvents {
			// One already there is moved whatever claude knows.
			has, err := hasHook(hooks, hookKind, e)
			if err != nil {
				continue // the user has something else there, and InOut does without
			}
			if stops || has {
				hookKind.events = append(hookKind.events, e)
			}
		}
		if uninstall {
			a, err := removeInoutHooks(hooks, hookKind)
			if err != nil {
				return nil, err
			}
			b, err := removeInoutHooks(hooks, pluginKind)
			return append(a, b...), err
		}
		a, err := addHook(hooks, hookKind, command)
		if err != nil {
			return nil, err
		}
		b, err := addHook(hooks, pluginKind, PluginHookCommand(command))
		return append(a, b...), err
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
	return changed, WriteFileAtomically(target, updated, mode)
}

// FollowLinks is the file path's links lead to, whether or not it exists
// yet, so a linked settings file (kept in a dotfiles repo, say) is written
// through and the link stays.
func FollowLinks(path string) (string, error) {
	for range 40 {
		link, err := os.Readlink(path)
		if err != nil {
			return path, nil // not a link, or not there
		}
		if !filepath.IsAbs(link) {
			link = filepath.Join(filepath.Dir(path), link)
		}
		path = link
	}
	return "", fmt.Errorf("%s: too many links", path)
}

// WriteFileAtomically writes data beside path then moves it over path in
// one step, so Claude never reads a half-written file.
func WriteFileAtomically(path string, data []byte, mode fs.FileMode) error {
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

// hookKind is one of the commands install-claude puts in the settings:
// inout hook, or inout plugin-hook.
type hookKind struct {
	events []string
	// subcommand is the word after inout's quoted path in the command.
	subcommand string
	// timeout is the seconds Claude Code gives the command.
	timeout int
}

// hookKinds are inout hook and inout plugin-hook.
var hookKinds = [2]hookKind{
	{HookEvents, "hook", 5},
	{PluginHookEvents, "plugin-hook", pluginHookTimeout},
}

// PluginHookCommand is the plugin-hook command beside hookCommand, an inout
// hook command.
func PluginHookCommand(hookCommand string) string {
	return strings.TrimSuffix(hookCommand, " hook") + " plugin-hook"
}

// IsInoutHook says whether a hook command is inout's, wherever inout is:
// its program is called exactly inout, so "/opt/not-inout" isn't.
func IsInoutHook(command string) bool { return hookKinds[0].is(command) }

// is says whether command is this kind of inout command.
func (k hookKind) is(command string) bool {
	return strings.HasSuffix(command, `/inout" `+k.subcommand) || command == `"inout" `+k.subcommand
}

// addHook makes each of kind's events run command once: it adds a group
// running it, or points an inout hook of that kind at another path at this
// one in place and drops any other, so there is never a second. It returns a
// line for each event it changed.
func addHook(hooks *JSONObject, kind hookKind, command string) ([]string, error) {
	var changed []string
	for _, e := range kind.events {
		groups, err := hookGroups(hooks, e)
		if err != nil {
			return nil, err
		}
		var inout []any
		for _, g := range groups {
			for _, h := range groupHooks(g) {
				if kind.is(hookCommandOf(h)) {
					inout = append(inout, h)
				}
			}
		}
		switch {
		case len(inout) == 1 && hookCommandOf(inout[0]) == command:
			continue
		case len(inout) == 0:
			entry := &JSONObject{}
			entry.Set("type", RawJSON("command"))
			entry.Set("command", RawJSON(command))
			entry.Set("timeout", json.RawMessage(strconv.Itoa(kind.timeout)))
			group := &JSONObject{}
			group.Set("hooks", []any{entry})
			hooks.Set(e, append(groups, group))
			changed = append(changed, "Added inout "+kind.subcommand+" for "+e+".")
			continue
		}
		// Keep the one already at command if there is one, else the first.
		keep := inout[0]
		for _, h := range inout {
			if hookCommandOf(h) == command {
				keep = h
				break
			}
		}
		keep.(*JSONObject).Set("command", RawJSON(command))
		hooks.Set(e, dropHooks(groups, func(h any) bool { return h != keep && kind.is(hookCommandOf(h)) }))
		changed = append(changed, "Updated inout "+kind.subcommand+" for "+e+".")
	}
	return changed, nil
}

// dropHooks is groups without the hooks drop picks, leaving out groups
// that end up empty.
func dropHooks(groups []any, drop func(any) bool) []any {
	var kept []any
	for _, g := range groups {
		obj, ok := g.(*JSONObject)
		if !ok {
			kept = append(kept, g)
			continue
		}
		list := groupHooks(g)
		var left []any
		for _, h := range list {
			if !drop(h) {
				left = append(left, h)
			}
		}
		if len(left) == len(list) {
			kept = append(kept, g)
		} else if len(left) > 0 {
			obj.Set("hooks", left)
			kept = append(kept, g)
		}
	}
	return kept
}

// removeInoutHooks takes out every hook of kind (a command ending in inout"
// and its subcommand), dropping groups and events left empty. It returns a
// line for each event it changed.
func removeInoutHooks(hooks *JSONObject, kind hookKind) ([]string, error) {
	var changed []string
	for _, e := range kind.events {
		groups, err := hookGroups(hooks, e)
		if err != nil {
			return nil, err
		}
		removed := false
		for _, g := range groups {
			for _, h := range groupHooks(g) {
				if kind.is(hookCommandOf(h)) {
					removed = true
				}
			}
		}
		if !removed {
			continue
		}
		if kept := dropHooks(groups, func(h any) bool { return kind.is(hookCommandOf(h)) }); len(kept) == 0 {
			hooks.Remove(e)
		} else {
			hooks.Set(e, kept)
		}
		changed = append(changed, "Removed inout "+kind.subcommand+" for "+e+".")
	}
	return changed, nil
}

// hookGroups is event's list of hook groups.
func hookGroups(hooks *JSONObject, event string) ([]any, error) {
	v, ok := hooks.Get(event)
	if !ok || isNull(v) {
		return nil, nil
	}
	groups, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("hooks.%s isn't a list", event)
	}
	return groups, nil
}

// isNull says whether v is JSON's null.
func isNull(v any) bool {
	raw, ok := v.(json.RawMessage)
	return ok && string(raw) == "null"
}

// groupHooks is a hook group's hooks, or nil when it has none.
func groupHooks(group any) []any {
	obj, ok := group.(*JSONObject)
	if !ok {
		return nil
	}
	v, _ := obj.Get("hooks")
	list, _ := v.([]any)
	return list
}

// hookCommandOf is a hook's command, or "" when it has none.
func hookCommandOf(hook any) string {
	obj, ok := hook.(*JSONObject)
	if !ok {
		return ""
	}
	v, _ := obj.Get("command")
	raw, ok := v.(json.RawMessage)
	if !ok {
		return ""
	}
	var s string
	json.Unmarshal(raw, &s)
	return s
}

// JSONObject is a JSON object that keeps its keys in order. Values are
// *JSONObject, []any or, for anything else, the value's own bytes as a
// json.RawMessage.
type JSONObject struct {
	keys   []string
	values map[string]any
}

func (o *JSONObject) Get(key string) (any, bool) {
	v, ok := o.values[key]
	return v, ok
}

// set replaces key's value, or adds key at the end.
func (o *JSONObject) Set(key string, v any) {
	if o.values == nil {
		o.values = map[string]any{}
	}
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = v
}

func (o *JSONObject) Remove(key string) {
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

// RawJSON is v encoded, with <, > and & left as they are.
func RawJSON(v any) json.RawMessage {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	return json.RawMessage(bytes.TrimRight(b.Bytes(), "\n"))
}

// ParseJSON reads raw into jsonObjects, lists and raw values.
func ParseJSON(raw json.RawMessage) (any, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || (raw[0] != '{' && raw[0] != '[') {
		return raw, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	var obj *JSONObject
	var list []any
	if raw[0] == '{' {
		obj = &JSONObject{}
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
		v, err := ParseJSON(r)
		if err != nil {
			return nil, err
		}
		if obj != nil {
			obj.Set(key, v)
		} else {
			list = append(list, v)
		}
	}
	if obj != nil {
		return obj, nil
	}
	return list, nil
}

// WriteCompact writes v as compact JSON, keeping each raw value's bytes.
func WriteCompact(b *bytes.Buffer, v any) {
	switch v := v.(type) {
	case *JSONObject:
		b.WriteByte('{')
		for i, k := range v.keys {
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(RawJSON(k))
			b.WriteByte(':')
			WriteCompact(b, v.values[k])
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, e := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			WriteCompact(b, e)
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
	WriteCompact(&compact, v)
	if err := json.Indent(&out, compact.Bytes(), "  ", "  "); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// editHooks runs edit on the "hooks" object of the settings in data and
// puts the result back in place of the old one, leaving every byte
// outside it as it was. A file without hooks gets them as its last key;
// hooks left empty by edit are taken out. It returns what edit changed.
func editHooks(data []byte, edit func(*JSONObject) ([]string, error)) ([]byte, []string, error) {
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

	hooks := &JSONObject{}
	if hooksRaw != nil && string(hooksRaw) != "null" {
		v, err := ParseJSON(hooksRaw)
		if err != nil {
			return nil, nil, err
		}
		obj, ok := v.(*JSONObject)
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
