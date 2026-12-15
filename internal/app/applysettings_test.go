package app

import (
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
	h, path := settingsHarness(t, `{"topBar": false}`)
	h.press("ctrl+b", "H")
	if h.m.mode != modeTabHistory {
		t.Fatalf("prefix H left the window in mode %v", h.m.mode)
	}
	h.server(protocol.Message{Type: protocol.TypeClosedTabs, ID: closedAsk, Closed: closedList()})
	h.srv.take()

	writeSettings(t, path, `{"topBar": false, "vim": false, "prefix": "ctrl+a"}`)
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

// TestReloadSettingsWidthResizes: a wider tab bar takes columns from the
// tab, which the server hears about at once.
func TestReloadSettingsWidthResizes(t *testing.T) {
	offScreen(t, "the tab bar")
	h, path := settingsHarness(t, `{"topBar": false}`)
	h.srv.take()
	before, _ := h.m.tabArea()

	writeSettings(t, path, `{"topBar": false, "tabBarWidth": 40}`)
	if err := h.m.reloadSettings(true); err != nil {
		t.Fatal(err)
	}
	sent := h.srv.take()
	var show *protocol.Message
	for i := range sent {
		if sent[i].Type == protocol.TypeShow {
			show = &sent[i]
		}
	}
	if show == nil || len(show.Shown) == 0 {
		t.Fatalf("no show sent: %+v", sent)
	}
	if want := before - 12; show.Shown[0].Cols >= before || show.Shown[0].Cols != want-h.m.shrink() {
		t.Errorf("the tab is %d columns, was %d, want %d", show.Shown[0].Cols, before, want-h.m.shrink())
	}
}

// TestSettingsChangedFromServerReloadsWithoutEcho: another window's save
// applies here, and this window sends nothing back.
func TestSettingsChangedFromServerReloadsWithoutEcho(t *testing.T) {
	h, path := settingsHarness(t, `{"topBar": false}`)
	if !h.m.set.Vim {
		t.Fatal("vim starts off")
	}
	writeSettings(t, path, `{"topBar": false, "vim": false, "prefix": "ctrl+a"}`)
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
	h, path := settingsHarness(t, `{"topBar": false}`)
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
	if want := "settings.json can't be read: invalid character 'n' looking for beginning of object key string. Settings then e to fix it"; h.m.notice != want {
		t.Errorf("notice %q, want %q", h.m.notice, want)
	}

	// Fixing the file clears the notice.
	writeSettings(t, path, `{"topBar": false}`)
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
	h, path := settingsHarness(t, `{"topBar": false}`)
	writeSettings(t, path, `{"topBar": false, "vim": false}`)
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

// TestTopBarOnHidesAFloatThatNoLongerFits: the top bar's row can leave a
// small window too short for the floating space, which then hides with the
// notice a resize would give.
func TestTopBarOnHidesAFloatThatNoLongerFits(t *testing.T) {
	offScreen(t, "the top bar")
	path := filepath.Join(t.TempDir(), "settings.json")
	writeSettings(t, path, `{"topBar": false}`)
	h := startWith(t, Options{Settings: testSettings(t), SettingsFile: path}, 40, 8, slices.Clone(threeTabs))
	openFloat(t, h)
	if !spaceShown(h) {
		t.Fatal("the float didn't open")
	}
	writeSettings(t, path, `{"topBar": true}`)
	if err := h.m.reloadSettings(true); err != nil {
		t.Fatal(err)
	}
	if spaceShown(h) {
		t.Fatalf("still shown with %d rows under the top bar", h.m.h)
	}
	if h.m.notice != "The window is too small for the floating space" || !strings.Contains(h.plain(), "too small") {
		t.Errorf("no notice:\n%s", h.plain())
	}
}
