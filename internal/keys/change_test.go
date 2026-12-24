package keys

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/settings"
)

func setup(own map[string]string) Setup {
	return Setup{Settings: settings.Settings{Prefix: "ctrl+b", Keys: own},
		Plugins:  []PluginKey{{Key: "ctrl+shift+y", Command: "tally.show", Label: "Show"}, {Key: "prefix T", Command: "tally.show", Label: "Show"}, {Key: "prefix ctrl+y", Command: "tally.add", Label: "Add"}},
		Commands: []PluginCommand{{"tally.show", "Show", "tally"}, {"tally.add", "Add", "tally"}, {"tally.reset", "Reset", "tally"}}}
}

// made is own with w's edits made, as the file would have it.
func made(own map[string]string, w *Way) map[string]string {
	out := map[string]string{}
	maps.Copy(out, own)
	for _, e := range w.Edits {
		if delete(out, e.Name); !e.Gone {
			out[e.Name] = e.Text
		}
	}
	return out
}

func TestEntriesWithNone(t *testing.T) {
	for text, want := range map[string][2]string{ // the direct key, the one after the prefix
		"none prefix T":      {"", "ctrl+b T"},
		"prefix none":        {"ctrl+t", ""},
		"ctrl+n prefix none": {"ctrl+n", ""},
		"none prefix none":   {"", ""},
		"":                   {"", "ctrl+b t"},
	} {
		s := own(map[string]string{"new-tab": text})
		km := Resolve(s)
		if got := [2]string{km.DirectKey(NewTab), km.PrefixKeyFor(NewTab)}; got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
		if _, ok := km.AfterPrefix("t"); ok != (want[1] == "ctrl+b t") {
			t.Errorf("%q: prefix t works: %v", text, ok)
		}
		if line := menuLine(km, "t"); (line != "") != (want[1] == "ctrl+b t") {
			t.Errorf("%q: the menu has %q", text, line)
		}
		if p := OwnProblems(s); len(p) != 0 {
			t.Errorf("%q: problems %+v", text, p)
		}
	}
	if a, _ := Resolve(own(map[string]string{"palette": "none prefix none"})).AfterPrefix(":"); a != Palette {
		t.Errorf("prefix : is %q", a)
	}
	km := setup(map[string]string{"tally.show": "none prefix none", "tally.add": "prefix none"}).Keymap()
	if k := append(km.PluginKeys("tally.show"), km.PluginKeys("tally.add")...); len(k) != 0 || len(km.PluginProblems) != 0 {
		t.Errorf("the plugin still has %v, problems %v", k, km.PluginProblems)
	}
	if got := CommandKey(own(map[string]string{"tally.show": "prefix none"}), "tally.show", "T"); got != "" {
		t.Errorf("a notice would name %q", got)
	}
}

