package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/settings"
)

const pluginUsage = `usage: inout plugin install [<folder> | <git url>@<tag>] [--yes]
       inout plugin remove <id> [--data] [--yes]`

// permissionLines is what each permission lets a plugin do, as install
// lists it.
var permissionLines = map[string]string{
	"tabs.read":        "see tab records, hear tab and window events, and Claude state changes",
	"tabs.read-screen": "read a tab's screen and scrollback as text",
	"tabs.write":       "open tabs, rename and move any tab, and close tabs it opened",
	"tabs.input":       "type into a tab",
	"tabs.decorate":    "write text on tab-bar rows and in the strip",
	"claude.events":    "hear Claude Code's hook events, with their payloads (prompts included)",
	"claude.tools":     "add tools to inout mcp and be called by Claude",
	"ui.notify":        "show toasts and flag tabs",
	"ui.popup":         "show a popup that takes an answer",
}

// pluginCmd is one run of inout plugin.
type pluginCmd struct {
	in       *bufio.Reader
	out, err io.Writer
	env      func(string) string
	yes      bool
	// restart is the plugins installed in this run, for the server to start
	// afresh.
	restart []string
	removed bool
}

// Plugin is `inout plugin install [<folder> | <git url>@<tag>] [--yes]` and
// `inout plugin remove <id> [--data] [--yes]`. Both change what is on disk,
// then tell a running server with plugins-changed (never starting one).
func Plugin(args []string, stdin io.Reader, stdout, stderr io.Writer, env func(string) string) int {
	c := &pluginCmd{in: bufio.NewReader(stdin), out: stdout, err: stderr, env: env}
	usage := func() int {
		fmt.Fprintln(stderr, pluginUsage)
		return 2
	}
	if len(args) == 0 {
		return usage()
	}
	var code int
	switch args[0] {
	case "install":
		rest, ok := c.flags(args[1:], "--yes")
		if !ok || len(rest) > 1 {
			return usage()
		}
		code = c.install(rest)
	case "remove":
		rest, ok := c.flags(args[1:], "--yes", "--data")
		if !ok || len(rest) != 1 {
			return usage()
		}
		code = c.remove(rest[0], slices.Contains(args[1:], "--data"))
	default:
		return usage()
	}
	if len(c.restart) > 0 {
		c.tell(map[string][]string{"restart": c.restart})
	} else if c.removed {
		c.tell(nil)
	}
	return code
}

// flags sets yes from args and returns the arguments that aren't flags.
// Anything else that starts with a dash isn't known (ok is false).
func (c *pluginCmd) flags(args []string, known ...string) (rest []string, ok bool) {
	for _, a := range args {
		switch {
		case !strings.HasPrefix(a, "--"):
			rest = append(rest, a)
		case !slices.Contains(known, a):
			return nil, false
		case a == "--yes":
			c.yes = true
		}
	}
	return rest, true
}

func (c *pluginCmd) say(format string, a ...any) { fmt.Fprintf(c.out, format+"\n", a...) }

func (c *pluginCmd) fail(format string, a ...any) int {
	fmt.Fprintf(c.err, "inout plugin: "+format+"\n", a...)
	return 1
}

// readLine is the next line of stdin without its newline. ok is false when
// there is none (stdin has closed), so an unanswered question is a no.
func (c *pluginCmd) readLine() (line string, ok bool) {
	s, err := c.in.ReadString('\n')
	if err != nil && s == "" {
		return "", false
	}
	return strings.TrimRight(s, "\r\n"), true
}

