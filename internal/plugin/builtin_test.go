package plugin

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/AaronMachin/inout/internal/paths"
)

const echoManifest = `schema = 1
id = "echo"
name = "Echo"
version = "0.1.0"
api = 1
activation = ["startup"]
permissions = ["tabs.read", "ui.notify"]
`

// registerEcho registers a built-in echo for the test.
func registerEcho(t *testing.T) {
	t.Helper()
	RegisterBuiltin(Builtin{ID: "echo", Manifest: []byte(echoManifest)})
	t.Cleanup(func() { ForgetBuiltin("echo") })
}

func TestBuiltinInCatalogue(t *testing.T) {
	registerEcho(t)
	t.Setenv("INOUT_BIN", "/opt/inout")
	ms := map[string]*Manifest{"one": manifestFor(t, "one", 1, "")}
	cat := Build(registryOf("one"), readerOf(ms), testReserved(t))
	if len(cat.Plugins) != 2 || len(cat.Refused) != 0 {
		t.Fatalf("plugins %d, refused %v", len(cat.Plugins), cat.Refused)
	}
	p := cat.Plugins[0]
	if p.Manifest.ID != "echo" || !p.Builtin || cat.Plugins[1].Builtin {
		t.Fatalf("first plugin %s builtin %v, second builtin %v", p.Manifest.ID, p.Builtin, cat.Plugins[1].Builtin)
	}
	if !p.Installed.Enabled || !reflect.DeepEqual(p.Installed.Granted, []string{"tabs.read", "ui.notify"}) {
		t.Errorf("installed %+v", p.Installed)
	}
	if want := []string{"/opt/inout", "builtin", "echo"}; !reflect.DeepEqual(p.Manifest.Run.Command, want) {
		t.Errorf("run command %v, want %v", p.Manifest.Run.Command, want)
	}
	want := filepath.Join(paths.Plugins(), "builtin-echo")
	if p.Manifest.Dir != want {
		t.Errorf("dir %q, want %q", p.Manifest.Dir, want)
	}
	if entries, err := os.ReadDir(want); err != nil || len(entries) != 0 {
		t.Errorf("dir should exist and be empty: %v %v", entries, err)
	}

	t.Run("turned off", func(t *testing.T) {
		reg := registryOf("one")
		reg.Put("echo", Installed{Enabled: false})
		cat := Build(reg, readerOf(ms), testReserved(t))
		if len(cat.Plugins) != 1 || cat.Plugins[0].Manifest.ID != "one" || len(cat.Refused) != 0 {
			t.Errorf("plugins %v, refused %v", cat.Plugins, cat.Refused)
		}
	})
	t.Run("an entry that is on changes nothing", func(t *testing.T) {
		var reg Registry
		reg.Put("echo", Installed{Enabled: true})
		cat := Build(reg, readerOf(ms), testReserved(t))
		if len(cat.Plugins) != 1 || !cat.Plugins[0].Builtin || len(cat.Plugins[0].Installed.Granted) != 2 {
			t.Errorf("plugins %v", cat.Plugins)
		}
	})
}

func TestBuiltinKeysBeatInstalledKeys(t *testing.T) {
	RegisterBuiltin(Builtin{ID: "echo", Manifest: []byte(echoManifest + "\n[[commands]]\nid = \"echo.say\"\ntitle = \"Say\"\n\n[[keys]]\nkey = \"prefix E\"\ncommand = \"echo.say\"\n")})
	t.Cleanup(func() { ForgetBuiltin("echo") })
	ms := map[string]*Manifest{"one": manifestFor(t, "one", 1, "[[commands]]\nid = \"one.go\"\ntitle = \"Go\"\n\n[[keys]]\nkey = \"prefix E\"\ncommand = \"one.go\"\n")}
	cat := Build(registryOf("one"), readerOf(ms), testReserved(t))
	// Built-ins come first in the catalogue, which is the order the keymap
	// hands out keys in, so echo's prefix E wins.
	if len(cat.Plugins) != 2 || cat.Plugins[0].Manifest.ID != "echo" || cat.Plugins[1].Manifest.ID != "one" {
		t.Fatalf("plugins %+v, refused %+v", cat.Plugins, cat.Refused)
	}
}

