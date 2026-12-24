package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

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
	wantSaid(t, "the last line", text, "Last changed: Wait before the shortcut list, 300 milliseconds → 400 milliseconds, just now", "Undo", "See all changes")
	if said := foot(t, h); !strings.Contains(said, "Default 300 milliseconds") || strings.Contains(said, "Before") {
		t.Errorf("what it was is its default, so that's said once: %q", said)
	}
	h.press("ctrl+z")
	if v := fileValue(t, path, "keyPopup.delayMs"); v != "" {
		t.Errorf("the first undo left %s", v)
	}
	wantSaid(t, "then", pageText(t, h), "Undid Wait before the shortcut list: 300 milliseconds again", "Also undo Notification sound")
	h.press("ctrl+z")
	if v := fileValue(t, path, "notifications.sound"); v != "" {
		t.Errorf("the second left %s", v)
	}
	clickOn(t, h, "Also undo Animation", 1)
	if v := fileValue(t, path, "motion"); v != `"off"` || h.m.set.Motion != "off" {
		t.Errorf("the third, by a click, left %s, and the window has %s", v, h.m.set.Motion)
	}
	h.press("ctrl+z")
	wantSaid(t, "with none left", pageText(t, h), "There's nothing to undo.")
}

// While a change is being saved nothing is undone, as it isn't known which is
// the latest, and nothing is kept to undo later.
func TestNoUndoWhileSaving(t *testing.T) {
	w := realHarness(t, `{}`)
	w.does(keys.Settings)
	w.settle()
	goToRow(t, w.harness, "Notification sound")
	w.keys("right")
	w.settle()
	goToRow(t, w.harness, "Mouse wheel speed")
	w.keys("right", "ctrl+z", "ctrl+z")
	if said := w.m.settingsPage.news + w.m.notice; !strings.Contains(said, "Still saving") {
		t.Errorf("it says %q", said)
	}
	w.keys("right")
	w.settle()
	if v := fileValue(t, w.path, "wheelLines"); v != "5" {
		t.Errorf("the wheel is at %q", v)
	}
	w.keys("ctrl+z")
	w.settle()
	if v := fileValue(t, w.path, "wheelLines"); v != "" {
		t.Errorf("then an undo left %q", v)
	}
	if v := fileValue(t, w.path, "notifications.sound"); v == "" {
		t.Error("the change before it went too")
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
	wantSaid(t, "it", pageText(t, h), "Couldn't undo Notification sound: it has been changed since, in its file", "Also undo Animation")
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
	wantSaid(t, "Changed", text, "WHAT CHANGED, LATEST FIRST", "2 older ones", "just now", "DIFFERENT FROM THE DEFAULT", "Put everything back")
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
	if r := h.m.rowNow(); r.key != "notifications.sound" || p.group != "Notifications" {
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
	wantSaid(t, "refused", pageText(t, h), "Couldn't undo Colour (", "it has been changed since, by you")
	if p := h.m.settingsPage; len(p.refused) != 1 || len(p.asks) != 0 {
		t.Errorf("it would offer the same one again: %+v", p.refused)
	}
}

// In a small window the bottom bar says what changed, and how to undo it.
func TestASmallWindowSaysWhatChanged(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	goToRow(t, h, "Notification sound")
	h.press("right")
	wantSaid(t, "the bar", h.m.notice, "Notification sound: Basso · ^z undo")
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

// A project's change that isn't answered yet is still waited for once the
// selection has moved on, and its answer doesn't touch what's there by then.
func TestAProjectsAnswerAfterMovingOn(t *testing.T) {
	h := projectPage(t, own("colour", "#7dcfff"))
	wide(h)
	goToRow(t, h, "Colour")
	h.press("right")
	first := h.srv.last(t, protocol.TypeProjectSet)
	goToRow(t, h, "What it's for")
	h.press("enter", "enter")
	h.typed("Beds")
	h.m.placeUndo("") // not before the colour's answer
	h.srv.none(t, protocol.TypeProjectSet)
	to, _ := settings.Raw("#88c0d0")
	c, err := settingslog.Record(h.m.settingsLog, settingslog.Change{Project: "p", Move: settings.Move{Name: "colour", To: to}})
	if err != nil {
		t.Fatal(err)
	}
	h.server(protocol.Message{Type: protocol.TypeProjectSet, ID: first.ID})
	h.m.placeUndo("")
	if u := h.srv.last(t, protocol.TypeProjectSet); u.Undoes != c.ID || u.Text != c.At.Format(time.RFC3339Nano) {
		t.Errorf("it then asked %+v", u)
	}
	if p := h.m.settingsPage; !p.typing() || p.typed() != "Beds" {
		t.Errorf("the box has %q", p.typed())
	}
	h.m.asksLost()
	if h.m.saving() || !strings.Contains(h.m.notice, "may not have been saved") {
		t.Errorf("with the server gone it still waits, saying %q", h.m.notice)
	}
}

// Another InOut being slow isn't about the change, so it's offered again.
func TestUndoAfterALock(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	wide(h)
	goToRow(t, h, "Animation")
	h.press("right")
	c, _ := h.m.settingsPage.toUndo()
	h.m.undone(c, settings.ErrLocked)
	wantSaid(t, "it", pageText(t, h), "Couldn't undo Animation: another InOut", "Also undo Animation")
	h.m.undone(c, settingslog.ErrUndone)
	if _, ok := h.m.settingsPage.toUndo(); ok {
		t.Error("one that can't be is offered again")
	}
	h.m.CloseFloat()
	h.press("ctrl+b", ",")
	if _, ok := h.m.settingsPage.toUndo(); !ok {
		t.Error("opened again, it isn't offered")
	}
}

// Opened again, letters find, whatever was gone into before.
func TestOpenedAgainLettersFind(t *testing.T) {
	h, path := settingsPageHarness(t, `{"motion": "off"}`)
	goToRow(t, h, "Animation")
	h.press("enter")
	h.m.CloseFloat()
	h.press("ctrl+b", ",")
	h.press("u")
	if v := fileValue(t, path, "motion"); v != `"off"` || h.m.settingsPage.inside {
		t.Errorf("a letter changed the setting to %q", v)
	}
}

// In Changed, one stepped to its default stays until it's left.
func TestBackAtItsDefaultInChanged(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"wheelLines": 4}`)
	h.m.placeGroup(groupChanged)
	h.m.placeSelect("/wheelLines/")
	h.press("enter", "h")
	p := h.m.settingsPage
	if r := h.m.rowNow(); r.key != "wheelLines" || r.changed || !p.inside {
		t.Fatalf("on %q, changed %v, inside %v", r.key, r.changed, p.inside)
	}
	h.press("l")
	if p.find.Value() != "" {
		t.Error("the next key typed")
	}
}

// Before is what it was, also after putting everything back.
func TestBeforeAfterPuttingEverythingBack(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Notification sound")
	h.press("right")
	h.m.placeReset()
	h.m.startWork()
	if b := h.m.settingsPage.before["/notifications.sound"]; b != "Basso" {
		t.Errorf("before is %q", b)
	}
}

// No window is too small to have Settings up in.
func TestSettingsInTheSmallestWindows(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	for w := 60; w > 10; w-- {
		for _, high := range []int{30, 12, 6} {
			h.update(tea.WindowSizeMsg{Width: w, Height: high})
			h.m.View()
			h.press("down")
			h.clicked(w/2, high/2)
		}
	}
}

// Pasting after the first esc is asked about as typing is.
func TestPasteIsAskedAbout(t *testing.T) {
	h := projectPage(t, own("about", "Panes"))
	goToRow(t, h, "What it's for")
	h.press("enter", "enter")
	h.typed(" and more")
	h.press("esc")
	h.update(tea.PasteMsg{Content: " pasted"})
	h.press("esc")
	if p := h.m.settingsPage; !p.typing() || !strings.HasSuffix(p.typed(), "pasted") {
		t.Error("the paste went")
	}
}

// A save on its way as the window goes is finished. An undo pressed before it
// was did nothing.
func TestLeavingWithASaveOnItsWay(t *testing.T) {
	w := realHarness(t, `{}`)
	w.m.later(fileWork{do: func() error { return settings.ErrLocked }})
	w.cmds = append(w.cmds, w.m.startWork())
	w.held() // written, and never heard of
	var said strings.Builder
	w.m.finishWork(&said)
	if !strings.Contains(said.String(), "wasn't saved") {
		t.Errorf("it said %q", said.String())
	}

	w = realHarness(t, `{}`)
	w.does(keys.Settings)
	w.settle()
	goToRow(t, w.harness, "Animation")
	w.keys("right", "ctrl+z")
	w.m.finishWork(&said)
	if v := fileValue(t, w.path, "motion"); v == "" {
		t.Error("the change wasn't saved")
	}
}

// An arrow pressed a few times is one change, undone in one go.
func TestStepsAreOneChange(t *testing.T) {
	h, path := settingsPageHarness(t, `{"motion": "off"}`)
	wide(h)
	goToRow(t, h, "Mouse wheel speed")
	h.press("right", "right", "right")
	p := h.m.settingsPage
	if len(p.moves) != 1 || p.moves[0].from != "3 lines a step" || p.moves[0].to != "6 lines a step" {
		t.Fatalf("the changes are %+v", p.moves)
	}
	h.press("ctrl+z")
	if v := fileValue(t, path, "wheelLines"); v != "" {
		t.Errorf("one undo left %s", v)
	}
	if len(p.moves) != 2 || !p.moves[1].Undone {
		t.Errorf("then they are %+v", p.moves)
	}
	if c, ok := p.toUndo(); ok {
		t.Errorf("it offers %+v", c)
	}
	h.m.placeUndo(p.moves[0].ID) // the undo itself
	h.m.startWork()
	if v := fileValue(t, path, "wheelLines"); v != "6" {
		t.Errorf("undoing the undo left %s", v)
	}
}

// One that another setting stops says so.
func TestASettingThatDoesNothingSaysWhy(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"notify": false, "improvements": {"enabled": false}}`)
	wide(h)
	for label, why := range map[string]string{
		"Notification sound":           "does nothing while \"Desktop notifications\" is off",
		"Time for weekly improvements": "does nothing while \"Weekly improvements\" is off",
	} {
		goToRow(t, h, label)
		wantSaid(t, label, foot(t, h), why)
	}
	goToRow(t, h, "Mouse wheel speed")
	if strings.Contains(foot(t, h), "does nothing") {
		t.Error("the wheel says it too")
	}
}

// Putting everything back goes to what it did, unless you've gone on.
func TestPuttingEverythingBackLeavesYouWhereYouWent(t *testing.T) {
	for _, on := range []bool{false, true} {
		w := realHarness(t, `{"motion": "off", "vim": false}`)
		w.does(keys.Settings)
		w.settle()
		goToRow(t, w.harness, "Mouse wheel speed")
		w.keys("right")
		w.settle()
		w.m.placeGroup(groupChanged)
		w.m.placeSelect(settingRow{key: resetKey}.id())
		w.keys("enter", "enter")
		if on {
			w.m.placeGroup("Look")
		}
		was := w.m.rowNow().id()
		w.settle()
		c, ok := w.m.settingsPage.moveOf(w.m.rowNow())
		if on && w.m.rowNow().id() != was {
			t.Errorf("it went from %s to %s", was, w.m.rowNow().id())
		}
		if !on && (!ok || len(c.With) != 2 || c.Undoes != "") {
			t.Errorf("it went to %s", w.m.rowNow().id())
		}
	}
}

// One refused as another was in its way is offered again once that's undone.
func TestARefusedUndoIsOfferedAgain(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	wide(h)
	other := func(name string, to any) settingslog.Change {
		t.Helper()
		v, _ := settings.Raw(to)
		c, err := settingslog.Make(h.m.settingsFile, h.m.settingsLog, settingslog.Change{By: "Helper", Move: settings.Move{Name: name, To: v}})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	gone, first, second := other("clock", "12h"), other("motion", "off"), other("motion", "on")
	_ = h.m.reloadSettings(true)
	p := h.m.settingsPage
	p.refused = []string{gone.ID, first.ID}
	h.press("ctrl+z") // the second of motion
	if c, ok := p.toUndo(); !ok || c.ID != first.ID || second.ID == first.ID {
		t.Errorf("next is %+v, %v", c, ok)
	}
	if !slices.Contains(p.refused, gone.ID) {
		t.Error("one it had nothing to do with is offered again")
	}
}

// A project's undo that failed for a reason that passes is offered again.
func TestAProjectsUndoThatMayWorkLater(t *testing.T) {
	c := placeMove{Change: settingslog.Change{Project: "p", Move: settings.Move{Name: "colour"}}}
	for why, want := range map[string]bool{
		"settings.json line 3: it isn't JSON InOut can read": true, "git didn't say, so try again": true, settings.ErrLocked.Error(): true, settingslog.ErrStepped.Error(): true,
		"colour has been changed since, by Helper": false, settingslog.ErrUndone.Error(): false, "that change isn't in the list any more": false,
		"/tmp/gone isn't in a git repo": false, "another project is called \"Tally\"": false,
	} {
		if got := passing(c, errors.New(why)); got != want {
			t.Errorf("%s: %v", why, got)
		}
	}
}

// What can't be undone, as its values weren't kept, isn't passed over quietly.
func TestTheLastLineNamesOneThatCantBeUndone(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	wide(h)
	p := h.m.settingsPage
	p.moves = []placeMove{
		{Change: settingslog.Change{ID: "b", Move: settings.Move{Name: "shell"}, Hidden: true}, label: "Program for a shell tab"},
		{Change: settingslog.Change{ID: "a", Move: settings.Move{Name: "motion"}}, label: "Animation", from: "on", to: "off"},
	}
	line, _ := h.m.placeLastLine(120)
	wantSaid(t, "the last line", ansi.Strip(line), "Program for a shell tab, which can't be undone", "Undo Animation")
}

// Undoing the undo of several settings says which way they went.
func TestUndoingTheUndoOfEverything(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"motion": "off", "vim": false}`)
	wide(h)
	h.m.placeReset()
	h.m.startWork()
	h.press("ctrl+z")
	p := h.m.settingsPage
	h.m.placeUndo(p.moves[0].ID)
	h.m.startWork()
	if len(p.moves) != 3 || p.moves[0].to != "how InOut comes" || p.moves[1].to != "yours" || p.moves[2].to != "how InOut comes" {
		t.Fatalf("%+v", p.moves)
	}
	if rows := h.m.changeRows(); rows[0].label != "Redid 2 settings" || rows[1].label != "Undid 2 settings" {
		t.Errorf("%q, %q", rows[0].label, rows[1].label)
	}
}

// While settings.json won't read, undo isn't offered for what's in it.
func TestNoUndoOfTheMainSettingsWhileTheFileIsBroken(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	wide(h)
	goToRow(t, h, "Animation")
	h.press("right")
	writeSettings(t, path, `{"vim": on}`)
	h.m.CloseFloat()
	h.press("ctrl+b", ",")
	_ = h.m.reloadSettings(true)
	if h.m.settingsPage.broken == nil {
		t.Fatal("the file reads")
	}
	line, _ := h.m.placeLastLine(120)
	if line = ansi.Strip(line); !strings.Contains(line, "Last changed: Animation") || strings.Contains(line, "Undo") {
		t.Errorf("the last line is %q", line)
	}
	for _, hint := range (settingsPlace{}).Hints(h.m) {
		if hint.Label == "undo" {
			t.Error("the bar offers undo")
		}
	}
}

func TestArchivingIsWithTheProjects(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	wide(h)
	h.m.placeGroup("Projects")
	wantSaid(t, "Projects", pageText(t, h), "Archive projects", "PROJECTS THAT ARE ALWAYS THERE", "+ Add a project")
}

// In a small window the bar has the only undo, so it's a button.
func TestAClickOnTheBarsUndo(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	h.m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	goToRow(t, h, "Animation")
	h.press("right")
	lead, _, _ := h.m.barParts()
	before, _, ok := strings.Cut(lead, "^z undo")
	if !ok || fileValue(t, path, "motion") == "" {
		t.Fatalf("the bar says %q", lead)
	}
	h.clicked(h.m.shellLayout().Bar.X+ansi.StringWidth(before)+3, h.m.shellLayout().Bar.Y)
	if v := fileValue(t, path, "motion"); v != "" {
		t.Errorf("motion is still %s", v)
	}
}

// madeUpEdit is an edit command that looks like it has a key in it, so its
// values aren't kept in the list of changes.
const madeUpEdit = `["env", "API_KEY=made-up-3f9a1c", "vim"]`

// resetRow is the row that puts everything back.
func resetRow(t *testing.T, h *harness) settingRow {
	t.Helper()
	i := slices.IndexFunc(h.m.settingsPage.rows, func(r settingRow) bool { return r.kind == rowReset })
	if i < 0 {
		t.Fatal("there's no row to put everything back")
	}
	return h.m.settingsPage.rows[i]
}

// sameFile reports whether the settings file at path has what want says,
// whatever its order.
func sameFile(t *testing.T, path, want string) bool {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return settings.SameValue(got, []byte(want))
}

// Whatever kind of value isn't kept stays when everything is put back, and is
// named. The rest comes back with one undo.
func TestPuttingEverythingBackLosesNothing(t *testing.T) {
	const rest = `"keys": {"new-tab": "ctrl+n"}, "wheelLines": 5, "motion": "off", "notify": false`
	for _, c := range []struct{ name, stays, key, named string }{
		{"a password in one of InOut's own", `"edit": ` + madeUpEdit, "edit", "Open files to edit with"},
		{"a key under an old name's case", `"Edit": ` + madeUpEdit, "Edit", "Open files to edit with"},
		{"the same setting twice", `"view": ["env", "API_KEY=made-up-3f9a1c"], "view": ["less"]`, "view", "Open files to read with"},
		{"a plugin's text", `"plugins": {"notes": {"claude": "Qwerty-1"}}`, "plugins", "notes.claude"},
		{"a plugin's that doesn't fit", `"plugins": {"notes": {"askHours": 900}}`, "plugins", "notes.askHours"},
		{"one of a plugin that isn't here", `"plugins": {"gone": {"token": "Qwerty-1"}}`, "plugins", "gone.token"},
	} {
		t.Run(c.name, func(t *testing.T) {
			file := `{` + rest + `, ` + c.stays + `}`
			h, path := settingsPageHarness(t, file)
			h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
			stays := fileValue(t, path, c.key)
			before, _ := os.ReadFile(path)
			about := resetRow(t, h).about
			goes, not, _ := strings.Cut(about, " Not ")
			if !strings.Contains(not, c.named) || strings.Contains(goes, c.named) || !strings.Contains(goes, "Animation") {
				t.Errorf("it says %q", about)
			}
			h.m.placeReset()
			h.m.startWork()
			if v := fileValue(t, path, c.key); v != stays {
				t.Errorf("what isn't kept went from %s to %s", stays, v)
			}
			for _, name := range []string{"keys", "wheelLines", "motion", "notify"} {
				if v := fileValue(t, path, name); v != "" {
					t.Errorf("%s is still %s", name, v)
				}
			}
			h.press("ctrl+z")
			now, _ := os.ReadFile(path)
			if !sameFile(t, path, string(before)) || strings.Contains(string(before), "made-up") != strings.Contains(string(now), "made-up") {
				t.Errorf("undo left %s", now)
			}
		})
	}
}

// The file can have been changed by hand since the window read it.
func TestPuttingEverythingBackGoesByTheFileAsItIs(t *testing.T) {
	h, path := settingsPageHarness(t, `{"motion": "off", "edit": ["nano"]}`)
	now := `{"motion": "off", "edit": ` + madeUpEdit + `}`
	writeSettings(t, path, now)
	h.m.placeReset()
	h.m.startWork()
	if !sameFile(t, path, now) {
		v, _ := os.ReadFile(path)
		t.Errorf("it left %s", v)
	}
	if len(h.m.files.changes) != 0 {
		t.Errorf("it noted %+v", h.m.files.changes)
	}
	wantSaid(t, "why", h.m.settingsPage.said+h.m.notice, "undo couldn't bring back", "edit")
	if h.m.set.Motion != "off" {
		t.Error("the window goes on as if it were saved")
	}
	h.m.placeReset() // it has been read again
	h.m.startWork()
	if fileValue(t, path, "motion") != "" || fileValue(t, path, "edit") == "" {
		v, _ := os.ReadFile(path)
		t.Errorf("the second time it left %s", v)
	}
}

func TestPuttingEverythingBackWithNothingThatCanGo(t *testing.T) {
	file := `{"edit": ` + madeUpEdit + `}`
	h, path := settingsPageHarness(t, file)
	wantSaid(t, "the row", resetRow(t, h).about, "nothing to put back", "Not Open files to edit with")
	h.m.placeGroup(groupChanged)
	h.m.placeSelect(settingRow{key: resetKey}.id())
	if said := foot(t, h); strings.Contains(said, "Put them all back") {
		t.Errorf("there's a button: %q", said)
	}
	h.press("enter", "enter")
	wantSaid(t, "enter", foot(t, h), "There's nothing to put back.")
	if !sameFile(t, path, file) || len(h.m.files.changes) != 0 {
		t.Error("it changed something")
	}
}

// ^z would undo the change before one whose values aren't kept.
func TestTheBarOffersNoUndoOfWhatIsntKept(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"edit": `+madeUpEdit+`}`)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	goToRow(t, h, "Open files to edit with")
	h.press("enter", "enter", "ctrl+u")
	typeText(h, "nano")
	h.press("enter")
	if h.m.notice == "" || strings.Contains(h.m.notice, "undo") {
		t.Errorf("the bar says %q", h.m.notice)
	}
	goToRow(t, h, "Animation")
	h.press("right")
	wantSaid(t, "one that's kept", h.m.notice, undoTail)
}
