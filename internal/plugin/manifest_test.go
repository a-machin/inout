package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/AaronMachin/inout/internal/testprocs"
)

// TestMain keeps every test off A's live InOut and builds the fake plugin.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "inout-plugin-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("INOUT_CONFIG_DIR", filepath.Join(dir, "config"))
	os.Setenv("INOUT_STATE_DIR", filepath.Join(dir, "state"))
	os.Setenv("INOUT_SOCKET", "")
	os.Setenv("INOUT_TAB_ID", "")
	bin, err := testprocs.BuildFakePlugin(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	fakeBin = bin
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

const schemaObject = `{"type":"object"}`

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const tallyManifest = `
schema = 1
id = "tally"
name = "Tally"
version = "0.1.0"
description = "Counts Claude's turns on each tab"
api = 1

activation = ["event:claude/stop"]
permissions = ["tabs.read", "tabs.decorate", "claude.events", "claude.tools", "ui.notify"]

[run]
command = ["bin/tally", "serve"]

[build]
command = ["go", "build", "-o", "bin/tally", "."]

[[commands]]
id = "tally.reset"
title = "Tally: reset this tab"
when = "tab.claude"

[[keys]]
key = "prefix T"
command = "tally.reset"

[[decorations]]
slot = "tab.badge"

[[mcpTools]]
name = "tally_get"
description = "Turns on a tab"
inputSchema = "schemas/x.json"
`

func TestParseSpecExample(t *testing.T) {
	dir := writeFiles(t, map[string]string{ManifestFile: tallyManifest, "schemas/x.json": schemaObject})
	m, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "tally" || m.Name != "Tally" || m.Dir != dir {
		t.Errorf("id/name/dir = %q %q %q", m.ID, m.Name, m.Dir)
	}
	if got := strings.Join(m.Activation, ","); got != "event:claude/stop" {
		t.Errorf("activation = %q", got)
	}
	if len(m.Permissions) != 5 || m.Permissions[0] != "tabs.read" {
		t.Errorf("permissions = %v", m.Permissions)
	}
	if got := strings.Join(m.Run.Command, " "); got != "bin/tally serve" {
		t.Errorf("run = %q", got)
	}
	if len(m.Commands) != 1 || len(m.Commands[0].When) != 1 || m.Commands[0].When[0] != "tab.claude" {
		t.Errorf("commands = %+v", m.Commands)
	}
	if len(m.Keys) != 1 || m.Keys[0].Key != "prefix T" || m.Keys[0].Command != "tally.reset" {
		t.Errorf("keys = %+v", m.Keys)
	}
	if len(m.Decorations) != 1 || m.Decorations[0].Slot != "tab.badge" {
		t.Errorf("decorations = %+v", m.Decorations)
	}
	if len(m.MCPTools) != 1 || string(m.MCPTools[0].Schema) != schemaObject {
		t.Errorf("tools = %+v", m.MCPTools)
	}
}

func TestWhenAcceptsListAndString(t *testing.T) {
	body := tallyManifest + "\n[[commands]]\nid = \"tally.two\"\ntitle = \"Tally: two\"\nwhen = [\"tab.claude\", \"float\"]\n"
	dir := writeFiles(t, map[string]string{ManifestFile: body, "schemas/x.json": schemaObject})
	m, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(m.Commands[1].When, ","); got != "tab.claude,float" {
		t.Errorf("when = %q", got)
	}
}

const decisionsCorrected = `
schema = 1
id = "decisions"
name = "Decisions"
version = "0.1.0"
description = "Claude's questions and decisions in a pane, answered by number"
repository = "git@cssh.flashcloud.nz:amachin/inout-term-plugin-agent-decisions.git"
api = 1

activation = ["startup"]

permissions = [
  "tabs.read",
  "tabs.decorate",
  "claude.events",
  "claude.tools",
  "ui.notify",
]

[run]
command = ["bin/decisions-plugin", "serve"]

[[commands]]
id = "decisions.open"
title = "Decisions: show or hide the pane"
panel = "decisions"

[[commands]]
id = "decisions.send"
title = "Decisions: send answers to Claude"
when = "tab.claude"

[[keys]]
key = "prefix D"
command = "decisions.open"

[[keys]]
key = "ctrl+shift+d"
command = "decisions.open"

[[panels]]
id = "decisions"
title = "Decisions"
command = ["bin/decisions-plugin", "pane"]
dock = "right"
width = "40%"

[[decorations]]
slot = "tab.badge"

[[decorations]]
slot = "strip"

[[mcpTools]]
name = "decisions_add"
description = "Adds one decision to the decisions pane"
inputSchema = "schemas/decisions_add.json"

[[mcpTools]]
name = "decisions_list"
description = "Lists open, answered and parked decisions"
inputSchema = "schemas/decisions_list.json"

[[mcpTools]]
name = "decisions_answer"
description = "Records an answer given in chat"
inputSchema = "schemas/decisions_answer.json"

[[mcpTools]]
name = "decisions_update"
description = "Revises a decision already in the pane"
inputSchema = "schemas/decisions_update.json"

[[mcpTools]]
name = "decisions_session"
description = "Keeps the session's title, summary, plan and links"
inputSchema = "schemas/decisions_session.json"
`

func decisionsFiles(manifest string) map[string]string {
	files := map[string]string{ManifestFile: manifest}
	for _, n := range []string{"add", "list", "answer", "update", "session"} {
		files["schemas/decisions_"+n+".json"] = schemaObject
	}
	return files
}

func TestParseDecisionsDraft(t *testing.T) {
	m, err := Read(writeFiles(t, decisionsFiles(decisionsCorrected)))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Panels) != 1 || m.Panels[0].Dock != "right" || m.Panels[0].Width != "40%" {
		t.Errorf("panels = %+v", m.Panels)
	}
	if m.Commands[0].Panel != "decisions" {
		t.Errorf("command panel = %q", m.Commands[0].Panel)
	}

	// The research's draft put [run] above activation and permissions, which
	// TOML reads as keys of run.
	bad := strings.Replace(decisionsCorrected, "activation = [\"startup\"]\n", "", 1)
	bad = strings.Replace(bad, "[run]\n", "[run]\nactivation = [\"startup\"]\n", 1)
	_, err = Read(writeFiles(t, decisionsFiles(bad)))
	if err == nil || !strings.Contains(err.Error(), "run.activation") {
		t.Errorf("uncorrected draft error = %v, want run.activation named", err)
	}
}