func (c *pluginCmd) confirm(prompt string) bool {
	fmt.Fprint(c.out, prompt)
	line, ok := c.readLine()
	if !ok {
		fmt.Fprintln(c.out)
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

// tell makes the plugins-changed call, if a server is answering.
func (c *pluginCmd) tell(args any) {
	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	err := call(ctx, "plugins-changed", c.env("INOUT_TAB_ID"), args, nil)
	if err == nil || errors.Is(err, client.ErrNoServer) {
		return
	}
	fmt.Fprintf(c.err, "inout plugin: done, but the running InOut didn't take the change (%v); restart it to pick it up\n", err)
}

// title is a plugin's name for an id that may not be installed: its
// manifest's name, else the id with a capital.
func title(id string) string {
	if m, err := plugin.Read(paths.PluginDir(id)); err == nil && m.Name != "" {
		return m.Name
	}
	return strings.ToUpper(id[:1]) + id[1:]
}

func readInstalledManifest(id string) (*plugin.Manifest, error) {
	return plugin.Read(paths.PluginDir(id))
}

// gitTag splits url@tag at the last @, when what follows holds no / or :
// (so git@host:repo.git@v1 works and git@host:repo.git has no tag).
func gitTag(arg string) (url, tag string, err error) {
	i := strings.LastIndex(arg, "@")
	if i >= 0 {
		if t := arg[i+1:]; t != "" && !strings.ContainsAny(t, "/:") {
			return arg[:i], t, nil
		}
	}
	return "", "", fmt.Errorf("give a tag: %s@<tag>", strings.TrimSuffix(arg, "@"))
}

// plan is one install worked out: where to read and build the plugin, and
// what to record. A folder is linked into place once it has built; a clone
// is moved there.
type plan struct {
	dir    string // read and build here
	source string
	tag    string
	// lock is the git details to record; nil for a folder.
	lock *plugin.Locked
	// wantID, when set, is the id the plugin must have (an install from the
	// lock).
	wantID string
}

func (p plan) describe() string { return describeSource(p.source, p.tag) }

func describeSource(source, tag string) string {
	if tag == "" {
		return source
	}
	return source + "@" + tag
}

func (c *pluginCmd) install(rest []string) int {
	s, err := settings.Load(paths.Settings())
	if err != nil {
		return c.fail("%v: fix the settings file before installing", err)
	}
	if len(rest) == 0 {
		return c.installFromLock(s)
	}
	arg := rest[0]
	if dir, ok := folder(arg); ok {
		return c.installPlan(s, plan{dir: dir, source: dir})
	}
	url, tag, err := gitTag(arg)
	if err != nil {
		return c.fail("%v", err)
	}
	return c.installGit(s, url, tag, "", "")
}

// runGit runs git with args in dir (the current folder when ""). A failure's
// error carries git's output.
func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("git %s: %w\n%s", strings.Join(args[:min(len(args), 2)], " "), err, text)
	}
	return text, nil
}

// installGit installs url at tag: cloned beside the plugins, built there,
// then moved into place. With commit set (from the lock) the clone is
// complete and checked out at that commit.
func (c *pluginCmd) installGit(s settings.Settings, url, tag, commit, wantID string) int {
	if err := os.MkdirAll(paths.Plugins(), 0o755); err != nil {
		return c.fail("%v", err)
	}
	tmp, err := os.MkdirTemp(paths.Plugins(), ".clone-")
	if err != nil {
		return c.fail("%v", err)
	}
	defer os.RemoveAll(tmp)
	args := []string{"clone", "--depth", "1", "--branch", tag, url, tmp}
	if commit != "" {
		// A commit the tag has moved past isn't in a shallow clone.
		args = []string{"clone", "--branch", tag, url, tmp}
	}
	if _, err := runGit("", args...); err != nil {
		return c.fail("couldn't clone %s at %s: %v", url, tag, err)
	}
	if commit != "" {
		if _, err := runGit(tmp, "checkout", "-q", commit); err != nil {
			return c.fail("%s no longer has the commit %s that plugins.lock records for it: %v", url, commit, err)
		}
	}
	head, err := runGit(tmp, "rev-parse", "HEAD")
	if err != nil {
		return c.fail("%v", err)
	}
	return c.installPlan(s, plan{
		dir: tmp, source: url, tag: tag, wantID: wantID,
		lock: &plugin.Locked{URL: url, Tag: tag, Commit: head},
	})
}

