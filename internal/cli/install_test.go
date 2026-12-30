package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claudewire"
)

const testInout = "/opt/x/inout"

// floattermHook is the floatterm's hook command, as install-claude-hooks.sh writes it.
const floattermHook = `"/Users/a/.config/nvim/bin/floatterm-claude-hook"`

// floattermHookJSON is floattermHook as it's written in the settings.
const floattermHookJSON = `"\"/Users/a/.config/nvim/bin/floatterm-claude-hook\""`

// settingsBefore and settingsAfter surround the hooks in the test settings.
// They're deliberately not formatted the way InOut would write them, so
// any rewrite outside the hooks shows.
const settingsBefore = "{\n  \"permissions\": {\"allow\": [\"Bash(ls)\",  \"Read\"]},\n  \"model\": \"opus <&> é\",\n  \"hooks\": "
const settingsAfter = ",\n  \"statusLine\": {\n    \"type\": \"command\", \"command\": \"x\"\n  },\n  \"theme\": \"dark\"\n}\n"

// floattermHooks is the floatterm's six entries and another hook, the
// way jq formats them.
var floattermHooks = func() string {
	entry := func(event string) string {
		return `    "` + event + `": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "\"/Users/a/.config/nvim/bin/floatterm-claude-hook\"",
            "timeout": 5
          }
        ]
      }
    ]`
	}
	var parts []string
	parts = append(parts, `    "Notification": [
      {
        "matcher": "permission_prompt|idle_prompt",
        "hooks": [
          {
            "type": "command",
            "command": "\"$HOME\"/.claude/hooks/notify.sh",
            "timeout": 10
          }
        ]
      },
      {
        "hooks": [
          {
            "type": "command",
            "command": "\"/Users/a/.config/nvim/bin/floatterm-claude-hook\"",
            "timeout": 5
          }
        ]
      }
    ]`)
	for _, e := range []string{"Stop", "SessionStart", "UserPromptSubmit", "SessionEnd", "PostToolUse"} {
		parts = append(parts, entry(e))
	}
	return "{\n" + strings.Join(parts, ",\n") + "\n  }"
}()

// claudeSetup is a temp settings file and a fake claude on PATH.
type claudeSetup struct {
	settings string
	log      string // the fake claude's argv, one call per line
	env      func(string) string
	dir      string
}

// newClaudeSetup writes content (none when nil) to a temp settings file
// and puts a fake claude first, and alone, on PATH: it logs its argv,
// `mcp add` remembers the server and `mcp get` succeeds once it has. An
// `mcp add` of the path in mcp-add-fails fails.
func newClaudeSetup(t *testing.T, content *string) *claudeSetup {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	s := &claudeSetup{settings: filepath.Join(dir, "claude", "settings.json"), log: filepath.Join(dir, "claude.log"), dir: dir}
	script := `#!/bin/sh
[ "$1" = --version ] && { cat '` + filepath.Join(dir, "version") + `' 2>/dev/null; exit; }
printf '%s\n' "$*" >> '` + s.log + `'
added='` + filepath.Join(dir, "mcp-added") + `'
failadd='` + filepath.Join(dir, "mcp-add-fails") + `'
case "$1 $2" in
  "mcp get") [ -f "$added" ] && { printf 'inout:\n  Scope: User config\n  Type: stdio\n  Command: %s\n  Args: mcp\n' "$(cat "$added")"; exit 0; }; echo "No MCP server found with name: inout" >&2; exit 1 ;;
  "mcp add") [ -f "$failadd" ] && [ "$7" = "$(cat "$failadd")" ] && { echo "add broke" >&2; exit 1; }; printf '%s' "$7" > "$added" ;;
  "mcp remove") rm -f "$added" ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// Only the fake and the system's own tools: the real claude must never run.
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	if content != nil {
		os.MkdirAll(filepath.Dir(s.settings), 0o755)
		if err := os.WriteFile(s.settings, []byte(*content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s.env = envOf(map[string]string{
		"CLAUDE_SETTINGS_FILE": s.settings,
		"HOME":                 filepath.Join(dir, "home"),
		"PATH":                 bin + ":/usr/bin:/bin",
	})
	old := inoutPath
	inoutPath = func() string { return testInout }
	t.Cleanup(func() { inoutPath = old })
	return s
}

func (s *claudeSetup) run(t *testing.T, args ...string) (string, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := InstallClaude(args, &out, &errOut, s.env)
	if errOut.Len() > 0 {
		t.Logf("stderr: %s", errOut.String())
	}
	return out.String(), code
}

func (s *claudeSetup) read(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(s.settings)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (s *claudeSetup) calls() []string {
	b, _ := os.ReadFile(s.log)
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

var hookEvents = []string{"SessionStart", "UserPromptSubmit", "Notification", "PreToolUse", "PostToolUse", "Stop", "SessionEnd"}

// Both inout hook and inout plugin-hook are written under PreToolUse.
func TestInstallWritesPreToolUse(t *testing.T) {
	s := newClaudeSetup(t, nil)
	if _, code := s.run(t); code != 0 {
		t.Fatalf("exit %d", code)
	}
	var got []string
	for _, g := range hooksOf(t, s.read(t))["PreToolUse"] {
		for _, h := range g.Hooks {
			got = append(got, h.Command)
		}
	}
	for _, want := range []string{`"` + testInout + `" hook`, `"` + testInout + `" plugin-hook`} {
		if !slices.Contains(got, want) {
			t.Errorf("PreToolUse runs %q, want %q", got, want)
		}
	}
}

type hookCommand struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

type hookGroup struct {
	Matcher string        `json:"matcher"`
	Hooks   []hookCommand `json:"hooks"`
}

func hooksOf(t *testing.T, content string) map[string][]hookGroup {
	t.Helper()
	var v struct {
		Hooks map[string][]hookGroup `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(content), &v); err != nil {
		t.Fatalf("settings aren't JSON: %v\n%s", err, content)
	}
	return v.Hooks
}

