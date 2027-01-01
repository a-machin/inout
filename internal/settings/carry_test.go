package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func partNamed(parts []Part, name string) *Part {
	for i := range parts {
		if parts[i].Name() == name {
			return &parts[i]
		}
	}
	return nil
}

func parts(t *testing.T, data string) []Part {
	t.Helper()
	out, _, err := Parts([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// sample is a value for s that isn't its default, as settings.json has it.
func sample(t *testing.T, s Setting) any {
	t.Helper()
	switch s.Kind {
	case Pick:
		if s.Choices == nil {
			return "nord"
		}
		for _, c := range s.Choices() {
			if c.Value != s.Default() {
				return c.Value
			}
		}
	case Switch:
		return !s.Default().(bool)
	case Number:
		if s.Default() == s.Max {
			return s.Min
		}
		return s.Max
	case Words:
		return []string{"code", "--wait"}
	case Key:
		return "ctrl+a"
	case Table:
		switch s.Name {
		case "keys":
			return map[string]string{"new-tab": "ctrl+n"}
		case "contextWindows":
			return map[string]int{"model-4.5": 400000}
		case "plugins":
			return map[string]any{"tally": map[string]any{"step": 2}}
		case "standingProjects":
			return []map[string]string{{"name": "Ops"}}
		}
	case Text:
		for _, v := range []string{"/bin/other", "10:30", "22:00-07:00"} {
			if s.Check(v) == nil && v != s.Default() {
				return v
			}
		}
	}
	t.Fatalf("this test has no sample for %s (%s): add one", s.Name, s.Kind)
	return nil
}

// Every setting in the list goes from one file to another, so a new one
// comes along with nothing to add.
func TestEverySettingIsCarried(t *testing.T) {
	for _, s := range List() {
		from := filepath.Join(t.TempDir(), "settings.json")
		if err := Set(from, s.Name, sample(t, s)); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(from)
		ps, unknown, err := Parts(data)
		if err != nil || len(unknown) > 0 || len(ps) != 1 || ps[0].Wrong != "" {
			t.Errorf("%s: parts %+v, unknown %v, err %v", s.Name, ps, unknown, err)
			continue
		}
		joined, err := Join(nil, ps)
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(t.TempDir(), "settings.json")
		os.WriteFile(to, joined, 0o600)
		want, _ := Load(from)
		got, _ := Load(to)
		a, _ := json.Marshal(s.Value(want))
		b, _ := json.Marshal(s.Value(got))
		if string(a) != string(b) {
			t.Errorf("%s: %s became %s", s.Name, a, b)
		}
	}
}

func TestACommandSaysItRuns(t *testing.T) {
	for _, s := range List() {
		if s.Kind == Words && !s.Runs {
			t.Errorf("%s names a program, so it needs Runs", s.Name)
		}
	}
	for _, name := range []string{"shell", "view", "edit"} {
		if s, _ := Named(name); !s.Runs {
			t.Errorf("%s needs Runs", name)
		}
	}
}

func TestPartsAreOneValueEach(t *testing.T) {
	ps := parts(t, `{
		"keyPopup": {"corner": "top-left", "delayMs": 100},
		"keys": {"new-tab": "ctrl+n", "help": ""},
		"contextWindows": {"model-4.5": 1000},
		"plugins": {"notes": {"model": "haiku", "askHours": 3}},
		"standingProjects": [{"name": "Ops"}, {"name": "General"}],
		"model": "opus", "shell": null
	}`)
	var names []string
	for _, p := range ps {
		names = append(names, p.Name())
	}
	want := "keyPopup.corner keyPopup.delayMs keys.new-tab keys.help contextWindows.model-4.5 plugins.notes.model plugins.notes.askHours standingProjects.Ops standingProjects.General model"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestPartsSayWhatCantBeUsed(t *testing.T) {
	ps, unknown, err := Parts([]byte(`{"motion": "sideways", "scrollback": 5, "vim": "yes", "sparkle": 1,
		"tabBarWidth": 3, "keyPopup": {"glow": 1}, "contextWindows": {"m": -1}, "standingProjects": [{"cwd": "/x"}], "model": "--danger"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"motion", "scrollback", "vim", "contextWindows.m", "standingProjects.", "model"} {
		if p := partNamed(ps, name); p == nil || p.Wrong == "" {
			t.Errorf("%s isn't said to be wrong: %+v", name, p)
		}
	}
	if p := partNamed(ps, "scrollback"); strings.Contains(p.Wrong, "is used") {
		t.Errorf("says what it would use instead: %q", p.Wrong)
	}
	if got := strings.Join(unknown, " "); got != "sparkle keyPopup.glow" {
		t.Errorf("unknown: %s", got)
	}
	if _, _, err := Parts([]byte(`{"vim": tr`)); err == nil {
		t.Error("half a file is read")
	}
}

func TestTheLastOfTwoCounts(t *testing.T) {
	ps := parts(t, `{"vim": true, "keys": {"help": "f1", "zoom": "f2"}, "VIM": false, "keys": {"help": "f3"}}`)
	if len(ps) != 2 || partNamed(ps, "vim").Value() != false || partNamed(ps, "keys.help").Value() != "f3" {
		t.Errorf("%+v", ps)
	}
}

func TestJoinKeepsWhatItIsntGiven(t *testing.T) {
	here := `{
  "sparkle": 1,
  "Keys": {"help": "f1", "zoom": "f2"},
  "standingProjects": [{"name": "Mine", "note": "kept"}, {"name": "ops", "cwd": "/old"}],
  "plugins": {"notes": {"model": "haiku", "record": false}},
  "vim": true
}`
	out, err := Join([]byte(here), parts(t, `{"vim": false, "keys": {"help": "f9"}, "plugins": {"notes": {"model": "sonnet"}},
		"standingProjects": [{"name": "Ops", "cwd": "/new"}, {"name": "More"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "sparkle": 1,
  "keys": {
    "help": "f9",
    "zoom": "f2"
  },
  "standingProjects": [
    {
      "name": "Mine",
      "note": "kept"
    },
    {
      "name": "Ops",
      "cwd": "/new"
    },
    {
      "name": "More"
    }
  ],
  "plugins": {
    "notes": {
      "model": "sonnet",
      "record": false
    }
  },
  "vim": false
}
`
	if string(out) != want {
		t.Errorf("got %s", out)
	}
	if _, err := Join([]byte(`{"vim": `), nil); err == nil {
		t.Error("joined onto half a file")
	}
}

// Agents can write a project's settings file, so nothing in it is a command.
func TestAProjectHasNoCommandOfItsOwn(t *testing.T) {
	for _, s := range List() {
		if s.Runs && s.Project {
			t.Errorf("%s is a program InOut starts, so a project can't have its own", s.Name)
		}
		if _, err := projectSettingNamed(s.Name); s.Runs && err == nil {
			t.Errorf("a project's settings file takes %s", s.Name)
		}
	}
}

func TestJoinOntoWhatIsOddlyWritten(t *testing.T) {
	for here, want := range map[string]string{
		`{"keys": null, "keyPopup": null, "plugins": {"notes": null}}`:                                 "f9",
		`{"keys": {"help": "f1"}, "Keys": {"help": "f2", "zoom": "f3"}}`:                               "f9 f3",
		`{"keyPopup": {"corner": "top-left"}, "KeyPopup": {"delayMs": 100}, "PLUGINS": {"notes": {}}}`: "f9",
	} {
		out, err := Join([]byte(here), parts(t, `{"keys": {"help": "f9"}, "keyPopup": {"delayMs": 700}, "plugins": {"notes": {"a": 1}}}`))
		if err != nil {
			t.Errorf("%s: %v", here, err)
			continue
		}
		s, _ := read("settings.json", out, nil, nil)
		if len(s.Problems) > 0 || s.KeyPopup.DelayMs != 700 || strings.TrimSpace(s.Keys["help"]+" "+s.Keys["zoom"]) != want || string(s.Plugins["notes"]) == "" {
			t.Errorf("%s became %s", here, out)
		}
		if strings.Contains(here, "top-left") && s.KeyPopup.Corner != "top-left" {
			t.Errorf("lost the corner: %s", out)
		}
	}
	if ps := parts(t, `{"plugins": {"a": {"x": 1}, "a": {"y": 2}}}`); len(ps) != 1 || ps[0].Name() != "plugins.a.y" {
		t.Errorf("a plugin there twice: %+v", ps)
	}
}

// null is not set, so the one before it counts, and what is in it stays.
func TestJoinLooksPastANull(t *testing.T) {
	for _, here := range []string{`{"keys": {"quit": "f1"}, "keys": null}`, `{"Keys": {"quit": "f1"}, "keys": null}`, `{"keys": null, "keys": {"quit": "f1"}}`} {
		out, err := Join([]byte(here), parts(t, `{"keys": {"help": "f9"}}`))
		if err != nil {
			t.Fatal(err)
		}
		if s, _ := read("settings.json", out, nil, nil); s.Keys["quit"] != "f1" || s.Keys["help"] != "f9" {
			t.Errorf("%s became %s", here, out)
		}
	}
	out, err := Join([]byte(`{"standingProjects": [{"name": "A"}], "standingProjects": null}`), parts(t, `{"standingProjects": [{"name": "B"}]}`))
	if s, _ := read("settings.json", out, nil, nil); err != nil || len(s.StandingProjects) != 2 {
		t.Errorf("%v %s", err, out)
	}
}

// The agent and model for every project go with a setup. What only one project
// has isn't a main setting, so it doesn't.
func TestASetupCarriesTheAgentButNothingOfAProjects(t *testing.T) {
	ps, unknown, err := Parts([]byte(`{"agent": "codex", "model": "fast", "about": "Timers.", "colour": "#88c0d0", "archiveAfterHours": 48}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"agent": "codex", "model": "fast"} {
		if p := partNamed(ps, name); p == nil || p.Wrong != "" || p.Value() != want {
			t.Errorf("%s is carried as %+v", name, p)
		}
	}
	if len(ps) != 3 || len(unknown) != 2 {
		t.Errorf("carried %d, and left out %v", len(ps), unknown)
	}
	out, err := Join([]byte(`{}`), ps)
	if err != nil || !strings.Contains(string(out), `"codex"`) || !strings.Contains(string(out), `"fast"`) {
		t.Errorf("joined as %s, %v", out, err)
	}
}

// Two always-there projects whose names only look the same each stay in a setup.
func TestProjectsThatLookTheSameAreBothCarried(t *testing.T) {
	const both = `{"standingProjects": [{"name": "Egg timer"}, {"name": "Egg  timer"}]}`
	for _, here := range []string{"", `{"standingProjects": [{"name": "Egg timer"}]}`} {
		out, err := Join([]byte(here), parts(t, both))
		if s, _ := read("settings.json", out, nil, nil); err != nil || len(s.StandingProjects) != 2 {
			t.Errorf("over %q: %v %s", here, err, out)
		}
	}
}