func (c *pluginCmd) installFromLock(s settings.Settings) int {
	lock, err := plugin.LoadLock(paths.PluginsLock())
	if err != nil {
		return c.fail("%v", err)
	}
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		return c.fail("%v", err)
	}
	var ids []string
	for id := range lock {
		if _, have := reg.Plugins[id]; !have {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		c.say("Nothing to install: every plugin in plugins.lock is already installed.")
		return 0
	}
	code := 0
	for _, id := range ids {
		l := lock[id]
		if rc := c.installGit(s, l.URL, l.Tag, l.Commit, id); rc != 0 {
			code = rc
		}
	}
	return code
}

// installPlan does the install p describes: read, check, list and ask,
// ask about clashing keys, build, then put it in place and record it.
func (c *pluginCmd) installPlan(s settings.Settings, p plan) int {
	m, err := plugin.Read(p.dir)
	if err != nil {
		return c.fail("%v", err)
	}
	if p.wantID != "" && m.ID != p.wantID {
		return c.fail("plugins.lock has %s at %s, but what it holds is %s", p.wantID, p.describe(), m.ID)
	}
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		return c.fail("%v", err)
	}
	// Commands, tools and panels clash with every other plugin. A key clashes
	// only with a plugin listed before this one in plugins.json: a new plugin
	// goes last, and an update keeps its place, so that is what the keymap
	// does with them at run time.
	others, earlier := plugin.Registry{}, plugin.Registry{}
	seen := false
	for _, id := range reg.IDs {
		if id == m.ID {
			seen = true
			continue
		}
		others.Put(id, reg.Plugins[id])
		if !seen {
			earlier.Put(id, reg.Plugins[id])
		}
	}
	res := plugin.ReservedFor(s)
	cat := plugin.Build(others, readInstalledManifest, res)
	catBefore := plugin.Build(earlier, readInstalledManifest, res)

	if problems := c.refusals(m, reg, cat, res); len(problems) > 0 {
		for _, msg := range problems {
			fmt.Fprintf(c.err, "inout plugin: %s can't be installed: %s\n", m.Name, msg)
		}
		return 1
	}

	old, isUpdate := reg.Plugins[m.ID]
	ask := c.describePlan(m, p, old, isUpdate)
	if ask && !c.yes && !c.confirm("Install it? [y/N] ") {
		c.say("Nothing changed.")
		return 0
	}

	answers, err := c.askKeys(m, s, catBefore)
	if err != nil {
		return c.fail("%v", err)
	}

	if err := c.build(m); err != nil {
		return c.fail("%s's build failed: %v", m.Name, err)
	}
	return c.record(m, p, reg, answers)
}

// refusals are the reasons m can't be installed: what Check refuses, and a
// clash of command, tool or panel (a key clash is asked about instead).
func (c *pluginCmd) refusals(m *plugin.Manifest, reg plugin.Registry, cat plugin.Catalogue, res plugin.Reserved) []string {
	var out []string
	if in, ok := reg.Plugins[m.ID]; ok && in.Source == plugin.BuiltinSource {
		return []string{"it is built in"}
	}
	in := plugin.Installed{Granted: m.Permissions, Enabled: true}
	for _, pr := range plugin.Check(m, in, cat, res) {
		if pr.Refuses || pr.Kind != "key" {
			out = append(out, pr.Message)
		}
	}
	for _, pn := range m.Panels {
		if owner, _, ok := cat.Panel(pn.ID); ok {
			out = append(out, fmt.Sprintf("panel %s is already %s", pn.ID, owns(owner.Manifest.Name)))
		}
	}
	return out
}

// owns is "A's" and "Decisions'".
func owns(name string) string {
	if strings.HasSuffix(name, "s") {
		return name + "'"
	}
	return name + "'s"
}

