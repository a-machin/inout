package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
)

// keysPage is Settings with that file, on the row of action a.
func keysPage(t *testing.T, text string, a keys.Action) (*harness, string) {
	t.Helper()
	h, path := settingsPageHarness(t, text)
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	toKeys(t, h, a)
	return h, path
}

func toKeys(t *testing.T, h *harness, a keys.Action) {
	t.Helper()
	h.m.placeGoToItem("keys", string(a))
	if r := h.m.rowNow(); r.item != string(a) {
		t.Fatalf("no row for %s: on %+v", a, r)
	}
}

// room is what the editor's room says, as one line of words.
func room(h *harness) string {
	l := h.m.placeLayout().editor(h.m)
	return strings.Join(strings.Fields(ansi.Strip(h.m.editorNow().View(h.m, l.W, l.H))), " ")
}

func editorOf(h *harness) *keyEditor { return h.m.editorNow().(*keyEditor) }

// choose moves to the choice that starts with label, and picks it.
func choose(t *testing.T, h *harness, label string) {
	t.Helper()
	i := slices.IndexFunc(editorOf(h).choices(h.m), func(c keyChoice) bool { return strings.HasPrefix(c.label, label) })
	if i < 0 {
		t.Fatalf("no choice %q in %q", label, room(h))
	}
	for range 10 {
		h.press("up")
	}
	for range i {
		h.press("down")
	}
	h.press("enter")
}

func wantFile(t *testing.T, path, key, want string) {
	t.Helper()
	if got := fileValue(t, path, key); got != want {
		t.Errorf("%s is %q in the file, not %q", key, got, want)
	}
}

