package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/AaronMachin/inout/internal/claudewire"
)

// pluginHookEvents are the events inout plugin-hook is installed for: the
// ones a plugin's claudeHooks can name.
var pluginHookEvents = claudewire.PluginHookEvents

var installFlags = []flagDoc{
	{"--uninstall", "", "Take the hook and the MCP server out again"},
}

var installUsage = usage{
	what:     "Adds inout hook to Claude Code's user settings for each event the floatterm's hook is on, adds inout plugin-hook (which runs plugins' own hooks) for PreToolUse, Stop and SessionStart, and registers inout mcp as the inout MCP server. The settings file is ~/.claude/settings.json unless CLAUDE_SETTINGS_FILE is set. Run it again after moving inout.",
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

	claude, claudeErr := findClaudeBinary(env, env("HOME"))
	stops := claudeErr == nil && !uninstall && claudewire.KnowsStops(claude, claudeWait)
	changed, err := updateClaudeSettings(settings, `"`+inout+`" hook`, uninstall, stops)
	if err != nil {
		return fail(err)
	}
	for _, line := range changed {
		fmt.Fprintln(stdout, line)
	}

	if claudeErr != nil {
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

// codexInstallCommand is how to install Codex.
const codexInstallCommand = "npm install -g @openai/codex"

// claudeWait is how long each claude mcp command gets: it can stop to ask
// something, and install-claude mustn't hang on it.
var claudeWait = claudewire.DefaultWait

// systemClaudeDirs are the folders findClaudeBinary tries after PATH and the
// home folder's own. A variable so tests can keep the machine's real claude
// out of them.
var systemClaudeDirs = claudewire.DefaultSystemDirs

func claudeSettingsPath(getenv func(string) string, home string) string {
	return claudewire.SettingsPath(getenv, home)
}

func updateClaudeSettings(path, command string, uninstall, stops bool) ([]string, error) {
	return claudewire.UpdateSettings(path, command, uninstall, stops)
}

func findClaudeBinary(getenv func(string) string, home string) (string, error) {
	return claudewire.FindClaude(getenv, home, systemClaudeDirs)
}

func registerMCP(claude, inout string, uninstall bool, stdout io.Writer) (bool, error) {
	return claudewire.RegisterMCP(claude, inout, uninstall, stdout, claudeWait)
}

func isInoutHook(command string) bool { return claudewire.IsInoutHook(command) }
