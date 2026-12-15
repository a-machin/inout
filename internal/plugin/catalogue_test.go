package plugin

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/AaronMachin/inout/internal/keys"

	"github.com/AaronMachin/inout/internal/settings"
)

// manifestFor parses a minimal manifest for id, with extra TOML after it.
func manifestFor(t *testing.T, id string, api int, extra string) *Manifest {
	t.Helper()
	src := fmt.Sprintf("schema = 1\nid = %q\nname = %q\nversion = \"0.1.0\"\napi = %d\n%s\n[run]\ncommand = [\"x\"]\n", id, strings.ToUpper(id[:1])+id[1:], api, extra)
	m, err := ParseFS([]byte(src), "/p/"+id, fstest.MapFS{"s.json": {Data: []byte(`{"type":"object"}`)}})
	if err != nil {
		t.Fatalf("manifest %s: %v", id, err)
	}
	return m
}

func testReserved(t *testing.T) Reserved {
	t.Helper()
	s, err := settings.Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	return ReservedFor(s)
}

func registryOf(ids ...string) Registry {
	var r Registry
	for _, id := range ids {
		r.Put(id, Installed{Source: "/s/" + id, Granted: Permissions, Enabled: true})
	}
	return r
}

func readerOf(ms map[string]*Manifest) func(string) (*Manifest, error) {
	return func(id string) (*Manifest, error) {
		if m, ok := ms[id]; ok {
			return m, nil
		}
		return nil, errors.New("no inout-plugin.toml in /s/" + id)
	}
}

func TestBuildRefuses(t *testing.T) {
	reg := registryOf("good", "gone", "future", "ungranted", "renamed")
	reg.Put("ungranted", Installed{Source: "/s", Granted: []string{"tabs.read"}, Enabled: true})
	ms := map[string]*Manifest{
		"good":      manifestFor(t, "good", 1, ""),
		"future":    manifestFor(t, "future", 2, ""),
		"ungranted": manifestFor(t, "ungranted", 1, "permissions = [\"tabs.read\", \"tabs.input\"]\n"),
		"renamed":   manifestFor(t, "other", 1, ""),
	}
	cat := Build(reg, readerOf(ms), testReserved(t))
	if len(cat.Plugins) != 1 || cat.Plugins[0].Manifest.ID != "good" {
		t.Fatalf("accepted %v", cat.Plugins)
	}
	got := map[string]string{}
	for _, r := range cat.Refused {
		got[r.ID] = r.Reason
	}
	if len(got) != 4 {
		t.Fatalf("refused %v", got)
	}
	if !strings.Contains(got["gone"], "no inout-plugin.toml") {
		t.Errorf("gone: %q", got["gone"])
	}
	if got["future"] != "needs plugin API 2; this InOut speaks 1 to 1" {
		t.Errorf("future: %q", got["future"])
	}
	if got["ungranted"] != "declares tabs.input, which wasn't granted: run inout plugin install again" {
		t.Errorf("ungranted: %q", got["ungranted"])
	}
	if !strings.Contains(got["renamed"], "other") || !strings.Contains(got["renamed"], "renamed") {
		t.Errorf("renamed: %q", got["renamed"])
	}
}

func TestBuildSkipsDisabled(t *testing.T) {
	reg := registryOf("one")
	reg.Put("one", Installed{Source: "/s", Enabled: false})
	cat := Build(reg, readerOf(map[string]*Manifest{"one": manifestFor(t, "one", 1, "")}), testReserved(t))
	if len(cat.Plugins) != 0 || len(cat.Refused) != 0 {
		t.Fatalf("%+v", cat)
	}
}

func TestBuildRefusalIsOneLine(t *testing.T) {
	bad := errors.Join(errors.New("first problem"), errors.New("second problem"))
	cat := Build(registryOf("x"), func(string) (*Manifest, error) { return nil, fmt.Errorf("/p/inout-plugin.toml: %w", bad) }, testReserved(t))
	if len(cat.Refused) != 1 || strings.Contains(cat.Refused[0].Reason, "\n") {
		t.Fatalf("%+v", cat.Refused)
	}
	if !strings.Contains(cat.Refused[0].Detail, "second problem") {
		t.Errorf("detail %q", cat.Refused[0].Detail)
	}
}

const aToml = `
[[commands]]
id = "a.go"
title = "Go"
[[keys]]
key = "prefix T"
command = "a.go"
`

const bToml = `
permissions = ["claude.tools"]
[[commands]]
id = "b.go"
title = "Go"
[[keys]]
key = "prefix T"
command = "b.go"
[[keys]]
key = "ctrl+shift+y"
command = "b.go"
`