func TestParseDefaults(t *testing.T) {
	body := tallyManifest + "\n[[panels]]\nid = \"tally\"\ntitle = \"Tally\"\ncommand = [\"bin/tally\", \"pane\"]\n"
	m, err := Read(writeFiles(t, map[string]string{ManifestFile: body, "schemas/x.json": schemaObject}))
	if err != nil {
		t.Fatal(err)
	}
	if m.Panels[0].Dock != "right" || m.Panels[0].Width != "40%" {
		t.Errorf("defaults = %q %q", m.Panels[0].Dock, m.Panels[0].Width)
	}
}

func TestParseRefuses(t *testing.T) {
	// Each case edits the tally manifest; the error must contain every word.
	cases := []struct {
		name  string
		edit  func(string) string
		words []string
	}{
		{"typo", func(s string) string { return s + "\npermisions = []\n" }, []string{"unknown field", "permisions"}},
		{"unknown schema", func(s string) string { return strings.Replace(s, "schema = 1", "schema = 2", 1) }, []string{"schema 2", "knows 1"}},
		{"upper id", func(s string) string { return strings.Replace(s, `id = "tally"`, `id = "Tally"`, 1) }, []string{"id", "Tally"}},
		{"digit id", func(s string) string { return strings.Replace(s, `id = "tally"`, `id = "9x"`, 1) }, []string{"id", "9x"}},
		{"long id", func(s string) string {
			return strings.Replace(s, `id = "tally"`, `id = "`+strings.Repeat("a", 33)+`"`, 1)
		}, []string{"id", strings.Repeat("a", 33)}},
		{"other plugin's command", func(s string) string {
			return strings.Replace(s, `command = "tally.reset"`, `command = "other.reset"`, 1)
		}, []string{"other.reset", "isn't its own"}},
		{"unknown panel", func(s string) string {
			return strings.Replace(s, `when = "tab.claude"`, `panel = "nope"`, 1)
		}, []string{"panel nope"}},
		{"duplicate command", func(s string) string {
			return s + "\n[[commands]]\nid = \"tally.reset\"\ntitle = \"Tally: again\"\n"
		}, []string{"tally.reset", "twice"}},
		{"duplicate tool", func(s string) string {
			return s + "\n[[mcpTools]]\nname = \"tally_get\"\ndescription = \"d\"\ninputSchema = \"schemas/x.json\"\n"
		}, []string{"tally_get", "twice"}},
		{"duplicate panel", func(s string) string {
			p := "\n[[panels]]\nid = \"tally\"\ntitle = \"T\"\ncommand = [\"bin/tally\"]\n"
			return s + p + p
		}, []string{"tally", "twice"}},
		{"tools without claude.tools", func(s string) string {
			return strings.Replace(s, `"claude.tools", `, "", 1)
		}, []string{"claude.tools"}},
		{"decorations without tabs.decorate", func(s string) string {
			return strings.Replace(s, `"tabs.decorate", `, "", 1)
		}, []string{"tabs.decorate"}},
		{"permission", func(s string) string {
			return strings.Replace(s, `"ui.notify"`, `"tabs.everything"`, 1)
		}, []string{"permission", "tabs.everything"}},
		{"slot", func(s string) string { return strings.Replace(s, `"tab.badge"`, `"title"`, 1) }, []string{"slot", "title"}},
		{"when expression", func(s string) string {
			return strings.Replace(s, `when = "tab.claude"`, `when = "tab.kind == 'claude'"`, 1)
		}, []string{"tab.kind == 'claude'"}},
		{"activation form", func(s string) string {
			return strings.Replace(s, `"event:claude/stop"`, `"onIdle"`, 1)
		}, []string{"activation", "onIdle"}},
		{"activation event", func(s string) string {
			return strings.Replace(s, `"event:claude/stop"`, `"event:tab/exploded"`, 1)
		}, []string{"activation", "tab/exploded"}},
		{"event activation without its permission", func(s string) string {
			return strings.Replace(s, `"claude.events", `, "", 1)
		}, []string{"event:claude/stop", "claude.events"}},
		{"key name", func(s string) string {
			return strings.Replace(s, `"prefix T"`, `"ctrl+banana"`, 1)
		}, []string{"key", "ctrl+banana"}},
		{"plain typing key", func(s string) string {
			return strings.Replace(s, `"prefix T"`, `"enter"`, 1)
		}, []string{`key "enter" is ordinary typing`, "ctrl, alt or cmd"}},
		{"letter", func(s string) string { return strings.Replace(s, `"prefix T"`, `"a"`, 1) }, []string{`key "a"`, "ordinary typing"}},
		{"shift only", func(s string) string { return strings.Replace(s, `"prefix T"`, `"shift+a"`, 1) }, []string{`key "shift+a"`, "ordinary typing"}},
		{"esc", func(s string) string { return strings.Replace(s, `"prefix T"`, `"esc"`, 1) }, []string{`key "esc"`, "ordinary typing"}},
		{"tab", func(s string) string { return strings.Replace(s, `"prefix T"`, `"tab"`, 1) }, []string{`key "tab"`, "ordinary typing"}},
		{"f-key", func(s string) string { return strings.Replace(s, `"prefix T"`, `"f5"`, 1) }, []string{`key "f5"`, "ordinary typing"}},
		{"ctrl+c", func(s string) string { return strings.Replace(s, `"prefix T"`, `"ctrl+c"`, 1) }, []string{`key "ctrl+c"`, "stops"}},
		{"meta only", func(s string) string { return strings.Replace(s, `"prefix T"`, `"meta+a"`, 1) }, []string{`key "meta+a"`, "ordinary typing"}},
		{"typing key with when", func(s string) string {
			return strings.Replace(s, "key = \"prefix T\"\n", "key = \"enter\"\nwhen = \"float\"\n", 1)
		}, []string{`key "enter"`, "ordinary typing"}},
		{"tool prefix", func(s string) string { return strings.Replace(s, `"tally_get"`, `"get"`, 1) }, []string{"get", "start with tally_"}},
		{"tool name characters", func(s string) string { return strings.Replace(s, `"tally_get"`, `"tally_Get.x"`, 1) }, []string{"tally_Get.x", "a-z, 0-9"}},
		{"tool name space", func(s string) string { return strings.Replace(s, `"tally_get"`, `"tally_get it"`, 1) }, []string{"tally_get it", "a-z, 0-9"}},
		{"tool name length", func(s string) string {
			return strings.Replace(s, `"tally_get"`, `"tally_`+strings.Repeat("x", 47)+`"`, 1)
		}, []string{"64"}},
		{"command id prefix", func(s string) string {
			s = strings.Replace(s, `id = "tally.reset"`, `id = "other.x"`, 1)
			return strings.Replace(s, `command = "tally.reset"`, `command = "other.x"`, 1)
		}, []string{"other.x", `must be "tally"`}},
		{"panel id prefix", func(s string) string {
			return s + "\n[[panels]]\nid = \"other.pane\"\ntitle = \"T\"\ncommand = [\"bin/tally\"]\n"
		}, []string{"other.pane", `must be "tally"`}},
		{"dock", func(s string) string {
			return s + "\n[[panels]]\nid = \"tally\"\ntitle = \"T\"\ncommand = [\"bin/tally\"]\ndock = \"left\"\n"
		}, []string{"dock", "left"}},
		{"width", func(s string) string {
			return s + "\n[[panels]]\nid = \"tally\"\ntitle = \"T\"\ncommand = [\"bin/tally\"]\nwidth = \"wide\"\n"
		}, []string{"width", "wide"}},
		{"no run", func(s string) string {
			return strings.Replace(s, `command = ["bin/tally", "serve"]`, "", 1)
		}, []string{"run.command"}},
		{"panel context for bad id", func(s string) string {
			return strings.Replace(s, `when = "tab.claude"`, `when = "panel.Bad.open"`, 1)
		}, []string{"panel.Bad.open"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := writeFiles(t, map[string]string{"schemas/x.json": schemaObject})
			_, err := Parse([]byte(c.edit(tallyManifest)), dir)
			if err == nil {
				t.Fatal("manifest accepted")
			}
			for _, w := range c.words {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not contain %q", err, w)
				}
			}
		})
	}
}

