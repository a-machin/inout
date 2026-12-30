package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// realWindow is a window as the real program runs it, with its files written
// and read beside Update. Its commands are only run when the test says.
type realWindow struct {
	*harness
	p    *Paced
	path string // settings.json
	cmds []tea.Cmd
}

var ownThemes = map[string]string{"mine": `{"name": "Mine", "extends": "nord"}`, "deep": `{"name": "Deep", "extends": "mine"}`,
	"sunny": `{"name": "Sunny", "extends": "solarized-light"}`}

func realHarness(t *testing.T, text string) *realWindow {
	t.Helper()
	h, path := settingsHarness(t, text)
	for id, text := range ownThemes {
		writeTheme(t, path, id, text)
	}
	h.m.filesTaken = false
	h.m.later(fileWork{})
	h.m.startWork()
	w := &realWindow{harness: h, p: NewPaced(h.m), path: path}
	h.srv.take()
	return w
}

func (w *realWindow) send(msg tea.Msg) {
	_, cmd := w.p.Update(msg)
	w.cmds = append(w.cmds, cmd)
}

func (w *realWindow) keys(names ...string) {
	for _, k := range names {
		w.m.entered, w.m.pressed = lastEnter{}, lastPress{} // with time to read in between, as harness.press
		w.send(key(k))
	}
}

// does is an action, as its key or the palette does it, and the end of the
// Update it's in.
func (w *realWindow) does(a keys.Action) {
	w.cmds = append(w.cmds, w.m.do(a))
	w.send(themeSettledMsg{-1})
}

// answer runs the commands so far and gives the window the next answer to its
// file work.
func (w *realWindow) answer() {
	w.t.Helper()
	msg := w.held()
	w.send(msg)
}

// held is the next answer, not given to the window yet.
func (w *realWindow) held() tea.Msg {
	w.t.Helper()
	got := make(chan tea.Msg, 16)
	var run func(cmd tea.Cmd)
	run = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		go func() {
			switch msg := cmd().(type) {
			case tea.BatchMsg:
				for _, c := range msg {
					run(c)
				}
			case fileWorkMsg:
				got <- msg
			}
		}()
	}
	for _, c := range w.cmds {
		run(c)
	}
	w.cmds = nil
	select {
	case msg := <-got:
		return msg
	case <-time.After(10 * time.Second):
		w.t.Fatal("no file work was on its way")
		return nil
	}
}

// settle gives the window every answer there is.
func (w *realWindow) settle() {
	w.t.Helper()
	for w.m.worker.out {
		w.answer()
	}
}

func (w *realWindow) toldServer() bool {
	return slices.ContainsFunc(w.srv.take(), func(m protocol.Message) bool { return m.Type == protocol.TypeSettingsChanged })
}

// away takes the folder settings.json is in away, and back puts it there again.
func (w *realWindow) away() (back func()) {
	w.t.Helper()
	dir := filepath.Dir(w.path)
	if err := os.Rename(dir, dir+"-away"); err != nil {
		w.t.Fatal(err)
	}
	return func() {
		w.t.Helper()
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			w.t.Errorf("something was written on a key: %v", err)
			os.RemoveAll(dir)
		}
		if err := os.Rename(dir+"-away", dir); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w *realWindow) selectTheme(id string) { w.toTheme(id) }

