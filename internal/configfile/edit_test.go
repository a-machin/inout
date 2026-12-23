package configfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditKeepsOrderAndKeysNobodyKnows(t *testing.T) {
	in := `{"zeta": 1, "name": "Mine", "colours": {"text": "#ffffff", "accent": "#112233"}, "overrides": {"border": "#000000"}}`
	out, err := Edit("mine.json", []byte(in), []Change{{"colours.accent", "#445566"}, {"colours.done", "#00ff00"}, {"name", "Yours <3"}}, []string{"overrides.border", "colours.gone"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "zeta": 1,
  "name": "Yours <3",
  "colours": {
    "text": "#ffffff",
    "accent": "#445566",
    "done": "#00ff00"
  }
}
`
	if string(out) != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

func TestEditMakesTheObjectAKeyIsIn(t *testing.T) {
	out, err := Edit("x.json", []byte(`{"extends":"nord"}`), []Change{{"colours.accent", "#445566"}}, nil)
	if err != nil || !strings.Contains(string(out), `"accent": "#445566"`) {
		t.Fatalf("%s, %v", out, err)
	}
	if _, err := Edit("x.json", []byte(`{"extends":`), nil, nil); err == nil || !strings.Contains(err.Error(), "x.json line 1") {
		t.Errorf("a broken file gave %v", err)
	}
	if _, err := Edit("x.json", []byte(`{"colours":"red"}`), []Change{{"colours.accent", "#445566"}}, nil); err == nil {
		t.Error("colours that isn't an object was written over")
	}
}

func TestRemoveTakesOnlyThePersonsFile(t *testing.T) {
	f := Folder{Own: t.TempDir()}
	if err := f.Write("mine", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err := f.Remove("mine"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.Own, "mine.json")); !os.IsNotExist(err) {
		t.Errorf("it's still there: %v", err)
	}
	for _, id := range []string{"mine", "../mine", ""} {
		if err := f.Remove(id); err == nil {
			t.Errorf("removing %q said nothing", id)
		}
	}
}
