package keys

import (
	"bytes"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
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
		"<": MoveTabEarlier, ">": MoveTabLater, "x": CloseTab, "r": RenameTab, "[": CopyMode, "h": Grab,
		":": Palette, "/": Palette, "z": Zoom, "d": Detach, "Q": QuitAll,
	}
	for k, want := range after {
		if got, ok := km.AfterPrefix(k); !ok || got != want {
			t.Errorf("AfterPrefix(%q) = %q, %v; want %q", k, got, ok, want)
		}
	}
	for _, k := range []string{"T", "0", "ctrl+j"} {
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

func TestHarnessDirectKeys(t *testing.T) {
	km := Resolve(defaults(t))
	for key, want := range map[string]Action{"ctrl+shift+s": Harness, "ctrl+space": TopHarness} {
		if got, _ := km.Direct(key); got != want {
			t.Errorf("%s is %q, want %q", key, got, want)
		}
	}
}

// macOS can take ctrl+space for its input sources and Warp for its own agent,
// so another key opens the main harness, and is the one InOut shows.
func TestMainHarnessKeyIsntCtrlSpace(t *testing.T) {
	if got, want := Resolve(defaults(t)).DirectKeysOf(TopHarness), []string{"ctrl+shift+space", "ctrl+space"}; !slices.Equal(got, want) {
		t.Errorf("the main harness's keys are %q, want %q", got, want)
	}
	s := defaults(t)
	s.Keys = map[string]string{"tally.reset": "ctrl+shift+space"}
	km := Resolve(s).WithPlugins([]PluginKey{{Command: "tally.reset", Label: "Reset"}})
	if a, _ := km.Direct("ctrl+shift+space"); a != "tally.reset" {
		t.Errorf("ctrl+shift+space given to a plugin's command does %q", a)
	}
	if got := km.KeyFor(TopHarness); got != "ctrl+space" {
		t.Errorf("then the main harness shows %q, want ctrl+space", got)
	}
}

func TestHarnessPrefixKeys(t *testing.T) {
	km := Resolve(defaults(t))
	for key, want := range map[string]Action{"space": TopHarness, "S": Harness} {
		if got, _ := km.AfterPrefix(key); got != want {
			t.Errorf("prefix %s is %q, want %q", key, got, want)
		}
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

// Each float has a direct key and one after the prefix. A terminal names
// ctrl+shift+\ as typed, or by the | it makes, with or without the shift.
func TestFloatKeys(t *testing.T) {
	km := Resolve(defaults(t))
	for k, want := range map[string]Action{
		`ctrl+\`: Float, `ctrl+shift+\`: GlobalFloat, "ctrl+|": GlobalFloat, "ctrl+shift+|": GlobalFloat,
	} {
		if a, _ := km.Direct(k); a != want {
			t.Errorf("%s is %q, want %q", k, a, want)
		}
		// After the prefix, the key itself goes to the terminal.
		if a, _ := km.AfterPrefix(k); a != SendToTab {
			t.Errorf("prefix %s is %q, want it sent to the tab", k, a)
		}
	}
	for k, want := range map[string]Action{`\`: Float, "|": GlobalFloat} {
		if a, _ := km.AfterPrefix(k); a != want {
			t.Errorf("prefix %s is %q, want %q", k, a, want)
		}
	}
	if got := km.DirectKeysOf(NextTab); !slices.Equal(got, []string{"ctrl+shift+n"}) {
		t.Errorf("next tab is on %v, want only ctrl+shift+n", got)
	}
	if Float != "float" || GlobalFloat != "global-float" {
		t.Errorf("the settings call them %q and %q", Float, GlobalFloat)
	}
	if Float.Label() != "Project float" || GlobalFloat.Label() != "Global float" {
		t.Errorf("labels %q and %q", Float.Label(), GlobalFloat.Label())
	}
	if !slices.Contains(All(), GlobalFloat) {
		t.Error("the palette doesn't list the global float")
	}
}

// A key is given to one action only: a second one would silently take it.
func TestNoKeyIsBoundTwice(t *testing.T) {
	direct, after := map[string]Action{}, map[string]Action{}
	for _, d := range defaultDirect {
		for _, k := range d.keys {
			if had, ok := direct[k]; ok {
				t.Errorf("%s is both %q and %q", k, had, d.action)
			}
			direct[k] = d.action
		}
	}
	for _, items := range afterPrefix {
		for _, it := range items {
			for i, k := range it.keys {
				if had, ok := after[k]; ok {
					t.Errorf("prefix %s is both %q and %q", k, had, it.actions[i])
				}
				after[k] = it.actions[i]
			}
		}
	}
	// A plugin InOut comes with would lose its key to an action that took it.
	files, err := filepath.Glob("../builtin/*/inout-plugin.toml")
	if err != nil || len(files) < 3 {
		t.Fatalf("%d manifests, %v", len(files), err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`(?m)^key = "prefix (.+)"`).FindAllStringSubmatch(string(b), -1) {
			if had, ok := after[m[1]]; ok {
				t.Errorf("prefix %s is both %q and one of %s's", m[1], had, filepath.Base(filepath.Dir(f)))
			}
			after[m[1]] = Action(f)
		}
	}
}

// A plugin's command A's settings put on one of the global float's keys keeps
// it: two are new to InOut, and ctrl+shift+\ was next tab's, which A may have
// moved to free it. The float has the others.
func TestSettingsKeyBeatsTheGlobalFloats(t *testing.T) {
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	all := []string{"ctrl+|", `ctrl+shift+\`, "ctrl+shift+|"}
	for _, key := range all {
		for _, nextTab := range []string{"", "ctrl+]"} {
			s := defaults(t)
			s.Keys = map[string]string{"tally.reset": key}
			if nextTab != "" {
				s.Keys["next-tab"] = nextTab
			}
			km := Resolve(s).WithPlugins([]PluginKey{{Key: "ctrl+shift+y", Command: "tally.reset", Label: "Reset"}})
			if a, _ := km.Direct(key); a != "tally.reset" {
				t.Errorf("%s given to a plugin's command, next tab on %q, is %q", key, nextTab, a)
			}
			want := slices.DeleteFunc(slices.Clone(all), func(k string) bool { return k == key })
			if got := km.DirectKeysOf(GlobalFloat); !slices.Equal(got, want) {
				t.Errorf("without %s the global float is on %v, want %v", key, got, want)
			}
		}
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
	if GoToNeedsYou.Label() != "Go to what needs you" {
		t.Fatalf("label %q", GoToNeedsYou.Label())
	}
	if got := km.KeyFor(GoToNeedsYou); got != "ctrl+shift+g" {
		t.Fatalf("KeyFor %q", got)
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
	for _, k := range []string{"ctrl+", "ctrl+banana", "", "shift+shift", "ctrl+ctrl+a", "f64", "f0", "ab", "ctrl+ab"} {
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
	// The keymap it came from is untouched.
	base := Resolve(defaults(t))
	if _, ok := base.AfterPrefix("T"); ok {
		t.Error("WithPlugins changed the keymap it was called on")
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
	if ReopenTab.Label() != "Reopen closed tab" || TabHistory.Label() != "Closed tabs" {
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
		`ctrl+shift+\`: GlobalFloat,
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
	s.Keys = map[string]string{"global-float": "", "move-tab-later": "alt+j"}
	km := Resolve(s)
	for _, k := range []string{`ctrl+shift+\`, "ctrl+|", "ctrl+shift+|", "ctrl+alt+down", "ctrl+alt+right"} {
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

// notesKeys are a built-in's keys (as the notes plugin's were before the
// window held them): one command with a direct key and a key after the
// prefix, and one with only a direct key.
func notesKeys() []PluginKey {
	return []PluginKey{
		{Key: "ctrl+shift+w", Command: "x.open", Label: "Notes for this tab"},
		{Key: "prefix 0", Command: "x.open", Label: "Notes for this tab"},
		{Key: "ctrl+shift+r", Command: "x.record", Label: "Claude's record for this tab"},
	}
}

// A tab bar key, from when InOut had a tab bar, does nothing, in a manifest
// or in the settings, and takes no other key from its command. It isn't
// logged as a mistake.
func TestBarKeysDoNothing(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	none := func(km Keymap, keys ...string) {
		t.Helper()
		for _, k := range keys {
			if a, ok := km.Direct(k); ok {
				t.Errorf("%q runs %s", k, a)
			}
			if a, ok := km.AfterPrefix(k); ok && a == "asks.keep" {
				t.Errorf("%q after the prefix runs %s", k, a)
			}
		}
	}
	pk := append(notesKeys(), PluginKey{Key: "bar p", Command: "asks.keep", Label: "Keep this Ask"})
	keyless := PluginCommand{ID: "asks.close", Label: "Close", Plugin: "asks"}

	km := Resolve(defaults(t)).WithPlugins(pk, keyless)
	none(km, "bar p", "p")
	if got := km.KeyFor("asks.keep"); got != "" {
		t.Errorf("KeyFor = %q, want none", got)
	}

	s := defaults(t)
	s.Keys = map[string]string{"asks.keep": "bar u", "asks.close": "bar w", "x.record": "bar u"}
	km = Resolve(s).WithPlugins(pk, keyless)
	none(km, "bar u", "bar w", "bar p", "u", "w", "p")
	if a, _ := km.Direct("ctrl+shift+r"); a != "x.record" {
		t.Errorf("a tab bar key in the settings took x.record's own: ctrl+shift+r runs %q", a)
	}
	if buf.Len() > 0 {
		t.Errorf("logged %q", buf.String())
	}

	// A command whose only key was one still takes a key from the settings.
	s.Keys = map[string]string{"asks.keep": "ctrl+shift+u"}
	km = Resolve(s).WithPlugins(pk, keyless)
	if a, _ := km.Direct("ctrl+shift+u"); a != "asks.keep" {
		t.Error("the setting's direct key isn't bound")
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
	// b (column 2) is the only prefix route to a block: h takes from the screen.
	after := map[string]Action{"space": TopHarness, "S": Harness, "c": NewClaudeTab, ":": Palette, "b": FocusList, "h": Grab}
	for k, want := range after {
		if got, ok := km.AfterPrefix(k); !ok || got != want {
			t.Errorf("AfterPrefix(%q) = %q, %v; want %q", k, got, ok, want)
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
// user can pick. A settings file that still names Home's or the panel's, which
// have nothing in their place, resolves with those names set aside, as any
// unknown name is.
func TestOldActionNamesInSettingsAreSetAside(t *testing.T) {
	for _, a := range All() {
		if a == "tab-bar" || a == "home" || a == "focus-panel" {
			t.Errorf("%q is still an action to pick", a)
		}
	}
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	s := defaults(t)
	s.Keys = map[string]string{"rail": "ctrl+y", "home": "ctrl+o", "focus-panel": "ctrl+e"}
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

// record-float and notes are the window's own keys: a plugin asking for one,
// whatever its command, doesn't get it, and the log says so.
func TestNotesKeysHeldByWindowActions(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	km := Resolve(defaults(t)).WithPlugins([]PluginKey{
		{Key: "ctrl+shift+e", Command: "notes.open", Label: "Notes"},
		{Key: "prefix e", Command: "notes.open", Label: "Notes"},
	})
	for k, want := range map[string]Action{"ctrl+shift+e": Notes, "ctrl+shift+o": RecordFloat} {
		if a, _ := km.Direct(k); a != want {
			t.Errorf("Direct(%q) = %q, want %q", k, a, want)
		}
	}
	if a, _ := km.AfterPrefix("e"); a != Notes {
		t.Errorf("AfterPrefix(e) = %q, want notes", a)
	}
	for _, want := range []string{`notes.open can't have "ctrl+shift+e": notes has it`, `notes.open can't have "prefix e": notes has it`} {
		if !strings.Contains(logged.String(), want) {
			t.Errorf("logged %q, want %q in it", logged.String(), want)
		}
	}
}

func TestCtrlSpaceAfterCtrlPrefixIsSpace(t *testing.T) {
	km := Resolve(defaults(t))
	if a, _ := km.AfterPrefix("ctrl+space"); a != TopHarness {
		t.Errorf("AfterPrefix(ctrl+space) = %q, want top-harness", a)
	}
	if a, _ := km.AfterPrefix("ctrl+shift+space"); a != SendToTab {
		t.Errorf("AfterPrefix(ctrl+shift+space) = %q, want send-to-tab (it's a direct key)", a)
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
		{"ctrl+alt+h", ResizeLeft}, {"ctrl+alt+j", ResizeDown}, {"ctrl+alt+k", ResizeUp}, {"ctrl+alt+l", ResizeRight},
		{"ctrl+alt+f", FillPanel},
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
		{"space", TopHarness}, {"S", Harness}, {"c", NewClaudeTab}, {"f", Forum}, {"g", GoToNeedsYou},
		{"o", ProjectPicker}, {"tab", PrevSession}, {"shift+tab", LastProject}, {":", Palette}, {"/", Palette}, {"?", Help}, {`\`, Float},
		{"b", FocusList}, {"N", Notifications}, {"x", CloseTab}, {"r", RenameTab}, {"L", ReloadTab}, {"e", Notes},
		{"t", NewTab}, {"n", NextTab}, {"p", PrevTab}, {"1", GoToTab(1)}, {"9", GoToTab(9)}, {"h", Grab},
	}
	for _, r := range prefix {
		if got, ok := km.AfterPrefix(r.key); !ok || got != r.want {
			t.Errorf("AfterPrefix(%q) = %q, %v; want %q", r.key, got, ok, r.want)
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
	if a, _ := km.AfterPrefix("ctrl+space"); a != TopHarness {
		t.Errorf("AfterPrefix(ctrl+space) = %q, want top-harness", a)
	}
}

// docs/settings.md lists every action the keys setting can name, and no others.
func TestReadmeNamesEveryAction(t *testing.T) {
	b, err := os.ReadFile("../../docs/settings.md")
	if err != nil {
		t.Fatal(err)
	}
	_, list, ok := strings.Cut(string(b), " The names are `new-tab`")
	if list, _, _ = strings.Cut(list, ". "); !ok {
		t.Fatal("the settings page of the docs has no list of action names")
	}
	named := map[Action]bool{NewTab: true} // in the words cut away
	for i, name := range strings.Split(list, "`") {
		if i%2 == 1 {
			named[Action(name)] = true
		}
	}
	for _, a := range All() {
		if n := a.TabNumber(); n > 1 && n < 9 {
			continue // go-to-tab-1 to go-to-tab-9
		}
		if !named[a] {
			t.Errorf("the settings page of the docs's action names leave out %s", a)
		}
		delete(named, a)
	}
	for a := range named {
		t.Errorf("the settings page of the docs names %s, which isn't an action", a)
	}
}

// The keys that change a split are InOut's only in one, so whoever asks must be
// able to tell them from the rest, whatever keys the settings give them.
func TestInSplitOnly(t *testing.T) {
	for _, a := range []Action{ResizeLeft, ResizeDown, ResizeUp, ResizeRight, FillPanel, TakeOutPane, EvenPanes, LastPane, SwapPrevious, SwapNext} {
		if !a.InSplitOnly() {
			t.Errorf("%s works without a split", a)
		}
	}
	for _, a := range []Action{SplitPane, SplitLast, SplitMain, ShellRight, ShellBelow, ClaudeBeside, ArrangePanes, FocusLeft, NewTab, MoveTabEarlier} {
		if a.InSplitOnly() {
			t.Errorf("%s needs a split", a)
		}
	}
}

// A plugin's command the user had already put on one of the keys keeps it.
func TestSplitKeysLeaveAPluginsOwn(t *testing.T) {
	s := defaults(t)
	s.Keys = map[string]string{"x.y": "ctrl+alt+h"}
	km := Resolve(s).WithPlugins(nil, PluginCommand{ID: "x.y", Label: "Mine", Plugin: "x"})
	if a, _ := km.Direct("ctrl+alt+h"); a != "x.y" {
		t.Errorf("ctrl+alt+h is %q", a)
	}
}
