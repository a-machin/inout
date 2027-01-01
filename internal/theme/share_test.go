package theme

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// own is a config folder with themes in it.
func own(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "themes"), 0o755); err != nil {
		t.Fatal(err)
	}
	for id, text := range files {
		if err := os.WriteFile(filepath.Join(dir, "themes", id+".json"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func themeText(t *testing.T, dir, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "themes", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var mine = map[string]string{
	"plain":  `{"name": "Plain", "colours": {"background": "#102030", "text": "#ffeedd"}}`,
	"ocean":  `{"name": "Ocean", "extends": "nord", "colours": {"accent": "#ffcc00"}, "overrides": {"border": "#884422"}}`,
	"deep":   `{"name": "Deep", "extends": "ocean", "colours": {"background": "#0a1018"}, "overrides": {"symbols": ["#ffffff","#eeeeee","#dddddd","#cccccc","#bbbbbb","#aaaaaa","#fefefe","#efefef"]}}`,
	"noname": `{"extends": "dark", "colours": {"done": "#55ff55"}}`,
}

// What's copied, pasted into an InOut with none of the person's files, is the
// same theme to the last colour. Only the shipped dark differs, in leaving
// the terminal's own background.
func TestCopyThenPasteIsTheSameTheme(t *testing.T) {
	dir := own(t, mine)
	for _, e := range Files(dir).List() {
		text, err := Share(Files(dir), e.ID)
		if err != nil {
			t.Fatalf("%s: %v", e.ID, err)
		}
		was, err := Load(dir, e.ID)
		if err != nil {
			t.Fatal(err)
		}
		for how, sent := range map[string]string{
			"as it is":      string(text),
			"in a fence":    "try this one:\n```json\n" + string(text) + "```\nit's {nice}",
			"from terminal": strings.ReplaceAll(string(text), "\n", "\r"),
			"from a chat":   strings.NewReplacer(`"`, "“", "  ", "\u00a0 ").Replace(string(text)),
		} {
			to := t.TempDir()
			got, err := ReadShared(Files(to), sent)
			if err != nil {
				t.Errorf("%s %s: %v", e.ID, how, err)
				continue
			}
			want := was.Theme
			want.Paint = true
			if got.Theme != want {
				t.Errorf("%s %s isn't the same theme", e.ID, how)
			}
			id, err := got.Save(got.Name)
			if err != nil {
				t.Fatal(err)
			}
			if again, err := Load(to, id); err != nil || again.Theme != want || !again.Own {
				t.Errorf("%s %s isn't the same once saved: %v", e.ID, how, err)
			}
		}
	}
}

func TestPasteNeverTakesAnothersName(t *testing.T) {
	dir := own(t, mine)
	before := themeText(t, dir, "ocean")
	got, err := ReadShared(Files(dir), `{"name": "Ocean", "colours": {"background": "#000000", "text": "#ffffff"}}`)
	if err != nil || got.Asked != "Ocean" || got.Name != "Ocean 2" {
		t.Fatalf("%q %q %v", got.Asked, got.Name, err)
	}
	if id, err := got.Save("ocean"); err != nil || id == "ocean" {
		t.Errorf("saved as %q, %v", id, err)
	}
	if themeText(t, dir, "ocean") != before {
		t.Error("the theme that had the name was written over")
	}
	// A shipped one's name would hide it.
	if got, _ := ReadShared(Files(dir), `{"name": "Nord", "extends": "nord"}`); got.ID == "nord" || got.Name == "Nord" {
		t.Errorf("took a shipped theme's: %q %q", got.ID, got.Name)
	}
}

func TestBadPastedTextSaysWhatAndWhere(t *testing.T) {
	for text, want := range map[string]string{
		"hello":                       "there's no theme in that",
		"":                            "there's no theme in that",
		"look:\n{\n \"colours\": {\n": "line 3: the file ends too soon",
		"a\nb\n{\"colours\":{\"background\":\"#000000\",\n\"text\":\"blue\"}}": `line 4: "blue" isn't a colour`,
		"{\"hello\": 1}":                         "a theme needs colours.background",
		"{\n\"extends\": \"nowhere\"}":           `line 2: extends "nowhere"`,
		"{\n\"colours\": {\n\"text\" \"#fff\"}}": "line 3: invalid character",
	} {
		_, err := ReadShared(Files(t.TempDir()), text)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gave %v, want %q", text, err, want)
		}
	}
}

func TestAccentsLeaveAFileNameReadable(t *testing.T) {
	if id, name := Free(Files(t.TempDir()), "Rosé Straße"); id != "rose-strasse" || name != "Rosé Straße" {
		t.Errorf("got %q, %q", id, name)
	}
}

func TestNamesAreSafeToDraw(t *testing.T) {
	got, err := ReadShared(Files(""), `{"name": "Bad\u001b[31m\nname\u202e", "extends": "dark"}`)
	if err != nil || strings.ContainsAny(got.Name, "\x1b\n\u202e") {
		t.Errorf("%q, %v", got.Name, err)
	}
	if n := CleanName(strings.Repeat("ab ", 40)); len(n) > longest {
		t.Errorf("%d long", len(n))
	}
}

func TestDraftOfAShippedThemeIsACopyWithWhatDiffers(t *testing.T) {
	dir := t.TempDir()
	d, err := Edit(Files(dir), "nord")
	if err != nil || !d.New || d.Name != "My Nord" {
		t.Fatalf("%+v, %v", d, err)
	}
	if r, err := d.Preview(); err != nil || r.Theme != mustLoad(t, "", "nord").Theme {
		t.Errorf("a copy with nothing changed isn't Nord: %v", err)
	}
	d.Set("accent", "#ffcc00")
	d.Set("done", "#00ff00")
	d.Reset("done")
	d.Set("text", d.Colour("text"))
	if !d.Changed("accent") || d.Changed("done") || d.Changed("text") {
		t.Error("changed isn't what's different")
	}
	id, err := d.Save("Sunny Nord")
	if err != nil || id != "sunny-nord" {
		t.Fatalf("%q %v", id, err)
	}
	var file map[string]any
	if err := json.Unmarshal([]byte(themeText(t, dir, id)), &file); err != nil {
		t.Fatal(err)
	}
	if len(file) != 3 || file["name"] != "Sunny Nord" || file["extends"] != "nord" || len(file["colours"].(map[string]any)) != 1 {
		t.Errorf("wrote %v", file)
	}
	if in, _ := os.ReadDir(filepath.Join(dir, "themes")); len(in) != 1 {
		t.Errorf("%d files", len(in))
	}
}

func mustLoad(t *testing.T, dir, id string) Resolved {
	t.Helper()
	r, err := Load(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A person's own file keeps what InOut doesn't know, and a new background
// takes the panels that were made for the old one with it.
func TestDraftOfTheirOwnTheme(t *testing.T) {
	dir := own(t, map[string]string{"mine": `{"later": {"x": 1}, "name": "Mine", "appearance": "dark", "extends": "dark", "overrides": {"surface": "#111111", "open": "#222222"}}`})
	d, err := Edit(Files(dir), "mine")
	if err != nil || d.New {
		t.Fatal(err)
	}
	d.Set("accent", "#ffcc00")
	if got := d.Dropped(); len(got) != 1 || got[0] != "open" {
		t.Errorf("a new accent drops %v", got)
	}
	d.Set("background", "#fafafa")
	d.Set("text", "#101010")
	if id, err := d.Save("ignored"); err != nil || id != "mine" {
		t.Fatalf("%q %v", id, err)
	}
	text := themeText(t, dir, "mine")
	for _, want := range []string{`"later"`, `"name": "Mine"`, `"appearance": "light"`} {
		if !strings.Contains(text, want) {
			t.Errorf("no %s in %s", want, text)
		}
	}
	if strings.Contains(text, "overrides") {
		t.Errorf("the old panels stayed: %s", text)
	}
	for _, w := range mustLoad(t, dir, "mine").Warnings {
		if w.Key == "appearance" {
			t.Errorf("warns %v", w)
		}
	}
}

func TestRenameUsersAndOrigin(t *testing.T) {
	dir := own(t, mine)
	if err := Rename(Files(dir), "ocean", " Sea "); err != nil {
		t.Fatal(err)
	}
	if r := mustLoad(t, dir, "ocean"); r.Name != "Sea" || r.ID != "ocean" {
		t.Errorf("%q %q", r.ID, r.Name)
	}
	if err := Rename(Files(dir), "nord", "Mine now"); err == nil {
		t.Error("renamed a shipped theme")
	}
	if got := Users(Files(dir), "ocean"); len(got) != 1 || got[0] != "Deep" {
		t.Errorf("used by %v", got)
	}
	for id, want := range map[string]string{"deep": "nord", "plain": "dark", "noname": "dark", "light": "light"} {
		if got := Origin(Files(dir), id); got != want {
			t.Errorf("%s was made from %s", id, got)
		}
	}
}

// Two states made the same in any shipped theme are put right by the colour
// offered, which is drawn as given.
func TestNearestCanBeReadAndToldApart(t *testing.T) {
	for _, e := range Files("").List() {
		for _, pair := range [][2]string{{"done", "accent"}, {"working", "error"}, {"needsYou", "done"}} {
			d, err := Edit(Files(""), e.ID)
			if err != nil {
				t.Fatal(err)
			}
			d.Set(pair[0], d.Colour(pair[1]))
			r, err := d.Preview()
			if err != nil {
				t.Fatal(err)
			}
			if len(Alike(r.Theme)[pair[0]]) == 0 {
				t.Errorf("%s: the same colour isn't alike", e.ID)
			}
			near, ok := Nearest(r.Theme, pair[0])
			if !ok {
				t.Errorf("%s: nothing near %s", e.ID, pair[0])
				continue
			}
			d.Set(pair[0], near)
			if r, _ = d.Preview(); len(Alike(r.Theme)[pair[0]]) > 0 || Keys(r.Theme)[pair[0]] != near {
				t.Errorf("%s: %s for %s is alike %v, drawn %s", e.ID, near, pair[0], Alike(r.Theme), Keys(r.Theme)[pair[0]])
			}
		}
	}
	if _, ok := Nearest(Default(), "background"); ok {
		t.Error("offered a background")
	}
}

func TestToneThereAndBack(t *testing.T) {
	for _, e := range Files("").List() {
		for k, c := range Keys(mustLoad(t, "", e.ID).Theme) {
			if got := ToneOf(c).Hex(); got != c {
				t.Errorf("%s %s: %s came back %s", e.ID, k, c, got)
			}
		}
	}
	for typed, want := range map[string]string{"#8cd": "#88ccdd", " 88C0D0 ": "#88c0d0", "#88c0d0": "#88c0d0"} {
		if got, err := ReadColour(typed); err != nil || got != want {
			t.Errorf("%q is %q, %v", typed, got, err)
		}
	}
	for _, typed := range []string{"", "blue", "#12345", `"#123456"`} {
		if got, err := ReadColour(typed); err == nil {
			t.Errorf("%q is %q", typed, got)
		}
	}
}

// A file changed by hand while its colours are up keeps what was written.
func TestSavingKeepsWhatWasWrittenMeanwhile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(Files(dir).Own, "mine.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"extends":"nord"}`)
	d, err := Edit(Files(dir), "mine")
	if err != nil {
		t.Fatal(err)
	}
	d.Set("accent", "#ffcc00")
	write(`{"extends":"nord","author":"me","colours":{"done":"#88cc88"}}`)
	if _, err := d.Save(""); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	for _, want := range []string{"author", "#88cc88", "#ffcc00"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("%s went: %s", want, got)
		}
	}
	write(`{"extends":`)
	d.Set("accent", "#00ccff")
	if _, err := d.Save(""); err == nil {
		t.Error("saved over a file that can't be read")
	}
}

func TestUsersOfAThemeThatCantBeRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(Files(dir).Own, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"base": `{"extends":`, "child": `{"extends":"base"}`} {
		if err := os.WriteFile(filepath.Join(Files(dir).Own, name+".json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := Users(Files(dir), "base"); len(got) != 1 {
		t.Errorf("got %v", got)
	}
}

func TestAPastedThemeWithListsInListsIsRefused(t *testing.T) {
	text := `{"extends":"dark","x":` + strings.Repeat("[", 9000) + strings.Repeat("]", 9000) + `}`
	if _, err := ReadShared(Files(t.TempDir()), text); err == nil {
		t.Error("it was taken")
	}
}

// themesIn writes the person's themes and gives the config folder.
func themesIn(t *testing.T, own map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(Files(dir).Own, 0o700); err != nil {
		t.Fatal(err)
	}
	for id, text := range own {
		if err := os.WriteFile(filepath.Join(Files(dir).Own, id+".json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Only the overrides that saving said it would clear go, not one written or
// changed by hand since.
func TestSavingKeepsAnOverrideWrittenMeanwhile(t *testing.T) {
	dir := themesIn(t, map[string]string{"mine": `{"extends":"nord","overrides":{"open":"#111111","bar":"#222222"}}`})
	path := filepath.Join(Files(dir).Own, "mine.json")
	d, err := Edit(Files(dir), "mine")
	if err != nil {
		t.Fatal(err)
	}
	d.Set("accent", "#ffcc00")
	d.Set("background", "#101010")
	before := strings.Join(d.Dropped(), " ")
	if !strings.Contains(before, "open") || !strings.Contains(before, "bar") {
		t.Fatalf("this test needs both to go: %s", before)
	}
	os.WriteFile(path, []byte(`{"extends":"nord","overrides":{"open":"#333333","bar":"#222222","selected":"#444444"}}`), 0o600)
	if _, err := d.Save(""); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if s := string(got); !strings.Contains(s, "#333333") || !strings.Contains(s, "#444444") || strings.Contains(s, "#222222") {
		t.Errorf("saved %s", s)
	}
}

func TestSavingAThemeWhoseFileHasGone(t *testing.T) {
	dir := themesIn(t, map[string]string{"mine": `{"extends":"nord","author":"me"}`})
	path := filepath.Join(Files(dir).Own, "mine.json")
	d, err := Edit(Files(dir), "mine")
	if err != nil {
		t.Fatal(err)
	}
	d.Set("accent", "#ffcc00")
	os.Remove(path)
	if _, err := d.Save(""); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !strings.Contains(string(got), "#ffcc00") || !strings.Contains(string(got), "author") {
		t.Errorf("saved %s", got)
	}
}

func TestUsersOfBrokenThemes(t *testing.T) {
	dir := themesIn(t, map[string]string{
		"a": `{"extends":"b"}`, "b": `{"extends":"a"}`, // round and round: either can go
		"base": `{"extends":"nord"}`, "mid": `{"extends":"base",`,
		"bad": `{`, "bom": "\ufeff" + `{"extends":"bad"}`,
	})
	for id, want := range map[string]int{"a": 0, "b": 0, "base": 1, "bad": 1, "bom": 0} {
		if got := Users(Files(dir), id); len(got) != want {
			t.Errorf("%s: %v, want %d", id, got, want)
		}
	}
}

// A theme has the name that was typed, and it's drawn without what doesn't show.
func TestANameIsKeptAsTyped(t *testing.T) {
	const typed, drawn = "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645\u200f 10\u00a0km  b", "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645 10 km b"
	dir := own(t, mine)
	if err := Rename(Files(dir), "ocean", typed); err != nil {
		t.Fatal(err)
	}
	if r := mustLoad(t, dir, "ocean"); r.Name != typed || CleanName(r.Name) != drawn {
		t.Errorf("it's %+q, drawn as %+q", r.Name, CleanName(r.Name))
	}
	// One that looks the same is another name's.
	if _, free := Free(Files(dir), drawn); free != drawn+" 2" {
		t.Errorf("one drawn the same is called %+q", free)
	}
	long := strings.Repeat("a", longest)
	if err := Rename(Files(dir), "ocean", long); err != nil {
		t.Fatal(err)
	}
	if _, free := Free(Files(dir), long); free != long+" 2" {
		t.Errorf("one with the longest name is called %q", free)
	}
	if TooLong(strings.Repeat("\u00e9", longest)) != "" || TooLong(strings.Repeat("a", longest+1)) == "" {
		t.Error("the most a name can have isn't what's kept")
	}
}
