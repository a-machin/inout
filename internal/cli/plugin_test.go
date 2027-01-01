package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/testprocs"
)

var allPermissions = `["tabs.read", "tabs.read-screen", "tabs.write", "tabs.input", "tabs.decorate", "claude.events", "claude.tools", "ui.notify", "ui.popup"]`

// pluginEnv points InOut's config and state at temp folders, and away from
// any live server and tab, for one test.
func pluginEnv(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("INOUT_CONFIG_DIR", filepath.Join(root, "config"))
	t.Setenv("INOUT_STATE_DIR", filepath.Join(root, "state"))
	t.Setenv("INOUT_SOCKET", "")
	t.Setenv("INOUT_TAB_ID", "")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	if err := os.MkdirAll(paths.ConfigDir(), 0o755); err != nil {
		t.Fatal(err)
	}
}

// runPlugin is inout plugin with args, answering its questions from stdin.
// Whether to install it is asked there too, as with no InOut open, but for
// --yes, which has no question there: then a window says yes.
func runPlugin(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	was, wasTerminal, wasInATab := call, stdinIsTerminal, inATab
	defer func() { call, stdinIsTerminal, inATab = was, wasTerminal, wasInATab }()
	stdinIsTerminal = func() bool { return true }
	inATab = func(string) bool { return false }
	call = func(ctx context.Context, op, caller string, args_, out any) error {
		if op != "ask" {
			return was(ctx, op, caller, args_, out)
		}
		if slices.Contains(args, "--yes") {
			return json.Unmarshal([]byte(`"yes"`), out)
		}
		return client.ErrNoServer
	}
	return runPluginAsIs(t, stdin, args...)
}

// runPluginAsIs is runPlugin with nobody to ask but what the test has.
func runPluginAsIs(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = Plugin(args, strings.NewReader(stdin), &out, &errOut, os.Getenv)
	return code, out.String(), errOut.String()
}

// pluginFiles is a plugin's files. extra is appended to the manifest.
type pluginFiles struct {
	id, perms, extra, build, run string
}

func (p pluginFiles) files() map[string]string {
	if p.perms == "" {
		p.perms = allPermissions
	}
	if p.build == "" {
		p.build = `["sh", "-c", "mkdir -p bin && cp run.sh bin/run"]`
	}
	if p.run == "" {
		p.run = `["bin/run"]`
	}
	name := strings.ToUpper(p.id[:1]) + p.id[1:]
	return map[string]string{
		plugin.ManifestFile: fmt.Sprintf(`schema = 1
id = %q
name = %q
version = "0.1.0"
description = "A test plugin"
api = 1
permissions = %s

[run]
command = %s

[build]
command = %s
%s`, p.id, name, p.perms, p.run, p.build, p.extra),
		"run.sh": "#!/bin/sh\nexit 0\n",
	}
}

