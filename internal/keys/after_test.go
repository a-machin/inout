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
		"palette's last": {map[string]string{"palette": "", "forum": "prefix :", "board": "prefix /"}, Forum, "forum can't have prefix :: the palette always keeps it"},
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
		if km.PrefixKeyFor(Palette) == "" {
			t.Errorf("%s: the palette has no key after the prefix", name)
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
		"a pair that lost one":     {map[string]string{"forum": "prefix n"}, map[string]string{"n": "Project: n = forum", "p": "Session: p = previous session"}},
		"a number moved":           {map[string]string{"go-to-tab-1": "prefix !"}, map[string]string{"!": "Session: ! 2-9 = go to session"}},
		"a number taken":           {map[string]string{"zoom": "prefix 9"}, map[string]string{"1": "Session: 1-8 = go to session"}},
		"an arrow moved":           {map[string]string{"focus-up": "prefix #"}, map[string]string{"#": "View: ← ↓ # → = go to an area"}},
		"one of two for the same":  {map[string]string{"zoom": "prefix /"}, map[string]string{":": "Global: : = palette"}},
		"one with no key till now": {map[string]string{"toggle-theme": "prefix T"}, map[string]string{"T": "View: T = toggle light an…"}},
		"the palette's own":        {map[string]string{"palette": "prefix ;"}, map[string]string{":": "Global: : ; = palette", ";": "Global: : ; = palette"}},
		"shift and tab":            {map[string]string{"project-picker": "prefix j"}, map[string]string{"j": "Global: j ⇧tab = projects, back"}},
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
	km := Resolve(own(map[string]string{"tally.show": "prefix #"})).WithPlugins(pk, PluginCommand{ID: "tally.show", Label: "Show", Plugin: "tally"})
	if a, _ := km.AfterPrefix("#"); a != "tally.show" {
		t.Errorf("# is %q", a)
	}
	if _, ok := km.AfterPrefix("T"); ok {
		t.Error("T still works")
	}
	if a, _ := km.Direct("ctrl+shift+y"); a != "tally.show" {
		t.Error("its direct key went")
	}
	if got := menuLine(km, "#"); got != "Plugins: # = Show" {
		t.Errorf("the menu has %q", got)
	}
	// One whose own key was taken has no entry in pk.
	km = Resolve(own(map[string]string{"tally.show": "prefix #"})).WithPlugins([]PluginKey{}, PluginCommand{ID: "tally.show", Label: "Show", Plugin: "tally"})
	if a, _ := km.AfterPrefix("#"); a != "tally.show" || !slices.Contains(km.PluginKeys("tally.show"), "ctrl+b #") {
		t.Errorf("# is %q, keys %v", a, km.PluginKeys("tally.show"))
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
	got = OwnProblems(own(map[string]string{"tally.show": "prefix #", "tally.hide": "prefix #"}))
	if len(got) != 1 || got[0].Name != "tally.show" {
		t.Errorf("problems %+v", got)
	}
}

// Whatever the settings and the plugins take, the palette can be opened.
func TestThePaletteAlwaysKeepsAKey(t *testing.T) {
	pk := []PluginKey{{Key: "prefix T", Command: "tally.show", Label: "Show"}}
	for _, keys := range []map[string]string{
		{"new-tab": "ctrl+alt+p", "forum": "prefix :", "board": "prefix /", "tally.show": "cmd+k"},
		{"palette": "cmd+k", "forum": "prefix :", "board": "prefix /"},
		{"palette": "ctrl+b", "forum": "prefix /", "tally.show": "prefix :"},
		{"palette": "ctrl+b prefix P", "forum": "prefix P"},
		{"palette": "prefix ;"},
	} {
		km := Resolve(own(keys)).WithPlugins(pk)
		if a, _ := km.AfterPrefix(":"); a != Palette {
			t.Errorf("%v: prefix : is %q", keys, a)
		}
		k, _ := strings.CutPrefix(km.PrefixKeyFor(Palette), "ctrl+b ")
		if a, _ := km.AfterPrefix(k); a != Palette {
			t.Errorf("%v: prefix %s is %q", keys, k, a)
		}
		if km.DirectKey(Palette) == "ctrl+b" {
			t.Errorf("%v: the palette is shown with the prefix as its key", keys)
		}
	}
}

// A key a plugin's command can't have is said, and it keeps its manifest's.
func TestAPluginsRefusedKeyLeavesItsOwn(t *testing.T) {
	pk := []PluginKey{{Key: "prefix I", Command: "improvements.show", Label: "Improvements"}, {Key: "prefix T", Command: "tally.show", Label: "Show"}}
	for _, k := range []string{"f", "esc", "ctrl+t", ":", "I", "ctrl+b"} {
		s := own(map[string]string{"tally.show": "prefix " + k})
		km := Resolve(s).WithPlugins(pk)
		if a, _ := km.AfterPrefix("T"); a != "tally.show" {
			t.Errorf("prefix %s: T is %q", k, a)
		}
		if a, _ := km.AfterPrefix(k); a == "tally.show" {
			t.Errorf("prefix %s was given to it", k)
		}
		if len(km.PluginProblems) != 1 || !strings.Contains(km.PluginProblems[0].Text, "tally.show can't have prefix "+k+": ") {
			t.Errorf("prefix %s: problems %+v", k, km.PluginProblems)
		}
		if got := OwnProblems(s); k != "I" && len(got) != 1 {
			t.Errorf("prefix %s: without the plugins, %+v", k, got)
		}
	}
}

func TestCommandKey(t *testing.T) {
	for given, want := range map[string]string{"": "ctrl+b I", "prefix E": "ctrl+b E", "ctrl+n": "ctrl+b I", "prefix ctrl+t": "ctrl+b I", "prefix f": "ctrl+b I"} {
		if got := CommandKey(own(map[string]string{"improvements.show": given}), "improvements.show", "I"); got != want {
			t.Errorf("%q: %q, want %q", given, got, want)
		}
	}
	if got := CommandKey(own(map[string]string{"forum": "prefix I"}), "improvements.show", "I"); got != "" {
		t.Errorf("with forum on I: %q", got)
	}
}

// Every key for a split can be changed after the prefix, a resize key that has
// none there to begin with included, and stays in the menu's Split group.
func TestTheSplitKeysCanBeChanged(t *testing.T) {
	split := []Action{SplitPane, SplitLast, SplitMain, ShellRight, ShellBelow, ClaudeBeside, FillPanel, TakeOutPane, EvenPanes,
		LastPane, SwapPrevious, SwapNext, ArrangePanes, ResizeLeft, ResizeDown, ResizeUp, ResizeRight}
	was := Resolve(own(nil))
	said := map[string]Action{}
	for _, a := range split {
		km := Resolve(own(map[string]string{string(a): "prefix @"}))
		if got, _ := km.AfterPrefix("@"); got != a {
			t.Errorf("%s: prefix @ is %q", a, got)
		}
		if line := menuLine(km, "@"); !strings.HasPrefix(line, "Split: ") {
			t.Errorf("%s: the menu has %q", a, line)
		} else if strings.HasSuffix(line, "…") {
			t.Errorf("%s: its line is cut: %q", a, line)
		} else if other, twice := said[line]; twice {
			t.Errorf("%s and %s are both %q", a, other, line)
		} else {
			said[line] = a
		}
		if k := strings.TrimPrefix(was.PrefixKeyFor(a), "ctrl+b "); k != "" {
			if got, ok := km.AfterPrefix(k); ok {
				t.Errorf("%s: prefix %s is still %q", a, k, got)
			}
		}
		if got, want := km.DirectKeysOf(a), was.DirectKeysOf(a); !slices.Equal(got, want) {
			t.Errorf("%s: its direct keys are %v, want %v as they were", a, got, want)
		}
	}
}

// A split key given to something else is that thing's, and what had it is left
// in the menu only if it still has a key.
func TestASplitKeyGivenToAnother(t *testing.T) {
	for k, had := range map[string]Action{"-": SplitLast, "M": SplitMain, "F": FillPanel, "%": ShellRight, ";": LastPane} {
		km := Resolve(own(map[string]string{"forum": "prefix " + k}))
		if got, _ := km.AfterPrefix(k); got != Forum {
			t.Errorf("prefix %s is %q", k, got)
		}
		if got := km.PrefixKeyFor(had); got != "" {
			t.Errorf("%s still shows %q", had, got)
		}
		if line := menuLine(km, k); line != "Project: "+k+" = forum" {
			t.Errorf("the menu has %q", line)
		}
	}
	km := Resolve(own(map[string]string{"forum": "prefix M"}))
	if line := menuLine(km, "-"); line != "Split: - = split, last tab" {
		t.Errorf("with M gone the menu has %q", line)
	}
}