// TestBuildLeavesPluginKeysToTheKeymap: two plugins wanting the same key
// both keep it in the catalogue. The keymap gives it to the one installed
// first, with the keys setting applied, so the catalogue doesn't judge it on
// the manifests alone.
func TestBuildLeavesPluginKeysToTheKeymap(t *testing.T) {
	ms := map[string]*Manifest{
		"a": manifestFor(t, "a", 1, aToml),
		"b": manifestFor(t, "b", 1, bToml),
	}
	cat := Build(registryOf("a", "b"), readerOf(ms), testReserved(t))
	if len(cat.Plugins) != 2 || len(cat.Refused) != 0 || len(cat.Dropped) != 0 {
		t.Fatalf("%+v", cat)
	}
	if b := cat.Find("b"); len(b.Keys) != 2 || len(b.Commands) != 1 {
		t.Errorf("b keeps %+v", b.Keys)
	}
	if len(cat.Find("a").Keys) != 1 {
		t.Errorf("a lost a key: %+v", cat.Find("a").Keys)
	}

	// The keymap gives prefix T to a, installed first, unless the settings
	// say otherwise, and b's other key is b's.
	var pk []keys.PluginKey
	var commands []keys.PluginCommand
	for _, p := range cat.Plugins {
		for _, k := range p.Keys {
			pk = append(pk, keys.PluginKey{Key: k.Key, Command: k.Command, Label: "Go"})
		}
		for _, c := range p.Commands {
			commands = append(commands, keys.PluginCommand{ID: c.ID, Label: "Go", Plugin: p.Manifest.ID})
		}
	}
	km := keys.Resolve(settings.Settings{Prefix: "ctrl+b", Keys: map[string]string{}}).WithPlugins(pk, commands...)
	if a, _ := km.AfterPrefix("T"); a != "a.go" {
		t.Errorf("prefix T is %q's, want a.go", a)
	}
	if a, _ := km.Direct("ctrl+shift+y"); a != "b.go" {
		t.Errorf("ctrl+shift+y is %q's, want b.go", a)
	}
}

func TestBuildDropsWhatIsInOuts(t *testing.T) {
	res := testReserved(t)
	res.Tools["a_get"] = true
	res.AfterPrefix["t"] = true
	ms := map[string]*Manifest{"a": manifestFor(t, "a", 1, `
permissions = ["claude.tools"]
[[commands]]
id = "a.go"
title = "Go"
[[keys]]
key = "prefix t"
command = "a.go"
[[keys]]
key = "ctrl+t"
command = "a.go"
[[keys]]
key = "prefix q"
command = "a.go"
[[mcpTools]]
name = "a_get"
description = "d"
inputSchema = "s.json"
[[mcpTools]]
name = "a_put"
description = "d"
inputSchema = "s.json"
`)}
	cat := Build(registryOf("a"), readerOf(ms), res)
	if len(cat.Plugins) != 1 {
		t.Fatalf("%+v", cat)
	}
	a := cat.Plugins[0]
	if len(a.Keys) != 1 || a.Keys[0].Key != "prefix q" || len(a.Tools) != 1 || a.Tools[0].Name != "a_put" || len(a.Commands) != 1 {
		t.Errorf("kept %+v %+v %+v", a.Keys, a.Tools, a.Commands)
	}
	var whats []string
	for _, d := range cat.Dropped {
		if !d.ByInOut {
			t.Errorf("%+v should be by InOut", d)
		}
		whats = append(whats, d.What)
	}
	sort.Strings(whats)
	want := []string{"key ctrl+t", "key prefix t", "tool a_get"}
	if !reflect.DeepEqual(whats, want) {
		t.Errorf("dropped %v, want %v", whats, want)
	}
}

func TestBuildDropsKeysOfADroppedCommand(t *testing.T) {
	res := testReserved(t)
	res.Commands["a"] = true
	ms := map[string]*Manifest{"a": manifestFor(t, "a", 1, `
[[commands]]
id = "a"
title = "Go"
[[keys]]
key = "prefix q"
command = "a"
`)}
	cat := Build(registryOf("a"), readerOf(ms), res)
	a := cat.Plugins[0]
	if len(a.Commands) != 0 || len(a.Keys) != 0 || len(cat.Dropped) != 2 {
		t.Fatalf("%+v %+v", a, cat.Dropped)
	}
}