func TestInstallClaudeAddsTheHooksBesideTheFloatterms(t *testing.T) {
	original := settingsBefore + floattermHooks + settingsAfter
	s := newClaudeSetup(t, &original)

	out, code := s.run(t)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	got := s.read(t)
	if !strings.HasPrefix(got, settingsBefore) || !strings.HasSuffix(got, settingsAfter) {
		t.Fatalf("something outside the hooks changed:\n%s", got)
	}
	ours := `"` + testInout + `" hook`
	oursPlugin := `"` + testInout + `" plugin-hook`
	hooks := hooksOf(t, got)
	for _, e := range hookEvents {
		groups := hooks[e]
		// Ours, and for the events a plugin can hook, plugin-hook after it.
		after := 1
		if slices.Contains(pluginHookEvents, e) {
			after = 2
			last := groups[len(groups)-1]
			if len(last.Hooks) != 1 || last.Hooks[0] != (hookCommand{"command", oursPlugin, 35}) {
				t.Errorf("%s: last group %+v, want the plugin-hook entry", e, last)
			}
		}
		// PreToolUse isn't one of the floatterm's: ours is the first group.
		if e != "PreToolUse" {
			if len(groups) < after+1 {
				t.Fatalf("%s: %d groups, want the floatterm's and ours", e, len(groups))
			}
			if c := groups[len(groups)-after-1].Hooks[0].Command; c != floattermHook {
				t.Errorf("%s: the floatterm's entry is now %q", e, c)
			}
		}
		mine := groups[len(groups)-after]
		if len(mine.Hooks) != 1 || mine.Hooks[0] != (hookCommand{"command", ours, 5}) {
			t.Errorf("%s: our group %+v, want our hook", e, mine)
		}
	}
	if hooks["Notification"][0].Matcher != "permission_prompt|idle_prompt" {
		t.Errorf("the notify hook changed: %+v", hooks["Notification"][0])
	}
	// The floatterm's entries keep their bytes and their order, and ours
	// goes at the end of each event's list.
	floatStop := "\"Stop\": [\n      {\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": \"\\\"/Users/a/.config/nvim/bin/floatterm-claude-hook\\\"\",\n            \"timeout\": 5\n          }\n        ]\n      },\n      {\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": \"\\\"/opt/x/inout\\\" hook\",\n            \"timeout\": 5\n          }\n        ]\n      },\n      {\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": \"\\\"/opt/x/inout\\\" plugin-hook\",\n            \"timeout\": 35\n          }\n        ]\n      }\n    ]"
	if !strings.Contains(got, floatStop) {
		t.Errorf("Stop isn't formatted as expected:\n%s", got)
	}
	if i, j := strings.Index(got, `"Notification"`), strings.Index(got, `"PostToolUse"`); i < 0 || j < i {
		t.Errorf("the events changed order:\n%s", got)
	}

	want := "Added inout hook for SessionStart.\nAdded inout hook for UserPromptSubmit.\nAdded inout hook for Notification.\nAdded inout hook for PreToolUse.\n" +
		"Added inout hook for PostToolUse.\nAdded inout hook for Stop.\nAdded inout hook for SessionEnd.\n" +
		"Added inout plugin-hook for PreToolUse.\nAdded inout plugin-hook for Stop.\nAdded inout plugin-hook for SessionStart.\nRegistered the inout MCP server.\n"
	if out != want {
		t.Errorf("printed\n%s\nwant\n%s", out, want)
	}
	if calls := s.calls(); strings.Join(calls, "|") != "mcp get inout|mcp add --scope user inout -- "+testInout+" mcp" {
		t.Errorf("claude ran with %q", calls)
	}
	if info, _ := os.Stat(s.settings); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want the file's own 0600", info.Mode().Perm())
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(s.settings), ".settings.json*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestInstallClaudeTwiceAddsNothing(t *testing.T) {
	original := settingsBefore + floattermHooks + settingsAfter
	s := newClaudeSetup(t, &original)
	s.run(t)
	once := s.read(t)

	out, code := s.run(t)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := s.read(t); got != once {
		t.Fatalf("the second run changed the settings:\n%s", got)
	}
	if out != "inout is already set up in Claude Code, so nothing changed.\n" {
		t.Errorf("printed %q", out)
	}
	if calls := s.calls(); len(calls) != 3 || calls[2] != "mcp get inout" {
		t.Errorf("claude ran with %q, want only a get the second time", calls)
	}
}

