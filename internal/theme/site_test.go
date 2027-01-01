package theme

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

// The web page in site/ offers InOut's own themes, in the colours InOut draws
// them in. After a theme changes, UPDATE=1 scripts/test ./internal/theme -run
// TestTheSiteHasTheThemes writes them again.
func TestTheSiteHasTheThemes(t *testing.T) {
	const file = "../../site/themes.js"
	type entry struct {
		ID      string            `json:"id"`
		Name    string            `json:"name"`
		Light   bool              `json:"light"`
		Colours map[string]string `json:"colours"`
	}
	var all []entry
	for _, e := range Files("").List() {
		r, err := Load("", e.ID)
		if err != nil {
			t.Fatal(err)
		}
		c := Names(r.Theme)
		for name, hex := range Keys(r.Theme) {
			c[name] = hex
		}
		all = append(all, entry{e.ID, r.Name, IsLight(r.Theme), c})
	}
	if len(all) < 2 {
		t.Fatalf("%d themes", len(all))
	}
	js, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	want := append([]byte("// InOut's own themes, written by a test: see internal/theme/site_test.go.\nwindow.THEMES = "), js...)
	want = append(bytes.ReplaceAll(want, []byte(`{"id"`), []byte("\n"+`{"id"`)), ";\n"...)
	if os.Getenv("UPDATE") != "" {
		if err := os.WriteFile(file, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Error("site/themes.js isn't the themes InOut has")
	}
}
