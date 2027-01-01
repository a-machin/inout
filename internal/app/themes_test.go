package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// themesHarness is a window with Settings open on the list of themes, its settings file
// holding text.
func themesHarness(t *testing.T, text string, own map[string]string) (*harness, string) {
	t.Helper()
	h, path := themeHarness(t, text)
	for id, text := range own {
		writeTheme(t, path, id, text)
	}
	if err := h.m.reloadSettings(false); err != nil {
		t.Fatal(err)
	}
	h.m.openThemes()
	if !h.m.themesUp() {
		t.Fatal("the list didn't open")
	}
	h.srv.take()
	return h, path
}

func (h *harness) themeBox() string {
	h.t.Helper()
	box, _, _ := h.themeRoom()
	return ansi.Strip(box)
}

// themeRoom is what the list's room has in it, and where that is.
func (h *harness) themeRoom() (box string, x, y int) {
	h.t.Helper()
	if !h.m.placeShowing() || h.m.editorNow() == nil {
		return "", 0, 0
	}
	r, in := h.m.themesRoomAt(), h.m.openScope().Inner(h.m)
	return h.m.editorNow().View(h.m, r.W, r.H), in.X + r.X, in.Y + r.Y
}

// toTheme moves to the theme with id, a key at a time.
func (h *harness) toTheme(id string) {
	h.t.Helper()
	p := h.m.themes
	h.press("home")
	for p.all[p.sel].ID != id {
		was := p.sel
		if h.press("down"); p.sel == was {
			h.t.Fatalf("no %s in the list", id)
		}
	}
}

func (h *harness) wheelThemes() {
	if e := h.m.editorNow(); e != nil {
		e.Wheel(h.m, 1)
	}
}

func filesIn(t *testing.T, path string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range []string{filepath.Dir(path), filepath.Join(filepath.Dir(path), "themes")} {
		in, _ := os.ReadDir(dir)
		for _, e := range in {
			if !e.IsDir() {
				b, err := os.ReadFile(filepath.Join(dir, e.Name()))
				if err != nil {
					t.Fatal(err)
				}
				out[e.Name()] = string(b)
			}
		}
	}
	return out
}

func TestMovingPreviewsAndEscPutsItBack(t *testing.T) {
	h, path := themesHarness(t, `{"theme":"nord"}`, nil)
	nord, before := h.m.theme, filesIn(t, path)
	if p := h.m.themes; p.all[p.sel].ID != "nord" || !strings.Contains(h.themeBox(), "✓ Nord") {
		t.Fatalf("didn't open on the one in use:\n%s", h.themeBox())
	}
	for _, r := range slices.Clone(h.m.themes.all) {
		h.toTheme(r.ID)
		if h.m.theme != loaded(t, r.ID) {
			t.Errorf("on %s the window isn't it", r.ID)
		}
		if bg := h.m.View().BackgroundColor; (bg == nil) != (r.ID == "dark") {
			t.Errorf("%s's background is %v", r.ID, bg)
		}
	}
	h.press("esc")
	if h.m.theme != nord || h.m.mode != modeTab || h.m.themes != nil {
		t.Error("esc didn't put Nord back")
	}
	if got := filesIn(t, path); len(got) != 1 || got["settings.json"] != before["settings.json"] {
		t.Errorf("looking wrote %v", got)
	}
	if sent := h.srv.take(); slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeSettingsChanged }) {
		t.Error("looking told the other windows")
	}
}

func TestEnterKeepsTheTheme(t *testing.T) {
	h, path := themesHarness(t, `{"vim":true}`, nil)
	h.toTheme("dracula")
	h.press("enter")
	if h.m.theme != loaded(t, "dracula") || !strings.Contains(h.themeBox(), "✓ Dracula") || fileValue(t, path, "theme") != `"dracula"` || fileValue(t, path, "vim") != "true" {
		t.Errorf("kept %q, the file says %s", h.m.look.id, fileValue(t, path, "theme"))
	}
	if sent := h.srv.take(); !slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeSettingsChanged }) {
		t.Error("the other windows weren't told")
	}
	h.toTheme("nord")
	h.press("esc")
	if h.m.theme != loaded(t, "dracula") {
		t.Error("esc after it didn't go back to the one kept")
	}
}

// ctrl+z is the page's undo here too, as the line under the list offers.
func TestUndoFromTheListOfThemes(t *testing.T) {
	h, path := themesHarness(t, `{"theme":"nord"}`, nil)
	h.toTheme("dracula")
	h.press("enter")
	h.press("down") // only looking at another
	h.press("ctrl+z")
	if got := fileValue(t, path, "theme"); got != `"nord"` || h.m.theme != loaded(t, "nord") || !strings.Contains(h.themeBox(), "✓ Nord") {
		t.Errorf("undo left %s, showing %q in\n%s", got, h.m.look.id, h.themeBox())
	}
	h.toTheme("dracula")
	h.press("enter", "ctrl+z") // with what enter said still up
	if strings.Contains(h.themeBox(), "Dracula is what InOut uses now") || !strings.Contains(h.themeBox(), "✓ Nord") {
		t.Errorf("it still says what was undone:\n%s", h.themeBox())
	}
	h.press("c", "j", "l", "l", "ctrl+z")
	if p := h.m.themes; p == nil || p.edit == nil || !p.unsaved() || fileValue(t, path, "theme") != `"nord"` {
		t.Error("undo lost the colours being changed")
	}
}

