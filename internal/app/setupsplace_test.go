package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/setups"
)

// setupHarness is a window on a computer of its own, with text in
// settings.json, and home its home folder.
func setupHarness(t *testing.T, text string) (h *harness, path, home string) {
	t.Helper()
	h, path = settingsHarness(t, text)
	home = t.TempDir()
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	h.m.computer = setupfile.Computer{ConfigDir: filepath.Dir(path), StateDir: t.TempDir(), Home: home, OS: "linux", Version: "v1",
		Program: func(string) bool { return true }, Plugin: func(string) bool { return true }, Declared: h.m.declared,
		Now: func() time.Time { at = at.Add(time.Second); return at }}
	if err := h.m.reloadSettings(false); err != nil {
		t.Fatal(err)
	}
	h.resize(160, 45)
	return h, path, home
}

// setupRoom is what the room at the right says.
func (h *harness) setupRoom() string {
	h.t.Helper()
	e := h.m.setupUp()
	if e == nil {
		h.t.Fatalf("not in one of the setups' rows:\n%s", h.plain())
	}
	r := h.m.placeLayout().editor(h.m)
	return ansi.Strip(e.View(h.m, r.W, r.H))
}

func putFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

const aSetup = `{"inoutSetup": 1, "from": {"os": "macOS"}, "settings": {"motion": "off", "edit": ["code", "--wait"], "agent": "claude"},
	"roles": {"critic": ["---", "name: critic", "description: Says what is weak.", "---", "Say what is wrong with it."]}}`

func TestSetupsOpenInSettings(t *testing.T) {
	for typed, key := range map[string]string{"save this setup": saveSetupKey, "load a setup": loadSetupKey, "undo the last setup": undoSetupKey} {
		h, _, _ := setupHarness(t, `{}`)
		h.srv.take()
		h.palettePick(typed)
		if e := h.m.setupUp(); e == nil || e.key != key || h.m.settingsPage.group != "Setup" {
			t.Errorf("%s left\n%s", typed, h.plain())
		}
	}
}

func TestSaveThenLoadASetup(t *testing.T) {
	h, path, home := setupHarness(t, `{"motion":"off","theme":"nord"}`)
	h.palettePick("save this setup")
	if room := h.setupRoom(); !strings.Contains(room, "~/"+setups.Name) {
		t.Fatalf("no name to accept:\n%s", room)
	}
	h.press("enter")
	if room := h.setupRoom(); !strings.Contains(room, "Saved this setup to ~/"+setups.Name) || !strings.Contains(room, "On the other computer") {
		t.Fatalf("\n%s", room)
	}
	saved, err := os.ReadFile(filepath.Join(home, setups.Name))
	if err != nil {
		t.Fatal(err)
	}
	// Again asks before it writes over it, and only a setup ever is.
	h.press("esc", "enter")
	h.press("enter")
	if !strings.Contains(h.setupRoom(), "Replace it?") {
		t.Fatalf("\n%s", h.setupRoom())
	}
	h.press("n")
	putFile(t, filepath.Join(home, "notes.txt"), "mine")
	h.m.setupUp().box = NewInput("~/notes.txt", false)
	h.press("enter")
	if got, _ := os.ReadFile(filepath.Join(home, "notes.txt")); string(got) != "mine" || !strings.Contains(h.setupRoom(), "isn't a setup") {
		t.Errorf("wrote %q over a file\n%s", got, h.setupRoom())
	}

	other, otherPath, otherHome := setupHarness(t, `{"vim":true}`)
	putFile(t, filepath.Join(otherHome, "from mac.json"), string(saved))
	other.palettePick("load a setup")
	other.update(tea.PasteMsg{Content: `'` + filepath.Join(otherHome, "from mac.json") + `'`})
	other.press("enter")
	if room := strings.Join(strings.Fields(other.setupRoom()), " "); !strings.Contains(room, "Nothing has yet") || !strings.Contains(room, "→ nord") {
		t.Fatalf("\n%s", room)
	}
	if fileValue(t, otherPath, "theme") != "" {
		t.Fatal("changed before the yes")
	}
	other.press("enter") // one enter too many
	if fileValue(t, otherPath, "theme") != "" {
		t.Fatal("enter loaded it")
	}
	other.press("y")
	if fileValue(t, otherPath, "theme") != `"nord"` || fileValue(t, otherPath, "vim") != "true" || other.m.look.id != "nord" {
		t.Errorf("the window has %s, the file %s", other.m.look.id, fileValue(t, otherPath, "theme"))
	}
	if !strings.Contains(other.setupRoom(), "Loaded") {
		t.Errorf("\n%s", other.setupRoom())
	}
	_ = path
}

