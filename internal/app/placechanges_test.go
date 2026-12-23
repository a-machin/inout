package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
)

func wide(h *harness) { h.update(tea.WindowSizeMsg{Width: 160, Height: 45}) }

// Undo steps back through every group, newest first, and says what it did.
func TestUndoStepsBackThroughTheGroups(t *testing.T) {
	h, path := settingsPageHarness(t, `{"motion": "off"}`)
	wide(h)
	goToRow(t, h, "Animation")
	h.press("left") // off to on
	goToRow(t, h, "Notification sound")
	h.press("right")
	goToRow(t, h, "Wait before the shortcut list")
	h.press("right")
	text := pageText(t, h)
	wantSaid(t, "the last line", text, "Last changed: Wait before the shortcut list, 300 milliseconds → 400 milliseconds, just now", "Undo", "All 3 changes")
	wantSaid(t, "beside it", foot(t, h), "Before", "300 milliseconds")
	h.press("ctrl+z")
	if v := fileValue(t, path, "keyPopup.delayMs"); v != "" {
		t.Errorf("the first undo left %s", v)
	}
	wantSaid(t, "then", pageText(t, h), "Undid Wait before the shortcut list: 300 milliseconds again", "Undo Notification sound")
	h.press("ctrl+z")
	if v := fileValue(t, path, "notifications.sound"); v != "" {
		t.Errorf("the second left %s", v)
	}
	clickOn(t, h, "Undo Animation", 1)
	if v := fileValue(t, path, "motion"); v != `"off"` || h.m.set.Motion != "off" {
		t.Errorf("the third, by a click, left %s, and the window has %s", v, h.m.set.Motion)
	}
	h.press("ctrl+z")
	wantSaid(t, "with none left", pageText(t, h), "There's nothing to undo.")
}

// Several keys before the first save is back still undo the latest.
func TestUndoWaitsForWhatIsBeingSaved(t *testing.T) {
	w := realHarness(t, `{}`)
	w.does(keys.Settings)
	w.settle()
	goToRow(t, w.harness, "Notification sound")
	w.keys("right")
	goToRow(t, w.harness, "Animation")
	w.keys("right", "ctrl+z")
	w.settle()
	if v := fileValue(t, w.path, "motion"); v != "" {
		t.Errorf("the latest is still %s", v)
	}
	if v := fileValue(t, w.path, "notifications.sound"); v == "" {
		t.Error("the one before it was undone")
	}
}

// A setting changed again since is left alone, and undo goes on to the next.
func TestUndoRefused(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	wide(h)
	goToRow(t, h, "Animation")
	h.press("right")
	goToRow(t, h, "Notification sound")
	h.press("right")
	writeSettings(t, path, strings.Replace(readText(t, path), "Basso", "Frog", 1))
	h.press("ctrl+z")
	if v := fileValue(t, path, "notifications.sound"); v != `"Frog"` {
		t.Errorf("it left %s", v)
	}
	if s := h.m.set.Notifications.Sound; s != "Frog" {
		t.Errorf("the window has %s", s)
	}
	wantSaid(t, "it", pageText(t, h), "Couldn't undo Notification sound: it has been changed since, in its file", "Undo Animation")
	h.press("ctrl+z")
	if v := fileValue(t, path, "motion"); v != "" {
		t.Errorf("the next left %s", v)
	}
}

// One that's saved and can't be noted stays saved, and says so.
func TestSavedButNotUndoable(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	h.m.settingSaved(errors.Join(settingslog.ErrNotNoted, os.ErrPermission))
	if p := h.m.settingsPage; !p.kept || !strings.HasPrefix(p.said, "Saved, but it can't be undone") {
		t.Errorf("it says %q", p.said)
	}
	h.srv.last(t, protocol.TypeSettingsChanged)
	// A folder where the list should be: it can't be written.
	log := filepath.Join(t.TempDir(), "changes.jsonl")
	if err := os.Mkdir(log, 0o755); err != nil {
		t.Fatal(err)
	}
	h.m.settingsLog = log
	goToRow(t, h, "Animation")
	h.press("right")
	if v := fileValue(t, path, "motion"); v != `"on"` || h.m.set.Motion != "on" {
		t.Errorf("with a list that can't be written it's saved as %s, and the window has %s", v, h.m.set.Motion)
	}
	wantSaid(t, "it", h.m.settingsPage.said, "Saved, but it can't be undone")
}

