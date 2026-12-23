package keys

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/settings"
)

func own(keys map[string]string) settings.Settings {
	return settings.Settings{Prefix: "ctrl+b", Keys: keys}
}

// menuLine is the line of km's menu with key k, "" for none.
func menuLine(km Keymap, k string) string {
	for _, g := range km.Menu() {
		for _, it := range g.Items {
			if slices.Contains(it.Keys, k) {
				return string(g.Title) + ": " + it.Shown + " = " + it.Label
			}
		}
	}
	return ""
}

func TestAKeyAfterThePrefixCanBeChanged(t *testing.T) {
	km := Resolve(own(map[string]string{"forum": "prefix F"}))
	if a, _ := km.AfterPrefix("F"); a != Forum {
		t.Errorf("prefix F is %q", a)
	}
	if a, ok := km.AfterPrefix("f"); ok {
		t.Errorf("prefix f is still %q", a)
	}
	if got := km.KeyFor(Forum); got != "ctrl+b F" {
		t.Errorf("the palette shows %q", got)
	}
	if got := menuLine(km, "F"); got != "Project: F = forum" {
		t.Errorf("the menu has %q", got)
	}
	if got := menuLine(km, "f"); got != "" {
		t.Errorf("the menu still has %q", got)
	}
	if slices.Contains(km.PrefixKeys(), "f") {
		t.Error("a plugin still can't have f")
	}
	if p := OwnProblems(own(map[string]string{"forum": "prefix F"})); len(p) != 0 {
		t.Errorf("problems %+v", p)
	}
}

// Naming one kind of key leaves the other alone.
func TestDirectAndAfterThePrefixAreApart(t *testing.T) {
	km := Resolve(own(map[string]string{"new-tab": "prefix T"}))
	if km.DirectKey(NewTab) != "ctrl+t" || km.PrefixKeyFor(NewTab) != "ctrl+b T" {
		t.Errorf("%q, %q", km.DirectKey(NewTab), km.PrefixKeyFor(NewTab))
	}
	km = Resolve(own(map[string]string{"new-tab": "ctrl+n"}))
	if km.DirectKey(NewTab) != "ctrl+n" || km.PrefixKeyFor(NewTab) != "ctrl+b t" {
		t.Errorf("%q, %q", km.DirectKey(NewTab), km.PrefixKeyFor(NewTab))
	}
	km = Resolve(own(map[string]string{"new-tab": "ctrl+n prefix T"}))
	if km.DirectKey(NewTab) != "ctrl+n" || km.PrefixKeyFor(NewTab) != "ctrl+b T" {
		t.Errorf("%q, %q", km.DirectKey(NewTab), km.PrefixKeyFor(NewTab))
	}
	if _, ok := km.AfterPrefix("t"); ok {
		t.Error("prefix t still opens a tab")
	}
}

func TestTwoCanSwapKeys(t *testing.T) {
	s := own(map[string]string{"forum": "prefix x", "close-tab": "prefix f"})
	km := Resolve(s)
	if a, _ := km.AfterPrefix("x"); a != Forum {
		t.Errorf("x is %q", a)
	}
	if a, _ := km.AfterPrefix("f"); a != CloseTab {
		t.Errorf("f is %q", a)
	}
	if p := OwnProblems(s); len(p) != 0 {
		t.Errorf("problems %+v", p)
	}
}

// What can't be is said, and the action keeps the keys it had.
func TestRefusedKeysAfterThePrefix(t *testing.T) {
	for name, tc := range map[string]struct {
		own  map[string]string
		of   Action // who is refused
		want string
	}{
		"the prefix":     {map[string]string{"forum": "prefix ctrl+b"}, Forum, "forum can't have prefix ctrl+b: it's the prefix"},
		"esc":            {map[string]string{"forum": "prefix esc"}, Forum, "it lets go of the prefix"},
		"two of them":    {map[string]string{"board": "prefix M", "forum": "prefix M"}, Forum, "forum can't have prefix M: board has it"},
		"the last way":   {map[string]string{"palette": "ctrl+n prefix K", "zoom": "ctrl+n prefix K", "forum": "prefix :", "board": "prefix /", "help": "super+k"}, Zoom, "zoom can't have"},
		"palette's last": {map[string]string{"palette": "", "forum": "prefix :", "board": "prefix /"}, Forum, "forum can't have prefix :: the palette has no other key"},
	} {
		km, problems := Resolve(own(tc.own)), OwnProblems(own(tc.own))
		found := slices.ContainsFunc(problems, func(p OwnProblem) bool {
			return Action(p.Name) == tc.of && strings.Contains(p.Text, tc.want)
		})
		if !found {
			t.Errorf("%s: problems %+v, want %q", name, problems, tc.want)
		}
		if km.PrefixKeyFor(tc.of) == "" {
			t.Errorf("%s: %s lost the key it had", name, tc.of)
		}
		if km.KeyFor(Palette) == "" {
			t.Errorf("%s: the palette has no key", name)
		}
		if a, _ := km.AfterPrefix("ctrl+b"); a != SendToTab {
			t.Errorf("%s: the prefix twice is %q", name, a)
		}
	}
}

