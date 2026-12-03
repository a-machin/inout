package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testInout = "/opt/x/inout"

// floattermHook is the floatterm's hook command, as install-claude-hooks.sh writes it.
const floattermHook = `"/Users/a/.config/nvim/bin/floatterm-claude-hook"`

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
// `mcp add` remembers the server and `mcp get` succeeds once it has.
func newClaudeSetup(t *testing.T, content *string) *claudeSetup {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	s := &claudeSetup{settings: filepath.Join(dir, "claude", "settings.json"), log: filepath.Join(dir, "claude.log"), dir: dir}
	script := `#!/bin/sh
printf '%s\n' "$*" >> '` + s.log + `'
added='` + filepath.Join(dir, "mcp-added") + `'
case "$1 $2" in
  "mcp get") [ -f "$added" ] && exit 0; echo "No MCP server found with name: inout" >&2; exit 1 ;;
  "mcp add") : > "$added" ;;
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

var hookEvents = []string{"SessionStart", "UserPromptSubmit", "Notification", "PostToolUse", "Stop", "SessionEnd"}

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
	hooks := hooksOf(t, got)
	for _, e := range hookEvents {
		groups := hooks[e]
		if len(groups) < 2 {
			t.Fatalf("%s: %d groups, want the floatterm's and ours", e, len(groups))
		}
		if c := groups[len(groups)-2].Hooks[0].Command; c != floattermHook {
			t.Errorf("%s: the floatterm's entry is now %q", e, c)
		}
		last := groups[len(groups)-1]
		if len(last.Hooks) != 1 || last.Hooks[0] != (hookCommand{"command", ours, 5}) {
			t.Errorf("%s: last group %+v, want our hook", e, last)
		}
	}
	if hooks["Notification"][0].Matcher != "permission_prompt|idle_prompt" {
		t.Errorf("the notify hook changed: %+v", hooks["Notification"][0])
	}
	// The floatterm's entries keep their bytes and their order, and ours
	// goes at the end of each event's list.
	floatStop := "\"Stop\": [\n      {\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": \"\\\"/Users/a/.config/nvim/bin/floatterm-claude-hook\\\"\",\n            \"timeout\": 5\n          }\n        ]\n      },\n      {\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": \"\\\"/opt/x/inout\\\" hook\",\n            \"timeout\": 5\n          }\n        ]\n      }\n    ]"
	if !strings.Contains(got, floatStop) {
		t.Errorf("Stop isn't formatted as expected:\n%s", got)
	}
	if i, j := strings.Index(got, `"Notification"`), strings.Index(got, `"PostToolUse"`); i < 0 || j < i {
		t.Errorf("the events changed order:\n%s", got)
	}

	want := "Added inout hook for SessionStart.\nAdded inout hook for UserPromptSubmit.\nAdded inout hook for Notification.\n" +
		"Added inout hook for PostToolUse.\nAdded inout hook for Stop.\nAdded inout hook for SessionEnd.\nRegistered the inout MCP server.\n"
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
	// An inout hook from somewhere else is removed too: the command ends in inout" hook.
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
	want := "Removed inout hook for SessionStart.\nRemoved inout hook for UserPromptSubmit.\nRemoved inout hook for Notification.\n" +
		"Removed inout hook for PostToolUse.\nRemoved inout hook for Stop.\nRemoved inout hook for SessionEnd.\nRemoved the inout MCP server.\n"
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
	os.WriteFile(filepath.Join(s.dir, "mcp-added"), nil, 0o600)

	out, _ := s.run(t)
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
	if n := len(hooksOf(t, got)); n != 6 {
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
	os.Rename(s.settings, real)
	os.Symlink(real, s.settings)
	s.run(t)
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
