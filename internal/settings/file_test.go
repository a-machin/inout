package settings

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// A change to what was read is the change Set makes to the file, down to the
// byte, and touches nothing.
func TestAChangeInMemoryIsTheOneOnTheDisk(t *testing.T) {
	for _, text := range []string{"", `{}`, `{"vim": false, "mine": 1, "keyPopup": {"corner": "top-left"}}`, "{\n  \"theme\": \"nord\",\n  \"shell\": 5\n}\n"} {
		for _, c := range []struct {
			key   string
			value any
		}{{"theme", NamedTheme("dark")}, {"theme", ThemeChoice{Light: "light", Dark: "nord"}}, {"vim", true}, {"keyPopup.corner", "bottom-right"}, {"plugins.notes.askHours", 4}} {
			path := filepath.Join(t.TempDir(), "settings.json")
			if text != "" {
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			was := Read(path)
			got, err := was.With(c.key, c.value)
			if err != nil {
				t.Fatal(err)
			}
			if !Read(path).Same(was) {
				t.Fatalf("%q: the file was changed", text)
			}
			if err := Set(path, c.key, c.value); err != nil {
				t.Fatal(err)
			}
			if !got.Same(Read(path)) {
				t.Errorf("%q with %s: in memory\n%s, on the disk\n%s", text, c.key, got.data, Read(path).data)
			}
			want, wantErr := Reload(path, Settings{})
			s, err := got.Settings(Settings{})
			if err != nil || wantErr != nil || !reflect.DeepEqual(s, want) {
				t.Errorf("%q with %s: %v, %v, or they differ", text, c.key, err, wantErr)
			}
			if a, b := got.LineOf(c.key), LineOf(path, c.key); a != b {
				t.Errorf("%s is on line %d, want %d", c.key, a, b)
			}
		}
	}
}

// Taking a setting out is what Clear does, by any name it goes by and with the
// object it leaves empty.
func TestASettingTakenOutInMemory(t *testing.T) {
	for _, text := range []string{"", `{}`, `{"vim": false, "mine": 1, "keyPopup": {"corner": "top-left"}}`, `{"keyPopup": {"corner": "top-left", "delayMs": 5}, "theme": "nord"}`} {
		for _, key := range []string{"vim", "theme", "keyPopup.corner", "plugins.notes.askHours"} {
			path := filepath.Join(t.TempDir(), "settings.json")
			if text != "" {
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := Read(path).Without(key)
			if err != nil {
				t.Fatal(err)
			}
			if err := Clear(path, key); err != nil {
				t.Fatal(err)
			}
			if !got.Same(Read(path)) {
				t.Errorf("%q without %s: in memory\n%s, on the disk\n%s", text, key, got.data, Read(path).data)
			}
		}
	}
}

// One that won't read stays as it was, and says so as Set does.
func TestABrokenFileInMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := Read(path)
	if g, err := f.With("vim", true); !errors.Is(err, ErrUnreadable) || !g.Same(f) {
		t.Errorf("changed it: %v", err)
	}
	if g, err := f.Without("vim"); !errors.Is(err, ErrUnreadable) || !g.Same(f) {
		t.Errorf("took it out: %v", err)
	}
	if s, err := f.Settings(Settings{Vim: true}); err == nil || !s.Vim {
		t.Errorf("vim %v, %v", s.Vim, err)
	}
}

// A window asks for these while it handles a key, when nothing may be read.
func TestOnlyReadingTheFileLooksForNvim(t *testing.T) {
	was, looked := hasNvim, 0
	t.Cleanup(func() { hasNvim = was; lookForNvim() })
	hasNvim = func() bool { looked++; return false }
	f := Read(write(t, `{"vim": true}`))
	read := looked
	s, err := f.Settings(Settings{})
	edit, _ := Named("edit")
	if err != nil || !reflect.DeepEqual(s.Edit, edit.Default()) || looked != read || read == 0 {
		t.Errorf("%v, %q, looked %d times and then %d", err, s.Edit, read, looked-read)
	}
}
