package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
)

// No row in Settings has a value that only says "none" or "-", or calls a list
// by its number: see "Names and values" in docs/design-guidelines.md.
func TestNoValueIsNone(t *testing.T) {
	h := projectPage(t, own("about", "Panes."))
	bad := regexp.MustCompile(`(?i)\bcolumns? [12]\b`)
	n := 0
	for _, r := range h.m.settingsPage.rows {
		if r.kind == rowChange {
			continue
		}
		n++
		if h.m.placeValue(r) == "" || r.item != "" && r.group == "Keys" {
			continue // the key itself can be -
		}
		for _, cell := range strings.Fields(strings.ReplaceAll(h.m.placeValue(r), " ", "\u00a0")) {
			if v := strings.TrimSpace(strings.ReplaceAll(cell, "\u00a0", " ")); v == "none" || v == "-" {
				t.Errorf("%s has the value %q", r.label, v)
			}
		}
		if bad.MatchString(r.label + " " + r.about + " " + h.m.placeValue(r)) {
			t.Errorf("%s names a list by its number: %q", r.label, r.about)
		}
	}
	if n < 100 {
		t.Errorf("only %d rows", n)
	}
}

// Every value is whole in the list at 160 columns, selected or not.
func TestValuesFitAt160(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"sleepAfterHours": 24, "lineNumbers": "copy", "harness": {"freshAfterMinutes": 240}}`)
	wide(h)
	w := h.m.placeLayout().list.W
	for _, r := range h.m.settingsPage.rows {
		if r.kind == rowChange || r.kind == rowText || r.kind == rowWords || r.kind == rowLong {
			continue // what's typed can be any length
		}
		h.m.settingsPage.sel = r.id()
		name, say := placeCells(r, h.m.placeListValue(r), w)
		if strings.Contains(name+say, "…") && !strings.Contains(r.label+h.m.placeListValue(r), "…") {
			t.Errorf("cut off in %d cells: %q %q", w, name, say)
		}
	}
}

// So is every value only a project has.
func TestAProjectsValuesFitAt160(t *testing.T) {
	h := projectPage(t, own("weekBudget", float64(85)))
	wide(h)
	w, seen := h.m.placeLayout().list.W, 0
	for _, r := range h.m.settingsPage.rows {
		if r.key != "weekBudget" && r.key != "weekBudgetStop" {
			continue
		}
		seen++
		h.m.settingsPage.sel = r.id()
		if name, say := placeCells(r, h.m.placeListValue(r), w); strings.Contains(name+say, "…") {
			t.Errorf("cut off in %d cells: %q %q", w, name, say)
		}
	}
	if seen != 2 {
		t.Errorf("%d rows", seen)
	}
}

func TestKeysSaysWhatTheSignsAre(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	for _, size := range []tea.WindowSizeMsg{{Width: 160, Height: 45}, {Width: 80, Height: 24}} {
		h.update(size)
		h.m.placeGroup("Keys")
		wantSaid(t, "the top of Keys", ansi.Strip(pageText(t, h)), "^ is ctrl, ⇧ shift, ⌥ ")
	}
	for os, want := range map[string]string{"darwin": "⌥ option, ⌘ cmd", "linux": "⌥ alt, ⌘ super"} {
		if got := keySigns(os); !strings.Contains(got, want) {
			t.Errorf("on %s it says %q", os, got)
		}
	}
}

// An action's old name finds it in the palette.
func TestOldNamesFindInThePalette(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	h.press("esc", "esc")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: builtinsOn(t)})
	for was, now := range map[string]string{"Toggle motion": "Animation on or off", "Go to column 2": "Go to the sessions list", "Improvements": "Weekly suggestions", "Notes picker": "All notes in this project", "asks": "Your quick questions", "Reload all tabs": "Update all tabs to the newest InOut",
		"Carry on at...": "Carry on stopped sessions later", "Set a usage budget": "Stop project at % of account usage",
		"Ask its closing questions": "Ask this session closing questions", "End this session's wait": "Tell this session to stop waiting", "Who is waiting for whom": "What sessions are waiting for"} {
		h.m.openPalette(false)
		typeText(h, was)
		found := false
		for _, it := range h.m.paletteResults() {
			found = found || strings.HasPrefix(it.label, now)
		}
		if !found {
			t.Errorf("%q doesn't find %q", was, now)
		}
		h.press("esc", "esc")
	}
}

// Undo after the theme in use was deleted says it has gone, writes nothing and
// goes on to the change before.
func TestUndoOfADeletedTheme(t *testing.T) {
	h, path := themesHarness(t, `{"theme":"sea"}`, map[string]string{"sea": `{"name":"Sea","extends":"nord"}`})
	wide(h)
	h.toTheme("sea")
	h.press("x", "y", "esc")
	if fileValue(t, path, "theme") != `"nord"` {
		t.Fatalf("the theme is %s", fileValue(t, path, "theme"))
	}
	was := readText(t, path)
	h.press("ctrl+z")
	if readText(t, path) != was || h.m.look.id != "nord" {
		t.Errorf("undo wrote %s and shows %s", readText(t, path), h.m.look.id)
	}
	wantSaid(t, "it", pageText(t, h), `the theme "sea" has been deleted, so Nord stays.`)
	h.press("ctrl+z")
	wantSaid(t, "again", pageText(t, h), "There's nothing to undo.")
}

// Undoing "put everything back" when a theme it took has been deleted since
// puts the other settings back and says which one stays.
func TestUndoOfEverythingWithADeletedTheme(t *testing.T) {
	for _, width := range []int{160, 80} {
		h, path := themesHarness(t, `{"theme":"sea","motion":"off","wheelLines":7}`, map[string]string{"sea": `{"name":"Sea","extends":"nord"}`})
		h.update(tea.WindowSizeMsg{Width: width, Height: 40})
		h.press("esc") // out of the list of themes
		var ms []settings.Move
		for _, name := range []string{"theme", "motion", "wheelLines"} {
			ms = append(ms, settings.Move{Name: name})
		}
		all, err := settingslog.Make(h.m.settingsFile, h.m.settingsLog, settingslog.Change{Move: ms[0], With: ms[1:]})
		if err != nil || len(all.With) != 2 {
			t.Fatal(all, err)
		}
		if err := os.Remove(filepath.Join(filepath.Dir(path), "themes", "sea.json")); err != nil {
			t.Fatal(err)
		}
		if err := h.m.reloadSettings(true); err != nil {
			t.Fatal(err)
		}
		h.press("ctrl+z")
		if !sameFile(t, path, `{"motion":"off","wheelLines":7}`) {
			t.Errorf("undo wrote %s", readText(t, path))
		}
		said := strings.Join(strings.Fields(h.plain()), " ")
		if want := `Undid all but Theme: "sea" has been deleted`; !strings.Contains(said, want) {
			t.Errorf("at %d wide it doesn't say %q:\n%s", width, want, h.plain())
		}
		// Undoing that undo takes back only what it put back.
		undo := h.m.settingsPage.moves[0]
		if undo.Undoes != all.ID {
			t.Fatalf("the last change is %+v", undo.Change)
		}
		h.m.placeUndo(undo.ID)
		h.press("down") // what it began is done with the next key
		if !sameFile(t, path, `{}`) {
			t.Errorf("redo wrote %s", readText(t, path))
		}
	}
}

// A second click where v was, a row off, answers nothing: the box has moved.
func TestADoubleClickOnSeeAllAnswersNothing(t *testing.T) {
	for _, by := range []int{-2, -1, 0, 1} {
		h, now := noteHarness(t)
		h.update(tea.WindowSizeMsg{Width: 44, Height: 24})
		q := askMsg("q1", true)
		q.Text, q.Whole = "It would do this.", "It would do this: made-up-word"
		h.server(q)
		*now = now.Add(2 * time.Second)
		lines := strings.Split(h.plain(), "\n")
		for y, l := range lines[:len(lines)-1] {
			if i := strings.Index(l, "see all of it"); i >= 0 {
				x := ansi.StringWidth(l[:i])
				h.clicked(x, y)
				*now = now.Add(200 * time.Millisecond)
				h.clicked(x, y+by)
				break
			}
		}
		if !strings.Contains(h.plain(), "made-up-word") {
			t.Errorf("%d rows off: it isn't all shown:\n%s", by, h.plain())
		}
		h.srv.none(t, protocol.TypeAsk)
	}
}

// A question with more to read has it as a button, which isn't an answer.
func TestAskShowsTheRestByMouse(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 160, Height: 45}, {Width: 80, Height: 24}, {Width: 44, Height: 24}} {
		h, now := noteHarness(t)
		h.update(size)
		q := askMsg("q1", true)
		q.Text, q.Whole = "It would do this.", "It would do this: made-up-word"
		h.server(q)
		*now = now.Add(2 * time.Second)
		clickAbove(t, h, "see all of it")
		if !strings.Contains(h.plain(), "made-up-word") {
			t.Errorf("at %d wide a click shows\n%s", size.Width, h.plain())
		}
		*now = now.Add(2 * time.Second)
		clickAbove(t, h, "see less")
		if strings.Contains(h.plain(), "made-up-word") {
			t.Errorf("at %d wide it's still there", size.Width)
		}
		h.srv.none(t, protocol.TypeAsk)
	}
}

// clickAbove clicks on text above the bottom bar.
func clickAbove(t *testing.T, h *harness, text string) {
	t.Helper()
	lines := strings.Split(h.plain(), "\n")
	for y, l := range lines[:len(lines)-1] {
		if i := strings.Index(l, text); i >= 0 {
			h.clicked(ansi.StringWidth(l[:i])+1, y)
			return
		}
	}
	t.Fatalf("no %q above the bar in\n%s", text, h.plain())
}