func TestParseSchemaFiles(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"missing":  {},
		"not json": {"schemas/x.json": "{nope"},
		"array":    {"schemas/x.json": `{"type":"array"}`},
		"no type":  {"schemas/x.json": `{}`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tallyManifest), writeFiles(t, files))
			if err == nil || !strings.Contains(err.Error(), "schemas/x.json") {
				t.Errorf("error = %v, want schemas/x.json named", err)
			}
		})
	}
}

func TestParseReadsSchemasThroughFS(t *testing.T) {
	files := fstest.MapFS{"schemas/x.json": {Data: []byte(schemaObject)}}
	m, err := ParseFS([]byte(tallyManifest), "", files)
	if err != nil {
		t.Fatal(err)
	}
	if string(m.MCPTools[0].Schema) != schemaObject {
		t.Errorf("schema = %s", m.MCPTools[0].Schema)
	}
}

func TestToolNamedLikeABuiltInPasses(t *testing.T) {
	body := strings.Replace(tallyManifest, `"tally_get"`, `"tally_whoami"`, 1)
	if _, err := Parse([]byte(body), writeFiles(t, map[string]string{"schemas/x.json": schemaObject})); err != nil {
		t.Errorf("tally_whoami refused: %v", err)
	}
}

func TestEventsMatchEventPermission(t *testing.T) {
	if len(Events) != 11 {
		t.Fatalf("Events = %v", Events)
	}
	for _, e := range Events {
		if EventPermission[e] == "" {
			t.Errorf("%s has no permission", e)
		}
	}
	if len(Permissions) != 11 || Permissions[0] != "tabs.read" || Permissions[10] != "ui.popup" {
		t.Errorf("Permissions = %v", Permissions)
	}
}