// With no room to write, the pop-up stays and says so.
func TestEnterThatCantSaveKeepsThePopUp(t *testing.T) {
	h, path := themesHarness(t, `{}`, nil)
	writeSettings(t, path, `{`)
	h.toTheme("nord")
	h.press("enter")
	if h.m.themes == nil || !strings.Contains(h.m.notice, "settings.json") {
		t.Errorf("notice %q", h.m.notice)
	}
	h.press("esc")
	if h.m.theme != theme.Default() {
		t.Error("esc left the preview")
	}
}

// What's said over the list gives way to it: wherever it fits with nothing
// wrong it still does with a file that can't be read, and that's still said.
func TestWhatIsWrongLeavesTheThemesTheirRoom(t *testing.T) {
	over := func(h *harness) string {
		d := h.m.placeDetail(h.m.placeLayout())
		said := ""
		for _, l := range d.lines {
			said += strings.TrimSpace(ansi.Strip(l.text)) + " "
		}
		return said
	}
	for _, width := range []int{200, 120, 80} {
		well, _ := themesHarness(t, `{}`, nil)
		h, path := themesHarness(t, `{}`, nil)
		writeSettings(t, path, `{`)
		h.m.reloadSettings(false)
		tight := 0
		for rows := 50; rows >= 14; rows-- {
			well.resize(width, rows)
			h.m.settingsPage.said = ""
			h.resize(width, rows)
			if h.m.settingsPage.broken == nil {
				t.Fatal("the page doesn't know the file can't be read")
			}
			if !well.m.themes.fits {
				continue // nor would it with nothing wrong
			}
			if !h.m.themes.fits {
				t.Errorf("%dx%d: the list doesn't fit under %s", width, rows, over(h))
				continue
			}
			tight = rows
			if said := over(h); !strings.Contains(said, "it stops before its end.") {
				t.Errorf("%dx%d: it doesn't say what's wrong: %s", width, rows, said)
			}
			// The same with why a save failed under it, however long that is.
			h.m.settingsPage.said = "Couldn't save settings.json: " + strings.Repeat("a long reason ", 30)
			h.resize(width, rows)
			if said := over(h); !h.m.themes.fits || !strings.Contains(said, "Couldn't save settings.json") {
				t.Errorf("%dx%d: after a save that failed the list fits: %v, over it: %s", width, rows, h.m.themes.fits, said)
			}
		}
		if tight == 0 || tight == 50 {
			t.Errorf("%d wide: the smallest the list fitted was %d", width, tight)
		}
	}
}

// A held arrow through every theme draws only when the last drawing's time
// has passed, and works no theme out.
func TestHoldingAnArrowQueuesNothing(t *testing.T) {
	r := pacedWindowRun(t, 40*time.Millisecond)
	m := r.p.window.model()
	m.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	m.openThemes()
	r.view()
	r.wait(time.Second)
	r.drawn = nil
	n := len(m.themes.all)
	m.themes.sel = 0
	for range n * 3 { // as keys that came while a drawing was made
		r.send(key("down"))
	}
	if got := len(r.drawn); got > 2 {
		t.Errorf("%d keys at once made %d drawings", n*3, got)
	}
	r.wait(time.Second)
	if got := len(r.drawn); got > 3 {
		t.Errorf("and %d in all", got)
	}
	if last := m.themes.all[n-1]; m.themes.sel != n-1 || m.theme != last.Theme || !r.shows("light") {
		t.Errorf("stopped on %d of %d", m.themes.sel, n)
	}

	// 30 a second, each drawing longer than the gap.
	m.themes.sel, r.drawn = 0, nil
	from := r.at
	for range 60 {
		r.send(key("down"))
		r.wait(33 * time.Millisecond)
	}
	if took := r.at.Sub(from); float64(len(r.drawn))*0.04 > took.Seconds()*0.75 {
		t.Errorf("%d drawings in %s", len(r.drawn), took)
	}

	i := 0
	made := testing.AllocsPerRun(50, func() {
		if i++; i%2 == 0 {
			m.themesKey("up", "")
		} else {
			m.themesKey("down", "")
		}
	})
	if made > 20 {
		t.Errorf("a move makes %v allocations: it should only swap the colours", made)
	}
}

// A side view's text is drawn again once a preview has stayed, not for each
// theme passed.
func TestASideViewFollowsAPreviewThatStays(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", "# Heading\n\nSome `code` here", 1)
	h.m.View()
	h.m.openThemes()
	st := h.m.openSide()
	was := st.doc
	h.toTheme("nord")
	h.m.View()
	if st.doc != was {
		t.Error("drawn again while moving")
	}
	h.update(themeSettledMsg{h.m.themes.moves - 1})
	if st.doc != was {
		t.Error("an old preview counted")
	}
	h.update(themeSettledMsg{h.m.themes.moves})
	h.m.View()
	if st.doc == was {
		t.Error("it kept the old colours")
	}
	settled := st.doc
	h.press("esc")
	h.m.View()
	if st.doc == settled {
		t.Error("esc left it in the preview's colours")
	}
}