func TestTry(t *testing.T) {
	for name, tc := range map[string]struct {
		own    map[string]string
		a      Action
		kind   Kind
		key    string
		why    string
		holder Action
		use    map[string]string // the file afterwards
		loses  string            // "action key; left"
		swap   map[string]string // nil for none offered
	}{
		"free":             {a: NewTab, key: "ctrl+n", use: map[string]string{"new-tab": "ctrl+n"}},
		"free, after":      {a: NewTab, kind: AfterKey, key: "T", holder: "tally.show", use: map[string]string{"new-tab": "prefix T"}, loses: "tally.show prefix T; ctrl+shift+y", swap: map[string]string{"new-tab": "prefix T", "tally.show": "prefix t"}},
		"other kind stays": {own: map[string]string{"new-tab": "ctrl+n"}, a: NewTab, kind: AfterKey, key: "U", use: map[string]string{"new-tab": "ctrl+n prefix U"}},
		"none, then after": {own: map[string]string{"new-tab": ""}, a: NewTab, kind: AfterKey, key: "U", use: map[string]string{"new-tab": "none prefix U"}},
		"to none":          {a: NewTab, key: "", use: map[string]string{"new-tab": ""}},
		"to none after":    {a: NewTab, kind: AfterKey, key: "", use: map[string]string{"new-tab": "prefix none"}},
		"a default": {a: NewTab, key: "ctrl+shift+t", holder: ReopenTab, use: map[string]string{"new-tab": "ctrl+shift+t"},
			loses: "reopen-tab ctrl+shift+t; prefix u", swap: map[string]string{"new-tab": "ctrl+shift+t", "reopen-tab": "ctrl+t"}},
		"one the person gave": {own: map[string]string{"zoom": "ctrl+n"}, a: NewTab, key: "ctrl+n", holder: Zoom, use: map[string]string{"new-tab": "ctrl+n"},
			loses: "zoom ctrl+n; prefix z", swap: map[string]string{"new-tab": "ctrl+n", "zoom": "ctrl+t"}},
		"one the person gave, after": {own: map[string]string{"zoom": "ctrl+n prefix U"}, a: Board, kind: AfterKey, key: "U", holder: Zoom,
			use:   map[string]string{"board": "prefix U", "zoom": "ctrl+n prefix none"},
			loses: "zoom prefix U; ctrl+n", swap: map[string]string{"board": "prefix U", "zoom": "ctrl+n prefix B"}},
		"back to its default":    {own: map[string]string{"new-tab": "ctrl+n"}, a: NewTab, key: "ctrl+t", use: map[string]string{}},
		"an old name":            {own: map[string]string{"notes.open": "ctrl+o"}, a: Notes, kind: AfterKey, key: "U", use: map[string]string{"notes": "ctrl+o prefix U"}},
		"one of several":         {a: NewTab, key: "ctrl+shift+left", holder: FocusLeft, use: map[string]string{"new-tab": "ctrl+shift+left"}, loses: "focus-left ctrl+shift+left; ctrl+shift+h prefix left"},
		"one press, three names": {a: NewTab, key: "ctrl+?", holder: Help, use: map[string]string{"new-tab": "ctrl+?", "help": ""}, loses: "help ctrl+shift+?; prefix ?", swap: map[string]string{"new-tab": "ctrl+?", "help": "ctrl+t"}},
		"a plugin, InOut's key": {a: "tally.show", key: "ctrl+t", holder: NewTab, use: map[string]string{"tally.show": "ctrl+t", "new-tab": ""},
			loses: "new-tab ctrl+t; prefix t", swap: map[string]string{"tally.show": "ctrl+t", "new-tab": "ctrl+shift+y"}},
		"a plugin's keyless":                      {a: "tally.reset", key: "ctrl+n", use: map[string]string{"tally.reset": "ctrl+n"}},
		"a plugin's key after it goes to the tab": {a: NewTab, key: "ctrl+y", use: map[string]string{"new-tab": "ctrl+y"}, loses: "tally.add prefix ctrl+y;"},
		"its other name":                          {own: map[string]string{"new-tab": "ctrl+?", "help": ""}, a: NewTab, key: "ctrl+shift+/", use: map[string]string{"new-tab": "ctrl+shift+/", "help": ""}},
		"its other name, usual":                   {own: map[string]string{"help": "ctrl+?"}, a: Help, key: "ctrl+shift+?", use: map[string]string{}},
		"help's, no swap":                         {a: Help, key: "ctrl+t", holder: NewTab, use: map[string]string{"help": "ctrl+t"}, loses: "new-tab ctrl+t; prefix t"},
		"a tab bar key":                           {own: map[string]string{"tally.show": "bar h"}, a: "tally.show", kind: AfterKey, key: "U", use: map[string]string{"tally.show": "prefix U"}},
		"a plugin not here":                       {own: map[string]string{"gone.cmd": "ctrl+n prefix U"}, a: NewTab, key: "ctrl+n", holder: "gone.cmd", use: map[string]string{"new-tab": "ctrl+n", "gone.cmd": "none prefix U"}, loses: "gone.cmd ctrl+n; prefix U"},
		"a plugin not here, after":                {own: map[string]string{"gone.cmd": "prefix ctrl+n"}, a: NewTab, key: "ctrl+n", use: map[string]string{"new-tab": "ctrl+n", "gone.cmd": "prefix none"}, loses: "gone.cmd prefix ctrl+n;"},
		"two have the press":                      {own: map[string]string{"tally.reset": "ctrl+|"}, a: NewTab, key: "ctrl+|", holder: "tally.reset", use: map[string]string{"new-tab": "ctrl+|", "global-float": ""}, loses: "global-float ctrl+shift+\\; prefix |, tally.reset ctrl+|;"},
		"no swap with itself":                     {own: map[string]string{"new-tab": "ctrl+?"}, a: NewTab, key: "ctrl+shift+/", holder: Help, use: map[string]string{"new-tab": "ctrl+shift+/", "help": ""}, loses: "help ctrl+shift+?; prefix ?"},
		"the palette swaps":                       {a: Palette, kind: AfterKey, key: "t", holder: NewTab, use: map[string]string{"palette": "prefix t"}, loses: "new-tab prefix t; ctrl+t", swap: map[string]string{"palette": "prefix t", "new-tab": "prefix /"}},
		"typing":                                  {a: NewTab, key: "g", why: WhyTyping},
		"shift and a letter":                      {a: NewTab, key: "shift+f", why: WhyTyping},
		"enter":                                   {a: NewTab, key: "enter", why: WhyTyping},
		"a function key":                          {a: NewTab, key: "f5", use: map[string]string{"new-tab": "f5"}},
		"what stops things":                       {a: NewTab, key: "ctrl+c", why: WhyStops},
		"the prefix":                              {a: NewTab, key: "ctrl+b", why: WhyPrefix},
		"the prefix, after":                       {a: NewTab, kind: AfterKey, key: "ctrl+b", why: WhyPrefix},
		"esc":                                     {a: NewTab, kind: AfterKey, key: "esc", why: WhyLetsGo},
		"the palette's":                           {a: NewTab, kind: AfterKey, key: ":", why: WhyPalette},
		"a plugin's :":                            {a: "tally.show", kind: AfterKey, key: ":", why: WhyPalette},
	} {
		u := setup(tc.own)
		got := u.Try(tc.a, tc.kind, tc.key)
		if got.Why != tc.why || got.Holder != tc.holder {
			t.Errorf("%s: why %q, holder %q", name, got.Why, got.Holder)
		}
		if (got.Use == nil) != (tc.why != "") || (got.Swap == nil) != (tc.swap == nil) {
			t.Errorf("%s: use %+v, swap %+v", name, got.Use, got.Swap)
			continue
		}
		if tc.why != "" {
			continue
		}
		var loses []string
		for _, l := range got.Use.Loses {
			loses = append(loses, strings.TrimSpace(string(l.Action)+" "+l.Key+"; "+strings.Join(l.Left, " ")))
		}
		if strings.Join(loses, ", ") != tc.loses {
			t.Errorf("%s: loses %q, want %q", name, loses, tc.loses)
		}
		for what, way := range map[string]struct {
			w    *Way
			want map[string]string
		}{"use": {got.Use, tc.use}, "swap": {got.Swap, tc.swap}} {
			if way.w == nil {
				continue
			}
			file := made(tc.own, way.w)
			if !reflect.DeepEqual(file, way.want) {
				t.Errorf("%s, %s: the file is %v, want %v", name, what, file, way.want)
			}
			then := setup(file)
			if p := append(OwnProblems(then.Settings), then.Keymap().PluginProblems...); len(p) != 0 {
				t.Errorf("%s, %s: problems %v", name, what, p)
			}
			if tc.key != "" && !then.Try(tc.a, tc.kind, tc.key).Same {
				t.Errorf("%s, %s: it hasn't got the key", name, what)
			}
		}
	}
	if got := setup(nil).Try(FocusLeft, DirectKey, "ctrl+shift+left"); !got.Same {
		t.Errorf("one it has already: %+v", got)
	}
}

