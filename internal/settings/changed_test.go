package settings

import "testing"

func TestChanged(t *testing.T) {
	for _, c := range []struct {
		file, name string
		want       bool
	}{
		{`{}`, "layout", false},
		{`{"layout": "compact"}`, "layout", true},
		{`{"layout": "full"}`, "layout", false}, // in the file, but nothing differs
		{`{"topBar": false}`, "topBar", true},
		{`{"notifications": {"sound": "Frog"}}`, "notifications.sound", true},
		{`{"notifications": {"sound": "Frog"}}`, "notifications.quiet", false},
		{`{"keys": {}}`, "keys", false},
		{`{"keys": {"new-tab": "ctrl+t"}}`, "keys", true},
		{`{"standingProjects": []}`, "standingProjects", false},
		{`{"theme": "dark"}`, "theme", false},
		{`{"theme": {"light": "light", "dark": "dark"}}`, "theme", true},
		{`{"view": ["less"]}`, "view", true},
		{`{"agent": ""}`, "agent", false},
		{`{"agent": "codex"}`, "agent", true},
	} {
		s, err := read("settings.json", []byte(c.file), nil, nil)
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		set, _ := Named(c.name)
		if got := set.Changed(s, set.Default()); got != c.want {
			t.Errorf("%s: %s changed is %v, want %v", c.file, c.name, got, c.want)
		}
	}
}

func TestNothingIsChangedToStartWith(t *testing.T) {
	for _, set := range List() {
		if set.Changed(defaults(), set.Default()) {
			t.Errorf("%s is marked as changed in a settings.json with nothing in it", set.Name)
		}
	}
}