// No key waits for a file: with the folder gone, each does what it does with
// the folder there, and nothing is written until the window has drawn.
func TestNoKeyTouchesAFile(t *testing.T) {
	const nord, pair = `{"theme": "nord"}`, `{"theme": {"light": "sunny", "dark": "mine"}}`
	list := func(id string, then ...string) func(*realWindow) {
		return func(w *realWindow) {
			w.does(keys.Themes)
			w.selectTheme(id)
			w.keys(then...)
		}
	}
	for name, c := range map[string]struct {
		text string
		do   func(*realWindow)
		file string // the theme in settings.json once it's written, "" for the same
	}{
		"toggle motion":        {nord, func(w *realWindow) { w.does(keys.ToggleMotion) }, ""},
		"toggle layout":        {nord, func(w *realWindow) { w.does(keys.ChangeLayout) }, ""},
		"toggle from one":      {nord, func(w *realWindow) { w.does(keys.ToggleTheme) }, `"light"`},
		"toggle a pair":        {pair, func(w *realWindow) { w.does(keys.ToggleTheme) }, ""},
		"reload":               {nord, func(w *realWindow) { w.does(keys.ReloadSettings) }, ""},
		"open settings":        {nord, func(w *realWindow) { w.does(keys.Settings) }, ""},
		"settings from themes": {nord, func(w *realWindow) { w.does(keys.Settings); w.does(keys.Themes); w.keys("down", "esc") }, ""},
		"a row's next choice": {nord, func(w *realWindow) {
			w.does(keys.Settings)
			goToRow(w.t, w.harness, "Projects column")
			w.keys("right")
		}, ""},
		"look through themes":  {nord, list("deep", "down", "up", "up", "esc"), ""},
		"enter":                {nord, list("deep", "enter"), `"deep"`},
		"a":                    {nord, list("sunny", "a"), `{"light":"sunny","dark":"nord"}`},
		"change a colour":      {nord, list("deep", "c", "down", "right", "right", "down", "right"), ""},
		"save a colour":        {nord, list("deep", "c", "down", "right", "s"), `"deep"`},
		"save a copy":          {nord, list("dracula", "c", "down", "down", "right", "s", "enter"), `"my-dracula"`},
		"rename":               {nord, list("mine", "r", "!", "enter"), ""},
		"copy":                 {nord, list("deep", "y"), ""},
		"delete":               {`{"theme": "deep"}`, list("deep", "x", "y"), `"nord"`},
		"delete one in use by": {nord, list("mine", "x", "y"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			there, gone := realHarness(t, c.text), realHarness(t, c.text)
			there.m.View()
			gone.m.View()
			back := gone.away()
			c.do(there)
			c.do(gone)
			if a, b := there.m.View().Content, gone.m.View().Content; a != b {
				t.Errorf("with no folder there it draws\n%s\nwant\n%s", b, a)
			}
			if gone.toldServer() {
				t.Error("the server was told of what isn't written")
			}
			back()
			gone.settle()
			want := c.file
			if want == "" {
				want = fileValue(t, there.path, "theme")
			}
			if got := strings.ReplaceAll(strings.ReplaceAll(fileValue(t, gone.path, "theme"), "\n", ""), " ", ""); got != strings.ReplaceAll(want, " ", "") {
				t.Errorf("the file has the theme %s, want %s", got, want)
			}
		})
	}
}

// A pasted theme is read and named without the folder, and saved after.
func TestPastingTouchesNoFileUntilSaved(t *testing.T) {
	w := realHarness(t, `{"theme": "nord"}`)
	w.does(keys.Themes)
	w.settle()
	back := w.away()
	w.send(tea.PasteMsg{Content: `{"name": "Mine", "extends": "dracula"}`})
	if w.m.themes.name == nil || !strings.Contains(w.themeBox(), "Mine 2") {
		t.Fatalf("it isn't named for what's there:\n%s", w.themeBox())
	}
	w.keys("enter", "down", "enter") // the last two are for the list it goes back to
	if w.m.themes == nil || w.m.themes.name == nil {
		t.Fatal("a key was used before the answer")
	}
	back()
	w.settle()
	if got, err := theme.Load(filepath.Dir(w.path), "mine-2"); err != nil || got.Name != "Mine 2" {
		t.Errorf("saved %q, %v", got.Name, err)
	}
	if w.m.look.id == "mine-2" || w.m.look.id == "nord" {
		t.Errorf("the keys pressed meanwhile were lost: the window has %s", w.m.look.id)
	}
}

// Two changes, and the first one's answer comes after the second is made: it
// has the old value of the second, which isn't put back.
func TestALateAnswerPutsNoOldValueBack(t *testing.T) {
	w := realHarness(t, `{"theme": "nord", "layout": "full"}`)
	w.does(keys.ToggleTheme)
	first := w.held()
	w.does(keys.ChangeLayout)
	w.send(first)
	if w.m.set.Layout != "compact" || w.m.look.id != "light" {
		t.Errorf("layout %s, theme %s", w.m.set.Layout, w.m.look.id)
	}
	w.settle()
	if s, _ := settings.Load(w.path); s.Layout != "compact" || s.Theme.Name != "light" || w.m.set.Layout != "compact" {
		t.Errorf("the file has layout %s, theme %s", s.Layout, s.Theme.Name)
	}
	if !w.toldServer() {
		t.Error("the server wasn't told")
	}
}

