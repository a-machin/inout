package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// withPrograms is a rig with only these programs on its PATH, and an agents
// folder of its own.
func withPrograms(t *testing.T, programs ...string) *setupRig {
	t.Helper()
	r := newSetupRig(t)
	bin := t.TempDir()
	for _, p := range programs {
		if p == "claude" {
			script, err := os.ReadFile(filepath.Join(r.dir, "bin", "claude"))
			if err != nil {
				t.Fatal(err)
			}
			writeExe(t, filepath.Join(bin, p), string(script))
			continue
		}
		// Setup only looks for the others: running one is a mistake.
		writeExe(t, filepath.Join(bin, p), "#!/bin/sh\ntouch '"+filepath.Join(r.home, "ran-"+p)+"'\n")
	}
	r.env.getenv = envOf(map[string]string{
		"CLAUDE_SETTINGS_FILE": r.settings, "HOME": r.home, "PATH": bin + ":" + filepath.Join(r.home, ".local", "bin"), "SHELL": "/bin/bash",
	})
	r.env.goos = "darwin"
	r.env.agents = filepath.Join(r.home, ".config", "inout", "agents")
	r.env.lookPath = func(name string) (string, error) {
		path := filepath.Join(bin, name)
		if _, err := os.Stat(path); err != nil {
			return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
		}
		return path, nil
	}
	return r
}

func (r *setupRig) agent(t *testing.T, id, text string) {
	t.Helper()
	if err := os.MkdirAll(r.env.agents, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.env.agents, id+".json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// files is every file in the made-up home folder, but InOut's agents.
func (r *setupRig) files(t *testing.T) string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(r.home, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasPrefix(path, r.env.agents) {
			out = append(out, strings.TrimPrefix(path, r.home))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, " ")
}

// What setup printed with Claude installed before it knew of other agents.
const withClaude = `Added inout hook for SessionStart.
Added inout hook for UserPromptSubmit.
Added inout hook for Notification.
Added inout hook for PreToolUse.
Added inout hook for PostToolUse.
Added inout hook for Stop.
Added inout hook for SessionEnd.
Added inout plugin-hook for PreToolUse.
Added inout plugin-hook for Stop.
Added inout plugin-hook for SessionStart.
Registered the inout MCP server.
Setup made 11 changes.
`

func TestSetupWithClaudeSaysWhatItAlwaysHas(t *testing.T) {
	for _, programs := range [][]string{{"claude"}, {"claude", "codex"}} {
		r := withPrograms(t, programs...)
		out, code := r.run(t)
		var lines []string
		for _, l := range strings.SplitAfter(out, "\n") {
			if !strings.HasPrefix(l, "Updates: ") && !strings.HasPrefix(l, "The updater needs ") {
				lines = append(lines, l)
			}
		}
		if got := strings.Join(lines, ""); code != 0 || got != withClaude {
			t.Errorf("%v: exit %d\n%s", programs, code, got)
		}
		if again, code := r.run(t); code != 0 || !strings.Contains(again, "Everything was already set up.") {
			t.Errorf("%v again: exit %d\n%s", programs, code, again)
		}
	}
}

func TestSetupWithOnlyCodex(t *testing.T) {
	r := withPrograms(t, "codex")
	for range 2 {
		out, code := r.run(t)
		if code != 0 || !strings.Contains(out, "Found Codex.") || !strings.Contains(out, "Everything was already set up.") {
			t.Errorf("exit %d\n%s", code, out)
		}
		if n := strings.Count(out, "Claude"); n != 2 { // the key for it, and what it would add
			t.Errorf("Claude is named %d times:\n%s", n, out)
		}
		if strings.Contains(out, "Couldn't find") || strings.Contains(out, claudeInstallCommand) {
			t.Errorf("it asks for Claude:\n%s", out)
		}
	}
	if _, err := os.Stat(r.settings); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Claude's settings were written: %v", err)
	}
	if got := r.files(t); got != "" {
		t.Errorf("it left %s", got)
	}
	// Claude installed later gets its hooks from the next run.
	later := withPrograms(t, "codex", "claude")
	r.env.getenv, r.env.lookPath = func(name string) string {
		if name == "CLAUDE_SETTINGS_FILE" {
			return r.settings
		}
		return later.env.getenv(name)
	}, later.env.lookPath
	if out, code := r.run(t); code != 0 || !strings.Contains(out, "Added inout hook for SessionStart.") || strings.Contains(out, "Found Codex") {
		t.Errorf("with Claude: exit %d\n%s", code, out)
	}
}

func TestSetupPointsToTheCodexHook(t *testing.T) {
	const says = "see \"Letting InOut know the conversation\" in InOut's docs/agents.md"
	if out, _ := withPrograms(t, "codex").run(t); !strings.Contains(out, says) {
		t.Errorf("%s", out)
	}
	r := withPrograms(t, "goose")
	r.agent(t, "goose", `{"name": "Goose", "command": ["goose"]}`)
	if out, _ := r.run(t); strings.Contains(out, "Codex") {
		t.Errorf("without Codex:\n%s", out)
	}
}

func TestSetupLeavesClaudesSettingsWithoutClaude(t *testing.T) {
	r := withPrograms(t, "codex")
	os.MkdirAll(filepath.Dir(r.settings), 0o755)
	const was = `{"theme": "dark"}`
	if err := os.WriteFile(r.settings, []byte(was), 0o600); err != nil {
		t.Fatal(err)
	}
	r.run(t)
	if got, _ := os.ReadFile(r.settings); string(got) != was {
		t.Errorf("%s", got)
	}
}

func TestSetupWithNoAgent(t *testing.T) {
	r := withPrograms(t)
	out, code := r.run(t)
	if code != 1 {
		t.Errorf("exit %d", code)
	}
	for _, want := range []string{"Couldn't find Claude Code or another agent", claudeInstallCommand, codexInstallCommand, "run inout setup again", "Everything else was already set up."} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(r.settings); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Claude's settings were written: %v", err)
	}
}