func TestInstallClaudeUninstallLeavesTheOriginal(t *testing.T) {
	original := settingsBefore + floattermHooks + settingsAfter
	s := newClaudeSetup(t, &original)
	s.run(t)

	out, code := s.run(t, "--uninstall")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := s.read(t); got != original {
		t.Fatalf("uninstall left\n%s\nwant\n%s", got, original)
	}
	want := "Removed inout hook for SessionStart.\nRemoved inout hook for UserPromptSubmit.\nRemoved inout hook for Notification.\nRemoved inout hook for PreToolUse.\n" +
		"Removed inout hook for PostToolUse.\nRemoved inout hook for Stop.\nRemoved inout hook for SessionEnd.\n" +
		"Removed inout plugin-hook for PreToolUse.\nRemoved inout plugin-hook for Stop.\nRemoved inout plugin-hook for SessionStart.\nRemoved the inout MCP server.\n"
	if out != want {
		t.Errorf("printed\n%s\nwant\n%s", out, want)
	}
	calls := s.calls()
	if got := strings.Join(calls[len(calls)-2:], "|"); got != "mcp get inout|mcp remove --scope user inout" {
		t.Errorf("claude ran with %q", calls)
	}

	out, _ = s.run(t, "--uninstall")
	if out != "inout isn't set up in Claude Code, so nothing changed.\n" {
		t.Errorf("a second uninstall printed %q", out)
	}
}