// Held down, a key makes one change each time and the last is what's kept.
func TestTogglesInAHurry(t *testing.T) {
	w := realHarness(t, `{"theme": "nord"}`)
	for range 7 {
		w.does(keys.ToggleTheme)
		w.does(keys.ChangeLayout)
	}
	set := w.m.set
	w.settle()
	if s, _ := settings.Load(w.path); w.m.look.id != "light" || s.Theme.Name != "light" || s.Layout != set.Layout || !reflect.DeepEqual(w.m.set, set) {
		t.Errorf("showing %s, the file has %s and %s", w.m.look.id, s.Theme.Name, s.Layout)
	}
}

// A change that can't be written is said, and what the file has comes back.
func TestAFailedSaveGoesBack(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write anywhere")
	}
	w := realHarness(t, `{"theme": "nord"}`)
	lock := func(mode os.FileMode) {
		t.Helper()
		if err := os.Chmod(filepath.Dir(w.path), mode); err != nil {
			t.Fatal(err)
		}
	}
	lock(0o500)
	defer lock(0o700)
	w.does(keys.Themes)
	w.settle()
	w.selectTheme("dracula")
	w.keys("enter")
	if w.m.look.id != "dracula" {
		t.Fatal("it isn't the window's at once")
	}
	w.settle()
	said := w.m.settingsPage.said // beside the theme
	w.m.CloseFloat()              // the list tries on the one it's on
	w.send(themeSettledMsg{-1})   // the end of the Update that's in
	if w.m.look.id != "nord" || w.m.theme != loaded(t, "nord") || w.m.set.Theme.Name != "nord" || !strings.HasPrefix(said, "Couldn't save settings.json: ") {
		t.Errorf("showing %s, saying %q", w.m.look.id, said)
	}
	if w.toldServer() {
		t.Error("the server was told of a change that isn't there")
	}
}

// A slip made by hand after the file was read is never written over: the
// change is refused, the line is said, and the old value comes back.
func TestASlipByHandIsNeverWrittenOver(t *testing.T) {
	w := realHarness(t, `{"theme": "nord", "layout": "full"}`)
	const slip = "{\n  \"theme\": \"nord\",\n  \"layout\": full\n}\n"
	writeSettings(t, w.path, slip)
	w.does(keys.ChangeLayout)
	if w.m.set.Layout != "compact" {
		t.Fatal("it isn't the window's at once")
	}
	w.settle()
	if got, _ := os.ReadFile(w.path); string(got) != slip {
		t.Errorf("the file was changed to\n%s", got)
	}
	if w.m.set.Layout != "full" || !strings.HasPrefix(w.m.notice, unreadableSettings) || !strings.Contains(w.m.notice, "line 3") {
		t.Errorf("layout %s, saying %q", w.m.set.Layout, w.m.notice)
	}
	if w.toldServer() {
		t.Error("the server was told")
	}
	w.m.notice = ""
	w.does(keys.ChangeLayout) // the window knows it's broken now
	w.settle()
	if got, _ := os.ReadFile(w.path); w.m.set.Layout != "full" || !strings.Contains(w.m.notice, "line 3") || string(got) != slip {
		t.Errorf("layout %s with a file that's known to be broken, saying %q", w.m.set.Layout, w.m.notice)
	}
	// Put right, and nobody has said so yet: the change goes in.
	writeSettings(t, w.path, `{"theme": "nord", "layout": "full"}`)
	w.does(keys.ChangeLayout)
	w.settle()
	if s, _ := settings.Load(w.path); s.Layout != "compact" || w.m.set.Layout != "compact" || w.m.notice != "" {
		t.Errorf("put right, the file has %s and the window %s, saying %q", s.Layout, w.m.set.Layout, w.m.notice)
	}
}