func TestValidContext(t *testing.T) {
	for _, c := range []string{"tab.claude", "tab.shell", "tab.needs-you", "float", "panel.tally.open", "panel.tally.focused", "panel.decisions.open"} {
		if !ValidContext(c) {
			t.Errorf("ValidContext(%q) = false", c)
		}
	}
	for _, c := range []string{"", "panel..open", "panel.Tally.open", "panel.tally.closed", "tab.kind == 'claude'", "tab"} {
		if ValidContext(c) {
			t.Errorf("ValidContext(%q) = true", c)
		}
	}
}

func TestArgv(t *testing.T) {
	m := &Manifest{Dir: "/plugins/tally"}
	for _, c := range []struct{ in, want []string }{
		{[]string{"bin/tally", "serve"}, []string{"/plugins/tally/bin/tally", "serve"}},
		{[]string{"go", "build"}, []string{"go", "build"}},
		{[]string{"/usr/bin/env", "x"}, []string{"/usr/bin/env", "x"}},
	} {
		if got := strings.Join(m.Argv(c.in), " "); got != strings.Join(c.want, " ") {
			t.Errorf("Argv(%v) = %q, want %q", c.in, got, c.want)
		}
	}
	if len(m.Argv(nil)) != 0 {
		t.Errorf("Argv(nil) = %v", m.Argv(nil))
	}
}

// TestTallyManifest checks the example plugin's own manifest against these
// rules, so the example never drifts from them.
func TestTallyManifest(t *testing.T) {
	m, err := Read("../../plugins/tally")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Permissions) != 9 {
		t.Errorf("permissions = %v, want all nine", m.Permissions)
	}
	if len(m.MCPTools) != 2 {
		t.Errorf("tools = %+v, want two", m.MCPTools)
	}
}