// describePlan prints what m asks for, and says whether to ask A: always for
// a new plugin, for an update only when it wants a permission not yet
// granted or comes from somewhere else.
func (c *pluginCmd) describePlan(m *plugin.Manifest, p plan, old plugin.Installed, isUpdate bool) bool {
	c.say("%s %s (%s), from %s", m.Name, m.Version, m.ID, p.describe())
	asked := m.Permissions
	lead := "It asks to:"
	if isUpdate {
		asked = nil
		for _, perm := range m.Permissions {
			if !slices.Contains(old.Granted, perm) {
				asked = append(asked, perm)
			}
		}
		lead = "It now also asks to:"
	}
	replaces := isUpdate && old.Source != p.source
	if replaces {
		c.say("%s is installed from %s; this replaces it with %s.", m.Name, describeSource(old.Source, old.Tag), p.describe())
	}
	switch {
	case len(asked) > 0:
		c.say(lead)
		for _, perm := range asked {
			c.say("  %-17s%s", perm, permissionLines[perm])
		}
	case !isUpdate:
		c.say("It asks for no permissions.")
	}
	if len(m.Build.Command) > 0 {
		c.say("Its build runs: %s", strings.Join(m.Build.Command, " "))
	}
	if len(asked) > 0 || !isUpdate {
		c.say("These permissions limit what it does through InOut, not what it can do on this Mac.")
	}
	return !isUpdate || len(asked) > 0 || replaces
}

// build runs the manifest's build command in the plugin's folder, its output
// going to stdout.
func (c *pluginCmd) build(m *plugin.Manifest) error {
	argv := m.Argv(m.Build.Command)
	if len(argv) == 0 {
		return nil
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = m.Dir
	cmd.Stdout, cmd.Stderr = c.out, c.out
	return cmd.Run()
}

// record puts the built plugin in its place and writes what A's answers and
// the install change: the folder or link, A's keys, plugins.json and
// plugins.lock.
func (c *pluginCmd) record(m *plugin.Manifest, p plan, reg plugin.Registry, answers map[string]string) int {
	dest := paths.PluginDir(m.ID)
	if err := os.MkdirAll(paths.Plugins(), 0o755); err != nil {
		return c.fail("%v", err)
	}
	if err := os.RemoveAll(dest); err != nil {
		return c.fail("replacing %s: %v", dest, err)
	}
	if p.lock == nil {
		if err := os.Symlink(p.dir, dest); err != nil {
			return c.fail("linking %s: %v", dest, err)
		}
	} else {
		if err := os.Chmod(p.dir, 0o755); err != nil {
			return c.fail("%v", err)
		}
		if err := os.Rename(p.dir, dest); err != nil {
			return c.fail("moving the clone to %s: %v", dest, err)
		}
	}
	if len(answers) > 0 {
		if err := saveKeys(answers); err != nil {
			return c.fail("saving your keys: %v", err)
		}
	}
	reg.Put(m.ID, plugin.Installed{Source: p.source, Tag: p.tag, Granted: slices.Clone(m.Permissions), Enabled: true})
	if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
		return c.fail("%v", err)
	}
	lock, err := plugin.LoadLock(paths.PluginsLock())
	if err != nil {
		return c.fail("%v", err)
	}
	if p.lock != nil {
		lock[m.ID] = *p.lock
	} else if _, ok := lock[m.ID]; ok {
		delete(lock, m.ID)
	} else {
		lock = nil
	}
	if lock != nil {
		if err := plugin.SaveLock(paths.PluginsLock(), lock); err != nil {
			return c.fail("%v", err)
		}
	}
	c.say("Installed %s.", m.Name)
	c.restart = append(c.restart, m.ID)
	return 0
}

// commandLabel is a command's title less "<plugin name>: ".
func commandLabel(m *plugin.Manifest, command string) string {
	for _, cmd := range m.Commands {
		if cmd.ID == command {
			t, _ := strings.CutPrefix(cmd.Title, m.Name+": ")
			return t
		}
	}
	return command
}

