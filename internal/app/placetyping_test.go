package app

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

const aSentence = "use a sentence here"

// typingRows are windows to try each setting in: its settings, on the row id.
// Some of what they hold is changed, so that there's something to put back.
func typingRows(t *testing.T, vim, project bool) (rows []settingRow, on func(id string) (*harness, func() string)) {
	t.Helper()
	file := `{"vim": ` + map[bool]string{true: "true", false: "false"}[vim] + `, "keyPopup": {"delayMs": 500}, "edit": ["code", "-w"],
		"motion": "off", "keys": {"zoom": "ctrl+n"}, "contextWindows": {"made-up": 400000}, "plugins": {"notes": {"askHours": 6, "claude": "other"}}}`
	open := func() (*harness, func() string) {
		if project {
			h := projectPage(t, own("about", "Panes."), own("sleepAfterHours", float64(6)), own("model", "fast"), own("colour", "#7dcfff"))
			h.m.set.Vim = vim
			h.m.CloseFloat()
			h.press("ctrl+b", ".")
			h.srv.take()
			return h, func() string { return "" }
		}
		h, path := settingsPageHarness(t, file)
		h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
		h.srv.take()
		return h, func() string {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
	}
	h, _ := open()
	for _, r := range h.m.settingsPage.rows {
		if (r.project != "") == project {
			rows = append(rows, r)
		}
	}
	if len(rows) < 8 {
		t.Fatalf("only %d rows", len(rows))
	}
	return rows, func(id string) (*harness, func() string) {
		h, text := open()
		for _, r := range h.m.settingsPage.rows {
			if r.id() == id {
				h.m.placeGroup(groupOf(r))
			}
		}
		if h.m.placeSelect(id); h.m.rowNow().id() != id {
			t.Fatalf("no row %s", id)
		}
		return h, text
	}
}

// sentFor is what the window has asked of the server that opens a file or
// changes a project.
func sentFor(h *harness) (files, changes int) {
	for _, m := range h.srv.take() {
		switch m.Type {
		case protocol.TypeNew:
			files++
		case protocol.TypeProjectSet:
			changes++
		}
	}
	return files, changes
}

// Enter on any setting and then a sentence, as somebody does who takes it for
// a box to type in. One whose value is typed has the sentence in its box. None
// of them opens settings.json, and only one with choices listed has letters
// that do anything.
func TestASentenceTypedIntoAnySetting(t *testing.T) {
	for _, vim := range []bool{true, false} {
		for _, project := range []bool{false, true} {
			rows, on := typingRows(t, vim, project)
			for _, r := range rows {
				what := r.id()
				if vim {
					what += " with vim keys"
				}
				h, text := on(r.id())
				was := text()
				h.press("enter")
				p := h.m.settingsPage
				if r.typed() && !p.typing() {
					t.Errorf("%s: enter didn't open its box", what)
				}
				typeText(h, aSentence)
				files, changes := sentFor(h)
				if files != 0 {
					t.Errorf("%s: it opened a file", what)
				}
				if r.typed() && !strings.HasSuffix(p.typed(), aSentence) {
					t.Errorf("%s: the box has %q", what, p.typed())
				}
				if !r.picks() && (text() != was || changes != 0) {
					t.Errorf("%s: it changed something", what)
				}
			}
		}
	}
}

// With its box closed again, by a save or by coming to it with the arrows, a
// letter still can't change a setting that's typed.
func TestLettersNeverChangeATypedSetting(t *testing.T) {
	for _, vim := range []bool{true, false} {
		rows, on := typingRows(t, vim, false)
		for _, r := range rows {
			if !r.typed() {
				continue
			}
			for name, get := range map[string]func(h *harness){
				"saved": func(h *harness) {
					h.press("enter", "ctrl+u")
					typeText(h, map[bool]string{true: "7", false: "17:30"}[r.kind == rowNumber])
					if h.press("enter"); h.m.settingsPage.typing() { // it won't do for this one
						h.m.settingsPage.input, h.m.settingsPage.said = nil, ""
					}
				},
				"cancelled": func(h *harness) {
					if h.press("enter", "esc"); vim {
						h.press("esc")
					}
				},
				"moving": func(h *harness) {
					h.press("esc")
					if !vim {
						h.press("ctrl+shift+,")
					}
				},
			} {
				h, text := on(r.id())
				get(h)
				was := text()
				typeText(h, aSentence)
				if files, _ := sentFor(h); files != 0 || text() != was {
					t.Errorf("%s, %s, vim %v: files opened %d, and it's now\n%s", r.id(), name, vim, files, text())
				}
				if p := h.m.settingsPage; name == "saved" && !strings.HasSuffix(p.typed(), aSentence) {
					t.Errorf("%s: after a save the box has %q", r.id(), p.typed())
				}
			}
		}
	}
}

func TestArrowsOntoATypedSetting(t *testing.T) {
	h := projectPage(t, own("about", "Panes."))
	goToRow(t, h, "Name")
	h.press("tab", "enter", "enter", "down") // its box opened and closed again
	p := h.m.settingsPage
	if r := h.m.rowNow(); r.key != "about" || p.inside || p.typing() {
		t.Fatalf("it's on %s, inside %v", r.key, p.inside)
	}
	h.press("down")
	if r := h.m.rowNow(); r.key != "colour" {
		t.Errorf("the arrows don't go on past it: %s", r.key)
	}
	h.press("up")
	typeText(h, aSentence)
	if files, changes := sentFor(h); files+changes != 0 {
		t.Error("letters asked for something")
	}
}

// The description's box: enter saves, a new line has a key, and lines pasted
// stay lines.
func TestTheDescriptionsBox(t *testing.T) {
	h := projectPage(t, own("about", "Panes."))
	goToRow(t, h, "What it's for")
	h.press("enter")
	if h.m.settingsPage.box == nil {
		t.Fatal("enter didn't open the box")
	}
	said := ""
	for _, hint := range (settingsPlace{}).Hints(h.m) {
		said += hint.Key + " " + hint.Label + ", "
	}
	wantSaid(t, "the bar", said, "⏎ save", "⇧⏎ new line", "esc cancel")
	h.press("shift+enter")
	h.typed("Second.")
	h.update(tea.PasteMsg{Content: "\nThird.\r\nFourth."})
	h.press("enter")
	setAnswered(h, wantSet(t, h, "about", "Panes.\nSecond.\nThird.\nFourth.", false))
	projectSays(t, h, "p", own("about", "Panes.\nSecond.\nThird.\nFourth."))
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	for _, l := range h.m.placeDetail(h.m.placeLayout()).lines {
		if text := ansi.Strip(l.text); strings.Contains(text, "Second.") && strings.Contains(text, "Third.") {
			t.Errorf("saved, its lines run together: %q", text)
		}
	}
}

// A line that's typed is asked about by esc as the description is.
func TestEscAsksBeforeALineGoes(t *testing.T) {
	h, path := settingsPageHarness(t, `{"vim": false}`)
	was, _ := os.ReadFile(path)
	goToRow(t, h, "Program for a shell tab")
	h.press("enter")
	h.typed("XYZ")
	h.press("esc")
	if p := h.m.settingsPage; p.input == nil || !strings.HasSuffix(p.typed(), "XYZ") {
		t.Fatal("one esc threw it away")
	}
	wantSaid(t, "under it", foot(t, h), "isn't saved")
	h.press("esc")
	if p := h.m.settingsPage; p.typing() || p.inside || !h.m.placeShowing() {
		t.Error("the second should go back to the list")
	}
	if now, _ := os.ReadFile(path); string(now) != string(was) {
		t.Error("it was saved")
	}
}

// A button that changes the setting whose box is open closes it, and asks
// first when there's something in it.
func TestPuttingBackWithItsBoxOpen(t *testing.T) {
	h, path := settingsPageHarness(t, `{"keyPopup": {"delayMs": 500}}`)
	goToRow(t, h, "Wait before the shortcut list")
	h.press("enter")
	clickOn(t, h, "Use default", 2)
	if v := fileValue(t, path, "keyPopup.delayMs"); v != "" || h.m.settingsPage.typing() {
		t.Errorf("the file has %q, box open %v", v, h.m.settingsPage.typing())
	}
	h = projectPage(t, own("about", "Panes."))
	goToRow(t, h, "What it's for")
	h.press("enter")
	h.typed(" And more.")
	in, x, y := h.m.openScope().Inner(h.m), 0, 0
	for i, l := range pageLines(t, h) {
		if at := strings.LastIndex(l, "Take it off"); at >= 0 {
			x, y = in.X+ansi.StringWidth(l[:at])+2, in.Y+i
		}
	}
	h.clicked(x, y)
	if _, changes := sentFor(h); changes != 0 || h.m.settingsPage.box == nil {
		t.Fatal("one click lost what was typed")
	}
	wantSaid(t, "under it", foot(t, h), "isn't saved")
	h.clicked(x, y) // the same place
	wantSet(t, h, "about", "", true)
}

// A colour that's just been typed isn't taken off by a letter after it.
func TestLettersAfterATypedColour(t *testing.T) {
	h := projectPage(t)
	goToRow(t, h, "Colour")
	h.press("enter")
	h.m.settingsPage.on = len(h.m.rowNow().choices)
	h.press("enter", "ctrl+u")
	h.typed("#123456")
	h.press("enter")
	setAnswered(h, wantSet(t, h, "colour", "#123456", false))
	projectSays(t, h, "p", own("colour", "#123456"))
	h.typed(" use a sentence")
	if _, changes := sentFor(h); changes != 0 || h.m.settingsPage.aside {
		t.Error("letters changed it")
	}
}

// Only looked at, a box isn't there when Settings opens again.
func TestAnUntouchedBoxIsntKept(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Program for a shell tab")
	h.press("enter", "ctrl+b", ",", "ctrl+b", ",")
	if p := h.m.settingsPage; p.typing() || p.inside {
		t.Error("it's still open")
	}
	h = projectPage(t, own("about", "Panes."))
	goToRow(t, h, "What it's for")
	h.press("tab", "enter", "ctrl+b", ".", "ctrl+b", ",")
	if p := h.m.settingsPage; p.group == groupProject || p.typing() {
		t.Errorf("prefix , showed %s", p.group)
	}
}

// One whose save is on the way is, until it's known to be saved.
func TestABoxBeingSavedIsKept(t *testing.T) {
	h := projectPage(t)
	goToRow(t, h, "What it's for")
	h.press("tab", "enter") // in its group, where prefix . closes
	h.typed("Panes.")
	h.press("enter")
	sent := wantSet(t, h, "about", "Panes.", false)
	h.press("ctrl+b", ".", "ctrl+b", ".")
	if p := h.m.settingsPage; p.box == nil || p.typed() != "Panes." {
		t.Fatal("it went before the answer")
	}
	setAnswered(h, sent)
	if h.m.settingsPage.typing() {
		t.Error("saved, it's still open")
	}
}

// Left while it's being saved, and then refused, the text is in the box again.
func TestARefusedDescriptionIsStillThere(t *testing.T) {
	for _, lost := range []bool{false, true} {
		for label, typed := range map[string]string{"What it's for": " And more.", "Model for new sessions": "er"} {
			h := projectPage(t, own("about", "Panes."), own("model", "fast"))
			goToRow(t, h, label)
			h.press("tab", "enter")
			h.typed(typed)
			h.press("enter")
			sent := sentSet(t, h)
			if h.press("esc", "esc"); h.m.settingsPage.typing() {
				t.Fatalf("%s: esc asked about what's being saved", label)
			}
			if lost {
				h.m.asksLost()
			} else {
				h.server(protocol.Message{Type: protocol.TypeError, ID: sent.ID, Text: "no room"})
				wantSaid(t, "beside it", foot(t, h), "No room. What you typed is still in its box.")
			}
			h.press("enter")
			if p := h.m.settingsPage; !strings.HasSuffix(p.typed(), typed) || h.m.unsaved() == "" {
				t.Fatalf("%s: the box has %q", label, p.typed())
			}
			h.press("enter")
			setAnswered(h, sentSet(t, h))
			if h.m.settingsPage.typing() {
				t.Errorf("%s: saved the second time, the box is open", label)
			}
		}
	}
}

// Two ways to have nothing typed: to have none, and to go back.
func TestTabInAnEmptyBoxPutsItBack(t *testing.T) {
	for label, name := range map[string]string{"What it's for": "about", "Model for new sessions": "model"} {
		h := projectPage(t, own("about", "Panes."), own("model", "fast"))
		goToRow(t, h, label)
		h.press("enter", "tab")
		if len(h.srv.take()) != 0 {
			t.Errorf("%s: tab with something typed", label)
		}
		h.press("ctrl+u")
		wantSaid(t, label, foot(t, h), "With nothing typed, enter", "tab")
		h.press("tab")
		wantSet(t, h, name, "", true)
		if h.m.settingsPage.typing() {
			t.Errorf("%s: the box is still open", label)
		}
	}
}

// A value of the wrong kind in the file isn't taken out by enter on nothing.
func TestEnterOnNothingKeepsAWrongValue(t *testing.T) {
	const file = `{"plugins": {"notes": {"claude": 123}}}`
	h, path := settingsPageHarness(t, file)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
	goToRow(t, h, "Claude program")
	h.press("enter", "ctrl+u", "enter")
	if !sameFile(t, path, file) {
		t.Error("it was taken out")
	}
}

// The way back for one that's typed, by keyboard: nothing in its box.
func TestAnEmptiedBoxPutsItBack(t *testing.T) {
	for label, key := range map[string]string{"Wait before the shortcut list": "keyPopup.delayMs", "Program for editing files": "edit"} {
		h, path := settingsPageHarness(t, `{"keyPopup": {"delayMs": 500}, "edit": ["code", "-w"]}`)
		goToRow(t, h, label)
		h.press("enter", "ctrl+u")
		wantSaid(t, label, foot(t, h), "With nothing typed, enter puts it back to")
		h.press("enter")
		if v := fileValue(t, path, key); v != "" || h.m.settingsPage.typing() {
			t.Errorf("%s: the file has %q", label, v)
		}
	}
}

// Its file is one click away, and no key's.
func TestAClickOnItsNameOpensTheFile(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	goToRow(t, h, "Vim keys")
	clickOn(t, h, "In settings.json", 3)
	if got := h.srv.last(t, protocol.TypeNew); got.Argv[len(got.Argv)-1] != path {
		t.Errorf("it opened %+v", got)
	}
}

// With vim keys, and esc pressed in the list, a word typed there changes no
// setting and goes into none, whatever kind it is. The arrows still change one,
// and u still puts one back once it has been gone into.
func TestNoWordTypedInTheListChangesASetting(t *testing.T) {
	for _, project := range []bool{false, true} {
		rows, on := typingRows(t, true, project)
		for _, r := range rows {
			h, text := on(r.id())
			was := text()
			h.press("esc")
			p := h.m.settingsPage
			if !p.moving {
				t.Fatalf("%s: esc didn't stop the typing", r.id())
			}
			for _, k := range strings.Split("closeuse3l5hhl", "") {
				if h.press(k); p.inside || p.typing() || p.sel != r.id() {
					t.Fatalf("%s: %s went into it or left it", r.id(), k)
				}
			}
			if files, changes := sentFor(h); files+changes != 0 || text() != was {
				t.Errorf("%s: it opened %d, changed %d, and the file is\n%s", r.id(), files, changes, text())
			}
		}
	}
	h, path := settingsPageHarness(t, `{"vim": true, "motion": "on"}`)
	wide(h)
	goToRow(t, h, "Animation")
	h.press("esc")
	for _, hint := range (settingsPlace{}).Hints(h.m) {
		if hint.Key == "u" {
			t.Error("the bar offers u in the list")
		}
	}
	h.press("right")
	if v := fileValue(t, path, "motion"); v == `"on"` || v == "" {
		t.Errorf("the right arrow left it at %q", v)
	}
	h.press("enter", "u")
	if v := fileValue(t, path, "motion"); v != "" {
		t.Errorf("u inside it left %s", v)
	}
}

// Space inside a look setting moves Settings aside to show the window, so a
// sentence typed there goes on in the strip. Only the arrows change one there.
func TestASentenceTypedOverTheWindow(t *testing.T) {
	for _, vim := range []bool{true, false} {
		rows, on := typingRows(t, vim, false)
		n := 0
		for _, r := range rows {
			h, text := on(r.id())
			if !h.m.placeCanSee(r) || !r.picks() {
				continue
			}
			n++
			was := text()
			h.press("enter", "space")
			if !h.m.settingsPage.aside {
				t.Fatalf("%s: space didn't show the window", r.id())
			}
			typeText(h, "close the useful halls")
			if text() != was {
				t.Errorf("%s, vim keys %v: it changed something", r.id(), vim)
			}
		}
		if n < 5 {
			t.Errorf("only %d settings to see on the window", n)
		}
	}
}