func TestChangingAColourMakesACopyNamedByYou(t *testing.T) {
	h, path := themesHarness(t, `{"theme":"dark"}`, nil)
	h.toTheme("nord")
	h.press("c")
	nord := h.m.theme
	if box := h.themeBox(); !strings.Contains(box, "Your copy of Nord") || !strings.Contains(box, "Needs you") || strings.Contains(box, "needsYou") {
		t.Fatalf("\n%s", box)
	}
	h.press("down", "down", "right", "right")
	if h.m.theme == nord || h.m.theme.Focus == nord.Focus || h.m.theme.Open == nord.Open || h.m.theme.Border != nord.Border {
		t.Error("the accent, and what's made from it, didn't change alone")
	}
	if got := filesIn(t, path); len(got) != 1 {
		t.Errorf("wrote %v before it was saved", got)
	}
	h.press("enter")
	for range 8 {
		h.press("backspace")
	}
	h.typed("ffcc00")
	h.press("enter")
	if theme.Keys(h.m.theme)["accent"] != "#ffcc00" {
		t.Errorf("typed #ffcc00 and it's %s", theme.Keys(h.m.theme)["accent"])
	}
	shown := h.m.theme
	h.press("s")
	if !strings.Contains(h.themeBox(), "My Nord") {
		t.Fatalf("no name to accept:\n%s", h.themeBox())
	}
	h.press("enter")
	if h.m.theme != shown || h.m.look.id != "my-nord" || fileValue(t, path, "theme") != `"my-nord"` {
		t.Errorf("the window has %q", h.m.look.id)
	}
	got := filesIn(t, path)["my-nord.json"]
	if !strings.Contains(got, `"extends": "nord"`) || strings.Count(got, "#") != 1 {
		t.Errorf("wrote %s", got)
	}
	if p := h.m.themes; p == nil || p.all[p.sel].ID != "my-nord" || !strings.Contains(h.themeBox(), "✓ My Nord") {
		t.Errorf("the list isn't on it:\n%s", h.themeBox())
	}
	// Changing it again writes the same file.
	h.press("c", "down", "down", "tab", "left", "left", "s")
	if len(filesIn(t, path)) != 2 || filesIn(t, path)["my-nord.json"] == got {
		t.Errorf("%v", filesIn(t, path))
	}
	if n := len(theme.Files("").List()); n != len(h.m.themes.all)-1 {
		t.Errorf("%d themes with %d shipped", len(h.m.themes.all), n)
	}
}

func TestEscAsksBeforeDroppingColours(t *testing.T) {
	h, path := themesHarness(t, `{"theme":"nord"}`, nil)
	nord := h.m.theme
	h.press("c", "down", "right")
	h.press("esc")
	if h.m.themes.edit == nil || !strings.Contains(h.themeBox(), "aren't saved") {
		t.Fatalf("dropped them at once:\n%s", h.themeBox())
	}
	h.press("esc")
	if h.m.themes == nil || h.m.themes.edit != nil || h.m.theme != nord {
		t.Error("the second esc didn't go back to the list and to Nord")
	}
	h.press("c", "esc")
	if h.m.themes.edit != nil {
		t.Error("asked with nothing changed")
	}
	if len(filesIn(t, path)) != 1 {
		t.Error("wrote something")
	}
}

func TestAlikeColoursAreSaidAndPutRight(t *testing.T) {
	h, _ := themesHarness(t, `{"theme":"nord"}`, nil)
	h.press("c")
	accent := h.m.themes.edit.draft.Colour("accent")
	h.press("down", "down", "down", "down", "down") // done
	h.update(tea.PasteMsg{Content: accent})
	if box := h.themeBox(); !strings.Contains(box, "! too alike") || !strings.Contains(box, "hard to tell") {
		t.Fatalf("\n%s", box)
	}
	h.press("f")
	if box := h.themeBox(); strings.Contains(box, "too alike") || !strings.Contains(box, "changed") {
		t.Errorf("not put right:\n%s", box)
	}
	// One that can't be read is shown readable, and can be made that.
	h.update(tea.PasteMsg{Content: "#303540"})
	drawn := h.m.themes.edit.drawn["done"]
	if box := h.themeBox(); drawn == "#303540" || !strings.Contains(box, "Shown as "+drawn) {
		t.Fatalf("drawn %s:\n%s", drawn, box)
	}
	h.update(tea.PasteMsg{Content: "not a colour"})
	if !strings.Contains(h.themeBox(), "isn't a colour") {
		t.Errorf("\n%s", h.themeBox())
	}
}