func TestEveryActionHasARow(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"keys": {"nwe-tab": "ctrl+n"}}`)
	h.m.pluginsInfo(&protocol.PluginsInfo{Commands: []protocol.PluginCommand{{Plugin: "tally", ID: "tally.show", Title: "Show the count"}}})
	have := map[string]int{}
	for _, r := range h.m.settingsPage.rows {
		if r.key == "keys" {
			have[r.item]++
		}
	}
	want := []string{"nwe-tab", "tally.show"}
	for _, a := range keys.All() {
		want = append(want, string(a))
	}
	for _, name := range want {
		if have[name] != 1 {
			t.Errorf("%s has %d rows", name, have[name])
		}
	}
	toKeys(t, h, "nwe-tab")
	if r := h.m.rowNow(); !strings.Contains(r.wrong, "isn't an action") {
		t.Errorf("a mistyped name is wrong with %q", r.wrong)
	}
	toKeys(t, h, keys.NewTab)
	if r := h.m.rowNow(); r.wrong != "" {
		t.Errorf("another row has its mistake: %q", r.wrong)
	}
	toKeys(t, h, "nwe-tab")
	h.press("enter")
	choose(t, h, "Take it out")
	if h.m.set.Keys["nwe-tab"] != "" {
		t.Error("it's still in the file")
	}
}

func TestSettingAFreeKey(t *testing.T) {
	h, path := keysPage(t, `{"vim": false}`, keys.NewTab)
	wantSaid(t, "the row", room(h), "Any time ^t", "After ^b t", "change", "Remove key")
	h.press("enter")
	wantSaid(t, "waiting", room(h), "Press the new key for New shell", "It stays ^t until", "Cancel")
	wantSaid(t, "the bar", h.plain(), "press the new key", "esc cancel")
	h.press("ctrl+p")
	wantFile(t, path, "keys", `{"new-tab":"ctrl+p"}`)
	wantSaid(t, "set", room(h), "New shell", "is now ^p any time, t after ^b.", "Your sessions don't get ^p any more. ^b then ^p still sends it.", "Use default: ^t any time, t after ^b", "Undo")
	if a, _ := h.m.keymap.Direct("ctrl+p"); a != keys.NewTab {
		t.Errorf("ctrl+p does %q", a)
	}
	if m := h.m.settingsPage.moves[0]; !strings.HasPrefix(m.label, "Shortcut for New shell") || m.from != "as it comes" || m.to != "^p any time" {
		t.Errorf("the change is %q from %q to %q", m.label, m.from, m.to)
	}
	h.m.placeUndo("") // as the Undo along the bottom does
	h.update(nil)     // which saves it
	wantFile(t, path, "keys", "")
	if says := room(h); strings.Contains(says, "is now") {
		t.Errorf("undone, the row still says %q", says)
	}
	if a, _ := h.m.keymap.Direct("ctrl+t"); a != keys.NewTab {
		t.Errorf("undone, ctrl+t does %q", a)
	}
	h.press("esc", "right")
	wantSaid(t, "the other", room(h), "Press the key to follow ^b for New shell", "It stays ^b then t")
	h.press("ctrl+x")
	wantFile(t, path, "keys", `{"new-tab":"prefixctrl+x"}`)
}

// Whatever a key does elsewhere, it's only a key while one is waited for.
func TestAnyKeyCanBeTheNewOne(t *testing.T) {
	for _, k := range []string{"ctrl+b", "ctrl+t", "ctrl+z", "enter", "tab", "down", "ctrl+shift+left", "x"} {
		h, path := keysPage(t, `{"vim": false}`, keys.Zoom)
		h.press("enter", k)
		if e := editorOf(h); !h.m.placeShowing() || !h.m.settingsPage.inside || h.m.mode != modeTab || e.step == keyWait && e.no == "" {
			t.Errorf("%s did something else: %q", k, room(h))
		}
		wantFile(t, path, "keys", "")
	}
	h, path := keysPage(t, `{"vim": false}`, keys.Zoom)
	h.press("enter", "esc")
	if e := editorOf(h); e.step != keyRow || !h.m.settingsPage.inside {
		t.Error("esc should go back to the row")
	}
	h.press("esc")
	if h.m.settingsPage.inside {
		t.Error("the second esc should go back to the list")
	}
	wantFile(t, path, "keys", "")
}

func TestAKeyThatIsTaken(t *testing.T) {
	start := func() (*harness, string) {
		h, path := keysPage(t, `{"vim": false}`, keys.Forum)
		h.press("right", "t")
		wantSaid(t, "asked", room(h), "^b then t already does New shell", "Use it for", "New shell still has ^t", "Swap them", "New shell gets ^b then f", "Press a different key", "Leave both as they were")
		wantFile(t, path, "keys", "")
		return h, path
	}
	h, path := start()
	h.press("enter")
	wantFile(t, path, "keys.forum", `"prefixt"`)
	if a, _ := h.m.keymap.AfterPrefix("t"); a != keys.Forum {
		t.Errorf("t does %q", a)
	}

	h, path = start()
	choose(t, h, "Swap")
	wantSaid(t, "swapped", room(h), "Forum is now t after ^b.", "New shell is now ^t any time, f after ^b.")
	a, _ := h.m.keymap.AfterPrefix("t")
	b, _ := h.m.keymap.AfterPrefix("f")
	if a != keys.Forum || b != keys.NewTab {
		t.Errorf("swapped, t does %q and f does %q", a, b)
	}
	if m := h.m.settingsPage.moves[0]; !strings.HasPrefix(m.label, "Shortcuts for ") {
		t.Errorf("the change is %q", m.label)
	}
	h.press("ctrl+z")
	wantFile(t, path, "keys", "")

	h, path = start()
	choose(t, h, "Press a different")
	if e := editorOf(h); e.step != keyWait || e.kind != keys.AfterKey {
		t.Error("it should wait for another")
	}
	wantFile(t, path, "keys", "")

	h, path = start()
	choose(t, h, "Leave both")
	if editorOf(h).step != keyRow {
		t.Error("it should be back on the row")
	}
	wantFile(t, path, "keys", "")
	h, _ = start()
	h.press("esc")
	if editorOf(h).step != keyRow || !h.m.settingsPage.inside {
		t.Error("esc should leave both")
	}
}

func TestTheKeysThatGoTooAreSaidFirst(t *testing.T) {
	h, path := keysPage(t, `{"vim": false}`, keys.FocusLeft)
	had := h.m.keymap.KeysOf(keys.FocusLeft, keys.DirectKey)
	if len(had) < 2 {
		t.Skipf("it has only %q", had)
	}
	h.press("enter", "ctrl+p")
	wantSaid(t, "asked", room(h), "^p would be the only any-time key for this", shortKey(had[1])+" stops working for this too.")
	choose(t, h, "Leave it")
	wantFile(t, path, "keys", "")
}

func TestKeysThatWontDo(t *testing.T) {
	h, path := keysPage(t, `{"vim": false}`, keys.NewTab)
	h.press("enter")
	for k, want := range map[string]string{
		"g":      "g on its own can't be used here. You couldn't type it in a session any more. Add ctrl, alt or cmd, or use g after ^b instead.",
		"ctrl+c": "^c can't be used. It's how you stop a program that's running.",
		"ctrl+b": "^b can't be used. It starts InOut's other shortcuts.",
		"ctrl+t": "has ^t already.",
	} {
		h.press(k)
		wantSaid(t, k, room(h), want, "Cancel")
	}
	h.press("esc", "down", "enter")
	for k, want := range map[string]string{":": "always opens the palette", "ctrl+b": "Press only the key that comes after ^b."} {
		h.press(k)
		wantSaid(t, "after: "+k, room(h), want)
	}
	free := ""
	for _, k := range strings.Split("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ", "") {
		if _, taken := h.m.keymap.AfterPrefix(k); !taken {
			free = k
			break
		}
	}
	h.press("esc", "up", "enter", free)
	clickOn(t, h, "Use "+free+" after", 1)
	wantFile(t, path, "keys", `{"new-tab":"prefix`+free+`"}`)
}

func TestNoKeyAndThenOne(t *testing.T) {
	h, path := keysPage(t, `{"vim": false}`, keys.NewTab)
	clickOn(t, h, "Any time", 1)
	h.press("esc", "backspace")
	wantFile(t, path, "keys", `{"new-tab":""}`)
	h.press("down", "backspace")
	wantFile(t, path, "keys", `{"new-tab":"noneprefixnone"}`)
	wantSaid(t, "the row", room(h), "Any time no key", "After ^b no key", "is now without a key")
	h.press("enter", "T")
	wantFile(t, path, "keys", `{"new-tab":"noneprefixT"}`)
}

func TestBackToTheUsualKeys(t *testing.T) {
	h, path := keysPage(t, `{"keys": {"new-tab": "ctrl+p"}}`, keys.NewTab)
	h.press("enter", "esc")
	choose(t, h, "Use default")
	wantFile(t, path, "keys", "")

	h, path = keysPage(t, `{"keys": {"new-tab": "ctrl+p", "zoom": "ctrl+t"}}`, keys.NewTab)
	h.press("enter", "esc")
	choose(t, h, "Use default")
	wantSaid(t, "asked", room(h), "loses ^t", "Take it back", "Leave it with")
	choose(t, h, "Leave it")
	if a, _ := h.m.keymap.Direct("ctrl+t"); a != keys.Zoom {
		t.Errorf("left, ctrl+t does %q", a)
	}
	h.press("ctrl+z")
	toKeys(t, h, keys.NewTab)
	h.press("enter", "esc")
	choose(t, h, "Use default")
	choose(t, h, "Take it back")
	if a, _ := h.m.keymap.Direct("ctrl+t"); a != keys.NewTab {
		t.Errorf("taken back, ctrl+t does %q", a)
	}
	wantFile(t, path, "keys.new-tab", "")
}

// Two shortcuts set one after the other are two changes, however quickly.
func TestTwoQuickShortcutsAreTwoUndos(t *testing.T) {
	h, path := keysPage(t, `{"vim": false}`, keys.NewTab)
	h.press("enter", "ctrl+p", "esc")
	toKeys(t, h, keys.Zoom)
	h.press("enter", "ctrl+y", "ctrl+z")
	wantFile(t, path, "keys", `{"new-tab":"ctrl+p"}`)
	h.press("ctrl+z")
	wantFile(t, path, "keys", "")
}

// A change that isn't kept, as something in the table could be a password,
// can't be undone. That's said, and undo doesn't take the one before instead.
func TestAChangeThatCantBeUndoneIsSaid(t *testing.T) {
	h, path := keysPage(t, `{"vim": false, "keys": {"vault.unlock": "passphrase is Qwerty"}}`, keys.NewTab)
	if err := h.m.changeInPlace(placeChange{Name: "clock", To: "12h"}); err != nil {
		t.Fatal(err)
	}
	h.update(nil) // which saves it
	h.m.files.changes = append([]settingslog.Change{{ID: "x", Hidden: true, Move: settings.Move{Name: "keys"}}}, h.m.files.changes...)
	h.press("enter", "esc")
	h.m.placeTook()
	e := editorOf(h)
	e.done, e.means = []string{"New shell is now ^p any time."}, e.keysNow()
	e.findMine(h.m) // as it does when the files are read
	wantSaid(t, "set", room(h), "This one can't be undone")
	if strings.Contains(room(h), "Undo") {
		t.Error("it offers an undo")
	}
	h.press("ctrl+z")
	wantFile(t, path, "clock", `"12h"`)
	wantSaid(t, "ctrl+z", foot(t, h), "Your last change can't be undone")
	if strings.Contains(pageText(t, h), "Qwerty") {
		t.Error("the page shows what could be a password")
	}
}

// A command whose name sounds like a password doesn't cost shortcuts their
// undo, nor their place in "Put all back".
func TestAShortcutIsntAPassword(t *testing.T) {
	h, path := keysPage(t, `{"vim": false, "keys": {"vault.copy-credential": "prefix P"}}`, keys.Forum)
	before := fileValue(t, path, "keys")
	h.press("right", "t")
	choose(t, h, "Swap")
	if fileValue(t, path, "keys") == before {
		t.Fatal("nothing was swapped")
	}
	h.press("ctrl+z")
	wantFile(t, path, "keys", before)
	h.press("esc")
	h.m.placeReset()
	h.update(nil)
	wantFile(t, path, "keys", "")
	h.m.placeUndo("")
	h.update(nil)
	wantFile(t, path, "keys", before)
}

// A row's Undo is of the change made there, whatever has changed since.
func TestARowsUndoIsItsOwn(t *testing.T) {
	h, path := keysPage(t, `{"vim": false}`, keys.NewTab)
	h.press("enter", "ctrl+p")
	h.update(nil)
	if err := h.m.changeInPlace(placeChange{Name: "clock", To: "12h"}); err != nil {
		t.Fatal(err)
	}
	h.update(nil)
	choose(t, h, "Undo")
	h.update(nil)
	wantFile(t, path, "keys", "")
	wantFile(t, path, "clock", `"12h"`)
}

// Three entries with one key: the one that has it can still be changed.
func TestAKeyThatThreeAreGiven(t *testing.T) {
	h, path := keysPage(t, `{"vim": false, "keys": {"board": "ctrl+y", "forum": "ctrl+y", "zoom": "ctrl+y"}}`, keys.Zoom)
	a, _ := h.m.keymap.Direct("ctrl+y")
	toKeys(t, h, a)
	h.press("enter", "ctrl+p")
	h.update(nil)
	if now, _ := h.m.keymap.Direct("ctrl+p"); now != a {
		t.Fatalf("ctrl+p does %q, not %q: %s", now, a, foot(t, h))
	}
	wantFile(t, path, "keys."+string(a), `"ctrl+p"`)
	wantSaid(t, "the next one", room(h), "has ^y now.")
}

// The same key again puts right an entry mistyped while InOut runs.
func TestTheSameKeyPutsAMistakeRight(t *testing.T) {
	h, path := keysPage(t, `{"vim": false, "keys": {"zoom": "ctrl+g"}}`, keys.Zoom)
	writeSettings(t, path, `{"vim": false, "keys": {"zoom": "ctlr+g"}}`)
	_ = h.m.reloadSettings(false)
	h.m.settingsRead()
	toKeys(t, h, keys.Zoom)
	h.press("enter", "ctrl+g")
	h.update(nil)
	wantFile(t, path, "keys.zoom", `"ctrl+g"`)
}

func TestAnOldNameIsSaidAsTheActionItIs(t *testing.T) {
	h, _ := keysPage(t, `{"vim": false}`, keys.Notes)
	label, before, after, item := h.m.keyMove([]byte(`{"notes.open":"ctrl+o"}`), []byte(`{"notes":"ctrl+p"}`))
	if !strings.HasPrefix(label, "Shortcut for ") || strings.Contains(label, "nothing here") || before != "^o any time" || after != "^p any time" || item != string(keys.Notes) {
		t.Errorf("%q, %q, %q, %q", label, before, after, item)
	}
}

// The last way to send a key to a session isn't taken without a word.
func TestTheLastWayToSendAKey(t *testing.T) {
	h, _ := keysPage(t, `{"vim": false, "keys": {"zoom": "ctrl+r"}}`, keys.Forum)
	h.press("right", "ctrl+r")
	wantSaid(t, "^b ^r", room(h), "Your sessions can't get ^r at all now")
}

func TestAKeyItAlreadyHasIsntOffered(t *testing.T) {
	h, _ := keysPage(t, `{"vim": false}`, keys.NewTab)
	h.press("enter", "t")
	if e := editorOf(h); e.other != "" || strings.Contains(room(h), "instead") {
		t.Errorf("it offers %q: %s", e.other, room(h))
	}
}

// A slip in a shortcut is quoted. Anything else could be a password, so it's
// neither shown nor kept, and the row says which one to put right.
func TestWhatIsntAShortcutIsntShownOrKept(t *testing.T) {
	for _, c := range []struct {
		text  string
		shown bool
	}{{"ctlr+g", true}, {"hunter2", false}} {
		path := filepath.Join(t.TempDir(), "settings.json")
		writeSettings(t, path, `{"vim": false, "keys": {"zoom": "`+c.text+`"}}`)
		set, err := settings.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		start := startWith(t, Options{Settings: set, SettingsFile: path}, 160, 45, slices.Clone(threeTabs))
		if got := strings.Contains(start.m.notice, c.text); got != c.shown || !strings.Contains(start.m.notice, "isn't a key InOut knows") {
			t.Errorf("%s: at the start it says %q", c.text, start.m.notice)
		}
		h, path := keysPage(t, `{"vim": false, "keys": {"zoom": "`+c.text+`"}}`, keys.Zoom)
		if text := pageText(t, h); strings.Contains(text, c.text) != c.shown || !strings.Contains(text, "a key InOut knows") {
			t.Errorf("%s: the row says\n%s", c.text, text)
		}
		toKeys(t, h, keys.NewTab)
		h.press("enter", "ctrl+p")
		h.update(nil)
		if got := strings.Contains(room(h), "Undo"); got != c.shown {
			t.Errorf("%s: undo is offered: %v in %q", c.text, got, room(h))
		}
		if !c.shown {
			wantSaid(t, "no undo", room(h), "This one can't be undone, as what settings.json has for", "Put that right")
		}
		toKeys(t, h, keys.Zoom)
		h.press("enter", "ctrl+g")
		h.update(nil)
		toKeys(t, h, keys.NewTab)
		h.press("enter", "ctrl+y")
		h.update(nil)
		wantSaid(t, "put right", room(h), "Undo")
		if strings.Contains(room(h), "can't be undone") {
			t.Errorf("%s: %q", c.text, room(h))
		}
		h.press("ctrl+z")
		h.update(nil)
		wantFile(t, path, "keys.new-tab", `"ctrl+p"`)
		log, _ := os.ReadFile(h.m.settingsLog)
		if len(log) == 0 || strings.Contains(string(log), c.text) != c.shown {
			t.Errorf("%s: the list of changes has %s", c.text, log)
		}
	}
}

// Giving a shortcut that was found by its key another leaves you on it, though
// it's no longer what's typed.
func TestAChangedKeyStaysOnItsRow(t *testing.T) {
	h, path := keysPage(t, `{"vim": false}`, keys.NewTab)
	for _, r := range "ctrl+x" {
		h.press(string(r))
	}
	r := h.m.rowNow()
	if r.key != "keys" {
		t.Fatalf("on %+v", r)
	}
	h.press("enter", "enter")
	if editorOf(h).step != keyWait {
		t.Fatalf("it isn't waiting: %q", room(h))
	}
	h.press("ctrl+shift+y")
	h.update(nil)
	if now := h.m.rowNow(); now.item != r.item || !h.m.settingsPage.inside {
		t.Errorf("on %q, not %q", now.item, r.item)
	}
	wantSaid(t, "the row", room(h), " is now ^⇧y")
	wantFile(t, path, "keys."+r.item, `"ctrl+shift+y"`)
}

// A shortcut added to the file by hand just before a change here isn't lost,
// and the row says why the change wasn't saved.
func TestAHandEditIsntWrittenOver(t *testing.T) {
	h, path := keysPage(t, `{"vim": false, "keys": {"zoom": "ctrl+g"}}`, keys.NewTab)
	h.press("enter")
	writeSettings(t, path, `{"vim": false, "keys": {"zoom": "ctrl+g", "board": "ctrl+y"}}`)
	h.press("ctrl+p")
	h.update(nil)
	wantFile(t, path, "keys.board", `"ctrl+y"`)
	wantFile(t, path, "keys.new-tab", "")
	if text := foot(t, h); strings.Contains(text, "is now") || !strings.Contains(text, "changed in the file") {
		t.Errorf("it says\n%s", text)
	}
	h.press("enter", "ctrl+p")
	h.update(nil)
	wantFile(t, path, "keys.board", `"ctrl+y"`)
	wantFile(t, path, "keys.new-tab", `"ctrl+p"`)
}

// A save that fails leaves the old key, and doesn't say otherwise.
func TestAKeyThatCantBeSaved(t *testing.T) {
	h, path := keysPage(t, `{"vim": false}`, keys.NewTab)
	h.press("enter")
	if err := os.Chmod(filepath.Dir(path), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(path), 0o700) })
	h.press("ctrl+p")
	h.update(nil)
	if a, _ := h.m.keymap.Direct("ctrl+t"); a != keys.NewTab || strings.Contains(room(h), "is now") {
		t.Errorf("^t does %q: %q", a, room(h))
	}
}

// One click on "Use default" is enough, though the row was drawn from outside,
// without what the last change meant.
func TestOneClickFromOutside(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {80, 24}} {
		h, path := keysPage(t, `{"vim": false}`, keys.NewTab)
		h.update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		h.press("enter", "ctrl+r")
		h.update(nil)
		h.press("esc")
		if h.m.settingsPage.inside {
			t.Fatal("still inside")
		}
		wantSaid(t, "from outside", room(h), "While this has ^r, your sessions don't get it.")
		if size[0] == 160 {
			wantSaid(t, "with room", room(h), "search what you've typed before")
		}
		clickOn(t, h, "Use default", 1)
		h.update(nil)
		wantFile(t, path, "keys", "")
	}
}

func TestTypingAKeyFindsWhatHasIt(t *testing.T) {
	for _, typed := range []string{"ctrl+r", "^r", "^R"} {
		h, _ := settingsPageHarness(t, `{"vim": false, "keys": {"zoom": "ctrl+r"}}`)
		h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
		for _, r := range typed {
			h.press(string(r))
		}
		if r := h.m.rowNow(); r.item != string(keys.Zoom) {
			t.Errorf("%s finds %q first", typed, r.label)
		}
	}
}

func TestNoKeyWhileWaiting(t *testing.T) {
	h, path := keysPage(t, `{"vim": false}`, keys.NewTab)
	h.press("enter")
	clickOn(t, h, "Remove key", 1)
	h.update(nil)
	if editorOf(h).step == keyAsk {
		h.press("enter")
		h.update(nil)
	}
	wantFile(t, path, "keys", `{"new-tab":""}`)
}

// No letter does anything on a row, nor while it asks, for someone who thinks
// they're typing.
func TestTypingOnARowDoesNothing(t *testing.T) {
	const was = `{"vim": false, "keys": {"zoom": "ctrl+g"}}`
	for _, ask := range []bool{false, true} {
		h, path := keysPage(t, was, keys.Zoom)
		if h.press("enter"); ask {
			h.press("ctrl+t")
		} else {
			h.press("esc")
		}
		step := editorOf(h).step
		for _, r := range "use an extra sentence here G5" {
			k := string(r)
			if k == " " {
				k = "space"
			}
			h.press(k)
		}
		h.update(nil)
		if data, _ := os.ReadFile(path); string(data) != was || editorOf(h).step != step || !h.m.settingsPage.inside || h.m.settingsPage.aside {
			t.Errorf("asking %v: at step %d, and the file has %s", ask, editorOf(h).step, data)
		}
	}
	h, path := settingsPageHarness(t, was)
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	const first = `{"vim": false, "prefix": "ctrl+a"}`
	writeSettings(t, path, first)
	if err := h.m.reloadSettings(false); err != nil {
		t.Fatal(err)
	}
	h.m.placeGoToItem("prefix", "")
	h.press("enter", "esc", "u", "s", "e")
	h.update(nil)
	if data, _ := os.ReadFile(path); string(data) != first {
		t.Errorf("on the first key, the file has %s", data)
	}
}

func TestChangingThePrefix(t *testing.T) {
	h, path := settingsPageHarness(t, `{"vim": false, "keys": {"zoom": "ctrl+p"}}`)
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	h.m.placeGoToItem("prefix", "")
	h.press("enter", "x")
	wantSaid(t, "x", room(h), "Add ctrl or alt.")
	h.press("ctrl+p")
	wantSaid(t, "yours", room(h), "You've given ^p to", "Go to")
	choose(t, h, "Go to")
	if r := h.m.rowNow(); r.item != string(keys.Zoom) || h.m.settingsPage.inside {
		t.Fatalf("on %+v", r)
	}
	h.m.placeGoToItem("prefix", "")
	h.press("enter", "ctrl+a")
	wantSaid(t, "asked", room(h), "^a instead of ^b", "^b then t becomes ^a then t.", "Your sessions don't get ^a any more.", "start of the line", "Pressing ^a twice still sends it.", "They get ^b again.")
	wantFile(t, path, "prefix", "")
	h.press("enter")
	wantFile(t, path, "prefix", `"ctrl+a"`)
	wantSaid(t, "set", room(h), "Shortcuts start with ^a now.", "^a then : opens the palette")
	if a, _ := h.m.keymap.AfterPrefix(":"); a != keys.Palette || h.m.keymap.Prefix() != "ctrl+a" {
		t.Errorf("the prefix is %q, and : does %q", h.m.keymap.Prefix(), a)
	}
	choose(t, h, "Use default")
	h.press("enter")
	wantFile(t, path, "prefix", "")
	h.press("enter", "ctrl+t")
	wantSaid(t, "a direct key", room(h), "New shell loses ^t. It still has ^t then t.", "Your sessions get ^b again.", "Use ^t")
}

// In a small window what a new first key costs, and every choice, are on
// screen at once, or it says there's more.
func TestAPrefixThatCostsKeysFitsASmallWindow(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"vim": false}`)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.m.placeGoToItem("prefix", "")
	h.press("enter", "ctrl+t")
	page := strings.Join(strings.Fields(pageText(t, h)), " ")
	for _, want := range []string{"^t instead of ^b", "New shell loses ^t", "Use ^t", "Press a different key", "Leave it as ^b"} {
		if !strings.Contains(page, want) {
			t.Errorf("no %q in\n%s", want, pageText(t, h))
		}
	}
	if strings.Contains(page, "called the prefix") {
		t.Error("what the setting is takes the room")
	}
	e := editorOf(h)
	h.press("esc", "enter", "ctrl+a") // one that sessions use, and two that lose a key
	e.ask.costs = append(e.ask.costs, "New shell loses ^t. It still has ^a then t.", "Hide or show both lists loses ^⌥z. It still has ^a then z.")
	text := pageText(t, h)
	for _, want := range []string{"line", "New shell loses", "Hide or show both lists loses", "Use ^a", "Press a different key", "Leave it as ^b"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	for range 6 {
		e.ask.costs = append(e.ask.costs, "Another shortcut loses its key.")
	}
	if text := pageText(t, h); !strings.Contains(text, "more") || !strings.Contains(text, "Use ^a") {
		t.Errorf("nothing says there's more in\n%s", text)
	}
}