// TestBuildCarriesSpacesListsSelections: the catalogue has a plugin's
// spaces, lists and selections, less a selection whose command was dropped.
func TestBuildCarriesSpacesListsSelections(t *testing.T) {
	res := testReserved(t)
	res.Commands["a.gone"] = true
	ms := map[string]*Manifest{"a": manifestFor(t, "a", 1, `
[[commands]]
id = "a.add"
title = "Add"
[[commands]]
id = "a.gone"
title = "Gone"
[[spaces]]
id = "a"
title = "Notes"
icon = "n"
command = ["bin/a", "edit"]
[[lists]]
id = "a.picker"
title = "Pick"
[[selections]]
key = "Y"
command = "a.add"
[[selections]]
key = "Z"
command = "a.gone"
`)}
	cat := Build(registryOf("a"), readerOf(ms), res)
	if len(cat.Plugins) != 1 {
		t.Fatalf("plugins %+v, refused %+v", cat.Plugins, cat.Refused)
	}
	a := cat.Plugins[0]
	if want := []Space{{ID: "a", Title: "Notes", Icon: "n", Command: []string{"bin/a", "edit"}}}; !reflect.DeepEqual(a.Spaces, want) {
		t.Errorf("spaces %+v", a.Spaces)
	}
	if want := []List{{ID: "a.picker", Title: "Pick"}}; !reflect.DeepEqual(a.Lists, want) {
		t.Errorf("lists %+v", a.Lists)
	}
	if want := []Selection{{Key: "Y", Command: "a.add"}}; !reflect.DeepEqual(a.Selections, want) {
		t.Errorf("selections %+v", a.Selections)
	}
	var whats []string
	for _, d := range cat.Dropped {
		whats = append(whats, d.What)
	}
	if want := []string{"command a.gone", "selection key Z"}; !reflect.DeepEqual(whats, want) {
		t.Errorf("dropped %v, want %v", whats, want)
	}
}

func TestClashesForInstall(t *testing.T) {
	res := testReserved(t)
	ms := map[string]*Manifest{
		"a": manifestFor(t, "a", 1, aToml+"[[keys]]\nkey = \"ctrl+shift+y\"\ncommand = \"a.go\"\n"),
	}
	cat := Build(registryOf("a"), readerOf(ms), res)
	b := manifestFor(t, "b", 1, bToml+"[[keys]]\nkey = \"prefix t\"\ncommand = \"b.go\"\n[[keys]]\nkey = \"ctrl+t\"\ncommand = \"b.go\"\n")
	got := Clashes(b, cat, res)
	want := []string{
		"prefix t is already InOut's",
		"ctrl+t is already InOut's",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if got := Clashes(ms["a"], cat, res); len(got) != 0 {
		t.Errorf("reinstalling a: %q", got)
	}
}

func TestCheckRefusesWhatBuildRefuses(t *testing.T) {
	m := manifestFor(t, "x", 3, "permissions = [\"ui.popup\"]\n")
	var msgs []string
	for _, p := range Check(m, Installed{}, Catalogue{}, testReserved(t)) {
		if p.Refuses {
			msgs = append(msgs, p.Message)
		}
	}
	want := []string{
		"needs plugin API 3; this InOut speaks 1 to 1",
		"declares ui.popup, which wasn't granted: run inout plugin install again",
	}
	if !reflect.DeepEqual(msgs, want) {
		t.Errorf("got %q", msgs)
	}
}

func TestReservedForHoldsInOutsOwn(t *testing.T) {
	res := testReserved(t)
	for _, c := range []string{"new-tab", "focus-left", "palette"} {
		if !res.Commands[c] {
			t.Errorf("commands lack %s", c)
		}
	}
	if !res.Direct["ctrl+t"] || !res.AfterPrefix["space"] || !res.AfterPrefix["ctrl+b"] || !res.Tools["whoami"] {
		t.Errorf("%+v", res)
	}
	if keys.FocusLeft != "focus-left" {
		t.Error("name")
	}
}

// The window's notes action holds ctrl+shift+e and prefix e while running
// the notes plugin's command: the notes manifest giving that command those
// keys doesn't clash, and another command on them still does, as one does
// on ctrl+shift+o, which runs no plugin command.
func TestForwardedKeysDontClash(t *testing.T) {
	command := func(id string, keys ...string) string {
		out := fmt.Sprintf("\n[[commands]]\nid = %q\ntitle = \"T\"\n", id)
		for _, k := range keys {
			out += fmt.Sprintf("\n[[keys]]\nkey = %q\ncommand = %q\n", k, id)
		}
		return out
	}
	m := manifestFor(t, "notes", 1, command("notes.open", "ctrl+shift+e", "prefix e"))
	if got := Clashes(m, Catalogue{}, testReserved(t)); len(got) != 0 {
		t.Errorf("the notes manifest clashes: %q", got)
	}
	for _, k := range []string{"ctrl+shift+e", "ctrl+shift+o"} {
		other := manifestFor(t, "other", 1, command("other.go", k))
		if got := Clashes(other, Catalogue{}, testReserved(t)); len(got) != 1 || got[0] != k+" is already InOut's" {
			t.Errorf("another command on %s: %q", k, got)
		}
	}
}