func TestCopyThenPasteInThePopUp(t *testing.T) {
	h, path := themesHarness(t, `{}`, map[string]string{"sea": `{"name":"Sea","extends":"nord","colours":{"accent":"#ffcc00"}}`})
	var copied string
	h.m.clipboard = func(s string) error { copied = s; return nil }
	h.toTheme("sea")
	sea := h.m.theme
	h.press("y")
	if !strings.Contains(copied, `"Sea"`) || !strings.Contains(h.themeBox(), "Copied Sea") {
		t.Fatalf("copied %q", copied)
	}
	before := filesIn(t, path)["sea.json"]
	h.update(tea.PasteMsg{Content: "Here:\r```\r" + strings.ReplaceAll(copied, "\n", "\r") + "```"})
	if box := h.themeBox(); h.m.theme != sea || !strings.Contains(box, "Sea 2") || !strings.Contains(box, "already a theme called") {
		t.Fatalf("\n%s", box)
	}
	if len(filesIn(t, path)) != 2 {
		t.Error("written before it was accepted")
	}
	h.press("enter")
	if h.m.look.id != "sea-2" || h.m.theme != sea || filesIn(t, path)["sea.json"] != before {
		t.Errorf("in use: %q", h.m.look.id)
	}
	// p reads the clipboard itself, and esc writes nothing.
	h.m.readClipboard = func() (string, error) { return copied, nil }
	h.update(h.press("p")())
	h.press("esc", "esc") // with vim keys the first only ends typing
	if h.m.themes == nil || h.m.themes.name != nil || len(filesIn(t, path)) != 3 {
		t.Errorf("esc from a paste: %v", filesIn(t, path))
	}
	h.m.readClipboard = func() (string, error) { return "", errors.New("no pbpaste") }
	h.update(h.press("p")())
	if !strings.Contains(h.themeBox(), "Couldn't read the clipboard") {
		t.Errorf("\n%s", h.themeBox())
	}
	h.update(tea.PasteMsg{Content: "{\n\"colours\": {\"background\": \"blue\"}}"})
	if box := h.themeBox(); !strings.Contains(box, "Line 2") || !strings.Contains(box, "isn't a colour") {
		t.Errorf("\n%s", box)
	}
}

func TestRenameAndDelete(t *testing.T) {
	h, path := themesHarness(t, `{"theme":"sea"}`, map[string]string{
		"sea":  `{"name":"Sea","extends":"nord"}`,
		"deep": `{"name":"Deep","extends":"sea"}`,
		"bad":  `{`,
	})
	h.toTheme("sea")
	h.press("r")
	h.typed("side")
	h.press("enter")
	if !strings.Contains(filesIn(t, path)["sea.json"], `"Seaside"`) || fileValue(t, path, "theme") != `"sea"` || !strings.Contains(h.themeBox(), "✓ Seaside") {
		t.Errorf("\n%s", h.themeBox())
	}
	h.press("r")
	h.typed(strings.Repeat("e", 40))
	h.press("enter")
	if h.m.themes.name == nil || !strings.Contains(h.themeBox(), "at most 40") || !strings.Contains(filesIn(t, path)["sea.json"], `"Seaside"`) {
		t.Errorf("a name that's too long:\n%s", h.themeBox())
	}
	h.press("esc", "esc")
	h.press("x")
	if h.m.themes.deleting || !strings.Contains(h.themeBox(), "Deep is made from") {
		t.Errorf("\n%s", h.themeBox())
	}
	h.toTheme("deep")
	h.press("x", "n")
	if _, there := filesIn(t, path)["deep.json"]; !there {
		t.Fatal("deleted without a yes")
	}
	h.press("x", "y")
	h.toTheme("sea")
	h.press("x", "y")
	if got := filesIn(t, path); len(got) != 2 || h.m.look.id != "nord" || h.m.theme != loaded(t, "nord") || fileValue(t, path, "theme") != `"nord"` {
		t.Errorf("deleting the one in use left %q, %v", h.m.look.id, got)
	}
	h.toTheme("bad")
	if box := h.themeBox(); !strings.Contains(box, "can't be read") || !strings.Contains(box, "bad.json line 1") || h.m.theme != loaded(t, "nord") {
		t.Errorf("\n%s", box)
	}
	h.press("enter", "c", "a", "r")
	if h.m.themes == nil || h.m.themes.edit != nil || h.m.themes.name != nil {
		t.Error("used one that can't be read")
	}
	h.press("x", "y")
	if len(filesIn(t, path)) != 1 {
		t.Error("couldn't delete it")
	}
	h.toTheme("nord")
	h.press("x", "y")
	if h.m.themes.deleting || !strings.Contains(h.themeBox(), "copy") && h.m.themes.said == "" {
		t.Error("offered to delete a shipped theme")
	}
}

func TestALightAndADarkTheme(t *testing.T) {
	h, path := themesHarness(t, `{"theme":"nord"}`, nil)
	h.toTheme("solarized-light")
	h.press("a")
	if got := strings.Join(strings.Fields(fileValue(t, path, "theme")), ""); got != `{"light":"solarized-light","dark":"nord"}` {
		t.Fatalf("wrote %s", got)
	}
	if h.m.theme != loaded(t, "solarized-light") || !strings.Contains(h.m.themes.said, "and Nord for when it's dark") {
		t.Errorf("\n%s", h.themeBox())
	}
	h.toTheme("dracula")
	h.press("a", "esc")
	if h.m.theme != loaded(t, "dracula") || !strings.Contains(fileValue(t, path, "theme"), "solarized-light") {
		t.Errorf("in use %q, %s", h.m.look.id, fileValue(t, path, "theme"))
	}
}