func TestBuiltinsByID(t *testing.T) {
	RegisterBuiltin(Builtin{ID: "zed", Manifest: []byte(echoManifest)})
	RegisterBuiltin(Builtin{ID: "alpha", Manifest: []byte(echoManifest)})
	t.Cleanup(func() { ForgetBuiltin("zed"); ForgetBuiltin("alpha") })
	got := Builtins()
	if len(got) != 2 || got[0].ID != "alpha" || got[1].ID != "zed" {
		t.Errorf("builtins %v", got)
	}
	if !IsBuiltin("zed") || IsBuiltin("echo") {
		t.Error("IsBuiltin wrong")
	}
}

func TestBuiltinIDPrefixIsReserved(t *testing.T) {
	m := manifestFor(t, "x", 1, "")
	m.ID = "builtin-x"
	if err := m.check(); err == nil || !strings.Contains(err.Error(), "ids starting builtin- are kept for InOut's own plugins") {
		t.Errorf("check: %v", err)
	}
}

// TestBuiltinProgramCommand: in a built-in's manifest, a space's or panel's
// command is the words after "inout builtin <id>".
func TestBuiltinProgramCommand(t *testing.T) {
	RegisterBuiltin(Builtin{ID: "echo", Manifest: []byte(echoManifest + `
[[spaces]]
id = "echo"
title = "Record"
icon = "✳"
command = ["record"]

[[panels]]
id = "echo.side"
title = "Side"
command = ["side", "--wide"]
`)})
	t.Cleanup(func() { ForgetBuiltin("echo") })
	t.Setenv("INOUT_BIN", "/opt/inout")
	b, _ := FindBuiltin("echo")
	m, err := BuiltinManifest(b)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/opt/inout", "builtin", "echo", "record"}; !reflect.DeepEqual(m.Spaces[0].Command, want) {
		t.Errorf("space command %v, want %v", m.Spaces[0].Command, want)
	}
	if want := []string{"/opt/inout", "builtin", "echo", "side", "--wide"}; !reflect.DeepEqual(m.Panels[0].Command, want) {
		t.Errorf("panel command %v, want %v", m.Panels[0].Command, want)
	}
	if want := []string{"/opt/inout", "builtin", "echo"}; !reflect.DeepEqual(m.Run.Command, want) {
		t.Errorf("run command %v, want %v", m.Run.Command, want)
	}
}

// TestBuiltinHooksAndFiles: a built-in can have Claude hooks, each a program of its
// own, and tool schemas and instructions that are in the binary with it.
func TestBuiltinHooksAndFiles(t *testing.T) {
	manifest := strings.Replace(echoManifest, `"ui.notify"]`, `"ui.notify", "claude.hooks", "claude.tools"]`+"\ninstructions = \"say.md\"", 1) + `
[[claudeHooks]]
event = "Stop"
command = ["hook", "--stop"]

[[mcpTools]]
name = "echo_say"
description = "Says it back"
inputSchema = "schemas/say.json"
`
	t.Setenv("INOUT_BIN", "/opt/inout")
	b := Builtin{ID: "echo", Manifest: []byte(manifest), Files: fstest.MapFS{
		"say.md":           {Data: []byte("Say it back.")},
		"schemas/say.json": {Data: []byte(`{"type":"object"}`)},
	}}
	m, err := BuiltinManifest(b)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/opt/inout", "builtin", "echo", "hook", "--stop"}; !reflect.DeepEqual(m.ClaudeHooks[0].Command, want) {
		t.Errorf("hook command %v, want %v", m.ClaudeHooks[0].Command, want)
	}
	if m.InstructionsText != "Say it back." || string(m.MCPTools[0].Schema) != `{"type":"object"}` {
		t.Errorf("instructions %q, schema %s", m.InstructionsText, m.MCPTools[0].Schema)
	}
	b.Files = nil
	if _, err := BuiltinManifest(b); err == nil {
		t.Error("one that leaves its files out was taken")
	}
}
