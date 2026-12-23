package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestThemeSetting(t *testing.T) {
	for text, want := range map[string]ThemeChoice{
		`{}`:                                    {Name: "dark"},
		`{"theme":"light"}`:                     {Name: "light"},
		`{"theme":"no-such-one"}`:               {Name: "no-such-one"},
		`{"theme":""}`:                          {Name: "dark"},
		`{"theme":null}`:                        {Name: "dark"},
		`{"theme":{"light":"a","dark":"nord"}}`: {Light: "a", Dark: "nord"},
		`{"theme":{"dark":"nord"}}`:             {Light: "light", Dark: "nord"},
		`{"theme":{}}`:                          {Light: "light", Dark: "dark"},
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path)
		if err != nil || s.Theme != want {
			t.Errorf("%s: %+v %v", text, s.Theme, err)
		}
		// What's written reads as the same.
		data, err := json.Marshal(want)
		var back ThemeChoice
		if err != nil || json.Unmarshal(data, &back) != nil || back != want {
			t.Errorf("%+v is written %s, read as %+v", want, data, back)
		}
	}
	pair := ThemeChoice{Light: "a", Dark: "b"}
	if pair.For(true) != "a" || pair.For(false) != "b" || NamedTheme("c").For(true) != "c" || (ThemeChoice{}).For(true) != "dark" {
		t.Error("For")
	}
	var c ThemeChoice
	if err := json.Unmarshal([]byte(`5`), &c); err == nil {
		t.Error("5 is a theme")
	}
}