func TestSetupFindsAPersonsOwnAgents(t *testing.T) {
	r := withPrograms(t, "aider")
	r.agent(t, "aider", `{"name": "Aider", "command": ["aider", "--dark"]}`)
	r.agent(t, "gone", `{"name": "Gone", "command": ["not-here"]}`)
	r.agent(t, "broken", `{"name": "Broken", "command": "aider"}`)
	out, code := r.run(t)
	if code != 0 || !strings.Contains(out, "Found Aider.") || strings.Contains(out, "Gone") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "broken.json") {
		t.Errorf("nothing about the broken file:\n%s", out)
	}
	r = withPrograms(t, "aider", "codex")
	r.agent(t, "aider", `{"name": "Aider", "command": ["aider"]}`)
	if out, _ := r.run(t); !strings.Contains(out, "Found Codex and Aider.") {
		t.Errorf("%s", out)
	}
}

func TestSetupSaysHowToMakeAnAgentTheDefault(t *testing.T) {
	r := withPrograms(t, "codex")
	const says = "To have new sessions run Codex unless you pick another, set Agent to codex in InOut's settings (the prefix then ,)."
	if out, _ := r.run(t); !strings.Contains(out, says) || !strings.Contains(out, "press the prefix then C in InOut (c is for Claude)") {
		t.Errorf("%s", out)
	}
	r.env.agent = "codex"
	if out, _ := r.run(t); strings.Contains(out, "set Agent to") {
		t.Errorf("it already is:\n%s", out)
	}
}

// One that InOut gives a session's id can't be tried without one.
func TestSetupFindsAnAgentThatTakesASessionID(t *testing.T) {
	r := withPrograms(t, "goose")
	r.agent(t, "goose", `{"name": "Goose", "command": ["goose"], "session": ["--id", "{session}"]}`)
	if out, code := r.run(t); code != 0 || !strings.Contains(out, "Found Goose.") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// Main agents and the harness run a person's own claude.json, and it's the
// default already.
func TestSetupWithClaudeUnderAnotherProgram(t *testing.T) {
	r := withPrograms(t, "wrap")
	r.agent(t, "claude", `{"extends": "claude", "command": ["wrap"]}`)
	out, code := r.run(t)
	if code != 0 || !strings.Contains(out, "Found Claude.") || strings.Contains(out, "set Agent to") || strings.Contains(out, "only run on Claude Code") {
		t.Errorf("exit %d\n%s", code, out)
	}
}
