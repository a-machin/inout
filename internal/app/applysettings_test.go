package app

import (
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// settingsHarness is the toast harness on a settings file holding text,
// with the window's own settings read from it.
func settingsHarness(t *testing.T, text string) (*harness, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	writeSettings(t, path, text)
	h := startWith(t, Options{Settings: testSettings(t), SettingsFile: path}, 120, 30, slices.Clone(threeTabs))
	h.srv.take()
	return h, path
}

func writeSettings(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestReloadSettingsAppliesVimAndPrefix: a reload takes the new prefix and
// vim off at once, even in a list that was already open, and tells the
// server.
func TestReloadSettingsAppliesVimAndPrefix(t *testing.T) {
	h, path := settingsHarness(t, `{}`)
	h.press("ctrl+b", "H")
	if h.m.mode != modeTabHistory {
		t.Fatalf("prefix H left the window in mode %v", h.m.mode)
	}
	h.server(protocol.Message{Type: protocol.TypeClosedTabs, ID: closedAsk, Closed: closedList()})
	h.srv.take()

	writeSettings(t, path, `{"vim": false, "prefix": "ctrl+a"}`)
	if err := h.m.reloadSettings(true); err != nil {
		t.Fatal(err)
	}
	h.srv.last(t, protocol.TypeSettingsChanged)

	h.press("j")
	if h.m.tabHist.sel != 0 {
		t.Errorf("j moved the open list with vim off: on row %d", h.m.tabHist.sel)
	}
	h.press("down")
	if h.m.tabHist.sel != 1 {
		t.Errorf("down left the list on row %d", h.m.tabHist.sel)
	}
	h.press("esc")
	if h.m.mode != modeTab {
		t.Fatalf("esc left the window in mode %v", h.m.mode)
	}

	h.srv.take()
	h.press("ctrl+a", "t")
	if got := h.srv.last(t, protocol.TypeNew); got.Kind != "shell" {
		t.Errorf("ctrl+a t sent %+v", got)
	}
}

// TestSettingsChangedFromServerReloadsWithoutEcho: another window's save
// applies here, and this window sends nothing back.
func TestSettingsChangedFromServerReloadsWithoutEcho(t *testing.T) {
	h, path := settingsHarness(t, `{}`)
	if !h.m.set.Vim {
		t.Fatal("vim starts off")
	}
	writeSettings(t, path, `{"vim": false, "prefix": "ctrl+a"}`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	if h.m.set.Vim || h.m.keymap.Prefix() != "ctrl+a" {
		t.Errorf("not applied: vim %v, prefix %q", h.m.set.Vim, h.m.keymap.Prefix())
	}
	if sent := h.srv.take(); len(sent) != 0 {
		t.Errorf("sent %+v, want nothing", sent)
	}
}

// TestBrokenSettingsKeepsCurrent: a file that doesn't read leaves the
// window as it was, says why in the strip, and the server isn't told.
func TestBrokenSettingsKeepsCurrent(t *testing.T) {
	h, path := settingsHarness(t, `{}`)
	was := h.m.set
	writeSettings(t, path, `{"vim": false, nope`)
	if err := h.m.reloadSettings(true); err == nil {
		t.Fatal("no error from a broken file")
	}
	if h.m.set.Vim != was.Vim || h.m.set.Prefix != was.Prefix {
		t.Errorf("settings changed: %+v", h.m.set)
	}
	h.srv.none(t, protocol.TypeSettingsChanged)
	if !strings.Contains(h.plain(), "settings.json can't be read") {
		t.Errorf("the strip doesn't say so:\n%s", h.plain())
	}
	// The settings page's words, without the file's path, and how to get to e.
	if want := "settings.json can't be read: there's a mistake on line 1. Open Settings to fix it."; h.m.notice != want {
		t.Errorf("notice %q, want %q", h.m.notice, want)
	}

	// Fixing the file clears the notice.
	writeSettings(t, path, `{}`)
	if err := h.m.reloadSettings(true); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.plain(), "settings.json can't be read") {
		t.Errorf("the notice stayed:\n%s", h.plain())
	}
}

// TestReloadSettingsFromThePalette: "Reload settings" is in the palette and
// does the reload and the telling.
func TestReloadSettingsFromThePalette(t *testing.T) {
	h, path := settingsHarness(t, `{}`)
	writeSettings(t, path, `{"vim": false}`)
	h.press("ctrl+alt+p")
	typeText(h, "reload settings")
	rows := rowsOf(h)
	if i := indexOfRow(rows, "Reload settings"); i < 0 {
		t.Fatalf("no Reload settings row:\n%s", h.plain())
	}
	h.srv.take()
	h.press("enter")
	h.srv.last(t, protocol.TypeSettingsChanged)
	if h.m.set.Vim {
		t.Error("vim still on")
	}
}

// TestReloadSettingsResizesForLineNumbers: line numbers always on take
// columns from the tab, which the server hears about at once.
func TestReloadSettingsResizesForLineNumbers(t *testing.T) {
	h, path := settingsHarness(t, `{"lineNumbers": "off"}`)
	before := h.m.sentShown[0].Cols
	writeSettings(t, path, `{"lineNumbers": "always"}`)
	if err := h.m.reloadSettings(true); err != nil {
		t.Fatal(err)
	}
	if s := h.srv.last(t, protocol.TypeShow); len(s.Shown) == 0 || s.Shown[0].Cols >= before || s.Shown[0].Cols != before-h.m.shrink() {
		t.Errorf("sent %+v; the tab was %d columns and the line numbers take %d", s.Shown, before, h.m.shrink())
	}
}

// What's by a mistake in settings.json may be a password, so none of it is
// shown or logged: on the page, in the bar, in a toast or in the log.
func TestNothingFromABrokenFileIsShown(t *testing.T) {
	was := log.Writer()
	t.Cleanup(func() { log.SetOutput(was) })
	const token = `"token": "Qwerty-made-up-1"`
	for name, file := range map[string]string{
		"on the line":         "{\"plugins\": {\"tally\": {" + token + " oops}}}",
		"unquoted":            "{\"plugins\": {\"tally\": {\"token\": Qwerty-made-up-1}}}",
		"in the text":         "{\"plugins\": {\"tally\": {\"token\": \"Qwerty\\made-up-1\"}}}",
		"on the line before":  "{\"plugins\": {\"tally\": {" + token + ",\noops}}}",
		"on the line after":   "{\"plugins\": {\"tally\": {oops,\n" + token + "}}}",
		"a table that's text": "{\"plugins\": \"Qwerty-made-up-1\"}",
		"a plugin's own":      "{\"plugins\": {\"tally\": \"Qwerty-made-up-1\"}}",
		"in another table":    "{\"contextWindows\": \"Qwerty-made-up-1\"}",
	} {
		t.Run(name, func(t *testing.T) {
			var logged strings.Builder
			log.SetOutput(&logged)
			h, path := settingsPageHarness(t, `{}`)
			wide(h)
			writeSettings(t, path, file)
			_ = h.m.reloadSettings(true)
			seen := h.plain() + h.m.notice + foot(t, h)
			for _, g := range h.m.settingsPage.groups() {
				h.m.placeGroup(g)
				for _, l := range h.m.settingsPage.list {
					if l.row >= 0 {
						h.m.placeSelect(h.m.settingsPage.rows[l.row].id())
						seen += foot(t, h) + pageText(t, h)
					}
				}
			}
			h.m.CloseFloat()
			_ = h.m.reloadSettings(true)
			h.m.settingsAtStart()
			seen += h.plain() + h.m.notice + h.m.settingsSaid
			h.m.OpenScope(GlobalFloat, notesTab)
			seen += h.plain()
			for _, part := range []string{"Qwerty", "made-up", "oops", "invalid character"} {
				if at := strings.Index(seen, part); at >= 0 {
					t.Errorf("%s is shown: %q", part, seen[max(at-150, 0):min(at+60, len(seen))])
				}
				if strings.Contains(logged.String(), part) {
					t.Errorf("%s is logged: %s", part, logged.String())
				}
			}
		})
	}
}
