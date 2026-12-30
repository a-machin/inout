package settingslog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
)

func home(t *testing.T) {
	t.Helper()
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
}

func js(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func move(name string, to any) settings.Move { return settings.Move{Name: name, To: js(to)} }

// declared is what the made-up plugin tally says of its settings.
var declared = settings.PluginSettings{"plugins.tally.n": {Type: "number", Max: 9, Default: 6}, "plugins.tally.note": {Type: "text"}}

// makes makes c in the main settings.
func makes(t *testing.T, c Change) Change {
	t.Helper()
	c.Declared = declared
	c, err := Make(paths.Settings(), paths.SettingChanges(), c)
	if err != nil || c.ID == "" {
		t.Fatalf("%+v, %v", c, err)
	}
	return c
}

func set(t *testing.T, name string, to any) Change {
	t.Helper()
	return makes(t, Change{Move: move(name, to)})
}

func undo(id, by, tab string) (Change, error) {
	return Undo(paths.Settings(), paths.SettingChanges(), Change{ID: id, By: by, Tab: tab, Declared: declared})
}

func changes(t *testing.T) []Change {
	t.Helper()
	all, err := Changes(paths.SettingChanges(), 0)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func value(t *testing.T, name string) string {
	t.Helper()
	v, err := settings.RawValue(paths.Settings(), name)
	if err != nil {
		t.Fatal(err)
	}
	return string(v)
}

func TestThreeUndosAreThreeStepsBack(t *testing.T) {
	home(t)
	set(t, "theme", "nord")
	set(t, "vim", true)
	set(t, "theme", "dark")
	for i, want := range []string{`"nord" true`, `"nord" `, ` `} {
		next, ok := ToUndo(changes(t))
		if !ok {
			t.Fatalf("undo %d has nothing to take", i+1)
		}
		if _, err := undo(next.ID, "", ""); err != nil {
			t.Fatal(err)
		}
		if got := value(t, "theme") + " " + value(t, "vim"); got != want {
			t.Errorf("after undo %d: %s, not %s", i+1, got, want)
		}
	}
	if _, ok := ToUndo(changes(t)); ok {
		t.Error("there is still something to undo")
	}
}

func TestAnUndoIsListedAndCanBeUndone(t *testing.T) {
	home(t)
	c := set(t, "theme", "nord")
	u, err := undo(c.ID, "Tidy up", "tab1")
	if err != nil {
		t.Fatal(err)
	}
	got := changes(t)
	if len(got) != 2 || got[0].ID != u.ID || got[0].Undoes != c.ID || got[0].By != "Tidy up" || got[0].Tab != "tab1" || !got[1].Undone {
		t.Fatalf("%+v", got)
	}
	if _, err := undo(c.ID, "", ""); !errors.Is(err, ErrUndone) {
		t.Errorf("undoing it twice: %v", err)
	}
	if _, err := undo(u.ID, "", ""); err != nil || value(t, "theme") != `"nord"` {
		t.Errorf("putting it back: %v, %s", err, value(t, "theme"))
	}
	if next, ok := ToUndo(changes(t)); !ok || next.ID != c.ID {
		t.Errorf("the next to undo is %+v, %v", next, ok)
	}
}

func TestUndoSaysWhoChangedItSince(t *testing.T) {
	home(t)
	c := set(t, "theme", "nord")
	if err := settings.Set(paths.Settings(), "theme", "dark"); err != nil {
		t.Fatal(err)
	}
	var since *Since
	if _, err := undo(c.ID, "", ""); !errors.As(err, &since) || since.Change != nil || since.Name != "theme" {
		t.Errorf("changed in the file: %v", err)
	}
	makes(t, Change{By: "Colours", Move: move("theme", "light")})
	if _, err := undo(c.ID, "", ""); !errors.As(err, &since) || since.Change == nil || since.Change.By != "Colours" {
		t.Errorf("changed by an agent: %v", err)
	}
	if value(t, "theme") != `"light"` {
		t.Error("the setting was changed")
	}
}

// Any text of a plugin's could be a password, whatever it's called.
func TestAPluginsTextIsNeverKept(t *testing.T) {
	home(t)
	for _, c := range []Change{
		{Move: move("plugins.tally.note", "made-up")},
		{Move: move("plugins.tally.note", "made-up again")},
		{Move: move("plugins.tally.undeclared", "made-up")},
		{Move: move("plugins.tally.n", "made-up")},
		{Move: move("vim", false), With: []settings.Move{move("plugins.tally.note", "made-up with it")}},
		{Move: settings.Move{Name: "plugins.tally.note"}}, // cleared, so it's what was there before
	} {
		if made := makes(t, c); !made.Hidden {
			t.Errorf("%s was kept", c.Name)
		}
	}
	if text, _ := os.ReadFile(paths.SettingChanges()); strings.Contains(string(text), "made-up") {
		t.Errorf("the file has it: %s", text)
	}
}

func TestAPluginsNumberIsKept(t *testing.T) {
	home(t)
	c := set(t, "plugins.tally.n", 2)
	if c.Hidden {
		t.Fatal("it isn't kept")
	}
	u, err := UndoSeen(paths.Settings(), paths.SettingChanges(), c)
	if err != nil || u.Hidden || value(t, "plugins.tally.n") != "" {
		t.Errorf("undoing it: %+v, %v", u, err)
	}
}

func TestAKeyIsNeverKept(t *testing.T) {
	home(t)
	set(t, "plugins.tally.apiKey", "made-up-one")
	c := set(t, "plugins.tally.apiKey", "made-up-two")
	if !c.Hidden || value(t, "plugins.tally.apiKey") != `"made-up-two"` {
		t.Fatalf("%+v", c)
	}
	text, _ := os.ReadFile(paths.SettingChanges())
	if strings.Contains(string(text), "made-up") {
		t.Errorf("the file has it: %s", text)
	}
	if st, err := os.Stat(paths.SettingChanges()); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode is %v, %v", st.Mode(), err)
	}
	if _, err := undo(c.ID, "", ""); !errors.Is(err, ErrHidden) {
		t.Errorf("undoing it: %v", err)
	}
	if _, ok := ToUndo(changes(t)); ok {
		t.Error("the undo key would stop at it")
	}
}

func TestAProjectsAgentTakesItsModelWithIt(t *testing.T) {
	home(t)
	file, log := paths.ProjectSettings("garden"), paths.SettingChanges()
	if err := settings.ChangeProject(file, map[string]any{"agent": "claude", "model": "opus"}, nil); err != nil {
		t.Fatal(err)
	}
	if c, err := Make(file, log, Change{Project: "garden", Move: move("agent", "claude")}); err != nil || c.ID != "" {
		t.Errorf("the same agent again: %+v, %v", c, err)
	}
	model := func() string { v, _ := settings.RawValue(file, "model"); return string(v) }
	if model() != `"opus"` {
		t.Error("the same agent again took the model out")
	}
	c, err := Make(file, log, Change{Project: "garden", Move: move("agent", "codex")})
	if err != nil || model() != "" {
		t.Fatalf("%v, and the model is %s", err, model())
	}
	u, err := Undo(file, log, Change{ID: c.ID})
	if err != nil || model() != `"opus"` {
		t.Errorf("%v, and the model is %s", err, model())
	}
	os.RemoveAll(paths.ProjectDir("garden"))
	if _, err := Undo(file, log, Change{ID: u.ID}); err == nil {
		t.Error("undone in a project that has gone")
	}
	if _, err := os.Stat(paths.ProjectDir("garden")); err == nil {
		t.Error("the project's folder was made again")
	}
}

func TestAChangeThatChangesNothingIsntNoted(t *testing.T) {
	home(t)
	set(t, "vim", true)
	c, err := Make(paths.Settings(), paths.SettingChanges(), Change{Move: move("vim", true)})
	if err != nil || c.ID != "" || len(changes(t)) != 1 {
		t.Errorf("%+v, %v", c, err)
	}
}

func TestAFailedSaveIsntNoted(t *testing.T) {
	home(t)
	os.WriteFile(paths.Settings(), []byte("{ half"), 0o644)
	if _, err := Make(paths.Settings(), paths.SettingChanges(), Change{Move: move("vim", true)}); err == nil || errors.Is(err, ErrNotNoted) {
		t.Errorf("the error is %v", err)
	}
	if n := len(changes(t)); n != 0 {
		t.Errorf("%d noted", n)
	}
}

func TestAWholeTableIsOneChange(t *testing.T) {
	home(t)
	makes(t, Change{By: "Helper", Move: move("keys", map[string]string{"new-tab": "ctrl+t"})})
	c := set(t, "keys", map[string]string{"new-tab": "ctrl+n", "tally.show": "ctrl+t"})
	if _, err := undo(c.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := value(t, "keys"); !settings.SameValue(js(map[string]string{"new-tab": "ctrl+t"}), json.RawMessage(got)) {
		t.Errorf("the keys are %s", got)
	}
}

// Every one of these is in the file and in the list, though they come at
// once.
func TestManyWritersLoseNothing(t *testing.T) {
	home(t)
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			c := Change{Move: move(fmt.Sprintf("plugins.tally.n%d", i), i)}
			_, err := Make(paths.Settings(), paths.SettingChanges(), c)
			for errors.Is(err, settings.ErrLocked) { // on a busy computer the last wait too long
				_, err = Make(paths.Settings(), paths.SettingChanges(), c)
			}
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := len(changes(t)); n != 40 {
		t.Errorf("%d noted", n)
	}
	for i := range 40 {
		if got := value(t, fmt.Sprintf("plugins.tally.n%d", i)); got != fmt.Sprint(i) {
			t.Errorf("n%d is %q", i, got)
		}
	}
}

func TestTheOldestAreDropped(t *testing.T) {
	home(t)
	for i := range kept + 5 {
		if _, err := Record(paths.SettingChanges(), Change{Move: move("name", i)}); err != nil {
			t.Fatal(err)
		}
	}
	got := changes(t)
	if len(got) != kept || string(got[0].To) != fmt.Sprint(kept+4) || string(got[kept-1].To) != "5" {
		t.Errorf("%d kept, from %s to %s", len(got), got[0].To, got[len(got)-1].To)
	}
	if st, err := os.Stat(paths.SettingChanges()); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode is %v, %v", st.Mode(), err)
	}
}

func TestALineCutShortIsPassedOver(t *testing.T) {
	home(t)
	set(t, "vim", true)
	f, err := os.OpenFile(paths.SettingChanges(), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"id":"half`)
	f.Close()
	set(t, "theme", "nord")
	if got := changes(t); len(got) != 2 {
		t.Errorf("%+v", got)
	}
}

func garden(t *testing.T, own map[string]any) (file, log string) {
	t.Helper()
	home(t)
	file, log = paths.ProjectSettings("garden"), paths.SettingChanges()
	if err := settings.ChangeProject(file, own, nil); err != nil {
		t.Fatal(err)
	}
	return file, log
}

// A model given with the agent is saved, though the agent is the same.
func TestAModelGivenWithTheSameAgentIsSaved(t *testing.T) {
	file, log := garden(t, map[string]any{"agent": "codex"})
	c, err := Make(file, log, Change{Project: "garden", Move: move("agent", "codex"), With: []settings.Move{move("model", "large")}})
	if v, _ := settings.RawValue(file, "model"); err != nil || c.ID == "" || string(v) != `"large"` {
		t.Errorf("%+v, %v, and the model is %s", c, err, v)
	}
}

// The agent isn't put back under a model chosen since for the other one.
func TestAnAgentIsntPutBackUnderAnothersModel(t *testing.T) {
	file, log := garden(t, map[string]any{"agent": "claude"})
	c, err := Make(file, log, Change{Project: "garden", Move: move("agent", "codex")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Make(file, log, Change{Project: "garden", By: "Helper", Move: move("model", "large")}); err != nil {
		t.Fatal(err)
	}
	var since *Since
	if _, err := Undo(file, log, Change{ID: c.ID}); !errors.As(err, &since) || since.Name != "model" || since.Change == nil || since.Change.By != "Helper" {
		t.Errorf("undoing it gave %v", err)
	}
}

func TestToUndoCanPassOverOneThatWontGoBack(t *testing.T) {
	home(t)
	first := set(t, "vim", true)
	stuck := set(t, "theme", "nord")
	if c, ok := ToUndo(changes(t), stuck.ID); !ok || c.ID != first.ID {
		t.Errorf("it gave %+v, %v", c, ok)
	}
}

func TestAKeyUnderATellingNameIsNeverKept(t *testing.T) {
	home(t)
	for _, name := range []string{"plugins.tally.secrets.github", "plugins.tally.passphrase", "plugins.tally.credentials"} {
		if c := set(t, name, "made-up"); !c.Hidden {
			t.Errorf("%s was kept", name)
		}
	}
	if c := set(t, "plugins", map[string]any{"tally": map[string]any{"privateKey": "made-up"}}); !c.Hidden {
		t.Error("one inside a table was kept")
	}
	if c := set(t, "keys", map[string]any{"new-tab": "ctrl+t"}); c.Hidden {
		t.Error("your own keys aren't kept")
	}
}

func TestNullTakesTheSettingOut(t *testing.T) {
	home(t)
	set(t, "vim", true)
	c := makes(t, Change{Move: settings.Move{Name: "vim", To: json.RawMessage("null")}})
	if value(t, "vim") != "" || c.To != nil {
		t.Errorf("vim is %q, noted as %s", value(t, "vim"), c.To)
	}
	if _, err := undo(c.ID, "", ""); err != nil || value(t, "vim") != "true" {
		t.Errorf("undoing it: %v, vim is %q", err, value(t, "vim"))
	}
}

func TestANameInAnotherCaseIsThatSetting(t *testing.T) {
	home(t)
	makes(t, Change{By: "Helper", Move: move("theme", "nord")})
	if c := set(t, "Theme", "dark"); c.Name != "theme" || string(c.From) != `"nord"` {
		t.Errorf("noted as %+v", c)
	}
}

// keys holds names with dots in them, so one of them can't be given by a
// dotted name.
func TestAnEntryOfATableIsRefused(t *testing.T) {
	home(t)
	if _, err := Make(paths.Settings(), paths.SettingChanges(), Change{Move: move("keys.tally.show", "ctrl+t")}); err == nil {
		t.Error("it was made")
	}
}

func TestSinceNamesTheChangeThatDidIt(t *testing.T) {
	home(t)
	c := set(t, "plugins", map[string]any{"tally": map[string]any{"n": 1}})
	makes(t, Change{By: "Helper", Move: move("plugins.tally.n", 2)})
	var since *Since
	if _, err := undo(c.ID, "", ""); !errors.As(err, &since) || since.Change == nil || since.Change.By != "Helper" {
		t.Errorf("a change inside it: %v", err)
	}
	c = set(t, "vim", true)
	makes(t, Change{By: "Helper", Move: move("vim", false)})
	if err := settings.Set(paths.Settings(), "vim", nil); err != nil { // by hand, after
		t.Fatal(err)
	}
	if _, err := undo(c.ID, "", ""); !errors.As(err, &since) || since.Change != nil {
		t.Errorf("a hand edit after a listed change: %v", err)
	}
}

func TestARecordedChangeIsTheCallersToUndo(t *testing.T) {
	home(t)
	c, err := Record(paths.SettingChanges(), Change{Project: "garden", Move: settings.Move{Name: "name", From: js("Garden"), To: js("Allotment")}})
	if err != nil {
		t.Fatal(err)
	}
	if next, ok := ToUndo(changes(t)); !ok || next.ID != c.ID || !next.Recorded {
		t.Errorf("the next is %+v, %v", next, ok)
	}
	if _, err := undo(c.ID, "", ""); !errors.Is(err, ErrRecorded) {
		t.Errorf("undoing it: %v", err)
	}
}

func TestUndoWritesTextAsItWas(t *testing.T) {
	home(t)
	if err := settings.Set(paths.Settings(), "shell", []string{"sh", "-c", "a <b & c"}); err != nil {
		t.Fatal(err)
	}
	c := set(t, "shell", []string{"zsh"})
	if _, err := undo(c.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := value(t, "shell"); !strings.Contains(got, "a <b & c") {
		t.Errorf("the file has %s", got)
	}
}

func TestAPersonsStepsAreOneChange(t *testing.T) {
	home(t)
	set(t, "vim", true)
	first := set(t, "wheelLines", 4)
	set(t, "wheelLines", 5)
	if c := set(t, "wheelLines", 6); c.ID != first.ID || c.From != nil || string(c.To) != "6" {
		t.Errorf("three steps are %+v", c)
	}
	if n := len(changes(t)); n != 2 {
		t.Fatalf("%d in the list", n)
	}
	u, err := undo(first.ID, "", "")
	if err != nil || value(t, "wheelLines") != "" {
		t.Fatalf("one undo left %q, %v", value(t, "wheelLines"), err)
	}
	if _, err := undo(u.ID, "", ""); err != nil || value(t, "wheelLines") != "6" {
		t.Errorf("undoing that left %q, %v", value(t, "wheelLines"), err)
	}
	if st, err := os.Stat(paths.SettingChanges()); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode is %v, %v", st.Mode(), err)
	}
}

// A step from the default and one back to it are said as two changes, as one
// would go from the default to the default.
func TestAStepFromTheDefaultAndBack(t *testing.T) {
	home(t)
	first, _ := settings.Named("wheelLines")
	usual := first.Default().(int)
	set(t, "wheelLines", usual+1)
	set(t, "wheelLines", usual)
	all := changes(t)
	if len(all) != 2 || string(all[0].From) != string(js(usual+1)) || string(all[0].To) != string(js(usual)) {
		t.Errorf("there and back is %+v", all)
	}
	home(t)
	set(t, "plugins.tally.n", 7)
	set(t, "plugins.tally.n", 6)
	if all := changes(t); len(all) != 2 {
		t.Errorf("a plugin's there and back is %+v", all)
	}
}

func TestStepsThatArentOneChange(t *testing.T) {
	put := func(by, name string, to any) func(*testing.T) {
		return func(t *testing.T) { makes(t, Change{By: by, Tab: by, Move: move(name, to)}) }
	}
	for name, do := range map[string][]func(*testing.T){
		"back where it began":  {put("", "vim", true), put("", "vim", false), put("", "vim", true)},
		"an agent's":           {put("Helper", "wheelLines", 4), put("Helper", "wheelLines", 5), put("", "wheelLines", 6)},
		"changed in the file":  {put("", "wheelLines", 4), func(t *testing.T) { settings.Set(paths.Settings(), "wheelLines", 9) }, put("", "wheelLines", 5), put("Helper", "vim", true)},
		"another came between": {put("", "wheelLines", 4), put("", "vim", true), put("", "wheelLines", 5)},
	} {
		t.Run(name, func(t *testing.T) {
			home(t)
			if name == "back where it began" {
				settings.Set(paths.Settings(), "vim", false)
				do = do[:2]
			}
			for _, one := range do {
				one(t)
			}
			want := 3
			if name == "back where it began" {
				want = 2
			}
			if n := len(changes(t)); n != want {
				t.Errorf("%d in the list, not %d: %+v", n, want, changes(t))
			}
		})
	}
}

func TestALaterChangeIsAnother(t *testing.T) {
	home(t)
	c := set(t, "wheelLines", 4)
	was := string(must(os.ReadFile(paths.SettingChanges())))
	at, _ := c.At.MarshalText()
	before, _ := c.At.Add(-stepsWithin).MarshalText()
	if err := os.WriteFile(paths.SettingChanges(), []byte(strings.Replace(was, string(at), string(before), 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	set(t, "wheelLines", 5)
	if n := len(changes(t)); n != 2 {
		t.Errorf("%d in the list", n)
	}
}

func TestAProjectsAgentInStepsIsOneChange(t *testing.T) {
	home(t)
	file, log := paths.ProjectSettings("garden"), paths.SettingChanges()
	for _, c := range []Change{{By: "Helper", Move: move("agent", "claude")}, {By: "Helper", Move: move("model", "large")}, {Move: move("agent", "codex")}, {Move: move("agent", "other")}} {
		c.Project = "garden"
		if _, err := Make(file, log, c); err != nil {
			t.Fatal(err)
		}
	}
	all := changes(t)
	if len(all) != 3 {
		t.Fatalf("%+v", all)
	}
	if _, err := Undo(file, log, Change{ID: all[0].ID}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"agent": `"claude"`, "model": `"large"`} {
		if got, _ := settings.RawValue(file, name); string(got) != want {
			t.Errorf("%s is %s", name, got)
		}
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func TestAStepNotSeenIsntUndone(t *testing.T) {
	home(t)
	seen := set(t, "wheelLines", 4)
	set(t, "wheelLines", 5)
	if _, err := UndoSeen(paths.Settings(), paths.SettingChanges(), seen); !errors.Is(err, ErrStepped) || value(t, "wheelLines") != "5" {
		t.Fatalf("%v, at %s", err, value(t, "wheelLines"))
	}
	if _, err := UndoSeen(paths.Settings(), paths.SettingChanges(), changes(t)[0]); err != nil || value(t, "wheelLines") != "" {
		t.Errorf("as it is now: %v, at %s", err, value(t, "wheelLines"))
	}
}

func TestASecretIsntJoined(t *testing.T) {
	home(t)
	first := set(t, "shell", "zsh")
	set(t, "shell", "env TOKEN=sk-ant-REDACTED zsh")
	if all := changes(t); len(all) != 2 || !all[0].Hidden || all[1].Hidden || all[1].ID != first.ID {
		t.Errorf("%+v", all)
	}
}

// A setting that holds several things is changed one at a time, however
// quickly: two shortcuts are two changes. A plugin's number is still stepped.
func TestQuickChangesToATableAreSeparate(t *testing.T) {
	for name, want := range map[string]bool{"keys": true, "contextWindows": true, "standingProjects": true, "plugins": true, "plugins.tally": true,
		"plugins.tally.n": false, "wheelLines": false, "theme": false} {
		if got := table(name); got != want {
			t.Errorf("%s is a table: %v", name, got)
		}
	}
	home(t)
	set(t, "keys", map[string]string{"new-tab": "ctrl+n"})
	set(t, "keys", map[string]string{"new-tab": "ctrl+n", "zoom": "ctrl+g"})
	all := changes(t)
	if len(all) != 2 {
		t.Fatalf("%d in the list", len(all))
	}
	if _, err := undo(all[0].ID, "", ""); err != nil || value(t, "keys.new-tab") != `"ctrl+n"` || value(t, "keys.zoom") != "" {
		t.Errorf("one undo left %s, %v", value(t, "keys"), err)
	}

	home(t)
	first := set(t, "plugins.tally.n", 2)
	set(t, "plugins.tally.n", 3)
	if c := set(t, "plugins.tally.n", 4); c.ID != first.ID || len(changes(t)) != 1 {
		t.Errorf("three steps of a plugin's number are %+v", changes(t))
	}
}

// An agent's undo of a plugin's number keeps its values, so it can be undone.
func TestAnAgentsUndoOfAPluginsNumberCanBeUndone(t *testing.T) {
	home(t)
	c := set(t, "plugins.tally.n", 3)
	u, err := undo(c.ID, "Helper", "t1")
	if err != nil || u.Hidden || u.By != "Helper" || u.Tab != "t1" {
		t.Fatalf("%+v, %v", u, err)
	}
	if _, err := undo(u.ID, "Helper", "t1"); err != nil {
		t.Fatal(err)
	}
	if raw, _ := settings.RawValue(paths.Settings(), "plugins.tally.n"); string(raw) != "3" {
		t.Errorf("it's %s", raw)
	}
}

// A change that says it can be undone is made only when it can be: whatever
// the file has by then, each value comes back or nothing is touched.
func TestABackableChangeIsUndoneOrNotMade(t *testing.T) {
	const secret = `["env", "API_KEY=made-up-3f9a1c", "vim"]`
	for text, refused := range map[string]string{
		`{"keys": {"new-tab": "ctrl+n"}, "wheelLines": 5, "plugins": {"tally": {"n": 3}}}`: "",
		`{"wheelLines": 5, "edit": ["vi"], "edit": ["vi"]}`:                                "", // both the same
		`{"wheelLines": 5, "edit": ` + secret + `}`:                                        "edit",
		`{"wheelLines": 5, "EDIT": ` + secret + `}`:                                        "edit",
		`{"wheelLines": 5, "edit": ` + secret + `, "edit": ["vi"]}`:                        "edit",
		`{"wheelLines": 5, "edit": ["nano"], "edit": ["vi"]}`:                              "edit",
		`{"wheelLines": 5, "plugins": {"tally": {"note": "Qwerty"}}}`:                      "plugins.tally.note",
		`{"wheelLines": 5, "plugins": {"tally": {"n": 500}}}`:                              "plugins.tally.n",
		`{"wheelLines": 5, "plugins": {"gone": {"n": 5}}}`:                                 "plugins.gone.n",
	} {
		home(t)
		os.WriteFile(paths.Settings(), []byte(text), 0o600)
		c := Change{Move: settings.Move{Name: "wheelLines"}, Declared: declared, Backable: true}
		for _, name := range []string{"keys", "edit", "plugins.tally.n", "plugins.tally.note", "plugins.gone.n"} {
			c.With = append(c.With, settings.Move{Name: name})
		}
		made, err := Make(paths.Settings(), paths.SettingChanges(), c)
		if refused != "" {
			var no *settings.NoWayBack
			if now, _ := os.ReadFile(paths.Settings()); !errors.As(err, &no) || no.Name != refused || string(now) != text || len(changes(t)) != 0 {
				t.Errorf("%s: %v, noted %d, and the file is %s", text, err, len(changes(t)), now)
			}
			continue
		}
		if err != nil || made.Hidden || value(t, "wheelLines") != "" {
			t.Fatalf("%s: %+v, %v", text, made, err)
		}
		if _, err := undo(made.ID, "", ""); err != nil {
			t.Fatal(err)
		}
		if now, _ := os.ReadFile(paths.Settings()); !settings.SameValue(now, []byte(text)) {
			t.Errorf("%s came back as %s", text, now)
		}
	}
}

// One that can't be put in the list has no undo either.
func TestABackableChangeThatCantBeNotedGoesBack(t *testing.T) {
	home(t)
	os.WriteFile(paths.Settings(), []byte(`{"wheelLines": 5}`), 0o600)
	os.MkdirAll(paths.SettingChanges(), 0o700) // so it can't be written
	_, err := Make(paths.Settings(), paths.SettingChanges(), Change{Move: settings.Move{Name: "wheelLines"}, Backable: true})
	if err == nil || errors.Is(err, ErrNotNoted) || value(t, "wheelLines") != "5" {
		t.Errorf("%v, and it's %s", err, value(t, "wheelLines"))
	}
}

// Joined to the step before it, undo would pass over the value it took.
func TestABackableChangeIsNoStep(t *testing.T) {
	home(t)
	set(t, "wheelLines", 5)
	set(t, "wheelLines", 6)
	c := makes(t, Change{Move: settings.Move{Name: "wheelLines"}, Backable: true})
	if _, err := undo(c.ID, "", ""); err != nil || value(t, "wheelLines") != "6" {
		t.Errorf("%v, and it's %s", err, value(t, "wheelLines"))
	}
}

// A shortcut or a model's size is never a password, whatever it's for, so
// changing one can be undone. What could be one still isn't kept.
func TestShortcutsAndSizesAreKept(t *testing.T) {
	for _, c := range []struct {
		name, value string
		kept        bool
	}{
		{"keys", `{"vault.copy-credential": "prefix P", "zoom": "ctrl+g"}`, true},
		{"keys", `{"vault.copy-credential": "none prefix none"}`, true},
		{"keys", `{"zoom": "ctlr+g", "vault.copy-credential": "prefix P"}`, true}, // a slip of the finger
		{"keys", `{"help": "bar 5", "zoom": "ctrl+a ctrl+b"}`, true},
		{"keys", `{"zoom": "hunter2"}`, false},
		{"keys", `{"zoom": "escpe"}`, false},
		{"keys", `{"zoom": "P+ssw0rd"}`, false},
		{"keys", `{"zoom": 5}`, false},
		{"keys", `"hunter2"`, false},
		{"contextWindows", `{"opus": "hunter2"}`, false},
		{"keys", `{"zoom": "sk-ant-REDACTED"}`, false},
		{"keys", `{"zoom": "sk-ant-REDACTED", "zoom": "ctrl+g"}`, false},
		{"keys", `{"sk-ant-REDACTED": "ctrl+g"}`, false},
		{"keys", `{"vault.credential": "Qwerty"}`, false},
		{"keys", `"sk-ant-REDACTED"`, false},
		{"contextWindows", `{"my-credential-model": 200000}`, true},
		{"contextWindows", `{"my-credential-model": "made-up"}`, false},
		{"contextWindows", `{"sk-ant-REDACTED": 200000}`, false},
		{"contextWindows", `{"opus": "sk-ant-REDACTED", "opus": 5}`, false},
	} {
		for _, m := range []settings.Move{{Name: c.name, To: json.RawMessage(c.value)}, {Name: c.name, From: json.RawMessage(c.value)}} {
			if got := Keeps(m, nil); got != c.kept {
				t.Errorf("%s %s is kept: %v", c.name, c.value, got)
			}
		}
	}

	home(t)
	set(t, "keys", map[string]string{"vault.copy-credential": "prefix P"})
	c := set(t, "keys", map[string]string{"vault.copy-credential": "prefix P", "new-tab": "ctrl+shift+n", "next-tab": "ctrl+t"})
	if _, err := undo(c.ID, "", ""); err != nil || value(t, "keys.new-tab") != "" || value(t, "keys.next-tab") != "" {
		t.Errorf("a swap undone left %s, %v", value(t, "keys"), err)
	}
	set(t, "contextWindows", map[string]int{"my-credential-model": 200000})
	c = set(t, "contextWindows", map[string]int{"my-credential-model": 1000000})
	if _, err := undo(c.ID, "", ""); err != nil || !strings.Contains(value(t, "contextWindows"), "200000") {
		t.Errorf("a size undone left %s, %v", value(t, "contextWindows"), err)
	}
}

// stopped is InOut being stopped once c is in the list, before (made false) or
// just after the settings file has it.
func stopped(t *testing.T, c Change, made bool) {
	t.Helper()
	ms := c.moves()
	hadIt, err := os.ReadFile(paths.Settings())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	err = locked(paths.SettingChanges(), func() error {
		_, err := settings.Put(paths.Settings(), ms, func(moves []settings.Move) error {
			c.setMoves(moves)
			_, err := notedFirst(paths.Settings(), paths.SettingChanges(), c)
			return err
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if made {
		return
	}
	if hadIt == nil {
		err = os.Remove(paths.Settings())
	} else {
		err = os.WriteFile(paths.Settings(), hadIt, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func list(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(paths.SettingChanges())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func TestAChangeThatNeverHappenedIsTakenOut(t *testing.T) {
	for what, before := range map[string]func(){
		"the first ever":     func() {},
		"after another":      func() { set(t, "theme", "nord") },
		"a step of the last": func() { set(t, "vim", false) },
		"after a hidden one": func() { set(t, "plugins.tally.password", "made-up-secret") },
	} {
		home(t)
		before()
		was, file := list(t), value(t, "vim")
		stopped(t, Change{Move: move("vim", true)}, false)
		if list(t) == was {
			t.Fatalf("%s: it wasn't in the list first", what)
		}
		if err := Settle(paths.SettingChanges()); err != nil {
			t.Fatal(err)
		}
		if got := list(t); got != was || value(t, "vim") != file {
			t.Errorf("%s: the list is\n%swant\n%s", what, got, was)
		}
		if _, err := os.Stat(makingFile(paths.SettingChanges())); !os.IsNotExist(err) {
			t.Errorf("%s: what was being made is still there: %v", what, err)
		}
	}
}

func TestAChangeThatHappenedKeepsItsUndo(t *testing.T) {
	home(t)
	set(t, "theme", "nord")
	stopped(t, Change{Move: move("vim", true)}, true)
	if err := Settle(paths.SettingChanges()); err != nil {
		t.Fatal(err)
	}
	all := changes(t)
	if len(all) != 2 || all[0].Name != "vim" {
		t.Fatalf("the list has %+v", all)
	}
	if _, err := undo(all[0].ID, "", ""); err != nil || value(t, "vim") != "" || value(t, "theme") != `"nord"` {
		t.Errorf("%v, and vim is %q", err, value(t, "vim"))
	}
}

// With no start in between, the next change or undo puts the list right.
func TestTheNextChangeTakesOutOneThatNeverHappened(t *testing.T) {
	home(t)
	first := set(t, "theme", "nord")
	stopped(t, Change{Move: move("vim", true)}, false)
	set(t, "wheelLines", 5)
	if all := changes(t); len(all) != 2 || all[0].Name != "wheelLines" || all[1].ID != first.ID {
		t.Errorf("the list has %+v", all)
	}
	stopped(t, Change{Move: move("theme", "dark"), Undoes: first.ID}, false)
	if _, err := undo(first.ID, "", ""); err != nil || value(t, "theme") != "" {
		t.Errorf("an undo that never happened stops the next: %v", err)
	}
}

// What's kept meanwhile has none of the settings file in it, as that can have a
// password.
func TestWhatIsBeingMadeHasNoValues(t *testing.T) {
	home(t)
	set(t, "plugins.tally.password", "made-up-secret")
	stopped(t, Change{Move: move("plugins.tally.password", "made-up-other")}, true)
	data, err := os.ReadFile(makingFile(paths.SettingChanges()))
	if err != nil {
		t.Fatal(err)
	}
	var m making
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if text := string(data) + string(m.Was) + list(t); strings.Contains(text, "made-up") {
		t.Errorf("it has %s", text)
	}
}

// A settings file that can't be written leaves the list as it was.
func TestAFailedWriteLeavesTheListAlone(t *testing.T) {
	home(t)
	set(t, "vim", false)
	was := list(t)
	dir := filepath.Dir(paths.Settings())
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if _, err := Make(paths.Settings(), paths.SettingChanges(), Change{Move: move("vim", true)}); err == nil || errors.Is(err, ErrNotNoted) {
		t.Errorf("the error is %v", err)
	}
	if _, err := undo(changes(t)[0].ID, "", ""); err == nil {
		t.Error("the undo has no error")
	}
	if got := list(t); got != was {
		t.Errorf("the list is\n%swant\n%s", got, was)
	}
}

// Whatever else was noted before anybody looked stays, as an older InOut, which
// doesn't look, may have done.
func TestOnlyTheChangeThatNeverHappenedIsTakenOut(t *testing.T) {
	for _, step := range []bool{false, true} {
		home(t)
		set(t, "theme", "nord")
		if step {
			set(t, "vim", false)
		}
		was := list(t)
		stopped(t, Change{Move: move("vim", true)}, false)
		const later = `{"id":"later","at":"2026-12-31T09:00:00Z","name":"name","to":"Kiln"}` + "\n"
		if err := os.WriteFile(paths.SettingChanges(), []byte(list(t)+later), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Settle(paths.SettingChanges()); err != nil {
			t.Fatal(err)
		}
		if got := list(t); got != was+later {
			t.Errorf("the list is\n%swant\n%s", got, was+later)
		}
	}
}

// It goes by the setting and not the whole file, which may have been changed
// by hand meanwhile.
func TestAnUndoThatNeverHappenedIsTakenOutAfterAnotherEdit(t *testing.T) {
	home(t)
	first := set(t, "theme", "nord")
	stopped(t, Change{Move: settings.Move{Name: "theme"}, Undoes: first.ID}, false)
	if err := os.WriteFile(paths.Settings(), []byte(`{ "theme":  "nord", "wheelLines": 5 }`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := undo(first.ID, "", ""); err != nil || value(t, "theme") != "" || value(t, "wheelLines") != "5" {
		t.Errorf("%v, and the theme is %q", err, value(t, "theme"))
	}
}

// The list is full, so noting one drops the oldest: that's back too.
func TestAFullListLosesNothingToAChangeThatNeverHappened(t *testing.T) {
	home(t)
	for i := range kept {
		makes(t, Change{By: "Helper", Move: move("wheelLines", 1+i%2)})
	}
	was := list(t)
	stopped(t, Change{Move: move("vim", true)}, false)
	if err := Settle(paths.SettingChanges()); err != nil {
		t.Fatal(err)
	}
	if got := list(t); got != was {
		t.Errorf("the list has %d lines, want the %d there were, the oldest first", strings.Count(got, "\n"), strings.Count(was, "\n"))
	}
}
