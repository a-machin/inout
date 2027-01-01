package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// With nothing in the file, what was fixed in code before stays as it was.
func TestTheAddedSettingsDefaults(t *testing.T) {
	s := load(t, `{}`)
	if s.Clock != "24h" || s.WheelLines != 3 || s.Column1Width != 32 || s.Column2Width != 37 || s.ArchiveAfterHours != 24 || !s.LookForUpdates || s.AutoUpdate {
		t.Errorf("%+v", s)
	}
}

func TestAddedSettingsAreChecked(t *testing.T) {
	s := load(t, `{"clock": "12h", "wheelLines": 5, "column1Width": 50, "column2Width": 60, "archiveAfterHours": 0, "lookForUpdates": false, "autoUpdate": true}`)
	if len(s.Problems) != 0 || s.Clock != "12h" || s.WheelLines != 5 || s.Column1Width != 50 || s.Column2Width != 60 || s.ArchiveAfterHours != 0 || s.LookForUpdates || !s.AutoUpdate {
		t.Errorf("%+v", s)
	}
	s = load(t, `{"clock": "am", "wheelLines": 0, "column1Width": 10, "column2Width": 500, "archiveAfterHours": -1}`)
	if len(s.Problems) != 5 || s.Clock != "24h" || s.WheelLines != 1 || s.Column1Width != 27 || s.Column2Width != 80 || s.ArchiveAfterHours != 24 {
		t.Errorf("%+v", s)
	}
}

func TestKeysAfterThePrefixAreRead(t *testing.T) {
	s := load(t, `{"keys": {"forum": "prefix F", "zoom": "ctrl+n prefix Z", "help": "", "board": "prefix", "notes": "prefix nonsense"}}`)
	if s.Keys["forum"] != "prefix F" || s.Keys["zoom"] != "ctrl+n prefix Z" {
		t.Errorf("keys %v", s.Keys)
	}
	if _, ok := s.Keys["board"]; ok || len(s.Problems) != 2 {
		t.Errorf("keys %v, problems %v", s.Keys, s.Problems)
	}
	if !strings.Contains(s.Problems[0].Text, `needs a key after "prefix"`) {
		t.Errorf("it says %q", s.Problems[0].Text)
	}
}

// Live gives what the file says now, and reads it only when it has changed.
func TestLive(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	now := Live(file)
	if got := now(); got.WheelLines != 3 {
		t.Errorf("with no file: %d", got.WheelLines)
	}
	write := func(text string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Unix(1_700_000_000, 0)
	write(`{"wheelLines": 7}`, at)
	if got := now(); got.WheelLines != 7 {
		t.Errorf("after a change: %d", got.WheelLines)
	}
	write(`{"wheelLines": 8}`, at) // the same time and size: nothing to see
	if got := now(); got.WheelLines != 7 {
		t.Errorf("it was read again: %d", got.WheelLines)
	}
	write(`{"wheelLines": 8`, at.Add(time.Second)) // half saved
	if got := now(); got.WheelLines != 7 {
		t.Errorf("a broken file: %d", got.WheelLines)
	}
	write(`{"wheelLines": 9}`, at.Add(2*time.Second))
	if got := now(); got.WheelLines != 9 {
		t.Errorf("after another: %d", got.WheelLines)
	}
}

// One that can't be read is off at a start, and what it was after that.
func TestAMistakeDoesntTurnUpdatesOn(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"lookForUpdates": "off", "archiveAfterHours": "never"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(file)
	if err != nil || s.LookForUpdates || s.ArchiveAfterHours != 0 || len(s.Problems) != 2 {
		t.Errorf("at a start %v, %d, %v, %v", s.LookForUpdates, s.ArchiveAfterHours, s.Problems, err)
	}
	s.LookForUpdates, s.ArchiveAfterHours = true, 48
	if s, err = Reload(file, s); err != nil || !s.LookForUpdates || s.ArchiveAfterHours != 48 {
		t.Errorf("later %v, %d, %v", s.LookForUpdates, s.ArchiveAfterHours, err)
	}
}
