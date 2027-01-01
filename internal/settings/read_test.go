package settings

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// load is Load for a file holding body, which has to be readable.
func load(t *testing.T, body string) Settings {
	t.Helper()
	s, err := Load(write(t, body))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// wantProblems checks that s has these problems, each "<line> <key>: <part of the text>".
func wantProblems(t *testing.T, s Settings, want ...string) {
	t.Helper()
	if len(s.Problems) != len(want) {
		t.Fatalf("problems %v, want %q", s.Problems, want)
	}
	for i, w := range want {
		at, text, _ := strings.Cut(w, ": ")
		p := s.Problems[i]
		if got := strings.TrimSpace(strings.Join([]string{itoa(p.Line), p.Key}, " ")); got != at || !strings.Contains(p.Text, text) {
			t.Errorf("problem %d is %q %q, want %q %q", i, got, p.Text, at, text)
		}
	}
}

func itoa(n int) string { return string(rune('0' + n)) } // lines in these tests are 1 to 9

func TestOneBadSettingCostsOnlyItself(t *testing.T) {
	s := load(t, `{
  "vim": 1,
  "notify": false,
  "tabIcon": "off",
  "motion": "fast",
  "scrollback": "lots",
  "layout": "compact",
  "nothingLikeIt": true
}`)
	if s.Notify || s.Layout != "compact" {
		t.Errorf("the good ones didn't apply: %+v", s)
	}
	if !s.Vim || s.Motion != "auto" || s.Scrollback != 10000 || s.TabIcons != "emoji" {
		t.Errorf("the bad ones aren't their defaults: %+v", s)
	}
	wantProblems(t, s, "2 vim: vim has to be true or false", "4 tabIcon: did you mean tabIcons?",
		`5 motion: motion has to be "auto", "on" or "off"`, "6 scrollback: scrollback has to be a whole number", "8 nothingLikeIt: isn't a setting")
	if text := s.Problems[4].Text; strings.Contains(text, "mean") {
		t.Errorf("it guesses at %q", text)
	}
	if !s.Improvements.Enabled {
		t.Error("a slip in another setting switched the weekly run off")
	}
}

func TestBadSettingsInsideObjects(t *testing.T) {
	s := load(t, `{
  "keyPopup": {"corner": "top-lft",
    "delayMs": 100, "colour": 1},
  "harness": 5,
  "contextWindows": {"a": 5000, "b": "x"},
  "plugins": {"tally": {"x": 1}, "notes": 3},
  "standingProjects": [{"name": "One"}, {"cwd": "~"}, {"name": 4}]
}`)
	if s.KeyPopup != (KeyPopup{"bottom-left", 100}) || s.Harness.FreshAfterMinutes != 30 {
		t.Errorf("got %+v %+v", s.KeyPopup, s.Harness)
	}
	if !reflect.DeepEqual(s.ContextWindows, map[string]int{"a": 5000}) || len(s.Plugins) != 1 || len(s.StandingProjects) != 1 {
		t.Errorf("got %v %v %v", s.ContextWindows, s.Plugins, s.StandingProjects)
	}
	wantProblems(t, s, `2 keyPopup.corner: did you mean "top-left"?`, "3 keyPopup.colour: isn't a setting", "4 harness: has to be an object",
		"5 contextWindows.b: whole number", "6 plugins.notes: has to be an object", "7 standingProjects: needs a name", "7 standingProjects: standingProjects")
}

func TestReloadKeepsWhatABadSettingWas(t *testing.T) {
	was := load(t, `{"motion": "off", "scrollback": 5000, "keys": {"new-tab": "ctrl+n"}, "harness": {"freshAfterMinutes": 5}, "vim": false, "improvements": {"enabled": false}}`)
	now, err := Reload(write(t, `{"motion": "fast", "scrollback": 6000, "keys": {"new-tab": "ctlr+n"}, "harness": 1, "improvements": 1}`), was)
	if err != nil {
		t.Fatal(err)
	}
	if now.Motion != "off" || now.Scrollback != 6000 || now.Keys["new-tab"] != "ctrl+n" || now.Harness.FreshAfterMinutes != 5 || now.Improvements.Enabled {
		t.Errorf("got %+v", now)
	}
	if !now.Vim {
		t.Error("one taken out of the file isn't its default")
	}
	// JSON too broken to read keeps everything.
	now, err = Reload(write(t, "{\n\"motion\": \"on\",\n"), was)
	if now.Problems = nil; err == nil || !reflect.DeepEqual(now, was) {
		t.Errorf("%v: got %+v, want %+v", err, now, was)
	}
}

func TestBrokenFilesSayTheLine(t *testing.T) {
	for body, line := range map[string]int{
		"{\n  \"vim\": true,\n  \"notify\" false\n}": 3,
		"{\n  \"vim\": true,\n":                      2, // half written
		"[1]":                                        1,
		"{}\n{}":                                     2,
		"{\n  \"vim\": tru\n}":                       2,
	} {
		s, err := Load(write(t, body))
		var p *Problem
		if !errors.Is(err, ErrUnreadable) || !errors.As(err, &p) || p.Line != line {
			t.Errorf("%q: got %v, want line %d", body, err, line)
		}
		if len(s.Problems) != 1 || s.Problems[0] != *p {
			t.Errorf("%q: the settings don't say so: %v", body, s.Problems)
		}
	}
}

func TestKeysThatAreNoKeys(t *testing.T) {
	s := load(t, `{
  "prefix": "ctlr+a",
  "keys": {
    "zoom": "ctrl+n",
    "help": "f99",
    "board": "",
    "forum": 3,
    "notes": "bar x"
  }
}`)
	if s.Prefix != "ctrl+b" || !reflect.DeepEqual(s.Keys, map[string]string{"zoom": "ctrl+n", "board": "", "notes": "bar x"}) {
		t.Errorf("got %q %v", s.Prefix, s.Keys)
	}
	wantProblems(t, s, `2 prefix: "ctlr+a", which isn't a key`, `5 keys.help: has something that isn't a key`, "7 keys.forum: has to be text")
}

// Something that isn't nearly a key may be a password pasted in the wrong
// place, so it isn't said.
func TestAFirstKeyThatIsNoKeyAtAllIsntSaid(t *testing.T) {
	s := load(t, `{"prefix": "hunter2-correct-horse"}`)
	if len(s.Problems) != 1 || strings.Contains(s.Problems[0].Text, "hunter2") || !strings.Contains(s.Problems[0].Text, "isn't a key InOut knows") {
		t.Errorf("said %+v", s.Problems)
	}
}

func TestNumbersOutsideTheirRangeSayWhatIsUsed(t *testing.T) {
	s := load(t, `{"scrollback": 10, "sleepAfterHours": 500, "keyPopup": {"delayMs": -1}}`)
	if s.Scrollback != 1000 || s.SleepAfterHours != 168 || s.KeyPopup.DelayMs != 300 {
		t.Errorf("got %+v", s)
	}
	wantProblems(t, s, "1 scrollback: has to be 1000 to 100000, so 1000 is used", "1 sleepAfterHours: so 168 is used", "1 keyPopup.delayMs: so 300 is used")
}

func TestNamesReadWhateverTheirCase(t *testing.T) {
	s := load(t, `{"tabicons": "Off", "KeyPopup": {"delayms": 50}, "$schema": "x", "tabBarWidth": 20, "vim": null}`)
	if s.TabIcons != "off" || s.KeyPopup.DelayMs != 50 || !s.Vim {
		t.Errorf("got %+v", s)
	}
	wantProblems(t, s)
}

func TestASettingGivenTwice(t *testing.T) {
	s := load(t, "{\"vim\": true,\n\"vim\": false}")
	if s.Vim {
		t.Error("the last one doesn't count")
	}
	wantProblems(t, s, "2 vim: vim is there twice")
}

// Off may be what the person meant, so anything unreadable about the weekly
// run leaves it off.
func TestAWeeklyRunThatCannotBeReadIsOff(t *testing.T) {
	for body, on := range map[string]bool{
		`{"improvements": 3}`:                                   false,
		`{"improvements": {"enabled": "no"}}`:                   false,
		`{"improvements": {"enabeld": false}}`:                  false,
		`{"improvement": {"enabled": false}}`:                   false,
		`{"improvements": {"enabeld": false, "enabled": true}}`: true,
		`{"improvements": {"day": 3}}`:                          true,
		`{"improvements": {"day": "someday", "time": "soon"}}`:  true,
		`{"vim": 1}`: true,
	} {
		if s := load(t, body); s.Improvements.Enabled != on || len(s.Problems) == 0 {
			t.Errorf("%s: on is %v, problems %v", body, s.Improvements.Enabled, s.Problems)
		}
	}
}

// oldFile is a settings.json with every name InOut has ever read, from before
// the list of settings.
const oldFile = `{
  "prefix": "ctrl+a", "shell": "/bin/sh", "scrollback": 20000, "view": ["less"], "edit": ["vi", "-n"],
  "keys": {"new-tab": "ctrl+n", "tab-bar": "ctrl+g", "notes.open": "ctrl+o"}, "vim": false,
  "keyPopup": {"corner": "top-right", "delayMs": 0}, "lineNumbers": "always", "tabIcons": "symbols",
  "contextWindows": {"m": 1}, "notify": false, "motion": "off", "theme": "light", "layout": "compact", "frames": "all",
  "harness": {"freshAfterMinutes": 0}, "topBar": false, "keyHints": false, "reopenTabs": false, "tabBarWidth": 30,
  "plugins": {"notes": {"record": false}},
  "standingProjects": [{"name": "General", "role": "standing", "cwd": "~", "prompt": "p", "home": false}],
  "improvements": {"excerpts": true, "enabled": false, "day": "friday", "time": "17:30"}, "sleepAfterHours": 24
}`

func TestAnOldFileStillWorks(t *testing.T) {
	s := load(t, oldFile)
	wantProblems(t, s)
	no := false
	want := Settings{
		Prefix: "ctrl+a", Shell: "/bin/sh", Scrollback: 20000, View: []string{"less"}, Edit: []string{"vi", "-n"},
		Keys: map[string]string{"new-tab": "ctrl+n", "tab-bar": "ctrl+g", "notes.open": "ctrl+o"}, KeyPopup: KeyPopup{"top-right", 0},
		LineNumbers: "always", TabIcons: "symbols", ContextWindows: map[string]int{"m": 1}, MemoryNotice: true, WhenStuck: "card", GoodMoments: true, TokenUse: "high", Motion: "off", Theme: NamedTheme("light"),
		Layout: "compact", Frames: "all", Plugins: s.Plugins,
		StandingProjects: []StandingProject{{Name: "General", Role: "standing", Cwd: "~", Prompt: "p", Home: &no}},
		Improvements:     Improvements{Excerpts: true, Day: "friday", Time: "17:30"}, SleepAfterHours: 24,
		ArchiveAfterHours: 24, Clock: "24h", Column1Width: 32, Column2Width: 37, WheelLines: 3, LookForUpdates: true, StopPkill: true, StopServerCopies: true, ShareTools: true,
		Notifications: defaults().Notifications,
	}
	if !reflect.DeepEqual(s, want) || string(s.Plugins["notes"]) != `{"record": false}` {
		t.Errorf("got  %+v\nwant %+v", s, want)
	}
}

// A renamed setting is read under its old name, unless the new one is there.
// Saving it leaves only the new one.
func TestARenamedSetting(t *testing.T) {
	was := list
	t.Cleanup(func() { list = was })
	list = slices.Clone(list)
	i := slices.IndexFunc(list, func(s Setting) bool { return s.Name == "notify" })
	list[i].Old = []string{"desktopNews"}
	path := write(t, `{"desktopNews": false}`)
	if s, err := Load(path); err != nil || s.Notify || len(s.Problems) != 0 {
		t.Fatalf("%+v %v", s, err)
	}
	if s := load(t, `{"notify": true, "desktopNews": false}`); !s.Notify {
		t.Error("the old name won")
	}
	if err := Set(path, "notify", true); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "desktopNews") {
		t.Errorf("the old name stayed: %s", data)
	}
}

