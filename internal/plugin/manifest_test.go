package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/AaronMachin/inout/internal/testprocs"
)

// TestMain keeps every test off A's live InOut and builds the fake plugin.
func TestMain(m *testing.M) {
	run := testprocs.Guard()
	dir := run.Dir
	os.Setenv("INOUT_CONFIG_DIR", filepath.Join(dir, "config"))
	os.Setenv("INOUT_STATE_DIR", filepath.Join(dir, "state"))
	os.Setenv("INOUT_SOCKET", "")
	os.Setenv("INOUT_TAB_ID", "")
	bin, err := testprocs.BuildFakePlugin(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		run.Exit(1)
	}
	fakeBin = bin
	run.Exit(m.Run())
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
repository = "git@git.example.com:amachin/inout-term-plugin-agent-decisions.git"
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

// A panel docked "below" is drawn under a session's terminal, and takes no
// width: its height is what it asks for.
func TestParseDockBelow(t *testing.T) {
	body := tallyManifest + "\n[[panels]]\nid = \"tally\"\ntitle = \"Tally\"\ncommand = [\"bin/tally\", \"pane\"]\ndock = \"below\"\nperWindow = true\n"
	m, err := Read(writeFiles(t, map[string]string{ManifestFile: body, "schemas/x.json": schemaObject}))
	if err != nil {
		t.Fatal(err)
	}
	if m.Panels[0].Dock != "below" {
		t.Errorf("dock = %q, want below", m.Panels[0].Dock)
	}
	noWindow := strings.Replace(body, "perWindow = true\n", "", 1)
	if _, err := Read(writeFiles(t, map[string]string{ManifestFile: noWindow, "schemas/x.json": schemaObject})); err == nil || !strings.Contains(err.Error(), "perWindow") {
		t.Errorf("a below panel without perWindow gave %v, want an error naming perWindow", err)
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
		{"made for a newer InOut", func(s string) string { return strings.Replace(s, "api = 1", "api = 2", 1) + "\nhums = true\n" }, []string{"needs a newer InOut", "2", "1"}},
		{"unknown schema", func(s string) string { return strings.Replace(s, "schema = 1", "schema = 2", 1) }, []string{"schema 2", "knows 1"}},
		{"upper id", func(s string) string { return strings.Replace(s, `id = "tally"`, `id = "Tally"`, 1) }, []string{"id", "Tally"}},
		{"digit id", func(s string) string { return strings.Replace(s, `id = "tally"`, `id = "9x"`, 1) }, []string{"id", "9x"}},
		{"long id", func(s string) string {
			return strings.Replace(s, `id = "tally"`, `id = "`+strings.Repeat("a", 33)+`"`, 1)
		}, []string{"id", strings.Repeat("a", 33)}},
		{"other plugin's command", func(s string) string {
			return strings.Replace(s, `command = "tally.reset"`, `command = "other.reset"`, 1)
		}, []string{"other.reset", "isn't its own"}},
		{"agents on a panel's command", func(s string) string {
			return strings.Replace(s, `when = "tab.claude"`, `panel = "tally"
agents = true`, 1) + "\n[[panels]]\nid = \"tally\"\ntitle = \"T\"\ncommand = [\"bin/tally\"]\n"
		}, []string{"agents is for"}},
		{"long agentsText", func(s string) string {
			return strings.Replace(s, `when = "tab.claude"`, `agentsText = "`+strings.Repeat("a", 31)+`"`, 1)
		}, []string{"agentsText", "at most 30"}},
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
		}, []string{"dock", "left", "below"}},
		{"width", func(s string) string {
			return s + "\n[[panels]]\nid = \"tally\"\ntitle = \"T\"\ncommand = [\"bin/tally\"]\nwidth = \"wide\"\n"
		}, []string{"width", "wide"}},
		{"no run", func(s string) string {
			return strings.Replace(s, `command = ["bin/tally", "serve"]`, "", 1)
		}, []string{"run.command"}},
		{"panel context for bad id", func(s string) string {
			return strings.Replace(s, `when = "tab.claude"`, `when = "panel.Bad.open"`, 1)
		}, []string{"panel.Bad.open"}},
		{"space kind unknown", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally.peek\"\ntitle = \"Tally\"\nkind = \"drawer\"\ncommand = [\"bin/tally\", \"peek\"]\n"
		}, []string{`space "tally.peek"`, `kind "drawer" must be "space", "popover" or "tab"`}},
		{"popover width high", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally.peek\"\ntitle = \"Tally\"\nkind = \"popover\"\nwidth = 300\nheight = 8\ncommand = [\"bin/tally\", \"peek\"]\n"
		}, []string{`space "tally.peek"`, `width 300: must be 20 to 200`}},
		{"popover width low", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally.peek\"\ntitle = \"Tally\"\nkind = \"popover\"\nwidth = 19\nheight = 8\ncommand = [\"bin/tally\", \"peek\"]\n"
		}, []string{`width 19: must be 20 to 200`}},
		{"popover height low", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally.peek\"\ntitle = \"Tally\"\nkind = \"popover\"\nwidth = 40\nheight = 2\ncommand = [\"bin/tally\", \"peek\"]\n"
		}, []string{`height 2: must be 3 to 60`}},
		{"popover height high", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally.peek\"\ntitle = \"Tally\"\nkind = \"popover\"\nwidth = 40\nheight = 61\ncommand = [\"bin/tally\", \"peek\"]\n"
		}, []string{`height 61: must be 3 to 60`}},
		{"popover without height", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally.peek\"\ntitle = \"Tally\"\nkind = \"popover\"\nwidth = 40\ncommand = [\"bin/tally\", \"peek\"]\n"
		}, []string{`a popover needs width and height`}},
		{"popover without width", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally.peek\"\ntitle = \"Tally\"\nkind = \"popover\"\nheight = 8\ncommand = [\"bin/tally\", \"peek\"]\n"
		}, []string{`a popover needs width and height`}},
		{"space with width", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally.peek\"\ntitle = \"Tally\"\nicon = \"t\"\nwidth = 40\ncommand = [\"bin/tally\", \"peek\"]\n"
		}, []string{`space "tally.peek"`, `width and height are only for a popover`}},
		{"explicit space with height", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally.peek\"\ntitle = \"Tally\"\nkind = \"space\"\nicon = \"t\"\nheight = 8\ncommand = [\"bin/tally\", \"peek\"]\n"
		}, []string{`width and height are only for a popover`}},
		{"plain space without icon", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally.peek\"\ntitle = \"Tally\"\ncommand = [\"bin/tally\", \"peek\"]\n"
		}, []string{`space "tally.peek"`, `icon`, `one printable character`}},
		{"space icon two wide", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally\"\ntitle = \"T\"\nicon = \"ab\"\ncommand = [\"bin/tally\"]\n"
		}, []string{"space \"tally\"", "icon \"ab\"", "one printable character"}},
		{"space icon empty", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally\"\ntitle = \"T\"\ncommand = [\"bin/tally\"]\n"
		}, []string{"space \"tally\"", "icon", "one printable character"}},
		{"space icon two emoji", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally\"\ntitle = \"T\"\nicon = \"📌📌\"\ncommand = [\"bin/tally\"]\n"
		}, []string{"space \"tally\"", "icon", "one printable character"}},
		{"space icon a control character", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally\"\ntitle = \"T\"\nicon = \"\\u0007\"\ncommand = [\"bin/tally\"]\n"
		}, []string{"space \"tally\"", "icon", "one printable character"}},
		{"space title long", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally\"\ntitle = \"" + strings.Repeat("a", 21) + "\"\nicon = \"t\"\ncommand = [\"bin/tally\"]\n"
		}, []string{"space \"tally\"", "title", "20 characters"}},
		{"space no command", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally\"\ntitle = \"T\"\nicon = \"t\"\n"
		}, []string{"space \"tally\"", "command is missing"}},
		{"space id prefix", func(s string) string {
			return s + "\n[[spaces]]\nid = \"other\"\ntitle = \"T\"\nicon = \"t\"\ncommand = [\"bin/tally\"]\n"
		}, []string{"space id \"other\"", `must be "tally"`}},
		{"space and panel share an id", func(s string) string {
			return s + "\n[[panels]]\nid = \"tally\"\ntitle = \"T\"\ncommand = [\"bin/tally\"]\n\n[[spaces]]\nid = \"tally\"\ntitle = \"T\"\nicon = \"t\"\ncommand = [\"bin/tally\"]\n"
		}, []string{"tally", "twice"}},
		{"list and space share an id", func(s string) string {
			return s + "\n[[spaces]]\nid = \"tally.x\"\ntitle = \"T\"\nicon = \"t\"\ncommand = [\"bin/tally\"]\n\n[[lists]]\nid = \"tally.x\"\ntitle = \"T\"\n"
		}, []string{"tally.x", "twice"}},
		{"list id prefix", func(s string) string {
			return s + "\n[[lists]]\nid = \"other.x\"\ntitle = \"T\"\n"
		}, []string{"list id \"other.x\"", `must be "tally"`}},
		{"list key enter", func(s string) string {
			return s + "\n[[lists]]\nid = \"tally\"\ntitle = \"T\"\n\n[[lists.keys]]\nkey = \"enter\"\nlabel = \"Go\"\n"
		}, []string{"list \"tally\"", "key \"enter\""}},
		{"list mark_key not a key", func(s string) string {
			return s + "\n[[lists]]\nid = \"tally\"\ntitle = \"T\"\nmark_key = \"p\"\n\n[[lists.keys]]\nkey = \"d\"\nlabel = \"Go\"\n"
		}, []string{"list \"tally\"", "mark_key \"p\"", "keys"}},
		{"list group without id", func(s string) string {
			return s + "\n[[lists]]\nid = \"tally\"\ntitle = \"T\"\ngroups = [{ label = \"URLs\" }]\n"
		}, []string{"list \"tally\"", "group", "id"}},
		{"list group without label", func(s string) string {
			return s + "\n[[lists]]\nid = \"tally\"\ntitle = \"T\"\ngroups = [{ id = \"urls\" }]\n"
		}, []string{"list \"tally\"", "group \"urls\"", "label"}},
		{"list group twice", func(s string) string {
			return s + "\n[[lists]]\nid = \"tally\"\ntitle = \"T\"\ngroups = [{ id = \"urls\", label = \"A\" }, { id = \"urls\", label = \"B\" }]\n"
		}, []string{"list \"tally\"", "group \"urls\"", "twice"}},
		{"filter list with a typing key", func(s string) string {
			return s + "\n[[lists]]\nid = \"tally\"\ntitle = \"T\"\nfilter = true\n\n[[lists.keys]]\nkey = \"p\"\nlabel = \"Go\"\n"
		}, []string{"list \"tally\"", "key \"p\"", "filter"}},
		{"filter list with space", func(s string) string {
			return s + "\n[[lists]]\nid = \"tally\"\ntitle = \"T\"\nfilter = true\n\n[[lists.keys]]\nkey = \"space\"\nlabel = \"Go\"\n"
		}, []string{"list \"tally\"", "key \"space\"", "filter"}},
		{"filter list with backspace", func(s string) string {
			return s + "\n[[lists]]\nid = \"tally\"\ntitle = \"T\"\nfilter = true\n\n[[lists.keys]]\nkey = \"backspace\"\nlabel = \"Go\"\n"
		}, []string{"list \"tally\"", "key \"backspace\"", "filter"}},
		{"filter list with ctrl+w", func(s string) string {
			return s + "\n[[lists]]\nid = \"tally\"\ntitle = \"T\"\nfilter = true\n\n[[lists.keys]]\nkey = \"ctrl+w\"\nlabel = \"Go\"\n"
		}, []string{"list \"tally\"", "key \"ctrl+w\"", "filter"}},
		{"filter list with tab", func(s string) string {
			return s + "\n[[lists]]\nid = \"tally\"\ntitle = \"T\"\nfilter = true\ngroups = [{ id = \"a\", label = \"A\" }]\n\n[[lists.keys]]\nkey = \"tab\"\nlabel = \"Go\"\n"
		}, []string{"list \"tally\"", "key \"tab\"", "groups"}},
		{"command with panel and space", func(s string) string {
			return strings.Replace(s, `when = "tab.claude"`, `panel = "tally"`+"\nspace = \"tally.s\"", 1) +
				"\n[[panels]]\nid = \"tally\"\ntitle = \"T\"\ncommand = [\"bin/tally\"]\n\n[[spaces]]\nid = \"tally.s\"\ntitle = \"T\"\nicon = \"t\"\ncommand = [\"bin/tally\"]\n"
		}, []string{"command \"tally.reset\"", "one of panel, space and list"}},
		{"typed on a panel command", func(s string) string {
			return strings.Replace(s, `when = "tab.claude"`, `panel = "tally"`+"\ntyped = \"Ask\"", 1) +
				"\n[[panels]]\nid = \"tally\"\ntitle = \"T\"\ncommand = [\"bin/tally\"]\n"
		}, []string{"command \"tally.reset\"", "typed", "panel, space or list"}},
		{"typed long", func(s string) string {
			return strings.Replace(s, `when = "tab.claude"`, `typed = "`+strings.Repeat("a", 31)+`"`, 1)
		}, []string{"command \"tally.reset\"", "typed", "30 characters"}},
		{"typed two lines", func(s string) string {
			return strings.Replace(s, `when = "tab.claude"`, `typed = "a\nb"`, 1)
		}, []string{"command \"tally.reset\"", "typed", "one line"}},
		{"command names another space", func(s string) string {
			return strings.Replace(s, `when = "tab.claude"`, `space = "nope"`, 1)
		}, []string{"command \"tally.reset\"", "space nope"}},
		{"command names another list", func(s string) string {
			return strings.Replace(s, `when = "tab.claude"`, `list = "nope"`, 1)
		}, []string{"command \"tally.reset\"", "list nope"}},
		{"key group", func(s string) string {
			return strings.Replace(s, "key = \"prefix T\"\n", "key = \"prefix T\"\ngroup = \"Other\"\n", 1)
		}, []string{`key "prefix T"`, `group "Other"`, "Global, Project, Session, View"}},
		{"key label too long", func(s string) string {
			return strings.Replace(s, "key = \"prefix T\"\n", "key = \"prefix T\"\nlabel = \"reset every tally\"\n", 1)
		}, []string{`key "prefix T"`, "label", "16 characters"}},
		{"key label two lines", func(s string) string {
			return strings.Replace(s, "key = \"prefix T\"\n", "key = \"prefix T\"\nlabel = \"re\\nset\"\n", 1)
		}, []string{`key "prefix T"`, "label", "one line"}},
		{"selection label too long", func(s string) string {
			return s + "\n[[selections]]\nkey = \"Y\"\ncommand = \"tally.reset\"\nlabel = \"add it to the notes\"\n"
		}, []string{`selection key "Y"`, "label", "16 characters"}},
		{"bar ctrl key", func(s string) string { return strings.Replace(s, `"prefix T"`, `"bar ctrl+a"`, 1) }, []string{`key "bar ctrl+a"`, "one character"}},
		{"selection key taken", func(s string) string {
			return s + "\n[[selections]]\nkey = \"y\"\ncommand = \"tally.reset\"\n"
		}, []string{`selection key "y"`, "copy mode"}},
		{"selection key a find", func(s string) string {
			return s + "\n[[selections]]\nkey = \"f\"\ncommand = \"tally.reset\"\n"
		}, []string{`selection key "f"`, "copy mode"}},
		{"selection key not a character", func(s string) string {
			return s + "\n[[selections]]\nkey = \"ctrl+y\"\ncommand = \"tally.reset\"\n"
		}, []string{`selection key "ctrl+y"`, "one character"}},
		{"selection command not its own", func(s string) string {
			return s + "\n[[selections]]\nkey = \"Y\"\ncommand = \"other.x\"\n"
		}, []string{`selection key "Y"`, "other.x", "isn't its own"}},
		{"selection key twice", func(s string) string {
			sel := "\n[[selections]]\nkey = \"Y\"\ncommand = \"tally.reset\"\n"
			return s + sel + sel
		}, []string{`selection key "Y"`, "twice"}},
		{"choice with one choice", func(s string) string {
			return s + "\n[[settings]]\nkey = \"model\"\ntitle = \"Model\"\ntype = \"choice\"\nchoices = [\"haiku\"]\ndefault = \"haiku\"\n"
		}, []string{`setting "model"`, "two choices"}},
		{"number min equals max", func(s string) string {
			return s + "\n[[settings]]\nkey = \"hours\"\ntitle = \"Hours\"\ntype = \"number\"\nmin = 5\nmax = 5\ndefault = 5\n"
		}, []string{`setting "hours"`, "min 5", "max 5"}},
		{"setting key", func(s string) string {
			return s + "\n[[settings]]\nkey = \"ask-hours\"\ntitle = \"Hours\"\ntype = \"bool\"\n"
		}, []string{`setting "ask-hours"`, "letters and digits"}},
		{"setting type", func(s string) string {
			return s + "\n[[settings]]\nkey = \"x\"\ntitle = \"X\"\ntype = \"colour\"\n"
		}, []string{`setting "x"`, `type "colour"`, "bool, choice, number, text"}},
		{"setting twice", func(s string) string {
			set := "\n[[settings]]\nkey = \"x\"\ntitle = \"X\"\ntype = \"bool\"\n"
			return s + set + set
		}, []string{`setting "x"`, "twice"}},
		{"setting no title", func(s string) string {
			return s + "\n[[settings]]\nkey = \"x\"\ntype = \"bool\"\n"
		}, []string{`setting "x"`, "title is missing"}},
		{"bool default a string", func(s string) string {
			return s + "\n[[settings]]\nkey = \"x\"\ntitle = \"X\"\ntype = \"bool\"\ndefault = \"yes\"\n"
		}, []string{`setting "x"`, "default", "bool"}},
		{"number default out of range", func(s string) string {
			return s + "\n[[settings]]\nkey = \"x\"\ntitle = \"X\"\ntype = \"number\"\nmin = 1\nmax = 5\ndefault = 9\n"
		}, []string{`setting "x"`, "default 9", "1 to 5"}},
		{"choice default not a choice", func(s string) string {
			return s + "\n[[settings]]\nkey = \"x\"\ntitle = \"X\"\ntype = \"choice\"\nchoices = [\"a\", \"b\"]\ndefault = \"c\"\n"
		}, []string{`setting "x"`, `default "c"`}},
		{"text default a number", func(s string) string {
			return s + "\n[[settings]]\nkey = \"x\"\ntitle = \"X\"\ntype = \"text\"\ndefault = 3\n"
		}, []string{`setting "x"`, "default", "text"}},
		{"label slot without tabs.decorate", func(s string) string {
			s = strings.Replace(s, `"tabs.decorate", `, "", 1)
			return strings.Replace(s, `slot = "tab.badge"`, `slot = "tab.label"`, 1)
		}, []string{"tabs.decorate"}},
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
	if len(Events) != 13 {
		t.Fatalf("Events = %v", Events)
	}
	for _, e := range Events {
		if EventPermission[e] == "" && e != "theme/changed" {
			t.Errorf("%s has no permission", e)
		}
	}
	if len(Permissions) != 12 || Permissions[0] != "tabs.read" || Permissions[11] != "ui.popup" || !slices.Contains(Permissions, "tabs.type") {
		t.Errorf("Permissions = %v", Permissions)
	}
}