// What's written by hand between the key and the save stays, and shows.
func TestAHandEditMeanwhileStays(t *testing.T) {
	w := realHarness(t, `{"theme": "nord", "layout": "full"}`)
	w.does(keys.ChangeLayout)
	writeSettings(t, w.path, `{"theme": "dracula", "layout": "full", "mine": 1}`)
	w.settle()
	if s, _ := settings.Load(w.path); s.Theme.Name != "dracula" || s.Layout != "compact" || fileValue(t, w.path, "mine") != "1" {
		t.Errorf("the file has %s and %s", s.Theme.Name, s.Layout)
	}
	if w.m.look.id != "dracula" || w.m.set.Layout != "compact" {
		t.Errorf("the window has %s and %s", w.m.look.id, w.m.set.Layout)
	}
}

// Leaving with changes waiting writes them all, whether or not the first is
// on its way.
func TestLeavingFinishesWhatsWaiting(t *testing.T) {
	for _, started := range []bool{false, true} {
		w := realHarness(t, `{"theme": "nord", "layout": "full"}`)
		w.does(keys.ToggleTheme)
		if started {
			w.held()
		}
		w.does(keys.ChangeLayout)
		w.m.Left()
		if s, _ := settings.Load(w.path); s.Theme.Name != "light" || s.Layout != "compact" {
			t.Errorf("started %v: the file has %s and %s", started, s.Theme.Name, s.Layout)
		}
	}
}

// Another InOut that won't let go of the settings holds leaving up for one
// wait, not one for each save, and what was lost is said.
func TestLeavingGivesUpOnALock(t *testing.T) {
	w := realHarness(t, `{}`)
	tries := 0
	for range 3 {
		w.m.later(fileWork{do: func() error { tries++; return settings.ErrLocked }})
	}
	var said strings.Builder
	w.m.finishWork(&said)
	if tries != 1 || !strings.Contains(said.String(), "wasn't saved: another InOut") {
		t.Errorf("%d tries, and it said %q", tries, said.String())
	}
	said.Reset()
	w.m.later(fileWork{do: func() error { return nil }})
	w.m.finishWork(&said)
	if said.Len() > 0 {
		t.Errorf("a save that went well said %q", said.String())
	}
}

// Files that are the same after a save cost nothing: no theme is taken or
// worked out, and nothing kept drawn is dropped.
func TestTheSameFilesCostNothing(t *testing.T) {
	w := realHarness(t, `{"theme": "nord"}`)
	w.does(keys.ChangeLayout)
	msg := w.held().(fileWorkMsg)
	if !msg.read || !msg.files.same(w.m.files) {
		t.Fatal("what was written isn't what the window made of it")
	}
	w.m.View()
	marked := w.m.set
	marked.Theme = settings.NamedTheme("dracula") // which taking the files would put right
	w.m.set = marked
	w.m.takeFiles(msg.files)
	if w.m.set.Theme.Name != "dracula" {
		t.Error("the settings were taken again")
	}
	if n := testing.AllocsPerRun(20, func() { w.m.takeFiles(msg.files) }); n > 0 {
		t.Errorf("taking the same files allocates %v times", n)
	}
}

// "y to delete it" never outlives what it was asked about, whenever the
// answers come.
func TestTheDeleteQuestionGoesWithALateAnswer(t *testing.T) {
	w := realHarness(t, `{"theme": "nord"}`)
	w.does(keys.Themes)
	writeTheme(t, w.path, "alpha", `{"name": "Alpha", "extends": "nord"}`)
	w.selectTheme("deep")
	w.keys("x")
	if !w.m.themes.deleting {
		t.Fatal("it didn't ask")
	}
	w.settle() // the list has Alpha now
	if w.m.themes.deleting || w.m.themes.all[w.m.themes.sel].ID != "deep" {
		t.Error("the question was kept over a new list")
	}
	w.keys("y")
	w.settle()
	if got := filesIn(t, w.path); len(got) != 5 {
		t.Errorf("a y with no question deleted something: %d files", len(got))
	}
	// A theme made from it since the question is found before it goes.
	w.selectTheme("deep")
	w.keys("x")
	writeTheme(t, w.path, "late", `{"name": "Late", "extends": "deep"}`)
	w.keys("y")
	w.settle()
	if !strings.Contains(w.m.themes.said, "Late is made from it") {
		t.Errorf("said %q", w.m.themes.said)
	}
	if _, err := theme.Load(filepath.Dir(w.path), "late"); err != nil {
		t.Error(err)
	}
}

