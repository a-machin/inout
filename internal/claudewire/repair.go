package claudewire

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"
)

// DefaultSystemDirs are the folders FindClaude tries after PATH and the home
// folder's own.
var DefaultSystemDirs = []string{"/opt/homebrew/bin", "/usr/local/bin", "/home/linuxbrew/.linuxbrew/bin"}

// DefaultWait is how long each claude mcp command gets: it can stop to ask
// something, and neither install-claude nor the server may hang on it.
const DefaultWait = 10 * time.Second

// Repair points Claude Code's InOut hooks (inout hook and inout
// plugin-hook) and inout MCP server at exe when they point at an InOut that
// no longer exists (A moved it, or reinstalled somewhere else). A path that
// exists is left alone even when it's another InOut, since A may be trying a
// build. Settings with inout hook but no plugin-hook (from an InOut before
// plugins had hooks) get plugin-hook added beside it. It says whether it
// moved anything; adding plugin-hook alone doesn't count.
func Repair(exe string, getenv func(string) string, home string) (moved bool, err error) {
	var errs []error
	changed, err := repairHooks(exe, SettingsPath(getenv, home))
	if err != nil {
		errs = append(errs, err)
	}
	moved = changed
	changed, err = repairMCP(exe, getenv, home)
	if err != nil {
		errs = append(errs, err)
	}
	return moved || changed, errors.Join(errs...)
}

func repairHooks(exe, settings string) (bool, error) {
	target, err := FollowLinks(settings)
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(target)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var gone bool
	hookCommand := ""        // the first inout hook command, to put plugin-hook beside
	var missing []string     // PluginHookEvents with no plugin-hook
	var missingHook []string // HookEvents with no inout hook
	updated, added, err := editHooks(data, func(hooks *JSONObject) ([]string, error) {
		for _, kind := range hookKinds {
			for _, e := range kind.events {
				groups, err := hookGroups(hooks, e)
				if err != nil {
					return nil, err
				}
				found := false
				for _, g := range groups {
					for _, h := range groupHooks(g) {
						c := hookCommandOf(h)
						if !kind.is(c) {
							continue
						}
						found = true
						if kind.subcommand == "hook" && hookCommand == "" {
							hookCommand = c
						}
						if p := hookProgram(c); p != "" && !exists(p) {
							gone = true
						}
					}
				}
				if !found && kind.subcommand == "plugin-hook" {
					missing = append(missing, e)
				}
				if !found && kind.subcommand == "hook" {
					missingHook = append(missingHook, e)
				}
			}
		}
		if gone || hookCommand == "" || len(missing)+len(missingHook) == 0 {
			return nil, nil
		}
		// InOut from before plugin-hook, or before inout hook was on an
		// event: add what is missing beside the inout hook already there, at
		// the same inout, so A needn't run install-claude again.
		plugin := hookKinds[1]
		plugin.events = missing
		lines, err := addHook(hooks, plugin, PluginHookCommand(hookCommand))
		if err != nil {
			return nil, err
		}
		hook := hookKinds[0]
		hook.events = missingHook
		more, err := addHook(hooks, hook, hookCommand)
		return append(lines, more...), err
	})
	if err != nil {
		return false, err
	}
	if gone {
		lines, err := UpdateSettings(settings, `"`+exe+`" hook`, false)
		return len(lines) > 0, err
	}
	if len(added) == 0 {
		return false, nil
	}
	info, err := os.Stat(target)
	if err != nil {
		return false, err
	}
	// Adding hooks isn't a move: say nothing changed, so there is no
	// "moved" toast.
	return false, WriteFileAtomically(target, updated, info.Mode().Perm())
}

// hookProgram is the quoted path of an inout hook or plugin-hook command,
// or "" for a hook that isn't inout's or runs inout by name only.
func hookProgram(command string) string {
	if !hookKinds[0].is(command) && !hookKinds[1].is(command) {
		return ""
	}
	rest, ok := strings.CutPrefix(command, `"`)
	if !ok {
		return ""
	}
	p, _, ok := strings.Cut(rest, `"`)
	if !ok || !strings.Contains(p, "/") {
		return ""
	}
	return p
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

func repairMCP(exe string, getenv func(string) string, home string) (bool, error) {
	claude, err := FindClaude(getenv, home, DefaultSystemDirs)
	if err != nil {
		return false, nil // no Claude Code, nothing to repair
	}
	ctx, cancel := context.WithTimeout(context.Background(), DefaultWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, claude, "mcp", "get", "inout")
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, nil // not registered, or claude gave no answer: leave it
	}
	argv := MCPArgv(out)
	if len(argv) == 0 || !strings.Contains(argv[0], "/") || exists(argv[0]) {
		return false, nil
	}
	return RegisterMCP(claude, exe, false, io.Discard, DefaultWait)
}
