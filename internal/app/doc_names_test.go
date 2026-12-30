package app

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	inout "github.com/AaronMachin/inout"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/settings"
)

// theDocs is the README and the docs people read, by name. The roadmap is a
// record of what was planned, with the names it had then.
func theDocs(t *testing.T) map[string]string {
	t.Helper()
	docs := map[string]string{"README.md": inout.Readme}
	for _, name := range []string{"plugins.md", "agents.md"} {
		text, err := os.ReadFile("../../docs/" + name)
		if err != nil {
			t.Fatal(err)
		}
		docs[name] = string(text)
	}
	return docs
}

// An action or a setting the docs name is called that on screen: "X" in the
// palette is an action, "X" in Settings a setting, and no quoted name is one
// an action used to have.
func TestTheDocsUseTheNamesOnScreen(t *testing.T) {
	km := menuWindow(t, 200, 50, "", builtinsOn(t)).m.keymap
	names, old := map[string]bool{}, map[string]string{}
	actions := keys.All()
	for _, g := range km.Menu() {
		for _, it := range g.Items {
			names[strings.ToLower(it.Label)] = true
		}
	}
	for _, a := range actions {
		names[strings.ToLower(a.Label())] = true
	}
	for _, c := range builtinsOn(t).Commands {
		names[strings.ToLower(c.Title)] = true
	}
	for _, a := range actions {
		for _, o := range a.OldLabels() {
			if !names[strings.ToLower(o)] {
				old[o] = a.Label()
			}
		}
	}
	shown := map[string]bool{}
	for _, s := range settings.List() {
		shown[s.Label] = true
	}
	inPalette := regexp.MustCompile(`"([A-Z][^"]*)" in the palette`)
	inSettings := regexp.MustCompile(`"([A-Z][^"]*)"(?: (?:set )?to [a-z]+| on| off)? in Settings`)
	palette, set := 0, 0
	for file, text := range theDocs(t) {
		for _, m := range inPalette.FindAllStringSubmatch(text, -1) {
			project := strings.HasPrefix(m[1], "Open <project>'s ") || strings.HasPrefix(m[1], "Open ...'s ") // one row for each
			if palette++; !project && !names[strings.ToLower(m[1])] {
				t.Errorf("%s: %q isn't in the palette", file, m[1])
			}
		}
		for _, m := range inSettings.FindAllStringSubmatch(text, -1) {
			if set++; !shown[m[1]] {
				t.Errorf("%s: %q isn't in Settings", file, m[1])
			}
		}
		for o, now := range old {
			if strings.Contains(text, `"`+o+`"`) {
				t.Errorf("%s: %q is now %q", file, o, now)
			}
		}
	}
	if palette < 15 || set < 5 {
		t.Errorf("found only %d names in the palette and %d in Settings", palette, set)
	}
}

// ownKeys is the keys the README gives that aren't InOut's own shortcuts: a
// program's, or ones only one screen has.
var ownKeys = map[string]string{
	"ctrl+g": "Claude's editor", "ctrl+l": "the shell's clear", "ctrl+_": "Claude's undo", "ctrl+c": "a program's",
	"ctrl+n": "down in a list", "ctrl+p": "up in a list, or pins a link", "ctrl+u": "half a page", "ctrl+d": "half a page",
	"ctrl+v": "selects a block", "ctrl+s": "splits, in the palette", "ctrl+z": "undoes, in Settings",
	"alt+t": "narrows the palette", "alt+s": "narrows the palette",
	"ctrl+j": "down in search and the palette", "ctrl+k": "up in them", "shift+arrows": "selects, in copy mode",
	"cmd+left": "sent on to the program", "cmd+right": "sent on to the program", "ctrl+a": "what it's sent as", "ctrl+e": "what it's sent as",
	"ctrl+alt+backspace": "what a terminal may send for another", "ctrl+shift+d": "the decisions plugin's",
	"shift+enter": "a new line", "shift+tab": "the field before", "ctrl+enter": "saves",
}

// Every key the README's sentences name does something in InOut: one after the
// prefix has an action, and so has any other with ctrl, alt or cmd.
func TestEveryKeyTheReadmeNamesHasAnAction(t *testing.T) {
	km := menuWindow(t, 200, 50, "", builtinsOn(t)).m.keymap
	after := regexp.MustCompile("(?:[Tt]he prefix|`ctrl\\+b`),? then `([^` ]+)`")
	n := 0
	for _, m := range after.FindAllStringSubmatch(inout.Readme, -1) {
		n++
		if _, ok := km.AfterPrefix(keys.CanonKey(m[1])); !ok && m[1] != "D" { // the decisions plugin's
			t.Errorf("the prefix then %s does nothing", m[1])
		}
	}
	list := []string{km.Prefix()}
	for _, a := range keys.ListActions() {
		list = append(list, km.ListKeys(a)...)
	}
	for _, m := range regexp.MustCompile("`((?:ctrl|alt|cmd|shift)\\+[^` ]+)`").FindAllStringSubmatch(inout.Readme, -1) {
		if m[1] == "ctrl+alt" || m[1] == "ctrl+option" || m[1] == "ctrl+shift" {
			continue // keys to hold, with others
		}
		n++
		m[1] = strings.ReplaceAll(m[1], `\|`, "|") // as a table's cell has it
		k := keys.CanonKey(m[1])
		if _, ok := km.Direct(k); !ok && !slices.Contains(list, k) && ownKeys[m[1]] == "" {
			t.Errorf("%s does nothing", m[1])
		}
	}
	if n < 100 {
		t.Errorf("found only %d keys", n)
	}
}
