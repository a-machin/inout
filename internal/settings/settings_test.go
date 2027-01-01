package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadDefaults(t *testing.T) {
	fakeNvim(t)
	t.Setenv("SHELL", "/bin/fish")
	s, err := Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{
		Prefix: "ctrl+b", Shell: "/bin/fish", Scrollback: 10000,
		View: []string{"nvim", "-R"}, Edit: []string{"nvim"}, Keys: map[string]string{},
		Vim: true, KeyPopup: KeyPopup{Corner: "bottom-left", DelayMs: 300}, LineNumbers: "copy", TabIcons: "emoji",
		ContextWindows: map[string]int{}, Notify: true, MemoryNotice: true, WhenStuck: "card", GoodMoments: true, TokenUse: "high", Motion: "auto", Theme: NamedTheme("dark"), Layout: "full", Frames: "focused", TopBar: true, KeyHints: true, ReopenTabs: true, Plugins: map[string]json.RawMessage{},
		ArchiveAfterHours: 24, Clock: "24h", Column1Width: 32, Column2Width: 37, WheelLines: 3, LookForUpdates: true, StopPkill: true, StopServerCopies: true, ShareTools: true,
		Harness: Harness{FreshAfterMinutes: 30}, StandingProjects: []StandingProject{},
		Improvements:  Improvements{Excerpts: false, Enabled: true, Day: "monday", Time: "09:00"},
		Notifications: Notifications{NeedsYou: true, Finished: true, Stopped: true, Sound: "off", Quiet: "off"},
	}
	if !reflect.DeepEqual(s, want) {
		t.Fatalf("got %+v", s)
	}
}

func TestLoadNotifyOff(t *testing.T) {
	s, err := Load(write(t, `{"notify": false}`))
	if err != nil || s.Notify {
		t.Fatalf("%+v %v", s, err)
	}
}

// Quotes from the user's transcripts reach a Claude session only once the user has
// turned them on.
func TestLoadImprovementsExcerpts(t *testing.T) {
	s, err := Load(write(t, `{"improvements": {"excerpts": true}}`))
	if err != nil || !s.Improvements.Excerpts {
		t.Fatalf("%+v %v", s.Improvements, err)
	}
	// Another of its settings leaves the default.
	if s, err = Load(write(t, `{"improvements": {"other": 1}}`)); err != nil || s.Improvements.Excerpts {
		t.Fatalf("%+v %v", s.Improvements, err)
	}
}

func TestLoadImprovementsSchedule(t *testing.T) {
	for _, c := range []struct {
		json         string
		enabled      bool
		day          time.Weekday
		hour, minute int
	}{
		{`{}`, true, time.Monday, 9, 0},
		{`{"enabled": false}`, false, time.Monday, 9, 0},
		{`{"day": " Friday ", "time": "17:30"}`, true, time.Friday, 17, 30},
		{`{"day": "someday", "time": "25:00"}`, true, time.Monday, 9, 0},
		{`{"day": "", "time": "9am"}`, true, time.Monday, 9, 0},
		{`{"time": "8:05"}`, true, time.Monday, 8, 5},
	} {
		s, err := Load(write(t, `{"improvements": `+c.json+`}`))
		if err != nil {
			t.Fatal(err)
		}
		day, hour, minute := s.Improvements.When()
		if s.Improvements.Enabled != c.enabled || day != c.day || hour != c.hour || minute != c.minute || s.Improvements.Excerpts {
			t.Errorf("%s: %+v, %v %d:%02d", c.json, s.Improvements, day, hour, minute)
		}
	}
}