func TestKeysYourSessionsUse(t *testing.T) {
	h, path := keysPage(t, `{"vim": false}`, keys.Zoom)
	h.press("enter", "ctrl+r")
	wantFile(t, path, "keys", `{"zoom":"ctrl+r"}`)
	wantSaid(t, "ctrl+r", room(h), "Your sessions don't get ^r any more. Shells and Claude use it to search what you've typed before. ^b then ^r still sends it.")
	h.press("up", "up", "up", "enter", "ctrl+z")
	wantSaid(t, "ctrl+z", room(h), "^z for", "It pauses a program", "Use ^z", "Press a different key", "Leave it as it was")
	h.press("esc")
	wantFile(t, path, "keys", `{"zoom":"ctrl+r"}`)
	// What something else had, sessions didn't get before either.
	h.press("up", "up", "up", "enter", "ctrl+t", "enter")
	if a, _ := h.m.keymap.Direct("ctrl+t"); a != keys.Zoom || strings.Contains(room(h), "Your sessions") {
		t.Errorf("ctrl+t does %q: %q", a, room(h))
	}
	for k, say := range sessionKeys {
		if !strings.HasPrefix(k, "ctrl+") || !strings.HasSuffix(say, ".") {
			t.Errorf("%s: %q", k, say)
		}
	}
}

