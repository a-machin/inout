package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tabs.json")
	in := []TabRecord{{
		ID: "a", Name: "n", Renamed: true, Kind: "claude", Cwd: "/x/y", Repo: "/x",
		Argv: []string{"claude", "-c"}, ClaudeSession: "s1", Order: 2,
		Modes: Modes{Kitty: []int{1, 5}, AltScreen: true, Mouse: []int{1002, 1006}},
		Claude: &claude.Session{
			ID: "s1", Transcript: "/t.jsonl", Model: "opus", PID: 4242, State: claude.NeedsYou,
			Since: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC), NeedsYou: "May I?",
			LastPrompt: "fix it", LastAction: "Edit a.go", Context: claude.Context{Used: 38000, Window: 200000},
			Look: "stuck on a login", LookFlagged: true, Prompts: []int{3, 9},
		},
		Emoji: "🐛", Group: "g1", Parent: "p1",
		OpenedBy: &Opener{Tab: "t0", Session: "s0"},
		Found: []Found{{ID: "f1", Path: "/x/y/a.go", Line: 12, Picked: "edit",
			At: time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)}},
		NoteID: "20261203-ab12",
	}, {ID: "b", Kind: "shell", Order: 3, Resume: "s9"},
		{ID: "c", Kind: "shell", Order: 4, PanelOf: "tally/side", OpenedBy: &Opener{Plugin: "tally"}}}
	if err := Save(p, in); err != nil {
		t.Fatal(err)
	}
	out, err := LoadTabs(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("got %+v", out)
	}
}

func TestInBar(t *testing.T) {
	for _, c := range []struct {
		r    TabRecord
		want bool
	}{{TabRecord{}, true}, {TabRecord{FloatOf: "a"}, false}, {TabRecord{PanelOf: "tally/side"}, false}} {
		if got := c.r.InBar(); got != c.want {
			t.Errorf("%+v: InBar %v", c.r, got)
		}
	}
}

func TestSaveLeavesNoTmp(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tabs.json")
	if err := Save(p, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("tmp left behind")
	}
}

// The new contents are flushed to disk before they replace the old file, so
// a power cut straight after a save leaves one whole file or the other.
func TestSaveFlushesBeforeRenaming(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tabs.json")
	if err := Save(p, []TabRecord{{ID: "old"}}); err != nil {
		t.Fatal(err)
	}
	synced := 0
	old := syncFile
	t.Cleanup(func() { syncFile = old })
	syncFile = func(f *os.File) error {
		synced++
		if f.Name() != p+".tmp" {
			t.Errorf("flushed %s, want the temp file", f.Name())
		}
		if recs, _ := LoadTabs(p); len(recs) != 1 || recs[0].ID != "old" {
			t.Errorf("%s already replaced before the flush", p)
		}
		return f.Sync()
	}
	if err := Save(p, []TabRecord{{ID: "new"}}); err != nil {
		t.Fatal(err)
	}
	if synced != 1 {
		t.Fatalf("flushed %d times, want once", synced)
	}
}

func TestLoadTabsMissing(t *testing.T) {
	out, err := LoadTabs(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || len(out) != 0 {
		t.Fatalf("%v %v", out, err)
	}
}

func TestLoadOldTabsKeepsRepo(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tabs.json")
	if err := os.WriteFile(p, []byte(`[{"id":"a","kind":"shell","project":"/x/repo"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := LoadTabs(p)
	if err != nil || len(out) != 1 || out[0].Repo != "/x/repo" {
		t.Fatalf("got %+v, %v", out, err)
	}
	if err := Save(p, out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"project": "/x/repo"`) && !strings.Contains(string(data), `"project":"/x/repo"`) {
		t.Fatalf("saved tabs lost the project key: %s", data)
	}
}

// Modes saved before focus events were kept still load, with them off.
func TestModesWithoutFocusEventsLoad(t *testing.T) {
	var m Modes
	if err := json.Unmarshal([]byte(`{"kitty":[1],"altScreen":true,"mouse":[1006],"bracketedPaste":true}`), &m); err != nil {
		t.Fatal(err)
	}
	if m.FocusEvents || !m.BracketedPaste || !m.AltScreen {
		t.Fatalf("Modes %+v", m)
	}
	b, _ := json.Marshal(Modes{FocusEvents: true})
	if !strings.Contains(string(b), `"focusEvents":true`) {
		t.Fatalf("saved %s", b)
	}
}