// An inout hook from somewhere else is removed too: the command ends in inout" hook.
func TestInstallClaudeUninstallTakesAnyInoutHook(t *testing.T) {
	other := strings.Replace(floattermHooks, `"Stop": [`, `"Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "\"/old/place/inout\" hook",
            "timeout": 5
          }
        ]
      },`, 1)
	original := settingsBefore + other + settingsAfter
	s := newClaudeSetup(t, &original)
	if _, code := s.run(t, "--uninstall"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := s.read(t); got != settingsBefore+floattermHooks+settingsAfter {
		t.Fatalf("uninstall left\n%s", got)
	}
}

func TestInstallClaudeSkipsMcpAddWhenItsThere(t *testing.T) {
	original := settingsBefore + floattermHooks + settingsAfter
	s := newClaudeSetup(t, &original)
	if err := os.WriteFile(filepath.Join(s.dir, "mcp-added"), []byte(testInout), 0o600); err != nil {
		t.Fatal(err)
	}

	out, code := s.run(t)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if strings.Contains(out, "MCP") {
		t.Errorf("printed %q", out)
	}
	if calls := s.calls(); strings.Join(calls, "|") != "mcp get inout" {
		t.Errorf("claude ran with %q", calls)
	}
}

func TestInstallClaudeAddsHooksAtTheEnd(t *testing.T) {
	original := "{\n  \"model\": \"opus\",\n  \"theme\": \"dark\"\n}\n"
	s := newClaudeSetup(t, &original)
	s.run(t)
	got := s.read(t)
	if !strings.HasPrefix(got, "{\n  \"model\": \"opus\",\n  \"theme\": \"dark\",\n  \"hooks\": {\n    \"SessionStart\": [\n") ||
		!strings.HasSuffix(got, "\n  }\n}\n") {
		t.Fatalf("got\n%s", got)
	}
	if n := len(hooksOf(t, got)); n != 7 {
		t.Fatalf("%d events", n)
	}
	s.run(t, "--uninstall")
	if got := s.read(t); got != original {
		t.Fatalf("uninstall left\n%s", got)
	}
}

func TestInstallClaudeCreatesTheFile(t *testing.T) {
	s := newClaudeSetup(t, nil)
	if _, code := s.run(t); code != 0 {
		t.Fatalf("exit %d", code)
	}
	got := s.read(t)
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(got), &top); err != nil || len(top) != 1 || top["hooks"] == nil {
		t.Fatalf("got\n%s", got)
	}
	if !strings.HasPrefix(got, "{\n  \"hooks\": {\n    \"SessionStart\": [\n      {\n        \"hooks\": [\n") || !strings.HasSuffix(got, "\n  }\n}\n") {
		t.Fatalf("not formatted with 2-space indents:\n%s", got)
	}
	if info, _ := os.Stat(s.settings); info.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
}

func TestInstallClaudeWritesThroughALink(t *testing.T) {
	original := settingsBefore + floattermHooks + settingsAfter
	s := newClaudeSetup(t, &original)
	real := filepath.Join(s.dir, "dotfiles.json")
	if err := os.Rename(s.settings, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../dotfiles.json", s.settings); err != nil {
		t.Fatal(err)
	}
	if _, code := s.run(t); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if info, err := os.Lstat(s.settings); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link was replaced")
	}
	if b, _ := os.ReadFile(real); !strings.Contains(string(b), `\"/opt/x/inout\" hook`) {
		t.Fatalf("the linked file wasn't updated:\n%s", b)
	}
}

func TestInstallClaudeRefusesSettingsItCantRead(t *testing.T) {
	original := "{\"hooks\": [1, 2]}\n"
	s := newClaudeSetup(t, &original)
	_, code := s.run(t)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if got := s.read(t); got != original {
		t.Fatalf("the settings changed:\n%s", got)
	}
	if b, _ := os.ReadFile(s.log); len(b) > 0 {
		t.Errorf("claude ran: %s", b)
	}
}

// Hooks holding only inout's go altogether on uninstall, wherever they sit.
func TestInstallClaudeUninstallDropsEmptyHooks(t *testing.T) {
	ours := "{\n    \"Stop\": [\n      {\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": \"\\\"/opt/x/inout\\\" hook\",\n            \"timeout\": 5\n          }\n        ]\n      }\n    ]\n  }"
	for _, c := range []struct{ before, after string }{
		{"{\n  \"hooks\": " + ours + ",\n  \"theme\": \"dark\"\n}\n", "{\n  \"theme\": \"dark\"\n}\n"},
		{"{\n  \"model\": \"opus\",\n  \"hooks\": " + ours + ",\n  \"theme\": \"dark\"\n}\n", "{\n  \"model\": \"opus\",\n  \"theme\": \"dark\"\n}\n"},
		{"{\n  \"hooks\": " + ours + "\n}\n", "{}\n"},
	} {
		s := newClaudeSetup(t, &c.before)
		out, code := s.run(t, "--uninstall")
		if code != 0 || out != "Removed inout hook for Stop.\n" {
			t.Errorf("exit %d, printed %q", code, out)
		}
		if got := s.read(t); got != c.after {
			t.Errorf("uninstall of\n%s\nleft\n%s\nwant\n%s", c.before, got, c.after)
		}
	}
}

