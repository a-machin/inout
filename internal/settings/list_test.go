package settings

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// names is every setting in the struct, dotted inside an object that has
// settings of its own.
func names(t reflect.Type, under string) []string {
	var out []string
	for f := range t.Fields() {
		name := f.Tag.Get("json")
		if name == "-" {
			continue
		}
		if f.Type.Kind() == reflect.Struct && f.Type.Name() != "ThemeChoice" {
			out = append(out, names(f.Type, under+name+".")...)
			continue
		}
		out = append(out, under+name)
	}
	return out
}

func TestEveryFieldIsInTheList(t *testing.T) {
	want := map[string]bool{}
	for _, name := range names(reflect.TypeFor[Settings](), "") {
		want[name] = true
	}
	groups, last := map[string]bool{}, ""
	for _, s := range List() {
		if !want[s.Name] {
			t.Errorf("%s is listed but isn't a field, or is listed twice", s.Name)
		}
		delete(want, s.Name)
		if s.Label == "" || s.Group == "" || !strings.HasSuffix(s.About, ".") || s.Applies == "" {
			t.Errorf("%s has something left out: %+v", s.Name, s)
		}
		if s.Group != last && groups[s.Group] {
			t.Errorf("%s is away from the rest of %s", s.Name, s.Group)
		}
		last = s.Group
		groups[s.Group] = true
		// Which themes there are is for package theme to say.
		if s.Kind == Pick && s.Name != "theme" && len(s.Choices()) < 2 {
			t.Errorf("%s has no choices", s.Name)
		}
		if s.Kind == Number && (s.Min >= s.Max || s.Step == 0 || s.Unit == "") {
			t.Errorf("%s has no limits, step or unit", s.Name)
		}
	}
	for name := range want {
		t.Errorf("%s isn't in the list", name)
	}
}

// Every default is one the setting's own checks pass.
func TestDefaultsAreAllowed(t *testing.T) {
	for _, s := range List() {
		if err := s.Check(s.Default()); err != nil {
			t.Errorf("%s: %v", s.Name, err)
		}
	}
}