// The menu has every key that works and none that doesn't, whatever is set.
func TestTheMenuFollowsTheKeys(t *testing.T) {
	for name, tc := range map[string]struct {
		own   map[string]string
		lines map[string]string // by key
	}{
		"one of a pair":            {map[string]string{"next-tab": "prefix j"}, map[string]string{"j": "Session: j p = next, previous"}},
		"a pair that lost one":     {map[string]string{"forum": "prefix n"}, map[string]string{"n": "Project: n = forum", "p": "Session: p = previous tab"}},
		"a number moved":           {map[string]string{"go-to-tab-1": "prefix !"}, map[string]string{"!": "Session: ! 2-9 = go to session"}},
		"a number taken":           {map[string]string{"zoom": "prefix 9"}, map[string]string{"1": "Session: 1-8 = go to session"}},
		"an arrow moved":           {map[string]string{"focus-up": "prefix U"}, map[string]string{"U": "View: ← ↓ U → = focus a block"}},
		"one of two for the same":  {map[string]string{"zoom": "prefix /"}, map[string]string{":": "Global: : = palette"}},
		"one with no key till now": {map[string]string{"toggle-theme": "prefix T"}, map[string]string{"T": "View: T = toggle light an…"}},
		"shift and tab":            {map[string]string{"project-picker": "prefix j"}, map[string]string{"j": "Global: j ⇧tab = switch, last"}},
	} {
		km := Resolve(own(tc.own))
		for k, want := range tc.lines {
			if got := menuLine(km, k); got != want {
				t.Errorf("%s: %s is %q, want %q", name, k, got, want)
			}
		}
		in := map[string]bool{}
		for _, g := range km.Menu() {
			for _, it := range g.Items {
				if len([]rune(it.Label)) > menuLabel || it.Shown == "" {
					t.Errorf("%s: a line of %+v", name, it)
				}
				for _, k := range it.Keys {
					in[k] = true
					if _, ok := km.AfterPrefix(k); !ok {
						t.Errorf("%s: the menu has %s, which does nothing", name, k)
					}
				}
			}
		}
		for _, k := range km.PrefixKeys() {
			if k != km.Prefix() && !in[k] {
				t.Errorf("%s: %s isn't in the menu", name, k)
			}
		}
	}
}

func TestAPluginsKeyAfterThePrefixCanBeChanged(t *testing.T) {
	pk := []PluginKey{{Key: "prefix T", Command: "tally.show", Label: "Show"}, {Key: "ctrl+shift+y", Command: "tally.show", Label: "Show"}}
	km := Resolve(own(map[string]string{"tally.show": "prefix U"})).WithPlugins(pk, PluginCommand{ID: "tally.show", Label: "Show", Plugin: "tally"})
	if a, _ := km.AfterPrefix("U"); a != "tally.show" {
		t.Errorf("U is %q", a)
	}
	if _, ok := km.AfterPrefix("T"); ok {
		t.Error("T still works")
	}
	if a, _ := km.Direct("ctrl+shift+y"); a != "tally.show" {
		t.Error("its direct key went")
	}
	if got := menuLine(km, "U"); got != "Plugins: U = Show" {
		t.Errorf("the menu has %q", got)
	}
	// One whose own key was taken has no entry in pk.
	km = Resolve(own(map[string]string{"tally.show": "prefix U"})).WithPlugins([]PluginKey{}, PluginCommand{ID: "tally.show", Label: "Show", Plugin: "tally"})
	if a, _ := km.AfterPrefix("U"); a != "tally.show" || !slices.Contains(km.PluginKeys("tally.show"), "ctrl+b U") {
		t.Errorf("U is %q, keys %v", a, km.PluginKeys("tally.show"))
	}
	// A key InOut has moved off is a plugin's to take.
	km = Resolve(own(map[string]string{"forum": "prefix F"})).WithPlugins([]PluginKey{{Key: "prefix f", Command: "tally.show", Label: "Show"}})
	if a, _ := km.AfterPrefix("f"); a != "tally.show" {
		t.Errorf("f is %q", a)
	}
}

func TestAPluginsOwnKeyThatIsTakenIsSaid(t *testing.T) {
	got := OwnProblems(own(map[string]string{"tally.show": "prefix f"}))
	if len(got) != 1 || !strings.Contains(got[0].Text, "tally.show can't have prefix f: forum has it") {
		t.Errorf("problems %+v", got)
	}
	got = OwnProblems(own(map[string]string{"tally.show": "prefix U", "tally.hide": "prefix U"}))
	if len(got) != 1 || got[0].Name != "tally.show" {
		t.Errorf("problems %+v", got)
	}
}