// All of it, commands included, has been in view before y does anything.
func TestLoadingShowsEverythingBeforeAYes(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {80, 24}, {80, 20}} {
		h, path, home := setupHarness(t, `{}`)
		h.resize(size[0], size[1])
		putFile(t, filepath.Join(home, "s.json"), aSetup)
		h.palettePick("load a setup")
		typeText(h, "~/s.json")
		h.press("enter")
		e := h.m.setupUp()
		seen := ""
		for range 40 {
			seen += h.setupRoom() + "\n"
			if e.seen {
				break
			}
			if bar := h.plain(); !strings.Contains(bar, "see the rest first") {
				t.Fatalf("%v: nothing says why there's no y yet:\n%s", size, bar)
			}
			h.press("y")
			if fileValue(t, path, "motion") != "" {
				t.Fatalf("%v: loaded with this unread:\n%s", size, seen)
			}
			h.press("down")
		}
		if flat := strings.Join(strings.Fields(seen), " "); !strings.Contains(flat, "code --wait") || !strings.Contains(flat, "Only say yes if you trust") {
			t.Errorf("%v: the program isn't shown:\n%s", size, seen)
		}
		h.press("r")
		for range 20 {
			seen += h.setupRoom()
			h.press("down")
		}
		if !strings.Contains(seen, "Say what is wrong with it") {
			t.Errorf("%v: no role in full:\n%s", size, seen)
		}
		h.press("esc")
		if fileValue(t, path, "motion") != "" || h.m.setupUp() == nil || h.m.setupUp().box.Value() != "~/s.json" {
			t.Errorf("%v: esc isn't back at the file, with nothing changed", size)
		}
	}
}

// Undo shows what it would do, and brings everything back, a value that looks
// like a password included: it keeps whole files.
func TestUndoASetup(t *testing.T) {
	const was = `{"motion":"on","edit":["env","API_KEY=made-up-0123456789abcdef0123","vim"]}`
	h, path, home := setupHarness(t, was)
	h.palettePick("undo the last setup")
	if !strings.Contains(h.setupRoom(), "nothing to undo") {
		t.Fatalf("\n%s", h.setupRoom())
	}
	h.press("esc")
	putFile(t, filepath.Join(home, "s.json"), aSetup)
	h.palettePick("load a setup")
	typeText(h, "~/s.json")
	h.press("enter")
	if !h.m.setupUp().asks() {
		t.Fatalf("it doesn't ask:\n%s", h.setupRoom())
	}
	h.press("end", "y")
	if fileValue(t, path, "motion") != `"off"` {
		t.Fatalf("not loaded:\n%s", h.setupRoom())
	}
	h.palettePick("undo the last setup")
	if room := h.setupRoom(); !strings.Contains(room, "settings.json put back") || !strings.Contains(room, "Animation: off → on") || strings.Contains(room, "made-up") {
		t.Fatalf("\n%s", room)
	}
	if fileValue(t, path, "motion") != `"off"` {
		t.Fatal("undone before the yes")
	}
	h.press("y")
	if got, _ := os.ReadFile(path); string(got) != was {
		t.Errorf("came back as %s", got)
	}
	if h.m.set.Motion != "on" {
		t.Error("the window didn't take it")
	}
}