// askKeys finds each of m's keys that is already taken and asks A for
// another, or with --yes leaves it without one. It returns the keys setting
// to save, by command id. cat holds the plugins installed already.
func (c *pluginCmd) askKeys(m *plugin.Manifest, s settings.Settings, cat plugin.Catalogue) (map[string]string, error) {
	var pk []keys.PluginKey
	var commands []keys.PluginCommand
	for _, p := range cat.Plugins {
		for _, k := range p.Keys {
			pk = append(pk, keys.PluginKey{Key: k.Key, Command: k.Command, Label: commandLabel(p.Manifest, k.Command)})
		}
		for _, cmd := range p.Commands {
			commands = append(commands, keys.PluginCommand{ID: cmd.ID, Label: commandLabel(p.Manifest, cmd.ID), Plugin: p.Manifest.ID})
		}
	}
	// WithPlugins logs the keys it can't bind; here that is the question.
	logged := log.Writer()
	log.SetOutput(io.Discard)
	km := keys.Resolve(s).WithPlugins(append([]keys.PluginKey{}, pk...), commands...)
	log.SetOutput(logged)

	holderOf := func(a keys.Action) string {
		if km.IsPlugin(a) {
			if p, cmd, ok := cat.Command(string(a)); ok {
				return owns(p.Manifest.Name) + " " + commandLabel(p.Manifest, cmd.ID)
			}
		}
		return a.Label()
	}
	holder := func(key string) string {
		name, after := strings.CutPrefix(key, "prefix ")
		switch {
		case after:
			if a, ok := km.AfterPrefix(name); ok {
				return holderOf(a)
			}
			if a, ok := km.Direct(name); ok {
				return "used directly for " + holderOf(a)
			}
		case name == km.Prefix():
			return "the prefix"
		default:
			if a, ok := km.Direct(name); ok {
				return holderOf(a)
			}
		}
		return ""
	}

	type clash struct{ key, command, held string }
	var clashes []clash
	for _, k := range m.Keys {
		if _, after := strings.CutPrefix(k.Key, "prefix "); !after {
			if _, rebound := s.Keys[k.Command]; rebound {
				continue // A has already set this command's key
			}
		}
		if held := holder(k.Key); held != "" {
			clashes = append(clashes, clash{k.Key, k.Command, held})
		}
	}
	if len(clashes) == 0 {
		return nil, nil
	}

	// Keys this plugin's other commands keep, which another answer can't take.
	claimed := map[string]string{}
	for _, k := range m.Keys {
		if _, after := strings.CutPrefix(k.Key, "prefix "); !after && !slices.ContainsFunc(clashes, func(cl clash) bool { return cl.key == k.Key }) {
			claimed[k.Key] = k.Command
		}
	}
	// keeps is a direct key the command still has: one of its own that
	// isn't taken, one A's settings give it, or one just typed.
	answers := map[string]string{}
	keeps := func(command string) string {
		if k := answers[command]; k != "" {
			return k
		}
		if k, set := s.Keys[command]; set {
			// The settings replace the manifest's direct keys, with none
			// when "": then the manifest's keys are never bound.
			if k != "" && holder(k) == "" {
				return k
			}
			return ""
		}
		for _, k := range m.Keys {
			if _, after := strings.CutPrefix(k.Key, "prefix "); !after && k.Command == command && claimed[k.Key] == command {
				return k.Key
			}
		}
		return ""
	}
	for _, cl := range clashes {
		label := commandLabel(m, cl.command)
		c.say("%s wants %s for %s, which is %s.", m.Name, cl.key, label, cl.held)
		if k := keeps(cl.command); k != "" {
			c.say("It keeps %s for that.", k)
			continue
		}
		if c.yes {
			c.say("It has no key for that.")
			continue
		}
		_, after := strings.CutPrefix(cl.key, "prefix ")
		prompt := "Another key for it, or Enter for none: "
		if after {
			prompt = "Another key for it (only a direct key, such as ctrl+shift+y, can be given), or Enter for none: "
		}
		for {
			fmt.Fprint(c.out, prompt)
			line, ok := c.readLine()
			answer := strings.TrimSpace(line)
			if !ok || answer == "" {
				if !ok {
					fmt.Fprintln(c.out)
				}
				break // none: the taken key is already left out, so nothing to write
			}
			if !keys.ValidName(answer) {
				c.say("%s isn't a key name the keys setting accepts (ctrl+shift+y, alt+f, f12).", answer)
				continue
			}
			if h := holder(answer); h != "" {
				c.say("%s is already %s.", answer, h)
				continue
			}
			if other, ok := claimed[answer]; ok && other != cl.command {
				c.say("%s is already %s's.", answer, commandLabel(m, other))
				continue
			}
			answers[cl.command] = answer
			claimed[answer] = cl.command
			break
		}
	}
	if len(answers) == 0 {
		return nil, nil
	}
	return answers, nil
}

