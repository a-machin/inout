package theme

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/configfile"
)

func preview(t *testing.T, text string) Resolved {
	t.Helper()
	r, err := Preview(Files(""), "mine", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func said(r Resolved) string {
	var out []string
	for _, w := range r.Warnings {
		out = append(out, w.Key+": "+w.Text)
	}
	return strings.Join(out, "\n")
}

func TestOwnThemeWins(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "themes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "themes", "nord.json"),
		[]byte(`{"extends":"nord","name":"My Nord","colours":{"accent":"#ffcc00"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Load(dir, "nord")
	if err != nil || r.Name != "My Nord" || !r.Own || hex(r.Theme.Focus) != "#ffcc00" || hex(r.Theme.Background) != "#2e3440" {
		t.Errorf("%v %+v", err, r)
	}
	if _, err := Load(dir, "nrod"); !errors.Is(err, configfile.ErrMissing) || !strings.Contains(err.Error(), `no theme called "nrod"`) {
		t.Errorf("%v", err)
	}
}

// Changing the accent of dark changes what's made from the accent, and
// nothing else but that the window paints its own background.
func TestChangingOneKeyColourOfDark(t *testing.T) {
	r := preview(t, `{"extends":"dark","colours":{"accent":"#ff8800"}}`)
	want := Default()
	want.Paint, want.Focus, want.Open = true, r.Theme.Focus, r.Theme.Open
	if r.Theme != want {
		t.Errorf("got  %v\nwant %v", r.Theme, want)
	}
	if hex(r.Theme.Focus) != "#ff8800" || hex(r.Theme.Open) == hex(Default().Open) {
		t.Errorf("accent %s, open %s", hex(r.Theme.Focus), hex(r.Theme.Open))
	}
	if same := preview(t, `{"extends":"dark","colours":{"accent":"#6CB6FF"}}`); same.Theme.Open != Default().Open {
		t.Error("the same accent again made Open anew")
	}
}

// Only dark's seven key colours give a close relative of dark.
func TestDarksKeyColoursMakeItsRelative(t *testing.T) {
	for id, was := range map[string]Theme{"dark": Default(), "light": Light()} {
		s := spec{}
		f, err := Files("").Read(id)
		if err != nil {
			t.Fatal(err)
		}
		if s, err = read(f); err != nil {
			t.Fatal(err)
		}
		s.overrides, s.symbols = nil, nil
		got, _ := s.make()
		for name := range madeFrom {
			if name == "symbols" {
				continue
			}
			by := apart(*got.slot(name), *was.slot(name))
			t.Logf("%s %s: %s, was %s, %.3f", id, name, hex(*got.slot(name)), hex(*was.slot(name)), by)
			if by > 0.04 {
				t.Errorf("%s: %s is %s, was %s", id, name, hex(*got.slot(name)), hex(*was.slot(name)))
			}
		}
	}
}

func TestOverridesAreUsedAsGiven(t *testing.T) {
	r := preview(t, "{\"colours\":{\"background\":\"#222\",\"text\":\"#eee\"},\n\"overrides\":{\"border\":\"#ff0000\",\n\"muted\":\"#333\"}}")
	if hex(r.Theme.Border) != "#ff0000" || hex(r.Theme.Muted) != "#333333" || hex(r.Theme.Background) != "#222222" {
		t.Errorf("%+v", r.Theme)
	}
	if len(r.Warnings) != 1 || r.Warnings[0].Line != 3 || !strings.Contains(said(r), "hard to read") {
		t.Errorf("%+v", r.Warnings)
	}
}

// Changing what words are drawn on in a file that extends dark moves dark's
// own words, and nothing blames the person for those.
func TestChangingASurfaceOfDark(t *testing.T) {
	r := preview(t, `{"extends":"dark","overrides":{"selected":"#5a6080"}}`)
	if bad := unreadable(r.Theme); len(bad) > 0 || strings.Contains(said(r), "hard to read") {
		t.Errorf("%v\n%s", bad, said(r))
	}
	r = preview(t, `{"extends":"dark","overrides":{"symbols":["#111","#111","#111","#111","#111","#111","#111","#111"]}}`)
	if hex(r.Theme.Symbols[0]) != "#111111" || !strings.Contains(said(r), "hard to see") {
		t.Errorf("symbols: %s", said(r))
	}
}

func TestWhatIsWorthSaying(t *testing.T) {
	for _, c := range []struct{ name, text, says string }{
		{"no such colour", `{"extends":"nord","colours":{"acent":"#ffffff"}}`, "acent"},
		{"text on itself", `{"extends":"nord","colours":{"text":"#2e3440"}}`, "colours.text: #2e3440 can't be read on this theme's backgrounds, so it's drawn as #"},
		{"two alike", `{"extends":"nord","colours":{"done":"#ebcb8b"}}`, "working and done are hard to tell apart"},
		{"the wrong appearance", `{"extends":"nord","appearance":"light"}`, `appearance should be "dark"`},
	} {
		if got := said(preview(t, c.text)); !strings.Contains(got, c.says) {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	if got := preview(t, `{"extends":"nord","colours":{"background":"#fffff0","text":"#101010"}}`); !IsLight(got.Theme) {
		t.Errorf("a light one from nord: %q", said(got))
	}
}

func TestMistakesInATheme(t *testing.T) {
	for _, c := range []struct {
		name, text string
		line       int
		says       string
	}{
		{"not a colour", "{\"extends\":\"nord\",\n\"colours\":{\n\"accent\":\"blue\"}}", 3, `"blue" isn't a colour`},
		{"a number", "{\"extends\":\"nord\",\"colours\":{\"accent\":4}}", 1, "4 isn't a colour"},
		{"a bad override", "{\"extends\":\"nord\",\n\"overrides\":{\"border\":\"#12\"}}", 2, "isn't a colour"},
		{"colours not an object", "{\"extends\":\"nord\",\n\"colours\":[]}", 2, "colours has to be"},
		{"no text", "{\n\"colours\":{\"background\":\"#000\"}}", 2, "colours.text"},
		{"seven symbols", "{\"extends\":\"nord\",\n\"overrides\":{\"symbols\":[\"#fff\"]}}", 2, "8 colours"},
		{"nothing", "{}", 0, "colours.background"},
	} {
		_, err := Preview(Files(""), "mine", []byte(c.text))
		var p *configfile.Problem
		if !errors.As(err, &p) || p.Line != c.line || !strings.Contains(p.Text, c.says) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// Every colour a theme has can be set in a file, and is known.
func TestEveryColourHasAName(t *testing.T) {
	var th Theme
	names := map[any]bool{}
	for _, name := range append([]string{}, keyNames...) {
		names[th.slot(name)] = true
	}
	for name := range madeFrom {
		if name != "symbols" {
			names[th.slot(name)] = true
		}
	}
	// Focus to Open, less Symbols, Hardest, Paint and Edge.
	if len(names) != 27 {
		t.Errorf("%d colours have names", len(names))
	}
}

func TestDarkAloneLeavesTheBackground(t *testing.T) {
	if Default().Paint || !Light().Paint || !preview(t, `{"extends":"dark"}`).Theme.Paint {
		t.Error("only the shipped dark leaves the terminal's own background")
	}
}

func BenchmarkMake(b *testing.B) {
	for b.Loop() {
		if _, err := Load("", "nord"); err != nil {
			b.Fatal(err)
		}
	}
}

// Every shipped theme that says it's based on another's has that one's
// licence beside it.
func TestLicencesAreShipped(t *testing.T) {
	data, err := embedded.ReadFile("shipped/LICENCES.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range Files("").List() {
		f, err := Files("").Read(e.ID)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(f.JSON), "(MIT") && !strings.Contains(string(data), e.ID) {
			t.Errorf("no licence for %s", e.ID)
		}
	}
}