func TestSwappingTwiceLeavesNothingInTheFile(t *testing.T) {
	file := made(nil, setup(nil).Try(NewTab, DirectKey, "ctrl+shift+t").Swap)
	file = made(file, setup(file).Try(NewTab, DirectKey, "ctrl+t").Swap)
	if len(file) != 0 {
		t.Errorf("the file has %v", file)
	}
}

func TestBackToTheDefault(t *testing.T) {
	file := map[string]string{"new-tab": "ctrl+n prefix U", "zoom": "ctrl+t"}
	got := setup(file).Default(NewTab)
	if got.Holder != Zoom {
		t.Errorf("holder %q", got.Holder)
	}
	if f := made(file, got.Use); !reflect.DeepEqual(f, map[string]string{}) {
		t.Errorf("taking it back leaves %v", f)
	}
	if f := made(file, got.Leave); !reflect.DeepEqual(f, map[string]string{"zoom": "ctrl+t"}) {
		t.Errorf("leaving it leaves %v", f)
	}
	file = map[string]string{"notes.open": "ctrl+o"}
	if f := made(file, setup(file).Default(Notes).Use); len(f) != 0 {
		t.Errorf("the old name is still there: %v", f)
	}
}

// Whatever key is tried for whatever action, what is offered works and
// makes no mistake in the file, and the palette can still be opened.
func TestEveryWayOffersWhatWorks(t *testing.T) {
	file := map[string]string{"zoom": "ctrl+t prefix f", "forum": "prefix z", "tally.add": "ctrl+alt+a", "help": "none prefix H", "tally.reset": "prefix ctrl+n"}
	u := setup(file)
	for _, a := range append(All(), "tally.show", "tally.add", "tally.reset") {
		for kind, keys := range map[Kind][]string{DirectKey: {"ctrl+t", "ctrl+|", "ctrl+alt+a", "ctrl+shift+left", "super+k", "ctrl+n", ""}, AfterKey: {"f", "z", "T", "H", "/", "ctrl+y", "ctrl+n", ""}} {
			for _, k := range keys {
				got := u.Try(a, kind, k)
				if got.Why != "" {
					t.Errorf("%s, %q: %s", a, k, got.Why)
				}
				for _, w := range []*Way{got.Use, got.Swap} {
					if w == nil {
						continue
					}
					then := setup(made(file, w))
					if p := append(OwnProblems(then.Settings), then.Keymap().PluginProblems...); len(p) != 0 {
						t.Errorf("%s, %q: %v", a, k, p)
					}
					if p, _ := then.Keymap().AfterPrefix(":"); p != Palette {
						t.Errorf("%s, %q: prefix : is %q", a, k, p)
					}
				}
			}
		}
	}
}

