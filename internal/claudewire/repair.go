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

// Repair points Claude Code's InOut hooks and inout MCP server at exe when
// they point at an InOut that no longer exists (A moved it, or reinstalled
// somewhere else). A path that exists is left alone even when it's another
// InOut, since A may be trying a build. It says whether it changed anything.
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
	_, _, err = editHooks(data, func(hooks *JSONObject) ([]string, error) {
		for _, e := range HookEvents {
			groups, err := hookGroups(hooks, e)
			if err != nil {
				return nil, err
			}
			for _, g := range groups {
				for _, h := range groupHooks(g) {
					if p := hookProgram(hookCommandOf(h)); p != "" && !exists(p) {
						gone = true
					}
				}
			}
		}
		return nil, nil
	})
	if err != nil || !gone {
		return false, err
	}
	lines, err := UpdateSettings(settings, `"`+exe+`" hook`, false)
	return len(lines) > 0, err
}

// hookProgram is the quoted path of an inout hook command, or "" for a hook
// that isn't inout's or runs inout by name only.
func hookProgram(command string) string {
	if !IsInoutHook(command) {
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
