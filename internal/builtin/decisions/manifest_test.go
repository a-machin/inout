package decisions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

type (
	manifestCommand struct{ ID, Title, Panel, Space string }
	manifestKey     struct{ Key, Command, Group string }
	manifestSpace   struct {
		ID, Title, Icon, Kind, Scope string
		Command                      []string
	}
)

type manifest struct {
	Schema       int
	ID           string
	Name         string
	Description  string
	API          int
	Activation   []string
	Permissions  []string
	Instructions string
	Run          struct{ Command []string }
	Build        struct{ Command []string }
	Commands     []manifestCommand
	Keys         []manifestKey
	Panels       []struct {
		ID, Title string
		Command   []string
		PerWindow bool
		Dock      string
	}
	Spaces      []manifestSpace
	Decorations []struct{ Slot string }
	ClaudeHooks []struct {
		Event, Matcher string
		Command        []string
		Timeout        int
	}
	McpTools []struct {
		Name        string
		InputSchema string
		Description string
	}
}

func TestManifest(t *testing.T) {
	var m manifest
	if _, err := toml.DecodeFile("inout-plugin.toml", &m); err != nil {
		t.Fatal(err)
	}
	eq := func(what string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}
	eq("schema", m.Schema, 1)
	eq("id", m.ID, "decisions")
	eq("name", m.Name, "Decisions")
	eq("description", m.Description, "Claude's questions and decisions for you to answer")
	if strings.Contains(m.Description, "pane") {
		t.Errorf("description %q still mentions the pane", m.Description)
	}
	eq("api", m.API, 1)
	eq("activation", m.Activation, []string{"startup"})
	eq("permissions", m.Permissions, []string{"tabs.read", "tabs.write", "tabs.decorate", "claude.events", "claude.tools", "claude.deliver", "claude.hooks", "ui.notify"})
	eq("instructions", m.Instructions, "instructions.md")
	// InOut runs a built-in as itself, so there is nothing to run or build.
	eq("run", len(m.Run.Command), 0)
	eq("build", len(m.Build.Command), 0)
	eq("panels", len(m.Panels), 2)
	eq("panel id", m.Panels[0].ID, "decisions")
	eq("panel title", m.Panels[0].Title, "Decisions")
	eq("panel command", m.Panels[0].Command, []string{"pane"})
	eq("panel perWindow", m.Panels[0].PerWindow, true)
	eq("strip id", m.Panels[1].ID, "decisions.strip")
	eq("strip command", m.Panels[1].Command, []string{"pane", "strip"})
	eq("strip dock", m.Panels[1].Dock, "below")
	eq("strip perWindow", m.Panels[1].PerWindow, true)
	var slots []string
	for _, d := range m.Decorations {
		slots = append(slots, d.Slot)
	}
	eq("decorations", slots, []string{"tab.badge", "strip", "topbar"})

	type hookEntry struct {
		Event, Matcher string
		Command        []string
		Timeout        int
	}
	var hooks []hookEntry
	for _, h := range m.ClaudeHooks {
		hooks = append(hooks, hookEntry(h))
	}
	own := []string{"hook"}
	eq("claudeHooks", hooks, []hookEntry{
		{"PreToolUse", "AskUserQuestion", own, 5},
		{"Stop", "", own, 5},
		{"SessionStart", "", own, 5},
	})

	for _, tool := range m.McpTools {
		raw, err := os.ReadFile(filepath.FromSlash(tool.InputSchema))
		if err != nil {
			t.Errorf("tool %s: %v", tool.Name, err)
			continue
		}
		var schema struct{ Type string }
		if err := json.Unmarshal(raw, &schema); err != nil || schema.Type != "object" {
			t.Errorf("tool %s: schema %s is not an object schema", tool.Name, tool.InputSchema)
		}
	}
}

// The decisions tab is the one space: a tab in the global float, whose frame
// InOut draws, opened by D after the prefix; ctrl+shift+d is the
// session's strip.
func TestManifestHasTheTab(t *testing.T) {
	var m manifest
	md, err := toml.DecodeFile("inout-plugin.toml", &m)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "spaces", m.Spaces, []manifestSpace{{ID: tabSpace, Title: "Decisions", Icon: "◆", Kind: "tab", Scope: "global", Command: []string{"tab"}}})
	// InOut refuses a size with kind tab, even 0.
	for _, k := range md.Keys() {
		if s := k.String(); s == "spaces.width" || s == "spaces.height" {
			t.Errorf("%s is given", s)
		}
	}
	eq(t, "commands", m.Commands, []manifestCommand{
		{ID: "decisions.overlay", Title: "Decisions: all decisions", Space: "decisions.overlay"},
		{ID: "decisions.session", Title: "Decisions: this session", Panel: "decisions.strip"},
		{ID: "decisions.pane", Title: "Decisions: show pane", Panel: "decisions"},
		// serve shows the panel itself, on every session.
		{ID: everyCommand, Title: "Decisions: every session"},
		{ID: "decisions.blocked", Title: "Decisions: open blocked question"},
	})
	eq(t, "keys", m.Keys, []manifestKey{
		{Key: "ctrl+shift+d", Command: "decisions.session", Group: "Global"},
		{Key: "prefix D", Command: topBarCommand, Group: "Global"},
	})
}

func TestInstructionsFit(t *testing.T) {
	b, err := os.ReadFile("instructions.md")
	if err != nil {
		t.Fatal(err)
	}
	// InOut takes up to 8192, but every session pays for these, so they say only
	// what Claude needs before it has read a tool's description.
	if len(b) == 0 || len(b) > 1000 {
		t.Errorf("instructions.md is %d bytes, want 1 to 1000", len(b))
	}
}

// The instructions say when to use the pane and who for, and decisions_add's
// schema what an add needs, so neither is learnt from refusals.
func TestInstructionsCarryTheNewRules(t *testing.T) {
	b, err := os.ReadFile("instructions.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, phrase := range []string{"mcp__inout__decisions_add", "AskUserQuestion", "walked in from lunch", "Check first", "mcp__inout__decisions_list", "/clear", "decisions_session", "decisions_outcome", "subagent"} {
		if !strings.Contains(string(b), phrase) {
			t.Errorf("instructions.md lacks %q", phrase)
		}
	}
	var m manifest
	if _, err := toml.DecodeFile("inout-plugin.toml", &m); err != nil {
		t.Fatal(err)
	}
	add, schemaPath := "", ""
	for _, tool := range m.McpTools {
		if tool.Name == "decisions_add" {
			add, schemaPath = tool.Description, tool.InputSchema
		}
	}
	if strings.Contains(add, "\u2014") {
		t.Errorf("decisions_add description has an em-dash")
	}
	raw, err := os.ReadFile(filepath.FromSlash(schemaPath))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]struct{ Description string }
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	for f, phrase := range map[string]string{"checked": "before asking", "ifNothing": "if nobody acts", "forWhom": "Who it's really for", "followsUp": "moves on from"} {
		if !strings.Contains(schema.Properties[f].Description, phrase) {
			t.Errorf("decisions_add's %s lacks %q", f, phrase)
		}
	}
	if kind := schema.Properties["kind"].Description; strings.Contains(kind, "Only choice takes options") {
		t.Errorf("kind description still says only choice takes options: %q", kind)
	}
}