func TestAMistakeInAnotherKeyIsLeft(t *testing.T) {
	h, path := keysPage(t, `{"vim": false, "keys": {"zoom": 5, "forum": "prefix"}}`, keys.NewTab)
	h.press("enter", "ctrl+p")
	wantFile(t, path, "keys.zoom", "5")
	wantFile(t, path, "keys.forum", `"prefix"`)
	wantFile(t, path, "keys.new-tab", `"ctrl+p"`)
	h.press("esc")
	toKeys(t, h, keys.Forum)
	h.press("right", "K")
	if editorOf(h).step == keyAsk {
		h.press("enter")
	}
	wantFile(t, path, "keys.forum", `"prefixK"`)
	wantFile(t, path, "keys.zoom", "5")
}

func TestWaysOutOfWaiting(t *testing.T) {
	ways := map[string]func(h *harness){
		"another row": func(h *harness) { clickOn(t, h, "Go to the session below", 1) },
		"cancel":      func(h *harness) { clickOn(t, h, "Cancel", 1) },
		"the frame": func(h *harness) {
			r := h.m.openScope().Inner(h.m) // its top edge is the line above
			h.clicked(r.X+5, r.Y-1)
		},
		"a heading":  func(h *harness) { clickOn(t, h, "ANY TIME", 1) },
		"the room":   func(h *harness) { clickOn(t, h, "waiting for a key", 1) },
		"the search": func(h *harness) { clickOn(t, h, "Find a setting", 1) },
		"the float":  func(h *harness) { h.m.CloseFloat() },
	}
	for name, out := range ways {
		h, path := keysPage(t, `{"vim": false}`, keys.NewTab)
		h.press("enter")
		out(h)
		if !h.m.placeShowing() {
			h.press("ctrl+b", ",")
		}
		if e, ok := h.m.editorNow().(*keyEditor); ok && h.m.settingsPage.inside && e.step == keyWait {
			t.Errorf("%s: it's still waiting", name)
		}
		if name == "the search" || name == "the float" {
			toKeys(t, h, keys.NewTab)
			wantSaid(t, name+", and the row", room(h), "Any time ^t", "After ^b t")
		}
		wantFile(t, path, "keys", "")
	}
}