func TestTryPrefix(t *testing.T) {
	u := setup(map[string]string{"zoom": "ctrl+n"})
	for key, why := range map[string]string{"g": WhyTyping, "f5": WhyNoModifier, "super+k": WhyNoModifier, "ctrl+c": WhyStops, "ctrl+a": "", "ctrl+t": "", "alt+space": ""} {
		if got := u.TryPrefix(key); got.Why != why {
			t.Errorf("%s: %q, want %q", key, got.Why, why)
		}
	}
	if got := u.TryPrefix("ctrl+b"); !got.Same {
		t.Error("ctrl+b is the prefix already")
	}
	if got := u.TryPrefix("ctrl+n"); got.Holder != Zoom || got.Why != WhyYours {
		t.Errorf("one the person gave: %+v", got)
	}
	got := u.TryPrefix("ctrl+t")
	if len(got.Loses) != 1 || got.Loses[0].Action != NewTab || got.Loses[0].Key != "ctrl+t" || !slices.Equal(got.Loses[0].Left, []string{"prefix t"}) {
		t.Errorf("ctrl+t loses %+v", got.Loses)
	}
	if k := got.Keymap.KeyFor(NewTab); k != "ctrl+t t" {
		t.Errorf("a new tab is shown as %q", k)
	}
}

func TestHandEditsHearWhatTheEditorRefuses(t *testing.T) {
	for _, k := range []string{"g", "ctrl+c", "enter"} {
		s := own(map[string]string{"zoom": k})
		if p := OwnProblems(s); len(p) != 1 || p[0].Name != "zoom" || !strings.Contains(p[0].Text, "session") {
			t.Errorf("%s: %v", k, p)
		}
		if a, _ := Resolve(s).Direct(k); a != Zoom {
			t.Errorf("%s no longer zooms", k)
		}
	}
}

