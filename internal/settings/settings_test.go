package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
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
	t.Setenv("SHELL", "/bin/fish")
	s, err := Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{
		Prefix: "ctrl+b", Shell: "/bin/fish", Scrollback: 10000,
		View: []string{"nvim", "-R"}, Edit: []string{"nvim"}, Keys: map[string]string{},
		Vim: true, KeyPopup: KeyPopup{Corner: "bottom-left", DelayMs: 300}, LineNumbers: "copy", TabIcons: "emoji",
		ContextWindows: map[string]int{}, Notify: true, Motion: "auto", TopBar: true, KeyHints: true, TabBarWidth: 28, ReopenTabs: true, Plugins: map[string]json.RawMessage{},
		Harness: Harness{FreshAfterMinutes: 30}, StandingProjects: []StandingProject{},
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

func TestTopBarDefaultsOnAndCanBeTurnedOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := Load(path)
	if err != nil || !s.TopBar {
		t.Fatalf("default = %v, %v", s.TopBar, err)
	}
	os.WriteFile(path, []byte(`{"topBar":false}`), 0o644)
	if s, err = Load(path); err != nil || s.TopBar {
		t.Fatalf("topBar false gave %v, %v", s.TopBar, err)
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

func TestTabBarWidthDefaultAndClamp(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	if s.TabBarWidth != 28 || !s.ReopenTabs {
		t.Fatalf("defaults %d %v", s.TabBarWidth, s.ReopenTabs)
	}
	for body, want := range map[string]int{`{"tabBarWidth": 5}`: 16, `{"tabBarWidth": 99}`: 60, `{"tabBarWidth": 40}`: 40} {
		s, err := Load(write(t, body))
		if err != nil {
			t.Fatal(err)
		}
		if s.TabBarWidth != want {
			t.Fatalf("%s gave %d, want %d", body, s.TabBarWidth, want)
		}
	}
	s, err = Load(write(t, `{"reopenTabs": false}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.ReopenTabs {
		t.Fatal("reopenTabs should be false")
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
