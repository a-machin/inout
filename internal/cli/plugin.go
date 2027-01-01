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
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"syscall"

	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/keyname"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/settings"
)

var (
	pluginInstallFlags = []flagDoc{{"--yes", "", "Ask nothing here: InOut's window still asks whether to install it, and a key that's taken is left out"}}
	pluginRemoveFlags  = []flagDoc{
		{"--data", "", "Also delete the plugin's data folder"},
		{"--yes", "", "Skip the question"},
	}

	pluginInstallUsage = usage{
		what:  "Links a plugin's folder into InOut and runs its build, or clones a git tag and builds it. It shows what the plugin asks to do and asks before installing. With no source it installs every plugin in plugins.lock that isn't installed yet.",
		forms: []string{"inout plugin install [<folder> | <git url>@<tag>] " + synopsis(pluginInstallFlags)},
		flags: pluginInstallFlags,
		examples: []string{
			"inout plugin install ~/code/tally",
			"inout plugin install git@host:team/tally.git@v0.1.0 --yes",
		},
	}
	pluginListUsage = usage{
		what:     "Shows each plugin's id and version, where it came from, its permissions, and (with InOut running) its state.",
		forms:    []string{"inout plugin list"},
		examples: []string{"inout plugin list"},
	}
	pluginRemoveUsage = usage{
		what:     "Asks, then deletes the plugin's folder or link and its entries in plugins.json and plugins.lock. Its data folder stays unless you give --data.",
		forms:    []string{"inout plugin remove <id> " + synopsis(pluginRemoveFlags)},
		flags:    pluginRemoveFlags,
		examples: []string{"inout plugin remove tally", "inout plugin remove tally --data --yes"},
	}
	pluginDoctorUsage = usage{
		what:     "Checks each installed plugin (or the one named): its manifest, permissions, clashes, input schemas and that it starts and answers. Prints a line per check and exits 1 if any fails.",
		forms:    []string{"inout plugin doctor [<id>]"},
		examples: []string{"inout plugin doctor", "inout plugin doctor tally"},
	}
	pluginOffUsage = usage{
		what:     "Turns a plugin off, a built-in one too: it stops, and its commands, keys and panels go. Its settings and what it has saved stay.",
		forms:    []string{"inout plugin off <id>"},
		examples: []string{"inout plugin off tally"},
	}
	pluginOnUsage = usage{
		what:     "Turns a plugin that's off on again.",
		forms:    []string{"inout plugin on <id>"},
		examples: []string{"inout plugin on tally"},
	}
	pluginUsage = usage{
		what: "Installs, lists, removes and checks plugins, and turns them on or off. Run inout plugin <subcommand> --help for its flags.",
		forms: []string{
			"inout plugin install [<folder> | <git url>@<tag>] [--yes]",
			"inout plugin list",
			"inout plugin remove <id> [--data] [--yes]",
			"inout plugin off <id>",
			"inout plugin on <id>",
			"inout plugin doctor [<id>]",
		},
		examples: []string{"inout plugin list"},
	}
)

// permissionLines is what each permission lets a plugin do, as install
// lists it.
var permissionLines = map[string]string{
	"tabs.read":        "see tab records, hear tab and window events, and Claude state changes",
	"tabs.read-screen": "read a tab's screen and scrollback as text",
	"tabs.write":       "open tabs, rename and move any tab, and close tabs it opened",
	"tabs.input":       "type into a tab",
	"tabs.type":        "type into any tab, after you say yes",
	"tabs.decorate":    "write text on a session's row, in the Session block and in the bottom bar",
	"claude.events":    "hear Claude Code's hook events, with their payloads (prompts included), and say that a question a session asked in chat is settled",
	"claude.tools":     "add tools to inout mcp and be called by Claude",
	"claude.deliver":   "leave text for a tab's Claude, given to it through its hooks",
	"claude.hooks":     "run its own Claude Code hooks, which can stop a tool or send Claude back to work",
	"ui.notify":        "show toasts, flag tabs and say a line in the bottom bar",
	"ui.popup":         "show a popup that takes an answer",
}

// pluginCmd is one run of inout plugin.
type pluginCmd struct {
	stopped  bool // the user stopped it at a question, so it asks nothing more
	in       *bufio.Reader
	out, err io.Writer
	env      func(string) string
	yes      bool
	// restart is the plugins installed in this run, for the server to start
	// afresh.
	restart []string
	// changed is that one was removed or turned on or off.
	changed bool
}