func TestRowsHaveEveryAction(t *testing.T) {
	u := setup(map[string]string{"new-tab": "none prefix U", "nwe-tab": "ctrl+n"})
	u.Written = []string{"zoom", "bad-name", "notes.open"}
	rows := u.Rows()
	at := map[Action]Row{}
	last := -1
	for _, r := range rows {
		if _, twice := at[r.Action]; twice {
			t.Errorf("%s is there twice", r.Action)
		}
		at[r.Action] = r
		g := slices.Index(append(slices.Clone(groups), GroupUnknown), r.Group)
		if g < last {
			t.Errorf("%s is out of its group", r.Action)
		}
		last = g
		if r.Label == "" || r.Group != GroupUnknown && r.Group != GroupPlugins && (r.About == "" || !strings.HasSuffix(r.About, ".")) {
			t.Errorf("%s has no words: %+v", r.Action, r)
		}
	}
	for _, a := range append(All(), "tally.show", "tally.add", "tally.reset", "nwe-tab", "bad-name") {
		if _, ok := at[a]; !ok {
			t.Errorf("%s isn't there", a)
		}
	}
	if len(at) != len(All())+5 {
		t.Errorf("%d rows", len(at))
	}
	if r := at[NewTab]; len(r.Direct) != 0 || !slices.Equal(r.After, []string{"U"}) || !r.Changed || r.Group != GroupSession {
		t.Errorf("%+v", r)
	}
	if r := at[Help]; !slices.Equal(r.Direct, []string{"ctrl+shift+?"}) || r.Changed {
		t.Errorf("one press, three names: %+v", r)
	}
	if r := at[Palette]; !slices.Equal(r.After, []string{":", "/"}) {
		t.Errorf("%+v", r)
	}
	if !at[Zoom].Changed || !at[Notes].Changed || at[Board].Changed {
		t.Error("an entry that can't be read isn't marked")
	}
	if r := at["nwe-tab"]; r.Group != GroupUnknown {
		t.Errorf("%+v", r)
	}
	for a, words := range map[Action]string{NewTab: "ctrl+b U", ReopenTab: "^⇧t", FocusLeft: "ctrl+shift+left"} {
		if !strings.Contains(at[a].Find, words) {
			t.Errorf("%s isn't found by %q: %q", a, words, at[a].Find)
		}
	}
}

// The person hears which of the action's other keys go before they do.
func TestTheKeysThatGoToo(t *testing.T) {
	if got := setup(nil).Try(FocusLeft, DirectKey, "ctrl+n").Use.Drops; !slices.Equal(got, []string{"ctrl+shift+left"}) {
		t.Errorf("focus-left drops %v", got)
	}
	for _, a := range []Action{NewTab, Help} {
		if got := setup(nil).Try(a, DirectKey, "ctrl+n").Use.Drops; len(got) != 0 {
			t.Errorf("%s drops %v", a, got)
		}
	}
	if got := setup(nil).Try("tally.add", DirectKey, "ctrl+y").Use.Drops; !slices.Equal(got, []string{"prefix ctrl+y"}) {
		t.Errorf("tally.add drops %v", got) // it'd go to the tab, as ctrl+y is a direct key
	}
	if got := setup(nil).Try(Palette, AfterKey, "P").Use.Drops; !slices.Equal(got, []string{"prefix /"}) {
		t.Errorf("the palette drops %v", got)
	}
}

// Whatever a file takes away, prefix : opens the palette and Settings is in it.
func TestThereIsAlwaysAWayBack(t *testing.T) {
	for _, prefix := range []string{"ctrl+b", "ctrl+t", "alt+space"} {
		for _, text := range []string{"none prefix none", "", "ctrl+n prefix :", "prefix esc", prefix, "prefix " + prefix} {
			file := map[string]string{"tally.show": "prefix :"}
			for _, a := range All() {
				file[string(a)] = text
			}
			u := setup(file)
			u.Settings.Prefix = prefix
			km := u.Keymap()
			if a, _ := km.AfterPrefix(":"); a != Palette {
				t.Errorf("%s, %q: prefix : is %q", prefix, text, a)
			}
			if a, _ := km.AfterPrefix(prefix); a != SendToTab {
				t.Errorf("%s, %q: the prefix twice is %q", prefix, text, a)
			}
		}
	}
	if !slices.Contains(All(), Settings) {
		t.Error("the palette hasn't got Settings")
	}
}

// It's said of a plugin's command only when the command is here to have it.
func TestAPluginsTypingKeyIsSaid(t *testing.T) {
	u := setup(map[string]string{"tally.show": "g", "gone.cmd": "h", "nwe-tab": "i"})
	if p := u.Keymap().PluginProblems; len(p) != 1 || p[0].Name != "tally.show" || !strings.Contains(p[0].Text, "can't type g") {
		t.Errorf("problems %v", p)
	}
	if p := OwnProblems(u.Settings); len(p) != 1 || p[0].Name != "nwe-tab" || strings.Contains(p[0].Text, "type") {
		t.Errorf("problems %v", p)
	}
}