// TestDirectKeysWithAModifierPass: a direct key with ctrl, alt or cmd is
// taken, and a key after the prefix may be anything the keys setting takes.
func TestDirectKeysWithAModifierPass(t *testing.T) {
	for _, key := range []string{"ctrl+shift+y", "alt+f", "super+k", "ctrl+enter", "alt+shift+tab", "prefix T", "prefix enter", "prefix a"} {
		t.Run(key, func(t *testing.T) {
			body := strings.Replace(tallyManifest, `"prefix T"`, `"`+key+`"`, 1)
			if _, err := Parse([]byte(body), writeFiles(t, map[string]string{"schemas/x.json": schemaObject})); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// withInstructions is the tally manifest with an instructions path, which as
// a top-level key has to come before the first table ([run]).
func withInstructions(path string) string {
	return strings.Replace(tallyManifest, "\n[run]\n", "instructions = \""+path+"\"\n\n[run]\n", 1)
}

func TestInstructionsFileIsRead(t *testing.T) {
	dir := writeFiles(t, map[string]string{ManifestFile: withInstructions("instructions.md"), "schemas/x.json": schemaObject, "instructions.md": "Ask before you add.\n"})
	m, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.Instructions != "instructions.md" || m.InstructionsText != "Ask before you add.\n" {
		t.Errorf("instructions %q, text %q", m.Instructions, m.InstructionsText)
	}
}

func TestInstructionsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		path  string
		files map[string]string
		want  string
	}{
		"outside the folder": {"../x.md", nil, "instructions ../x.md must be a path inside the plugin's folder"},
		"over 8 KiB":         {"big.md", map[string]string{"big.md": strings.Repeat("a", 9<<10)}, "instructions big.md is over 8 KiB"},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{ManifestFile: withInstructions(c.path), "schemas/x.json": schemaObject}
			for k, v := range c.files {
				files[k] = v
			}
			_, err := Read(writeFiles(t, files))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %v, want it to contain %q", err, c.want)
			}
		})
	}
}

// TestLongestToolNamePasses: mcp__inout__ and the name fill 64 characters.
func TestLongestToolNamePasses(t *testing.T) {
	name := "tally_" + strings.Repeat("x", 64-len("mcp__inout__tally_"))
	body := strings.Replace(tallyManifest, `"tally_get"`, `"`+name+`"`, 1)
	if _, err := Parse([]byte(body), writeFiles(t, map[string]string{"schemas/x.json": schemaObject})); err != nil {
		t.Fatal(err)
	}
}

const hooksManifest = `
schema = 1
id = "hooky"
name = "Hooky"
version = "0.1.0"
api = 1
permissions = ["claude.hooks"]

[run]
command = ["bin/hooky"]

[[claudeHooks]]
event = "PreToolUse"
matcher = "AskUserQuestion"
command = ["bin/pre"]
timeout = 30

[[claudeHooks]]
event = "Stop"
command = ["bin/stop", "--quick"]
`

func TestParseClaudeHooks(t *testing.T) {
	m, err := Parse([]byte(hooksManifest), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want := []ClaudeHook{
		{Event: "PreToolUse", Matcher: "AskUserQuestion", Command: []string{"bin/pre"}, Timeout: 30},
		{Event: "Stop", Command: []string{"bin/stop", "--quick"}, Timeout: 10},
	}
	if !reflect.DeepEqual(m.ClaudeHooks, want) {
		t.Errorf("claudeHooks = %+v, want %+v", m.ClaudeHooks, want)
	}
}

func TestParseClaudeHooksRefuses(t *testing.T) {
	hook := func(extra string) string {
		return strings.Replace(hooksManifest, "[[claudeHooks]]\nevent = \"Stop\"", "[[claudeHooks]]\nevent = \"Stop\"\n"+extra, 1)
	}
	cases := []struct {
		name, manifest string
		words          []string
	}{
		{"timeout over 30", hook("timeout = 31"), []string{"timeout 31", "1 to 30"}},
		{"timeout negative", hook("timeout = -1"), []string{"timeout -1", "1 to 30"}},
		{"unknown event", strings.Replace(hooksManifest, `event = "Stop"`, `event = "Notification"`, 1), []string{"Notification", "PreToolUse, Stop, SessionStart"}},
		{"no command", strings.Replace(hooksManifest, `command = ["bin/stop", "--quick"]`, `command = []`, 1), []string{"claudeHooks", "command is missing"}},
		{"no permission", strings.Replace(hooksManifest, `permissions = ["claude.hooks"]`, `permissions = []`, 1), []string{"claudeHooks", "claude.hooks"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse([]byte(c.manifest), t.TempDir())
			if err == nil {
				t.Fatal("manifest accepted")
			}
			for _, w := range c.words {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q lacks %q", err, w)
				}
			}
		})
	}
}