func TestSettingsArrivingMeanwhile(t *testing.T) {
	h, path := keysPage(t, `{"vim": false}`, keys.Forum)
	h.press("enter")
	writeSettings(t, path, `{"vim": false, "column2Width": 40}`)
	if err := h.m.reloadSettings(false); err != nil {
		t.Fatal(err)
	}
	if editorOf(h).step != keyWait {
		t.Error("it should still be waiting")
	}
	h.press("ctrl+t")
	wantSaid(t, "asked", room(h), "^t already does New shell")
	writeSettings(t, path, `{"vim": false, "keys": {"new-tab": "", "zoom": "ctrl+t"}}`)
	if err := h.m.reloadSettings(false); err != nil {
		t.Fatal(err)
	}
	if e := editorOf(h); e.step != keyAsk || strings.Contains(room(h), "New shell") {
		t.Errorf("it still says %q", room(h))
	}
	h.press("enter")
	if a, _ := h.m.keymap.Direct("ctrl+t"); a != keys.Forum {
		t.Errorf("ctrl+t does %q", a)
	}
}

func TestABrokenFileCantHaveItsKeysChanged(t *testing.T) {
	h, path := keysPage(t, `{"vim": false}`, keys.NewTab)
	if err := os.WriteFile(path, []byte("{\n\"keys\": oops\n}"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = h.m.reloadSettings(false)
	h.m.settingsRead()
	toKeys(t, h, keys.NewTab)
	h.press("enter", "enter", "ctrl+p")
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "oops") {
		t.Errorf("it wrote %s", data)
	}
}

func TestTheKeyEditorFitsItsRoom(t *testing.T) {
	h, _ := keysPage(t, `{"vim": false}`, keys.FocusLeft)
	e := editorOf(h)
	steps := []func(){
		func() { e.toRow() },
		func() { e.wait(keys.DirectKey) },
		func() { e.wait(keys.AfterKey); e.pressed(h.m, "ctrl+b") },
		func() { e.wait(keys.DirectKey); e.pressed(h.m, "g") },
		func() { e.wait(keys.DirectKey); e.pressed(h.m, "ctrl+t") },
		func() { e.toRow(); e.done = []string{"Focus left is now ^r any time.", sessionKeys["ctrl+r"]} },
	}
	h.m.placeInto()
	for i, step := range steps {
		step()
		for w := 0; w <= 60; w += 4 {
			for high := 0; high <= 30; high++ {
				view := e.View(h.m, w, high)
				if high == 0 {
					continue
				}
				lines := strings.Split(view, "\n")
				if len(lines) != high {
					t.Fatalf("step %d in %dx%d is %d lines", i, w, high, len(lines))
				}
				for _, l := range lines {
					if ansi.StringWidth(l) != w {
						t.Fatalf("step %d in %dx%d: %q", i, w, high, ansi.Strip(l))
					}
				}
			}
		}
		// In the smallest room it has to work in, what the keys are on shows.
		if e.step == keyAsk {
			for at, c := range e.ask.choices {
				e.at = at
				if view := ansi.Strip(e.View(h.m, 36, 8)); !strings.Contains(view, c.label[:6]) {
					t.Errorf("%q isn't in\n%s", c.label, view)
				}
			}
		}
	}
	e.wait(keys.DirectKey)
	if view := ansi.Strip(e.View(h.m, 34, 14)); !strings.Contains(view, "waiting for a key") || !strings.Contains(view, "It stays") {
		t.Errorf("waiting in 34 by 14:\n%s", view)
	}
	if view := ansi.Strip(e.View(h.m, 48, 13)); !strings.Contains(view, "Press the new key") || !strings.Contains(view, "Cancel") {
		t.Errorf("waiting in 48 by 13:\n%s", view)
	}
	if view := ansi.Strip(e.View(h.m, 48, 24)); strings.Contains(view, "…") || !strings.Contains(view, "Cancel") {
		t.Errorf("waiting in 48 by 24 cuts what it says:\n%s", view)
	}
}

func TestEveryKeyChoiceCanBeClicked(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {80, 24}} {
		for i, label := range []string{"Use it for", "Swap them", "Press a different key", "Leave both"} {
			h, path := keysPage(t, `{"vim": false}`, keys.Forum)
			h.update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			h.press("right", "t")
			clickOn(t, h, label, 2)
			if set := fileValue(t, path, "keys") != ""; set != (i < 2) || editorOf(h).step == keyAsk {
				t.Errorf("at %v, clicking %q: set %v, step %d", size, label, set, editorOf(h).step)
			}
			if swapped := strings.Contains(fileValue(t, path, "keys"), `"prefixf"`); swapped != (i == 1) {
				t.Errorf("at %v, clicking %q wrote %s", size, label, fileValue(t, path, "keys"))
			}
		}
	}
}