func TestDefaultSaysWhoHasIt(t *testing.T) {
	for name, tc := range map[string]struct {
		own        map[string]string
		a, holder  Action
		use, leave map[string]string // leave nil when it changes nothing
	}{
		"no entry of its own":  {map[string]string{"zoom": "ctrl+t"}, NewTab, Zoom, map[string]string{}, nil},
		"given to a plugin":    {map[string]string{"new-tab": "", "tally.reset": "ctrl+t"}, NewTab, "tally.reset", map[string]string{}, nil},
		"and its other key":    {map[string]string{"new-tab": "none prefix U", "tally.reset": "ctrl+t"}, NewTab, "tally.reset", map[string]string{}, map[string]string{"new-tab": "", "tally.reset": "ctrl+t"}},
		"under its other name": {map[string]string{"new-tab": "ctrl+?", "help": ""}, Help, NewTab, map[string]string{"new-tab": ""}, nil},
	} {
		got := setup(tc.own).Default(tc.a)
		if got.Same || got.Holder != tc.holder || got.Use == nil {
			t.Errorf("%s: %+v", name, got)
			continue
		}
		then := setup(made(tc.own, got.Use)).Keymap()
		want := setup(nil).Keymap()
		if !slices.Equal(then.DirectKeysOf(tc.a), want.DirectKeysOf(tc.a)) {
			t.Errorf("%s: it has %v", name, then.DirectKeysOf(tc.a))
		}
		if f := made(tc.own, got.Use); !maps.Equal(f, tc.use) {
			t.Errorf("%s: using it leaves %v, want %v", name, f, tc.use)
		}
		if (got.Leave == nil) != (tc.leave == nil) {
			t.Errorf("%s: leave %+v", name, got.Leave)
		} else if got.Leave != nil {
			if f := made(tc.own, got.Leave); !maps.Equal(f, tc.leave) {
				t.Errorf("%s: leaving it leaves %v, want %v", name, f, tc.leave)
			}
		}
	}
	two := map[string]string{"focus-left": "", "tally.reset": "ctrl+shift+h", "tally.add": "ctrl+shift+left"}
	if got := setup(two).Default(FocusLeft); got.Leave != nil || got.Holder != "tally.reset" {
		t.Errorf("two have its keys: %+v", got)
	}
	gone := map[string]string{"new-tab": "ctrl+n", "gone.cmd": "ctrl+t"}
	if got := setup(gone).Default(NewTab); got.Holder != "gone.cmd" || len(OwnProblems(setup(made(gone, got.Use)).Settings)) != 0 {
		t.Errorf("a plugin not here has it: %+v", got)
	}
	blocked := map[string]string{"new-tab": "ctrl+y", "tally.add": "prefix U"}
	if got := setup(blocked).Default("tally.add"); got.Holder != NewTab || !got.Use.Keymap.has("tally.add", AfterKey, "ctrl+y") {
		t.Errorf("its key goes to the tab: %+v", got)
	}
	if got := setup(map[string]string{"palette": "prefix none", "tally.reset": "prefix /"}).Default(Palette); got.Leave != nil {
		t.Errorf("leaving the palette changes nothing: %+v", got.Leave)
	}
	if !setup(map[string]string{"zoom": "ctrl+n"}).Default(NewTab).Same {
		t.Error("new-tab is as it comes")
	}
	u := setup(nil)
	u.Written = []string{"zoom"}
	if got := u.Default(Zoom); got.Same || !slices.Equal(got.Use.Edits, []Edit{{Name: "zoom", Gone: true}}) {
		t.Errorf("an entry that can't be read: %+v", got)
	}
}

func TestAPluginWithManyKeysLosesOne(t *testing.T) {
	u := setup(nil)
	for _, k := range []string{"ctrl+alt+y", "ctrl+alt+u"} {
		u.Plugins = append(u.Plugins, PluginKey{Key: k, Command: "tally.show", Label: "Show"})
	}
	got := u.Try(NewTab, DirectKey, "ctrl+shift+y")
	if len(got.Use.Edits) != 1 || len(got.Use.Loses) != 1 {
		t.Errorf("%+v", got.Use)
	}
}

