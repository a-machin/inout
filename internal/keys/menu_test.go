package keys

import (
	"io"
	"log"
	"os"
	"slices"
	"testing"
	"unicode/utf8"
)

// menuKeys is the group each key in km's menu is under.
func menuKeys(km Keymap) map[string]Group {
	out := map[string]Group{}
	for _, g := range km.Menu() {
		for _, it := range g.Items {
			for _, k := range it.Keys {
				out[k] = g.Title
			}
		}
	}
	return out
}

// menuItem is the item in km's menu for key k.
func menuItem(t *testing.T, km Keymap, k string) MenuItem {
	t.Helper()
	for _, g := range km.Menu() {
		for _, it := range g.Items {
			if slices.Contains(it.Keys, k) {
				return it
			}
		}
	}
	t.Fatalf("%s isn't in the menu", k)
	return MenuItem{}
}

func TestMenuHasEveryPrefixKey(t *testing.T) {
	km := Resolve(defaults(t)).WithPlugins([]PluginKey{{Key: "prefix T", Command: "tally.reset", Label: "Reset the count", Group: GroupPlugins}})
	shown := menuKeys(km)
	shown[km.Prefix()] = "" // the menu's last line has the prefix again
	for _, k := range km.PrefixKeys() {
		if _, ok := shown[k]; !ok {
			t.Errorf("prefix %s works but isn't in the menu", k)
		}
	}
	for k := range shown {
		if _, ok := km.AfterPrefix(k); !ok {
			t.Errorf("%s is in the menu but does nothing", k)
		}
	}
}

func TestPrefixLetters(t *testing.T) {
	km := Resolve(defaults(t))
	groups := menuKeys(km)
	for k, want := range map[string]struct {
		action Action
		group  Group
	}{
		"space": {TopHarness, GroupGlobal}, "S": {Harness, GroupProject}, "B": {Board, GroupProject},
		"f": {Forum, GroupProject}, "e": {Notes, GroupProject}, "u": {ReopenTab, GroupSession}, "R": {RecordFloat, GroupSession},
		`\`: {Float, GroupProject}, "|": {GlobalFloat, GroupGlobal},
		"v": {"side-view", GroupView}, "h": {Grab, GroupView},
		"s": {"split-pane", GroupSplit}, "Z": {"arrange-panes", GroupSplit}, "z": {Zoom, GroupView},
		"-": {"split-with-last", GroupSplit}, "M": {"split-with-main", GroupSplit},
		"%": {"new-shell-right", GroupSplit}, `"`: {"new-shell-below", GroupSplit}, "+": {"new-claude-beside", GroupSplit},
		"F": {"fill-panel", GroupSplit}, "!": {"take-out-pane", GroupSplit}, "=": {"even-panes", GroupSplit},
		";": {"last-pane", GroupSplit}, "{": {"swap-pane-previous", GroupSplit}, "}": {"swap-pane-next", GroupSplit},
		"left": {FocusLeft, GroupView}, "down": {FocusDown, GroupView}, "up": {FocusUp, GroupView}, "right": {FocusRight, GroupView},
	} {
		if a, _ := km.AfterPrefix(k); a != want.action {
			t.Errorf("prefix %s is %q, want %q", k, a, want.action)
		}
		if g := groups[k]; g != want.group {
			t.Errorf("%s is under %q, want %q", k, g, want.group)
		}
	}
}

// One line of the menu may be several keys: each with an action of its own,
// or all with the same one.
func TestMenuItemsWithSeveralKeys(t *testing.T) {
	km := Resolve(defaults(t))
	for k, want := range map[string]MenuItem{
		"p":  {"n p", []string{"n", "p"}, "next, previous"},
		"K":  {"J K", []string{"J", "K"}, "step projects"},
		"<":  {"< >", []string{"<", ">"}, "move up, down"},
		"/":  {": /", []string{":", "/"}, "palette"},
		"7":  {"1-9", []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}, "go to session"},
		"up": {"arrows", []string{"left", "down", "up", "right"}, "go to an area"},
	} {
		if it := menuItem(t, km, k); it.Shown != want.Shown || it.Label != want.Label || !slices.Equal(it.Keys, want.Keys) {
			t.Errorf("%s is in %+v, want %+v", k, it, want)
		}
	}
	for k, want := range map[string]Action{"n": NextTab, "p": PrevTab, "<": MoveTabEarlier, ">": MoveTabLater, ":": Palette, "/": Palette, "7": GoToTab(7)} {
		if a, _ := km.AfterPrefix(k); a != want {
			t.Errorf("prefix %s is %q, want %q", k, a, want)
		}
	}
	for a, want := range map[Action]string{PrevTab: "ctrl+b p", Palette: "ctrl+b :", GoToTab(3): "ctrl+b 3", FocusUp: "ctrl+b up"} {
		if got := km.PrefixKeyFor(a); got != want {
			t.Errorf("PrefixKeyFor(%s) = %q, want %q", a, got, want)
		}
	}
}