// A link to settings that aren't there yet (a dotfiles repo with no
// settings in it) is written through too, not replaced by a file.
func TestInstallClaudeWritesThroughADanglingLink(t *testing.T) {
	s := newClaudeSetup(t, nil)
	real := filepath.Join(s.dir, "dotfiles", "settings.json")
	if err := os.MkdirAll(filepath.Dir(s.settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, s.settings); err != nil {
		t.Fatal(err)
	}
	if _, code := s.run(t); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if info, err := os.Lstat(s.settings); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link was replaced")
	}
	if b, err := os.ReadFile(real); err != nil || len(hooksOf(t, string(b))) != 7 {
		t.Fatalf("the linked file wasn't written: %v\n%s", err, b)
	}
}

// An inout hook at another path (a build that has moved) is pointed at
// this one in place, never left beside it.
func TestInstallClaudeUpdatesAMovedInout(t *testing.T) {
	old := strings.ReplaceAll(floattermHooks, floattermHookJSON, `"\"/old/place/inout\" hook"`)
	original := settingsBefore + old + settingsAfter
	s := newClaudeSetup(t, &original)
	if err := os.WriteFile(filepath.Join(s.dir, "mcp-added"), []byte("/old/place/inout"), 0o600); err != nil {
		t.Fatal(err)
	}

	out, code := s.run(t)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	// Every event runs inout at its new path once, and nothing at the old.
	for e, groups := range hooksOf(t, s.read(t)) {
		n := 0
		for _, g := range groups {
			for _, h := range g.Hooks {
				if strings.Contains(h.Command, "/old/place/") {
					t.Errorf("%s still runs %q", e, h.Command)
				}
				if h.Command == `"/opt/x/inout" hook` {
					n++
				}
			}
		}
		if slices.Contains(hookEvents, e) && n != 1 {
			t.Errorf("%s has %d hooks at the new path", e, n)
		}
	}
	wantOut := "Updated inout hook for SessionStart.\nUpdated inout hook for UserPromptSubmit.\nUpdated inout hook for Notification.\nAdded inout hook for PreToolUse.\n" +
		"Updated inout hook for PostToolUse.\nUpdated inout hook for Stop.\nUpdated inout hook for SessionEnd.\n" +
		"Added inout plugin-hook for PreToolUse.\nAdded inout plugin-hook for Stop.\nAdded inout plugin-hook for SessionStart.\nUpdated the inout MCP server.\n"
	if out != wantOut {
		t.Errorf("printed\n%s\nwant\n%s", out, wantOut)
	}
	if got := strings.Join(s.calls(), "|"); got != "mcp get inout|mcp remove --scope user inout|mcp add --scope user inout -- "+testInout+" mcp" {
		t.Errorf("claude ran with %q", got)
	}
}

// Two inout hooks on one event become one, at this path.
func TestInstallClaudeLeavesOneInoutHook(t *testing.T) {
	both := strings.Replace(floattermHooks, `"Stop": [`, `"Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "\"/old/place/inout\" hook",
            "timeout": 5
          }
        ]
      },
      {
        "hooks": [
          {
            "type": "command",
            "command": "\"/opt/x/inout\" hook",
            "timeout": 5
          }
        ]
      },`, 1)
	original := settingsBefore + both + settingsAfter
	s := newClaudeSetup(t, &original)
	out, code := s.run(t)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.HasPrefix(out, "Updated inout hook for Stop.\n") && !strings.Contains(out, "Updated inout hook for Stop.\n") {
		t.Errorf("printed %q", out)
	}
	n := 0
	for _, g := range hooksOf(t, s.read(t))["Stop"] {
		for _, h := range g.Hooks {
			if strings.HasSuffix(h.Command, `inout" hook`) {
				n++
				if h.Command != `"/opt/x/inout" hook` {
					t.Errorf("Stop runs %q", h.Command)
				}
			}
		}
	}
	if n != 1 {
		t.Errorf("Stop has %d inout hooks", n)
	}
}