func TestThePrefixTakesAKeyUnderAnyName(t *testing.T) {
	got := setup(nil).TryPrefix("ctrl+?")
	if len(got.Loses) != 1 || got.Loses[0].Action != Help || !slices.Equal(got.Loses[0].Left, []string{"prefix ?"}) {
		t.Errorf("loses %+v", got.Loses)
	}
	if got := setup(map[string]string{"new-tab": "ctrl+?"}).TryPrefix("ctrl+shift+/"); got.Why != WhyYours || got.Holder != NewTab {
		t.Errorf("%+v", got)
	}
}

func TestThePaletteWithNoneIsAlreadySo(t *testing.T) {
	if !setup(map[string]string{"palette": "prefix none"}).Try(Palette, AfterKey, "").Same {
		t.Error("it has only the key it always keeps")
	}
}

func TestTryAgainAfterAMistake(t *testing.T) {
	u := setup(nil)
	u.Written = []string{"new-tab"}
	if got := u.Try(NewTab, DirectKey, "ctrl+t"); got.Same || got.Use == nil || !slices.Equal(got.Use.Edits, []Edit{{Name: "new-tab", Gone: true}}) {
		t.Errorf("%+v", got)
	}
	if got := setup(nil).Try(Palette, AfterKey, "t").Swap.Drops; len(got) != 0 {
		t.Errorf("what is handed over is said to go: %v", got)
	}
	u = setup(nil)
	u.Settings.Prefix = "ctrl+?"
	if got := u.Try(NewTab, DirectKey, "ctrl+shift+/"); got.Why != WhyPrefix {
		t.Errorf("the prefix under another name: %+v", got)
	}
}

func loses(w *Way) string {
	var out []string
	for _, l := range w.Loses {
		out = append(out, string(l.Action)+" "+l.Key)
	}
	return strings.Join(out, ", ")
}

func TestDefaultSaysAllThatGoes(t *testing.T) {
	for name, tc := range map[string]struct {
		own   map[string]string
		a     Action
		loses string
	}{
		"one plugin here, one not":  {map[string]string{"focus-left": "", "tally.reset": "ctrl+shift+h", "gone.cmd": "ctrl+shift+left"}, FocusLeft, "tally.reset ctrl+shift+h, gone.cmd ctrl+shift+left"},
		"one not here":              {map[string]string{"new-tab": "ctrl+n", "gone.cmd": "ctrl+t"}, NewTab, "gone.cmd ctrl+t"},
		"one not here, after":       {map[string]string{"new-tab": "ctrl+n", "gone.cmd": "prefix ctrl+t"}, NewTab, "gone.cmd prefix ctrl+t"},
		"held, and goes to the tab": {map[string]string{"board": "prefix ctrl+y", "new-tab": "ctrl+y"}, "tally.add", "new-tab ctrl+y, board prefix ctrl+y"},
	} {
		got := setup(tc.own).Default(tc.a)
		if got.Use == nil || loses(got.Use) != tc.loses {
			t.Errorf("%s: %+v", name, got.Use)
			continue
		}
		then := setup(made(tc.own, got.Use))
		if p := append(OwnProblems(then.Settings), then.Keymap().PluginProblems...); len(p) != 0 {
			t.Errorf("%s: problems %v", name, p)
		}
		for _, kind := range []Kind{DirectKey, AfterKey} {
			if have, want := then.Keymap().keysOf(tc.a, kind), setup(nil).Keymap().keysOf(tc.a, kind); !slices.Equal(have, want) {
				t.Errorf("%s: it has %v, want %v", name, have, want)
			}
		}
	}
}

// Leaving things alone never takes a key the action has.
func TestLeavingTakesNothing(t *testing.T) {
	u := setup(map[string]string{"gone.cmd": "super+k"})
	if got := u.Default(Palette); !got.Same {
		t.Errorf("the palette is as it comes: %+v", got)
	}
	if got := setup(map[string]string{"new-tab": "ctrl+?"}).Default(Help); got.Holder != NewTab || got.Leave != nil {
		t.Errorf("%+v", got)
	}
	u = setup(nil)
	u.Written = []string{"focus-left"}
	got := u.Try(FocusLeft, DirectKey, "ctrl+shift+left")
	if got.Use == nil || !slices.Equal(got.Use.Edits, []Edit{{Name: "focus-left", Gone: true}}) || len(got.Use.Drops) != 0 {
		t.Errorf("only the mistake goes: %+v", got.Use)
	}
}

