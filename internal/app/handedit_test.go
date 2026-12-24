package app

import (
	"os"
	"testing"
)

// A shortcut put in the file by hand isn't written over by a change made to
// another before the window has read the file again, and why is said.
func TestAShortcutPutInTheFileByHandStays(t *testing.T) {
	h, path := settingsPageHarness(t, `{"keys": {"zoom": "ctrl+shift+y"}}`)
	wide(h)
	change := func(to string) {
		t.Helper()
		told := false
		c := placeChange{Name: "keys", To: map[string]string{"zoom": to}, Whole: true, Refused: func(*Model) { told = true }}
		if err := h.m.changeInPlace(c); err != nil {
			t.Fatal(err)
		}
		h.press("down") // the save is made after a key
		if refused := fileValue(t, path, "keys.zoom") != `"`+to+`"`; told != refused {
			t.Errorf("to %s: refused %v, and told %v", to, refused, told)
		}
	}
	change("ctrl+shift+u")
	change("ctrl+shift+y") // two in a row are both saved
	const byHand = `{"keys": {"zoom": "ctrl+shift+y", "help": "ctrl+shift+u"}}`
	if err := os.WriteFile(path, []byte(byHand), 0o600); err != nil {
		t.Fatal(err)
	}
	change("ctrl+shift+i")
	if got := fileValue(t, path, "keys"); got != `{"zoom":"ctrl+shift+y","help":"ctrl+shift+u"}` {
		t.Errorf("the file has %s", got)
	}
}
