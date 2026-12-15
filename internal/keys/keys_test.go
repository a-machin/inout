package keys

import (
	"bytes"
	"io"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/settings"
)

func defaults(t *testing.T) settings.Settings {
	t.Helper()
	s, err := settings.Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestResolveDefaultsAndOverride(t *testing.T) {
	km := Resolve(defaults(t))
	direct := map[string]Action{
		"ctrl+t": NewTab, "ctrl+shift+n": NextTab, "ctrl+shift+p": PrevTab,
		"ctrl+alt+up":   MoveTabEarlier,
		"ctrl+alt+down": MoveTabLater,
		"ctrl+x":        CopyMode, "ctrl+shift+b": FocusList, "ctrl+alt+p": Palette,
	}
	for k, want := range direct {
		if got, ok := km.Direct(k); !ok || got != want {
			t.Errorf("Direct(%q) = %q, %v; want %q", k, got, ok, want)
		}
	}
	if _, ok := km.Direct("j"); ok {
		t.Error("j is not a direct key")
	}
	after := map[string]Action{
		"t": NewTab, "c": NewClaudeTab, "n": NextTab, "p": PrevTab, "1": GoToTab(1), "9": GoToTab(9),
		"<": MoveTabEarlier, ">": MoveTabLater, "x": CloseTab, "r": RenameTab, "[": CopyMode,
		":": Palette, "/": Palette, "R": Rail, "z": Zoom, "d": Detach, "Q": QuitAll,
	}
	for k, want := range after {
		if got, ok := km.AfterPrefix(k); !ok || got != want {
			t.Errorf("AfterPrefix(%q) = %q, %v; want %q", k, got, ok, want)
		}
	}
	for _, k := range []string{"G", "0", "q", "ctrl+j"} {
		if a, ok := km.AfterPrefix(k); ok {
			t.Errorf("AfterPrefix(%q) = %q; want nothing", k, a)
		}
	}

	log.SetOutput(io.Discard) // the unknown name is logged
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	s := defaults(t)
	s.Keys = map[string]string{"next-tab": "ctrl+]", "close-tab": "ctrl+w", "copy-mode": "", "no-such-action": "ctrl+q"}
	km = Resolve(s)
	if a, ok := km.Direct("ctrl+]"); !ok || a != NextTab {
		t.Errorf("override: Direct(ctrl+]) = %q, %v", a, ok)
	}
	if _, ok := km.Direct("ctrl+shift+n"); ok {
		t.Error("the overridden ctrl+shift+n still acts")
	}
	if a, ok := km.Direct("ctrl+w"); !ok || a != CloseTab {
		t.Errorf("an action with no direct key gets one: %q, %v", a, ok)
	}
	if _, ok := km.Direct("ctrl+x"); ok {
		t.Error("an empty override should leave copy-mode without a direct key")
	}
	if _, ok := km.Direct("ctrl+q"); ok {
		t.Error("an unknown action name should be ignored")
	}
	if a, _ := km.AfterPrefix("n"); a != NextTab {
		t.Error("overrides leave the prefix keys alone")
	}
}

func TestPrefixPrefixSendsPrefix(t *testing.T) {
	km := Resolve(defaults(t))
	if km.Prefix() != "ctrl+b" {
		t.Fatal(km.Prefix())
	}
	if a, ok := km.AfterPrefix("ctrl+b"); !ok || a != SendToTab {
		t.Fatalf("prefix twice = %q, %v", a, ok)
	}
	s := defaults(t)
	s.Prefix = "ctrl+a"
	km = Resolve(s)
	if a, ok := km.AfterPrefix("ctrl+a"); !ok || a != SendToTab {
		t.Fatalf("a custom prefix twice = %q, %v", a, ok)
	}
	if _, ok := km.AfterPrefix("ctrl+b"); ok {
		t.Fatal("the default prefix acts after a custom one")
	}
}

func TestDirectKeyAfterPrefixGoesToTheTab(t *testing.T) {
	km := Resolve(defaults(t))
	for _, k := range []string{"ctrl+x", "ctrl+t", "ctrl+shift+n", "ctrl+alt+p"} {
		if a, ok := km.AfterPrefix(k); !ok || a != SendToTab {
			t.Errorf("prefix then %s = %q, %v; want it sent to the tab", k, a, ok)
		}
	}
	s := defaults(t)
	s.Keys = map[string]string{"close-tab": "ctrl+w"}
	if a, _ := Resolve(s).AfterPrefix("ctrl+w"); a != SendToTab {
		t.Errorf("an overridden direct key after the prefix = %q", a)
	}
	if a, _ := Resolve(s).AfterPrefix("x"); a != CloseTab {
		t.Error("the prefix's own keys still act")
	}
}

func TestStripGroups(t *testing.T) {
	got := Resolve(defaults(t)).HintGroups()
	want := []HintGroup{
		{"Tabs", []Hint{{"ctrl+t", "new"}, {"ctrl+shift+n/p", "next/prev"}, {"ctrl+alt+up/down", "move up/down"}}},
		{"Claude", []Hint{{"ctrl+shift+o", "record"}}},
		{"View", []Hint{{`ctrl+\`, "float"}, {"ctrl+x", "copy"}, {"ctrl+alt+p", "palette"}, {"ctrl+shift+e", "notes"}}},
		{"", []Hint{{"ctrl+shift+?", "help"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("groups %+v\nwant   %+v", got, want)
	}
}

func TestStripPairsOnlyWhenBothHaveKeys(t *testing.T) {
	s := defaults(t)
	s.Keys = map[string]string{"prev-tab": "", "move-tab-later": "alt+j"}
	got := Resolve(s).HintGroups()[0].Hints
	want := []Hint{{"ctrl+t", "new"}, {"ctrl+shift+n", "next"}, {"ctrl+alt+up/alt+j", "move up/down"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tabs %+v\nwant %+v", got, want)
	}
}

func TestPopupGroups(t *testing.T) {
	groups := Resolve(defaults(t)).Popup()
	var titles []string
	for _, g := range groups {
		titles = append(titles, g.Title)
	}
	if !reflect.DeepEqual(titles, []string{"Tabs", "Projects", "Claude", "View"}) {
		t.Fatalf("titles %v", titles)
	}
	keysOf := func(g PopupGroup) []string {
		var out []string
		for _, it := range g.Items {
			out = append(out, it.Key)
		}
		return out
	}
	if got, want := keysOf(groups[0]), []string{"t", "", "n", "p", "1-9", "<", ">", "x", "r", "L", "H"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Tabs %v, want %v", got, want)
	}
	if got, want := keysOf(groups[1]), []string{"o", "m", "f", "space", "S"}; !reflect.DeepEqual(got, want) || groups[1].Items[0].Action != ProjectPicker || groups[1].Items[1].Action != MoveTab || groups[1].Items[2].Action != Forum || groups[1].Items[3].Action != Harness || groups[1].Items[4].Action != TopHarness {
		t.Errorf("Projects %v, want %v for the project picker, move tab, the forum, the harness and the top-level harness", got, want)
	}
	if got, want := keysOf(groups[2]), []string{"c", "g", "N", "b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Claude %v, want %v", got, want)
	}
	if got, want := keysOf(groups[3]), []string{"[", "P", ": /", `\`, "R", "z", "d", "Q", "?", ",", "e", "ctrl+b", "direct key"}; !reflect.DeepEqual(got, want) {
		t.Errorf("View %v, want %v", got, want)
	}
	if groups[2].Items[0].Label != "New Claude tab" {
		t.Errorf("label %q", groups[2].Items[0].Label)
	}
	for _, g := range groups {
		for _, it := range g.Items {
			if it.Label == "" {
				t.Errorf("%s has no label", it.Key)
			}
		}
	}
}

func TestHarnessDirectKeys(t *testing.T) {
	km := Resolve(defaults(t))
	for key, want := range map[string]Action{"ctrl+shift+s": Harness, "ctrl+space": TopHarness} {
		if got, _ := km.Direct(key); got != want {
			t.Errorf("%s is %q, want %q", key, got, want)
		}
	}
}

func TestTopHarnessPrefixKeys(t *testing.T) {
	km := Resolve(defaults(t))
	for _, key := range []string{"S"} {
		if got, _ := km.AfterPrefix(key); got != TopHarness {
			t.Errorf("prefix %s is %q, want %q", key, got, TopHarness)
		}
	}
	if got, _ := km.AfterPrefix("space"); got != Harness {
		t.Errorf("prefix space is %q, want %q", got, Harness)
	}
}

func TestEveryActionHasALabel(t *testing.T) {
	for _, a := range All() {
		if a.Label() == "" || a.Label() == string(a) {
			t.Errorf("%s has no label", a)
		}
	}
}

func TestKeyForShowsTheKeysAsTheUserHasThem(t *testing.T) {
	s := defaults(t)
	s.Keys = map[string]string{"new-tab": "ctrl+n", "next-tab": ""}
	km := Resolve(s)
	for a, want := range map[Action]string{
		NewTab: "ctrl+n", PrevTab: "ctrl+shift+p", NextTab: "ctrl+b n", CloseTab: "ctrl+b x",
		GoToTab(3): "ctrl+b 3", QuitAll: "ctrl+b Q", Palette: "ctrl+alt+p",
	} {
		if got := km.KeyFor(a); got != want {
			t.Errorf("KeyFor(%s) = %q, want %q", a, got, want)
		}
	}
}

func TestFloatKeys(t *testing.T) {
	km := Resolve(defaults(t))
	if a, ok := km.Direct(`ctrl+\`); !ok || a != Float {
		t.Fatalf(`ctrl+\ does %q`, a)
	}
	if a, ok := km.AfterPrefix(`\`); !ok || a != Float {
		t.Fatalf(`prefix \ does %q`, a)
	}
	// The prefix then ctrl+\ sends a real ctrl+\ to the terminal.
	if a, ok := km.AfterPrefix(`ctrl+\`); !ok || a != SendToTab {
		t.Fatalf(`prefix ctrl+\ does %q`, a)
	}
	if Float.Label() != "Floating space" {
		t.Fatalf("label %q", Float.Label())
	}
}

func TestGoToNeedsYouKeys(t *testing.T) {
	km := Resolve(defaults(t))
	if a, ok := km.Direct("ctrl+shift+g"); !ok || a != GoToNeedsYou {
		t.Fatalf("ctrl+shift+g does %q, %v", a, ok)
	}
	if a, ok := km.AfterPrefix("g"); !ok || a != GoToNeedsYou {
		t.Fatalf("prefix g does %q, %v", a, ok)
	}
	if GoToNeedsYou.Label() != "Go to what needs me" {
		t.Fatalf("label %q", GoToNeedsYou.Label())
	}
	if got := km.KeyFor(GoToNeedsYou); got != "ctrl+shift+g" {
		t.Fatalf("KeyFor %q", got)
	}
	// The strip shows it beside the waiting count, not in its groups.
	for _, g := range km.HintGroups() {
		for _, h := range g.Hints {
			if h.Key == "ctrl+shift+g" {
				t.Fatalf("the strip's groups show it: %+v", g)
			}
		}
	}

	s := defaults(t)
	s.Keys = map[string]string{"go-to-needs-you": "ctrl+g"}
	km = Resolve(s)
	if a, ok := km.Direct("ctrl+g"); !ok || a != GoToNeedsYou {
		t.Fatalf("rebound: ctrl+g does %q, %v", a, ok)
	}
	if _, ok := km.Direct("ctrl+shift+g"); ok {
		t.Fatal("the old key still acts after rebinding")
	}
	if got := km.KeyFor(GoToNeedsYou); got != "ctrl+g" {
		t.Fatalf("KeyFor after rebinding %q", got)
	}
	if a, _ := km.AfterPrefix("g"); a != GoToNeedsYou {
		t.Fatal("rebinding the direct key moved prefix g")
	}
}

func TestValidName(t *testing.T) {
	for _, k := range []string{"ctrl+shift+y", "T", "tab", "alt+enter", "f12", "f1", "f20", "super+meta+hyper+x", "pgdown", "+", "ctrl++"} {
		if !ValidName(k) {
			t.Errorf("ValidName(%q) = false, want true", k)
		}
	}
	for _, k := range []string{"ctrl+", "ctrl+banana", "", "shift+shift", "ctrl+ctrl+a", "f21", "f0", "ab", "ctrl+ab"} {
		if ValidName(k) {
			t.Errorf("ValidName(%q) = true, want false", k)
		}
	}
}

func TestReservedKeys(t *testing.T) {
	s := defaults(t)
	s.Keys = map[string]string{"next-tab": "ctrl+shift+m"}
	km := Resolve(s)
	direct := km.DirectKeys()
	for _, k := range []string{"ctrl+t", "ctrl+shift+m"} {
		if !slices.Contains(direct, k) {
			t.Errorf("DirectKeys %v lacks %s", direct, k)
		}
	}
	if slices.Contains(direct, "ctrl+shift+n") {
		t.Error("DirectKeys still holds the replaced ctrl+shift+n")
	}
	prefix := km.PrefixKeys()
	for _, k := range []string{"t", "5", "space", "ctrl+b"} {
		if !slices.Contains(prefix, k) {
			t.Errorf("PrefixKeys %v lacks %s", prefix, k)
		}
	}
}

func tallyKeys() []PluginKey {
	return []PluginKey{
		{Key: "prefix T", Command: "tally.reset", Label: "reset this tab"},
		{Key: "ctrl+shift+y", Command: "tally.panel", Label: "show panel"},
	}
}

func TestPluginKeys(t *testing.T) {
	km := Resolve(defaults(t)).WithPlugins(tallyKeys())
	if a, ok := km.AfterPrefix("T"); !ok || a != "tally.reset" {
		t.Errorf("AfterPrefix(T) = %q, %v", a, ok)
	}
	if a, ok := km.Direct("ctrl+shift+y"); !ok || a != "tally.panel" {
		t.Errorf("Direct(ctrl+shift+y) = %q, %v", a, ok)
	}
	if got := km.KeyFor("tally.reset"); got != "ctrl+b T" {
		t.Errorf("KeyFor(tally.reset) = %q", got)
	}
	if got := km.DirectKey("tally.panel"); got != "ctrl+shift+y" {
		t.Errorf("DirectKey(tally.panel) = %q", got)
	}
	if !km.IsPlugin("tally.reset") || km.IsPlugin(NewTab) || km.IsPlugin("nope.x") {
		t.Error("IsPlugin is wrong")
	}
	pop := km.Popup()
	last := pop[len(pop)-1]
	if last.Title != "Plugins" || len(last.Items) != 1 || last.Items[0].Key != "T" || last.Items[0].Label != "reset this tab" || last.Items[0].Action != "tally.reset" {
		t.Errorf("popup's last group = %+v", last)
	}
	if pop[len(pop)-2].Title != "View" {
		t.Errorf("Plugins doesn't follow View: %+v", pop)
	}
	hg := km.HintGroups()
	lg := hg[len(hg)-1]
	if lg.Title == "" { // the untitled group stays last, for the strip
		lg = hg[len(hg)-2]
	}
	if lg.Title != "Plugins" || len(lg.Hints) != 1 || lg.Hints[0] != (Hint{"ctrl+shift+y", "show panel"}) {
		t.Errorf("strip's last group = %+v", lg)
	}
	// The keymap it came from is untouched.
	base := Resolve(defaults(t))
	if _, ok := base.AfterPrefix("T"); ok {
		t.Error("WithPlugins changed the keymap it was called on")
	}
	if g := base.Popup(); g[len(g)-1].Title == "Plugins" {
		t.Error("no plugins, but a Plugins group")
	}
}

func TestRebindPluginKey(t *testing.T) {
	quiet := func() {
		log.SetOutput(io.Discard)
		t.Cleanup(func() { log.SetOutput(os.Stderr) })
	}
	quiet()
	s := defaults(t)
	s.Keys = map[string]string{"tally.panel": "ctrl+shift+u"}
	km := Resolve(s).WithPlugins(tallyKeys())
	if a, ok := km.Direct("ctrl+shift+u"); !ok || a != "tally.panel" {
		t.Errorf("rebound key: %q, %v", a, ok)
	}
	if _, ok := km.Direct("ctrl+shift+y"); ok {
		t.Error("the old key still acts")
	}
	s.Keys = map[string]string{"tally.panel": ""}
	km = Resolve(s).WithPlugins(tallyKeys())
	if _, ok := km.Direct("ctrl+shift+y"); ok || km.DirectKey("tally.panel") != "" {
		t.Error("an empty setting should leave it with no key")
	}
	if a, _ := km.AfterPrefix("T"); a != "tally.reset" {
		t.Error("unrelated plugin key changed")
	}

	var buf bytes.Buffer
	log.SetOutput(&buf)
	s.Keys = map[string]string{"nope.x": "ctrl+k"}
	km = Resolve(s).WithPlugins(tallyKeys())
	if n := strings.Count(buf.String(), "nope.x"); n != 1 {
		t.Errorf("unknown name logged %d times: %q", n, buf.String())
	}
	if _, ok := km.Direct("ctrl+k"); ok {
		t.Error("an unknown name took a key")
	}
	if a, _ := km.Direct("ctrl+shift+y"); a != "tally.panel" {
		t.Error("something else changed")
	}
	buf.Reset()
	Resolve(s) // Resolve itself doesn't log it
	if buf.Len() != 0 {
		t.Errorf("Resolve logged: %q", buf.String())
	}
}

func TestPluginKeyClashes(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	km := Resolve(defaults(t)).WithPlugins([]PluginKey{
		{Key: "prefix t", Command: "a.one", Label: "one"},          // InOut's new tab
		{Key: "prefix ctrl+x", Command: "a.two", Label: "two"},     // passes through to the tab
		{Key: "prefix ctrl+b", Command: "a.three", Label: "three"}, // the prefix again
		{Key: "ctrl+t", Command: "a.four", Label: "four"},          // InOut's direct key
		{Key: "prefix T", Command: "a.five", Label: "five"},
		{Key: "prefix T", Command: "b.five", Label: "five too"}, // later plugin loses
		{Key: "ctrl+shift+y", Command: "a.six", Label: "six"},
	})
	if a, _ := km.AfterPrefix("t"); a != NewTab {
		t.Errorf("t = %q", a)
	}
	if a, _ := km.AfterPrefix("ctrl+x"); a != SendToTab {
		t.Errorf("ctrl+x = %q", a)
	}
	if a, _ := km.AfterPrefix("ctrl+b"); a != SendToTab {
		t.Errorf("ctrl+b = %q", a)
	}
	if a, _ := km.Direct("ctrl+t"); a != NewTab {
		t.Errorf("ctrl+t = %q", a)
	}
	if a, _ := km.AfterPrefix("T"); a != "a.five" {
		t.Errorf("T = %q", a)
	}
	if km.IsPlugin("b.five") && km.KeyFor("b.five") != "" {
		t.Errorf("the later plugin kept T: %q", km.KeyFor("b.five"))
	}
	if n := strings.Count(buf.String(), "\n"); n != 5 {
		t.Errorf("want 5 log lines, got %d:\n%s", n, buf.String())
	}

	// A setting that moves a later plugin's command onto an earlier plugin's key.
	buf.Reset()
	s := defaults(t)
	s.Keys = map[string]string{"b.panel": "ctrl+shift+y"}
	km = Resolve(s).WithPlugins([]PluginKey{
		{Key: "ctrl+shift+y", Command: "a.six", Label: "six"},
		{Key: "ctrl+shift+u", Command: "b.panel", Label: "panel"},
	})
	if a, _ := km.Direct("ctrl+shift+y"); a != "a.six" {
		t.Errorf("earlier plugin lost its key: %q", a)
	}
	if km.DirectKey("b.panel") != "" {
		t.Errorf("later plugin kept %q", km.DirectKey("b.panel"))
	}
	if strings.Count(buf.String(), "\n") != 1 {
		t.Errorf("want one log line: %q", buf.String())
	}
}

func TestPluginSettingNeverDisplacesBuiltIn(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	s := defaults(t)
	s.Keys = map[string]string{"tally.panel": "ctrl+t"} // new tab's default key
	km := Resolve(s).WithPlugins(tallyKeys())
	if a, _ := km.Direct("ctrl+t"); a != NewTab {
		t.Errorf("ctrl+t = %q", a)
	}
	if km.DirectKey("tally.panel") != "" {
		t.Errorf("plugin kept %q", km.DirectKey("tally.panel"))
	}
	if strings.Count(buf.String(), "\n") != 1 {
		t.Errorf("want one log line: %q", buf.String())
	}
	// Free once A moves the built-in off it.
	buf.Reset()
	s.Keys = map[string]string{"tally.panel": "ctrl+t", "new-tab": "ctrl+n"}
	km = Resolve(s).WithPlugins(tallyKeys())
	if a, _ := km.Direct("ctrl+t"); a != "tally.panel" {
		t.Errorf("ctrl+t = %q after the built-in moved", a)
	}
	if a, _ := km.Direct("ctrl+n"); a != NewTab || buf.Len() != 0 {
		t.Errorf("new-tab = %q, log %q", a, buf.String())
	}
	// A key A gave a built-in is held too.
	buf.Reset()
	s.Keys = map[string]string{"tally.panel": "ctrl+w", "close-tab": "ctrl+w"}
	km = Resolve(s).WithPlugins(tallyKeys())
	if a, _ := km.Direct("ctrl+w"); a != CloseTab || km.DirectKey("tally.panel") != "" {
		t.Errorf("ctrl+w = %q, plugin key %q", a, km.DirectKey("tally.panel"))
	}
}

func TestUnknownNamesBeforeAndAfterPlugins(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	s := defaults(t)
	s.Keys = map[string]string{"tally.panel": "ctrl+k", "nonsense": "ctrl+q"}
	km := Resolve(s)
	km.WithPlugins(nil)
	if out := buf.String(); strings.Contains(out, "tally.panel") || strings.Count(out, "nonsense") != 1 {
		t.Errorf("nil: %q", out)
	}
	buf.Reset()
	km.WithPlugins([]PluginKey{})
	if out := buf.String(); strings.Count(out, "tally.panel") != 1 || strings.Count(out, "nonsense") != 1 {
		t.Errorf("empty: %q", out)
	}
}

func TestDuplicatePluginIdsLogged(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	s := defaults(t)
	s.Keys = map[string]string{"x.one": "ctrl+k"}
	km := Resolve(s).WithPlugins([]PluginKey{
		{Key: "ctrl+shift+y", Command: "x.one", Label: "one"},
		{Key: "ctrl+shift+u", Command: "x.one", Label: "again"},
		{Key: "ctrl+shift+i", Command: "new-tab", Label: "built-in name"},
	})
	out := buf.String()
	if strings.Count(out, `"new-tab"`) != 1 || strings.Contains(out, `"x.one"`) || strings.Contains(out, "doesn't exist") {
		t.Errorf("log: %q", out)
	}
	if a, _ := km.Direct("ctrl+k"); a != "x.one" {
		t.Errorf("x.one lost its key: %q", a)
	}
	if _, ok := km.Direct("ctrl+shift+y"); ok {
		t.Error("the setting should have replaced x.one's direct keys")
	}
}

func TestPluginCommandWithSeveralKeys(t *testing.T) {
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	two := []PluginKey{
		{Key: "prefix T", Command: "tally.reset", Label: "reset"},
		{Key: "ctrl+shift+y", Command: "tally.reset", Label: "reset"},
		{Key: "ctrl+shift+u", Command: "tally.reset", Label: "reset"},
	}
	km := Resolve(defaults(t)).WithPlugins(two)
	if a, _ := km.AfterPrefix("T"); a != "tally.reset" {
		t.Errorf("prefix T = %q", a)
	}
	for _, k := range []string{"ctrl+shift+y", "ctrl+shift+u"} {
		if a, _ := km.Direct(k); a != "tally.reset" {
			t.Errorf("%s = %q", k, a)
		}
	}
	if got := km.PluginKeys("tally.reset"); !slices.Equal(got, []string{"ctrl+b T", "ctrl+shift+y", "ctrl+shift+u"}) {
		t.Errorf("PluginKeys = %v", got)
	}
	if got := km.KeyFor("tally.reset"); got != "ctrl+b T" {
		t.Errorf("KeyFor = %q, want the first in manifest order", got)
	}

	// A setting replaces the direct keys and leaves the prefix key.
	s := defaults(t)
	s.Keys = map[string]string{"tally.reset": "ctrl+alt+k"}
	km = Resolve(s).WithPlugins(two)
	if a, _ := km.AfterPrefix("T"); a != "tally.reset" {
		t.Errorf("prefix T lost: %q", a)
	}
	if a, _ := km.Direct("ctrl+alt+k"); a != "tally.reset" {
		t.Errorf("setting's key = %q", a)
	}
	for _, k := range []string{"ctrl+shift+y", "ctrl+shift+u"} {
		if _, ok := km.Direct(k); ok {
			t.Errorf("%s still acts", k)
		}
	}
	s.Keys = map[string]string{"tally.reset": ""}
	km = Resolve(s).WithPlugins(two)
	if a, _ := km.AfterPrefix("T"); a != "tally.reset" || km.DirectKey("tally.reset") != "" {
		t.Error("empty setting should drop only the direct keys")
	}

	// Each entry meets the clash rules by itself.
	two[1].Key = "ctrl+t" // InOut's
	km = Resolve(defaults(t)).WithPlugins(two)
	if a, _ := km.Direct("ctrl+t"); a != NewTab {
		t.Errorf("ctrl+t = %q", a)
	}
	if a, _ := km.Direct("ctrl+shift+u"); a != "tally.reset" {
		t.Errorf("the entry after a clash was lost: %q", a)
	}
}

// A settings key for a plugin command binds even when the command kept no
// key of its own (its manifest key was taken, so the plugins message has no
// entry for it), and isn't logged as an unknown name.
func TestRebindCommandWithoutKeys(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	s := defaults(t)
	s.Keys = map[string]string{"tally.show": "ctrl+shift+y", "tally.quiet": "", "nope.x": "ctrl+k"}
	km := Resolve(s).WithPlugins([]PluginKey{}, PluginCommand{ID: "tally.show", Label: "Show panel"}, PluginCommand{ID: "tally.quiet", Label: "Quiet"})
	if a, ok := km.Direct("ctrl+shift+y"); !ok || a != "tally.show" {
		t.Errorf("the settings key: %q, %v", a, ok)
	}
	if !km.IsPlugin("tally.show") || len(km.PluginKeys("tally.show")) != 1 || km.PluginKeys("tally.show")[0] != "ctrl+shift+y" {
		t.Errorf("plugin keys %v", km.PluginKeys("tally.show"))
	}
	if strings.Contains(buf.String(), "tally.show") || strings.Contains(buf.String(), "tally.quiet") {
		t.Errorf("a command that exists was logged as unknown: %q", buf.String())
	}
	if !strings.Contains(buf.String(), "nope.x") {
		t.Errorf("a name no command has wasn't logged: %q", buf.String())
	}
	if _, ok := km.Direct("ctrl+k"); ok {
		t.Error("an unknown name took a key")
	}
}

// Precedence for a key is install order: an earlier plugin's settings key
// beats a later plugin's manifest key, and the other way round.
func TestSettingsKeyFollowsInstallOrder(t *testing.T) {
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	s := defaults(t)
	s.Keys = map[string]string{"a.x": "ctrl+shift+y"}
	a := PluginCommand{ID: "a.x", Label: "X", Plugin: "a"}
	b := PluginCommand{ID: "b.y", Label: "Y", Plugin: "b"}
	bKey := []PluginKey{{Key: "ctrl+shift+y", Command: "b.y", Label: "Y"}}

	km := Resolve(s).WithPlugins(bKey, a, b) // a is earlier
	if got, _ := km.Direct("ctrl+shift+y"); got != "a.x" {
		t.Errorf("a's settings key lost to the later plugin: %q", got)
	}
	km = Resolve(s).WithPlugins(bKey, b, a) // b is earlier
	if got, _ := km.Direct("ctrl+shift+y"); got != "b.y" {
		t.Errorf("b's manifest key lost to the later plugin's settings key: %q", got)
	}
}

// Ctrl+shift+t reopens the newest closed tab; the tab history has no direct
// key, only the prefix then H, and both are in the palette's list.
func TestReopenAndTabHistoryKeys(t *testing.T) {
	km := Resolve(defaults(t))
	if a, ok := km.Direct("ctrl+shift+t"); !ok || a != ReopenTab {
		t.Errorf("ctrl+shift+t = %q", a)
	}
	if a, ok := km.AfterPrefix("H"); !ok || a != TabHistory {
		t.Errorf("prefix H = %q", a)
	}
	if k := km.DirectKey(TabHistory); k != "" {
		t.Errorf("tab history has the direct key %q", k)
	}
	if ReopenTab.Label() != "Reopen closed tab" || TabHistory.Label() != "Tab history" {
		t.Errorf("labels %q, %q", ReopenTab.Label(), TabHistory.Label())
	}
	all := All()
	if !slices.Contains(all, ReopenTab) || !slices.Contains(all, TabHistory) {
		t.Errorf("All() %v", all)
	}
}

func TestDefaultKeyAliases(t *testing.T) {
	km := Resolve(defaults(t))
	for k, want := range map[string]Action{
		`ctrl+shift+\`: NextTab,
		"ctrl+alt+up":  MoveTabEarlier, "ctrl+alt+left": MoveTabEarlier,
		"ctrl+alt+down": MoveTabLater, "ctrl+alt+right": MoveTabLater,
		"ctrl+shift+,": Settings, "ctrl+<": Settings,
	} {
		if !ValidName(k) {
			t.Errorf("%q is not a valid key name", k)
		}
		if got, ok := km.Direct(k); !ok || got != want {
			t.Errorf("Direct(%q) = %q, %v; want %q", k, got, ok, want)
		}
	}
}

func TestRebindingReplacesEveryDefaultKey(t *testing.T) {
	s := defaults(t)
	s.Keys = map[string]string{"next-tab": "", "move-tab-later": "alt+j"}
	km := Resolve(s)
	for _, k := range []string{"ctrl+shift+n", `ctrl+shift+\`, "ctrl+alt+down", "ctrl+alt+right"} {
		if a, ok := km.Direct(k); ok {
			t.Errorf("%q still runs %q", k, a)
		}
	}
	if a, ok := km.Direct("alt+j"); !ok || a != MoveTabLater {
		t.Errorf("alt+j = %q, %v", a, ok)
	}
	if a, ok := km.Direct("ctrl+alt+up"); !ok || a != MoveTabEarlier {
		t.Error("an unrelated action lost its alias")
	}
}

// notesKeys are a built-in's keys in InOut's own groups (as the notes
// plugin's were before the window held them): one command with
// a direct key and a key after the prefix in View, one with only a direct
// key in Claude, and a tab bar key.
func notesKeys() []PluginKey {
	return []PluginKey{
		{Key: "ctrl+shift+w", Command: "x.open", Label: "Notes for this tab", Group: "View"},
		{Key: "prefix w", Command: "x.open", Label: "Notes for this tab", Group: "View"},
		{Key: "ctrl+shift+r", Command: "x.record", Label: "Claude's record for this tab", Group: "Claude"},
		{Key: "bar p", Command: "asks.keep", Label: "Keep this Ask", Group: "Claude"},
	}
}

func TestPluginKeyInGroup(t *testing.T) {
	km := Resolve(defaults(t)).WithPlugins(notesKeys())
	pop := km.Popup()
	var titles []string
	for _, g := range pop {
		titles = append(titles, g.Title)
	}
	if !slices.Equal(titles, []string{"Tabs", "Projects", "Claude", "View"}) {
		t.Fatalf("popup groups %v, want Tabs, Projects, Claude, View and no Plugins", titles)
	}
	view := pop[3].Items
	last := view[len(view)-1]
	if last != (PopupItem{Key: "w", Label: "Notes for this tab", Action: "x.open"}) {
		t.Errorf("View's last item = %+v, want the notes key after InOut's own", last)
	}
	if view[len(view)-2].Action != SendToTab {
		t.Errorf("the notes key isn't straight after InOut's own: %+v", view)
	}
	// A command with only a direct key is listed for help, with no key for the popup.
	claude := pop[2].Items
	if got := claude[len(claude)-1]; got != (PopupItem{Label: "Claude's record for this tab", Action: "x.record"}) {
		t.Errorf("Claude's last item = %+v", got)
	}
	for _, g := range pop {
		for _, it := range g.Items {
			if it.Action == "asks.keep" {
				t.Errorf("a tab bar key is in the popup: %+v", it)
			}
		}
	}
	// Ungrouped keys still go under Plugins.
	pop = Resolve(defaults(t)).WithPlugins(tallyKeys()).Popup()
	if pop[len(pop)-1].Title != "Plugins" {
		t.Errorf("an ungrouped key isn't under Plugins: %+v", pop)
	}
}

func TestStripPluginKeyInGroup(t *testing.T) {
	km := Resolve(defaults(t)).WithPlugins(notesKeys())
	var titles []string
	byTitle := map[string][]Hint{}
	for _, g := range km.HintGroups() {
		titles = append(titles, g.Title)
		byTitle[g.Title] = g.Hints
	}
	if !slices.Equal(titles, []string{"Tabs", "Claude", "View", ""}) {
		t.Fatalf("strip groups %v", titles)
	}
	view := byTitle["View"]
	if got := view[len(view)-1]; got != (Hint{"ctrl+shift+w", "notes for this tab"}) {
		t.Errorf("View's last hint = %+v, want the notes key after InOut's own", got)
	}
	// After InOut's own record key.
	if got := byTitle["Claude"]; len(got) != 2 || got[1] != (Hint{"ctrl+shift+r", "claude's record for this tab"}) {
		t.Errorf("Claude's hints = %+v", got)
	}
	for _, g := range km.HintGroups() {
		for _, h := range g.Hints {
			if strings.Contains(h.Key, "bar") || h.Key == "p" {
				t.Errorf("a tab bar key is in the strip: %+v", h)
			}
		}
	}
}

func TestBarKeys(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	km := Resolve(defaults(t)).WithPlugins(notesKeys())
	if a, ok := km.Bar("p"); !ok || a != "asks.keep" {
		t.Errorf("Bar(p) = %q, %v", a, ok)
	}
	if _, ok := km.Direct("bar p"); ok {
		t.Error("a tab bar key is bound as a direct key")
	}
	if _, ok := km.Direct("p"); ok {
		t.Error("a tab bar key is bound as a direct key")
	}
	if got := km.BarKeys("asks.keep"); !slices.Equal(got, []string{"p"}) {
		t.Errorf("BarKeys = %v", got)
	}
	if got := km.KeyFor("asks.keep"); got != "" {
		t.Errorf("KeyFor of a tab bar key = %q, want none (the palette can't press it)", got)
	}

	s := defaults(t)
	s.Keys = map[string]string{"asks.keep": "bar u"}
	km = Resolve(s).WithPlugins(notesKeys())
	if _, ok := km.Bar("p"); ok {
		t.Error("the manifest's tab bar key still acts after the setting moved it")
	}
	if a, ok := km.Bar("u"); !ok || a != "asks.keep" {
		t.Errorf("Bar(u) = %q, %v", a, ok)
	}

	// A direct key in the setting leaves the tab bar key where it is.
	s.Keys = map[string]string{"asks.keep": "ctrl+shift+u"}
	km = Resolve(s).WithPlugins(notesKeys())
	if a, _ := km.Bar("p"); a != "asks.keep" {
		t.Error("a direct key in the setting took the tab bar key away")
	}
	if a, _ := km.Direct("ctrl+shift+u"); a != "asks.keep" {
		t.Error("the setting's direct key isn't bound")
	}

	s.Keys = map[string]string{"asks.keep": ""}
	km = Resolve(s).WithPlugins(notesKeys())
	if _, ok := km.Bar("p"); ok {
		t.Error("an empty setting should leave it with no key")
	}

	buf.Reset()
	s.Keys = map[string]string{"asks.keep": "bar x"}
	km = Resolve(s).WithPlugins(notesKeys())
	if _, ok := km.Bar("x"); ok {
		t.Error("a key the tab bar uses itself was taken")
	}
	if !strings.Contains(buf.String(), `"bar x"`) {
		t.Errorf("not logged: %q", buf.String())
	}

	// The first plugin installed keeps a tab bar key two want.
	buf.Reset()
	km = Resolve(defaults(t)).WithPlugins([]PluginKey{
		{Key: "bar p", Command: "one.keep", Label: "Keep"},
		{Key: "bar p", Command: "two.keep", Label: "Keep too"},
	})
	if a, _ := km.Bar("p"); a != "one.keep" {
		t.Errorf("Bar(p) = %q, want the first plugin's", a)
	}
	if !strings.Contains(buf.String(), "two.keep") {
		t.Errorf("the lost key isn't logged: %q", buf.String())
	}
}

func TestBarKeyFree(t *testing.T) {
	for _, k := range []string{"p", "u", "Y"} {
		if !BarKeyFree(k) {
			t.Errorf("BarKeyFree(%q) = false", k)
		}
	}
	for _, k := range []string{"x", "r", "m", "-", "z", "j", "G", "5", "/", "ctrl+a", "pp", " "} {
		if BarKeyFree(k) {
			t.Errorf("BarKeyFree(%q) = true", k)
		}
	}
}

func TestPluginKeyShortLabel(t *testing.T) {
	km := Resolve(defaults(t)).WithPlugins([]PluginKey{
		{Key: "ctrl+shift+w", Command: "x.open", Label: "Notes for this tab", Short: "notes", Group: "View"},
		{Key: "prefix w", Command: "x.open", Label: "Notes for this tab", Short: "notes", Group: "View"},
		{Key: "bar p", Command: "asks.keep", Label: "Keep this Ask", Short: "keep"},
	})
	var hint Hint
	for _, g := range km.HintGroups() {
		if g.Title == "View" {
			hint = g.Hints[len(g.Hints)-1]
		}
	}
	if hint != (Hint{"ctrl+shift+w", "notes"}) {
		t.Errorf("strip hint %+v, want the short label", hint)
	}
	view := km.Popup()[3].Items
	if got := view[len(view)-1]; got.Key != "w" || got.Label != "notes" || got.Title != "Notes for this tab" {
		t.Errorf("popup item %+v, want the short label", got)
	}
	if got := km.BarLabel("asks.keep", "p"); got != "keep" {
		t.Errorf("BarLabel = %q", got)
	}
}

// TestKeysPageBindings is every key the Keys page lists and the named
// action it calls: the direct keys and the prefix keys from any block, and
// the keys inside a list block (Keymap.List). The moves j/k, h/l, gg and G
// are keys.Nav's, so they're in nav_test.go, not here.
func TestKeysPageBindings(t *testing.T) {
	km := Resolve(defaults(t))
	direct := map[string]Action{
		"ctrl+space":   TopHarness,
		"ctrl+shift+s": Harness,
		"ctrl+shift+h": FocusLeft, "ctrl+shift+left": FocusLeft,
		"ctrl+shift+j": FocusDown, "ctrl+shift+down": FocusDown,
		"ctrl+shift+k": FocusUp, "ctrl+shift+up": FocusUp,
		"ctrl+shift+l": FocusRight, "ctrl+shift+right": FocusRight,
		"ctrl+shift+b": FocusList,
		"ctrl+alt+up":  MoveTabEarlier, "ctrl+alt+left": MoveTabEarlier,
		"ctrl+alt+down": MoveTabLater, "ctrl+alt+right": MoveTabLater,
		"ctrl+shift+n": NextTab, "ctrl+shift+p": PrevTab,
		"ctrl+shift+g": GoToNeedsYou,
		"ctrl+t":       NewTab, "ctrl+shift+t": ReopenTab,
		"ctrl+alt+p": Palette, "ctrl+shift+?": Help,
		`ctrl+\`: Float, "ctrl+x": CopyMode,
	}
	for k, want := range direct {
		if got, ok := km.Direct(k); !ok || got != want {
			t.Errorf("Direct(%q) = %q, %v; want %q", k, got, ok, want)
		}
	}
	for _, k := range []string{"ctrl+alt+shift+h", "ctrl+h"} {
		if a, ok := km.Direct(k); ok {
			t.Errorf("Direct(%q) = %q; want nothing", k, a)
		}
	}
	after := map[string]Action{"space": Harness, "S": TopHarness, "c": NewClaudeTab, ":": Palette, "b": FocusList}
	for k, want := range after {
		if got, ok := km.AfterPrefix(k); !ok || got != want {
			t.Errorf("AfterPrefix(%q) = %q, %v; want %q", k, got, ok, want)
		}
	}
	// No prefix route to the blocks but b (column 2), no Home and no dock.
	for _, k := range []string{"h", "tab"} {
		if a, ok := km.AfterPrefix(k); ok {
			t.Errorf("AfterPrefix(%q) = %q; want nothing", k, a)
		}
	}
	list := map[string]Action{
		"enter": ListOpen, "space": ListFold, "esc": ListBack, "q": ListBack,
		"1": GoToTab(1), "9": GoToTab(9),
		"/": Search, "n": NewProject, "m": MoveTab, "a": Archive, "u": Restore,
		"x": CloseTab, "r": RenameTab, "o": Record,
		"tab": NextLink, "shift+tab": PrevLink,
		"J": MoveTabLater, "K": MoveTabEarlier,
	}
	for k, want := range list {
		if got, ok := km.List(k); !ok || got != want {
			t.Errorf("List(%q) = %q, %v; want %q", k, got, ok, want)
		}
	}
	for _, k := range []string{"0", "w", "z", "ctrl+shift+h"} {
		if a, ok := km.List(k); ok {
			t.Errorf("List(%q) = %q; want nothing", k, a)
		}
	}
}

// The tab bar, Home and the docked panel's actions are gone from what a
// user can pick, and a settings file that still names them resolves with
// those names set aside, as any unknown name is.
func TestOldActionNamesInSettingsAreSetAside(t *testing.T) {
	for _, a := range All() {
		if a == TabBar || a == Home || a == FocusPanel {
			t.Errorf("%q is still an action to pick", a)
		}
	}
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	s := defaults(t)
	s.Keys = map[string]string{"tab-bar": "ctrl+y", "home": "ctrl+o", "focus-panel": "ctrl+e"}
	km := Resolve(s).WithPlugins([]PluginKey{})
	for _, k := range []string{"ctrl+y", "ctrl+o", "ctrl+e"} {
		if a, ok := km.Direct(k); ok {
			t.Errorf("%q runs %q", k, a)
		}
	}
}

// Tally's peek leaves ctrl+shift+l, which focuses the block to the right.
func TestTallyPeekMoved(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "plugins", "tally", "inout-plugin.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); !strings.Contains(s, `key = "ctrl+alt+y"`) || strings.Contains(s, "ctrl+shift+l") {
		t.Errorf("tally's manifest doesn't give peek ctrl+alt+y in place of ctrl+shift+l:\n%s", s)
	}
}

// record-float and notes hold the notes plugin's keys and run its
// commands; the manifest still names those keys, and setting its entries
// aside says nothing, as nothing changed for A.
func TestNotesKeysHeldByWindowActions(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	km := Resolve(defaults(t)).WithPlugins([]PluginKey{
		{Key: "ctrl+shift+e", Command: "notes.open", Label: "Notes for this tab", Group: "View"},
		{Key: "prefix e", Command: "notes.open", Label: "Notes for this tab", Group: "View"},
		{Key: "ctrl+shift+o", Command: "notes.record", Label: "Claude's record for this tab", Group: "Claude"},
	})
	for k, want := range map[string]Action{"ctrl+shift+e": Notes, "ctrl+shift+o": RecordFloat} {
		if a, _ := km.Direct(k); a != want {
			t.Errorf("Direct(%q) = %q, want %q", k, a, want)
		}
	}
	if a, _ := km.AfterPrefix("e"); a != Notes {
		t.Errorf("AfterPrefix(e) = %q, want notes", a)
	}
	if RecordFloat.Forward() != "notes.record" || Notes.Forward() != "notes.open" || NewTab.Forward() != "" {
		t.Error("forwards")
	}
	if logged.Len() > 0 {
		t.Errorf("logged %q", logged.String())
	}
}

func TestCtrlSpaceAfterCtrlPrefixIsSpace(t *testing.T) {
	km := Resolve(defaults(t))
	if a, _ := km.AfterPrefix("ctrl+space"); a != Harness {
		t.Errorf("AfterPrefix(ctrl+space) = %q, want harness", a)
	}
	s := defaults(t)
	s.Prefix = "alt+a"
	if a, _ := Resolve(s).AfterPrefix("ctrl+space"); a != SendToTab {
		t.Errorf("after a prefix without ctrl, ctrl+space = %q, want send-to-tab (it's a direct key)", a)
	}
}

func TestMoveItemIsMoveTab(t *testing.T) {
	if MoveItem != MoveTab {
		t.Fatalf("MoveItem = %q, want %q", MoveItem, MoveTab)
	}
}

// TestKeysPageMap is one row per key on the Keys page, read against the
// page itself (canvas/Keys.dc.html) and not only the plan. The page
// says there is no prefix route to focus ("one way to learn"), but the
// plan, the spec and S14 name prefix b as focus-list (column 2) and those
// outrank that line, so b is bound and h stays unbound.
func TestKeysPageMap(t *testing.T) {
	km := Resolve(defaults(t))
	direct := []struct {
		key  string
		want Action
	}{
		{"ctrl+shift+h", FocusLeft}, {"ctrl+shift+j", FocusDown}, {"ctrl+shift+k", FocusUp}, {"ctrl+shift+l", FocusRight},
		{"ctrl+shift+left", FocusLeft}, {"ctrl+shift+down", FocusDown}, {"ctrl+shift+up", FocusUp}, {"ctrl+shift+right", FocusRight},
		{"ctrl+shift+b", FocusList}, {"ctrl+shift+s", Harness}, {"ctrl+space", TopHarness},
		{"ctrl+shift+n", NextTab}, {"ctrl+shift+p", PrevTab}, {"ctrl+shift+g", GoToNeedsYou},
		{"ctrl+t", NewTab}, {"ctrl+shift+t", ReopenTab}, {"ctrl+alt+p", Palette},
		{"ctrl+shift+?", Help}, {`ctrl+\`, Float}, {"ctrl+x", CopyMode},
		{"ctrl+shift+e", Notes}, {"ctrl+shift+o", RecordFloat}, {"ctrl+alt+up", MoveTabEarlier},
	}
	for _, r := range direct {
		if got, ok := km.Direct(r.key); !ok || got != r.want {
			t.Errorf("Direct(%q) = %q, %v; want %q", r.key, got, ok, r.want)
		}
	}
	for _, k := range []string{"ctrl+alt+shift+h", "ctrl+h"} {
		if a, ok := km.Direct(k); ok {
			t.Errorf("Direct(%q) = %q; want nothing", k, a)
		}
	}
	// ctrl+shift+j/k focus; they no longer move the tab.
	for _, k := range []string{"ctrl+shift+j", "ctrl+shift+k"} {
		if a, _ := km.Direct(k); a == MoveTabLater || a == MoveTabEarlier {
			t.Errorf("Direct(%q) = %q, want a focus move", k, a)
		}
	}
	prefix := []struct {
		key  string
		want Action
	}{
		{"space", Harness}, {"S", TopHarness}, {"c", NewClaudeTab}, {"f", Forum}, {"g", GoToNeedsYou},
		{"o", ProjectPicker}, {":", Palette}, {"/", Palette}, {"?", Help}, {"R", Rail}, {`\`, Float},
		{"b", FocusList}, {"N", Notifications}, {"x", CloseTab}, {"r", RenameTab}, {"L", ReloadTab}, {"e", Notes},
		{"t", NewTab}, {"n", NextTab}, {"p", PrevTab}, {"1", GoToTab(1)}, {"9", GoToTab(9)},
	}
	for _, r := range prefix {
		if got, ok := km.AfterPrefix(r.key); !ok || got != r.want {
			t.Errorf("AfterPrefix(%q) = %q, %v; want %q", r.key, got, ok, r.want)
		}
	}
	for _, k := range []string{"h", "tab"} {
		if a, ok := km.AfterPrefix(k); ok {
			t.Errorf("AfterPrefix(%q) = %q; want nothing", k, a)
		}
	}
	list := []struct {
		key  string
		want Action
	}{
		{"/", Search}, {"u", Restore}, {"o", Record}, {"J", MoveTabLater}, {"K", MoveTabEarlier},
		{"enter", ListOpen}, {"space", ListFold}, {"esc", ListBack}, {"q", ListBack},
		{"n", NewProject}, {"m", MoveTab}, {"a", Archive}, {"x", CloseTab}, {"r", RenameTab},
		{"tab", NextLink}, {"shift+tab", PrevLink}, {"1", GoToTab(1)},
	}
	for _, r := range list {
		if got, ok := km.List(r.key); !ok || got != r.want {
			t.Errorf("List(%q) = %q, %v; want %q", r.key, got, ok, r.want)
		}
	}
}

func TestCtrlSpaceAfterPrefix(t *testing.T) {
	km := Resolve(defaults(t))
	if km.Prefix() != "ctrl+b" {
		t.Skipf("default prefix is %q", km.Prefix())
	}
	if a, _ := km.AfterPrefix("ctrl+space"); a != Harness {
		t.Errorf("AfterPrefix(ctrl+space) = %q, want harness", a)
	}
}