// A theme that can't be saved keeps its colours, and the keys pressed as if it
// had been are dropped.
func TestAThemeThatCantBeSavedIsKept(t *testing.T) {
	w := realHarness(t, `{"theme": "nord"}`)
	w.does(keys.Themes)
	w.settle()
	w.selectTheme("mine")
	w.keys("c", "down", "right")
	writeTheme(t, w.path, "mine", `{`)
	w.keys("s", "esc", "esc")
	w.settle()
	if p := w.m.themes; p == nil || p.edit == nil || !p.unsaved() || !strings.Contains(p.said, "Couldn't save it: mine.json line 1") {
		t.Errorf("the colours went")
	}
}

// A change that was saved stays when the next one meets a slip.
func TestASlipAfterASavedChange(t *testing.T) {
	w := realHarness(t, `{"theme": "nord", "layout": "full"}`)
	w.does(keys.ToggleTheme)
	first := w.held()
	w.does(keys.ChangeLayout)
	w.send(first)
	writeSettings(t, w.path, `{"theme": "light",`)
	w.settle()
	if w.m.look.id != "light" || w.m.set.Layout != "full" {
		t.Errorf("theme %s, layout %s: want the one that was saved and not the other", w.m.look.id, w.m.set.Layout)
	}
}

// A toggle just after a pair is made is sent after the pair is, or the server
// would answer it for the one theme it still has.
func TestAToggleWaitsForItsPair(t *testing.T) {
	w := realHarness(t, `{"theme": "nord"}`)
	w.does(keys.Themes)
	w.selectTheme("sunny")
	w.keys("a", "esc")
	w.does(keys.ToggleTheme)
	if w.m.look.id != "sunny" {
		t.Fatalf("toggled to %s", w.m.look.id)
	}
	w.settle()
	var sent []string
	for _, msg := range w.srv.take() {
		if msg.Type == protocol.TypeSettingsChanged || msg.Type == protocol.TypeThemeSide {
			sent = append(sent, msg.Type)
		}
	}
	if !slices.Equal(sent, []string{protocol.TypeSettingsChanged, protocol.TypeThemeSide}) {
		t.Errorf("sent %v", sent)
	}
}

// The list doesn't go on saying a pair was made when it couldn't be saved.
func TestAPairThatCantBeSavedIsntSaidToBe(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write anywhere")
	}
	w := realHarness(t, `{"theme": "nord"}`)
	w.does(keys.Themes)
	w.settle()
	w.selectTheme("sunny")
	if err := os.Chmod(filepath.Dir(w.path), 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Dir(w.path), 0o700)
	w.keys("a")
	w.settle()
	if w.m.themes.said != "" || w.m.set.Theme.Pair() || !strings.Contains(w.m.settingsPage.said, "Couldn't save") {
		t.Errorf("the list says %q, the page %q, the strip %q", w.m.themes.said, w.m.settingsPage.said, w.m.notice)
	}
}

// A paste while a theme is being saved comes after it, as a key does.
func TestAPasteWaitsForASave(t *testing.T) {
	w := realHarness(t, `{"theme": "nord"}`)
	w.does(keys.Themes)
	w.settle()
	w.selectTheme("mine")
	w.keys("r", "!", "enter")
	w.send(tea.PasteMsg{Content: `{"name": "Sent", "extends": "dracula"}`})
	w.settle()
	if n := w.m.themes.name; n == nil || n.input.Value() != "Sent" {
		t.Errorf("the paste was lost:\n%s", w.themeBox())
	}
}

// A plugin's key that comes and goes before the next full read goes.
func TestAPluginsKeyThatComesAndGoes(t *testing.T) {
	const without = `{"theme": "nord"}`
	w := realHarness(t, without)
	writeSettings(t, w.path, `{"theme": "nord", "keys": {"zoom": "ctrl+shift+u"}}`)
	w.m.reloadKeysSetting()
	w.send(themeSettledMsg{-1})
	w.settle()
	if len(w.m.set.Keys) == 0 {
		t.Fatal("the key wasn't taken")
	}
	writeSettings(t, w.path, without)
	w.send(serverMsg{gen: w.m.gen, msg: protocol.Message{Type: protocol.TypeSettingsChanged}})
	w.settle()
	if len(w.m.set.Keys) != 0 {
		t.Errorf("the keys are still %v", w.m.set.Keys)
	}
}