// null hooks, or a null event, read as none, as the floatterm's script has them.
func TestInstallClaudeTakesNullAsEmpty(t *testing.T) {
	for _, original := range []string{
		"{\n  \"hooks\": null\n}\n",
		"{\n  \"hooks\": {\n    \"Stop\": null\n  }\n}\n",
	} {
		s := newClaudeSetup(t, &original)
		if _, code := s.run(t); code != 0 {
			t.Fatalf("exit %d for\n%s", code, original)
		}
		if n := len(hooksOf(t, s.read(t))); n != 7 {
			t.Errorf("%d events from\n%s", n, original)
		}
	}
}

func TestInstallClaudeRefusesBrokenJSON(t *testing.T) {
	for _, original := range []string{"{\"model\": \"opus\"", "{} {}", "[1]"} {
		s := newClaudeSetup(t, &original)
		if _, code := s.run(t); code != 1 {
			t.Errorf("exit %d for %q", code, original)
		}
		if got := s.read(t); got != original {
			t.Errorf("%q became %q", original, got)
		}
	}
}

func TestInstallClaudeUninstallWithNoFile(t *testing.T) {
	s := newClaudeSetup(t, nil)
	out, code := s.run(t, "--uninstall")
	if code != 0 || out != "inout isn't set up in Claude Code, so nothing changed.\n" {
		t.Errorf("exit %d, printed %q", code, out)
	}
	if _, err := os.Stat(s.settings); err == nil {
		t.Error("uninstall made a settings file")
	}
}

// A claude that stops to ask something doesn't hold setup up.
func TestInstallClaudeGivesUpOnAStuckClaude(t *testing.T) {
	s := newClaudeSetup(t, nil)
	stuck := "#!/bin/sh\nexec sleep 30\n"
	if err := os.WriteFile(filepath.Join(s.dir, "bin", "claude"), []byte(stuck), 0o755); err != nil {
		t.Fatal(err)
	}
	old := claudeWait
	claudeWait = 200 * time.Millisecond
	t.Cleanup(func() { claudeWait = old })

	start := time.Now()
	var out, errOut bytes.Buffer
	code := InstallClaude(nil, &out, &errOut, s.env)
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %v", d)
	}
	if code != 1 || !strings.Contains(errOut.String(), "inout setup: claude mcp get inout gave no answer in 200ms") {
		t.Errorf("exit %d, stderr %q", code, errOut.String())
	}
}

// Only a command whose program is called exactly inout is inout's hook.
func TestIsInoutHook(t *testing.T) {
	for command, want := range map[string]bool{
		`"/opt/x/inout" hook`:           true,
		`"inout" hook`:                  true,
		`"/old place/inout" hook`:       true,
		`"/opt/not-inout" hook`:         false,
		`"/x/myinout" hook`:             false,
		`"myinout" hook`:                false,
		`"/x/inout-tool" hook`:          false,
		floattermHook:                   false,
		`"/opt/x/inout" hook --verbose`: false,
	} {
		if got := isInoutHook(command); got != want {
			t.Errorf("isInoutHook(%q) = %v, want %v", command, got, want)
		}
	}
}

// A hook that only ends like inout's is left alone by install and uninstall.
func TestInstallClaudeLeavesHooksThatOnlyEndLikeInouts(t *testing.T) {
	others := strings.Replace(floattermHooks, `"Stop": [`, `"Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "\"/opt/not-inout\" hook",
            "timeout": 5
          },
          {
            "type": "command",
            "command": "\"/x/myinout\" hook",
            "timeout": 5
          }
        ]
      },`, 1)
	original := settingsBefore + others + settingsAfter
	s := newClaudeSetup(t, &original)
	if _, code := s.run(t); code != 0 {
		t.Fatalf("exit %d", code)
	}
	var stop []string
	for _, g := range hooksOf(t, s.read(t))["Stop"] {
		for _, h := range g.Hooks {
			stop = append(stop, h.Command)
		}
	}
	want := []string{`"/opt/not-inout" hook`, `"/x/myinout" hook`, floattermHook, `"/opt/x/inout" hook`, `"/opt/x/inout" plugin-hook`}
	if strings.Join(stop, "|") != strings.Join(want, "|") {
		t.Fatalf("Stop runs %q, want %q", stop, want)
	}
	if _, code := s.run(t, "--uninstall"); code != 0 {
		t.Fatalf("uninstall exit %d", code)
	}
	if got := s.read(t); got != original {
		t.Fatalf("uninstall left\n%s\nwant\n%s", got, original)
	}
}