// Groups come in the menu's order, one with nothing in it is left out, and a
// plugin's key comes after InOut's own in its group.
func TestMenuGroups(t *testing.T) {
	titles := func(km Keymap) (out []Group) {
		for _, g := range km.Menu() {
			out = append(out, g.Title)
		}
		return out
	}
	km := Resolve(defaults(t))
	own := []Group{GroupGlobal, GroupProject, GroupSession, GroupView, GroupSplit}
	if got := titles(km); !slices.Equal(got, own) {
		t.Errorf("groups %v, want %v", got, own)
	}
	with := km.WithPlugins([]PluginKey{
		{Key: "prefix T", Command: "tally.reset", Label: "Reset the count", Group: GroupPlugins},
		{Key: "prefix l", Command: "links.show", Label: "Links", Short: "links", Group: GroupSession},
		{Key: "prefix q", Command: "x.y", Label: "A title longer than sixteen"}, // no group: still shown
		{Key: "prefix t", Command: "x.z", Label: "Taken"},                       // InOut's
		{Key: "ctrl+shift+y", Command: "x.d", Label: "Direct", Group: GroupGlobal},
	})
	if got := titles(with); !slices.Equal(got, append(own, GroupPlugins)) {
		t.Errorf("groups with plugins %v", got)
	}
	session := with.Menu()[2].Items
	if last := session[len(session)-1]; last.Shown != "l" || last.Label != "links" {
		t.Errorf("the Session group ends with %+v, want l links", last)
	}
	if n, was := len(with.Menu()[0].Items), len(km.Menu()[0].Items); n != was {
		t.Errorf("a direct key is in the menu: %+v", with.Menu()[0].Items)
	}
	plugins := with.Menu()[5].Items
	if len(plugins) != 2 || plugins[0].Label != "Reset the count" || plugins[1].Label != "A title longer …" {
		t.Errorf("Plugins is %+v", plugins)
	}
	if it := menuItem(t, with, "t"); it.Label != "new shell" {
		t.Errorf("a plugin took t in the menu: %+v", it)
	}
	if len(km.Menu()) != len(own) {
		t.Error("WithPlugins changed the keymap it was called on")
	}
	for _, g := range with.Menu() {
		for _, it := range g.Items {
			if n := utf8.RuneCountInString(it.Label); n == 0 || n > 16 {
				t.Errorf("%s: label %q is %d characters, want 1 to 16", it.Shown, it.Label, n)
			}
		}
	}
}