// saveKeys sets each command's entry under "keys" in settings.json, leaving
// everything else in it as it was. A settings file that is a link is written
// through.
func saveKeys(answers map[string]string) error {
	target, err := followLinks(paths.Settings())
	if err != nil {
		return err
	}
	data, err := os.ReadFile(target)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}")
	}
	top, err := parseJSON(data)
	obj, ok := top.(*jsonObject)
	if err != nil || !ok {
		return fmt.Errorf("%s isn't a JSON object", paths.Settings())
	}
	keysObj := &jsonObject{}
	if v, ok := obj.get("keys"); ok {
		if o, isObj := v.(*jsonObject); isObj {
			keysObj = o
		} else if raw, isRaw := v.(json.RawMessage); !isRaw || string(bytes.TrimSpace(raw)) != "null" {
			return errors.New(`"keys" in the settings isn't an object`)
		}
	}
	ids := make([]string, 0, len(answers))
	for id := range answers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		keysObj.set(id, rawJSON(answers[id]))
	}
	obj.set("keys", keysObj)

	var compact, out bytes.Buffer
	writeCompact(&compact, obj)
	if err := json.Indent(&out, compact.Bytes(), "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	mode := fs.FileMode(0o600)
	if exists {
		if info, err := os.Stat(target); err == nil {
			mode = info.Mode().Perm()
		}
	} else if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return writeFileAtomically(target, out.Bytes(), mode)
}

func (c *pluginCmd) remove(id string, data bool) int {
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		return c.fail("%v", err)
	}
	in, ok := reg.Plugins[id]
	if !ok {
		return c.fail("no plugin %q is installed", id)
	}
	name := title(id)
	if in.Source == plugin.BuiltinSource {
		return c.fail("%s is built in: turn it off in plugins.json instead", name)
	}
	if !c.yes && !c.confirm("Remove "+name+"? [y/N] ") {
		c.say("Nothing changed.")
		return 0
	}
	if err := os.RemoveAll(paths.PluginDir(id)); err != nil {
		return c.fail("%v", err)
	}
	reg.Remove(id)
	if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
		return c.fail("%v", err)
	}
	lock, err := plugin.LoadLock(paths.PluginsLock())
	if err != nil {
		return c.fail("%v", err)
	}
	if _, ok := lock[id]; ok {
		delete(lock, id)
		if err := plugin.SaveLock(paths.PluginsLock(), lock); err != nil {
			return c.fail("%v", err)
		}
	}
	if data {
		if err := os.RemoveAll(paths.PluginData(id)); err != nil {
			return c.fail("%v", err)
		}
	}
	c.say("Removed %s.", name)
	if st, err := settings.Load(paths.Settings()); err == nil {
		var named []string
		for k := range st.Keys {
			if k == id || strings.HasPrefix(k, id+".") {
				named = append(named, k)
			}
		}
		sort.Strings(named)
		if len(named) > 0 {
			c.say("Your keys setting still names %s; take it out if you don't want it.", strings.Join(named, ", "))
		}
	}
	c.removed = true
	return 0
}