func writeFolder(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func (p pluginFiles) folder(t *testing.T) string {
	t.Helper()
	return writeFolder(t, t.TempDir(), p.files())
}

func installed(t *testing.T) plugin.Registry {
	t.Helper()
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func lockFile(t *testing.T) map[string]plugin.Locked {
	t.Helper()
	l, err := plugin.LoadLock(paths.PluginsLock())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestInstallFolder(t *testing.T) {
	t.Run("yes installs", func(t *testing.T) {
		pluginEnv(t)
		dir := pluginFiles{id: "tally"}.folder(t)
		code, out, errOut := runPlugin(t, "y\n", "install", dir)
		if code != 0 {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
		}
		for _, want := range []string{
			"Tally 0.1.0 (tally), from " + dir,
			"It asks to:",
			"  tabs.read        see tab records, hear tab and window events, and Claude state changes",
			"tabs.read-screen", "tabs.write", "tabs.input", "tabs.decorate", "claude.events", "claude.tools", "ui.notify", "ui.popup",
			"Its build runs: sh -c mkdir -p bin && cp run.sh bin/run",
			"These permissions limit what it does through InOut, not what it can do on this computer.",
			"Install it? [y/N] ",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("stdout lacks %q:\n%s", want, out)
			}
		}
		link, err := os.Readlink(paths.PluginDir("tally"))
		if err != nil || link != dir {
			t.Errorf("link = %q (%v), want %q", link, err, dir)
		}
		if !exists(filepath.Join(dir, "bin", "run")) {
			t.Error("the build didn't run in the plugin's folder")
		}
		in := installed(t).Plugins["tally"]
		if in.Source != dir || in.Tag != "" || !in.Enabled || len(in.Granted) != 9 || in.Granted[0] != "tabs.read" {
			t.Errorf("registry entry %+v", in)
		}
	})
	t.Run("no changes nothing", func(t *testing.T) {
		pluginEnv(t)
		dir := pluginFiles{id: "tally"}.folder(t)
		code, _, _ := runPlugin(t, "n\n", "install", dir)
		if code != 0 {
			t.Errorf("exit %d", code)
		}
		if exists(paths.PluginDir("tally")) || exists(paths.PluginsFile()) || exists(filepath.Join(dir, "bin")) {
			t.Error("a declined install changed something")
		}
	})
	t.Run("no answer is no", func(t *testing.T) {
		pluginEnv(t)
		dir := pluginFiles{id: "tally"}.folder(t)
		runPlugin(t, "", "install", dir)
		if exists(paths.PluginDir("tally")) {
			t.Error("an unanswered question installed it")
		}
	})
	t.Run("yes flag asks nothing", func(t *testing.T) {
		pluginEnv(t)
		dir := pluginFiles{id: "tally"}.folder(t)
		code, out, errOut := runPlugin(t, "", "install", dir, "--yes")
		if code != 0 {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
		if strings.Contains(out, "Install it?") {
			t.Errorf("--yes asked:\n%s", out)
		}
		if !strings.Contains(out, "It asks to:") || !strings.Contains(out, "ui.popup") {
			t.Errorf("--yes didn't print the list:\n%s", out)
		}
		if _, ok := installed(t).Plugins["tally"]; !ok {
			t.Error("not installed")
		}
	})
}

func TestInstallListsTheKeys(t *testing.T) {
	pluginEnv(t)
	dir := pluginFiles{id: "tally", perms: `["tabs.read"]`, extra: `
[[commands]]
id = "tally.show"
title = "Tally: Show panel"

[[commands]]
id = "tally.reset"
title = "Tally: Reset this tab"

[[keys]]
key = "ctrl+shift+y"
command = "tally.show"

[[keys]]
key = "prefix T"
command = "tally.reset"
`}.folder(t)
	code, out, errOut := runPlugin(t, "n\n", "install", dir)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	want := "Keys: ctrl+shift+y for Show panel, prefix T for Reset this tab"
	if i, j := strings.Index(out, want), strings.Index(out, "Install it?"); i < 0 || i > j {
		t.Errorf("stdout lacks %q before the question:\n%s", want, out)
	}

	// A plugin with no keys says nothing about them.
	pluginEnv(t)
	_, out, _ = runPlugin(t, "n\n", "install", pluginFiles{id: "plain"}.folder(t))
	if strings.Contains(out, "Keys:") {
		t.Errorf("a plugin with no keys listed some:\n%s", out)
	}
}

func TestInstallRefuses(t *testing.T) {
	t.Run("manifest error", func(t *testing.T) {
		pluginEnv(t)
		dir := writeFolder(t, t.TempDir(), map[string]string{plugin.ManifestFile: "schema = 1\nid = \"Bad Id\"\n"})
		code, out, errOut := runPlugin(t, "y\n", "install", dir)
		if code != 1 || !strings.Contains(errOut, "id \"Bad Id\"") {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
		}
		if exists(paths.PluginsFile()) {
			t.Error("recorded something")
		}
	})
	t.Run("a folder with no manifest", func(t *testing.T) {
		pluginEnv(t)
		code, _, errOut := runPlugin(t, "y\n", "install", t.TempDir())
		if code != 1 || !strings.Contains(errOut, plugin.ManifestFile) {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
	})
}

const keyPlugin = `
[[commands]]
id = "%[1]s.show"
title = "%[2]s: Show panel"

[[keys]]
key = "%[3]s"
command = "%[1]s.show"
`

func keyFiles(id, name, key string) pluginFiles {
	return pluginFiles{id: id, perms: `["tabs.read"]`, extra: fmt.Sprintf(keyPlugin, id, name, key)}
}

func readSettings(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	data, err := os.ReadFile(paths.Settings())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("settings.json: %v\n%s", err, data)
	}
	return m
}

func settingsKeys(t *testing.T) map[string]string {
	t.Helper()
	var k map[string]string
	if err := json.Unmarshal(readSettings(t)["keys"], &k); err != nil {
		t.Fatal(err)
	}
	return k
}

const startingSettings = `{
  "prefix": "ctrl+a",
  "keys": {"new-tab": "ctrl+n"},
  "vim": false,
  "plugins": {"tally": {"x": 1}}
}
`

func TestInstallAsksForAnotherKey(t *testing.T) {
	taken := "ctrl+shift+g"
	holder := keys.GoToNeedsYou.Label()
	wants := fmt.Sprintf("Tally wants %s for Show panel, which is %s.", taken, holder)
	ask := "Another key for it, or Enter for none: "

	setup := func(t *testing.T) string {
		pluginEnv(t)
		if err := os.WriteFile(paths.Settings(), []byte(startingSettings), 0o600); err != nil {
			t.Fatal(err)
		}
		return keyFiles("tally", "Tally", taken).folder(t)
	}
	untouched := func(t *testing.T) {
		t.Helper()
		got := readSettings(t)
		if string(got["prefix"]) != `"ctrl+a"` || string(got["vim"]) != "false" || !strings.Contains(string(got["plugins"]), `"x": 1`) {
			t.Errorf("settings lost something: %v", got)
		}
		if k := settingsKeys(t); k["new-tab"] != "ctrl+n" {
			t.Errorf("the keys already there changed: %v", k)
		}
	}

	t.Run("a new key is saved", func(t *testing.T) {
		dir := setup(t)
		code, out, errOut := runPlugin(t, "y\nctrl+shift+y\n", "install", dir)
		if code != 0 {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
		}
		if !strings.Contains(out, wants) || !strings.Contains(out, ask) {
			t.Errorf("stdout lacks the question:\n%s", out)
		}
		if got := settingsKeys(t)["tally.show"]; got != "ctrl+shift+y" {
			t.Errorf("keys[tally.show] = %q", got)
		}
		untouched(t)
		if _, ok := installed(t).Plugins["tally"]; !ok {
			t.Error("not installed")
		}
		// The window builds its keymap from the plugins message and the
		// settings. The answer has to end up bound to the command.
		km := appKeymap(t)
		if a, ok := km.Direct("ctrl+shift+y"); !ok || a != "tally.show" {
			t.Errorf("the answer is bound to %q (%v), want tally.show", a, ok)
		}
		if a, _ := km.Direct(taken); a == "tally.show" {
			t.Error("the taken key went to the plugin as well")
		}
	})
	t.Run("a new key is saved as a key press is named", func(t *testing.T) {
		dir := setup(t)
		if code, _, errOut := runPlugin(t, "y\nshift+cmd+y\n", "install", dir); code != 0 {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
		if got := settingsKeys(t)["tally.show"]; got != "shift+super+y" {
			t.Errorf("keys[tally.show] = %q", got)
		}
	})
	t.Run("Enter writes nothing", func(t *testing.T) {
		dir := setup(t)
		code, _, errOut := runPlugin(t, "y\n\n", "install", dir)
		if code != 0 {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
		if got, err := os.ReadFile(paths.Settings()); err != nil || string(got) != startingSettings {
			t.Errorf("Enter changed the settings: %q (%v)", got, err)
		}
		if _, ok := installed(t).Plugins["tally"]; !ok {
			t.Error("not installed")
		}
	})
	t.Run("yes leaves it with none and says so", func(t *testing.T) {
		dir := setup(t)
		code, out, errOut := runPlugin(t, "", "install", dir, "--yes")
		if code != 0 {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
		if !strings.Contains(out, wants) || strings.Contains(out, ask) {
			t.Errorf("stdout:\n%s", out)
		}
		if got, err := os.ReadFile(paths.Settings()); err != nil || string(got) != startingSettings {
			t.Errorf("--yes changed the settings: %q (%v)", got, err)
		}
		if _, ok := installed(t).Plugins["tally"]; !ok {
			t.Error("not installed")
		}
	})
	t.Run("a key that is taken too asks again", func(t *testing.T) {
		dir := setup(t)
		// ctrl+x is InOut's copy mode, ctrl+n the new tab key from the settings; "not a key" isn't a key name.
		code, out, errOut := runPlugin(t, "y\nctrl+x\nnot a key\nctrl+n\nctrl+shift+y\n", "install", dir)
		if code != 0 {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
		if n := strings.Count(out, ask); n != 4 {
			t.Errorf("asked %d times, want 4:\n%s", n, out)
		}
		for _, want := range []string{"ctrl+x is already", "isn't a key name", "ctrl+n is already"} {
			if !strings.Contains(out, want) {
				t.Errorf("stdout lacks %q:\n%s", want, out)
			}
		}
		if got := settingsKeys(t)["tally.show"]; got != "ctrl+shift+y" {
			t.Errorf("keys[tally.show] = %q", got)
		}
	})
	t.Run("ordinary typing isn't taken as an answer", func(t *testing.T) {
		dir := setup(t)
		code, out, errOut := runPlugin(t, "y\na\nshift+tab\nctrl+shift+y\n", "install", dir)
		if code != 0 {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
		if n := strings.Count(out, ask); n != 3 {
			t.Errorf("asked %d times, want 3:\n%s", n, out)
		}
		for _, want := range []string{`key "a" is ordinary typing`, `key "shift+tab" is ordinary typing`} {
			if !strings.Contains(out, want) {
				t.Errorf("stdout lacks %q:\n%s", want, out)
			}
		}
		if got := settingsKeys(t)["tally.show"]; got != "ctrl+shift+y" {
			t.Errorf("keys[tally.show] = %q", got)
		}
	})
	t.Run("a key an earlier plugin holds", func(t *testing.T) {
		pluginEnv(t)
		if code, out, errOut := runPlugin(t, "", "install", keyFiles("tally", "Tally", "ctrl+shift+y").folder(t), "--yes"); code != 0 {
			t.Fatalf("first: exit %d %s %s", code, out, errOut)
		}
		code, out, _ := runPlugin(t, "y\nctrl+shift+u\n", "install", keyFiles("other", "Other", "ctrl+shift+y").folder(t))
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		if want := "Other wants ctrl+shift+y for Show panel, which is Tally's Show panel."; !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
		if got := settingsKeys(t)["other.show"]; got != "ctrl+shift+u" {
			t.Errorf("keys[other.show] = %q", got)
		}
	})
	t.Run("a free key asks nothing", func(t *testing.T) {
		pluginEnv(t)
		code, out, _ := runPlugin(t, "y\n", "install", keyFiles("tally", "Tally", "ctrl+shift+y").folder(t))
		if code != 0 || strings.Contains(out, ask) {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		if exists(paths.Settings()) {
			t.Error("wrote settings nobody needed")
		}
	})
	t.Run("a settings file through a link", func(t *testing.T) {
		dir := setup(t)
		real := filepath.Join(t.TempDir(), "dotfiles-settings.json")
		if err := os.Rename(paths.Settings(), real); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, paths.Settings()); err != nil {
			t.Fatal(err)
		}
		if code, _, errOut := runPlugin(t, "y\nctrl+shift+y\n", "install", dir); code != 0 {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
		if _, err := os.Readlink(paths.Settings()); err != nil {
			t.Errorf("the link was replaced: %v", err)
		}
		if got, _ := os.ReadFile(real); !strings.Contains(string(got), "ctrl+shift+y") {
			t.Errorf("the linked file wasn't written:\n%s", got)
		}
	})
	t.Run("a broken settings file stops it", func(t *testing.T) {
		dir := setup(t)
		if err := os.WriteFile(paths.Settings(), []byte("{nope"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, _, errOut := runPlugin(t, "y\n", "install", dir)
		if code != 1 || !strings.Contains(errOut, "settings") {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
		if exists(paths.PluginDir("tally")) {
			t.Error("installed anyway")
		}
	})
}

// appKeymap is the keymap the window builds after the server's plugins
// message: the accepted plugins' commands and keys in install order, over
// A's settings.
func appKeymap(t *testing.T) keys.Keymap {
	t.Helper()
	s, err := settings.Load(paths.Settings())
	if err != nil {
		t.Fatal(err)
	}
	cat := plugin.Build(installed(t), func(id string) (*plugin.Manifest, error) { return plugin.Read(paths.PluginDir(id)) }, plugin.ReservedFor(s))
	pk := []keys.PluginKey{}
	var commands []keys.PluginCommand
	for _, p := range cat.Plugins {
		label := func(id string) string {
			for _, c := range p.Manifest.Commands {
				if c.ID == id {
					return strings.TrimPrefix(c.Title, p.Manifest.Name+": ")
				}
			}
			return id
		}
		for _, k := range p.Keys {
			pk = append(pk, keys.PluginKey{Key: k.Key, Command: k.Command, Label: label(k.Command)})
		}
		for _, c := range p.Commands {
			commands = append(commands, keys.PluginCommand{ID: c.ID, Label: label(c.ID), Plugin: p.Manifest.ID})
		}
	}
	return keys.Resolve(s).WithPlugins(pk, commands...)
}

func TestKeyClashKeepsAFreeKey(t *testing.T) {
	pluginEnv(t)
	two := pluginFiles{id: "tally", perms: `["tabs.read"]`, extra: `
[[commands]]
id = "tally.show"
title = "Tally: Show panel"

[[keys]]
key = "ctrl+shift+g"
command = "tally.show"

[[keys]]
key = "ctrl+shift+y"
command = "tally.show"
`}
	code, out, errOut := runPlugin(t, "y\n", "install", two.folder(t))
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if strings.Contains(out, "Another key for it") || !strings.Contains(out, "It keeps ctrl+shift+y for that.") {
		t.Errorf("stdout:\n%s", out)
	}
	if exists(paths.Settings()) {
		t.Error("wrote settings nobody needed")
	}
	if a, _ := appKeymap(t).Direct("ctrl+shift+y"); a != "tally.show" {
		t.Errorf("the free key is bound to %q", a)
	}
}

// A settings key A gave an earlier plugin's keyless command is held at run
// time, so install has to see it as taken.
func TestKeyClashWithASettingsKeyOfAKeylessCommand(t *testing.T) {
	pluginEnv(t)
	if err := os.WriteFile(paths.Settings(), []byte(`{"keys": {"tally.show": "ctrl+shift+y"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Tally's own key is InOut's, so its command has none until the settings give it one.
	if code, out, errOut := runPlugin(t, "", "install", keyFiles("tally", "Tally", "ctrl+shift+g").folder(t), "--yes"); code != 0 {
		t.Fatalf("tally: %d %s %s", code, out, errOut)
	}
	code, out, _ := runPlugin(t, "y\nctrl+shift+u\n", "install", keyFiles("other", "Other", "ctrl+shift+y").folder(t))
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if want := "Other wants ctrl+shift+y for Show panel, which is Tally's Show panel."; !strings.Contains(out, want) {
		t.Errorf("stdout lacks %q:\n%s", want, out)
	}
	km := appKeymap(t)
	if a, _ := km.Direct("ctrl+shift+y"); a != "tally.show" {
		t.Errorf("ctrl+shift+y is %q", a)
	}
	if a, _ := km.Direct("ctrl+shift+u"); a != "other.show" {
		t.Errorf("ctrl+shift+u is %q", a)
	}
}

// With the settings giving a command no key, its manifest keys are never
// bound, so install can't say it keeps one.
func TestKeyClashDoesNotKeepAKeyTheSettingsRemoved(t *testing.T) {
	pluginEnv(t)
	if err := os.WriteFile(paths.Settings(), []byte(`{"keys": {"tally.show": ""}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	two := pluginFiles{id: "tally", perms: `["tabs.read"]`, extra: `
[[commands]]
id = "tally.show"
title = "Tally: Show panel"

[[keys]]
key = "prefix t"
command = "tally.show"

[[keys]]
key = "ctrl+shift+y"
command = "tally.show"
`}
	code, out, _ := runPlugin(t, "y\n\n", "install", two.folder(t))
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if strings.Contains(out, "It keeps") || !strings.Contains(out, "Another key for it") {
		t.Errorf("stdout:\n%s", out)
	}
}

func TestKeyClashAfterThePrefix(t *testing.T) {
	pluginEnv(t)
	// "prefix t" is InOut's new tab.
	dir := keyFiles("tally", "Tally", "prefix t").folder(t)
	code, out, _ := runPlugin(t, "y\nnonsense\n\n", "install", dir)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	// Both lines that name keys to give name ones that are free, with InOut's
	// own plugins on too.
	question := regexp.MustCompile(`such as (prefix \S+) or (\S+),`).FindStringSubmatch(out)
	refusal := regexp.MustCompile(`accepts \((\S+), (\S+), (prefix \S+)\)`).FindStringSubmatch(out)
	if question == nil || refusal == nil {
		t.Fatalf("it doesn't say what can be given:\n%s", out)
	}
	km := builtinKeymap(t)
	for _, key := range slices.Concat(question[1:], refusal[1:]) {
		after, prefixed := strings.CutPrefix(key, "prefix ")
		a, taken := km.Direct(key)
		if prefixed {
			a, taken = km.AfterPrefix(after)
		}
		if taken {
			t.Errorf("it suggests %s, which is taken by %s: put a free key in its place", key, a)
		}
	}
	if exists(paths.Settings()) {
		t.Error("Enter wrote settings")
	}
}

// builtinKeymap is InOut's own keys with its built-in plugins', as they come.
func builtinKeymap(t *testing.T) keys.Keymap {
	t.Helper()
	var pk []keys.PluginKey
	var commands []keys.PluginCommand
	// Read from their folders, as they're only registered in the whole program.
	manifests, err := filepath.Glob("../builtin/*/inout-plugin.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range manifests {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		m, err := plugin.BuiltinManifest(plugin.Builtin{ID: filepath.Base(filepath.Dir(path)), Manifest: b, Files: os.DirFS(filepath.Dir(path))})
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range m.Keys {
			pk = append(pk, keys.PluginKey{Key: k.Key, Command: k.Command})
		}
		for _, c := range m.Commands {
			commands = append(commands, keys.PluginCommand{ID: c.ID, Plugin: m.ID})
		}
	}
	s, err := settings.Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	km := keys.Resolve(s).WithPlugins(pk, commands...)
	if _, ok := km.AfterPrefix("D"); !ok {
		t.Fatal("the keymap has none of the built-in plugins' keys")
	}
	return km
}

// A key after the prefix can be given instead, unless something has it.
func TestKeyClashAnsweredWithAPrefixKey(t *testing.T) {
	pluginEnv(t)
	dir := keyFiles("tally", "Tally", "prefix t").folder(t)
	code, out, _ := runPlugin(t, "y\nprefix f\nprefix esc\nprefix none\nnone\nctrl+n prefix none\nprefix T\n", "install", dir)
	if code != 0 || strings.Count(out, "is already") != 2 || strings.Count(out, "isn't a key name") != 3 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if a, _ := appKeymap(t).AfterPrefix("T"); a != "tally.show" {
		t.Errorf("prefix T is %q", a)
	}
}

// Nor one that another command of the same plugin has.
func TestKeyClashAnsweredWithItsOwnOtherKey(t *testing.T) {
	pluginEnv(t)
	files := keyFiles("tally", "Tally", "prefix t")
	files.extra += `
[[commands]]
id = "tally.hide"
title = "Tally: hide"

[[keys]]
key = "prefix T"
command = "tally.hide"
`
	code, out, _ := runPlugin(t, "y\nprefix T\n\n", "install", files.folder(t))
	if code != 0 || !strings.Contains(out, "prefix T is already Tally's hide") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

func TestUpdateOnlyClashesWithEarlierPlugins(t *testing.T) {
	pluginEnv(t)
	tallyDir := keyFiles("tally", "Tally", "ctrl+shift+y").folder(t)
	if code, out, errOut := runPlugin(t, "", "install", tallyDir, "--yes"); code != 0 {
		t.Fatalf("tally: %d %s %s", code, out, errOut)
	}
	// Decisions comes second, so Tally holds ctrl+shift+y and Decisions has none.
	if code, out, _ := runPlugin(t, "y\n\n", "install", keyFiles("decisions", "Decisions", "ctrl+shift+y").folder(t)); code != 0 {
		t.Fatalf("decisions: %d %s", code, out)
	}
	code, out, errOut := runPlugin(t, "", "install", tallyDir)
	if code != 0 || strings.Contains(out, "wants") || strings.Contains(out, "Another key") {
		t.Fatalf("updating Tally: exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
	if a, _ := appKeymap(t).Direct("ctrl+shift+y"); a != "tally.show" {
		t.Errorf("ctrl+shift+y is %q after the update, want tally.show", a)
	}
}

func TestInstallBuildFails(t *testing.T) {
	pluginEnv(t)
	dir := pluginFiles{id: "tally", build: `["sh", "-c", "echo oops-from-the-build; exit 3"]`}.folder(t)
	code, out, errOut := runPlugin(t, "y\n", "install", dir)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out, "oops-from-the-build") {
		t.Errorf("the build's output wasn't printed:\nstdout %q\nstderr %q", out, errOut)
	}
	if exists(paths.PluginDir("tally")) || exists(paths.PluginsFile()) || exists(paths.PluginsLock()) {
		t.Error("a failed build left something behind")
	}
}

func TestInstallBuildFailureKeepsTheOldOne(t *testing.T) {
	pluginEnv(t)
	old := pluginFiles{id: "tally"}.folder(t)
	if code, _, errOut := runPlugin(t, "", "install", old, "--yes"); code != 0 {
		t.Fatal(errOut)
	}
	broken := pluginFiles{id: "tally", build: `["sh", "-c", "exit 1"]`}.folder(t)
	if code, _, _ := runPlugin(t, "y\n", "install", broken); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if link, _ := os.Readlink(paths.PluginDir("tally")); link != old {
		t.Errorf("link = %q, want the old %q", link, old)
	}
	if installed(t).Plugins["tally"].Source != old {
		t.Error("registry moved")
	}
}

// gitRepo is a plugin's repo: a work tree, and a bare copy of it to install from.
type gitRepo struct {
	work, bare string
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func newRepo(t *testing.T, p pluginFiles) gitRepo {
	t.Helper()
	root := t.TempDir()
	r := gitRepo{work: filepath.Join(root, "work"), bare: filepath.Join(root, "repo.git")}
	writeFolder(t, r.work, p.files())
	git(t, r.work, "init", "-q", "-b", "main")
	git(t, r.work, "add", ".")
	git(t, r.work, "commit", "-q", "-m", "first")
	git(t, r.work, "tag", "v0.1.0")
	git(t, root, "init", "-q", "--bare", "repo.git")
	git(t, r.work, "push", "-q", r.bare, "main", "v0.1.0")
	return r
}

func (r gitRepo) url() string { return "file://" + r.bare }

func (r gitRepo) commit(t *testing.T, msg string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.work, "CHANGES"), []byte(msg), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, r.work, "add", ".")
	git(t, r.work, "commit", "-q", "-m", msg)
	return git(t, r.work, "rev-parse", "HEAD")
}

func TestInstallGit(t *testing.T) {
	t.Run("clones at the tag", func(t *testing.T) {
		pluginEnv(t)
		repo := newRepo(t, pluginFiles{id: "tally"})
		commit := git(t, repo.work, "rev-parse", "HEAD")
		code, out, errOut := runPlugin(t, "y\n", "install", repo.url()+"@v0.1.0")
		if code != 0 {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
		}
		if !strings.Contains(out, "Tally 0.1.0 (tally), from "+repo.url()+"@v0.1.0") {
			t.Errorf("stdout:\n%s", out)
		}
		dir := paths.PluginDir("tally")
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			t.Fatalf("%s should be a folder, not a link: %v", dir, err)
		}
		if !exists(filepath.Join(dir, "bin", "run")) {
			t.Error("not built")
		}
		if got := git(t, dir, "rev-parse", "HEAD"); got != commit {
			t.Errorf("at %s, want %s", got, commit)
		}
		want := plugin.Locked{URL: repo.url(), Tag: "v0.1.0", Commit: commit}
		if got := lockFile(t)["tally"]; got != want {
			t.Errorf("lock %+v, want %+v", got, want)
		}
		in := installed(t).Plugins["tally"]
		if in.Source != repo.url() || in.Tag != "v0.1.0" || !in.Enabled {
			t.Errorf("registry %+v", in)
		}
		entries, _ := os.ReadDir(paths.Plugins())
		if len(entries) != 1 {
			t.Errorf("plugins/ holds %d entries, want just tally", len(entries))
		}
	})
	t.Run("a failing build leaves no folder", func(t *testing.T) {
		pluginEnv(t)
		repo := newRepo(t, pluginFiles{id: "tally", build: `["sh", "-c", "echo broke; exit 1"]`})
		code, out, _ := runPlugin(t, "", "install", repo.url()+"@v0.1.0", "--yes")
		if code != 1 || !strings.Contains(out, "broke") {
			t.Fatalf("exit %d, stdout %q", code, out)
		}
		if exists(paths.PluginDir("tally")) || exists(paths.PluginsFile()) || exists(paths.PluginsLock()) {
			t.Error("left something behind")
		}
		if entries, _ := os.ReadDir(paths.Plugins()); len(entries) != 0 {
			t.Errorf("a clone was left in plugins/: %v", entries)
		}
	})
	t.Run("a tag that isn't there", func(t *testing.T) {
		pluginEnv(t)
		repo := newRepo(t, pluginFiles{id: "tally"})
		code, _, errOut := runPlugin(t, "", "install", repo.url()+"@v9.9.9", "--yes")
		if code != 1 || errOut == "" {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
		if entries, _ := os.ReadDir(paths.Plugins()); len(entries) != 0 {
			t.Errorf("a clone was left in plugins/: %v", entries)
		}
	})
	t.Run("no tag", func(t *testing.T) {
		pluginEnv(t)
		code, _, errOut := runPlugin(t, "", "install", "git@example.com:me/repo.git", "--yes")
		if code != 1 || !strings.Contains(errOut, "give a tag: git@example.com:me/repo.git@<tag>") {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
	})
	t.Run("an update replaces the old clone only once it built", func(t *testing.T) {
		pluginEnv(t)
		repo := newRepo(t, pluginFiles{id: "tally"})
		if code, _, errOut := runPlugin(t, "", "install", repo.url()+"@v0.1.0", "--yes"); code != 0 {
			t.Fatal(errOut)
		}
		second := repo.commit(t, "second")
		git(t, repo.work, "tag", "v0.2.0")
		git(t, repo.work, "push", "-q", repo.bare, "main", "v0.2.0")
		if code, _, errOut := runPlugin(t, "", "install", repo.url()+"@v0.2.0", "--yes"); code != 0 {
			t.Fatal(errOut)
		}
		if got := git(t, paths.PluginDir("tally"), "rev-parse", "HEAD"); got != second {
			t.Errorf("at %s, want %s", got, second)
		}
		if got := lockFile(t)["tally"]; got.Tag != "v0.2.0" || got.Commit != second {
			t.Errorf("lock %+v", got)
		}
		if got := installed(t).Plugins["tally"].Tag; got != "v0.2.0" {
			t.Errorf("registry tag %q", got)
		}
	})
}

func TestGitTag(t *testing.T) {
	for _, tc := range []struct {
		arg, url, tag string
	}{
		{"git@host:repo.git@v0.1.0", "git@host:repo.git", "v0.1.0"},
		{"file:///tmp/x/repo.git@v1.2.0", "file:///tmp/x/repo.git", "v1.2.0"},
		{"https://host/repo.git@v2", "https://host/repo.git", "v2"},
	} {
		url, tag, err := gitTag(tc.arg)
		if err != nil || url != tc.url || tag != tc.tag {
			t.Errorf("gitTag(%q) = %q, %q, %v; want %q, %q", tc.arg, url, tag, err, tc.url, tc.tag)
		}
	}
	for _, arg := range []string{"git@host:repo.git", "https://host/repo.git@", "https://host/repo.git", "https://user@host/repo.git"} {
		if _, _, err := gitTag(arg); err == nil || !strings.Contains(err.Error(), "give a tag: "+strings.TrimSuffix(arg, "@")+"@<tag>") {
			t.Errorf("gitTag(%q) error %v, want \"give a tag\"", arg, err)
		}
	}
}

func TestInstallFromLock(t *testing.T) {
	pluginEnv(t)
	repo := newRepo(t, pluginFiles{id: "tally"})
	locked := git(t, repo.work, "rev-parse", "HEAD")
	if code, _, errOut := runPlugin(t, "", "install", repo.url()+"@v0.1.0", "--yes"); code != 0 {
		t.Fatal(errOut)
	}
	// The tag moves on while the Mac is wiped.
	newer := repo.commit(t, "newer")
	git(t, repo.work, "tag", "-f", "v0.1.0")
	git(t, repo.work, "push", "-q", "-f", repo.bare, "main", "v0.1.0")
	if err := os.RemoveAll(paths.Plugins()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(paths.PluginsFile()); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := runPlugin(t, "", "install", "--yes")
	if code != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if got := git(t, paths.PluginDir("tally"), "rev-parse", "HEAD"); got != locked || got == newer {
		t.Errorf("at %s, want the locked %s (the tag now points at %s)", got, locked, newer)
	}
	if !exists(filepath.Join(paths.PluginDir("tally"), "bin", "run")) {
		t.Error("not built")
	}
	in := installed(t).Plugins["tally"]
	if in.Source != repo.url() || in.Tag != "v0.1.0" || len(in.Granted) != 9 {
		t.Errorf("registry %+v", in)
	}
	if got := lockFile(t)["tally"].Commit; got != locked {
		t.Errorf("lock moved to %s", got)
	}

	// Everything is installed now: nothing more to do.
	code, out, _ = runPlugin(t, "", "install", "--yes")
	if code != 0 || !strings.Contains(out, "Nothing to install") {
		t.Errorf("a second run: exit %d, stdout %q", code, out)
	}
}

func TestInstallFromLockAsks(t *testing.T) {
	pluginEnv(t)
	repo := newRepo(t, pluginFiles{id: "tally"})
	if code, _, errOut := runPlugin(t, "", "install", repo.url()+"@v0.1.0", "--yes"); code != 0 {
		t.Fatal(errOut)
	}
	os.RemoveAll(paths.Plugins())
	os.Remove(paths.PluginsFile())
	code, out, _ := runPlugin(t, "n\n", "install")
	if code != 0 || !strings.Contains(out, "Install it? [y/N] ") {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
	if exists(paths.PluginDir("tally")) {
		t.Error("installed after a no")
	}
}

func TestUpdateAsksOnlyNew(t *testing.T) {
	pluginEnv(t)
	dir := pluginFiles{id: "tally", perms: `["tabs.read"]`}.folder(t)
	if code, _, errOut := runPlugin(t, "y\n", "install", dir); code != 0 {
		t.Fatal(errOut)
	}
	if err := os.WriteFile(filepath.Join(dir, plugin.ManifestFile), []byte(pluginFiles{id: "tally", perms: `["tabs.read", "ui.notify"]`}.files()[plugin.ManifestFile]), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runPlugin(t, "y\n", "install", dir)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "ui.notify") || strings.Contains(out, "tabs.read") || !strings.Contains(out, "Install it? [y/N] ") {
		t.Errorf("stdout:\n%s", out)
	}
	if got := installed(t).Plugins["tally"].Granted; len(got) != 2 || got[0] != "tabs.read" || got[1] != "ui.notify" {
		t.Errorf("granted %v", got)
	}

	// Nothing new to grant: no question at all, and the build runs again.
	os.RemoveAll(filepath.Join(dir, "bin"))
	code, out, errOut = runPlugin(t, "", "install", dir)
	if code != 0 || strings.Contains(out, "[y/N]") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if !exists(filepath.Join(dir, "bin", "run")) {
		t.Error("the build didn't run again")
	}
}

func TestUpdateSaysWhenTheSourceDiffers(t *testing.T) {
	pluginEnv(t)
	first := pluginFiles{id: "tally"}.folder(t)
	if code, _, errOut := runPlugin(t, "", "install", first, "--yes"); code != 0 {
		t.Fatal(errOut)
	}
	second := pluginFiles{id: "tally"}.folder(t)
	code, out, _ := runPlugin(t, "n\n", "install", second)
	want := fmt.Sprintf("Tally is installed from %s; this replaces it with %s.", first, second)
	if code != 0 || !strings.Contains(out, want) || !strings.Contains(out, "Install it? [y/N] ") {
		t.Fatalf("exit %d, stdout:\n%s", code, out)
	}
	if link, _ := os.Readlink(paths.PluginDir("tally")); link != first {
		t.Error("replaced after a no")
	}
	if code, _, _ := runPlugin(t, "y\n", "install", second); code != 0 {
		t.Fatal("second install failed")
	}
	if link, _ := os.Readlink(paths.PluginDir("tally")); link != second {
		t.Errorf("link = %q, want %q", link, second)
	}
}

func TestRemove(t *testing.T) {
	t.Run("a git install", func(t *testing.T) {
		pluginEnv(t)
		repo := newRepo(t, pluginFiles{id: "tally"})
		if code, _, errOut := runPlugin(t, "", "install", repo.url()+"@v0.1.0", "--yes"); code != 0 {
			t.Fatal(errOut)
		}
		if err := os.MkdirAll(paths.PluginData("tally"), 0o755); err != nil {
			t.Fatal(err)
		}
		note := filepath.Join(paths.PluginData("tally"), "count")
		if err := os.WriteFile(note, []byte("3"), 0o644); err != nil {
			t.Fatal(err)
		}

		code, out, _ := runPlugin(t, "n\n", "remove", "tally")
		if code != 0 || !strings.Contains(out, "Remove Tally? [y/N] ") || !exists(paths.PluginDir("tally")) {
			t.Fatalf("a no: exit %d, stdout %q", code, out)
		}
		code, out, errOut := runPlugin(t, "y\n", "remove", "tally")
		if code != 0 {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
		}
		if exists(paths.PluginDir("tally")) {
			t.Error("folder left")
		}
		if _, ok := installed(t).Plugins["tally"]; ok {
			t.Error("registry entry left")
		}
		if _, ok := lockFile(t)["tally"]; ok {
			t.Error("lock entry left")
		}
		if !exists(note) {
			t.Error("the data went without --data")
		}
	})
	t.Run("a linked folder and its data", func(t *testing.T) {
		pluginEnv(t)
		dir := pluginFiles{id: "tally"}.folder(t)
		if code, _, errOut := runPlugin(t, "", "install", dir, "--yes"); code != 0 {
			t.Fatal(errOut)
		}
		os.MkdirAll(paths.PluginData("tally"), 0o755)
		code, out, _ := runPlugin(t, "", "remove", "tally", "--yes", "--data")
		if code != 0 || strings.Contains(out, "[y/N]") {
			t.Fatalf("exit %d, stdout %q", code, out)
		}
		if exists(paths.PluginDir("tally")) || exists(paths.PluginData("tally")) {
			t.Error("link or data left")
		}
		if !exists(filepath.Join(dir, plugin.ManifestFile)) {
			t.Error("removing the link deleted the developer's own folder")
		}
	})
	t.Run("keys still naming it", func(t *testing.T) {
		pluginEnv(t)
		if err := os.WriteFile(paths.Settings(), []byte(`{"keys": {"tally.show": "ctrl+shift+y", "new-tab": "ctrl+n", "tallyho.x": "ctrl+k"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, _, errOut := runPlugin(t, "", "install", keyFiles("tally", "Tally", "ctrl+shift+u").folder(t), "--yes"); code != 0 {
			t.Fatal(errOut)
		}
		before, _ := os.ReadFile(paths.Settings())
		code, out, _ := runPlugin(t, "", "remove", "tally", "--yes")
		if code != 0 || !strings.Contains(out, "Your shortcuts still name tally.show. Settings, under Keys, can take it out.") {
			t.Fatalf("exit %d, stdout:\n%s", code, out)
		}
		if strings.Contains(out, "tallyho") || strings.Contains(out, "new-tab") {
			t.Errorf("named keys that aren't the plugin's:\n%s", out)
		}
		if after, _ := os.ReadFile(paths.Settings()); string(after) != string(before) {
			t.Error("remove changed the settings")
		}
	})
	t.Run("not installed", func(t *testing.T) {
		pluginEnv(t)
		code, _, errOut := runPlugin(t, "y\n", "remove", "tally")
		if code != 1 || !strings.Contains(errOut, "tally") {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
	})
	t.Run("a built-in", func(t *testing.T) {
		pluginEnv(t)
		registerNotes(t)
		var reg plugin.Registry
		reg.Put("notes", plugin.Installed{Enabled: false})
		if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"with an entry", "without one"} {
			if name == "without one" {
				if err := os.Remove(paths.PluginsFile()); err != nil {
					t.Fatal(err)
				}
			}
			code, _, errOut := runPlugin(t, "y\n", "remove", "notes", "--yes")
			if code != 1 || !strings.Contains(errOut, "Notes is built in: turn it off with inout plugin off notes instead") {
				t.Fatalf("%s: exit %d, stderr %q", name, code, errOut)
			}
		}
	})
}

func TestUsage(t *testing.T) {
	pluginEnv(t)
	for _, args := range [][]string{nil, {"frobnicate"}, {"remove"}, {"install", "a", "b"}, {"install", "--nope"}, {"list", "x"}, {"doctor", "a", "b"}, {"doctor", "--nope"}} {
		if code, _, errOut := runPlugin(t, "", args...); code != 2 || !strings.Contains(errOut, "usage: inout plugin") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}

// listening is a fake InOut server in the temp folder that takes every call
// and hands each one over.
func listening(t *testing.T) <-chan protocol.Message {
	t.Helper()
	return listeningWith(t, `"ok"`)
}

// listeningWith is listening, answering every call with reply (JSON).
func listeningWith(t *testing.T, reply string) <-chan protocol.Message {
	t.Helper()
	dir, err := os.MkdirTemp("", "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	// In the test's own InOut, or calls to it would be refused, by a link that's
	// short enough for a socket.
	if err := os.MkdirAll(paths.ConfigDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(paths.ConfigDir(), filepath.Join(dir, "c")); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "c", "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	t.Setenv("INOUT_SOCKET", socket)
	got := make(chan protocol.Message, 10)
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer nc.Close()
				m, err := protocol.NewDecoder(nc).Next()
				if err != nil {
					return
				}
				got <- m
				protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeReply, ID: m.ID, Data: json.RawMessage(reply)})
			}()
		}
	}()
	return got
}

func TestTellsRunningServer(t *testing.T) {
	t.Run("a server is told once", func(t *testing.T) {
		pluginEnv(t)
		got := listening(t)
		dir := pluginFiles{id: "tally"}.folder(t)
		if code, _, errOut := runPlugin(t, "", "install", dir, "--yes"); code != 0 {
			t.Fatal(errOut)
		}
		select {
		case m := <-got:
			if m.Op != "plugins-changed" || string(m.Args) != `{"restart":["tally"]}` {
				t.Errorf("sent %s %s", m.Op, m.Args)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the server wasn't told")
		}
		if code, _, errOut := runPlugin(t, "", "remove", "tally", "--yes"); code != 0 {
			t.Fatal(errOut)
		}
		select {
		case m := <-got:
			if m.Op != "plugins-changed" {
				t.Errorf("sent %s", m.Op)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the server wasn't told of the removal")
		}
		select {
		case m := <-got:
			t.Errorf("a third call: %s", m.Op)
		default:
		}
	})
	t.Run("a declined install tells nobody", func(t *testing.T) {
		pluginEnv(t)
		got := listening(t)
		runPlugin(t, "n\n", "install", pluginFiles{id: "tally"}.folder(t))
		select {
		case m := <-got:
			t.Errorf("sent %s", m.Op)
		case <-time.After(200 * time.Millisecond):
		}
	})
	t.Run("no server is no trouble", func(t *testing.T) {
		pluginEnv(t)
		code, out, errOut := runPlugin(t, "", "install", pluginFiles{id: "tally"}.folder(t), "--yes")
		if code != 0 || errOut != "" {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
		}
		if code, _, errOut := runPlugin(t, "", "remove", "tally", "--yes"); code != 0 || errOut != "" {
			t.Fatalf("remove: exit %d, stderr %q", code, errOut)
		}
	})
}

var (
	fakeOnce sync.Once
	fakePath string
	fakeErr  error
)

// fakePlugin is the fake plugin program, built once for the package.
func fakePlugin(t *testing.T) string {
	t.Helper()
	fakeOnce.Do(func() {
		fakePath, fakeErr = testprocs.BuildFakePlugin(testRun.Dir)
	})
	if fakeErr != nil {
		t.Fatal(fakeErr)
	}
	return fakePath
}

// testRun is this run of the tests, whose programs go when it ends.
var testRun *testprocs.Run

func TestMain(m *testing.M) {
	testRun = testprocs.Guard()
	testRun.Exit(testRun.Tests(m, 3))
}

// fakeFiles is a plugin whose program is the fake plugin, which follows the
// script in FAKEPLUGIN (set it with t.Setenv).
func fakeFiles(t *testing.T, id string) pluginFiles {
	t.Helper()
	return pluginFiles{id: id, run: fmt.Sprintf("[%q]", fakePlugin(t)), build: `["true"]`}
}

// installFake installs a fake-program plugin from a folder and returns the
// folder.
func installFake(t *testing.T, p pluginFiles) string {
	t.Helper()
	dir := p.folder(t)
	if code, out, errOut := runPlugin(t, "", "install", dir, "--yes"); code != 0 {
		t.Fatalf("install: exit %d\n%s%s", code, out, errOut)
	}
	return dir
}

// notesManifest is the manifest of the built-in notes the tests register.
const notesManifest = `schema = 1
id = "notes"
name = "Notes"
version = "0.1.0"
api = 1
permissions = ["tabs.read"]
`

// registerNotes registers a built-in "notes" for the test, with no entry in
// plugins.json.
func registerNotes(t *testing.T) {
	t.Helper()
	plugin.RegisterBuiltin(plugin.Builtin{ID: "notes", Manifest: []byte(notesManifest), Main: func(_ io.Reader, out, _ io.Writer) int {
		fmt.Fprintln(out, "notes ran")
		return 3
	}})
	t.Cleanup(func() { plugin.ForgetBuiltin("notes") })
}

func TestBuiltinCommand(t *testing.T) {
	pluginEnv(t)
	t.Run("unknown", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := Builtin([]string{"nope"}, strings.NewReader(""), &out, &errOut)
		if code != 1 || !strings.Contains(errOut.String(), "no built-in plugin called nope") {
			t.Errorf("exit %d, stderr %q", code, errOut.String())
		}
	})
	t.Run("no id", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if code := Builtin(nil, strings.NewReader(""), &out, &errOut); code != 1 || errOut.Len() == 0 {
			t.Errorf("exit %d, stderr %q", code, errOut.String())
		}
	})
	t.Run("runs it", func(t *testing.T) {
		registerNotes(t)
		var out, errOut bytes.Buffer
		code := Builtin([]string{"notes"}, strings.NewReader(""), &out, &errOut)
		if code != 3 || out.String() != "notes ran\n" {
			t.Errorf("exit %d, stdout %q", code, out.String())
		}
	})
}

// TestBuiltinRunsProgram: inout builtin <id> <program> [args] runs that
// program of the built-in, and an unknown program is refused.
func TestBuiltinRunsProgram(t *testing.T) {
	pluginEnv(t)
	plugin.RegisterBuiltin(plugin.Builtin{ID: "echo", Manifest: []byte(notesManifest),
		Main: func(_ io.Reader, out, _ io.Writer) int {
			fmt.Fprintln(out, "main ran")
			return 0
		},
		Programs: map[string]func([]string, io.Reader, io.Writer, io.Writer) int{
			"say": func(args []string, _ io.Reader, out, _ io.Writer) int {
				fmt.Fprintln(out, strings.Join(args, " "))
				return 4
			},
		}})
	t.Cleanup(func() { plugin.ForgetBuiltin("echo") })

	var out, errOut bytes.Buffer
	if code := Builtin([]string{"echo", "say", "hi", "there"}, strings.NewReader(""), &out, &errOut); code != 4 || out.String() != "hi there\n" {
		t.Errorf("say: exit %d, stdout %q, stderr %q", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := Builtin([]string{"echo"}, strings.NewReader(""), &out, &errOut); code != 0 || out.String() != "main ran\n" {
		t.Errorf("main: exit %d, stdout %q", code, out.String())
	}
	out.Reset()
	errOut.Reset()
	if code := Builtin([]string{"echo", "nope"}, strings.NewReader(""), &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "echo has no program called nope") {
		t.Errorf("unknown program: exit %d, stderr %q", code, errOut.String())
	}
}

func TestInstallRefusesBuiltinIDs(t *testing.T) {
	pluginEnv(t)
	registerNotes(t)
	for name, id := range map[string]string{"a registered built-in": "notes", "the builtin- prefix": "builtin-other"} {
		dir := pluginFiles{id: id}.folder(t)
		code, _, errOut := runPlugin(t, "", "install", dir, "--yes")
		if code != 1 {
			t.Fatalf("%s: exit %d, stderr %q", name, code, errOut)
		}
		want := "it is built in"
		if id != "notes" {
			want = "ids starting builtin- are kept for InOut's own plugins"
		}
		if !strings.Contains(errOut, want) {
			t.Errorf("%s: stderr %q lacks %q", name, errOut, want)
		}
		if _, err := os.Stat(paths.PluginDir(id)); err == nil {
			t.Errorf("%s: plugin folder was made", name)
		}
	}
}

func TestListShowsABuiltinThatIsRefused(t *testing.T) {
	pluginEnv(t)
	plugin.RegisterBuiltin(plugin.Builtin{ID: "broken", Manifest: []byte("schema = 1\nid = \"broken\"\n")})
	t.Cleanup(func() { plugin.ForgetBuiltin("broken") })
	code, out, _ := runPlugin(t, "", "list")
	if code != 0 || !strings.Contains(out, "broken\n  built in\n  permissions: none\n  state: refused: ") {
		t.Errorf("exit %d, stdout %q", code, out)
	}
}

func TestBuiltinListAndDoctor(t *testing.T) {
	pluginEnv(t)
	registerNotes(t)
	code, out, _ := runPlugin(t, "", "list")
	if code != 0 || !strings.Contains(out, "notes\n  built in\n  permissions: tabs.read\n") {
		t.Errorf("list: exit %d, stdout %q", code, out)
	}
	code, out, _ = runPlugin(t, "", "doctor", "notes")
	if code != 0 || !strings.Contains(out, "built in: InOut checks it itself") {
		t.Errorf("doctor: exit %d, stdout %q", code, out)
	}
	code, out, _ = runPlugin(t, "", "doctor")
	if code != 0 || !strings.Contains(out, "built in: InOut checks it itself") {
		t.Errorf("doctor all: exit %d, stdout %q", code, out)
	}
}

func TestListWithoutServer(t *testing.T) {
	pluginEnv(t)
	t.Run("nothing installed", func(t *testing.T) {
		code, out, _ := runPlugin(t, "", "list")
		if code != 0 || !strings.Contains(out, "No plugins are installed.") {
			t.Errorf("exit %d, stdout %q", code, out)
		}
	})
	dir := pluginFiles{id: "tally", perms: `["tabs.read", "ui.notify"]`}.folder(t)
	if code, _, errOut := runPlugin(t, "", "install", dir, "--yes"); code != 0 {
		t.Fatal(errOut)
	}
	repo := newRepo(t, pluginFiles{id: "other", perms: `[]`})
	if code, _, errOut := runPlugin(t, "", "install", repo.url()+"@v0.1.0", "--yes"); code != 0 {
		t.Fatal(errOut)
	}
	registerNotes(t)
	// other is turned off in plugins.json, which list can say without a server.
	reg := installed(t)
	off := reg.Plugins["other"]
	off.Enabled = false
	reg.Put("other", off)
	if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := runPlugin(t, "", "list")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	for _, want := range []string{
		"tally 0.1.0\n",
		"  from " + dir + "\n",
		"  permissions: tabs.read, ui.notify\n",
		"other 0.1.0\n",
		"  from " + repo.url() + " at v0.1.0\n",
		"  permissions: none\n  state: off\n",
		"notes\n  built in\n",
		"No InOut server is running, so no plugin is either.\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "state:"); n != 1 {
		t.Errorf("%d states without a server, want only other's off:\n%s", n, out)
	}
}

func TestListWithServer(t *testing.T) {
	pluginEnv(t)
	for _, id := range []string{"aaa", "bbb", "ccc", "ddd", "eee"} {
		if code, _, errOut := runPlugin(t, "", "install", pluginFiles{id: id, perms: `[]`}.folder(t), "--yes"); code != 0 {
			t.Fatal(errOut)
		}
	}
	got := listeningWith(t, `[
		{"id":"aaa","state":"running"},
		{"id":"bbb","state":"idle"},
		{"id":"ccc","state":"stopped","why":"it crashed 3 times"},
		{"id":"ddd","state":"refused","why":"declares ui.popup, which wasn't granted"},
		{"id":"eee","state":"disabled"}]`)
	code, out, errOut := runPlugin(t, "", "list")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if m := <-got; m.Op != "plugin-status" {
		t.Errorf("asked the server %s", m.Op)
	}
	for _, want := range []string{
		"aaa 0.1.0\n  from ",
		"  state: running\n",
		"  state: not started yet\n",
		"  state: stopped after crashes: it crashed 3 times\n",
		"  state: refused: declares ui.popup, which wasn't granted\n",
		"  state: off\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "No InOut server is running") {
		t.Errorf("said no server:\n%s", out)
	}
}

// doctorLines is each check's line of one plugin's report (not the key
// notes under a check), keyed by check name.
func doctorLines(out string) map[string]string {
	lines := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "  ") && !strings.HasPrefix(l, "   ") {
			name, rest, _ := strings.Cut(strings.TrimPrefix(l, "  "), ": ")
			lines[name] = rest
		}
	}
	return lines
}

func TestDoctorPasses(t *testing.T) {
	pluginEnv(t)
	t.Setenv("FAKEPLUGIN", `{}`)
	installFake(t, fakeFiles(t, "tally"))
	data := paths.PluginData("tally")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(data, "marker")
	if err := os.WriteFile(marker, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := runPlugin(t, "", "doctor", "tally")
	if code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
	lines := doctorLines(out)
	oks := 0
	for name, rest := range lines {
		if strings.HasPrefix(rest, "ok") {
			oks++
		} else {
			t.Errorf("%s: %s", name, rest)
		}
	}
	if oks != 7 {
		t.Errorf("%d ok lines, want 7:\n%s", oks, out)
	}
	entries, err := os.ReadDir(data)
	if err != nil || len(entries) != 1 || entries[0].Name() != "marker" {
		t.Errorf("the real data folder holds %v (%v)", entries, err)
	}
	if b, _ := os.ReadFile(marker); string(b) != "mine" {
		t.Errorf("marker is %q", b)
	}
	if exists(paths.PluginLog("tally")) {
		t.Error("doctor wrote the plugin's real log")
	}

	t.Run("with no id it checks them all", func(t *testing.T) {
		installFake(t, fakeFiles(t, "second"))
		code, out, _ := runPlugin(t, "", "doctor")
		if code != 0 || !strings.Contains(out, "tally\n") || !strings.Contains(out, "second\n") {
			t.Errorf("exit %d\n%s", code, out)
		}
	})
	t.Run("an id that isn't installed", func(t *testing.T) {
		code, _, errOut := runPlugin(t, "", "doctor", "nope")
		if code != 1 || !strings.Contains(errOut, `no plugin "nope" is installed`) {
			t.Errorf("exit %d, stderr %q", code, errOut)
		}
	})
}

func TestDoctorFails(t *testing.T) {
	t.Run("a permission that wasn't granted", func(t *testing.T) {
		pluginEnv(t)
		t.Setenv("FAKEPLUGIN", `{}`)
		installFake(t, fakeFiles(t, "tally"))
		reg := installed(t)
		in := reg.Plugins["tally"]
		in.Granted = []string{"tabs.read"}
		reg.Put("tally", in)
		if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
			t.Fatal(err)
		}
		code, out, _ := runPlugin(t, "", "doctor", "tally")
		got := doctorLines(out)["permissions"]
		if code != 1 || !strings.HasPrefix(got, "FAIL ") || !strings.Contains(got, "tabs.write") {
			t.Errorf("exit %d, permissions %q\n%s", code, got, out)
		}
	})
	t.Run("a git folder at another commit", func(t *testing.T) {
		pluginEnv(t)
		t.Setenv("FAKEPLUGIN", `{}`)
		repo := newRepo(t, fakeFiles(t, "tally"))
		if code, out, errOut := runPlugin(t, "", "install", repo.url()+"@v0.1.0", "--yes"); code != 0 {
			t.Fatalf("%s%s", out, errOut)
		}
		if code, out, _ := runPlugin(t, "", "doctor", "tally"); code != 0 || !strings.HasPrefix(doctorLines(out)["git commit"], "ok") {
			t.Fatalf("before: exit %d\n%s", code, out)
		}
		git(t, paths.PluginDir("tally"), "commit", "-q", "--allow-empty", "-m", "moved")
		code, out, _ := runPlugin(t, "", "doctor", "tally")
		if got := doctorLines(out)["git commit"]; code != 1 || !strings.HasPrefix(got, "FAIL ") || !strings.Contains(got, "plugins.lock") {
			t.Errorf("exit %d, git commit %q\n%s", code, got, out)
		}
	})
	t.Run("a plugin that is slow to initialise", func(t *testing.T) {
		pluginEnv(t)
		t.Setenv("FAKEPLUGIN", `{"initDelayMs": 6000}`)
		was := plugin.InitWait
		plugin.InitWait = 300 * time.Millisecond
		t.Cleanup(func() { plugin.InitWait = was })
		installFake(t, fakeFiles(t, "tally"))
		start := time.Now()
		code, out, _ := runPlugin(t, "", "doctor", "tally")
		got := doctorLines(out)["starts"]
		if code != 1 || !strings.HasPrefix(got, "FAIL ") || !strings.Contains(got, "initialize") {
			t.Errorf("exit %d, starts %q\n%s", code, got, out)
		}
		if time.Since(start) > 4*time.Second {
			t.Errorf("took %v", time.Since(start))
		}
	})
	t.Run("a command InOut has", func(t *testing.T) {
		pluginEnv(t)
		t.Setenv("FAKEPLUGIN", `{}`)
		// Install refuses this, so it is what a later InOut that gains a
		// command of its own leaves behind.
		p := fakeFiles(t, "new-tab")
		p.extra = "\n[[commands]]\nid = \"new-tab\"\ntitle = \"New-tab: Open\"\n"
		dir := p.folder(t)
		if err := os.MkdirAll(paths.Plugins(), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(dir, paths.PluginDir("new-tab")); err != nil {
			t.Fatal(err)
		}
		reg := plugin.Registry{}
		reg.Put("new-tab", plugin.Installed{Source: dir, Granted: []string{"tabs.read", "tabs.read-screen", "tabs.write", "tabs.input", "tabs.decorate", "claude.events", "claude.tools", "ui.notify", "ui.popup"}, Enabled: true})
		if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
			t.Fatal(err)
		}
		code, out, _ := runPlugin(t, "", "doctor")
		if got := doctorLines(out)["clashes"]; code != 1 || got != "FAIL new-tab is already InOut's" {
			t.Errorf("exit %d, clashes %q\n%s", code, got, out)
		}
	})
}

func TestDoctorDroppedKeyIsNotAFailure(t *testing.T) {
	t.Setenv("FAKEPLUGIN", `{}`)
	setup := func(t *testing.T, answers string) string {
		pluginEnv(t)
		files := fakeFiles(t, "tally")
		files.extra = fmt.Sprintf(keyPlugin, "tally", "Tally", "ctrl+shift+g")
		dir := files.folder(t)
		if code, out, errOut := runPlugin(t, "y\n"+answers, "install", dir); code != 0 {
			t.Fatalf("install: %s%s", out, errOut)
		}
		code, out, _ := runPlugin(t, "", "doctor", "tally")
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, out)
		}
		if got := doctorLines(out)["clashes"]; got != "ok" {
			t.Fatalf("clashes %q\n%s", got, out)
		}
		return out
	}
	t.Run("another key was given", func(t *testing.T) {
		out := setup(t, "ctrl+shift+y\n")
		want := "    ctrl+shift+g is InOut's Go to what needs you, so Show panel uses ctrl+shift+y\n"
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	})
	t.Run("it was left without one", func(t *testing.T) {
		out := setup(t, "\n")
		want := "    ctrl+shift+g is InOut's Go to what needs you, so Show panel has no key\n"
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	})
	t.Run("another plugin has it", func(t *testing.T) {
		pluginEnv(t)
		first := fakeFiles(t, "aaa")
		first.extra = fmt.Sprintf(keyPlugin, "aaa", "Aaa", "ctrl+shift+y")
		installFake(t, first)
		second := fakeFiles(t, "bbb")
		second.extra = fmt.Sprintf(keyPlugin, "bbb", "Bbb", "ctrl+shift+y")
		dir := second.folder(t)
		if code, out, errOut := runPlugin(t, "y\n\n", "install", dir); code != 0 {
			t.Fatalf("install: %s%s", out, errOut)
		}
		code, out, _ := runPlugin(t, "", "doctor", "bbb")
		want := "    ctrl+shift+y is Aaa's Show panel, so Show panel has no key\n"
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("exit %d, stdout lacks %q:\n%s", code, want, out)
		}
	})
	t.Run("the earlier plugin's key was moved in the settings", func(t *testing.T) {
		pluginEnv(t)
		first := fakeFiles(t, "aaa")
		first.extra = fmt.Sprintf(keyPlugin, "aaa", "Aaa", "ctrl+shift+y")
		installFake(t, first)
		second := fakeFiles(t, "bbb")
		second.extra = fmt.Sprintf(keyPlugin, "bbb", "Bbb", "ctrl+shift+y")
		if code, out, errOut := runPlugin(t, "y\n\n", "install", second.folder(t)); code != 0 {
			t.Fatalf("install: %s%s", out, errOut)
		}
		// A moves Aaa's command off ctrl+shift+y, so the keymap gives the
		// key to Bbb, and doctor says nothing about it.
		if err := os.WriteFile(paths.Settings(), []byte(`{"keys": {"aaa.show": "ctrl+shift+u"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if a, _ := appKeymap(t).Direct("ctrl+shift+y"); a != "bbb.show" {
			t.Fatalf("ctrl+shift+y is %q's, want bbb.show", a)
		}
		code, out, _ := runPlugin(t, "", "doctor", "bbb")
		if code != 0 || strings.Contains(out, "ctrl+shift+y is") {
			t.Errorf("exit %d, doctor says the key is lost:\n%s", code, out)
		}
		code, out, _ = runPlugin(t, "", "doctor", "aaa")
		if code != 0 || strings.Contains(out, "ctrl+shift+y is") {
			t.Errorf("exit %d, doctor says aaa lost a key it moved:\n%s", code, out)
		}
	})
}

// A key in the tab bar InOut used to have is no key: install doesn't list it
// or ask about a clash over it, and doctor says nothing of it.
func TestTabBarKeysArentMentioned(t *testing.T) {
	t.Setenv("FAKEPLUGIN", `{}`)
	pluginEnv(t)
	first := fakeFiles(t, "aaa")
	first.extra = fmt.Sprintf(keyPlugin, "aaa", "Aaa", "bar p")
	installFake(t, first)
	second := fakeFiles(t, "bbb")
	second.extra = fmt.Sprintf(keyPlugin, "bbb", "Bbb", "bar p")
	code, out, errOut := runPlugin(t, "y\n", "install", second.folder(t))
	if code != 0 || strings.Contains(out, "bar p") || strings.Contains(out, "Another key") {
		t.Fatalf("exit %d:\n%s%s", code, out, errOut)
	}
	for _, args := range [][]string{{"doctor", "bbb"}, {"list"}} {
		if code, out, _ := runPlugin(t, "", args...); code != 0 || strings.Contains(out, "bar p") {
			t.Errorf("%v: exit %d:\n%s", args, code, out)
		}
	}
}

// One in the keys setting doesn't give the command a key, so a clash over the
// command's own key is still asked about.
func TestTabBarKeyInTheSettingsIsNoKey(t *testing.T) {
	pluginEnv(t)
	if err := os.WriteFile(paths.Settings(), []byte(`{"keys": {"decisions.show": "bar u"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := runPlugin(t, "y\nctrl+shift+y\n", "install", keyFiles("decisions", "Decisions", "ctrl+shift+g").folder(t))
	if code != 0 || strings.Contains(out, "bar u") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if k := settingsKeys(t); k["decisions.show"] != "ctrl+shift+y" {
		t.Errorf("keys setting %v, want decisions.show: ctrl+shift+y\n%s", k, out)
	}
}

// The installer asks the keymap the app will make, so what the settings say of
// the plugin's other commands counts, and so do plugins listed after it.
func TestKeyClashAnswersAgreeWithTheApp(t *testing.T) {
	twoCommands := func(hide string) pluginFiles {
		files := keyFiles("tally", "Tally", "prefix t")
		files.extra += `
[[commands]]
id = "tally.hide"
title = "Tally: hide"
`
		if hide != "" {
			files.extra += "\n[[keys]]\nkey = \"" + hide + "\"\ncommand = \"tally.hide\"\n"
		}
		return files
	}
	twoKeys := func(second string) pluginFiles {
		files := keyFiles("tally", "Tally", "prefix t")
		files.extra += "\n[[keys]]\nkey = \"" + second + "\"\ncommand = \"tally.show\"\n"
		return files
	}
	for _, tt := range []struct {
		name, settings string
		files          pluginFiles
		answers, says  string
		bound          map[string]string // key to command
	}{
		{"a key the settings give its other command", `{"keys": {"tally.hide": "prefix T"}}`, twoCommands(""),
			"prefix T\nprefix @\n", "prefix T is already Tally's hide", map[string]string{"prefix T": "tally.hide", "prefix @": "tally.show"}},
		{"a key the settings took its other command off", `{"keys": {"tally.hide": "prefix @"}}`, twoCommands("prefix T"),
			"prefix T\n", "", map[string]string{"prefix T": "tally.show", "prefix @": "tally.hide"}},
		{"keys in another case", `{"Keys": {"new-tab": "ctrl+n"}}`, twoCommands(""),
			"prefix T\n", "", map[string]string{"prefix T": "tally.show", "ctrl+n": "new-tab"}},
		{"a direct key that comes back", `{"keys": {"tally.show": ""}}`, twoKeys("ctrl+shift+y"),
			"prefix T\n", "ctrl+shift+y works for it again too", map[string]string{"prefix T": "tally.show", "ctrl+shift+y": "tally.show"}},
		{"a spare key of InOut's the settings give it", `{"keys": {"tally.show": "ctrl+|"}}`, keyFiles("tally", "Tally", "prefix t"),
			"", "It keeps ctrl+| for that", map[string]string{"ctrl+|": "tally.show"}},
		{"a second key after the prefix", `{}`, twoKeys("prefix T"),
			"", "It keeps prefix T for that", map[string]string{"prefix T": "tally.show"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pluginEnv(t)
			if err := os.WriteFile(paths.Settings(), []byte(tt.settings), 0o600); err != nil {
				t.Fatal(err)
			}
			code, out, errOut := runPlugin(t, "y\n"+tt.answers, "install", tt.files.folder(t))
			if code != 0 || !strings.Contains(out, tt.says) {
				t.Fatalf("exit %d, %s, lacks %q:\n%s", code, errOut, tt.says, out)
			}
			km := appKeymap(t)
			for key, command := range tt.bound {
				if a, _ := boundTo(km, key); string(a) != command {
					t.Errorf("%s is %q, want %s\n%s", key, a, command, out)
				}
			}
		})
	}
}

func TestAnUpdatesAnswerDoesNotTakeALaterPluginsKey(t *testing.T) {
	pluginEnv(t)
	for _, files := range []pluginFiles{keyFiles("tally", "Tally", "ctrl+shift+y"), keyFiles("other", "Other", "prefix T")} {
		if code, out, errOut := runPlugin(t, "", "install", files.folder(t), "--yes"); code != 0 {
			t.Fatalf("%d %s %s", code, out, errOut)
		}
	}
	code, out, errOut := runPlugin(t, "y\nprefix T\nprefix @\n", "install", keyFiles("tally", "Tally", "prefix t").folder(t))
	if code != 0 || !strings.Contains(out, "prefix T is already Other's Show panel") {
		t.Fatalf("exit %d, %s:\n%s", code, errOut, out)
	}
	km := appKeymap(t)
	if a, _ := km.AfterPrefix("T"); a != "other.show" {
		t.Errorf("prefix T is %q", a)
	}
	if a, _ := km.AfterPrefix("@"); a != "tally.show" {
		t.Errorf("prefix @ is %q", a)
	}
}

// What agents may run unasked is said and agreed to, once for each command.
func TestInstallingSaysWhatAgentsMayRun(t *testing.T) {
	pluginEnv(t)
	command := func(name string, agents bool) string {
		return fmt.Sprintf("\n[[commands]]\nid = \"tally.%s\"\ntitle = \"Tally: %s\"\nagents = %t\n", name, name, agents)
	}
	dir := pluginFiles{id: "tally", extra: command("show", true) + command("reset", false)}.folder(t)
	code, out, errOut := runPlugin(t, "y\n", "install", dir)
	if code != 0 || !strings.Contains(out, "Agents may run these without asking you:\n  Tally: show\n") || strings.Contains(out, "Tally: reset") {
		t.Fatalf("exit %d, %s\n%s", code, errOut, out)
	}
	if got := installed(t).Plugins["tally"].Agents; !slices.Equal(got, []string{"tally.show"}) {
		t.Fatalf("agreed to %v", got)
	}

	update := pluginFiles{id: "tally", extra: command("show", true) + command("reset", true)}.files()[plugin.ManifestFile]
	if err := os.WriteFile(filepath.Join(dir, plugin.ManifestFile), []byte(update), 0o644); err != nil {
		t.Fatal(err)
	}
	const now = "Agents may now also run these without asking you:\n  Tally: reset\n"
	code, out, _ = runPlugin(t, "n\n", "install", dir)
	if code != 0 || !strings.Contains(out, now) || !strings.Contains(out, "[y/N]") {
		t.Fatalf("the update: exit %d\n%s", code, out)
	}
	if got := installed(t).Plugins["tally"].Agents; !slices.Equal(got, []string{"tally.show"}) {
		t.Fatalf("after a no it's %v", got)
	}
	if code, _, errOut = runPlugin(t, "y\n", "install", dir); code != 0 {
		t.Fatal(errOut)
	}
	if got := installed(t).Plugins["tally"].Agents; len(got) != 2 {
		t.Fatalf("after a yes it's %v", got)
	}
	if code, out, _ = runPlugin(t, "", "install", dir); code != 0 || strings.Contains(out, "[y/N]") {
		t.Errorf("with nothing new: exit %d\n%s", code, out)
	}
}

func TestTurningAPluginOffAndOn(t *testing.T) {
	pluginEnv(t)
	dir := pluginFiles{id: "tally"}.folder(t)
	if code, _, errOut := runPlugin(t, "y\n", "install", dir); code != 0 {
		t.Fatal(errOut)
	}
	was := installed(t).Plugins["tally"]

	// A session's is asked about in the window.
	asked := inWindow(t, "no")
	if code, out, _ := runPluginAsIs(t, "", "off", "tally"); code != 0 || !strings.Contains(out, "Nothing changed") || !installed(t).Plugins["tally"].Enabled {
		t.Fatalf("a no: exit %d, %s", code, out)
	}
	if len(*asked) != 1 || (*asked)[0].Title != "Turn the plugin Tally off?" || !(*asked)[0].Own {
		t.Fatalf("asked %+v", *asked)
	}
	inWindow(t, "yes")
	if code, out, errOut := runPluginAsIs(t, "", "off", "tally"); code != 0 || !strings.Contains(out, "inout plugin on tally") {
		t.Fatalf("off: exit %d, %s%s", code, out, errOut)
	}
	if installed(t).Plugins["tally"].Enabled {
		t.Error("it's still on")
	}
	if code, out, _ := runPluginAsIs(t, "", "off", "tally"); code != 0 || !strings.Contains(out, "off already") {
		t.Errorf("off again: exit %d, %s", code, out)
	}
	// Installing it again would turn it on, so that asks too.
	asked = inWindow(t, "no")
	if code, out, _ := runPluginAsIs(t, "", "install", dir); code != 0 || len(*asked) != 1 || !strings.Contains((*asked)[0].Body, "turns it on") || installed(t).Plugins["tally"].Enabled {
		t.Errorf("installed while off: exit %d, asked %+v\n%s", code, *asked, out)
	}
	inWindow(t, "yes")
	if code, _, errOut := runPluginAsIs(t, "", "on", "tally"); code != 0 {
		t.Fatal(errOut)
	}
	if got := installed(t).Plugins["tally"]; !reflect.DeepEqual(got, was) {
		t.Errorf("off and on left %+v, want %+v", got, was)
	}
	if code, _, errOut := runPluginAsIs(t, "", "off", "nope"); code != 1 || !strings.Contains(errOut, "no plugin") {
		t.Errorf("one that isn't installed: exit %d, %s", code, errOut)
	}
}

// One turned off while its update builds, which nothing was asked about, stays
// off.
func TestAPluginTurnedOffDuringItsBuildStaysOff(t *testing.T) {
	pluginEnv(t)
	dir := pluginFiles{id: "tally"}.folder(t)
	if code, _, errOut := runPlugin(t, "y\n", "install", dir); code != 0 {
		t.Fatal(errOut)
	}
	off := filepath.Join(t.TempDir(), "off.json")
	b, err := os.ReadFile(paths.PluginsFile())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(off, bytes.Replace(b, []byte(`"enabled": true`), []byte(`"enabled": false`), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	update := pluginFiles{id: "tally", build: fmt.Sprintf(`["cp", %q, %q]`, off, paths.PluginsFile())}.files()[plugin.ManifestFile]
	if err := os.WriteFile(filepath.Join(dir, plugin.ManifestFile), []byte(update), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runPlugin(t, "", "install", dir)
	if code != 1 || !strings.Contains(errOut, "changed during the install") || strings.Contains(out, "[y/N]") {
		t.Errorf("exit %d, %s\n%s", code, errOut, out)
	}
	if installed(t).Plugins["tally"].Enabled {
		t.Error("it was turned on again")
	}
}

// TestInstallForAnotherInOutWritesNothing: an update that asks for nothing new
// makes no call before it's done, so it's refused before it starts.
func TestInstallForAnotherInOutWritesNothing(t *testing.T) {
	pluginEnv(t)
	listening(t)
	dir := pluginFiles{id: "other", perms: `[]`}.folder(t)
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	code, out, errOut := runPlugin(t, "", "install", dir, "--yes")
	if code != 1 || !strings.Contains(errOut, client.ErrTwoInOuts.Error()) {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if left, _ := os.ReadDir(paths.ConfigDir()); len(left) != 0 {
		t.Fatalf("it wrote %v", left)
	}
}