// Moving inout when claude won't add the new path puts the old
// registration back, so Claude Code still has a working inout server.
func TestInstallClaudePutsTheOldServerBackWhenAddFails(t *testing.T) {
	original := settingsBefore + floattermHooks + settingsAfter
	s := newClaudeSetup(t, &original)
	if err := os.WriteFile(filepath.Join(s.dir, "mcp-added"), []byte("/old/place/inout"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "mcp-add-fails"), []byte(testInout), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := InstallClaude(nil, &out, &errOut, s.env); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if b, _ := os.ReadFile(filepath.Join(s.dir, "mcp-added")); string(b) != "/old/place/inout" {
		t.Fatalf("the server registered is %q, want the old one back", b)
	}
	if e := errOut.String(); !strings.Contains(e, "claude mcp add failed") || !strings.Contains(e, "put back") {
		t.Errorf("stderr %q", e)
	}
	calls := strings.Join(s.calls(), "|")
	if !strings.HasSuffix(calls, "|mcp add --scope user inout -- /old/place/inout mcp") {
		t.Errorf("claude ran with %q", calls)
	}
}

// A plugin-hook entry from another path goes on --uninstall, with the
// floatterm's entries and inout hook's own kept or removed as before.
func TestInstallClaudeUninstallTakesAnyPluginHook(t *testing.T) {
	other := strings.Replace(floattermHooks, `"Stop": [`, `"Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "\"/old/place/inout\" plugin-hook",
            "timeout": 35
          }
        ]
      },`, 1)
	original := settingsBefore + other + settingsAfter
	s := newClaudeSetup(t, &original)
	if _, code := s.run(t, "--uninstall"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := s.read(t); got != settingsBefore+floattermHooks+settingsAfter {
		t.Fatalf("uninstall left\n%s", got)
	}
}

func TestInstallClaudePluginHookIsNotAnInoutHook(t *testing.T) {
	if isInoutHook(`"/opt/x/inout" plugin-hook`) {
		t.Error("plugin-hook counted as inout hook, so addHook would drop one for the other")
	}
}

// The hooks that say a turn stopped only go in for a Claude Code that knows
// them, as an older one asks about them at each start, and come out with the
// rest.
func TestStopHooksGoInOnceClaudeKnowsThem(t *testing.T) {
	s := newClaudeSetup(t, nil)
	version := func(v string) {
		if err := os.WriteFile(filepath.Join(s.dir, "version"), []byte(v+" (Claude Code)\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	version("2.1.334")
	s.run(t)
	if got := s.read(t); strings.Contains(got, "StopFailure") || strings.Contains(got, "Interrupt") || !strings.Contains(got, "SessionEnd") {
		t.Fatalf("with 2.1.334: %s", got)
	}
	version("2.1.335")
	s.run(t)
	if got := s.read(t); !strings.Contains(got, "StopFailure") || !strings.Contains(got, "Interrupt") {
		t.Fatalf("with 2.1.335: %s", got)
	}
	s.run(t, "--uninstall")
	if got := s.read(t); strings.Contains(got, "inout") {
		t.Fatalf("uninstalled: %s", got)
	}
}

// TestSetupInAThrowawayLeavesTheUsersHomeAlone: scripts/throwaway run
// --real-home gives a throwaway the user's own home, here a made-up one.
func TestSetupInAThrowawayLeavesTheUsersHomeAlone(t *testing.T) {
	before := settingsBefore + floattermHooks + settingsAfter
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, claudewire.ThrowawayMark), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"--uninstall"}, {"--undo-emoji-font"}} {
		s := newClaudeSetup(t, &before)
		t.Setenv("HOME", s.env("HOME"))
		t.Setenv("INOUT_STATE_DIR", filepath.Join(dir, "s"))
		var out, errOut bytes.Buffer
		if code := Setup(args, &out, &errOut, s.env); code != 1 || !strings.Contains(errOut.String(), "throwaway InOut") {
			t.Errorf("%q: exit %d, %q %q", args, code, out.String(), errOut.String())
		}
		if s.read(t) != before {
			t.Errorf("%q changed the settings", args)
		}
		if calls := s.calls(); calls[0] != "" {
			t.Errorf("%q ran claude %q", args, calls)
		}
	}
}