// Plugin is `inout plugin install [<folder> | <git url>@<tag>] [--yes]`,
// `inout plugin list`, `inout plugin remove <id> [--data] [--yes]` and
// `inout plugin doctor [<id>]`. Install and remove change what is on disk,
// then tell a running server with plugins-changed (never starting one).
func Plugin(args []string, stdin io.Reader, stdout, stderr io.Writer, env func(string) string) int {
	c := &pluginCmd{in: bufio.NewReader(stdin), out: stdout, err: stderr, env: env}
	which := pluginUsage
	if len(args) > 0 {
		if u, ok := usages["plugin "+args[0]]; ok {
			which = u
		}
	}
	if len(args) > 0 && hasHelp(args) {
		return showHelp(stdout, which)
	}
	usage := func() int { return refuse(stderr, "plugin", "", which) }
	if len(args) == 0 {
		return usage()
	}
	if args[0] != "list" && args[0] != "doctor" {
		ctx, cancel := context.WithTimeout(context.Background(), commandWait)
		defer cancel()
		// Before it writes anything: an update that has nothing to ask makes no
		// call until it's done.
		if err := client.OneInOut(ctx); err != nil {
			return c.fail("%v", err)
		}
	}
	var code int
	switch args[0] {
	case "install":
		rest, ok := c.flags(args[1:], flagNames(pluginInstallFlags)...)
		if !ok || len(rest) > 1 {
			return usage()
		}
		code = c.install(rest)
	case "remove":
		rest, ok := c.flags(args[1:], flagNames(pluginRemoveFlags)...)
		if !ok || len(rest) != 1 {
			return usage()
		}
		code = c.remove(rest[0], slices.Contains(args[1:], "--data"))
	case "off", "on":
		if len(args) != 2 || strings.HasPrefix(args[1], "-") {
			return usage()
		}
		code = c.turn(args[1], args[0] == "on")
	case "list":
		if len(args) != 1 {
			return usage()
		}
		return c.list()
	case "doctor":
		if len(args) > 2 || (len(args) == 2 && strings.HasPrefix(args[1], "-")) {
			return usage()
		}
		return c.doctor(args[1:])
	default:
		return usage()
	}
	if len(c.restart) > 0 {
		c.tell(map[string][]string{"restart": c.restart})
	} else if c.changed {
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
		if c.stopped {
			break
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
	reg, ok := c.fits(m, s)
	if !ok {
		return 1
	}

	old, isUpdate := reg.Plugins[m.ID]
	var told strings.Builder // what the question says, too
	out := c.out
	c.out = io.MultiWriter(out, &told)
	ask := c.describePlan(m, p, old, isUpdate)
	c.out = out
	if ask {
		inTerminal := func() bool { return c.confirm("Install it? [y/N] ") }
		if c.yes {
			inTerminal = nil
		}
		// The first line is the name, which the title has.
		_, body, _ := strings.Cut(told.String(), "\n")
		// Stopping it here still clears up a clone.
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		yes, err := agreed(ctx, c.env("INOUT_TAB_ID"), question{Title: fmt.Sprintf("Install the plugin %s %s?", m.Name, m.Version),
			Body: "From " + p.describe() + "\n" + strings.TrimSpace(bulleted(body)), Yes: "install it"}, inTerminal)
		stop()
		if err != nil {
			c.stopped = errors.Is(err, errStopped)
			return c.fail("%v", err)
		}
		if !yes {
			c.say("Nothing changed.")
			return 0
		}
		// The answer can take minutes, so all of it is looked at again.
		if now, err := plugin.Read(p.dir); err != nil || !reflect.DeepEqual(now, m) {
			return c.fail("%s changed while you were being asked, so it wasn't installed: run it again", m.Name)
		}
		if s, err = settings.Load(paths.Settings()); err != nil {
			return c.fail("%v: fix the settings file before installing", err)
		}
		if reg, ok = c.fits(m, s); !ok {
			return 1
		}
		// An update's question only named what was new to the one there then.
		if now, there := reg.Plugins[m.ID]; there != isUpdate || !reflect.DeepEqual(now, old) {
			return c.fail("the %s you have changed while you were being asked, so nothing was installed: run it again", m.Name)
		}
	}

	answers, err := c.askKeys(m, s, reg)
	if err != nil {
		return c.fail("%v", err)
	}

	if err := c.build(m); err != nil {
		return c.fail("%s's build failed: %v", m.Name, err)
	}
	return c.record(m, p, answers, old, isUpdate)
}

// fits checks m against the plugins installed now and the settings s, and says
// what's wrong when ok is false.
func (c *pluginCmd) fits(m *plugin.Manifest, s settings.Settings) (reg plugin.Registry, ok bool) {
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		c.fail("%v", err)
		return reg, false
	}
	others := plugin.Registry{}
	for _, id := range reg.IDs {
		if id != m.ID {
			others.Put(id, reg.Plugins[id])
		}
	}
	res := plugin.ReservedFor(s)
	cat := plugin.Build(others, readInstalledManifest, res)
	problems := c.refusals(m, reg, cat, res)
	for _, msg := range problems {
		fmt.Fprintf(c.err, "inout plugin: %s can't be installed: %s\n", m.Name, msg)
	}
	return reg, len(problems) == 0
}

// refusals are the reasons m can't be installed: what Check refuses, and a
// clash of command, tool or panel (a key clash is asked about instead).
func (c *pluginCmd) refusals(m *plugin.Manifest, reg plugin.Registry, cat plugin.Catalogue, res plugin.Reserved) []string {
	var out []string
	if plugin.IsBuiltin(m.ID) {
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

// bulleted is what describePlan printed, for a question's box: a box wraps a
// long line, so each thing in a list starts with a dash instead of a column.
func bulleted(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		one, listed := strings.CutPrefix(l, "  ")
		if !listed {
			continue
		}
		name, rest, _ := strings.Cut(one, " ")
		if does, ok := permissionLines[name]; ok && strings.TrimSpace(rest) == does { // not a command's title
			one = name + ": " + does
		}
		lines[i] = "- " + one
	}
	return strings.Join(lines, "\n")
}

// describePlan prints what m asks for, and says whether to ask A: always for
// a new plugin, for an update only when it wants a permission not yet
// granted, says agents may run another of its commands without asking, or comes
// from somewhere else, or when the plugin is off, as installing turns it on.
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
	var unasked []string
	for _, cmd := range m.Commands {
		if cmd.Agents && (!isUpdate || replaces || !slices.Contains(old.Agents, cmd.ID)) {
			unasked = append(unasked, cmd.Title)
		}
	}
	if len(unasked) > 0 {
		lead := "Agents may run these without asking you:"
		if isUpdate && !replaces {
			lead = "Agents may now also run these without asking you:"
		}
		c.say(lead)
		for _, one := range unasked {
			c.say("  %s", one)
		}
	}
	if len(m.Keys) > 0 {
		var ks []string
		for _, k := range m.Keys {
			ks = append(ks, k.Key+" for "+commandLabel(m, k.Command))
		}
		c.say("Keys: %s", strings.Join(ks, ", "))
	}
	if len(m.Build.Command) > 0 {
		c.say("Its build runs: %s", strings.Join(m.Build.Command, " "))
	}
	if len(asked) > 0 || !isUpdate {
		c.say("These permissions limit what it does through InOut, not what it can do on this computer.")
	}
	off := isUpdate && !old.Enabled
	if off {
		c.say("%s is off now, and installing it turns it on.", m.Name)
	}
	return !isUpdate || off || len(asked) > 0 || replaces || len(unasked) > 0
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
func (c *pluginCmd) record(m *plugin.Manifest, p plan, answers map[string]string, old plugin.Installed, isUpdate bool) int {
	reg, err := plugin.LoadRegistry(paths.PluginsFile()) // as it is now, not before the question and the build
	if err != nil {
		return c.fail("%v", err)
	}
	// It may have been turned off or removed during the build.
	if now, there := reg.Plugins[m.ID]; there != isUpdate || !reflect.DeepEqual(now, old) {
		return c.fail("the %s you have changed during the install, so nothing was installed: run it again", m.Name)
	}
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
	reg.Put(m.ID, plugin.Installed{Source: p.source, Tag: p.tag, Granted: slices.Clone(m.Permissions), Enabled: true, Agents: m.ForAgents()})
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

// keyHolders is the keymap with the plugins in cat bound as the app binds
// them, and a function giving what holds a key ("ctrl+shift+g", or
// "prefix T") as a phrase, or "" when nothing does.
func keyHolders(s settings.Settings, cat plugin.Catalogue) (keys.Keymap, func(key string) string) {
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
			if name == "esc" {
				return "what lets go of the prefix"
			}
			if a, ok := km.AfterPrefix(name); ok {
				return holderOf(a)
			}
			if a, ok := km.Direct(name); ok {
				return "used directly for " + holderOf(a)
			}
		case keys.CanonKey(name) == km.Prefix():
			return "the prefix"
		default:
			if a, ok := km.Direct(name); ok {
				return holderOf(a)
			}
		}
		return ""
	}
	return km, holder
}

// askKeys finds each of m's keys that something else has and asks A for
// another, or with --yes leaves it without one. It returns the keys setting
// to save, by command id. reg holds the plugins installed already.
//
// What has a key is read from the keymap the app would make with m installed
// and the answers so far saved, so the two can't disagree.
func (c *pluginCmd) askKeys(m *plugin.Manifest, s settings.Settings, reg plugin.Registry) (map[string]string, error) {
	// A new plugin goes last, and an update keeps its place.
	with := plugin.Registry{}
	for _, id := range reg.IDs {
		with.Put(id, reg.Plugins[id])
	}
	with.Put(m.ID, plugin.Installed{Granted: slices.Clone(m.Permissions), Enabled: true})
	read := func(id string) (*plugin.Manifest, error) {
		if id == m.ID {
			return m, nil
		}
		return readInstalledManifest(id)
	}
	answers := map[string]string{}
	keymap := func(answers map[string]string) (keys.Keymap, func(string) string) {
		then := s
		then.Keys = map[string]string{}
		maps.Copy(then.Keys, s.Keys)
		maps.Copy(then.Keys, answers)
		return keyHolders(then, plugin.Build(with, read, plugin.ReservedFor(then)))
	}
	// setKey is the keys A's settings give command. A "bar" key there does
	// nothing.
	setKey := func(command string) keyname.Own {
		k, set := s.Keys[command]
		if !set || keys.BarKey(k) {
			return keyname.Own{}
		}
		own, _ := keyname.ParseOwn(k) // the settings were read, so it's good
		return own
	}
	// has is the keys command has in km, as the keys setting writes them.
	has := func(km keys.Keymap, command string) []string {
		var out []string
		for _, k := range km.PluginKeys(keys.Action(command)) {
			if after, ok := strings.CutPrefix(k, km.Prefix()+" "); ok {
				k = "prefix " + after
			}
			out = append(out, k)
		}
		return out
	}

	type clash struct{ key, command, held string }
	var clashes []clash
	km, holder := keymap(nil)
	for _, k := range m.Keys {
		_, after := strings.CutPrefix(k.Key, "prefix ")
		if own := setKey(k.Command); after && own.HasAfter || !after && own.HasDirect {
			continue // A has already set this command's key
		}
		if a, ok := boundTo(km, k.Key); ok && a == keys.Action(k.Command) {
			continue
		}
		if held := holder(k.Key); held != "" {
			clashes = append(clashes, clash{k.Key, k.Command, held})
		}
	}

	for _, cl := range clashes {
		label := commandLabel(m, cl.command)
		c.say("%s wants %s for %s, which is %s.", m.Name, cl.key, label, cl.held)
		km, holder := keymap(answers)
		if kept := has(km, cl.command); len(kept) > 0 {
			c.say("It keeps %s for that.", kept[0])
			continue
		}
		if c.yes {
			c.say("It has no key for that.")
			continue
		}
		prompt := "Another key for it, or Enter for none: "
		if strings.HasPrefix(cl.key, "prefix ") {
			prompt = "Another key for it, such as prefix T or ctrl+shift+y, or Enter for none: "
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
			own, err := keyname.ParseOwn(answer)
			if err != nil || own.HasDirect && own.HasAfter || own.Direct == "" && own.After == "" {
				c.say("%s isn't a key name the keys setting accepts (ctrl+shift+y, alt+f, prefix T).", answer)
				continue
			}
			if answer = own.Direct; own.HasAfter {
				answer = "prefix " + own.After
			} else if err := plugin.CheckDirectKey(answer); err != nil {
				c.say("%v.", err)
				continue
			}
			next := maps.Clone(answers)
			next[cl.command] = answer
			then, _ := keymap(next)
			got, _ := boundTo(then, answer)
			now, _ := boundTo(km, answer)
			held := holder(answer)
			// The settings may give a command one of InOut's own spare keys,
			// but not one that another plugin's command has.
			if got != keys.Action(cl.command) || km.IsPlugin(now) {
				if held == "" {
					held = "taken"
				}
				c.say("%s is already %s.", answer, held)
				continue
			}
			answers = next
			// An entry with only a key after the prefix no longer says "no
			// direct key", so the plugin's own direct ones are back.
			if back := slices.DeleteFunc(has(then, cl.command), func(k string) bool { return k == answer }); len(back) > 0 {
				c.say("%s works for it again too: your settings had taken it off.", strings.Join(back, " and "))
			}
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
	target, err := claudewire.FollowLinks(paths.Settings())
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
	top, err := claudewire.ParseJSON(data)
	obj, ok := top.(*claudewire.JSONObject)
	if err != nil || !ok {
		return fmt.Errorf("%s isn't a JSON object", paths.Settings())
	}
	// The settings are read with names in any case, the last one counting.
	name := "keys"
	if entries, err := settings.Names(data); err == nil {
		for _, n := range entries {
			if strings.EqualFold(n, "keys") {
				name = n
			}
		}
	}
	keysObj := &claudewire.JSONObject{}
	if v, ok := obj.Get(name); ok {
		if o, isObj := v.(*claudewire.JSONObject); isObj {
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
		keysObj.Set(id, claudewire.RawJSON(answers[id]))
	}
	obj.Set(name, keysObj)

	var compact, out bytes.Buffer
	claudewire.WriteCompact(&compact, obj)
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
	return claudewire.WriteFileAtomically(target, out.Bytes(), mode)
}

// turn turns plugin id on or off. A session's is asked about in InOut's window:
// on starts a program, and off can stop what the user relies on.
func (c *pluginCmd) turn(id string, on bool) int {
	word, what := "off", "It stops, and its commands, keys and panels go until it's on again. Its settings and what it has saved stay."
	if on {
		word, what = "on", "It starts its program, with the permissions it was installed with."
	}
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		return c.fail("%v", err)
	}
	was, listed := reg.Plugins[id]
	builtin := plugin.IsBuiltin(id)
	if !listed && !builtin {
		return c.fail("no plugin %q is installed", id)
	}
	name := title(id)
	if (was.Enabled || !listed) == on {
		c.say("%s is %s already.", name, word)
		return 0
	}
	own, yes, err := agreedUnlessOwn(context.Background(), c.env("INOUT_TAB_ID"), question{Title: "Turn the plugin " + name + " " + word + "?", Body: what, Yes: "turn it " + word}, paths.ConfigDir(), paths.StateDir())
	if err != nil {
		return c.fail("%v", err)
	}
	if !own && !yes {
		c.say("Nothing changed.")
		return 0
	}
	// The answer can take minutes, and it may have been updated meanwhile.
	if reg, err = plugin.LoadRegistry(paths.PluginsFile()); err != nil {
		return c.fail("%v", err)
	}
	now, there := reg.Plugins[id]
	if there != listed || !reflect.DeepEqual(now, was) {
		return c.fail("%s changed while you were being asked, so nothing was done: run it again", name)
	}
	now.Enabled = on
	reg.Put(id, now)
	if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
		return c.fail("%v", err)
	}
	back := "on"
	if on {
		back = "off"
	}
	c.say("%s is %s. inout plugin %s %s undoes it.", name, word, back, id)
	c.changed = true
	return 0
}

func (c *pluginCmd) remove(id string, data bool) int {
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		return c.fail("%v", err)
	}
	if plugin.IsBuiltin(id) {
		return c.fail("%s is built in: turn it off with inout plugin off %s instead", title(id), id)
	}
	if _, ok := reg.Plugins[id]; !ok {
		return c.fail("no plugin %q is installed", id)
	}
	name := title(id)
	kept := "What it has saved is kept."
	if data {
		kept = "What it has saved goes too, and can't be got back."
	}
	own, yes, err := agreedUnlessOwn(context.Background(), c.env("INOUT_TAB_ID"), question{Title: "Remove the plugin " + name + "?", Body: kept, Yes: "remove it"}, paths.ConfigDir(), paths.StateDir())
	if err != nil {
		return c.fail("%v", err)
	}
	if own {
		yes = c.yes || c.confirm("Remove "+name+"? [y/N] ")
	}
	if !yes {
		c.say("Nothing changed.")
		return 0
	}
	// The answer can take minutes, and others may have come or gone meanwhile.
	if reg, err = plugin.LoadRegistry(paths.PluginsFile()); err != nil {
		return c.fail("%v", err)
	}
	if _, ok := reg.Plugins[id]; !ok {
		return c.fail("no plugin %q is installed", id)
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
			c.say("Your shortcuts still name %s. Settings, under Keys, can take it out.", strings.Join(named, ", "))
		}
	}
	c.changed = true
	return 0
}