func TestTypingAKeyNothingHas(t *testing.T) {
	for typed, want := range map[string]string{
		"^r": "Nothing has ^r.", "ctrl+r": "Nothing has ^r.", "ctrl+b ctrl+y": "Nothing has ^y after ^b.", "^b ^y": "Nothing has ^y after ^b.",
		"^R": "Nothing has ^r.",
	} {
		h, _ := settingsPageHarness(t, `{"vim": false}`)
		typeText(h, typed)
		if text := pageText(t, h); !strings.Contains(text, want) || strings.Contains(text, "No setting is like that") {
			t.Errorf("%s:\n%s", typed, text)
		}
		if n := len(h.m.settingsPage.list); n != 0 {
			t.Errorf("%s lists %d lines", typed, n)
		}
	}
	for typed, has := range map[string]string{"⌘K": "super+k", "^⇧T": "ctrl+shift+t", "^b ^R": "prefix ctrl+r", "^B ^R": "prefix ctrl+r"} {
		h, _ := settingsPageHarness(t, `{"vim": false, "keys": {"zoom": "`+has+`"}}`)
		typeText(h, typed)
		if r := h.m.rowNow(); r.item != string(keys.Zoom) {
			t.Errorf("%s finds %q", typed, r.label)
		}
	}
	h, _ := settingsPageHarness(t, `{"vim": false}`)
	typeText(h, "zzqqzz")
	if text := pageText(t, h); !strings.Contains(text, "No setting is like that.") {
		t.Errorf("words that find nothing:\n%s", text)
	}
	h.press("ctrl+u")
	typeText(h, "^r") // and back again
	h.press("ctrl+u")
	typeText(h, "motion")
	if len(h.m.settingsPage.list) == 0 {
		t.Error("nothing is found after a key that nothing has")
	}
}

// A password pasted where a shortcut's name goes isn't shown when its key is
// wanted for something else.
func TestAPastedPasswordIsntShownAsAHolder(t *testing.T) {
	const pasted = "ghp_0123456789abcdefghijABCDEFGHIJ012345"
	h, _ := settingsPageHarness(t, `{"vim": false, "keys": {"`+pasted+`": "ctrl+n"}}`)
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	h.m.placeGoToItem("prefix", "")
	h.press("enter", "ctrl+n")
	wantSaid(t, "the first key", room(h), "You've given ^n to a name that looks like a password")
	if text := pageText(t, h); strings.Contains(text, pasted[:12]) {
		t.Errorf("it's shown:\n%s", text)
	}
	h, _ = keysPage(t, `{"vim": false, "keys": {"tally.`+pasted+`": "ctrl+n"}}`, keys.Zoom)
	h.press("enter", "ctrl+n")
	if text := pageText(t, h); !strings.Contains(text, "looks like a password") || strings.Contains(text, pasted[:12]) {
		t.Errorf("for another action:\n%s", text)
	}
}