// What an undo lists of what was here never has a password, one that only its
// setting's name gives away included.
func TestUndoingASetupSaysNoPassword(t *testing.T) {
	const was = `{"motion":"on","edit":["env","NOTES_TOKEN=Madeup-1","vi"],"shell":"PGPASS=Madeup-2 zsh",` +
		`"standingProjects":[{"name":"Garden","prompt":"The password: Madeup-3"}],"plugins":{"tally":{"token":"madeup"}}}`
	h, path, home := setupHarness(t, was)
	h.m.computer.Declared = func() settings.PluginSettings {
		return settings.PluginSettings{"plugins.tally.token": {Type: "string", Runs: true}}
	}
	putFile(t, filepath.Join(home, "s.json"), `{"inoutSetup":1,"settings":{"motion":"off","edit":["vi"],"shell":"zsh",`+
		`"standingProjects":[{"name":"Garden"}],"plugins":{"tally":{"token":"other"}}}}`)
	h.palettePick("load a setup")
	typeText(h, "~/s.json")
	h.press("enter", "end", "y")
	if fileValue(t, path, "motion") != `"off"` {
		t.Fatalf("not loaded:\n%s", h.setupRoom())
	}
	h.palettePick("undo the last setup")
	e := h.m.setupUp()
	said := h.setupRoom()
	for !e.seen {
		h.press("pgdown")
		said += h.setupRoom()
	}
	for _, want := range []string{"Animation: off → on", "Garden", "Plugin tally", setupfile.NotSaid[:9]} {
		if !strings.Contains(said, want) {
			t.Errorf("%q isn't listed, so this tests nothing:\n%s", want, said)
		}
	}
	if strings.Contains(strings.ToLower(said), "madeup") {
		t.Errorf("a password is said:\n%s", said)
	}
}

func TestSetupsThatCantBeRead(t *testing.T) {
	h, _, home := setupHarness(t, `{}`)
	h.palettePick("load a setup")
	h.press("enter")
	if !strings.Contains(h.setupRoom(), "Type where the file is") {
		t.Errorf("\n%s", h.setupRoom())
	}
	putFile(t, filepath.Join(home, "bad.json"), `{"token": Qwerty-made-up-1}`)
	typeText(h, "bad.json") // from the home folder
	h.press("enter")
	if room := h.setupRoom(); !strings.Contains(room, "Nothing was changed") || strings.Contains(room, "Qwerty") {
		t.Errorf("\n%s", room)
	}
}

// By mouse alone, and the row's room as it is before it's gone into.
func TestSetupsByMouse(t *testing.T) {
	h, path, home := setupHarness(t, `{}`)
	putFile(t, filepath.Join(home, "s.json"), aSetup)
	h.press("ctrl+b", ",")
	clickOn(t, h, "Setup", 1)
	clickOn(t, h, "Load a setup", 1)
	clickOn(t, h, "The file. Type", 1)
	h.update(tea.PasteMsg{Content: "~/s.json"})
	clickOn(t, h, "Look at it", 1)
	clickOn(t, h, "Load it", 1)
	if fileValue(t, path, "motion") != `"off"` {
		t.Errorf("not loaded:\n%s", h.plain())
	}
}

// Undoing a setup shows what's in the agent and role files that come back, but
// for one that looks like it has a password in it.
func TestUndoingASetupShowsTheFilesComingBack(t *testing.T) {
	for _, tc := range []struct{ was, want, not string }{
		{"---\nname: critic\ndescription: Mine.\n---\nRun the made-up checks first.", "Run the made-up checks first.", setupfile.NotSaid},
		{"---\nname: critic\ndescription: Mine.\n---\nThe password: Madeup-7", setupfile.NotSaid[:9], "Madeup-7"},
	} {
		h, path, home := setupHarness(t, `{"motion":"on"}`)
		role := filepath.Join(filepath.Dir(path), "roles", "critic.md")
		if err := os.MkdirAll(filepath.Dir(role), 0o700); err != nil {
			t.Fatal(err)
		}
		putFile(t, role, tc.was)
		putFile(t, filepath.Join(home, "s.json"), aSetup)
		h.palettePick("load a setup")
		typeText(h, "~/s.json")
		h.press("enter", "end", "y")
		if now, _ := os.ReadFile(role); string(now) == tc.was {
			t.Fatalf("not loaded:\n%s", h.setupRoom())
		}
		h.palettePick("undo the last setup")
		if said := h.setupRoom(); strings.Contains(said, tc.want) {
			t.Errorf("it's there before r:\n%s", said)
		}
		h.press("end", "r")
		if said := h.setupRoom(); !strings.Contains(said, tc.want) || strings.Contains(said, tc.not) {
			t.Errorf("want %q and not %q:\n%s", tc.want, tc.not, said)
		}
		h.press("y")
		if now, _ := os.ReadFile(role); string(now) != tc.was {
			t.Errorf("it left %q", now)
		}
	}
}