func TestClearPutsASettingBack(t *testing.T) {
	path := write(t, `{"vim": false, "KEYPOPUP": {"delayMs": 5}, "harness": {"freshAfterMinutes": 5, "own": 1}, "mine": 1}`)
	for _, name := range []string{"vim", "keyPopup.delayMs", "harness.freshAfterMinutes", "theme"} {
		if err := Clear(path, name); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(path)
	if got := strings.Join(strings.Fields(string(data)), ""); got != `{"harness":{"own":1},"mine":1}` {
		t.Errorf("left %s", got)
	}
	broken := write(t, `{"vim": `)
	if err := Clear(broken, "vim"); !errors.Is(err, ErrUnreadable) {
		t.Errorf("a broken file gave %v", err)
	}
	if err := Clear(filepath.Join(t.TempDir(), "none.json"), "vim"); err != nil {
		t.Errorf("no file gave %v", err)
	}
}

// Without nvim there's still something to open a file with.
func TestViewAndEditWithoutNvim(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("EDITOR", "hx --fast")
	s := load(t, `{}`)
	if !slices.Equal(s.Edit, []string{"hx", "--fast"}) || !slices.Equal(s.View, []string{"vi", "-R"}) {
		t.Errorf("got %q %q", s.Edit, s.View)
	}
	t.Setenv("EDITOR", "")
	if s = load(t, `{}`); !slices.Equal(s.Edit, []string{"vi"}) {
		t.Errorf("with no EDITOR %q", s.Edit)
	}
	fakeNvim(t)
	t.Setenv("EDITOR", "hx")
	if s = load(t, `{}`); !slices.Equal(s.Edit, []string{"nvim"}) || !slices.Equal(s.View, []string{"nvim", "-R"}) {
		t.Errorf("with nvim %q %q", s.Edit, s.View)
	}
	if s = load(t, `{"edit": []}`); !slices.Equal(s.Edit, []string{"hx"}) || len(s.Problems) != 0 {
		t.Errorf("empty gave %q, %v", s.Edit, s.Problems)
	}
}

// fakeNvim puts an nvim alone on PATH.
func fakeNvim(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "nvim"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestLineOf(t *testing.T) {
	path := write(t, "{\n\"vim\": true,\n\"keys\": {\n\"zoom\": \"ctrl+n\",\n\"tally.reset\": \"\"}}")
	for want, name := range map[int][]string{2: {"vim"}, 4: {"keys", "zoom"}, 5: {"keys", "tally.reset"}, 0: {"keys", "nope"}} {
		if got := LineOf(path, name...); got != want {
			t.Errorf("%q is on line %d, want %d", name, got, want)
		}
	}
}

// agent and model are set here for every project that has none of its own.
func TestProjectsDefaultsAreNoMistake(t *testing.T) {
	s, err := Load(write(t, `{"agent": "claude", "model": "opus"}`))
	if err != nil || len(s.Problems) != 0 {
		t.Fatalf("%v, %+v", err, s.Problems)
	}
	if !strings.Contains(string(Schema()), `"agent"`) {
		t.Error("the schema would mark agent as wrong")
	}
}

// What InOut is running on never changes under it, even when a bad setting
// that keeps its value is there again.
func TestReloadLeavesTheOldSettingsAlone(t *testing.T) {
	const first = `{"view": ["bat", "-p"], "keys": {"zoom": "ctrl+n"}, "contextWindows": {"a": 5}, "plugins": {"a": {}}}`
	was, _ := Load(write(t, first))
	same, _ := Load(write(t, first))
	now, _ := Reload(write(t, `{"view": 5, "view": ["less", "-R"], "keys": 5, "keys": {"board": "ctrl+y"},
"contextWindows": 5, "contextWindows": {"b": 6}, "plugins": 5, "plugins": {"b": {}}}`), was)
	if !reflect.DeepEqual(was, same) {
		t.Errorf("the old settings changed to %+v", was)
	}
	if len(now.Keys) != 1 || now.Keys["board"] == "" || len(now.ContextWindows) != 1 || len(now.Plugins) != 1 {
		t.Errorf("the last of two should count alone: %+v", now)
	}
}

// The README's dotted names say where a setting is, and aren't names in the
// file. Set would write beside one, and it would go on winning.
func TestADottedNameSaysWhereItGoes(t *testing.T) {
	s, _ := Load(write(t, `{"keyPopup.corner": "top-left", "improvements.enabled": false}`))
	if s.KeyPopup.Corner != "bottom-left" || len(s.Problems) != 2 ||
		!strings.Contains(s.Problems[0].Text, `goes inside "keyPopup": {"corner": ...}`) {
		t.Errorf("corner %q, %+v", s.KeyPopup.Corner, s.Problems)
	}
	if s.Improvements.Enabled {
		t.Error("the weekly run is on for someone who meant it off")
	}
}

func TestOddSettings(t *testing.T) {
	s, _ := Load(write(t, `{"": 1, "edit": ["  "], "keys": {"zoom": "f21"}}`))
	if len(s.Problems) != 2 || s.Problems[0].Key == "" || s.Problems[1].Key != "edit" {
		t.Errorf("%+v", s.Problems)
	}
	if len(s.Edit) == 0 || strings.TrimSpace(s.Edit[0]) == "" || s.Keys["zoom"] != "f21" {
		t.Errorf("edit %q, zoom %q", s.Edit, s.Keys["zoom"])
	}
}

// A bad agent or model here is said, as nobody else says it, and a slip for
// either is known for one.
func TestProjectsDefaultsAreChecked(t *testing.T) {
	wantProblems(t, load(t, "{\"agent\": 5,\n\"model\": \"--x\",\n\"agnet\": \"claude\"}"),
		"1 agent: agent", "2 model: model", "3 agnet: did you mean agent?")
}

func TestDottedNamesOfTablesSayWhereTheyGo(t *testing.T) {
	wantProblems(t, load(t, `{"keys.zoom": "ctrl+n", "plugins.notes.askHours": 5, "theme.dark": "nord", "contextWindows.m": 5}`),
		`1 keys.zoom: goes inside "keys": {"zoom": ...}`,
		`1 plugins.notes.askHours: goes inside "plugins": {"notes": {"askHours": ...}}`,
		`1 theme.dark: goes inside "theme": {"dark": ...}`,
		`1 contextWindows.m: goes inside "contextWindows": {"m": ...}`)
}

// The two objects are read together, as they always were, so an improvements
// that is off in the first isn't on again, but it's said.
func TestAnObjectGivenTwice(t *testing.T) {
	s := load(t, `{"improvements": {"enabled": false}, "improvements": {"day": "friday"}}`)
	if s.Improvements.Enabled || s.Improvements.Day != "friday" {
		t.Errorf("%+v", s.Improvements)
	}
	wantProblems(t, s, "1 improvements: improvements is there twice")
}

// The last of an entry given twice counts alone, even one that won't do.
func TestAnEntryGivenTwice(t *testing.T) {
	s := load(t, `{"keys": {"zoom": "ctrl+n", "zoom": "banana", "board": "ctrl+y", "board": "ctrl+u"},
"contextWindows": {"m": 5, "m": "x"}, "plugins": {"a": {}, "a": 5}}`)
	if _, ok := s.Keys["zoom"]; ok || s.Keys["board"] != "ctrl+u" || len(s.ContextWindows) != 0 || len(s.Plugins) != 0 {
		t.Errorf("%+v %+v %+v", s.Keys, s.ContextWindows, s.Plugins)
	}
	wantProblems(t, s, "1 keys.zoom: has something", "1 keys.board: is there twice, and this one counts", "2 contextWindows.m: whole number", "2 plugins.a: object")
}

// Nothing Reload keeps is shared with what InOut is running on.
func TestReloadSharesNothing(t *testing.T) {
	was := load(t, `{"standingProjects": [{"name": "a"}], "keys": {"zoom": "ctrl+n"}, "view": ["less"]}`)
	for _, body := range []string{`{"standingProjects": 5, "keys": 5, "view": 5}`, `{`} {
		now, _ := Reload(write(t, body), was)
		now.StandingProjects[0].Name, now.Keys["zoom"], now.View[0] = "b", "ctrl+y", "more"
		if was.StandingProjects[0].Name != "a" || was.Keys["zoom"] != "ctrl+n" || was.View[0] != "less" {
			t.Fatalf("%s: the old settings changed to %+v", body, was)
		}
	}
}

func TestASlipInAThemePair(t *testing.T) {
	s := load(t, `{"theme": {
"lihgt": "nord", "dark": "nord"}}`)
	if s.Theme.For(false) != "nord" {
		t.Errorf("%+v", s.Theme)
	}
	wantProblems(t, s, "2 theme.lihgt: did you mean theme.light?")
}