func TestAPairRefusedForASlipIsntSaidToBe(t *testing.T) {
	w := realHarness(t, `{"theme": "nord"}`)
	w.does(keys.Themes)
	w.settle()
	w.selectTheme("sunny")
	writeSettings(t, w.path, "{\n  \"theme\": nord\n}\n")
	w.keys("a")
	w.settle()
	if w.m.themes.said != "" || w.m.set.Theme.Pair() {
		t.Errorf("the list says %q, the strip %q", w.m.themes.said, w.m.notice)
	}
}

// Of three quick changes the first and last are refused, and the window goes
// back to the one that was saved.
func TestRefusedSavedRefused(t *testing.T) {
	const good, slip = `{"theme": "nord", "layout": "full", "motion": "off"}`, `{"theme": nord}`
	w := realHarness(t, good)
	writeSettings(t, w.path, slip)
	w.does(keys.ToggleTheme)
	first := w.held()
	w.does(keys.ChangeLayout)
	w.does(keys.ToggleMotion)
	writeSettings(t, w.path, good)
	w.send(first)
	second := w.held()
	writeSettings(t, w.path, slip)
	w.send(second)
	w.settle()
	if w.m.look.id != "nord" || w.m.set.Layout != "compact" || w.m.set.Motion != "off" {
		t.Errorf("theme %s, layout %s, motion %s", w.m.look.id, w.m.set.Layout, w.m.set.Motion)
	}
}

// A colour from the clipboard that comes while the theme is being saved isn't
// taken for a theme after it.
func TestAColourFromTheClipboardIsntHeldPastTheSave(t *testing.T) {
	w := realHarness(t, `{"theme": "nord"}`)
	w.does(keys.Themes)
	w.settle()
	w.selectTheme("mine")
	w.keys("c", "down", "right")
	p := w.m.themes
	msg := themePastedMsg{text: "#ff8800", pop: p, edit: p.edit, colour: p.edit.sel}
	w.keys("s")
	w.send(msg)
	w.settle()
	if !strings.HasPrefix(w.m.themes.said, "Saved") {
		t.Errorf("said %q", w.m.themes.said)
	}
}

// A file that's been put right takes the first change made on the page.
func TestPutRightOnThePage(t *testing.T) {
	for _, typed := range []bool{false, true} {
		const good = `{"theme": "nord", "layout": "full"}`
		w := realHarness(t, good)
		writeSettings(t, w.path, `{"theme": nord}`)
		w.does(keys.Settings)
		w.settle()
		if w.m.settingsPage.broken == nil {
			t.Fatal("the page doesn't know it's broken")
		}
		writeSettings(t, w.path, good)
		key, want := "layout", `"compact"`
		if typed {
			key, want = "scrollback", "4321"
			row := w.m.settingsPage.rows[slices.IndexFunc(w.m.settingsPage.rows, func(r settingRow) bool { return r.key == key })]
			goToRow(t, w.harness, row.label)
			w.keys("enter", "ctrl+u")
			for _, c := range "4321" {
				w.keys(string(c))
			}
			w.keys("enter")
		} else {
			goToRow(t, w.harness, "Projects column")
			w.keys("right")
		}
		w.settle()
		if got := fileValue(t, w.path, key); got != want || w.m.settingsPage.input != nil || w.m.settingsPage.broken != nil {
			t.Errorf("%s is %s, want %s, saying %q", key, got, want, w.m.notice)
		}
	}
}

// A save that lands late doesn't take down a box opened since, or one with
// more typed in it.
func TestALateSaveLeavesTheBoxBeingTypedIn(t *testing.T) {
	for _, more := range []bool{false, true} {
		const good = `{"theme": "nord"}`
		w := realHarness(t, good)
		writeSettings(t, w.path, `{"theme": nord}`)
		w.does(keys.Settings)
		w.settle()
		writeSettings(t, w.path, good)
		goToRow(t, w.harness, "Program for a shell tab")
		w.keys("enter", "x", "enter")
		saved := w.held()
		if !more {
			w.keys("esc", "esc") // vim's, then the box's
			goToRow(t, w.harness, "How far back you can scroll")
			w.keys("enter")
		}
		w.keys("7")
		w.send(saved)
		w.settle()
		if p := w.m.settingsPage; p.input == nil || !strings.HasSuffix(p.input.Value(), "7") {
			t.Errorf("more typed in the same box %v: the box is gone", more)
		}
	}
}