// A key can be given to more than one action in the file. Only one gets it, so
// the others are in the way too, or are said not to have it, once that one
// lets go.
func TestAKeyTheFileGivesToMoreThanOne(t *testing.T) {
	problems := func(u Setup) (out []string) {
		for _, p := range append(OwnProblems(u.Settings), u.Keymap().PluginProblems...) {
			out = append(out, p.Name)
		}
		return out
	}
	usual := setup(nil).Keymap()
	for _, own := range []map[string]string{
		{"board": "prefix f", "global-float": "prefix f"},
		{"forum": "prefix f", "board": "prefix f"},
		{"forum": "prefix f", "board": "prefix f", "global-float": "prefix f"},
	} {
		d := setup(own).Default("forum")
		if d.Use == nil {
			t.Fatalf("%q: the default changes nothing: %+v", own, d)
		}
		then := setup(made(own, d.Use))
		if got, want := then.Keymap().keysOf("forum", AfterKey), usual.keysOf("forum", AfterKey); !slices.Equal(got, want) {
			t.Errorf("%q: forum is back to %q, not %q: %+v", own, got, want, d.Use.Edits)
		}
		if p := problems(then); len(p) > 0 {
			t.Errorf("%q: still wrong after: %q", own, p)
		}
	}

	// A plugin's key after the prefix does nothing while anything has it as a
	// direct key, and here two are given it.
	three := map[string]string{"board": "ctrl+n prefix h", "forum": "ctrl+y prefix ctrl+t", "settings": "ctrl+y"}
	if got := setup(made(three, setup(three).Default("tally.add").Use)).Keymap(); !got.has("tally.add", AfterKey, "ctrl+y") {
		t.Errorf("tally.add isn't back on prefix ctrl+y")
	}

	own := map[string]string{"gone.cmd": `ctrl+shift+\ prefix ctrl+y`}
	swap := setup(own).Try("tally.add", AfterKey, "|").Swap
	if swap == nil {
		t.Fatal("no swap for prefix |")
	}
	then := setup(made(own, swap))
	if !then.Keymap().has("global-float", AfterKey, "ctrl+y") || slices.Contains(problems(then), "gone.cmd") && !slices.Contains(problems(setup(own)), "gone.cmd") {
		t.Errorf("swapped: %+v, wrong: %q", swap.Edits, problems(then))
	}
	if !strings.Contains(loses(swap), "gone.cmd") {
		t.Errorf("gone.cmd isn't said to lose its key: %+v", swap.Loses)
	}

	own = map[string]string{"tally.reset": "ctrl+shift+h"}
	use := setup(own).Try("tally.show", DirectKey, "ctrl+shift+h").Use
	if use == nil {
		t.Fatal("tally.show can't have ctrl+shift+h")
	}
	if then = setup(made(own, use)); !then.Keymap().has("tally.show", DirectKey, "ctrl+shift+h") || len(problems(then)) > 0 {
		t.Errorf("given: %+v, wrong: %q", use.Edits, problems(then))
	}
}

// A key three are given can be moved off the one that has it, and one that two
// are given by other names of the press can be taken by a third.
func TestLettingGoOfASharedKey(t *testing.T) {
	own := map[string]string{"board": "ctrl+y", "forum": "ctrl+y", "zoom": "ctrl+y"}
	has, _ := setup(own).Keymap().Direct("ctrl+y")
	w := setup(own).Try(has, DirectKey, "ctrl+p").Use
	if w == nil {
		t.Fatal("it can't be moved")
	}
	then := setup(made(own, w))
	if gets, _ := then.Keymap().Direct("ctrl+y"); gets == has || own[string(gets)] == "" || len(OwnProblems(then.Settings)) > 0 {
		t.Errorf("ctrl+y does %q after %+v: %v", gets, w.Edits, OwnProblems(then.Settings))
	}

	own = map[string]string{"close-tab": "ctrl+?", "forum": "ctrl+shift+/"}
	if got := setup(own).Try("focus-left", DirectKey, "ctrl+shift+?"); got.Use == nil || !got.Use.Keymap.has("focus-left", DirectKey, got.Key) {
		t.Errorf("focus-left can't have it: %+v", got)
	}
}