// Another window changing the theme isn't lost under a preview.
func TestSettingsArriveDuringAPreview(t *testing.T) {
	h, path := themesHarness(t, `{"theme":"nord"}`, nil)
	h.toTheme("dracula")
	writeSettings(t, path, `{"theme":"tokyo-night"}`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	if p := h.m.themes; h.m.theme != loaded(t, "dracula") || p.all[p.sel].ID != "dracula" {
		t.Error("the preview went")
	}
	h.press("esc")
	if h.m.theme != loaded(t, "tokyo-night") {
		t.Error("esc put back a theme that's no longer the one")
	}
}

// All of it with the mouse.
func TestThemesByMouse(t *testing.T) {
	for _, size := range [][2]int{{200, 50}, {80, 24}} {
		t.Run(strconv.Itoa(size[0]), func(t *testing.T) { themesByMouse(t, size[0], size[1]) })
	}
}

func themesByMouse(t *testing.T, w, height int) {
	h, path := themesHarness(t, `{}`, nil)
	h.resize(w, height)
	at := func(text string) (x, y int) {
		t.Helper()
		box, bx, by := h.themeRoom()
		for i, l := range strings.Split(ansi.Strip(box), "\n") {
			if c := columnOf(l, text); c >= 0 {
				return bx + c, by + i
			}
		}
		t.Fatalf("no %q in\n%s", text, h.themeBox())
		return 0, 0
	}
	bar := func(label string) {
		t.Helper()
		rows := h.view()
		h.m.barChanged = time.Time{}
		h.clicked(columnOf(ansi.Strip(rows[len(rows)-1]), label), len(rows)-1)
	}
	h.clicked(at("Nord"))
	if h.m.theme != loaded(t, "nord") || h.m.themes == nil {
		t.Fatal("a click didn't show Nord")
	}
	if !strings.Contains(h.plain(), "esc keep Dark") {
		t.Errorf("nothing says esc keeps the one in use:\n%s", h.plain())
	}
	bar("colours")
	if h.m.themes.edit == nil {
		t.Fatalf("the bar's button did nothing:\n%s", h.plain())
	}
	h.clicked(at("Working"))
	x, y := at("Hue")
	h.clicked(x+dialLabelW+3, y)
	if e := h.m.themes.edit; e.key() != "working" || !e.draft.Changed("working") {
		t.Error("clicking the dial changed nothing")
	}
	bar("save")
	bar("save")
	if h.m.look.id != "my-nord" {
		t.Fatalf("saved %q\n%s", h.m.look.id, h.plain())
	}
	was := h.m.themes.sel
	_, bx, by := h.themeRoom()
	h.update(tea.MouseWheelMsg{X: bx + 3, Y: by + 3, Button: tea.MouseWheelDown})
	if h.m.themes.sel != was+1 {
		t.Error("the wheel didn't move")
	}
	if x, y := at("Dracula"); !h.point(x, y) || h.lit() != "Dracula" {
		t.Errorf("lit %q", h.lit())
	}
	h.clicked(0, 5)
	if h.m.themes != nil || h.m.look.id != "my-nord" || h.m.theme != loadedFrom(t, path, "my-nord") {
		t.Error("a click outside didn't close it")
	}
}

func loadedFrom(t *testing.T, path, id string) theme.Theme {
	t.Helper()
	r, err := theme.Load(filepath.Dir(path), id)
	if err != nil {
		t.Fatal(err)
	}
	return r.Theme
}

// It fits its room at each size and stage.
func TestThemesFits(t *testing.T) {
	for _, size := range [][2]int{{200, 50}, {120, 30}, {80, 24}} {
		h, _ := themesHarness(t, `{}`, map[string]string{"long": `{"name":"A very long name for a theme indeed","extends":"nord"}`})
		h.resize(size[0], size[1])
		for _, keys := range [][]string{nil, {"end"}, {"home", "c"}, {"down", "right", "s"}} {
			h.press(keys...)
			box, x, y := h.themeRoom()
			if box == "" {
				t.Fatalf("%v: nothing drawn", size)
			}
			lines := strings.Split(box, "\n")
			for _, l := range lines {
				if room := h.m.themesRoomAt(); ansi.StringWidth(l) > room.W || len(lines) > room.H {
					t.Fatalf("%v %v: more than the room\n%s", size, keys, ansi.Strip(box))
				}
			}
			if x < 0 || x+ansi.StringWidth(lines[0]) > size[0] || y+len(lines) >= size[1] {
				t.Errorf("%v %v: %d rows from %d, %d", size, keys, len(lines), x, y)
			}
			if h.m.themes.edit == nil && h.m.themes.name == nil && !strings.Contains(ansi.Strip(box), h.m.themes.all[h.m.themes.sel].Name[:4]) {
				t.Errorf("%v %v: the selected one is out of view", size, keys)
			}
		}
	}
}

// With more themes than fit, the rule under them says how many are where.
func TestThemesSaysThereAreMore(t *testing.T) {
	h, _ := themesHarness(t, `{}`, nil)
	h.resize(200, 50)
	if box := h.themeBox(); strings.Contains(box, "more ") {
		t.Errorf("they all fit:\n%s", box)
	}
	h.resize(80, 24)
	h.press("home")
	if box := h.themeBox(); !strings.Contains(box, "↓ ") || strings.Contains(box, "↑ ") {
		t.Errorf("at the top:\n%s", box)
	}
	h.press("end")
	if box := h.themeBox(); !strings.Contains(box, "↑ ") || strings.Contains(box, "↓ ") {
		t.Errorf("at the end:\n%s", box)
	}
}

// The key, the palette and the row all lead to the same list.
func TestThemesFromThePaletteAndSettings(t *testing.T) {
	h, _ := themeHarness(t, `{}`)
	h.palettePick("theme")
	if !h.m.themesUp() || h.m.settingsPage.group != "Look" {
		t.Fatalf("typing theme in the palette left\n%s", h.plain())
	}
	h.press("esc")
	h.m.CloseFloat()
	h.press("ctrl+b", ",")
	goToRow(t, h, "Theme")
	h.press("enter")
	if !h.m.themesUp() {
		t.Fatalf("enter on the row left\n%s", h.plain())
	}
	h.toTheme("nord")
	h.press("enter", "esc")
	if !h.m.placeShowing() || h.m.themes != nil || !strings.Contains(pageRow(t, h, "Theme"), "Nord") {
		t.Errorf("back in %s", h.plain())
	}
}

// However it's left, the window goes back to the theme in use, and colours
// that aren't saved are there when it's opened again.
func TestEachWayOutOfAPreview(t *testing.T) {
	for name, leave := range map[string]func(h *harness){
		"its key":       func(h *harness) { h.press("ctrl+shift+,") },
		"outside":       func(h *harness) { h.clicked(0, h.m.h-3) },
		"another tab":   func(h *harness) { h.m.openScope().show(h.m, h.m.openScope().tabs(h.m)[0].Name); h.m.Update(nil) },
		"the palette":   func(h *harness) { h.press("ctrl+b", "p") },
		"the overview":  func(h *harness) { h.press("ctrl+b", "w") },
		"another float": func(h *harness) { h.press("ctrl+b", "?") },
	} {
		for _, edit := range []bool{false, true} {
			h, path := themesHarness(t, `{}`, nil)
			h.resize(160, 45)
			was := h.m.themes.base
			h.toTheme("nord")
			made := ""
			if edit {
				h.press("c", "down", "down", "right")
				made = h.m.themes.edit.draft.Colour("accent")
			}
			leave(h)
			if h.m.placeShowing() {
				t.Fatalf("%s: still there", name)
			}
			if h.m.theme != was {
				t.Errorf("%s, changing colours %v: the window kept the preview", name, edit)
			}
			if h.m.CloseFloat(); h.m.shell.float != nil {
				h.m.CloseFloat()
			}
			h.m.Update(nil)
			h.m.openThemes()
			if edit && (h.m.themes.edit == nil || h.m.themes.edit.draft.Colour("accent") != made || h.m.theme == was) {
				t.Errorf("%s: the colours went", name)
			}
			if !edit && (h.m.theme != was || h.m.themes.edit != nil) {
				t.Errorf("%s: it didn't open on the theme in use", name)
			}
			if len(filesIn(t, path)) != 1 {
				t.Errorf("%s: wrote something", name)
			}
		}
	}
}

// Going to another setting asks once, and the second time lets them go.
func TestAnotherSettingAsksAboutColours(t *testing.T) {
	h, _ := themesHarness(t, `{}`, nil)
	h.resize(160, 45)
	was := h.m.themes.base
	h.toTheme("nord")
	h.press("c", "down", "down", "right")
	clickOn(t, h, "Time format", 2)
	if h.m.themes == nil || h.m.themes.edit == nil || !strings.Contains(h.plain(), "isn't saved") {
		t.Fatalf("it didn't ask:\n%s", h.plain())
	}
	clickOn(t, h, "Time format", 2)
	if h.m.themes != nil || h.m.theme != was {
		t.Error("it's still there after the second time")
	}
}

// Space moves the settings aside, and the list goes on working from the strip.
func TestTheListFromTheStrip(t *testing.T) {
	h, path := themesHarness(t, `{}`, nil)
	h.toTheme("nord")
	h.press("space")
	if !h.m.settingsPage.aside || !strings.Contains(h.plain(), "◉ Nord") {
		t.Fatalf("\n%s", h.plain())
	}
	h.press("down")
	p := h.m.themes
	if h.m.theme != p.all[p.sel].Theme || p.all[p.sel].ID == "nord" {
		t.Error("down didn't try the next")
	}
	h.press("up", "c", "right")
	if !h.m.settingsPage.aside || p.edit == nil || !p.edit.draft.Changed("background") {
		t.Errorf("the colours can't be changed from the strip:\n%s", h.plain())
	}
	h.press("esc")
	if h.m.settingsPage.aside || !strings.Contains(h.themeBox(), "aren't saved") {
		t.Errorf("esc didn't ask in the room:\n%s", h.plain())
	}
	h.press("esc", "space", "enter")
	if fileValue(t, path, "theme") != `"nord"` {
		t.Error("enter didn't keep it")
	}
	h.press("esc")
	if h.m.settingsPage.aside || !h.m.themesUp() {
		t.Error("esc didn't bring the settings back")
	}
}

// Too small a window shows the theme in use and takes no keys but esc: nothing
// is on the screen to say what they'd do.
func TestThemesInAWindowTooSmall(t *testing.T) {
	h, path := themesHarness(t, `{}`, map[string]string{"mine": `{"extends":"nord"}`})
	was := h.m.theme
	h.toTheme("mine")
	h.resize(80, 12)
	if h.m.theme != was {
		t.Error("the preview stayed with nothing showing it's one")
	}
	h.press("x", "y", "enter", "a")
	if len(filesIn(t, path)) != 2 || h.m.look.id != "dark" {
		t.Error("a key did something out of sight")
	}
	if !strings.Contains(h.plain(), "too small") {
		t.Errorf("nothing says why:\n%s", h.plain())
	}
	h.resize(200, 50)
	if h.m.theme != loaded(t, "nord") {
		t.Error("the preview didn't come back with the room for it")
	}
	h.resize(80, 12)
	h.press("esc")
	if h.m.themes != nil || h.m.theme != was {
		t.Error("esc didn't close it")
	}
}

// From one theme, a makes a pair that follows the computer, and says both of
// its themes, as one of them wasn't picked just now.
func TestAFromOneThemeMakesAPair(t *testing.T) {
	h, path := themesHarness(t, `{"theme":"solarized-light"}`, nil)
	h.toTheme("light")
	h.press("a")
	if got := fileValue(t, path, "theme"); !strings.Contains(got, `"light"`) || !strings.Contains(got, `"dark"`) {
		t.Fatalf("the file has %s", got)
	}
	if said := h.m.themes.said; said != "Light is for when your computer is light, and Dark for when it's dark." {
		t.Error(said)
	}
	if h.m.look.id != "light" {
		t.Errorf("from a light theme it went to %s", h.m.look.id)
	}
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	if h.m.look.id != "dark" {
		t.Errorf("told the computer is dark, it shows %s", h.m.look.id)
	}
}

func TestSavingTheLightHalfDoesntSayItsInUse(t *testing.T) {
	h, _ := themesHarness(t, `{"theme":{"light":"mine","dark":"nord"}}`, map[string]string{"mine": `{"extends":"light"}`})
	h.toTheme("mine")
	h.press("c", "down", "down", "right", "s")
	if box := h.themeBox(); !strings.Contains(box, "Saved. It's for when") {
		t.Errorf("\n%s", box)
	}
	h.press("esc")
	if h.m.theme != loaded(t, "nord") {
		t.Error("the dark half isn't the one in use")
	}
}

func TestWhatsPastedInABoxIsOneCleanLine(t *testing.T) {
	h, _ := themesHarness(t, `{}`, map[string]string{"mine": `{"extends":"nord"}`})
	h.toTheme("mine")
	h.press("r")
	h.update(tea.PasteMsg{Content: "\x1b]8;;https://example.invalid\x07Sea\x1b]8;;\x07\nside" + strings.Repeat("x", 1<<20)})
	got := h.m.themes.name.input.Value()
	if len(got) > 300 || strings.ContainsAny(got, "\x1b\x07\n") {
		t.Errorf("%d bytes: %.80q", len(got), got)
	}
}

// The question goes when the settings come in: the theme it's about may have.
func TestAPendingDeleteDoesntMoveToAnotherTheme(t *testing.T) {
	h, path := themesHarness(t, `{}`, map[string]string{"aaa": `{"extends":"nord"}`, "bbb": `{"extends":"nord"}`})
	h.toTheme("aaa")
	h.press("x")
	os.Remove(filepath.Join(filepath.Dir(path), "themes", "aaa.json"))
	writeSettings(t, path, `{"theme":"tokyo-night"}`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	h.press("y")
	if got := filesIn(t, path); len(got) != 2 {
		t.Errorf("left with %v", got)
	}
}

// What was on the clipboard doesn't land in a box opened while it was read.
func TestAClipboardReadLateIsDropped(t *testing.T) {
	h, _ := themesHarness(t, `{}`, map[string]string{"mine": `{"extends":"nord"}`})
	h.m.readClipboard = func() (string, error) { return `{"extends":"dark"}`, nil }
	h.toTheme("mine")
	read, _ := h.m.themesKey("p", "p")
	late := read()
	h.press("r")
	was := h.m.themes.name.input.Value()
	h.update(late)
	if got := h.m.themes.name.input.Value(); got != was {
		t.Errorf("the name is now %q", got)
	}
}

// In a window too small to show them, unsaved changes go only when asked twice,
// and the mouse does nothing.
func TestTooSmallKeepsWhatIsntSaved(t *testing.T) {
	h, _ := themesHarness(t, `{}`, nil)
	h.toTheme("nord")
	h.press("c", "down", "down", "right")
	made := h.m.themes.edit.draft.Colour("accent")
	h.resize(80, 12)
	h.clicked(h.m.w/2, h.m.h/2)
	h.clicked(h.m.w/2, h.m.h/2)
	h.wheelThemes()
	h.press("esc")
	if h.m.themes == nil || h.m.themes.edit == nil {
		t.Fatal("the change went unasked")
	}
	if !strings.Contains(h.plain(), "again to leave without it") {
		t.Errorf("nothing says so:\n%s", h.plain())
	}
	h.resize(200, 50)
	if got := h.m.themes.edit.draft.Colour("accent"); got != made || !strings.Contains(h.themeBox(), made) {
		t.Errorf("came back with %s, not %s", got, made)
	}
	h.resize(80, 12)
	h.press("esc", "esc")
	if h.m.themes != nil {
		t.Error("esc twice didn't close it")
	}

	h.resize(200, 50)
	h.m.openThemes()
	h.toTheme("nord")
	sel := h.m.themes.sel
	h.resize(80, 12)
	h.wheelThemes()
	h.clicked(h.m.w/2, h.m.h/2)
	if h.m.themes == nil || h.m.themes.sel != sel {
		t.Error("the mouse did something to a list that isn't showing")
	}
}

func TestAPastedColourIsForTheOneSelectedThen(t *testing.T) {
	h, _ := themesHarness(t, `{}`, nil)
	h.toTheme("nord")
	h.m.readClipboard = func() (string, error) { return "#ffcc00", nil }
	h.press("c", "down", "down")
	read, _ := h.m.themesKey("ctrl+v", "")
	late := read()
	h.press("down")
	h.update(late)
	if h.m.themes.edit.draft.Changed("") {
		t.Error("it changed another colour")
	}
	h.press("up")
	read, _ = h.m.themesKey("ctrl+v", "")
	h.update(read())
	if got := h.m.themes.edit.draft.Colour("accent"); got != "#ffcc00" {
		t.Errorf("the accent is %s", got)
	}
}

func TestPastingInANameKeepsTheSpaceBeforeIt(t *testing.T) {
	h, _ := themesHarness(t, `{}`, map[string]string{"mine": `{"name":"My","extends":"nord"}`})
	h.toTheme("mine")
	h.press("r")
	h.update(tea.PasteMsg{Content: " Blue"})
	if got := h.m.themes.name.input.Value(); got != "My Blue" {
		t.Errorf("got %q", got)
	}
}

// A click that answers nothing takes the question away, so a key pressed after
// it isn't its answer. The wheel leaves it showing, on the theme it's about.
func TestAClickTakesTheThemesQuestionAway(t *testing.T) {
	h, path := themesHarness(t, `{}`, map[string]string{"mine": `{"extends":"nord"}`, "other": `{"extends":"nord"}`})
	inside := func(row int) {
		_, x, y := h.themeRoom()
		h.clicked(x+4, y+1+row)
	}
	h.toTheme("mine")
	h.press("x")
	sel := h.m.themes.sel
	h.wheelThemes()
	if h.m.themes.sel != sel || !strings.Contains(h.themeBox(), "Delete") {
		t.Error("the wheel moved off the theme it asks about")
	}
	inside(2)
	h.press("y")
	if len(filesIn(t, path)) != 3 {
		t.Error("deleted with no question showing")
	}

	h.toTheme("mine")
	h.press("c", "down", "down", "right", "esc")
	if !h.m.themes.edit.leaving {
		t.Fatal("it didn't ask")
	}
	inside(0)
	h.press("esc")
	if h.m.themes.edit == nil || !strings.Contains(h.themeBox(), "aren't saved") {
		t.Error("the changes went with no question showing")
	}
}

// The list for light mode ticks the light theme, and the one for dark the dark.
func TestOnlyTheThemeOfThatModeIsTicked(t *testing.T) {
	h, _ := themeHarness(t, `{"theme":{"light":"nord","dark":"dracula"}}`)
	wide(h)
	h.press("ctrl+b", ",")
	for key, want := range map[string]string{lightKey: "✓ Nord", darkKey: "✓ Dracula"} {
		goToRow(t, h, map[string]string{lightKey: "Theme in light mode", darkKey: "Theme in dark mode"}[key])
		h.press("enter")
		if h.m.themes == nil || h.m.themes.key != key {
			t.Fatalf("%s's list didn't open", key)
		}
		if box := strings.Replace(h.themeBox(), "✓ done", "", 1); strings.Count(box, "✓") != 1 || !strings.Contains(box, want) {
			t.Errorf("%s ticks:\n%s", key, box)
		}
		h.press("esc")
	}
}