func TestValidContext(t *testing.T) {
	for _, c := range []string{"tab.claude", "tab.shell", "tab.needs-you", "tab.mine", "float", "panel.tally.open", "panel.tally.focused", "panel.decisions.open"} {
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

// A key's group is one of the prefix menu's, or a name from before it had
// levels.
func TestKeyGroupsLoad(t *testing.T) {
	for group, ok := range map[string]bool{"Global": true, "Project": true, "Session": true, "View": true, "Tabs": true, "Claude": true, "Nope": false, "Plugins": false} {
		body := strings.Replace(tallyManifest, "key = \"prefix T\"\n", "key = \"prefix T\"\ngroup = \""+group+"\"\n", 1)
		_, err := Parse([]byte(body), writeFiles(t, map[string]string{"schemas/x.json": schemaObject}))
		if (err == nil) != ok {
			t.Errorf("group %q: error %v", group, err)
		}
	}
}

// A manifest may have a key's modifiers in any order, and cmd for super: they
// are read as a key press is named, so every later comparison finds them.
func TestKeysAreReadInTheDecodersOrder(t *testing.T) {
	for in, want := range map[string]string{"shift+ctrl+y": "ctrl+shift+y", "cmd+k": "super+k", "prefix shift+alt+y": "prefix alt+shift+y", "shift+cmd+k": "shift+super+k"} {
		body := strings.Replace(tallyManifest, `"prefix T"`, `"`+in+`"`, 1)
		m, err := Parse([]byte(body), writeFiles(t, map[string]string{"schemas/x.json": schemaObject}))
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if m.Keys[0].Key != want {
			t.Errorf("%s is read as %q, want %q", in, m.Keys[0].Key, want)
		}
	}
	m, err := Parse([]byte(strings.NewReplacer(`mark_key = "d"`, `mark_key = "cmd+d"`, `key = "d"`, `key = "cmd+d"`).Replace(jotManifest)), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if l := m.Lists[0]; l.Keys[0].Key != "super+d" || l.MarkKey != "super+d" {
		t.Errorf("a list's keys are read as %+v", l)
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

// jotManifest has one of each of spaces, lists, selections and settings, a
// key in a group, a key in the tab bar InOut used to have (which is left
// out of Keys) and the label slot.
const jotManifest = `
schema = 1
id = "jot"
name = "Jot"
version = "0.1.0"
api = 1
permissions = ["tabs.decorate", "tabs.type"]

[run]
command = ["bin/jot"]

[[commands]]
id = "jot.open"
title = "Notes for this tab"
space = "jot"

[[commands]]
id = "jot.pick"
title = "Notes picker"
list = "jot.picker"

[[commands]]
id = "jot.add"
title = "Add selection"

[[commands]]
id = "jot.keep"
title = "Keep this"
when = "tab.mine"

[[keys]]
key = "prefix e"
command = "jot.open"
group = "View"

[[keys]]
key = "bar p"
command = "jot.keep"
label = "keep"

[[spaces]]
id = "jot"
title = "Notes"
icon = "✎"
command = ["bin/jot", "edit"]

[[lists]]
id = "jot.picker"
title = "Notes"
empty = "No notes yet"
mark_key = "d"

[[lists.keys]]
key = "d"
label = "delete"
stay = true

[[lists.keys]]
key = "o"
label = "open"

[[selections]]
key = "Y"
command = "jot.add"
label = "add to notes"

[[settings]]
key = "record"
title = "Claude's record"
about = "Keeps a record of each session."
type = "bool"
default = true

[[settings]]
key = "model"
title = "Record model"
type = "choice"
choices = ["haiku", "sonnet"]
default = "haiku"

[[settings]]
key = "askHours"
title = "Asks close after"
type = "number"
min = 1
max = 24
default = 4

[[settings]]
key = "claude"
title = "Claude program"
type = "text"

[[decorations]]
slot = "tab.label"
`

func TestManifestSpacesListsSelectionsSettings(t *testing.T) {
	m, err := Parse([]byte(jotManifest), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wantCommands := []Command{
		{ID: "jot.open", Title: "Notes for this tab", Space: "jot"},
		{ID: "jot.pick", Title: "Notes picker", List: "jot.picker"},
		{ID: "jot.add", Title: "Add selection"},
		{ID: "jot.keep", Title: "Keep this", When: When{"tab.mine"}},
	}
	if !reflect.DeepEqual(m.Commands, wantCommands) {
		t.Errorf("commands = %+v\nwant %+v", m.Commands, wantCommands)
	}
	wantKeys := []Key{{Key: "prefix e", Command: "jot.open", Group: "View"}}
	if !reflect.DeepEqual(m.Keys, wantKeys) {
		t.Errorf("keys = %+v", m.Keys)
	}
	if want := []Space{{ID: "jot", Title: "Notes", Icon: "✎", Command: []string{"bin/jot", "edit"}}}; !reflect.DeepEqual(m.Spaces, want) {
		t.Errorf("spaces = %+v", m.Spaces)
	}
	wantLists := []List{{ID: "jot.picker", Title: "Notes", Empty: "No notes yet", MarkKey: "d",
		Keys: []ListKey{{Key: "d", Label: "delete", Stay: true}, {Key: "o", Label: "open"}}}}
	if !reflect.DeepEqual(m.Lists, wantLists) {
		t.Errorf("lists = %+v", m.Lists)
	}
	if want := []Selection{{Key: "Y", Command: "jot.add", Label: "add to notes"}}; !reflect.DeepEqual(m.Selections, want) {
		t.Errorf("selections = %+v", m.Selections)
	}
	wantSettings := []Setting{
		{Key: "record", Title: "Claude's record", About: "Keeps a record of each session.", Type: "bool", Default: true},
		{Key: "model", Title: "Record model", Type: "choice", Choices: []string{"haiku", "sonnet"}, Default: "haiku"},
		{Key: "askHours", Title: "Asks close after", Type: "number", Min: 1, Max: 24, Default: int64(4)},
		{Key: "claude", Title: "Claude program", Type: "text"},
	}
	if !reflect.DeepEqual(m.Settings, wantSettings) {
		t.Errorf("settings = %+v\nwant %+v", m.Settings, wantSettings)
	}
	if len(m.Decorations) != 1 || m.Decorations[0].Slot != "tab.label" {
		t.Errorf("decorations = %+v", m.Decorations)
	}
}

// TestSpaceIconsPass: an icon is one character one or two columns wide,
// emoji included, like InOut's own ⌗ and 📌.
func TestSpaceIconsPass(t *testing.T) {
	for _, icon := range []string{"⌗", "📌", "✎", "✳", "n", "❤️"} {
		t.Run(icon, func(t *testing.T) {
			body := tallyManifest + "\n[[spaces]]\nid = \"tally\"\ntitle = \"T\"\nicon = \"" + icon + "\"\ncommand = [\"bin/tally\"]\n"
			if _, err := Parse([]byte(body), writeFiles(t, map[string]string{"schemas/x.json": schemaObject})); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestPopoverPasses: a popover has a width and height instead of an icon.
func TestPopoverPasses(t *testing.T) {
	body := tallyManifest + "\n[[spaces]]\nid = \"tally.peek\"\ntitle = \"Tally\"\nkind = \"popover\"\nwidth = 40\nheight = 8\ncommand = [\"bin/tally\", \"peek\"]\n"
	m, err := Parse([]byte(body), writeFiles(t, map[string]string{"schemas/x.json": schemaObject}))
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, s := range m.Spaces {
		if s.ID != "tally.peek" {
			continue
		}
		found = true
		if s.Kind != "popover" || s.Width != 40 || s.Height != 8 || !s.Popover() {
			t.Errorf("space = %+v, Popover() = %v", s, s.Popover())
		}
	}
	if !found {
		t.Fatalf("tally.peek not in %+v", m.Spaces)
	}
}

// TestTallyManifestParses: the real plugins/tally manifest is valid and
// declares the test popover, opened by ctrl+shift+l.
func TestTallyManifestParses(t *testing.T) {
	m, err := Read(filepath.Join("..", "..", "plugins", "tally"))
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, s := range m.Spaces {
		if s.ID != "tally.peek" {
			continue
		}
		found = true
		if !s.Popover() || s.Width != 40 || s.Height != 8 {
			t.Errorf("tally.peek = %+v, want a 40 x 8 popover", s)
		}
	}
	if !found {
		t.Fatalf("tally.peek not in %+v", m.Spaces)
	}
	var keyed bool
	for _, k := range m.Keys {
		if k.Key == "ctrl+alt+y" && k.Command == "tally.peek" {
			keyed = true
		}
	}
	if !keyed {
		t.Errorf("no ctrl+alt+y key for tally.peek in %+v", m.Keys)
	}
}

// A tab of a float says which float, and has an icon and no size.
func TestSpaceTabKind(t *testing.T) {
	const ok = "kind = \"tab\"\nscope = \"global\"\nicon = \"◆\"\n"
	for body, want := range map[string]string{
		ok: "",
		"kind = \"tab\"\nscope = \"project\"\nicon = \"◆\"\n":              "",
		"kind = \"tab\"\nicon = \"◆\"\n":                                   "scope",
		"kind = \"tab\"\nscope = \"here\"\nicon = \"◆\"\n":                 "scope",
		"kind = \"tab\"\nscope = \"global\"\n":                             "icon",
		ok + "width = 40\nheight = 8\n":                                    "width and height",
		"scope = \"global\"\nicon = \"◆\"\n":                               "only for a tab",
		"kind = \"popover\"\nscope = \"global\"\nwidth = 40\nheight = 8\n": "only for a tab",
	} {
		_, err := Parse([]byte(tallyManifest+"\n[[spaces]]\nid = \"tally.all\"\ntitle = \"T\"\n"+body+"command = [\"bin/tally\"]\n"),
			writeFiles(t, map[string]string{"schemas/x.json": schemaObject}))
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

func TestParseListFilterAndGroups(t *testing.T) {
	src := strings.Replace(jotManifest, `mark_key = "d"`, "mark_key = \"ctrl+p\"\nfilter = true\ngroups = [{ id = \"urls\", label = \"URLs\" }, { id = \"files\", label = \"Files\" }]", 1)
	src = strings.Replace(src, `key = "d"`, `key = "ctrl+p"`, 1)
	src = strings.Replace(src, `key = "o"`, `key = "ctrl+o"`, 1)
	m, err := Parse([]byte(src), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l := m.Lists[0]
	if !l.Filter || len(l.Groups) != 2 || l.Groups[0] != (ListGroup{ID: "urls", Label: "URLs"}) || l.Groups[1].ID != "files" || l.MarkKey != "ctrl+p" {
		t.Fatalf("%+v", l)
	}
}

// ctrl+p is a move key, so only a list that filters may take it.
func TestParseCtrlPOnlyInAFilterList(t *testing.T) {
	src := strings.Replace(jotManifest, `mark_key = "d"`, `mark_key = "ctrl+p"`, 1)
	src = strings.Replace(src, `key = "d"`, `key = "ctrl+p"`, 1)
	if _, err := Parse([]byte(src), t.TempDir()); err == nil || !strings.Contains(err.Error(), `"ctrl+p"`) {
		t.Fatalf("ctrl+p in a list that doesn't filter: %v", err)
	}
	src = strings.Replace(src, `mark_key = "ctrl+p"`, "mark_key = \"ctrl+p\"\nfilter = true", 1)
	src = strings.Replace(src, `key = "o"`, `key = "ctrl+o"`, 1)
	if _, err := Parse([]byte(src), t.TempDir()); err != nil {
		t.Fatalf("ctrl+p in a list that filters: %v", err)
	}
}