// A toggle still waiting behind a save as the window is left reaches the
// server, after the save.
func TestLeavingTellsOfTheSide(t *testing.T) {
	w := realHarness(t, `{"theme": {"light": "sunny", "dark": "mine"}}`)
	w.does(keys.ChangeLayout)
	w.does(keys.ToggleTheme)
	w.m.Left()
	sent := w.srv.take()
	saved := slices.IndexFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeSettingsChanged })
	side := slices.IndexFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeThemeSide && m.Light })
	if saved < 0 || side < saved {
		t.Errorf("sent %+v", sent)
	}
}

// reloadSettings reads the files again now, for a test that has changed them.
func (m *Model) reloadSettings(tellServer bool) error {
	m.filesTaken = false
	m.takeFiles(readFiles(m.settingsFile, m.themeDir(), m.settingsLog))
	err := m.files.settings.Err()
	if err == nil && tellServer {
		m.settingSaved(nil)
	}
	return err
}

// Taking a setting out puts its default back at once, and in the file after;
// when it can't be, the value returns.
func TestClearingASetting(t *testing.T) {
	w := realHarness(t, `{"theme": "nord", "layout": "compact"}`)
	put := func() {
		t.Helper()
		if err := w.m.clearSetting("layout"); err != nil {
			t.Fatal(err)
		}
		w.send(themeSettledMsg{-1})
	}
	back := w.away()
	put()
	if w.m.set.Layout != "full" || w.toldServer() {
		t.Errorf("at once it's %s", w.m.set.Layout)
	}
	back()
	w.settle()
	if got := fileValue(t, w.path, "layout"); got != "" || fileValue(t, w.path, "theme") != `"nord"` || !w.toldServer() {
		t.Errorf("the file still has %s, or the server wasn't told", got)
	}
	w.does(keys.ChangeLayout)
	w.settle()
	const slip = `{"layout": "compact",`
	writeSettings(t, w.path, slip)
	put()
	w.settle()
	if got, _ := os.ReadFile(w.path); w.m.set.Layout != "compact" || string(got) != slip {
		t.Errorf("layout %s, and the file has %s", w.m.set.Layout, got)
	}
}

// On the settings page, steps taken faster than the file is written each go on
// from the last, and a save that's refused is said under the rows, with the
// old value back in its row.
func TestThePageStepsOnBeforeItsWritten(t *testing.T) {
	w := realHarness(t, `{"theme": "nord", "tabWidth": 24}`)
	w.does(keys.Settings)
	w.settle()
	rows := w.m.settingsPage.rows
	at := slices.IndexFunc(rows, func(r settingRow) bool { return r.kind == rowNumber && r.max-r.min >= 3*r.step })
	row := rows[at]
	row.value = nil // read from the settings each time
	goToRow(t, w.harness, row.label)
	was := rowValue(w.m.settingsPage.set, row).(int)
	w.keys("right", "right", "right")
	want := min(was+3*row.step, row.max)
	if got := rowValue(w.m.settingsPage.set, row); got != want {
		t.Fatalf("%s is %v at once, want %d", row.label, got, want)
	}
	w.settle()
	if s, _ := settings.Load(w.path); rowValue(s, row) != want || rowValue(w.m.settingsPage.set, row) != want {
		t.Errorf("the file has %v, the row %v, want %d", rowValue(s, row), rowValue(w.m.settingsPage.set, row), want)
	}
	if os.Getuid() == 0 {
		t.Skip("root can write anywhere")
	}
	if err := os.Chmod(filepath.Dir(w.path), 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Dir(w.path), 0o700)
	w.srv.take()
	w.keys("left")
	w.settle()
	if got := rowValue(w.m.settingsPage.set, row); got != want || w.toldServer() {
		t.Errorf("the row has %v after a save that failed, want %d", got, want)
	}
	if text := strings.Join(pageLines(t, w.harness), " "); !strings.Contains(text, "Couldn't save settings.json") {
		t.Errorf("it isn't said under the rows, but %q:\n%s", w.m.notice, text)
	}
}
