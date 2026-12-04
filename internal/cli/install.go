package cli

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
	"strings"
	"time"
)

// claudeHookEvents are the Claude Code events inout hook is installed for,
// the same as the floatterm's.
var claudeHookEvents = []string{"SessionStart", "UserPromptSubmit", "Notification", "PostToolUse", "Stop", "SessionEnd"}

var installFlags = []flagDoc{
	{"--uninstall", "", "Take the hook and the MCP server out again"},
}

var installUsage = usage{
	what:     "Adds inout hook to Claude Code's user settings for each event the floatterm's hook is on, and registers inout mcp as the inout MCP server. The settings file is ~/.claude/settings.json unless CLAUDE_SETTINGS_FILE is set. Run it again after moving inout.",
	forms:    []string{"inout install-claude " + synopsis(installFlags)},
	flags:    installFlags,
	examples: []string{"inout install-claude", "inout install-claude --uninstall"},
}

// InstallClaude is `inout install-claude [--uninstall]`: it puts inout hook
// into Claude Code's user settings beside the floatterm's hook, and
// registers inout mcp with `claude mcp add`, or takes both out. Everything
// else in the settings is left byte for byte as it was.
func InstallClaude(args []string, stdout, stderr io.Writer, env func(string) string) int {
	uninstall := false
	for _, a := range args {
		if isHelp(a) {
			return showHelp(stdout, installUsage)
		}
		if _, ok := findFlag(installFlags, a); !ok {
			return refuse(stderr, "install-claude", "don't know "+a, installUsage)
		}
		uninstall = true // --uninstall is its only flag
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "inout install-claude:", err)
		return 1
	}
	inout := inoutPath()
	settings := claudeSettingsPath(env, env("HOME"))

	changed, err := updateClaudeSettings(settings, `"`+inout+`" hook`, uninstall)
	if err != nil {
		return fail(err)
	}
	for _, line := range changed {
		fmt.Fprintln(stdout, line)
	}

	claude, err := findClaudeBinary(env, env("HOME"))
	if err != nil {
		install := " Install it with: " + claudeInstallCommand
		if uninstall {
			return fail(errors.New("couldn't find claude, so the inout MCP server is still registered." + install + ", then run: claude mcp remove --scope user inout"))
		}
		return fail(fmt.Errorf("couldn't find claude, so the inout MCP server isn't registered.%s, then run: claude mcp add --scope user inout -- %s mcp", install, shellQuote(inout)))
	}
	mcpChanged, err := registerMCP(claude, inout, uninstall, stdout)
	if err != nil {
		return fail(err)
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

// claudeInstallCommand is how to install Claude Code.
const claudeInstallCommand = "curl -fsSL https://claude.ai/install.sh | bash"

// claudeSettingsPath is Claude Code's user settings file: CLAUDE_SETTINGS_FILE
// when set, else ~/.claude/settings.json.
func claudeSettingsPath(getenv func(string) string, home string) string {
	if s := getenv("CLAUDE_SETTINGS_FILE"); s != "" {
		return s
	}
	return filepath.Join(home, ".claude", "settings.json")
}

// registerMCP makes the claude at the given path register inout mcp as the
// inout MCP server, pointing at inout (or with uninstall removes it). It
// prints a line for what it did and says whether it changed anything.
func registerMCP(claude, inout string, uninstall bool, stdout io.Writer) (bool, error) {
	runClaude := func(args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), claudeWait)
		defer cancel()
		cmd := exec.CommandContext(ctx, claude, args...)
		cmd.WaitDelay = time.Second // a child still holding the output once claude is killed
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			err = fmt.Errorf("claude %s %w in %v", strings.Join(args, " "), errClaudeStuck, claudeWait)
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
	if errors.Is(getErr, errClaudeStuck) {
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
	case !uninstall && !runsPath(got, inout):
		// Registered for an inout somewhere else: point it at this one.
		// claude mcp add refuses a name already there, so the old one goes
		// first, and comes back if the new one can't be added.
		if err := remove(); err != nil {
			return false, err
		}
		if err := add(); err != nil {
			if argv := mcpArgv(got); len(argv) > 0 {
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

// claudeWait is how long each claude mcp command gets: it can stop to ask
// something, and install-claude mustn't hang on it.
var claudeWait = 10 * time.Second

// errClaudeStuck is a claude command that ran out of claudeWait.
var errClaudeStuck = errors.New("gave no answer")

// runsPath says whether `claude mcp get` output shows the server run by
// path: a word of it is the path itself.
func runsPath(out []byte, path string) bool {
	for _, field := range strings.Fields(string(out)) {
		if field == path {
			return true
		}
	}
	return false
}

// mcpArgv is the command and arguments `claude mcp get` output shows the
// server run with, from its Command: and Args: lines, or nil when it shows
// no command.
func mcpArgv(out []byte) []string {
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

// systemClaudeDirs are the folders findClaudeBinary tries after PATH and the
// home folder's own. A variable so tests can keep the machine's real claude
// out of them.
var systemClaudeDirs = []string{"/opt/homebrew/bin", "/usr/local/bin", "/home/linuxbrew/.linuxbrew/bin"}

// findClaudeBinary is the claude Claude Code installs as: on PATH, else where the
// native installer, a local install, npm or Homebrew put it. Only
// executable files count. Not found is exec.ErrNotFound.
func findClaudeBinary(getenv func(string) string, home string) (string, error) {
	dirs := filepath.SplitList(getenv("PATH"))
	dirs = append(dirs,
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".claude", "local"),
		filepath.Join(home, ".npm-global", "bin"))
	dirs = append(dirs, systemClaudeDirs...)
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

// updateClaudeSettings makes each of claudeHookEvents run command (see
// addHook), or with uninstall takes out every hook whose command ends in
// inout" hook. It returns a line for each event it changed,
// and writes the file only when there are some. A link is written through
// to the file it points at.
func updateClaudeSettings(path, command string, uninstall bool) ([]string, error) {
	target, err := followLinks(path)
	if err != nil {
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

// followLinks is the file path's links lead to, whether or not it exists
// yet, so a linked settings file (kept in a dotfiles repo, say) is written
// through and the link stays.
func followLinks(path string) (string, error) {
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

// isInoutHook says whether a hook command is inout's, wherever inout is:
// its program is called exactly inout, so "/opt/not-inout" isn't.
func isInoutHook(command string) bool {
	return strings.HasSuffix(command, `/inout" hook`) || command == `"inout" hook`
}

// addHook makes each event run command once: it adds a group running it,
// or points an inout hook at another path at this one in place and drops
// any other inout hooks, so there is never a second. It returns a line for
// each event it changed.
func addHook(hooks *jsonObject, command string) ([]string, error) {
	var changed []string
	for _, e := range claudeHookEvents {
		groups, err := hookGroups(hooks, e)
		if err != nil {
			return nil, err
		}
		var inout []any
		for _, g := range groups {
			for _, h := range groupHooks(g) {
				if isInoutHook(hookCommandOf(h)) {
					inout = append(inout, h)
				}
			}
		}
		switch {
		case len(inout) == 1 && hookCommandOf(inout[0]) == command:
			continue
		case len(inout) == 0:
			entry := &jsonObject{}
			entry.set("type", rawJSON("command"))
			entry.set("command", rawJSON(command))
			entry.set("timeout", json.RawMessage("5"))
			group := &jsonObject{}
			group.set("hooks", []any{entry})
			hooks.set(e, append(groups, group))
			changed = append(changed, "Added inout hook for "+e+".")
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
		keep.(*jsonObject).set("command", rawJSON(command))
		hooks.set(e, dropHooks(groups, func(h any) bool { return h != keep && isInoutHook(hookCommandOf(h)) }))
		changed = append(changed, "Updated inout hook for "+e+".")
	}
	return changed, nil
}

// dropHooks is groups without the hooks drop picks, leaving out groups
// that end up empty.
func dropHooks(groups []any, drop func(any) bool) []any {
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
			if !drop(h) {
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
	return kept
}

// removeInoutHooks takes out every hook whose command ends in inout" hook,
// dropping groups and events left empty. It returns a line for each event
// it changed.
func removeInoutHooks(hooks *jsonObject) ([]string, error) {
	var changed []string
	for _, e := range claudeHookEvents {
		groups, err := hookGroups(hooks, e)
		if err != nil {
			return nil, err
		}
		removed := false
		for _, g := range groups {
			for _, h := range groupHooks(g) {
				if isInoutHook(hookCommandOf(h)) {
					removed = true
				}
			}
		}
		if !removed {
			continue
		}
		if kept := dropHooks(groups, func(h any) bool { return isInoutHook(hookCommandOf(h)) }); len(kept) == 0 {
			hooks.remove(e)
		} else {
			hooks.set(e, kept)
		}
		changed = append(changed, "Removed inout hook for "+e+".")
	}
	return changed, nil
}

// hookGroups is event's list of hook groups.
func hookGroups(hooks *jsonObject, event string) ([]any, error) {
	v, ok := hooks.get(event)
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
	if hooksRaw != nil && string(hooksRaw) != "null" {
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