// pluginState is one plugin in plugin-status's answer.
type pluginState struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
}

// stateText is a plugin-status state as list shows it.
func stateText(st pluginState) string {
	switch st.State {
	case plugin.StateRunning:
		return "running"
	case plugin.StateStarting:
		return "starting"
	case plugin.StateIdle:
		return "not started yet"
	case plugin.StateStopped:
		return "stopped after crashes: " + st.Why
	case plugin.StateRefused:
		return "refused: " + st.Why
	case "disabled":
		return "off"
	}
	return st.State
}

func permissionText(granted []string) string {
	if len(granted) == 0 {
		return "none"
	}
	return strings.Join(granted, ", ")
}

// listedIDs is each registered built-in, by id, then each installed plugin
// in install order. A registry entry for a built-in only turns it off, so it
// isn't listed twice.
func listedIDs(reg plugin.Registry) []string {
	var ids []string
	for _, b := range plugin.Builtins() {
		ids = append(ids, b.ID)
	}
	for _, id := range reg.IDs {
		if !plugin.IsBuiltin(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// list is inout plugin list: one block per plugin, with its state from the
// running server when there is one.
func (c *pluginCmd) list() int {
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		return c.fail("%v", err)
	}
	ids := listedIDs(reg)
	if len(ids) == 0 {
		c.say("No plugins are installed.")
		return 0
	}
	var states []pluginState
	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	serverErr := call(ctx, "plugin-status", c.env("INOUT_TAB_ID"), nil, &states)
	running := serverErr == nil
	byID := map[string]pluginState{}
	for _, st := range states {
		byID[st.ID] = st
	}
	for i, id := range ids {
		in := reg.Plugins[id]
		if i > 0 {
			c.say("")
		}
		builtinWhy := ""
		if b, ok := plugin.FindBuiltin(id); ok {
			c.say("%s", id)
			c.say("  built in")
			m, err := plugin.BuiltinManifest(b)
			if err == nil {
				in.Granted = m.Permissions
			} else {
				builtinWhy = err.Error()
			}
		} else if m, err := readInstalledManifest(id); err != nil {
			c.say("%s", id)
			c.say("  its manifest can't be read: %v", err)
		} else {
			c.say("%s %s", id, m.Version)
			if in.Tag != "" {
				c.say("  from %s at %s", in.Source, in.Tag)
			} else {
				c.say("  from %s", in.Source)
			}
		}
		c.say("  permissions: %s", permissionText(in.Granted))
		if builtinWhy != "" {
			c.say("  state: refused: %s", builtinWhy)
		} else if st, ok := byID[id]; running && ok {
			c.say("  state: %s", stateText(st))
		} else if listed, ok := reg.Plugins[id]; ok && !listed.Enabled {
			c.say("  state: off") // known from plugins.json, server or not
		}
	}
	switch {
	case errors.Is(serverErr, client.ErrNoServer):
		c.say("")
		c.say("No InOut server is running, so no plugin is either.")
	case serverErr != nil:
		return c.fail("couldn't ask the running InOut for each plugin's state: %v", serverErr)
	}
	return 0
}

// anySchema stands in for a plugin's schema files, so a manifest can be
// checked apart from them.
type anySchema struct{}

func (anySchema) Open(string) (fs.File, error)    { return nil, fs.ErrNotExist }
func (anySchema) ReadFile(string) ([]byte, error) { return []byte(`{"type":"object"}`), nil }

// doctor is inout plugin doctor [<id>].
func (c *pluginCmd) doctor(args []string) int {
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		return c.fail("%v", err)
	}
	ids := listedIDs(reg)
	if len(args) == 1 {
		if _, ok := reg.Plugins[args[0]]; !ok && !plugin.IsBuiltin(args[0]) {
			return c.fail("no plugin %q is installed", args[0])
		}
		ids = args
	}
	if len(ids) == 0 {
		c.say("No plugins are installed.")
		return 0
	}
	s, err := settings.Load(paths.Settings())
	if err != nil {
		return c.fail("%v", err)
	}
	res := plugin.ReservedFor(s)
	all := plugin.Build(reg, readInstalledManifest, res)
	lock, err := plugin.LoadLock(paths.PluginsLock())
	if err != nil {
		return c.fail("%v", err)
	}
	code := 0
	for i, id := range ids {
		if i > 0 {
			c.say("")
		}
		c.say("%s", id)
		before := plugin.Registry{}
		for _, other := range reg.IDs {
			if other == id {
				break
			}
			before.Put(other, reg.Plugins[other])
		}
		d := doctorRun{c: c, id: id, in: reg.Plugins[id], res: res, s: s, all: all,
			before: plugin.Build(before, readInstalledManifest, res), locked: lock[id]}
		if !d.run() {
			code = 1
		}
	}
	return code
}

// doctorRun is the checks of one plugin.
type doctorRun struct {
	c      *pluginCmd
	id     string
	in     plugin.Installed
	res    plugin.Reserved
	s      settings.Settings
	all    plugin.Catalogue // every plugin, as the app builds it
	before plugin.Catalogue // the plugins installed before this one
	locked plugin.Locked
	failed bool
}

// result prints one check's line: ok, or FAIL and why.
func (d *doctorRun) result(name string, why string) {
	if why == "" {
		d.c.say("  %s: ok", name)
		return
	}
	d.failed = true
	d.c.say("  %s: FAIL %s", name, why)
}

// run does every check and says whether they all passed.
func (d *doctorRun) run() bool {
	if plugin.IsBuiltin(d.id) {
		d.c.say("  built in: InOut checks it itself")
		return true
	}
	dir := paths.PluginDir(d.id)
	m, schemaErr := d.read(dir)
	if m == nil {
		d.git(dir)
		return false
	}
	switch {
	case m.API < plugin.APICompatible || m.API > plugin.APILevel:
		d.result("API level", fmt.Sprintf("it needs plugin API %d; this InOut speaks %d to %d", m.API, plugin.APICompatible, plugin.APILevel))
	default:
		d.result("API level", "")
	}
	var ungranted []string
	for _, perm := range m.Permissions {
		if !slices.Contains(d.in.Granted, perm) {
			ungranted = append(ungranted, perm)
		}
	}
	if len(ungranted) > 0 {
		d.result("permissions", fmt.Sprintf("it declares %s, which weren't granted: run inout plugin install again", strings.Join(ungranted, ", ")))
	} else {
		d.result("permissions", "")
	}
	d.clashes(m)
	d.result("input schemas", schemaErr)
	d.git(dir)
	d.start(m)
	return !d.failed
}

// read is the manifest in dir, printing its line. The manifest is nil when
// it fails. A failure that is only in an input schema file is returned as
// schemaErr, the manifest being sound.
func (d *doctorRun) read(dir string) (m *plugin.Manifest, schemaErr string) {
	m, err := plugin.Read(dir)
	if err != nil {
		data, readErr := os.ReadFile(filepath.Join(dir, plugin.ManifestFile))
		if readErr == nil {
			if sound, parseErr := plugin.ParseFS(data, dir, anySchema{}); parseErr == nil {
				d.result("manifest", "")
				return sound, err.Error()
			}
		}
		d.result("manifest", err.Error())
		return nil, ""
	}
	if m.ID != d.id {
		d.result("manifest", fmt.Sprintf("its manifest says id %s, but it is installed as %s", m.ID, d.id))
		return nil, ""
	}
	d.result("manifest", "")
	return m, ""
}

// clashes fails on a command or tool another plugin or InOut has. A key it
// loses is no failure (install asked for another, or left it without):
// each is noted under the ok, with who has it and what the command uses.
// Which keys it lost comes from the keymap the window builds (every plugin
// in install order, with the keys setting), so the lines say what happens
// when the key is pressed.
func (d *doctorRun) clashes(m *plugin.Manifest) {
	var fatal []string
	for _, pr := range plugin.Check(m, d.in, d.before, d.res) {
		if !pr.Refuses && pr.Kind != "key" {
			fatal = append(fatal, pr.Message)
		}
	}
	if len(fatal) > 0 {
		d.result("clashes", strings.Join(fatal, "; "))
		return
	}
	d.result("clashes", "")
	km, holder := keyHolders(d.s, d.all)
	for _, k := range m.Keys {
		_, after := strings.CutPrefix(k.Key, "prefix ")
		a, ok := boundTo(km, k.Key)
		if ok && a == keys.Action(k.Command) || holder(k.Key) == "" {
			continue // its own, or free (the settings moved the command off it)
		}
		if _, moved := d.s.Keys[k.Command]; moved && !after && ok && d.later(m.ID, a) {
			continue // a later plugin has it only because the settings moved this command off it
		}
		uses := "has no key"
		if now := km.PluginKeys(keys.Action(k.Command)); len(now) > 0 {
			uses = "uses " + strings.Join(now, " and ")
		}
		d.c.say("    %s is %s, so %s %s", k.Key, d.holderOf(km, holder, k.Key), commandLabel(m, k.Command), uses)
	}
}

// boundTo is what key, as a manifest writes it ("ctrl+shift+y", "prefix T"),
// does in km, if anything.
func boundTo(km keys.Keymap, key string) (keys.Action, bool) {
	if k, after := strings.CutPrefix(key, "prefix "); after {
		return km.AfterPrefix(k)
	}
	return km.Direct(key)
}

// later reports whether a is a command of a plugin after id in install order.
func (d *doctorRun) later(id string, a keys.Action) bool {
	p, _, ok := d.all.Command(string(a))
	if !ok {
		return false
	}
	mine := slices.IndexFunc(d.all.Plugins, func(q plugin.Plugin) bool { return q.Manifest.ID == id })
	theirs := slices.IndexFunc(d.all.Plugins, func(q plugin.Plugin) bool { return q.Manifest.ID == p.Manifest.ID })
	return mine >= 0 && theirs > mine
}

// holderOf says what has key: "InOut's Go to what needs you", or "Aaa's Show
// panel" for a plugin's command.
func (d *doctorRun) holderOf(km keys.Keymap, holder func(string) string, key string) string {
	if a, ok := boundTo(km, key); ok {
		if !km.IsPlugin(a) {
			return "InOut's " + a.Label()
		}
		if p, cmd, found := d.all.Command(string(a)); found {
			return owns(p.Manifest.Name) + " " + commandLabel(p.Manifest, cmd.ID)
		}
	}
	if h := holder(key); h != "" {
		return h
	}
	return "taken"
}

// git compares a git install's folder with the commit plugins.lock records.
func (d *doctorRun) git(dir string) {
	switch {
	case d.locked.Commit != "":
		head, err := runGit(dir, "rev-parse", "HEAD")
		switch {
		case err != nil:
			d.result("git commit", fmt.Sprintf("couldn't read the folder's commit: %v", err))
		case head != d.locked.Commit:
			d.result("git commit", fmt.Sprintf("the folder is at %s, but plugins.lock has %s", head, d.locked.Commit))
		default:
			d.result("git commit", "")
		}
	case d.in.Tag != "":
		d.result("git commit", "plugins.lock has no entry for it")
	default:
		d.c.say("  git commit: ok (installed from a folder, so there is none to compare)")
	}
}

// start runs the plugin through plugin.Start on its own, with an empty data
// folder and log in a temporary one, and stops it again.
func (d *doctorRun) start(m *plugin.Manifest) {
	tmp, err := os.MkdirTemp("", "inout-doctor-")
	if err != nil {
		d.result("starts", err.Error())
		return
	}
	defer os.RemoveAll(tmp)
	proc, _, err := plugin.Start(plugin.Launch{
		Manifest: m,
		DataDir:  filepath.Join(tmp, "data"),
		LogPath:  filepath.Join(tmp, "plugin.log"),
		Init:     plugin.InitParams{Granted: d.in.Granted},
	})
	if err != nil {
		d.result("starts", strings.ReplaceAll(err.Error(), "\n", " / "))
		return
	}
	proc.Stop()
	d.result("starts", "")
}

// Builtin is inout builtin <id> [<program> [args]]: it runs that built-in
// plugin's program on stdin and stdout, and returns its exit code. With no
// program it runs the plugin's main process, which is how the plugin host
// starts every built-in; with one it runs that one of the built-in's
// programs, such as a space's.
func Builtin(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "inout builtin: want the built-in plugin's id, and optionally one of its programs")
		return 1
	}
	b, ok := plugin.FindBuiltin(args[0])
	if !ok || b.Main == nil {
		fmt.Fprintf(stderr, "inout builtin: no built-in plugin called %s\n", args[0])
		return 1
	}
	if len(args) == 1 {
		return b.Main(stdin, stdout, stderr)
	}
	run, ok := b.Programs[args[1]]
	if !ok {
		fmt.Fprintf(stderr, "inout builtin: %s has no program called %s\n", args[0], args[1])
		return 1
	}
	return run(args[2:], stdin, stdout, stderr)
}
