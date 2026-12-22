package notesview

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// ctrl+enter gives the whole of the line the cursor is on, leaves the notes as
// they are, and says why when it wasn't typed, until the next key.
func TestCtrlEnterTypesTheLine(t *testing.T) {
	f := newFakeFiles()
	f.text["project"] = "one\ntwo words\nthree"
	m := editor(t, f, 80, 10)
	var got []string
	var fails error
	m.typeLine = func(text string) error { got = append(got, text); return fails }
	press(m, "pgup", "down")
	send := func() {
		t.Helper()
		_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl})
		if cmd == nil {
			t.Fatal("ctrl+enter did nothing")
		}
		m.Update(cmd())
	}
	send()
	if len(got) != 1 || got[0] != "two words" {
		t.Fatalf("typed %q", got)
	}
	if text := m.tabs[0].text(); text != "one\ntwo words\nthree" || m.tabs[0].dirty {
		t.Errorf("the notes are now %q", text)
	}
	fails = errors.New("Plan has something typed and not sent")
	send()
	if !strings.Contains(footer(m), "Plan has something typed") {
		t.Errorf("the bottom row: %q", footer(m))
	}
	press(m, "left")
	if got := footer(m); got != "saved" {
		t.Errorf("after a key: %q", got)
	}
}