func TestCommandsAreNeverAProjects(t *testing.T) {
	for _, name := range []string{"shell", "view", "edit"} {
		if s, ok := Named(name); !ok || s.Project {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

// The README's table has every setting with its default.
func TestReadmeHasEverySetting(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(data), "| Setting | On the settings page | Default | Applies |")
	table, _, _ = strings.Cut(table, "\n\n")
	rows, applies, labels := map[string]string{}, map[string]string{}, map[string]string{}
	for _, m := range regexp.MustCompile("(?m)^\\| `([^`]+)` \\| (.*?) \\| (.*?) \\| (.*?) \\|$").FindAllStringSubmatch(table, -1) {
		labels[m[1]], rows[m[1]], applies[m[1]] = m[2], m[3], m[4]
	}
	for _, s := range List() {
		want := s.DefaultIs
		if want == "" {
			var b bytes.Buffer
			enc := json.NewEncoder(&b)
			if err := enc.Encode(s.Default()); err != nil {
				t.Fatal(err)
			}
			want = "`" + strings.TrimSpace(b.String()) + "`"
		}
		if got, ok := rows[s.Name]; !ok || got != want {
			t.Errorf("the README says %s is %q, want %q", s.Name, got, want)
		}
		if labels[s.Name] != s.Label {
			t.Errorf("the README calls %s %q, want %q", s.Name, labels[s.Name], s.Label)
		}
		if applies[s.Name] != string(s.Applies) {
			t.Errorf("the README says %s applies %q, want %q", s.Name, applies[s.Name], s.Applies)
		}
		delete(rows, s.Name)
	}
	for name := range rows {
		t.Errorf("the README has %s, which isn't a setting", name)
	}
}

// docs/settings.schema.json is Schema's output. To write it again:
// UPDATE_SCHEMA=1 scripts/test ./internal/settings -run Schema
func TestSchemaFileIsUpToDate(t *testing.T) {
	const file = "../../docs/settings.schema.json"
	want := Schema()
	if os.Getenv("UPDATE_SCHEMA") != "" {
		if err := os.WriteFile(file, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, want) {
		t.Errorf("it's out of date (%v): run UPDATE_SCHEMA=1 scripts/test ./internal/settings -run Schema", err)
	}
	var v struct {
		Properties map[string]struct {
			Type       any
			Enum       []any
			Properties map[string]struct{ Maximum int }
		}
	}
	if err := json.Unmarshal(want, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Properties["motion"].Enum) != 3 || v.Properties["keyPopup"].Properties["delayMs"].Maximum != MaxKeyPopupDelay {
		t.Errorf("the schema is %s", want)
	}
}

// A setting whose choices come from elsewhere takes anything until they do.
func TestChoicesFromElsewhere(t *testing.T) {
	t.Cleanup(func() { SetChoices("motion", nil) })
	SetChoices("motion", func() []Choice { return []Choice{{"slow", "Slow"}, {"fast", "Fast"}} })
	if s := load(t, `{"motion": "fast"}`); s.Motion != "fast" || len(s.Problems) != 0 {
		t.Errorf("got %q, %v", s.Motion, s.Problems)
	}
	if s := load(t, `{"motion": "auto"}`); len(s.Problems) != 1 {
		t.Errorf("one that isn't there: %v", s.Problems)
	}
}

// badName is the lists by a number, which only InOut's own code knows them by.
var badName = regexp.MustCompile(`(?i)\bcolumns? [12]\b`)

// Every setting says what it is in words that need no knowledge of the code,
// and what's in use when nothing is set.
func TestEverySettingIsInPlainWords(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range append(List(), ProjectList()...) {
		if n := utf8.RuneCountInString(s.Label); n > 35 {
			t.Errorf("%s: %q is %d characters, too long for the page", s.Name, s.Label, n)
		}
		if s.Find == "" || strings.Contains(s.Find, ",") {
			t.Errorf("%s has no other words to find it by, or has commas in them: %q", s.Name, s.Find)
		}
		if text, isText := s.Default().(string); s.Unset == "" && (s.Kind == Table || isText && text == "" && s.Name != "colour") {
			t.Errorf("%s doesn't say what's used when it's empty", s.Name)
		}
		said := []string{s.Label, s.About, s.Unset, s.Zero}
		if s.Choices != nil {
			for _, c := range s.Choices() {
				said = append(said, c.Label)
			}
		}
		for _, text := range said {
			if text == "none" || text == "-" || badName.MatchString(text) || strings.ContainsAny(text, "—–") || strings.Contains(text, "settings.json") {
				t.Errorf("%s says %q", s.Name, text)
			}
		}
		if strings.Contains(s.About+s.Own, "harness") && !strings.Contains(s.About+s.Own, "the Claude") && !strings.Contains(s.About+s.Own, "the Claudes") {
			t.Errorf("%s doesn't say what a harness is: %q", s.Name, s.About)
		}
		if other := s.Label; seen[other] && !s.Project {
			t.Errorf("two settings are called %q", other)
		}
		seen[s.Label] = true
	}
}

func TestCount(t *testing.T) {
	for _, c := range []struct {
		name string
		n    int
		want string
	}{
		{"sleepAfterHours", 0, "never"}, {"sleepAfterHours", 24, "after 24 hours idle"}, {"sleepAfterHours", 1, "after 1 hour idle"},
		{"scrollback", 10000, "10,000 lines"}, {"wheelLines", 1, "1 line a step"},
		{"keys", 0, "nothing changed"}, {"keys", 3, "3 changed"}, {"contextWindows", 1, "1 model set"},
		{"weekBudget", 0, "no budget"}, {"weekBudget", 85, "85%"},
	} {
		s, ok := Named(c.name)
		if !ok {
			s, _ = projectSettingNamed(c.name) // one only a project has
		}
		if s.Count(c.n) != c.want {
			t.Errorf("%s at %d is %q, want %q", c.name, c.n, s.Count(c.n), c.want)
		}
	}
}