func TestCanonKey(t *testing.T) {
	for in, want := range map[string]string{
		"super+shift+ctrl+n": "ctrl+shift+super+n", "cmd+k": "super+k",
		"shift+ctrl+k": "ctrl+shift+k", "ctrl++": "ctrl++", "shift+ctrl++": "ctrl+shift++", "n": "n", "J": "J", "+": "+", "": "",
		"super+hyper+meta+shift+alt+ctrl+x": "ctrl+alt+shift+meta+hyper+super+x",
	} {
		if got := CanonKey(in); got != want {
			t.Errorf("CanonKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// Settings and manifests may name a key's modifiers in any order, and cmd for
// super.
func TestModifiersInAnyOrder(t *testing.T) {
	s := defaults(t)
	s.Prefix = "shift+ctrl+a"
	s.Keys = map[string]string{"palette": "shift+ctrl+k", "zoom": "cmd+j", "x.moved": "shift+alt+m"}
	km := Resolve(s).WithPlugins([]PluginKey{
		{Key: "shift+ctrl+y", Command: "x.panel", Label: "Panel"},
		{Key: "prefix shift+alt+y", Command: "x.after", Label: "After"},
		{Key: "ctrl+y", Command: "x.moved", Label: "Moved"},
	})
	for k, want := range map[string]Action{
		"ctrl+shift+k": Palette, "shift+ctrl+k": Palette, "super+j": Zoom, "ctrl+shift+y": "x.panel", "alt+shift+m": "x.moved",
	} {
		if a, _ := km.Direct(k); a != want {
			t.Errorf("Direct(%q) = %q, want %q", k, a, want)
		}
	}
	if km.Prefix() != "ctrl+shift+a" {
		t.Errorf("the prefix is %q", km.Prefix())
	}
	for k, want := range map[string]Action{"alt+shift+y": "x.after", "ctrl+shift+a": SendToTab} {
		if a, _ := km.AfterPrefix(k); a != want {
			t.Errorf("AfterPrefix(%q) = %q, want %q", k, a, want)
		}
	}
	for k, want := range map[string]bool{"cmd+k": true, "shift+cmd+k": true, "cmd+super+k": false, "cmd+": false} {
		if ValidName(k) != want {
			t.Errorf("ValidName(%q) = %v, want %v", k, !want, want)
		}
	}
}

func TestPaletteHasCmdK(t *testing.T) {
	km := Resolve(defaults(t))
	if got := km.DirectKeysOf(Palette); !slices.Equal(got, []string{"ctrl+alt+p", "super+k"}) {
		t.Errorf("the palette's keys are %v", got)
	}
	if got := km.KeyFor(Palette); got != "ctrl+alt+p" {
		t.Errorf("KeyFor(palette) = %q", got)
	}
}

// super+k is new as the palette's second key, so a plugin command the settings
// already had on it keeps it. A manifest's own key doesn't take it, nor does
// any plugin once the settings name the palette's key themselves.
func TestSettingsKeyBeatsAnAddedDefault(t *testing.T) {
	log.SetOutput(io.Discard) // the keys that clash are logged
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	reset := PluginKey{Key: "ctrl+shift+y", Command: "tally.reset", Label: "Reset"}
	keyless := PluginCommand{ID: "tally.reset", Label: "Reset", Plugin: "tally"}
	for name, c := range map[string]struct {
		keys    map[string]string
		pk      []PluginKey
		want    Action
		palette []string
	}{
		"settings give it to a plugin": {map[string]string{"tally.reset": "super+k"}, []PluginKey{reset}, "tally.reset", []string{"ctrl+alt+p"}},
		"as cmd+k":                     {map[string]string{"tally.reset": "cmd+k"}, []PluginKey{reset}, "tally.reset", []string{"ctrl+alt+p"}},
		"a command with no key":        {map[string]string{"tally.reset": "super+k"}, []PluginKey{}, "tally.reset", []string{"ctrl+alt+p"}},
		"a manifest's own key":         {nil, []PluginKey{{Key: "super+k", Command: "tally.reset", Label: "Reset"}}, Palette, []string{"ctrl+alt+p", "super+k"}},
		"settings name the palette":    {map[string]string{"tally.reset": "super+k", "palette": "super+k"}, []PluginKey{reset}, Palette, []string{"super+k"}},
		"the palette's older key":      {map[string]string{"tally.reset": "ctrl+alt+p"}, []PluginKey{reset}, Palette, []string{"ctrl+alt+p", "super+k"}},
	} {
		s := defaults(t)
		s.Keys = c.keys
		km := Resolve(s).WithPlugins(c.pk, keyless)
		if a, _ := km.Direct("super+k"); a != c.want {
			t.Errorf("%s: super+k is %q, want %q", name, a, c.want)
		}
		if got := km.DirectKeysOf(Palette); !slices.Equal(got, c.palette) {
			t.Errorf("%s: the palette's keys are %v, want %v", name, got, c.palette)
		}
		if want := c.want == "tally.reset"; (km.DirectKey("tally.reset") == "super+k") != want {
			t.Errorf("%s: tally.reset's key is %q", name, km.DirectKey("tally.reset"))
		}
	}
}

// So are the two that step through column 1.
func TestPlaceKeys(t *testing.T) {
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	for key, c := range map[string]struct {
		after string
		want  Action
		label string
	}{
		"ctrl+shift+super+n": {"J", NextPlace, "Go to the project below"},
		"ctrl+shift+super+p": {"K", PrevPlace, "Go to the project above"},
	} {
		km := Resolve(defaults(t))
		if a, _ := km.Direct(key); a != c.want {
			t.Errorf("%s is %q, want %q", key, a, c.want)
		}
		if a, _ := km.AfterPrefix(c.after); a != c.want {
			t.Errorf("prefix %s is %q, want %q", c.after, a, c.want)
		}
		if c.want.Label() != c.label || !slices.Contains(All(), c.want) {
			t.Errorf("%s: label %q, listed %v", c.want, c.want.Label(), slices.Contains(All(), c.want))
		}
		s := defaults(t)
		s.Keys = map[string]string{"tally.reset": key}
		km = Resolve(s).WithPlugins([]PluginKey{{Key: "ctrl+shift+y", Command: "tally.reset", Label: "Reset"}})
		if a, _ := km.Direct(key); a != "tally.reset" {
			t.Errorf("%s given to a plugin's command is %q", key, a)
		}
	}
}

func TestHarnessLabelsDiffer(t *testing.T) {
	if TopHarness.Label() != "Main harness" || Harness.Label() != "Project harness" {
		t.Errorf("labels %q and %q", TopHarness.Label(), Harness.Label())
	}
}