func TestLoadStandingProjects(t *testing.T) {
	s, err := Load(write(t, `{"standingProjects":[{"name":"InOut","cwd":"~/inout","prompt":"p"},{"name":"General"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []StandingProject{{Name: "InOut", Cwd: "~/inout", Prompt: "p"}, {Name: "General"}}
	if !reflect.DeepEqual(s.StandingProjects, want) {
		t.Fatalf("got %+v, want %+v", s.StandingProjects, want)
	}
	if s.StandingProjects[0].Role != "" {
		t.Fatalf("role = %q, want empty", s.StandingProjects[0].Role)
	}
}

func TestLoadStandingProjectsDefault(t *testing.T) {
	missing, err := Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	null, err := Load(write(t, `{"standingProjects":null}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]Settings{"missing file": missing, "null": null} {
		if s.StandingProjects == nil || len(s.StandingProjects) != 0 {
			t.Errorf("%s: got %#v, want a non-nil empty slice", name, s.StandingProjects)
		}
	}
}

func TestDefaultShellFallback(t *testing.T) {
	t.Setenv("SHELL", "")
	s, _ := Load(filepath.Join(t.TempDir(), "none.json"))
	if s.Shell != "/bin/zsh" {
		t.Fatal(s.Shell)
	}
}

func TestLoadOverrides(t *testing.T) {
	s, err := Load(write(t, `{"prefix":"ctrl+a","unknown":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Prefix != "ctrl+a" || !s.Vim || s.Scrollback != 10000 || s.KeyPopup.DelayMs != 300 {
		t.Fatalf("%+v", s)
	}
}

func TestLoadVimOff(t *testing.T) {
	s, err := Load(write(t, `{"vim": false}`))
	if err != nil || s.Vim {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestLoadBroken(t *testing.T) {
	s, err := Load(write(t, `{`))
	if err == nil {
		t.Fatal("want error")
	}
	if s.Prefix != "ctrl+b" || !s.Vim {
		t.Fatalf("%+v", s)
	}
}

func TestKeyPopupValidation(t *testing.T) {
	s, err := Load(write(t, `{"keyPopup":{"corner":"middle","delayMs":-5}}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.KeyPopup.Corner != "bottom-left" || s.KeyPopup.DelayMs != 300 {
		t.Fatalf("%+v", s.KeyPopup)
	}
	s, _ = Load(write(t, `{"keyPopup":{"corner":"top-left","delayMs":0}}`))
	if s.KeyPopup.Corner != "top-left" || s.KeyPopup.DelayMs != 0 {
		t.Fatalf("%+v", s.KeyPopup)
	}
}

func TestLineNumbersValidation(t *testing.T) {
	for body, want := range map[string]string{
		`{"lineNumbers":"always"}`:    "always",
		`{"lineNumbers":"off"}`:       "off",
		`{"lineNumbers":"copy"}`:      "copy",
		`{"lineNumbers":"sometimes"}`: "copy",
		`{"lineNumbers":""}`:          "copy",
	} {
		s, err := Load(write(t, body))
		if err != nil {
			t.Fatal(err)
		}
		if s.LineNumbers != want {
			t.Errorf("%s: lineNumbers %q, want %q", body, s.LineNumbers, want)
		}
	}
}

func TestLoadContextWindows(t *testing.T) {
	s, err := Load(write(t, `{"contextWindows": {"claude-x": 500000}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.ContextWindows, map[string]int{"claude-x": 500000}) {
		t.Fatalf("got %v", s.ContextWindows)
	}
	s, err = Load(write(t, `{"contextWindows": null}`))
	if err != nil || s.ContextWindows == nil {
		t.Fatalf("null gave %v, %v", s.ContextWindows, err)
	}
}

func TestTabIconsDefaultsAndRejectsUnknown(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s, err := Load(path)
	if err != nil || s.TabIcons != "emoji" {
		t.Fatalf("default = %q, %v", s.TabIcons, err)
	}
	for in, want := range map[string]string{"off": "off", "symbols": "symbols", "sparkles": "emoji"} {
		os.WriteFile(path, []byte(`{"tabIcons":"`+in+`"}`), 0o644)
		if s, _ := Load(path); s.TabIcons != want {
			t.Errorf("tabIcons %q gives %q, want %q", in, s.TabIcons, want)
		}
	}
}

func TestMotionDefaultsToAutoAndRejectsUnknown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := Load(path)
	if err != nil || s.Motion != "auto" {
		t.Fatalf("default = %q, %v", s.Motion, err)
	}
	for in, want := range map[string]string{"on": "on", "off": "off", "auto": "auto", "fast": "auto"} {
		os.WriteFile(path, []byte(`{"motion":"`+in+`"}`), 0o644)
		if s, _ := Load(path); s.Motion != want {
			t.Errorf("motion %q gives %q, want %q", in, s.Motion, want)
		}
	}
}

func TestSettingsPlugins(t *testing.T) {
	s, err := Load(write(t, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Plugins == nil || len(s.Plugins) != 0 {
		t.Errorf("no plugins key: %#v", s.Plugins)
	}
	s, err = Load(write(t, `{"plugins": {"tally": {"x": 1}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(s.Plugins["tally"]); got != `{"x": 1}` {
		t.Errorf("kept %q", got)
	}
	s, err = Load(write(t, `{"plugins": null}`))
	if err != nil || s.Plugins == nil {
		t.Errorf("null plugins: %v %#v", err, s.Plugins)
	}
}

func TestHarnessFreshAfterMinutes(t *testing.T) {
	s, err := Load(write(t, `{"harness": {"freshAfterMinutes": 5}}`))
	if err != nil || s.Harness.FreshAfterMinutes != 5 {
		t.Fatalf("set to 5 gave %d, %v", s.Harness.FreshAfterMinutes, err)
	}
	s, err = Load(write(t, `{"harness": {"freshAfterMinutes": -1}}`))
	if err != nil || s.Harness.FreshAfterMinutes != 30 {
		t.Fatalf("a negative value gave %d, %v; want the default 30", s.Harness.FreshAfterMinutes, err)
	}
	s, err = Load(write(t, `{"harness": {"freshAfterMinutes": 5000}}`))
	if err != nil || s.Harness.FreshAfterMinutes != MaxHarnessFreshAfter {
		t.Fatalf("past the most gave %d, %v; want %d", s.Harness.FreshAfterMinutes, err, MaxHarnessFreshAfter)
	}
	s, err = Load(write(t, `{"harness": {}}`))
	if err != nil || s.Harness.FreshAfterMinutes != 30 {
		t.Fatalf("left out gave %d, %v; want the default 30", s.Harness.FreshAfterMinutes, err)
	}
}

func TestReopenTabs(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || !s.ReopenTabs {
		t.Fatalf("default = %v, %v", s.ReopenTabs, err)
	}
	if s, err = Load(write(t, `{"reopenTabs": false}`)); err != nil || s.ReopenTabs {
		t.Fatalf("false gave %v, %v", s.ReopenTabs, err)
	}
}

func TestKeyHintsDefaultsOnAndCanBeTurnedOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := Load(path)
	if err != nil || !s.KeyHints {
		t.Fatalf("default = %v, %v", s.KeyHints, err)
	}
	os.WriteFile(path, []byte(`{"keyHints":false}`), 0o644)
	if s, err = Load(path); err != nil || s.KeyHints {
		t.Fatalf("keyHints false gave %v, %v", s.KeyHints, err)
	}
}

// Scrollback and the key popup's delay are brought into the settings page's
// bounds on load, so stepping one from the page starts where the file is.
func TestScrollbackAndDelayClamp(t *testing.T) {
	for body, want := range map[string][2]int{
		`{"scrollback": 10, "keyPopup": {"delayMs": 9000}}`:       {1000, 2000},
		`{"scrollback": 500000, "keyPopup": {"delayMs": 2000}}`:   {100000, 2000},
		`{"scrollback": 20000, "keyPopup": {"delayMs": 0}}`:       {20000, 0},
		`{"scrollback": 1000, "keyPopup": {"delayMs": 2001}}`:     {1000, 2000},
		`{"scrollback": 100001, "keyPopup": {"delayMs": 150000}}`: {100000, 2000},
	} {
		s, err := Load(write(t, body))
		if err != nil {
			t.Fatal(err)
		}
		if got := [2]int{s.Scrollback, s.KeyPopup.DelayMs}; got != want {
			t.Fatalf("%s gave %v, want %v", body, got, want)
		}
	}
}

// The weekly run, updates and archiving may be ones the user switched off, so a
// slip in the file never switches them on. The rest is the defaults, as ever.
func TestABrokenFileSwitchesWhatRunsByItselfOff(t *testing.T) {
	for _, body := range []string{`{"improvements": {"enabled": true},}`, `{`, ``} {
		s, err := Load(write(t, body))
		want := defaults()
		want.Improvements.Enabled, want.LookForUpdates, want.ArchiveAfterHours = false, false, 0
		want.TokenUse, want.ShareTools = "low", false
		if s.Problems = nil; err == nil || !reflect.DeepEqual(s, want) {
			t.Errorf("%s: %v\n got %+v\nwant %+v", body, err, s, want)
		}
	}
	if s, err := Load(t.TempDir()); err == nil || s.Improvements.Enabled {
		t.Errorf("a file that can't be read: %v, %v", s.Improvements, err)
	}
	for _, path := range []string{filepath.Join(t.TempDir(), "none.json"), write(t, `{"vim": true}`)} {
		if s, err := Load(path); err != nil || !s.Improvements.Enabled {
			t.Errorf("%s: %v, %v", path, s.Improvements, err)
		}
	}
}