// Changed has what changed, each to undo by itself, and the setting it was.
func TestChangedHasWhatChanged(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	wide(h)
	for _, label := range []string{"Animation", "Notification sound", "Vim keys", "Time format", "Projects column", "Mouse wheel speed"} {
		goToRow(t, h, label)
		h.press("right")
	}
	h.m.placeGroup(groupChanged)
	text := pageText(t, h)
	wantSaid(t, "Changed", text, "WHAT CHANGED, LATEST FIRST", "2 older ones ›", "just now", "DIFFERENT FROM THE DEFAULT", "Put everything back")
	clickOn(t, h, "older ones", 1)
	if strings.Contains(pageText(t, h), "older ones") {
		t.Error("the older ones didn't show")
	}
	p := h.m.settingsPage
	for _, c := range p.moves {
		if c.Name == "notifications.sound" {
			h.m.placeSelect("/(change)" + c.ID + "/")
		}
	}
	wantSaid(t, "one of them", foot(t, h), "no sound → Basso", "You, just now", "Undo this one", "Go to the setting")
	h.press("enter", "enter")
	if v := fileValue(t, path, "notifications.sound"); v != "" {
		t.Errorf("undoing that one left %s", v)
	}
	if v := fileValue(t, path, "clock"); v != `"12h"` {
		t.Errorf("a later one went too: %s", v)
	}
	h.press("enter", "g")
	if r := h.m.placeNow(); r.key != "notifications.sound" || p.group != "Notifications" {
		t.Errorf("g went to %s in %s", r.key, p.group)
	}
}

// All of them go back as one change, which one undo brings back.
func TestPuttingEverythingBack(t *testing.T) {
	const file = `{"motion": "off", "notifications": {"sound": "Frog"}, "keys": {"new-tab": "ctrl+n"}, "plugins": {"garden": {"beds": 3}}}`
	h, path := settingsPageHarness(t, file)
	wide(h)
	h.m.placeGroup(groupChanged)
	h.m.placeSelect("/" + resetKey + "/")
	h.press("enter")
	if fileValue(t, path, "motion") == "" {
		t.Fatal("one enter did it without asking")
	}
	h.press("enter")
	for _, name := range []string{"motion", "notifications.sound", "keys"} {
		if v := fileValue(t, path, name); v != "" {
			t.Errorf("%s is still %s", name, v)
		}
	}
	if v := fileValue(t, path, "plugins"); v == "" {
		t.Error("a plugin's own went")
	}
	h.press("ctrl+z")
	for name, want := range map[string]string{"motion": `"off"`, "notifications.sound": `"Frog"`, "keys": `{"new-tab":"ctrl+n"}`} {
		if v := fileValue(t, path, name); v != want {
			t.Errorf("%s came back as %s", name, v)
		}
	}
}

// A project's is undone by the server, and says whose it was.
func TestUndoOfAProjects(t *testing.T) {
	h := projectPage(t, own("colour", "#7dcfff"))
	wide(h)
	log := h.m.settingsLog
	to, _ := settings.Raw("#7dcfff")
	c, err := settingslog.Record(log, settingslog.Change{Project: "p", By: "Main harness", Move: settings.Move{Name: "colour", To: to}})
	if err != nil {
		t.Fatal(err)
	}
	projectSays(t, h, "p", own("colour", "#7dcfff"))
	wantSaid(t, "the last line", pageText(t, h), "Last changed: Colour (", "no colour → ■ ")
	h.press("ctrl+z", "ctrl+z")
	asked := h.srv.last(t, protocol.TypeProjectSet)
	if asked.Undoes != c.ID || asked.Project != "p" {
		t.Fatalf("it asked %+v", asked)
	}
	h.server(protocol.Message{Type: protocol.TypeError, ID: asked.ID, Text: "colour has been changed since, by you"})
	wantSaid(t, "refused", pageText(t, h), "There's nothing to undo.") // what the second one found
	if p := h.m.settingsPage; len(p.refused) != 1 || p.asked != "" {
		t.Errorf("it would offer the same one again: %+v", p.refused)
	}
}

// In a small window the bottom bar says what changed, and how to undo it.
func TestASmallWindowSaysWhatChanged(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	goToRow(t, h, "Notification sound")
	h.press("right")
	wantSaid(t, "the bar", h.m.notice, "Notification sound: no sound → Basso · ^z undo")
	if strings.Contains(pageText(t, h), "Last changed") {
		t.Error("there's no room for the last line")
	}
	h.press("ctrl+z")
	if v := fileValue(t, path, "notifications.sound"); v != "" {
		t.Errorf("undo left %s", v)
	}
	wantSaid(t, "the bar then", h.m.notice, "Undid Notification sound")
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
